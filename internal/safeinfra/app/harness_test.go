package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/app"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/config"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/mail"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/store"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/subscription"
)

const (
	publicBaseURL = "http://safeinfra.test"
	feBaseURL     = "http://fe.test"
	redirectURI   = "http://127.0.0.1:33418/callback"
	testRegion    = "ap-northeast-2"
	testAccessKey = "AKIAIOSFODNN7EXAMPLE"
	testSecret    = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	testAccountID = "123456789012"
	testState     = "state-1"
)

var (
	pkceVerifier   = strings.Repeat("v", 20) + strings.Repeat("9", 30)
	readTools      = []string{"aws_list_ec2_instances", "aws_get_ec2_instance", "aws_list_s3_buckets", "aws_get_s3_bucket", "aws_list_rds_instances", "aws_get_rds_instance", "aws_list_vpcs", "aws_get_vpc", "aws_list_subnets", "aws_get_subnet", "aws_list_security_groups", "aws_get_security_group"}
	criticalTools  = []string{"aws_terminate_ec2_instance", "aws_delete_s3_bucket", "aws_delete_rds_instance", "aws_delete_security_group"}
	resourceMetaRe = regexp.MustCompile(`resource_metadata="([^"]+)"`)
)

// ---- fakes ----

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

// The base is the real time so that SDK-side expiry checks agree with the fake clock.
func newFakeClock() *fakeClock { return &fakeClock{now: time.Now().Truncate(time.Second)} }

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

type fakeMailer struct {
	mu   sync.Mutex
	msgs []mail.Message
}

func (m *fakeMailer) Send(_ context.Context, msg mail.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.msgs = append(m.msgs, msg)
	return nil
}

func (m *fakeMailer) sent() []mail.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.msgs)
}

type denyAll struct{}

func (denyAll) Allow(context.Context, string, string) (bool, error) { return false, nil }

// fakeAWS is the provider fake. Every call (STS, Open, session) is counted.
type fakeAWS struct {
	mu            sync.Mutex
	validateErr   error
	callErr       error
	validateCalls int
	openCalls     int
	sessionCalls  int
	opened        []openArgs

	ec2     []cloud.EC2Instance
	s3      []cloud.S3Bucket
	rds     []cloud.RDSInstance
	vpcs    []cloud.VPC
	subnets []cloud.Subnet
	groups  []cloud.SecurityGroup

	tags       map[string]map[string]string
	tagCalls   []tagCall
	startCalls []string
}

func newFakeAWS() *fakeAWS {
	f := &fakeAWS{}
	for i := range 120 {
		f.ec2 = append(f.ec2, cloud.EC2Instance{ID: fmt.Sprintf("i-%017x", i+1), Name: fmt.Sprintf("web-%d", i+1),
			State: "running", InstanceType: "t3.micro", PrivateIP: "10.0.0.1", VPCID: "vpc-00000001"})
	}
	for i := range 3 {
		n := i + 1
		f.s3 = append(f.s3, cloud.S3Bucket{Name: fmt.Sprintf("bucket-%d", n), Region: testRegion,
			CreatedAt: time.Date(2024, 1, n, 0, 0, 0, 0, time.UTC)})
		f.rds = append(f.rds, cloud.RDSInstance{ID: fmt.Sprintf("db-%d", n), Engine: "postgres", Status: "available",
			InstanceClass: "db.t3.micro", Endpoint: fmt.Sprintf("db-%d.example.rds.amazonaws.com", n), Port: 5432})
		f.vpcs = append(f.vpcs, cloud.VPC{ID: fmt.Sprintf("vpc-%08x", n), Name: fmt.Sprintf("vpc-%d", n),
			CIDRBlock: fmt.Sprintf("10.%d.0.0/16", n), State: "available"})
		f.subnets = append(f.subnets, cloud.Subnet{ID: fmt.Sprintf("subnet-%08x", n), Name: fmt.Sprintf("subnet-%d", n),
			VPCID: "vpc-00000001", CIDRBlock: fmt.Sprintf("10.1.%d.0/24", n), AvailabilityZone: "ap-northeast-2a", State: "available"})
		f.groups = append(f.groups, cloud.SecurityGroup{ID: fmt.Sprintf("sg-%08x", n), Name: fmt.Sprintf("group-%d", n),
			VPCID: "vpc-00000001"})
	}
	return f
}

func (f *fakeAWS) ValidateCredential(_ context.Context, _ cloud.Credentials) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.validateCalls++
	if f.validateErr != nil {
		return "", f.validateErr
	}
	return testAccountID, nil
}

type openArgs struct {
	cred   cloud.Credentials
	region string
}

func (f *fakeAWS) Open(_ context.Context, cred cloud.Credentials, region string) (cloud.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.openCalls++
	f.opened = append(f.opened, openArgs{cred: cred, region: region})
	return &fakeSession{f: f}, nil
}

func (f *fakeAWS) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validateCalls + f.openCalls + f.sessionCalls
}

func (f *fakeAWS) validations() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validateCalls
}

func (f *fakeAWS) openedWith() []openArgs {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.opened)
}

func (f *fakeAWS) setValidateErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.validateErr = err
}

func (f *fakeAWS) setCallErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callErr = err
}

func (f *fakeAWS) enter() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessionCalls++
	return f.callErr
}

// fakePage treats Token as an item offset; this is enough to check how the MCP layer passes cursors.
func fakePage[T any](all []T, req cloud.PageReq) ([]T, *cloud.PageNext, error) {
	if req.Limit < 1 {
		return nil, nil, fmt.Errorf("fake: limit %d passed to provider", req.Limit)
	}
	start := req.Skip
	if req.Token != "" {
		n, err := strconv.Atoi(req.Token)
		if err != nil {
			return nil, nil, fmt.Errorf("fake: bad token %q", req.Token)
		}
		start += n
	}
	start = min(start, len(all))
	end := min(start+req.Limit, len(all))
	var next *cloud.PageNext
	if end < len(all) {
		next = &cloud.PageNext{Token: strconv.Itoa(end)}
	}
	return slices.Clone(all[start:end]), next, nil
}

func fakeGet[T any](all []T, id string, idOf func(T) string) (T, error) {
	for _, item := range all {
		if idOf(item) == id {
			return item, nil
		}
	}
	var zero T
	return zero, &cloud.Error{Code: cloud.CodeNotFound, Message: "resource " + id + " does not exist"}
}

type fakeSession struct{ f *fakeAWS }

func (s *fakeSession) ListEC2Instances(_ context.Context, r cloud.PageReq) ([]cloud.EC2Instance, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.ec2, r)
}

func (s *fakeSession) GetEC2Instance(_ context.Context, id string) (cloud.EC2Instance, error) {
	if err := s.f.enter(); err != nil {
		return cloud.EC2Instance{}, err
	}
	return fakeGet(s.f.ec2, id, func(v cloud.EC2Instance) string { return v.ID })
}

func (s *fakeSession) ListS3Buckets(_ context.Context, r cloud.PageReq) ([]cloud.S3Bucket, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.s3, r)
}

func (s *fakeSession) GetS3Bucket(_ context.Context, name string) (cloud.S3Bucket, error) {
	if err := s.f.enter(); err != nil {
		return cloud.S3Bucket{}, err
	}
	return fakeGet(s.f.s3, name, func(v cloud.S3Bucket) string { return v.Name })
}

func (s *fakeSession) ListRDSInstances(_ context.Context, r cloud.PageReq) ([]cloud.RDSInstance, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.rds, r)
}

func (s *fakeSession) GetRDSInstance(_ context.Context, id string) (cloud.RDSInstance, error) {
	if err := s.f.enter(); err != nil {
		return cloud.RDSInstance{}, err
	}
	return fakeGet(s.f.rds, id, func(v cloud.RDSInstance) string { return v.ID })
}

func (s *fakeSession) ListVPCs(_ context.Context, r cloud.PageReq) ([]cloud.VPC, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.vpcs, r)
}

func (s *fakeSession) GetVPC(_ context.Context, id string) (cloud.VPC, error) {
	if err := s.f.enter(); err != nil {
		return cloud.VPC{}, err
	}
	return fakeGet(s.f.vpcs, id, func(v cloud.VPC) string { return v.ID })
}

func (s *fakeSession) ListSubnets(_ context.Context, r cloud.PageReq) ([]cloud.Subnet, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.subnets, r)
}

func (s *fakeSession) GetSubnet(_ context.Context, id string) (cloud.Subnet, error) {
	if err := s.f.enter(); err != nil {
		return cloud.Subnet{}, err
	}
	return fakeGet(s.f.subnets, id, func(v cloud.Subnet) string { return v.ID })
}

func (s *fakeSession) ListSecurityGroups(_ context.Context, r cloud.PageReq) ([]cloud.SecurityGroup, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.groups, r)
}

func (s *fakeSession) GetSecurityGroup(_ context.Context, id string) (cloud.SecurityGroup, error) {
	if err := s.f.enter(); err != nil {
		return cloud.SecurityGroup{}, err
	}
	return fakeGet(s.f.groups, id, func(v cloud.SecurityGroup) string { return v.ID })
}

// ---- environment ----

type env struct {
	cfg    config.Config
	db     *sql.DB
	clock  *fakeClock
	mailer *fakeMailer
	aws    *fakeAWS
	srv    *httptest.Server
	client *http.Client
}

type envOption func(*app.Deps)

func withSubscription(c subscription.Checker) envOption {
	return func(d *app.Deps) { d.Subscription = c }
}

func newEnv(t *testing.T, opts ...envOption) *env {
	t.Helper()
	path := filepath.Join(t.TempDir(), "safeinfra.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	// Why: Windows keeps the file locked until Close, and TempDir removal would fail.
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatalf("store.Migrate: %v", err)
	}
	e := &env{
		cfg: config.Config{
			Env:           "dev",
			Addr:          ":0",
			PublicBaseURL: publicBaseURL,
			FEBaseURL:     feBaseURL,
			DatabasePath:  path,
			JWTSecret:     []byte(strings.Repeat("j", 32)),
			MasterKey:     []byte("0123456789abcdef0123456789abcdef"),
			MailDriver:    "log",
		},
		db:     db,
		clock:  newFakeClock(),
		mailer: &fakeMailer{},
		aws:    newFakeAWS(),
	}
	deps := app.Deps{
		Clock:        e.clock,
		Mailer:       e.mailer,
		Providers:    map[string]cloud.Provider{"aws": e.aws},
		Subscription: subscription.AlwaysAllow{},
	}
	for _, opt := range opts {
		opt(&deps)
	}
	h, err := app.New(e.cfg, db, deps)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	e.srv = httptest.NewServer(h)
	t.Cleanup(e.srv.Close)
	e.client = &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return e
}

func (e *env) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// ---- HTTP helpers ----

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) String() string { return fmt.Sprintf("status=%d body=%s", r.status, r.body) }

func (r response) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode response: %v; %s", err, r)
	}
}

func (r response) object(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	r.decode(t, &m)
	return m
}

// errCode reads the REST `code` field or the OAuth `error` field.
func (r response) errCode(t *testing.T) string {
	t.Helper()
	var body struct {
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Fatalf("error body is not JSON: %v; %s", err, r)
	}
	if body.Code != "" {
		return body.Code
	}
	return body.Error
}

func expectError(t *testing.T, r response, status int, code string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d; %s", r.status, status, r)
	}
	if got := r.errCode(t); got != code {
		t.Fatalf("error code = %q, want %q; %s", got, code, r)
	}
}

func (e *env) send(t *testing.T, req *http.Request) response {
	t.Helper()
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return response{status: resp.StatusCode, header: resp.Header, body: body}
}

func (e *env) request(t *testing.T, method, path string, body any, bearer string) response {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rd)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return e.send(t, req)
}

func (e *env) postForm(t *testing.T, path string, form url.Values) response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return e.send(t, req)
}

// rawMCP sends one JSON-RPC initialize request to /mcp, for the 401 checks.
func (e *env) rawMCP(t *testing.T, bearer string) response {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"raw","version":"0"}}}`
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return e.send(t, req)
}

func expectBearerChallenge(t *testing.T, r response) string {
	t.Helper()
	if r.status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; %s", r.status, r)
	}
	h := r.header.Get("WWW-Authenticate")
	if !strings.HasPrefix(strings.ToLower(h), "bearer") {
		t.Fatalf("WWW-Authenticate = %q, want a Bearer challenge", h)
	}
	return h
}

// ---- login ----

type browserSession struct {
	access  string
	refresh string
	userID  string
	email   string
}

func (e *env) requestLink(t *testing.T, email string) response {
	t.Helper()
	return e.request(t, http.MethodPost, "/auth/login-links", map[string]any{"email": email}, "")
}

func (e *env) verify(t *testing.T, token string) response {
	t.Helper()
	return e.request(t, http.MethodPost, "/auth/login-links/verify", map[string]any{"token": token}, "")
}

func (e *env) refreshBrowser(t *testing.T, refresh string) response {
	t.Helper()
	return e.request(t, http.MethodPost, "/auth/refresh", map[string]any{"refresh_token": refresh}, "")
}

func extractLinkToken(t *testing.T, body string) string {
	t.Helper()
	re := regexp.MustCompile(regexp.QuoteMeta(feBaseURL+"/auth/verify?") + `[^\s"'<>]+`)
	link := re.FindString(body)
	if link == "" {
		t.Fatalf("mail body has no %s/auth/verify link: %q", feBaseURL, body)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parse link %q: %v", link, err)
	}
	tok := u.Query().Get("token")
	if tok == "" {
		t.Fatalf("link %q has no token", link)
	}
	return tok
}

func (e *env) lastLinkToken(t *testing.T, email string) string {
	t.Helper()
	msgs := e.mailer.sent()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].To == email {
			return extractLinkToken(t, msgs[i].Body)
		}
	}
	t.Fatalf("no mail sent to %s", email)
	return ""
}

type tokenBody struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	User         struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
}

func (e *env) login(t *testing.T, email string) browserSession {
	t.Helper()
	if r := e.requestLink(t, email); r.status != http.StatusAccepted {
		t.Fatalf("request link for %s: %s", email, r)
	}
	r := e.verify(t, e.lastLinkToken(t, email))
	if r.status != http.StatusOK {
		t.Fatalf("verify link for %s: %s", email, r)
	}
	var b tokenBody
	r.decode(t, &b)
	if b.AccessToken == "" || b.RefreshToken == "" || b.User.ID == "" {
		t.Fatalf("verify response is missing tokens or user: %s", r)
	}
	return browserSession{access: b.AccessToken, refresh: b.RefreshToken, userID: b.User.ID, email: email}
}

// ---- credentials ----

func credentialBody(alias, accessKey string) map[string]any {
	return map[string]any{"provider": "aws", "alias": alias, "access_key_id": accessKey, "secret_access_key": testSecret}
}

func (e *env) addCredential(t *testing.T, access, alias string) map[string]any {
	t.Helper()
	r := e.request(t, http.MethodPost, "/cloud-credentials", credentialBody(alias, testAccessKey), access)
	if r.status != http.StatusCreated {
		t.Fatalf("register credential %s: %s", alias, r)
	}
	return r.object(t)
}

func (e *env) listCredentials(t *testing.T, access string) (response, []map[string]any) {
	t.Helper()
	r := e.request(t, http.MethodGet, "/cloud-credentials", nil, access)
	if r.status != http.StatusOK {
		t.Fatalf("list credentials: %s", r)
	}
	var body struct {
		Items []map[string]any `json:"items"`
	}
	r.decode(t, &body)
	return r, body.Items
}

// ---- OAuth ----

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (e *env) registerClient(t *testing.T) string {
	t.Helper()
	r := e.request(t, http.MethodPost, "/oauth/register",
		map[string]any{"redirect_uris": []string{redirectURI}, "client_name": "Test MCP Client"}, "")
	if r.status != http.StatusCreated {
		t.Fatalf("register client: %s", r)
	}
	var body struct {
		ClientID string `json:"client_id"`
	}
	r.decode(t, &body)
	if body.ClientID == "" {
		t.Fatalf("register client: no client_id; %s", r)
	}
	return body.ClientID
}

func authorizeQuery(clientID, redirect string) url.Values {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirect)
	q.Set("code_challenge", pkceChallenge(pkceVerifier))
	q.Set("code_challenge_method", "S256")
	q.Set("state", testState)
	q.Set("scope", "mcp")
	q.Set("resource", publicBaseURL+"/mcp")
	return q
}

func (e *env) authorize(t *testing.T, q url.Values) response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.srv.URL+"/oauth/authorize?"+q.Encode(), nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	return e.send(t, req)
}

func (e *env) startAuthorization(t *testing.T, clientID string) string {
	t.Helper()
	r := e.authorize(t, authorizeQuery(clientID, redirectURI))
	if r.status != http.StatusFound {
		t.Fatalf("authorize: %s", r)
	}
	u, err := url.Parse(r.header.Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	id := u.Query().Get("request_id")
	if id == "" {
		t.Fatalf("Location %q has no request_id", r.header.Get("Location"))
	}
	return id
}

func (e *env) decide(t *testing.T, access, requestID string, approve bool) response {
	t.Helper()
	return e.request(t, http.MethodPost, "/oauth/authorize/requests/"+url.PathEscape(requestID)+"/decision",
		map[string]any{"approve": approve}, access)
}

func redirectURL(t *testing.T, r response) *url.URL {
	t.Helper()
	if r.status != http.StatusOK {
		t.Fatalf("decision: %s", r)
	}
	var body struct {
		RedirectURL string `json:"redirect_url"`
	}
	r.decode(t, &body)
	u, err := url.Parse(body.RedirectURL)
	if err != nil || body.RedirectURL == "" {
		t.Fatalf("redirect_url %q is not a URL: %v", body.RedirectURL, err)
	}
	return u
}

func withoutQuery(u *url.URL) string {
	c := *u
	c.RawQuery = ""
	c.Fragment = ""
	return c.String()
}

func (e *env) approvedCode(t *testing.T, access, clientID string) string {
	t.Helper()
	u := redirectURL(t, e.decide(t, access, e.startAuthorization(t, clientID), true))
	code := u.Query().Get("code")
	if code == "" {
		t.Fatalf("redirect_url %q has no code", u)
	}
	return code
}

func (e *env) exchangeCode(t *testing.T, clientID, code, verifier string) response {
	t.Helper()
	return e.postForm(t, "/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {clientID},
		"code_verifier": {verifier},
		"resource":      {publicBaseURL + "/mcp"},
	})
}

func (e *env) refreshMCP(t *testing.T, clientID, refresh string) response {
	t.Helper()
	return e.postForm(t, "/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refresh},
		"client_id":     {clientID},
		"resource":      {publicBaseURL + "/mcp"},
	})
}

type mcpTokens struct {
	access   string
	refresh  string
	clientID string
}

func decodeTokens(t *testing.T, r response) tokenBody {
	t.Helper()
	if r.status != http.StatusOK {
		t.Fatalf("token: %s", r)
	}
	var b tokenBody
	r.decode(t, &b)
	if b.AccessToken == "" || b.RefreshToken == "" {
		t.Fatalf("token response is missing tokens: %s", r)
	}
	return b
}

func (e *env) mcpLogin(t *testing.T, s browserSession) mcpTokens {
	t.Helper()
	clientID := e.registerClient(t)
	code := e.approvedCode(t, s.access, clientID)
	b := decodeTokens(t, e.exchangeCode(t, clientID, code, pkceVerifier))
	return mcpTokens{access: b.AccessToken, refresh: b.RefreshToken, clientID: clientID}
}

// ---- MCP client ----

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func (e *env) connectMCP(t *testing.T, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "safeinfra-test", Version: "0.0.0"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint:             e.srv.URL + "/mcp",
		HTTPClient:           &http.Client{Transport: bearerTransport{token: token}, Timeout: 30 * time.Second},
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}
	cs, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

type actor struct {
	browser browserSession
	tokens  mcpTokens
	cs      *mcp.ClientSession
}

func (e *env) newActor(t *testing.T, email string, aliases ...string) actor {
	t.Helper()
	s := e.login(t, email)
	for _, a := range aliases {
		e.addCredential(t, s.access, a)
	}
	m := e.mcpLogin(t, s)
	return actor{browser: s, tokens: m, cs: e.connectMCP(t, m.access)}
}

func listToolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	var names []string
	params := &mcp.ListToolsParams{}
	for range 20 {
		res, err := cs.ListTools(context.Background(), params)
		if err != nil {
			t.Fatalf("tools/list: %v", err)
		}
		for _, tool := range res.Tools {
			names = append(names, tool.Name)
		}
		if res.NextCursor == "" {
			return names
		}
		params = &mcp.ListToolsParams{Cursor: res.NextCursor}
	}
	t.Fatal("tools/list did not finish")
	return nil
}

type toolResult struct {
	isError bool
	fields  map[string]json.RawMessage
	all     string
}

func toolArgs(alias string, extra ...any) map[string]any {
	args := map[string]any{"credential_alias": alias, "region": testRegion}
	for i := 0; i+1 < len(extra); i += 2 {
		args[extra[i].(string)] = extra[i+1]
	}
	return args
}

// callTool fails the test on a protocol error: tool errors must come back as isError results.
func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) toolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("tools/call %s: protocol error %v; want a tool result", name, err)
	}
	all, _ := json.Marshal(res)
	var raw []byte
	if res.StructuredContent != nil {
		raw, _ = json.Marshal(res.StructuredContent)
	} else {
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				raw = []byte(tc.Text)
				break
			}
		}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("tools/call %s: result is not a JSON object: %q", name, raw)
	}
	return toolResult{isError: res.IsError, fields: fields, all: string(all)}
}

func (r toolResult) str(key string) string {
	var s string
	_ = json.Unmarshal(r.fields[key], &s)
	return s
}

func expectToolError(t *testing.T, r toolResult, code string) {
	t.Helper()
	if !r.isError || r.str("code") != code {
		t.Fatalf("result isError=%v code=%q, want isError=true code=%q; %s", r.isError, r.str("code"), code, r.all)
	}
	if r.str("message") == "" {
		t.Fatalf("error result has no message; %s", r.all)
	}
}

func expectToolOK(t *testing.T, r toolResult) {
	t.Helper()
	if r.isError {
		t.Fatalf("result isError=true, want success; %s", r.all)
	}
}

// listPage returns the item ids (by idKey) and the next cursor; null is reported as ok=false.
func listPage(t *testing.T, r toolResult, idKey string) (ids []string, cursor string, hasNext bool) {
	t.Helper()
	expectToolOK(t, r)
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(r.fields["items"], &items); err != nil {
		t.Fatalf("items is not an array: %v; %s", err, r.all)
	}
	for _, it := range items {
		var id string
		_ = json.Unmarshal(it[idKey], &id)
		ids = append(ids, id)
	}
	raw, ok := r.fields["next_cursor"]
	if !ok {
		t.Fatalf("next_cursor is missing; want a string or null; %s", r.all)
	}
	if string(raw) == "null" {
		return ids, "", false
	}
	if err := json.Unmarshal(raw, &cursor); err != nil || cursor == "" {
		t.Fatalf("next_cursor = %s, want a non-empty string or null", raw)
	}
	return ids, cursor, true
}

// ---- log capture ----

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureLogs sends the slog default logger, the log package and os.Stderr to one buffer.
// Call it before newEnv so that loggers created in app.New are captured too.
func captureLogs(t *testing.T) func() string {
	t.Helper()
	buf := &lockedBuffer{}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(buf, r)
		close(done)
	}()
	origStderr, origSlog := os.Stderr, slog.Default()
	origLogOut, origLogFlags := log.Writer(), log.Flags()
	os.Stderr = w
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(buf)
	var once sync.Once
	restore := func() {
		once.Do(func() {
			slog.SetDefault(origSlog)
			log.SetOutput(origLogOut)
			log.SetFlags(origLogFlags)
			os.Stderr = origStderr
			_ = w.Close()
			<-done
			_ = r.Close()
		})
	}
	t.Cleanup(restore)
	return func() string {
		restore()
		return buf.String()
	}
}
