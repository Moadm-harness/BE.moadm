package app

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"runtime"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/filestore"
	"github.com/Moadm-harness/BE.moadm/internal/platform/gitfetch"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
	"github.com/Moadm-harness/BE.moadm/internal/platform/mail"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
	"github.com/Moadm-harness/BE.moadm/internal/repository"
	"github.com/Moadm-harness/BE.moadm/internal/rest"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/rest/mcpapi"
	"github.com/Moadm-harness/BE.moadm/internal/rest/middleware"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// DefaultBcryptCost is the production bcrypt cost.
const DefaultBcryptCost = 12

// DefaultHashWaitTimeout is how long a request waits for a free bcrypt slot before SERVICE_BUSY.
const DefaultHashWaitTimeout = 5 * time.Second

// DefaultMaxFileBytes is the largest preset zip, uploaded or downloaded from GitHub.
const DefaultMaxFileBytes = 50 << 20

// DefaultArchiveWaitTimeout is how long a submission waits for a free zip check slot before SERVICE_BUSY.
const DefaultArchiveWaitTimeout = 10 * time.Second

const (
	archiveSlots       = 2
	multipartAllowance = 1 << 20
)

// Options holds dependencies that tests can replace.
type Options struct {
	Survey          *survey.Survey
	Clock           clock.Clock
	BcryptCost      int
	HashLimiter     *hash.Limiter
	HashWaitTimeout time.Duration
	Rand            io.Reader
	Logger          *slog.Logger
	MigrationsFS    fs.FS
	// Why: nil keeps /mcp at 503 SAASINFO_DISABLED so the server starts without Paddle settings.
	MCP http.Handler
	// Mailer sends verification mail. nil builds the driver that Config.MailDriver names.
	Mailer mail.Sender

	FileStore          usecase.FileStore
	RepoFetcher        usecase.RepoFetcher
	Payment            usecase.PaymentProvider
	MaxFileBytes       int64
	ArchiveLimiter     *hash.Limiter
	ArchiveWaitTimeout time.Duration

	PaddleGateway usecase.PaddleGateway
}

// NewHandler builds the full HTTP handler with middleware and routes.
func NewHandler(cfg Config, db *sql.DB, opts Options) http.Handler {
	opts = opts.withDefaults()
	log := opts.Logger
	hasher, err := hash.NewHasher(opts.BcryptCost, opts.HashLimiter, opts.HashWaitTimeout)
	if err != nil {
		panic(fmt.Sprintf("app: %v", err))
	}
	keyCipher, err := token.NewKeyCipher(cfg.KeyEncryptionSecret)
	if err != nil {
		panic(fmt.Sprintf("app: %v", err))
	}

	payment, paymentOn := paymentFor(cfg, opts)
	files := opts.FileStore
	if files == nil {
		store, err := filestore.Open(cfg.StorageDir)
		if err != nil {
			panic(fmt.Sprintf("app: open preset file store: %v", err))
		}
		files = store
	}

	mailer := opts.Mailer
	if mailer == nil {
		mailer = newMailer(cfg, log)
	}

	kits := repository.NewKitRepository(db)
	accounts := repository.NewAccountRepository(db)
	presets := repository.NewPresetRepository(db)
	purchases := repository.NewPurchaseRepository(db)
	verifyUsecase := usecase.NewEmailVerificationUsecase(accounts, repository.NewVerificationRepository(db), mailer, cfg.FEBaseURL, opts.Clock, opts.Rand, log)
	authUsecase := usecase.NewAuthUsecase(accounts, hasher, token.NewJWT(cfg.JWTSecret), opts.Clock, opts.Rand, verifyUsecase)
	connUsecase := usecase.NewConnectionUsecase(kits, repository.NewAccountKeyRepository(db), opts.Survey, keyCipher, opts.Clock, opts.Rand)
	gate := usecase.ArchiveGate{Limiter: opts.ArchiveLimiter, Wait: opts.ArchiveWaitTimeout}
	presetUsecase := usecase.NewPresetUsecase(presets, files, opts.RepoFetcher, gate, opts.MaxFileBytes, opts.Clock, opts.Rand)
	subscriptionAPI, subscriptionHook, requireAIKit, requireSaaSInfo := newSubscription(cfg, db, opts, paymentOn)
	var webhooks *rest.WebhookHandler
	if paymentOn {
		webhooks = rest.NewWebhookHandler(usecase.NewPaymentWebhookUsecase(purchases, payment, opts.Clock), log).WithIgnoredEventHook(subscriptionHook)
	}

	h, limitFor := newRouter(routes{
		auth:         rest.NewAuthHandler(authUsecase, verifyUsecase, log),
		survey:       rest.NewSurveyHandler(usecase.NewSurveyUsecase(opts.Survey), log),
		kits:         rest.NewKitHandler(usecase.NewKitUsecase(kits, opts.Survey, opts.Clock, opts.Rand), log),
		connection:   rest.NewConnectionHandler(connUsecase, cfg.PublicBaseURL, log),
		remote:       rest.NewRemoteHandler(connUsecase, log),
		presets:      rest.NewPresetHandler(presetUsecase, usecase.NewPresetDownloadUsecase(presets, purchases, accounts, files), log),
		reviews:      rest.NewPresetReviewHandler(usecase.NewPresetReviewUsecase(presets, files, opts.Clock), log),
		purchases:    rest.NewPurchaseHandler(usecase.NewPurchaseUsecase(presets, purchases, payment, opts.Clock, opts.Rand), log),
		webhooks:     webhooks,
		vaultMCP:     mcpapi.New(mcpapi.Config{Tools: []mcpapi.ToolSpec{mcpapi.DiagTool()}, Logger: log}),
		requireJWT:   middleware.RequireJWT(authUsecase, log),
		requireKey:   middleware.RequireAccountKey(connUsecase, log),
		requireAdmin: middleware.RequireAdmin(authUsecase, log),
		submitLimit:  opts.MaxFileBytes + multipartAllowance,
		mcp:          opts.MCP,

		subscription:    subscriptionAPI,
		requireAIKit:    requireAIKit,
		requireSaaSInfo: requireSaaSInfo,
	}, log)
	h = middleware.CORS(cfg.CORSAllowedOrigins)(h)
	h = middleware.SecurityHeaders(h)
	h = middleware.Recover(log)(h)
	h = middleware.AccessLog(log)(h)
	// Why: BodyLimit is outermost so MaxBytesReader gets the server's own ResponseWriter, not the access log wrapper.
	return middleware.BodyLimitFunc(limitFor)(h)
}

func newMailer(cfg Config, log *slog.Logger) mail.Sender {
	switch cfg.MailDriver {
	case MailDriverResend:
		return mail.Resend{APIKey: cfg.ResendAPIKey, From: cfg.ResendFrom}
	case MailDriverLog:
		return mail.Log{Logger: log}
	default:
		panic(fmt.Sprintf("app: unknown mail driver %q and Options.Mailer is nil", cfg.MailDriver))
	}
}

func (o Options) withDefaults() Options {
	if o.Survey == nil {
		panic("app: Options.Survey is required")
	}
	if err := o.Survey.Check(); err != nil {
		panic(fmt.Sprintf("app: invalid survey data: %v", err))
	}
	if o.Clock == nil {
		o.Clock = clock.System{}
	}
	if o.Rand == nil {
		o.Rand = rand.Reader
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.HashLimiter == nil {
		o.HashLimiter = hash.NewLimiter(runtime.NumCPU())
	}
	if o.HashWaitTimeout <= 0 {
		o.HashWaitTimeout = DefaultHashWaitTimeout
	}
	if o.BcryptCost < bcrypt.MinCost || o.BcryptCost > bcrypt.MaxCost {
		o.BcryptCost = DefaultBcryptCost
	}
	if o.MigrationsFS == nil {
		o.MigrationsFS = EmbeddedMigrations()
	}
	if o.RepoFetcher == nil {
		o.RepoFetcher = gitfetch.New()
	}
	if o.MaxFileBytes <= 0 {
		o.MaxFileBytes = DefaultMaxFileBytes
	}
	if o.ArchiveLimiter == nil {
		o.ArchiveLimiter = hash.NewLimiter(archiveSlots)
	}
	if o.ArchiveWaitTimeout <= 0 {
		o.ArchiveWaitTimeout = DefaultArchiveWaitTimeout
	}
	return o
}

// Why: without both price IDs nothing subscription-related is built, so the subscription routes answer 503 and the kit APIs skip the check.
func newSubscription(cfg Config, db *sql.DB, opts Options, paymentOn bool) (*rest.SubscriptionHandler, rest.IgnoredEventHook, func(http.Handler) http.Handler, func(http.Handler) http.Handler) {
	if !cfg.SubscriptionEnabled() {
		passThrough := func(next http.Handler) http.Handler { return next }
		// Why: /mcp is a paid feature, so without subscription settings it answers 503 even if a caller mounts a handler.
		log := opts.Logger
		denySaaSInfo := func(http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				httpx.RespondError(w, r, log, httpx.ErrSaaSInfoDisabled)
			})
		}
		return nil, nil, passThrough, denySaaSInfo
	}
	if err := checkPaddleSettings(cfg); err != nil {
		panic(fmt.Sprintf("app: %v", err))
	}
	// Why: subscription events arrive only through the payment webhook handler, so without payments they would never be applied.
	if !paymentOn {
		panic("app: the subscription price IDs are set but payments are off; set the Paddle API key and webhook secret")
	}
	gateway := opts.PaddleGateway
	if gateway == nil {
		g, err := paddle.NewGateway(cfg.PaddleAPIKey, cfg.PaddleAPIBaseURL())
		if err != nil {
			panic(fmt.Sprintf("app: %v", err))
		}
		gateway = g
	}
	log := opts.Logger
	catalog := subscription.NewCatalog(cfg.PaddlePriceIDMonthly, cfg.PaddlePriceIDYearly)
	subs := usecase.NewSubscriptionUsecase(repository.NewSubscriptionRepository(db), gateway, catalog, opts.Clock, opts.Rand)
	return rest.NewSubscriptionHandler(subs, log),
		rest.SubscriptionWebhookHook(subs),
		middleware.RequireEntitlement(subs, subscription.ProductAIKit, log),
		middleware.RequireEntitlement(subs, subscription.ProductSaaSInfo, log)
}

// Why: a Config that skipped LoadConfig is checked too, so the subscription feature never runs with missing or equal price IDs.
func checkPaddleSettings(cfg Config) error {
	switch {
	case cfg.PaddlePriceIDMonthly == "":
		return errors.New("PaddlePriceIDMonthly is required")
	case cfg.PaddlePriceIDYearly == "":
		return errors.New("PaddlePriceIDYearly is required")
	case cfg.PaddlePriceIDMonthly == cfg.PaddlePriceIDYearly:
		return errors.New("PaddlePriceIDYearly must differ from PaddlePriceIDMonthly")
	}
	return nil
}
