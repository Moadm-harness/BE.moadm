package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
	"github.com/Moadm-harness/BE.moadm/internal/platform/mail"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

const (
	testJWTSecret = "test-jwt-secret-0123456789abcdef-0123456789"
	testKeySecret = "test-key-secret-abcdef0123456789-abcdef0123"
	testBaseURL   = "http://kit.test"
	testFEURL     = "http://fe.test"
	testPassword  = "password-1234"
	catalogV1     = "catalog_v1.json"
	catalogV2     = "catalog_v2.json"
)

var (
	startTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	emailSeq  atomic.Int64

	answersPy   = map[string][]string{"tool": {"claude"}, "lang": {"py"}}
	answersGo   = map[string][]string{"tool": {"claude"}, "lang": {"go"}, "go_detail": {"testing"}}
	answersRich = map[string][]string{"tool": {"codex"}, "lang": {"go", "py"}, "go_detail": {"testing"}, "extras": {"opt-a", "opt-b", "opt-trigger", "opt-nocodex"}}
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type envOptions struct {
	cors     []string
	limiter  *hash.Limiter
	hashWait time.Duration
	logs     io.Writer
	paddle   usecase.PaddleGateway
}

type envOption func(*envOptions)

func withCORS(origins ...string) envOption {
	return func(o *envOptions) { o.cors = origins }
}

func withLimiter(l *hash.Limiter, wait time.Duration) envOption {
	return func(o *envOptions) { o.limiter, o.hashWait = l, wait }
}

func withLogs(w io.Writer) envOption {
	return func(o *envOptions) { o.logs = w }
}

// fakeMailer records mail instead of sending it, so a test can read the verification link.
type fakeMailer struct {
	mu   sync.Mutex
	msgs []mail.Message
	err  error
}

func (m *fakeMailer) Send(_ context.Context, msg mail.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.msgs = append(m.msgs, msg)
	return nil
}

func (m *fakeMailer) sent() []mail.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]mail.Message(nil), m.msgs...)
}

func (m *fakeMailer) failWith(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

// tokenFor returns the verification token in the newest mail to the address.
func (m *fakeMailer) tokenFor(to string) string {
	msgs := m.sent()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].To != to {
			continue
		}
		_, rest, ok := strings.Cut(msgs[i].Body, "?token=")
		if !ok {
			return ""
		}
		token, _, _ := strings.Cut(rest, "\n")
		return token
	}
	return ""
}

type testEnv struct {
	t      *testing.T
	db     *sql.DB
	clock  *fakeClock
	cfg    app.Config
	opts   app.Options
	h      http.Handler
	mailer *fakeMailer
}

func loadCatalog(t *testing.T, name string) *survey.Survey {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "domain", "survey", "testdata", name))
	if err != nil {
		t.Fatalf("read catalog %s: %v", name, err)
	}
	s, err := survey.Parse(data)
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	if s == nil {
		t.Fatalf("Parse(%s) returned a nil survey", name)
	}
	return s
}

func newEnv(t *testing.T, options ...envOption) *testEnv {
	t.Helper()
	o := envOptions{limiter: hash.NewLimiter(8), hashWait: 5 * time.Second, logs: io.Discard}
	for _, apply := range options {
		apply(&o)
	}
	if o.paddle == nil {
		o.paddle = &fakeGateway{}
	}
	dbPath := filepath.Join(t.TempDir(), "moadm.db")
	db, err := app.OpenDatabase(context.Background(), dbPath, app.EmbeddedMigrations())
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	if db == nil {
		t.Fatal("OpenDatabase returned a nil *sql.DB")
	}
	t.Cleanup(func() { _ = db.Close() })

	e := &testEnv{t: t, db: db, clock: &fakeClock{now: startTime}, mailer: &fakeMailer{}}
	e.cfg = app.Config{
		Port:                8080,
		DBPath:              dbPath,
		JWTSecret:           testJWTSecret,
		KeyEncryptionSecret: testKeySecret,
		PublicBaseURL:       testBaseURL,
		CORSAllowedOrigins:  o.cors,
		FEBaseURL:           testFEURL,

		PaddleAPIKey:         testSubPaddleKey,
		PaddleWebhookSecret:  testPaddleHookKey,
		PaddlePriceIDMonthly: testMonthlyPrice,
		PaddlePriceIDYearly:  testYearlyPrice,
	}
	e.opts = app.Options{
		Survey:          loadCatalog(t, catalogV1),
		Clock:           e.clock,
		BcryptCost:      bcrypt.MinCost,
		HashLimiter:     o.limiter,
		HashWaitTimeout: o.hashWait,
		Rand:            rand.Reader,
		Logger:          slog.New(slog.NewTextHandler(o.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		MigrationsFS:    app.EmbeddedMigrations(),
		Mailer:          e.mailer,
		PaddleGateway:   o.paddle,
	}
	e.h = app.NewHandler(e.cfg, db, e.opts)
	if e.h == nil {
		t.Fatal("NewHandler returned a nil handler")
	}
	return e
}

// variant rebuilds the handler on the same DB and clock, as a server restart would.
func (e *testEnv) variant(catalog string, mutate func(*app.Config)) *testEnv {
	e.t.Helper()
	v := *e
	if catalog != "" {
		v.opts.Survey = loadCatalog(e.t, catalog)
	}
	if mutate != nil {
		mutate(&v.cfg)
	}
	v.h = app.NewHandler(v.cfg, v.db, v.opts)
	if v.h == nil {
		e.t.Fatal("NewHandler returned a nil handler")
	}
	return &v
}

type response struct {
	Code   int
	Header http.Header
	Body   []byte
}

func (r *response) String() string {
	return fmt.Sprintf("%d %s", r.Code, r.Body)
}

func (r *response) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		t.Fatalf("decode response %s: %v", r, err)
	}
}

func (r *response) errorCode() string {
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(r.Body, &body)
	return body.Code
}

func toBody(body any) io.Reader {
	switch b := body.(type) {
	case nil:
		return nil
	case string:
		return strings.NewReader(b)
	case []byte:
		return bytes.NewReader(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			panic(fmt.Sprintf("marshal test body: %v", err))
		}
		return bytes.NewReader(data)
	}
}

// do is safe to call from goroutines: it never calls t.Fatal.
func (e *testEnv) do(method, path, auth string, body any, headers ...string) *response {
	r := toBody(body)
	req := httptest.NewRequest(method, path, r)
	if r != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return &response{Code: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
}

func bearer(token string) string {
	return "Bearer " + token
}

func expectStatus(t *testing.T, r *response, status int) {
	t.Helper()
	if r.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", r.Code, status, r.Body)
	}
}

func expectError(t *testing.T, r *response, status int, code string) {
	t.Helper()
	if r.Code != status || r.errorCode() != code {
		t.Errorf("response = %s, want %d %s", r, status, code)
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func uniqueEmail() string {
	return fmt.Sprintf("user%d@example.com", emailSeq.Add(1))
}

type account struct {
	ID    string
	Email string
	Token string
}

func (e *testEnv) signup(email, password string) *response {
	return e.do(http.MethodPost, "/v1/auth/signup", "", map[string]string{"email": email, "password": password})
}

func (e *testEnv) login(email, password string) *response {
	return e.do(http.MethodPost, "/v1/auth/login", "", map[string]string{"email": email, "password": password})
}

// verifyEmail opens the link of the newest verification mail sent to email, through the real endpoint.
func (e *testEnv) verifyEmail(email string) *response {
	e.t.Helper()
	return e.do(http.MethodPost, "/v1/auth/verify-email", "", map[string]string{"token": e.mailer.tokenFor(email)})
}

// newAccount returns a signed-in account with one active subscription, because the kit save, update, connection, and remote APIs need one.
func (e *testEnv) newAccount() account {
	e.t.Helper()
	acc := e.newAccountWithoutSubscription()
	e.insertSubscription(acc.ID, storedSub{paddleID: "sub_" + acc.ID, status: "active"})
	return acc
}

type reasonView struct {
	QuestionID string `json:"questionId,omitempty"`
	OptionID   string `json:"optionId,omitempty"`
	RuleID     string `json:"ruleId,omitempty"`
}

type fragmentView struct {
	ID          string       `json:"id"`
	Category    string       `json:"category"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Mode        string       `json:"mode"`
	Reasons     []reasonView `json:"reasons"`
}

type ruleView struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

type compositionView struct {
	Tool          string         `json:"tool"`
	SurveyVersion string         `json:"surveyVersion"`
	Fragments     []fragmentView `json:"fragments"`
	AppliedRules  []ruleView     `json:"appliedRules"`
	Warnings      []string       `json:"warnings"`
}

// normalized treats nil and empty slices as equal so DeepEqual compares content only.
func (c compositionView) normalized() compositionView {
	out := c
	out.Fragments = make([]fragmentView, 0, len(c.Fragments))
	for _, f := range c.Fragments {
		f.Reasons = append([]reasonView{}, f.Reasons...)
		out.Fragments = append(out.Fragments, f)
	}
	out.AppliedRules = append([]ruleView{}, c.AppliedRules...)
	out.Warnings = append([]string{}, c.Warnings...)
	return out
}

func sameComposition(a, b compositionView) bool {
	return reflect.DeepEqual(a.normalized(), b.normalized())
}

func (c compositionView) fragmentIDs() []string {
	ids := make([]string, 0, len(c.Fragments))
	for _, f := range c.Fragments {
		ids = append(ids, f.ID)
	}
	return ids
}

type kitView struct {
	KitID     string `json:"kitId"`
	Name      string `json:"name"`
	Version   int    `json:"version"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	compositionView
}

func kitBody(name any, answers map[string][]string) map[string]any {
	body := map[string]any{"answers": answers}
	if name != nil {
		body["name"] = name
	}
	return body
}

func (e *testEnv) preview(acc account, answers map[string][]string) compositionView {
	e.t.Helper()
	r := e.do(http.MethodPost, "/v1/kits/preview", bearer(acc.Token), map[string]any{"answers": answers})
	expectStatus(e.t, r, http.StatusOK)
	var c compositionView
	r.decode(e.t, &c)
	return c
}

func (e *testEnv) saveKitResponse(acc account, name any, answers map[string][]string) *response {
	return e.do(http.MethodPost, "/v1/kits", bearer(acc.Token), kitBody(name, answers))
}

func (e *testEnv) saveKit(acc account, name any, answers map[string][]string) kitView {
	e.t.Helper()
	r := e.saveKitResponse(acc, name, answers)
	expectStatus(e.t, r, http.StatusCreated)
	var k kitView
	r.decode(e.t, &k)
	if k.KitID == "" {
		e.t.Fatalf("saved kit has empty kitId: %s", r)
	}
	return k
}

func (e *testEnv) getKit(acc account, kitID string) *response {
	return e.do(http.MethodGet, "/v1/kits/"+kitID, bearer(acc.Token), nil)
}

type connectionView struct {
	ManifestURL string `json:"manifestUrl"`
	AccountKey  string `json:"accountKey"`
	KeyPrefix   string `json:"keyPrefix"`
	Command     string `json:"command"`
	Prompt      string `json:"prompt"`
}

func (e *testEnv) connectResponse(acc account, kitID string) *response {
	return e.do(http.MethodPost, "/v1/kits/"+kitID+"/connection", bearer(acc.Token), nil)
}

func (e *testEnv) connect(acc account, kitID string) connectionView {
	e.t.Helper()
	r := e.connectResponse(acc, kitID)
	expectStatus(e.t, r, http.StatusOK)
	var c connectionView
	r.decode(e.t, &c)
	if c.AccountKey == "" {
		e.t.Fatalf("connection returned an empty accountKey: %s", r)
	}
	return c
}

func (e *testEnv) rotateKey(acc account) string {
	e.t.Helper()
	r := e.do(http.MethodPost, "/v1/account/key", bearer(acc.Token), nil)
	expectStatus(e.t, r, http.StatusCreated)
	var body struct {
		AccountKey string `json:"accountKey"`
	}
	r.decode(e.t, &body)
	if body.AccountKey == "" {
		e.t.Fatalf("rotate returned an empty accountKey: %s", r)
	}
	return body.AccountKey
}

type remoteFragment struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Mode        string `json:"mode"`
	Instruction string `json:"instruction"`
}

type remoteView struct {
	KitID         string           `json:"kitId"`
	Name          string           `json:"name"`
	Tool          string           `json:"tool"`
	Version       int              `json:"version"`
	SurveyVersion string           `json:"surveyVersion"`
	UpdatedAt     string           `json:"updatedAt"`
	Fragments     []remoteFragment `json:"fragments"`
	Warnings      []string         `json:"warnings"`
}

func (e *testEnv) remote(key, kitID string) *response {
	return e.do(http.MethodGet, "/v1/remote/kits/"+kitID, bearer(key), nil)
}

func (e *testEnv) remoteKit(key, kitID string) remoteView {
	e.t.Helper()
	r := e.remote(key, kitID)
	expectStatus(e.t, r, http.StatusOK)
	var v remoteView
	r.decode(e.t, &v)
	return v
}

func (e *testEnv) count(query string, args ...any) int {
	e.t.Helper()
	return countRows(e.t, e.db, query, args...)
}

func fragmentFromCatalog(t *testing.T, s *survey.Survey, id string) survey.Fragment {
	t.Helper()
	for _, f := range s.Fragments {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("fragment %s not in catalog", id)
	return survey.Fragment{}
}

// runConcurrently starts every fn at the same signal and waits for all of them.
func runConcurrently(fns ...func()) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn()
		}()
	}
	close(start)
	wg.Wait()
}

const concurrencyRounds = 10
