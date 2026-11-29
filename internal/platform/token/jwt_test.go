package token_test

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

const (
	jwtSecret = "jwt-secret-0123456789abcdef-0123456789"
	accountID = "8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5b"
)

var issuedAt = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func signClaims(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func claimsAt(sub string, exp time.Time) jwt.MapClaims {
	return jwt.MapClaims{"sub": sub, "iss": "moadm", "iat": issuedAt.Unix(), "exp": exp.Unix()}
}

func TestQR03_JWT_RoundTrip(t *testing.T) {
	j := token.NewJWT(jwtSecret)
	raw, err := j.Issue(accountID, issuedAt)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	got, err := j.Verify(raw, issuedAt.Add(time.Hour))
	if err != nil || got != accountID {
		t.Errorf("Verify = %q, %v, want %q", got, err, accountID)
	}
	if j.TTL() != 24*time.Hour {
		t.Errorf("TTL = %v, want 24h", j.TTL())
	}
}

func TestQR03_JWT_ExpiryUsesThirtySecondLeeway(t *testing.T) {
	j := token.NewJWT(jwtSecret)
	raw, err := j.Issue(accountID, issuedAt)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	exp := issuedAt.Add(24 * time.Hour)
	if _, err := j.Verify(raw, exp.Add(29*time.Second)); err != nil {
		t.Errorf("Verify at exp+29s: %v, want accepted", err)
	}
	if _, err := j.Verify(raw, exp.Add(31*time.Second)); !errors.Is(err, token.ErrInvalidToken) {
		t.Errorf("Verify at exp+31s = %v, want ErrInvalidToken", err)
	}
}

func TestQR03_JWT_Rejected(t *testing.T) {
	j := token.NewJWT(jwtSecret)
	exp := issuedAt.Add(time.Hour)
	noExp := claimsAt(accountID, exp)
	delete(noExp, "exp")
	badIssuer := claimsAt(accountID, exp)
	badIssuer["iss"] = "someone-else"

	cases := map[string]string{
		"garbage":            "not-a-jwt",
		"empty":              "",
		"wrong_secret":       signClaims(t, jwt.SigningMethodHS256, []byte("another-secret-0123456789abcdef-012345"), claimsAt(accountID, exp)),
		"other_hmac_alg":     signClaims(t, jwt.SigningMethodHS512, []byte(jwtSecret), claimsAt(accountID, exp)),
		"alg_none":           signClaims(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, claimsAt(accountID, exp)),
		"missing_exp":        signClaims(t, jwt.SigningMethodHS256, []byte(jwtSecret), noExp),
		"wrong_issuer":       signClaims(t, jwt.SigningMethodHS256, []byte(jwtSecret), badIssuer),
		"subject_not_a_uuid": signClaims(t, jwt.SigningMethodHS256, []byte(jwtSecret), claimsAt("account-1", exp)),
		"missing_subject":    signClaims(t, jwt.SigningMethodHS256, []byte(jwtSecret), claimsAt("", exp)),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := j.Verify(raw, issuedAt); !errors.Is(err, token.ErrInvalidToken) {
				t.Errorf("Verify = %v, want ErrInvalidToken", err)
			}
		})
	}

	t.Run("control_valid_token_is_accepted", func(t *testing.T) {
		raw := signClaims(t, jwt.SigningMethodHS256, []byte(jwtSecret), claimsAt(accountID, exp))
		if got, err := j.Verify(raw, issuedAt); err != nil || got != accountID {
			t.Errorf("Verify = %q, %v, want %q", got, err, accountID)
		}
	})
}
