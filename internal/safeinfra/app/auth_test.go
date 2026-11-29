package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRequestLoginLink_AC01(t *testing.T) {
	e := newEnv(t)

	r := e.requestLink(t, "user@example.com")

	if r.status != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; %s", r.status, r)
	}
	msgs := e.mailer.sent()
	if len(msgs) != 1 {
		t.Fatalf("mails sent = %d, want 1", len(msgs))
	}
	if msgs[0].To != "user@example.com" {
		t.Fatalf("mail to = %q, want user@example.com", msgs[0].To)
	}
	extractLinkToken(t, msgs[0].Body)
}

func TestVerifyLoginLink_AC02(t *testing.T) {
	e := newEnv(t)
	if r := e.requestLink(t, "new@example.com"); r.status != http.StatusAccepted {
		t.Fatalf("request link: %s", r)
	}

	r := e.verify(t, e.lastLinkToken(t, "new@example.com"))

	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200; %s", r.status, r)
	}
	var b tokenBody
	r.decode(t, &b)
	if b.AccessToken == "" || b.RefreshToken == "" {
		t.Fatalf("access_token or refresh_token is empty; %s", r)
	}
	if b.ExpiresIn != 900 {
		t.Errorf("expires_in = %d, want 900 (15 minutes)", b.ExpiresIn)
	}
	if b.User.ID == "" || b.User.Email != "new@example.com" {
		t.Errorf("user = %+v, want a non-empty id and email new@example.com", b.User)
	}
	if n := e.count(t, "users"); n != 1 {
		t.Errorf("users = %d, want 1 (account created)", n)
	}
	if lr := e.request(t, http.MethodGet, "/cloud-credentials", nil, b.AccessToken); lr.status != http.StatusOK {
		t.Errorf("the returned access_token is not accepted: %s", lr)
	}
}

func TestVerifyLoginLink_AC03(t *testing.T) {
	e := newEnv(t)
	first := e.login(t, "same@example.com")
	e.clock.Advance(61 * time.Second)

	second := e.login(t, "same@example.com")

	if second.userID != first.userID {
		t.Fatalf("user.id = %q, want the existing %q", second.userID, first.userID)
	}
	if n := e.count(t, "users"); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

func TestRefreshBrowserSession_AC04(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")

	r := e.refreshBrowser(t, s.refresh)

	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200; %s", r.status, r)
	}
	var b tokenBody
	r.decode(t, &b)
	if b.AccessToken == "" || b.RefreshToken == "" || b.RefreshToken == s.refresh {
		t.Fatalf("want a new access and a new refresh token; %s", r)
	}
	if again := e.refreshBrowser(t, s.refresh); again.status != http.StatusUnauthorized {
		t.Fatalf("reuse of the old refresh: status = %d, want 401; %s", again.status, again)
	}
}

func TestRefreshReuseWithinGrace_AC04(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	r2 := decodeTokens(t, e.refreshBrowser(t, s.refresh)).RefreshToken
	e.clock.Advance(10 * time.Second)

	if r := e.refreshBrowser(t, s.refresh); r.status != http.StatusUnauthorized {
		t.Fatalf("reuse within 30s: status = %d, want 401; %s", r.status, r)
	}
	if r := e.refreshBrowser(t, r2); r.status != http.StatusOK {
		t.Fatalf("the newest refresh after a reuse within 30s: status = %d, want 200 (no revocation); %s", r.status, r)
	}
}

func TestRefreshFamilyRevocation_AC04(t *testing.T) {
	t.Run("브라우저 refresh: 30초 뒤 R1을 다시 쓰면 R3도 거부", func(t *testing.T) {
		e := newEnv(t)
		s := e.login(t, "a@example.com")
		r2 := decodeTokens(t, e.refreshBrowser(t, s.refresh)).RefreshToken
		r3 := decodeTokens(t, e.refreshBrowser(t, r2)).RefreshToken
		e.clock.Advance(31 * time.Second)

		if r := e.refreshBrowser(t, s.refresh); r.status != http.StatusUnauthorized {
			t.Fatalf("reuse of R1: status = %d, want 401; %s", r.status, r)
		}
		if r := e.refreshBrowser(t, r3); r.status != http.StatusUnauthorized {
			t.Fatalf("R3 after the family was revoked: status = %d, want 401; %s", r.status, r)
		}
	})

	t.Run("MCP refresh: 30초 뒤 R1을 다시 쓰면 R3와 마지막 access도 거부", func(t *testing.T) {
		e := newEnv(t)
		m := e.mcpLogin(t, e.login(t, "a@example.com"))
		r2 := decodeTokens(t, e.refreshMCP(t, m.clientID, m.refresh)).RefreshToken
		last := decodeTokens(t, e.refreshMCP(t, m.clientID, r2))
		listToolNames(t, e.connectMCP(t, last.AccessToken))
		e.clock.Advance(31 * time.Second)

		expectError(t, e.refreshMCP(t, m.clientID, m.refresh), http.StatusBadRequest, "invalid_grant")
		expectError(t, e.refreshMCP(t, m.clientID, last.RefreshToken), http.StatusBadRequest, "invalid_grant")
		expectBearerChallenge(t, e.rawMCP(t, last.AccessToken))
	})
}

func TestRequestLoginLink_EC01(t *testing.T) {
	e := newEnv(t)
	for _, email := range []string{"not-an-email", "", "user@", "User <user@example.com>"} {
		t.Run(strings.ReplaceAll(email, " ", "_"), func(t *testing.T) {
			expectError(t, e.requestLink(t, email), http.StatusBadRequest, "INVALID_EMAIL")
		})
	}
	if n := len(e.mailer.sent()); n != 0 {
		t.Fatalf("mails sent = %d, want 0", n)
	}
}

func TestRequestLoginLink_EC02(t *testing.T) {
	e := newEnv(t)
	if r := e.requestLink(t, "user@example.com"); r.status != http.StatusAccepted {
		t.Fatalf("first request: %s", r)
	}
	e.clock.Advance(30 * time.Second)

	expectError(t, e.requestLink(t, "user@example.com"), http.StatusTooManyRequests, "RATE_LIMITED")

	if n := len(e.mailer.sent()); n != 1 {
		t.Fatalf("mails sent = %d, want 1", n)
	}
}

func TestVerifyLoginLink_EC03(t *testing.T) {
	e := newEnv(t)
	if r := e.requestLink(t, "user@example.com"); r.status != http.StatusAccepted {
		t.Fatalf("request link: %s", r)
	}
	token := e.lastLinkToken(t, "user@example.com")
	e.clock.Advance(15 * time.Minute)

	expectError(t, e.verify(t, token), http.StatusUnauthorized, "INVALID_LOGIN_TOKEN")
}

func TestVerifyLoginLink_EC04(t *testing.T) {
	e := newEnv(t)
	if r := e.requestLink(t, "user@example.com"); r.status != http.StatusAccepted {
		t.Fatalf("request link: %s", r)
	}
	token := e.lastLinkToken(t, "user@example.com")
	if r := e.verify(t, token); r.status != http.StatusOK {
		t.Fatalf("first verify: %s", r)
	}

	expectError(t, e.verify(t, token), http.StatusUnauthorized, "INVALID_LOGIN_TOKEN")
}

func TestVerifyLoginLink_EC05(t *testing.T) {
	e := newEnv(t)

	expectError(t, e.verify(t, "unknown-"+strings.Repeat("x", 43)), http.StatusUnauthorized, "INVALID_LOGIN_TOKEN")
}
