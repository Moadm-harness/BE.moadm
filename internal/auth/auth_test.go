package auth_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/db"
	"github.com/Moadm-harness/BE.moadm/internal/dbtest"
	"github.com/Moadm-harness/BE.moadm/internal/httpx"
)

const (
	jwtSecret   = "0123456789abcdef0123456789abcdef"
	frontendURL = "http://localhost:3000"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type sentMail struct {
	to   string
	link string
}

type fakeMailer struct {
	mu   sync.Mutex
	fail bool
	sent []sentMail
}

func (m *fakeMailer) SendMagicLink(_ context.Context, to, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{to, link})
	if m.fail {
		return errors.New("smtp unavailable")
	}
	return nil
}

func (m *fakeMailer) setFail(fail bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = fail
}

func (m *fakeMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

func (m *fakeMailer) last(t *testing.T) sentMail {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		t.Fatal("no mail was sent")
	}
	return m.sent[len(m.sent)-1]
}

type env struct {
	db     *db.DB
	clock  *testClock
	mailer *fakeMailer
	tokens *auth.TokenIssuer
	h      *auth.Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		db:     dbtest.Open(t),
		clock:  &testClock{now: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)},
		mailer: &fakeMailer{},
	}
	e.tokens = auth.NewTokenIssuer([]byte(jwtSecret), e.clock.Now)
	e.h = auth.NewHandler(auth.NewService(e.db, e.mailer, e.tokens, frontendURL, e.clock.Now))
	return e
}

func call(handler http.HandlerFunc, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func jsonBody(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Errorf("error body %q is not JSON: %v", rec.Body.String(), err)
	}
	return body.Error.Code
}

func expectError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	if got := errorCode(t, rec); got != code {
		t.Errorf("error.code = %q, want %q", got, code)
	}
}

type tokenResponse struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int    `json:"expiresIn"`
	User         struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
}

func decodeTokens(t *testing.T, rec *httptest.ResponseRecorder) tokenResponse {
	t.Helper()
	var out tokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("token body %q is not JSON: %v", rec.Body.String(), err)
	}
	return out
}

func tokenFromLink(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("mail link %q: %v", link, err)
	}
	token := u.Query().Get("token")
	if token == "" {
		t.Fatalf("mail link %q has no token", link)
	}
	return token
}

// requestLink asks for a magic link and returns the mailed token.
func (e *env) requestLink(t *testing.T, email string) string {
	t.Helper()
	rec := call(e.h.RequestMagicLink, jsonBody(map[string]string{"email": email}))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("magic-link status = %d, want 202 (body %s)", rec.Code, rec.Body.String())
	}
	return tokenFromLink(t, e.mailer.last(t).link)
}

func (e *env) login(t *testing.T, email string) tokenResponse {
	t.Helper()
	token := e.requestLink(t, email)
	rec := call(e.h.VerifyMagicLink, jsonBody(map[string]string{"token": token}))
	if rec.Code != http.StatusOK {
		t.Fatalf("verify status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	return decodeTokens(t, rec)
}

func (e *env) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func isSHA256Of(stored []byte, token string) bool {
	sum := sha256.Sum256([]byte(token))
	candidates := [][]byte{
		sum[:],
		[]byte(hex.EncodeToString(sum[:])),
		[]byte(strings.ToUpper(hex.EncodeToString(sum[:]))),
		[]byte(base64.StdEncoding.EncodeToString(sum[:])),
		[]byte(base64.URLEncoding.EncodeToString(sum[:])),
		[]byte(base64.RawURLEncoding.EncodeToString(sum[:])),
		[]byte(base64.RawStdEncoding.EncodeToString(sum[:])),
	}
	for _, c := range candidates {
		if bytes.Equal(stored, c) {
			return true
		}
	}
	return false
}

func TestAC01_RequestMagicLink(t *testing.T) {
	e := newEnv(t)
	rec := call(e.h.RequestMagicLink, `{"email":"user@example.com"}`)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if n := e.mailer.count(); n != 1 {
		t.Fatalf("mails = %d, want 1", n)
	}
	mail := e.mailer.last(t)
	if mail.to != "user@example.com" {
		t.Errorf("mail to = %q, want user@example.com", mail.to)
	}
	if !strings.HasPrefix(mail.link, frontendURL+"/auth/verify?token=") {
		t.Errorf("link = %q, want prefix %s/auth/verify?token=", mail.link, frontendURL)
	}
	token := tokenFromLink(t, mail.link)

	var stored []byte
	err := e.db.QueryRowContext(context.Background(),
		`SELECT token_hash FROM magic_link_tokens WHERE email = ?`, "user@example.com").Scan(&stored)
	if err != nil {
		t.Fatalf("token row: %v", err)
	}
	if !isSHA256Of(stored, token) {
		t.Errorf("token_hash = %q, want the SHA-256 hash of the mailed token", stored)
	}
}

func TestAC02_VerifyNewEmailCreatesUser(t *testing.T) {
	e := newEnv(t)
	out := e.login(t, "new@example.com")

	if out.AccessToken == "" || out.RefreshToken == "" {
		t.Errorf("tokens = %+v, want both tokens", out)
	}
	if out.ExpiresIn != 900 {
		t.Errorf("expiresIn = %d, want 900", out.ExpiresIn)
	}
	if out.User.ID == "" || out.User.Email != "new@example.com" {
		t.Errorf("user = %+v, want an id and new@example.com", out.User)
	}
	if sub, err := e.tokens.Verify(out.AccessToken); err != nil || sub != out.User.ID {
		t.Errorf("access token subject = %q, %v, want %q", sub, err, out.User.ID)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Errorf("users = %d, want 1", n)
	}

	t.Run("concurrent verify of two tokens for one new email", func(t *testing.T) {
		e := newEnv(t)
		first := e.requestLink(t, "race@example.com")
		e.clock.Advance(61 * time.Second)
		second := e.requestLink(t, "race@example.com")

		var wg sync.WaitGroup
		recs := make([]*httptest.ResponseRecorder, 2)
		for i, token := range []string{first, second} {
			wg.Add(1)
			go func(i int, token string) {
				defer wg.Done()
				recs[i] = call(e.h.VerifyMagicLink, jsonBody(map[string]string{"token": token}))
			}(i, token)
		}
		wg.Wait()

		ids := map[string]bool{}
		for i, rec := range recs {
			if rec.Code != http.StatusOK {
				t.Errorf("verify %d status = %d, want 200", i, rec.Code)
				continue
			}
			ids[decodeTokens(t, rec).User.ID] = true
		}
		if len(ids) != 1 {
			t.Errorf("user ids = %v, want one id", ids)
		}
		if n := e.count(t, `SELECT COUNT(*) FROM users WHERE email = ?`, "race@example.com"); n != 1 {
			t.Errorf("users = %d, want 1", n)
		}
	})
}

func TestAC03_VerifyExistingEmailKeepsUser(t *testing.T) {
	e := newEnv(t)
	first := e.login(t, "same@example.com")
	e.clock.Advance(61 * time.Second)
	second := e.login(t, "same@example.com")

	if first.User.ID == "" || second.User.ID != first.User.ID {
		t.Errorf("user ids = %q then %q, want the same id", first.User.ID, second.User.ID)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
}

func TestAC04_RefreshRotatesToken(t *testing.T) {
	e := newEnv(t)
	login := e.login(t, "user@example.com")

	rec := call(e.h.Refresh, jsonBody(map[string]string{"refreshToken": login.RefreshToken}))
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	out := decodeTokens(t, rec)
	if out.AccessToken == "" || out.RefreshToken == "" || out.RefreshToken == login.RefreshToken {
		t.Errorf("tokens = %+v, want a new token pair", out)
	}
	if out.ExpiresIn != 900 {
		t.Errorf("expiresIn = %d, want 900", out.ExpiresIn)
	}

	old := call(e.h.Refresh, jsonBody(map[string]string{"refreshToken": login.RefreshToken}))
	expectError(t, old, http.StatusUnauthorized, "INVALID_REFRESH_TOKEN")

	t.Run("concurrent refresh with one token", func(t *testing.T) {
		e := newEnv(t)
		login := e.login(t, "race@example.com")

		var wg sync.WaitGroup
		codes := make([]int, 2)
		for i := range codes {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				codes[i] = call(e.h.Refresh, jsonBody(map[string]string{"refreshToken": login.RefreshToken})).Code
			}(i)
		}
		wg.Wait()

		ok := 0
		for _, code := range codes {
			if code == http.StatusOK {
				ok++
			}
		}
		if ok != 1 {
			t.Errorf("statuses = %v, want exactly one 200", codes)
		}
	})
}

func TestAC05_LogoutRevokesRefreshToken(t *testing.T) {
	e := newEnv(t)
	login := e.login(t, "user@example.com")

	rec := call(e.h.Logout, jsonBody(map[string]string{"refreshToken": login.RefreshToken}))
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Errorf("logout = %d %q, want 204 with empty body", rec.Code, rec.Body.String())
	}
	next := call(e.h.Refresh, jsonBody(map[string]string{"refreshToken": login.RefreshToken}))
	if next.Code != http.StatusUnauthorized {
		t.Errorf("refresh after logout = %d, want 401", next.Code)
	}

	t.Run("always 204", func(t *testing.T) {
		e := newEnv(t)
		revoked := e.login(t, "revoked@example.com").RefreshToken
		call(e.h.Logout, jsonBody(map[string]string{"refreshToken": revoked}))
		expired := e.login(t, "expired@example.com").RefreshToken
		e.clock.Advance(31 * 24 * time.Hour)
		for name, body := range map[string]string{
			"revoked token": jsonBody(map[string]string{"refreshToken": revoked}),
			"expired token": jsonBody(map[string]string{"refreshToken": expired}),
			"unknown token": `{"refreshToken":"unknown"}`,
			"empty token":   `{"refreshToken":""}`,
			"invalid body":  `{not json`,
		} {
			if rec := call(e.h.Logout, body); rec.Code != http.StatusNoContent {
				t.Errorf("%s: logout = %d, want 204", name, rec.Code)
			}
		}
	})
}

func TestEC01_InvalidEmail(t *testing.T) {
	cases := map[string]string{
		"missing":      `{}`,
		"empty":        `{"email":""}`,
		"bad format":   `{"email":"not-an-email"}`,
		"display name": `{"email":"x <a@b.com>"}`,
		"too long":     jsonBody(map[string]string{"email": strings.Repeat("a", 250) + "@b.com"}),
		"invalid JSON": `{"email":`,
		"wrong type":   `{"email":42}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			rec := call(e.h.RequestMagicLink, body)
			expectError(t, rec, http.StatusBadRequest, "INVALID_EMAIL")
			if n := e.mailer.count(); n != 0 {
				t.Errorf("mails = %d, want 0", n)
			}
		})
	}
}

func TestEC02_RepeatedRequestWithin60Seconds(t *testing.T) {
	t.Run("same email", func(t *testing.T) {
		e := newEnv(t)
		e.requestLink(t, "user@example.com")
		e.clock.Advance(59 * time.Second)
		rec := call(e.h.RequestMagicLink, `{"email":"user@example.com"}`)
		expectError(t, rec, http.StatusTooManyRequests, "TOO_MANY_REQUESTS")
		if n := e.mailer.count(); n != 1 {
			t.Errorf("mails = %d, want 1", n)
		}
	})

	t.Run("same email in other case", func(t *testing.T) {
		e := newEnv(t)
		e.requestLink(t, "user@example.com")
		rec := call(e.h.RequestMagicLink, `{"email":"USER@Example.com"}`)
		expectError(t, rec, http.StatusTooManyRequests, "TOO_MANY_REQUESTS")
	})

	t.Run("after 60 seconds", func(t *testing.T) {
		e := newEnv(t)
		e.requestLink(t, "user@example.com")
		e.clock.Advance(61 * time.Second)
		if rec := call(e.h.RequestMagicLink, `{"email":"user@example.com"}`); rec.Code != http.StatusAccepted {
			t.Errorf("status = %d, want 202", rec.Code)
		}
	})
}

func TestEC03_InvalidMagicLink(t *testing.T) {
	cases := []struct {
		name  string
		token func(t *testing.T, e *env) string
	}{
		{"expired", func(t *testing.T, e *env) string {
			token := e.requestLink(t, "user@example.com")
			e.clock.Advance(16 * time.Minute)
			return token
		}},
		{"already used", func(t *testing.T, e *env) string {
			token := e.requestLink(t, "user@example.com")
			if rec := call(e.h.VerifyMagicLink, jsonBody(map[string]string{"token": token})); rec.Code != http.StatusOK {
				t.Fatalf("first verify = %d, want 200", rec.Code)
			}
			return token
		}},
		{"unknown", func(*testing.T, *env) string { return "unknown-token" }},
		{"empty", func(*testing.T, *env) string { return "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			token := tc.token(t, e)
			before := e.count(t, `SELECT COUNT(*) FROM refresh_tokens`)

			rec := call(e.h.VerifyMagicLink, jsonBody(map[string]string{"token": token}))
			expectError(t, rec, http.StatusUnauthorized, "INVALID_MAGIC_LINK")
			if strings.Contains(rec.Body.String(), "accessToken") {
				t.Error("response contains accessToken, want no tokens")
			}
			if after := e.count(t, `SELECT COUNT(*) FROM refresh_tokens`); after != before {
				t.Errorf("refresh tokens = %d, want %d", after, before)
			}
		})
	}

	t.Run("invalid JSON", func(t *testing.T) {
		e := newEnv(t)
		expectError(t, call(e.h.VerifyMagicLink, `{"token":`), http.StatusUnauthorized, "INVALID_MAGIC_LINK")
	})
}

func TestEC04_RequireAuthRejectsBadAccessToken(t *testing.T) {
	e := newEnv(t)
	secret := []byte(jwtSecret)
	now := e.clock.Now()
	sign := func(method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return token
	}
	valid, err := e.tokens.Issue("user-1")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	e.clock.Advance(16 * time.Minute)
	expired := valid
	fresh, err := e.tokens.Issue("user-1")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	later := e.clock.Now()

	cases := map[string]string{
		"missing header": "",
		"not bearer":     "Basic " + fresh,
		"garbage":        "Bearer garbage",
		"expired":        "Bearer " + expired,
		"wrong secret":   "Bearer " + sign(jwt.SigningMethodHS256, []byte("another-secret-another-secret-00"), jwt.MapClaims{"sub": "user-1", "exp": later.Add(time.Minute).Unix()}),
		"HS512":          "Bearer " + sign(jwt.SigningMethodHS512, secret, jwt.MapClaims{"sub": "user-1", "exp": later.Add(time.Minute).Unix()}),
		"alg none":       "Bearer " + sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, jwt.MapClaims{"sub": "user-1", "exp": later.Add(time.Minute).Unix()}),
		"no exp":         "Bearer " + sign(jwt.SigningMethodHS256, secret, jwt.MapClaims{"sub": "user-1", "iat": now.Unix()}),
		"empty sub":      "Bearer " + sign(jwt.SigningMethodHS256, secret, jwt.MapClaims{"sub": "", "exp": later.Add(time.Minute).Unix()}),
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			called := false
			h := httpx.RequireAuth(e.tokens.Verify)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
			}))
			req := httptest.NewRequest(http.MethodGet, "/api/v1/subscription", nil)
			if header != "" {
				req.Header.Set("Authorization", header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			expectError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if called {
				t.Error("protected handler ran, want it blocked")
			}
		})
	}

	t.Run("valid token reaches handler", func(t *testing.T) {
		var gotID string
		h := httpx.RequireAuth(e.tokens.Verify)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotID, _ = httpx.UserID(r.Context())
			_, _ = io.WriteString(w, "ok")
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/v1/subscription", nil)
		req.Header.Set("Authorization", "Bearer "+fresh)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK || gotID != "user-1" {
			t.Errorf("status = %d, user id = %q, want 200 and user-1", rec.Code, gotID)
		}
	})
}

func TestEC05_InvalidRefreshToken(t *testing.T) {
	cases := []struct {
		name string
		body func(t *testing.T, e *env) string
	}{
		{"revoked by rotation", func(t *testing.T, e *env) string {
			old := e.login(t, "user@example.com").RefreshToken
			if rec := call(e.h.Refresh, jsonBody(map[string]string{"refreshToken": old})); rec.Code != http.StatusOK {
				t.Fatalf("first refresh = %d, want 200", rec.Code)
			}
			return jsonBody(map[string]string{"refreshToken": old})
		}},
		{"revoked by logout", func(t *testing.T, e *env) string {
			token := e.login(t, "user@example.com").RefreshToken
			call(e.h.Logout, jsonBody(map[string]string{"refreshToken": token}))
			return jsonBody(map[string]string{"refreshToken": token})
		}},
		{"expired", func(t *testing.T, e *env) string {
			token := e.login(t, "user@example.com").RefreshToken
			e.clock.Advance(31 * 24 * time.Hour)
			return jsonBody(map[string]string{"refreshToken": token})
		}},
		{"unknown", func(*testing.T, *env) string { return `{"refreshToken":"unknown"}` }},
		{"empty", func(*testing.T, *env) string { return `{"refreshToken":""}` }},
		{"invalid JSON", func(*testing.T, *env) string { return `{"refreshToken":` }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			rec := call(e.h.Refresh, tc.body(t, e))
			expectError(t, rec, http.StatusUnauthorized, "INVALID_REFRESH_TOKEN")
		})
	}
}

func TestEC19_MailSendFailure(t *testing.T) {
	e := newEnv(t)
	e.mailer.setFail(true)
	rec := call(e.h.RequestMagicLink, `{"email":"user@example.com"}`)
	expectError(t, rec, http.StatusBadGateway, "MAIL_SEND_FAILED")

	if e.mailer.count() != 1 {
		t.Fatalf("mail attempts = %d, want 1", e.mailer.count())
	}
	token := tokenFromLink(t, e.mailer.last(t).link)
	verify := call(e.h.VerifyMagicLink, jsonBody(map[string]string{"token": token}))
	expectError(t, verify, http.StatusUnauthorized, "INVALID_MAGIC_LINK")

	t.Run("retry right after failure", func(t *testing.T) {
		e.mailer.setFail(false)
		if rec := call(e.h.RequestMagicLink, `{"email":"user@example.com"}`); rec.Code != http.StatusAccepted {
			t.Errorf("status = %d, want 202", rec.Code)
		}
	})
}
