package app_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/app"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/config"
)

const subscribedEmail = "a@example.com"

// expectToolRan checks that the list tool returned items and that the fake AWS was called.
func expectToolRan(t *testing.T, e *env, res toolResult, callsBefore int) {
	t.Helper()
	ids, _, _ := listPage(t, res, "id")
	if len(ids) != 2 {
		t.Fatalf("items = %v, want 2 instances", ids)
	}
	if d := e.aws.calls() - callsBefore; d == 0 {
		t.Fatalf("AWS calls = 0, want the tool to call AWS")
	}
}

func TestPaddleSubscription_AC11(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	p.paddle.SetSubscription("sub_active1", "active", otherPrice, allowedPrice)
	p.link(t, subscribedEmail, "sub_active1")
	calls := p.aws.calls()

	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2))

	expectToolRan(t, p.env, res, calls)
	if n := p.paddle.Calls("sub_active1"); n != 1 {
		t.Errorf("Paddle calls for sub_active1 = %d, want 1", n)
	}
}

func TestPaddleSubscription_AC12(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	p.paddle.SetSubscription("sub_trial1", "trialing", allowedPrice)
	p.link(t, subscribedEmail, "sub_trial1")
	calls := p.aws.calls()

	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2))

	expectToolRan(t, p.env, res, calls)
	if n := p.paddle.Calls("sub_trial1"); n != 1 {
		t.Errorf("Paddle calls for sub_trial1 = %d, want 1", n)
	}
}

func TestPaddleSubscriptionCache_AC13(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	p.paddle.SetSubscription("sub_cached1", "active", allowedPrice)
	p.link(t, subscribedEmail, "sub_cached1")
	before := p.aws.calls()
	expectToolRan(t, p.env, callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2)), before)
	if n := p.paddle.Calls("sub_cached1"); n != 1 {
		t.Fatalf("Paddle calls after the first tool call = %d, want 1", n)
	}
	p.clock.Advance(4*time.Minute + 59*time.Second)
	calls := p.aws.calls()

	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2))

	expectToolRan(t, p.env, res, calls)
	if n := p.paddle.Calls("sub_cached1"); n != 1 {
		t.Errorf("Paddle calls after a second tool call within 5 minutes = %d, want 1 (cached verdict)", n)
	}
}

func TestDevWithoutPaddle_AC15(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		return map[string]string{
			"SAFEINFRA_ENV":         "dev",
			"PUBLIC_BASE_URL":       publicBaseURL,
			"FE_BASE_URL":           feBaseURL,
			"JWT_SECRET":            strings.Repeat("j", 32),
			"CREDENTIAL_MASTER_KEY": "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
			"MAIL_DRIVER":           "log",
		}[k]
	})
	if err != nil {
		t.Fatalf("config.Load(dev without Paddle) error = %v, want nil", err)
	}
	if cfg.SubscriptionEnabled() {
		t.Fatal("SubscriptionEnabled() = true without PADDLE_API_KEY, want false")
	}
	slot := &checkerSlot{}
	e := newEnv(t, withSubscription(slot))
	var logs bytes.Buffer
	slot.set(app.NewSubscription(cfg, e.db, e.clock.Now, slog.New(slog.NewTextHandler(&logs, nil))))
	a := e.newActor(t, "unlinked@example.com", "prod")
	calls := e.aws.calls()

	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2))

	expectToolRan(t, e, res, calls)
	if n := e.count(t, "user_subscriptions"); n != 0 {
		t.Fatalf("user_subscriptions = %d, want 0 (the user has no link)", n)
	}
	if !strings.Contains(logs.String(), "subscription check is off") {
		t.Errorf("startup log = %q, want a warning that the subscription check is off", logs.String())
	}
}

func TestPaddleNoLink_EC04(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	calls, audits := p.aws.calls(), p.count(t, "audit_logs")
	cases := []struct {
		name, tool string
		args       map[string]any
	}{
		{"조회 tool", "aws_list_ec2_instances", toolArgs("prod")},
		{"수정 tool", "aws_tag_ec2_instance", toolArgs("prod", "id", p.aws.ec2[0].ID, "tags", map[string]any{"env": "prod"})},
		{"크리티컬 tool", "aws_terminate_ec2_instance", toolArgs("prod", "id", p.aws.ec2[0].ID)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectToolError(t, callTool(t, a.cs, tc.tool, tc.args), "SUBSCRIPTION_REQUIRED")
		})
	}
	if d := p.aws.calls() - calls; d != 0 {
		t.Errorf("AWS calls = %d, want 0", d)
	}
	if n := p.count(t, "audit_logs"); n != audits {
		t.Errorf("audit_logs = %d, want %d (no row)", n, audits)
	}
	if n := p.paddle.TotalCalls(); n != 0 {
		t.Errorf("Paddle calls = %d, want 0 for a user without a linked subscription", n)
	}
}

func TestPaddleInactiveStatus_EC05(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	for _, status := range []string{"canceled", "past_due", "paused"} {
		t.Run(status, func(t *testing.T) {
			sub := "sub_" + strings.ReplaceAll(status, "_", "")
			p.paddle.SetSubscription(sub, status, allowedPrice)
			p.link(t, subscribedEmail, sub)
			calls := p.aws.calls()

			res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod"))

			expectToolError(t, res, "SUBSCRIPTION_REQUIRED")
			if d := p.aws.calls() - calls; d != 0 {
				t.Errorf("AWS calls = %d, want 0", d)
			}
			if n := p.paddle.Calls(sub); n != 1 {
				t.Errorf("Paddle calls for %s = %d, want 1", sub, n)
			}
		})
	}
}

func TestPaddlePriceNotAllowed_EC06(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	p.paddle.SetSubscription("sub_otherprice", "active", otherPrice)
	p.link(t, subscribedEmail, "sub_otherprice")
	calls := p.aws.calls()

	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod"))

	expectToolError(t, res, "SUBSCRIPTION_REQUIRED")
	if d := p.aws.calls() - calls; d != 0 {
		t.Errorf("AWS calls = %d, want 0", d)
	}
	if n := p.paddle.Calls("sub_otherprice"); n != 1 {
		t.Errorf("Paddle calls = %d, want 1", n)
	}
}

func TestPaddleOutageWithVerdict_EC07(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	p.paddle.SetSubscription("sub_stale1", "active", allowedPrice)
	p.link(t, subscribedEmail, "sub_stale1")
	before := p.aws.calls()
	expectToolRan(t, p.env, callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2)), before)
	p.clock.Advance(30 * time.Minute)
	p.paddle.SetResponseCode("sub_stale1", http.StatusServiceUnavailable)
	calls := p.aws.calls()

	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2))

	expectToolRan(t, p.env, res, calls)
	if n := p.paddle.Calls("sub_stale1"); n != 2 {
		t.Errorf("Paddle calls = %d, want 2 (the expired verdict was checked again and Paddle failed)", n)
	}
}

func TestPaddleOutageWithoutVerdict_EC08(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	p.paddle.SetSubscription("sub_down1", "active", allowedPrice)
	p.paddle.SetResponseCode("sub_down1", http.StatusInternalServerError)
	p.link(t, subscribedEmail, "sub_down1")
	calls := p.aws.calls()

	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod"))

	expectToolError(t, res, "SUBSCRIPTION_CHECK_UNAVAILABLE")
	if d := p.aws.calls() - calls; d != 0 {
		t.Errorf("AWS calls = %d, want 0", d)
	}
	if n := p.paddle.Calls("sub_down1"); n != 1 {
		t.Errorf("Paddle calls = %d, want 1", n)
	}
}

func TestPaddleRelink_EC17(t *testing.T) {
	p := newPaddleEnv(t)
	a := p.newActor(t, subscribedEmail, "prod")
	p.paddle.SetSubscription("sub_first1", "active", allowedPrice)
	p.paddle.SetSubscription("sub_second1", "canceled", allowedPrice)
	p.link(t, subscribedEmail, "sub_first1")
	before := p.aws.calls()
	expectToolRan(t, p.env, callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2)), before)

	p.link(t, subscribedEmail, "sub_second1")
	calls := p.aws.calls()
	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod"))

	expectToolError(t, res, "SUBSCRIPTION_REQUIRED")
	if d := p.aws.calls() - calls; d != 0 {
		t.Errorf("AWS calls = %d, want 0", d)
	}
	if n := p.paddle.Calls("sub_second1"); n != 1 {
		t.Errorf("Paddle calls for the new subscription = %d, want 1 (the old verdict is not reused)", n)
	}
	var sub string
	if err := p.db.QueryRow(`SELECT subscription_id FROM user_subscriptions WHERE user_id = ?`, a.browser.userID).Scan(&sub); err != nil {
		t.Fatalf("read link: %v", err)
	}
	if sub != "sub_second1" || p.count(t, "user_subscriptions") != 1 {
		t.Errorf("link = %q (rows %d), want sub_second1 replacing the old link", sub, p.count(t, "user_subscriptions"))
	}
}
