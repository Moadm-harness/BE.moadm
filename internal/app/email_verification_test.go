package app_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

func (e *testEnv) resendVerification(email string) *response {
	return e.do(http.MethodPost, "/v1/auth/verify-email/resend", "", map[string]string{"email": email})
}

func TestEV01_Signup_SendsVerificationMail(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	r := e.signup(email, testPassword)
	expectStatus(t, r, http.StatusCreated)
	var body struct {
		VerificationEmailSent bool `json:"verificationEmailSent"`
	}
	r.decode(t, &body)
	if !body.VerificationEmailSent {
		t.Errorf("verificationEmailSent = false, want true")
	}
	msgs := e.mailer.sent()
	if len(msgs) != 1 || msgs[0].To != email {
		t.Fatalf("sent mail = %+v, want exactly one to %s", msgs, email)
	}
	if !strings.Contains(msgs[0].Body, testFEURL+"/verify-email?token=") {
		t.Errorf("body has no verification link: %q", msgs[0].Body)
	}
	raw := e.mailer.tokenFor(email)
	if raw == "" {
		t.Fatal("no token in the mail")
	}
	// Why: only the hash may be stored, so a database leak cannot be turned into working links.
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM email_verifications WHERE token_hash = ?`, raw).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Errorf("raw token is stored in email_verifications")
	}
}

func TestEV02_Signup_MailFailureStillCreatesAccount(t *testing.T) {
	e := newEnv(t)
	e.mailer.failWith(errors.New("provider down"))
	email := uniqueEmail()
	r := e.signup(email, testPassword)
	expectStatus(t, r, http.StatusCreated)
	var body struct {
		VerificationEmailSent bool `json:"verificationEmailSent"`
	}
	r.decode(t, &body)
	if body.VerificationEmailSent {
		t.Errorf("verificationEmailSent = true, want false")
	}
	expectError(t, e.signup(email, testPassword), http.StatusConflict, "EMAIL_ALREADY_EXISTS")

	// The provider recovers. The unsent token was dropped, so the user can ask again at once.
	e.mailer.failWith(nil)
	expectStatus(t, e.resendVerification(email), http.StatusAccepted)
	expectStatus(t, e.verifyEmail(email), http.StatusOK)
	expectStatus(t, e.login(email, testPassword), http.StatusOK)
}

func TestEV03_Login_BlockedUntilVerified(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	expectStatus(t, e.signup(email, testPassword), http.StatusCreated)

	expectError(t, e.login(email, testPassword), http.StatusForbidden, "EMAIL_NOT_VERIFIED")
	// A wrong password must not reveal that the account exists but is unverified.
	expectError(t, e.login(email, "wrong-password-1"), http.StatusUnauthorized, "INVALID_CREDENTIALS")

	expectStatus(t, e.verifyEmail(email), http.StatusOK)
	expectStatus(t, e.login(email, testPassword), http.StatusOK)
}

func TestEV04_Verify_TokenIsSingleUse(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	expectStatus(t, e.signup(email, testPassword), http.StatusCreated)
	expectStatus(t, e.verifyEmail(email), http.StatusOK)
	expectError(t, e.verifyEmail(email), http.StatusBadRequest, "INVALID_VERIFICATION_TOKEN")
}

func TestEV05_Verify_ExpiresAfter24Hours(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	expectStatus(t, e.signup(email, testPassword), http.StatusCreated)
	e.clock.Advance(24*time.Hour + time.Second)
	expectError(t, e.verifyEmail(email), http.StatusBadRequest, "INVALID_VERIFICATION_TOKEN")
	expectError(t, e.login(email, testPassword), http.StatusForbidden, "EMAIL_NOT_VERIFIED")
}

func TestEV06_Verify_BadRequests(t *testing.T) {
	e := newEnv(t)
	expectError(t, e.do(http.MethodPost, "/v1/auth/verify-email", "", map[string]string{"token": "not-a-real-token"}), http.StatusBadRequest, "INVALID_VERIFICATION_TOKEN")
	expectError(t, e.do(http.MethodPost, "/v1/auth/verify-email", "", map[string]string{"token": ""}), http.StatusBadRequest, "INVALID_VERIFICATION_TOKEN")
	expectError(t, e.do(http.MethodPost, "/v1/auth/verify-email", "", map[string]string{}), http.StatusBadRequest, "INVALID_REQUEST")
	expectError(t, e.do(http.MethodPost, "/v1/auth/verify-email/resend", "", map[string]string{}), http.StatusBadRequest, "INVALID_REQUEST")
	expectError(t, e.resendVerification("not-an-email"), http.StatusBadRequest, "INVALID_EMAIL")
}

func TestEV07_Resend_CooldownAndReplacesOldLink(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	expectStatus(t, e.signup(email, testPassword), http.StatusCreated)
	oldToken := e.mailer.tokenFor(email)

	// Inside the cooldown the endpoint answers 202 but sends nothing.
	expectStatus(t, e.resendVerification(email), http.StatusAccepted)
	if got := len(e.mailer.sent()); got != 1 {
		t.Fatalf("mails after a resend inside the cooldown = %d, want 1", got)
	}

	e.clock.Advance(61 * time.Second)
	expectStatus(t, e.resendVerification(email), http.StatusAccepted)
	if got := len(e.mailer.sent()); got != 2 {
		t.Fatalf("mails after a resend past the cooldown = %d, want 2", got)
	}
	newToken := e.mailer.tokenFor(email)
	if newToken == oldToken {
		t.Fatal("resend reused the old token")
	}
	expectError(t, e.do(http.MethodPost, "/v1/auth/verify-email", "", map[string]string{"token": oldToken}), http.StatusBadRequest, "INVALID_VERIFICATION_TOKEN")
	expectStatus(t, e.do(http.MethodPost, "/v1/auth/verify-email", "", map[string]string{"token": newToken}), http.StatusOK)
}

func TestEV08_Resend_HidesWhichEmailsExist(t *testing.T) {
	e := newEnv(t)
	verified := e.newAccount()
	before := len(e.mailer.sent())

	expectStatus(t, e.resendVerification("nobody@example.com"), http.StatusAccepted)
	expectStatus(t, e.resendVerification(verified.Email), http.StatusAccepted)
	if got := len(e.mailer.sent()); got != before {
		t.Errorf("mails sent for an unknown or verified email = %d, want 0", got-before)
	}
}

// Why: accounts that signed up before verification existed must still log in after the migration.
func TestEV09_Migration_ExistingAccountsCountAsVerified(t *testing.T) {
	full := app.EmbeddedMigrations()
	old := fstest.MapFS{}
	for _, name := range []string{"0001_init.sql", "0002_saasinfo.sql"} {
		data, err := fs.ReadFile(full, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		old[name] = &fstest.MapFile{Data: data}
	}
	path := filepath.Join(t.TempDir(), "legacy.db")
	ctx := context.Background()

	db, err := app.OpenDatabase(ctx, path, old)
	if err != nil {
		t.Fatalf("OpenDatabase(old): %v", err)
	}
	const created = "2026-01-01T00:00:00.000Z"
	if _, err := db.Exec(`INSERT INTO accounts (id, email, password_hash, created_at) VALUES ('legacy', 'legacy@example.com', 'x', ?)`, created); err != nil {
		t.Fatalf("insert legacy account: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	db, err = app.OpenDatabase(ctx, path, full)
	if err != nil {
		t.Fatalf("OpenDatabase(new): %v", err)
	}
	defer func() { _ = db.Close() }()
	var verified string
	if err := db.QueryRow(`SELECT email_verified_at FROM accounts WHERE id = 'legacy'`).Scan(&verified); err != nil {
		t.Fatalf("read email_verified_at: %v", err)
	}
	if verified != created {
		t.Errorf("email_verified_at = %q, want %q", verified, created)
	}
}

// Why: a resend that fails to send must not cost the user the link from the first mail.
func TestEV10_Resend_MailFailureKeepsOldLink(t *testing.T) {
	e := newEnv(t)
	email := uniqueEmail()
	expectStatus(t, e.signup(email, testPassword), http.StatusCreated)
	oldToken := e.mailer.tokenFor(email)

	e.clock.Advance(61 * time.Second)
	e.mailer.failWith(errors.New("provider down"))
	expectStatus(t, e.resendVerification(email), http.StatusAccepted)

	expectStatus(t, e.do(http.MethodPost, "/v1/auth/verify-email", "", map[string]string{"token": oldToken}), http.StatusOK)
}
