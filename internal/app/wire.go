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
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
	"github.com/Moadm-harness/BE.moadm/internal/platform/mail"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
	"github.com/Moadm-harness/BE.moadm/internal/repository"
	"github.com/Moadm-harness/BE.moadm/internal/rest"
	"github.com/Moadm-harness/BE.moadm/internal/rest/mcpapi"
	"github.com/Moadm-harness/BE.moadm/internal/rest/middleware"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// DefaultBcryptCost is the production bcrypt cost.
const DefaultBcryptCost = 12

// DefaultHashWaitTimeout is how long a request waits for a free bcrypt slot before SERVICE_BUSY.
const DefaultHashWaitTimeout = 5 * time.Second

const maxBodyBytes = 64 << 10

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

	mailer := opts.Mailer
	if mailer == nil {
		mailer = newMailer(cfg, log)
	}

	kits := repository.NewKitRepository(db)
	accounts := repository.NewAccountRepository(db)
	verifyUsecase := usecase.NewEmailVerificationUsecase(accounts, repository.NewVerificationRepository(db), mailer, cfg.FEBaseURL, opts.Clock, opts.Rand, log)
	authUsecase := usecase.NewAuthUsecase(accounts, hasher, token.NewJWT(cfg.JWTSecret), opts.Clock, opts.Rand, verifyUsecase)
	connUsecase := usecase.NewConnectionUsecase(kits, repository.NewAccountKeyRepository(db), opts.Survey, keyCipher, opts.Clock, opts.Rand)
	subscriptionAPI, webhook, requireAIKit := newSubscription(cfg, db, opts)

	h := newRouter(routes{
		auth:       rest.NewAuthHandler(authUsecase, verifyUsecase, log),
		survey:     rest.NewSurveyHandler(usecase.NewSurveyUsecase(opts.Survey), log),
		kits:       rest.NewKitHandler(usecase.NewKitUsecase(kits, opts.Survey, opts.Clock, opts.Rand), log),
		connection: rest.NewConnectionHandler(connUsecase, cfg.PublicBaseURL, log),
		remote:     rest.NewRemoteHandler(connUsecase, log),
		vaultMCP:   mcpapi.New(mcpapi.Config{Tools: []mcpapi.ToolSpec{mcpapi.DiagTool()}, Logger: log}),
		requireJWT: middleware.RequireJWT(authUsecase, log),
		requireKey: middleware.RequireAccountKey(connUsecase, log),
		mcp:        opts.MCP,

		subscription: subscriptionAPI,
		webhook:      webhook,
		requireAIKit: requireAIKit,
	}, log)
	h = middleware.CORS(cfg.CORSAllowedOrigins)(h)
	h = middleware.SecurityHeaders(h)
	h = middleware.Recover(log)(h)
	h = middleware.AccessLog(log)(h)
	// Why: BodyLimit is outermost so MaxBytesReader gets the server's own ResponseWriter, not the access log wrapper.
	return middleware.BodyLimit(maxBodyBytes)(h)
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
	return o
}

// Why: without a webhook secret nothing Paddle-related is built, so the subscription routes answer 503 and the kit APIs skip the check.
func newSubscription(cfg Config, db *sql.DB, opts Options) (*rest.SubscriptionHandler, *rest.PaddleWebhookHandler, func(http.Handler) http.Handler) {
	if !cfg.SubscriptionEnabled() {
		return nil, nil, func(next http.Handler) http.Handler { return next }
	}
	if err := checkPaddleSettings(cfg); err != nil {
		panic(fmt.Sprintf("app: %v", err))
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
		rest.NewPaddleWebhookHandler(subs, paddle.NewWebhookVerifier(cfg.PaddleWebhookSecret), log),
		middleware.RequireEntitlement(subs, subscription.ProductAIKit, log)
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
