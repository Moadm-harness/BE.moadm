package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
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

	testPaddleAPIKey        = "test-paddle-api-key-0123456789abcdef-01"
	testPaddleWebhookSecret = "test-paddle-webhook-secret-0123456789ab"
	testPaddleAPIBase       = "http://127.0.0.1:1"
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
	maxFile  int64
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

	storageDir string
	payment    *fakePayment
	fetcher    *fakeFetcher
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
	e.storageDir = t.TempDir()
	e.payment = &fakePayment{secret: testPaddleWebhookSecret}
	e.fetcher = &fakeFetcher{}
	e.cfg = app.Config{
		Port:                8080,
		DBPath:              dbPath,
		JWTSecret:           testJWTSecret,
		KeyEncryptionSecret: testKeySecret,
		PublicBaseURL:       testBaseURL,
		CORSAllowedOrigins:  o.cors,
		FEBaseURL:           testFEURL,
		StorageDir:          e.storageDir,
		PaddleAPIKey:        testPaddleAPIKey,
		PaddleEnv:           app.PaddleEnvSandbox,
		PaddleBaseURL:       testPaddleAPIBase,
		PaddleWebhookSecret: testPaddleWebhookSecret,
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
		RepoFetcher:     e.fetcher,
		Payment:         e.payment,
		MaxFileBytes:    o.maxFile,
	}
	if o.paddle != nil {
		e.enableSubscription(o.paddle)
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

func (e *testEnv) newAccount() account {
	e.t.Helper()
	email := uniqueEmail()
	r := e.signup(email, testPassword)
	expectStatus(e.t, r, http.StatusCreated)
	var created struct {
		AccountID string `json:"accountId"`
	}
	r.decode(e.t, &created)
	expectStatus(e.t, e.verifyEmail(email), http.StatusOK)
	l := e.login(email, testPassword)
	expectStatus(e.t, l, http.StatusOK)
	var tok struct {
		AccessToken string `json:"accessToken"`
	}
	l.decode(e.t, &tok)
	if created.AccountID == "" || tok.AccessToken == "" {
		e.t.Fatalf("signup/login returned empty accountId or accessToken")
	}
	acc := account{ID: created.AccountID, Email: email, Token: tok.AccessToken}
	if e.cfg.SubscriptionEnabled() {
		e.insertSubscription(acc.ID, storedSub{paddleID: "sub_" + acc.ID, status: "active"})
	}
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

// ---- Marketplace (presets, purchases, downloads) ----

const (
	missingPresetID  = "3f0c9a1e-7b2d-4c5e-8f6a-9b0c1d2e3f4a"
	webhookPath      = "/v1/webhooks/paddle"
	webhookSigHeader = "Paddle-Signature"
)

func withMaxFileBytes(n int64) envOption {
	return func(o *envOptions) { o.maxFile = n }
}

// fakePayment is a PaymentProvider with its own simple signature: "fake=" + hex(sha256(secret + body)).
type fakePayment struct {
	secret string
	mu     sync.Mutex
	calls  int
	seq    int
	fail   bool
}

func (p *fakePayment) CreateTransaction(_ context.Context, _ purchase.PaymentRequest) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.fail {
		return "", errors.New("fake payment: provider unavailable")
	}
	p.seq++
	return fmt.Sprintf("txn_fake_%d", p.seq), nil
}

func (p *fakePayment) ParseWebhook(signature string, rawBody []byte) (purchase.PaymentEvent, error) {
	if signature == "" || !hmac.Equal([]byte(signature), []byte(p.sign(rawBody))) {
		return purchase.PaymentEvent{}, purchase.ErrInvalidSignature
	}
	var b webhookBody
	if err := json.Unmarshal(rawBody, &b); err != nil || b.EventID == "" {
		return purchase.PaymentEvent{Kind: purchase.EventIgnored}, nil
	}
	kind := purchase.EventIgnored
	switch b.Kind {
	case "paid":
		kind = purchase.EventPaid
	case "refunded":
		kind = purchase.EventRefunded
	}
	return purchase.PaymentEvent{ID: b.EventID, Kind: kind, TransactionID: b.TransactionID}, nil
}

func (p *fakePayment) sign(body []byte) string {
	sum := sha256.Sum256(append([]byte(p.secret), body...))
	return "fake=" + hex.EncodeToString(sum[:])
}

func (p *fakePayment) setFail(fail bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail = fail
}

func (p *fakePayment) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

type webhookBody struct {
	EventID       string `json:"eventId"`
	Kind          string `json:"kind"`
	TransactionID string `json:"transactionId"`
}

// fakeFetcher stands in for GitHub: it records every request and returns the configured body or error.
type fakeFetcher struct {
	mu    sync.Mutex
	calls []preset.RepoSource
	body  []byte
	err   error
}

func (f *fakeFetcher) Fetch(_ context.Context, src preset.RepoSource) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, src)
	if f.err != nil {
		return nil, f.err
	}
	return io.NopCloser(bytes.NewReader(f.body)), nil
}

func (f *fakeFetcher) respond(body []byte, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.body, f.err = body, err
}

func (f *fakeFetcher) sources() []preset.RepoSource {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// makeZip returns a small valid zip whose content depends on label, so two versions differ byte for byte.
func makeZip(t *testing.T, label string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"README.md", "rules/main.md"} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := f.Write([]byte(name + ": preset " + label)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// makeStoredZip returns a valid zip with one uncompressed entry of n random bytes, so its size is above n.
func makeStoredZip(t *testing.T, n int) []byte {
	t.Helper()
	payload := make([]byte, n)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("random payload: %v", err)
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.CreateHeader(&zip.FileHeader{Name: "big.bin", Method: zip.Store})
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := f.Write(payload); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// doMultipart sends fields (in key order) and, when file is not nil, a "file" part. It never calls t.Fatal.
func (e *testEnv) doMultipart(method, path, auth string, fields map[string]string, file []byte) *response {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if err := w.WriteField(k, fields[k]); err != nil {
			panic(fmt.Sprintf("multipart field %s: %v", k, err))
		}
	}
	if file != nil {
		fw, err := w.CreateFormFile("file", "preset.zip")
		if err != nil {
			panic(fmt.Sprintf("multipart file: %v", err))
		}
		if _, err := fw.Write(file); err != nil {
			panic(fmt.Sprintf("multipart file write: %v", err))
		}
	}
	if err := w.Close(); err != nil {
		panic(fmt.Sprintf("multipart close: %v", err))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return &response{Code: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
}

func zipFields(title string, priceKrw int64) map[string]string {
	return map[string]string{
		"title":       title,
		"description": "설명: " + title,
		"priceKrw":    fmt.Sprint(priceKrw),
		"sourceType":  "zip",
	}
}

func gitFields(title, repoURL string) map[string]string {
	return map[string]string{
		"title":       title,
		"description": "설명: " + title,
		"priceKrw":    "0",
		"sourceType":  "git",
		"repoUrl":     repoURL,
	}
}

type presetView struct {
	PresetID    string `json:"presetId"`
	SellerID    string `json:"sellerId"`
	Title       string `json:"title"`
	Description string `json:"description"`
	PriceKrw    int64  `json:"priceKrw"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type latestVersionView struct {
	VersionID    string  `json:"versionId"`
	Status       string  `json:"status"`
	RejectReason *string `json:"rejectReason"`
	SourceType   string  `json:"sourceType"`
	CreatedAt    string  `json:"createdAt"`
}

type myPresetView struct {
	presetView
	Listed            bool              `json:"listed"`
	ApprovedVersionID *string           `json:"approvedVersionId"`
	LatestVersion     latestVersionView `json:"latestVersion"`
}

type versionView struct {
	VersionID    string  `json:"versionId"`
	PresetID     string  `json:"presetId"`
	SourceType   string  `json:"sourceType"`
	Status       string  `json:"status"`
	RejectReason *string `json:"rejectReason"`
}

type purchaseView struct {
	PurchaseID          string  `json:"purchaseId"`
	PresetID            string  `json:"presetId"`
	AmountKrw           int64   `json:"amountKrw"`
	Status              string  `json:"status"`
	PaddleTransactionID *string `json:"paddleTransactionId"`
	CreatedAt           string  `json:"createdAt"`
}

// makeAdmin sets accounts.is_admin directly, as the README tells operators to do.
func (e *testEnv) makeAdmin(acc account) {
	e.t.Helper()
	if _, err := e.db.Exec(`UPDATE accounts SET is_admin = 1 WHERE id = ?`, acc.ID); err != nil {
		e.t.Fatalf("make admin %s: %v", acc.ID, err)
	}
}

func (e *testEnv) newAdmin() account {
	e.t.Helper()
	acc := e.newAccount()
	e.makeAdmin(acc)
	return acc
}

func (e *testEnv) createPresetResponse(acc account, fields map[string]string, file []byte) *response {
	return e.doMultipart(http.MethodPost, "/v1/presets", bearer(acc.Token), fields, file)
}

func decodeMyPreset(t *testing.T, r *response) myPresetView {
	t.Helper()
	var p myPresetView
	r.decode(t, &p)
	if p.PresetID == "" || p.LatestVersion.VersionID == "" {
		t.Fatalf("preset response has empty presetId or latestVersion.versionId: %s", r)
	}
	return p
}

func (e *testEnv) createZipPreset(acc account, priceKrw int64, zipBody []byte) myPresetView {
	e.t.Helper()
	r := e.createPresetResponse(acc, zipFields("프리셋", priceKrw), zipBody)
	expectStatus(e.t, r, http.StatusCreated)
	return decodeMyPreset(e.t, r)
}

func (e *testEnv) submitVersionResponse(acc account, presetID string, fields map[string]string, file []byte) *response {
	return e.doMultipart(http.MethodPost, "/v1/presets/"+presetID+"/versions", bearer(acc.Token), fields, file)
}

func (e *testEnv) submitZipVersion(acc account, presetID string, zipBody []byte) myPresetView {
	e.t.Helper()
	r := e.submitVersionResponse(acc, presetID, map[string]string{"sourceType": "zip"}, zipBody)
	expectStatus(e.t, r, http.StatusCreated)
	return decodeMyPreset(e.t, r)
}

func (e *testEnv) reviewResponse(admin account, versionID, action string, body any) *response {
	return e.do(http.MethodPost, "/v1/admin/preset-versions/"+versionID+"/"+action, bearer(admin.Token), body)
}

func (e *testEnv) approve(admin account, versionID string) versionView {
	e.t.Helper()
	r := e.reviewResponse(admin, versionID, "approve", nil)
	expectStatus(e.t, r, http.StatusOK)
	var v versionView
	r.decode(e.t, &v)
	return v
}

func (e *testEnv) reject(admin account, versionID, reason string) versionView {
	e.t.Helper()
	r := e.reviewResponse(admin, versionID, "reject", map[string]string{"reason": reason})
	expectStatus(e.t, r, http.StatusOK)
	var v versionView
	r.decode(e.t, &v)
	return v
}

// publishPreset creates a zip preset and approves its first version.
func (e *testEnv) publishPreset(seller, admin account, priceKrw int64, zipBody []byte) myPresetView {
	e.t.Helper()
	p := e.createZipPreset(seller, priceKrw, zipBody)
	e.approve(admin, p.LatestVersion.VersionID)
	return p
}

func (e *testEnv) patchPreset(acc account, presetID string, body any) *response {
	return e.do(http.MethodPatch, "/v1/presets/"+presetID, bearer(acc.Token), body)
}

func (e *testEnv) deletePreset(acc account, presetID string) *response {
	return e.do(http.MethodDelete, "/v1/presets/"+presetID, bearer(acc.Token), nil)
}

func (e *testEnv) getPublicPreset(presetID string) *response {
	return e.do(http.MethodGet, "/v1/presets/"+presetID, "", nil)
}

// publicIDs returns the ids on the first public list page (limit 100).
func (e *testEnv) publicIDs() []string {
	e.t.Helper()
	r := e.do(http.MethodGet, "/v1/presets?limit=100", "", nil)
	expectStatus(e.t, r, http.StatusOK)
	var body struct {
		Presets []presetView `json:"presets"`
	}
	r.decode(e.t, &body)
	ids := make([]string, 0, len(body.Presets))
	for _, p := range body.Presets {
		ids = append(ids, p.PresetID)
	}
	return ids
}

func (e *testEnv) myPresets(acc account) []myPresetView {
	e.t.Helper()
	r := e.do(http.MethodGet, "/v1/account/presets?limit=100", bearer(acc.Token), nil)
	expectStatus(e.t, r, http.StatusOK)
	var body struct {
		Presets []myPresetView `json:"presets"`
	}
	r.decode(e.t, &body)
	return body.Presets
}

func (e *testEnv) purchaseResponse(acc account, presetID string) *response {
	return e.do(http.MethodPost, "/v1/presets/"+presetID+"/purchases", bearer(acc.Token), nil)
}

func (e *testEnv) purchase(acc account, presetID string, wantStatus int) purchaseView {
	e.t.Helper()
	r := e.purchaseResponse(acc, presetID)
	expectStatus(e.t, r, wantStatus)
	var p purchaseView
	r.decode(e.t, &p)
	if p.PurchaseID == "" {
		e.t.Fatalf("purchase response has empty purchaseId: %s", r)
	}
	return p
}

func (e *testEnv) myPurchases(acc account) []purchaseView {
	e.t.Helper()
	r := e.do(http.MethodGet, "/v1/account/purchases?limit=100", bearer(acc.Token), nil)
	expectStatus(e.t, r, http.StatusOK)
	var body struct {
		Purchases []purchaseView `json:"purchases"`
	}
	r.decode(e.t, &body)
	return body.Purchases
}

func (e *testEnv) purchaseStatus(acc account, purchaseID string) string {
	e.t.Helper()
	for _, p := range e.myPurchases(acc) {
		if p.PurchaseID == purchaseID {
			return p.Status
		}
	}
	e.t.Fatalf("purchase %s not in the purchase list of %s", purchaseID, acc.ID)
	return ""
}

func (e *testEnv) download(acc account, presetID string) *response {
	return e.do(http.MethodGet, "/v1/presets/"+presetID+"/download", bearer(acc.Token), nil)
}

func (e *testEnv) webhookResponse(body []byte, signature string) *response {
	if signature == "" {
		return e.do(http.MethodPost, webhookPath, "", body)
	}
	return e.do(http.MethodPost, webhookPath, "", body, webhookSigHeader, signature)
}

func webhookPayload(eventID, kind, transactionID string) []byte {
	data, err := json.Marshal(webhookBody{EventID: eventID, Kind: kind, TransactionID: transactionID})
	if err != nil {
		panic(fmt.Sprintf("marshal webhook body: %v", err))
	}
	return data
}

// sendEvent posts a correctly signed webhook event.
func (e *testEnv) sendEvent(eventID, kind, transactionID string) *response {
	body := webhookPayload(eventID, kind, transactionID)
	return e.webhookResponse(body, e.payment.sign(body))
}

// storedFileCount counts regular files under the storage folder, temporary ones included.
func storedFileCount(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			n++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk storage dir: %v", err)
	}
	return n
}

func expectZipBody(t *testing.T, r *response, want []byte) {
	t.Helper()
	if r.Code != http.StatusOK {
		t.Fatalf("download = %s, want 200", r)
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/zip" {
		t.Errorf("Content-Type = %q, want application/zip", ct)
	}
	if cd := r.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Errorf("Content-Disposition = %q, want attachment", cd)
	}
	if !bytes.Equal(r.Body, want) {
		t.Errorf("download body (%d bytes) differs from the expected zip (%d bytes)", len(r.Body), len(want))
	}
}
