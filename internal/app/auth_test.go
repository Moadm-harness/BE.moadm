package app_test

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
)

func TestAC01_Signup_StoresBcryptHash(t *testing.T) {
	e := newEnv(t)
	r := e.signup("  New.User@Example.com ", testPassword)
	expectStatus(t, r, http.StatusCreated)
	var body struct {
		AccountID string `json:"accountId"`
		Email     string `json:"email"`
	}
	r.decode(t, &body)
	if body.AccountID == "" || body.Email != "new.user@example.com" {
		t.Errorf("body = %+v, want accountId and normalized email", body)
	}
	var stored string
	if err := e.db.QueryRow(`SELECT password_hash FROM accounts WHERE email = ?`, "new.user@example.com").Scan(&stored); err != nil {
		t.Fatalf("read password_hash: %v", err)
	}
	if stored == testPassword {
		t.Errorf("password_hash equals the plaintext password")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(stored), []byte(testPassword)); err != nil {
		t.Errorf("password_hash is not a bcrypt hash of the password: %v", err)
	}
}

func TestAC02_Login_IssuesJWT(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	expectStatus(t, e.signup(email, testPassword), http.StatusCreated)
	expectStatus(t, e.verifyEmail(email), http.StatusOK)
	r := e.login(email, testPassword)
	expectStatus(t, r, http.StatusOK)
	var body struct {
		AccessToken string `json:"accessToken"`
		TokenType   string `json:"tokenType"`
		ExpiresIn   int    `json:"expiresIn"`
	}
	r.decode(t, &body)
	if body.AccessToken == "" || body.TokenType != "Bearer" || body.ExpiresIn != 86400 {
		t.Fatalf("login body = %+v, want accessToken, Bearer, 86400", body)
	}
	if got := e.do(http.MethodGet, "/v1/survey", bearer(body.AccessToken), nil); got.Code != http.StatusOK {
		t.Errorf("GET /v1/survey with the new token = %s, want 200", got)
	}
	e.clock.Set(startTime.Add(24*time.Hour + 29*time.Second))
	if got := e.do(http.MethodGet, "/v1/survey", bearer(body.AccessToken), nil); got.Code != http.StatusOK {
		t.Errorf("GET /v1/survey at exp+29s = %s, want 200", got)
	}
}

func TestEC01_Signup_DuplicateEmail(t *testing.T) {
	e := newEnv(t)
	expectStatus(t, e.signup("Dup.User@Example.com", testPassword), http.StatusCreated)
	for _, email := range []string{"Dup.User@Example.com", "dup.user@example.com", "  DUP.USER@example.com  "} {
		expectError(t, e.signup(email, testPassword), http.StatusConflict, "EMAIL_ALREADY_EXISTS")
	}
}

func TestEC02_Signup_ConcurrentSameEmail(t *testing.T) {
	e := newEnv(t)
	for round := range concurrencyRounds {
		email := uniqueEmail()
		var codes [2]int
		runConcurrently(
			func() { codes[0] = e.signup(email, testPassword).Code },
			func() { codes[1] = e.signup(email, testPassword).Code },
		)
		got := codes[:]
		slices.Sort(got)
		if !slices.Equal(got, []int{http.StatusCreated, http.StatusConflict}) {
			t.Errorf("round %d: statuses = %v, want [201 409]", round, got)
		}
	}
}

func TestEC03_Signup_InvalidEmail(t *testing.T) {
	e := newEnv(t)
	cases := map[string]string{
		"empty":          "",
		"no_at":          "user.example.com",
		"display_name":   "Name <a@b.c>",
		"over_254_bytes": strings.Repeat("a", 64) + "@" + strings.Repeat("b", 186) + ".com",
		"non_ascii":      "사용자@example.com",
	}
	for name, email := range cases {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.signup(email, testPassword), http.StatusBadRequest, "INVALID_EMAIL")
		})
	}
}

func TestEC04_Signup_PasswordLength(t *testing.T) {
	e := newEnv(t)
	rejected := map[string]string{
		"empty":    "",
		"7_bytes":  strings.Repeat("p", 7),
		"73_bytes": strings.Repeat("p", 73),
	}
	for name, pw := range rejected {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.signup(uniqueEmail(), pw), http.StatusBadRequest, "INVALID_PASSWORD")
		})
	}
	for _, n := range []int{8, 72} {
		if r := e.signup(uniqueEmail(), strings.Repeat("p", n)); r.Code != http.StatusCreated {
			t.Errorf("signup with %d-byte password = %s, want 201", n, r)
		}
	}
}

func TestEC05_Login_FailuresShareOneBody(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	expectStatus(t, e.signup(email, testPassword), http.StatusCreated)
	cases := []struct {
		name, email, password string
	}{
		{"wrong_password", email, "wrong-password"},
		{"unknown_email", uniqueEmail(), testPassword},
		{"malformed_email", "not-an-email", testPassword},
		{"password_over_72_existing_email", email, strings.Repeat("p", 73)},
		{"password_over_72_unknown_email", uniqueEmail(), strings.Repeat("p", 80)},
	}
	var first []byte
	for _, tc := range cases {
		r := e.login(tc.email, tc.password)
		expectError(t, r, http.StatusUnauthorized, "INVALID_CREDENTIALS")
		if first == nil {
			first = r.Body
		} else if !bytes.Equal(r.Body, first) {
			t.Errorf("%s: body %s differs from %s", tc.name, r.Body, first)
		}
	}
}

func signToken(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return s
}

func validClaims(sub string, now time.Time) jwt.MapClaims {
	return jwt.MapClaims{"sub": sub, "iss": "moadm", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
}

func TestEC06_JWT_Rejected(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	secret := []byte(testJWTSecret)
	now := e.clock.Now()
	without := func(key string) jwt.MapClaims {
		c := validClaims(acc.ID, now)
		delete(c, key)
		return c
	}
	with := func(key string, value any) jwt.MapClaims {
		c := validClaims(acc.ID, now)
		c[key] = value
		return c
	}

	t.Run("control_crafted_valid_token", func(t *testing.T) {
		tok := signToken(t, jwt.SigningMethodHS256, secret, validClaims(acc.ID, now))
		if r := e.do(http.MethodGet, "/v1/survey", bearer(tok), nil); r.Code != http.StatusOK {
			t.Fatalf("crafted valid token = %s, want 200", r)
		}
	})

	cases := []struct {
		name string
		auth string
	}{
		{"no_token", ""},
		{"no_bearer", acc.Token},
		{"malformed", "Bearer not.a.jwt"},
		{"bad_signature", bearer(signToken(t, jwt.SigningMethodHS256, []byte("another-secret-0123456789abcdef-0123"), validClaims(acc.ID, now)))},
		{"alg_hs512", bearer(signToken(t, jwt.SigningMethodHS512, secret, validClaims(acc.ID, now)))},
		{"alg_none", bearer(signToken(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, validClaims(acc.ID, now)))},
		{"no_exp", bearer(signToken(t, jwt.SigningMethodHS256, secret, without("exp")))},
		{"wrong_iss", bearer(signToken(t, jwt.SigningMethodHS256, secret, with("iss", "someone-else")))},
		{"sub_not_uuid", bearer(signToken(t, jwt.SigningMethodHS256, secret, with("sub", "not-a-uuid")))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, e.do(http.MethodGet, "/v1/survey", tc.auth, nil), http.StatusUnauthorized, "UNAUTHORIZED")
		})
	}

	t.Run("expired_exp_plus_31s", func(t *testing.T) {
		e.clock.Set(startTime.Add(24*time.Hour + 31*time.Second))
		defer e.clock.Set(startTime)
		expectError(t, e.do(http.MethodGet, "/v1/survey", bearer(acc.Token), nil), http.StatusUnauthorized, "UNAUTHORIZED")
	})
}

func TestEC07_JWT_UnknownAccount(t *testing.T) {
	e := newEnv(t)
	tok := signToken(t, jwt.SigningMethodHS256, []byte(testJWTSecret), validClaims("8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5b", e.clock.Now()))
	expectError(t, e.do(http.MethodGet, "/v1/survey", bearer(tok), nil), http.StatusUnauthorized, "UNAUTHORIZED")
}

func TestEC38_Signup_HashWaitTimeout(t *testing.T) {
	limiter := hash.NewLimiter(1)
	e := newEnv(t, withLimiter(limiter, 50*time.Millisecond))
	if err := limiter.Acquire(context.Background()); err != nil {
		t.Fatalf("pre-acquire limiter: %v", err)
	}
	t.Cleanup(limiter.Release)
	r := e.signup(uniqueEmail(), testPassword)
	expectError(t, r, http.StatusServiceUnavailable, "SERVICE_BUSY")
	if r.Header.Get("Retry-After") == "" {
		t.Errorf("Retry-After header is missing")
	}
}
