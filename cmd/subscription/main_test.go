package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

const (
	accountA     = "00000000-0000-4000-8000-00000000000a"
	accountB     = "00000000-0000-4000-8000-00000000000b"
	emailA       = "owner@example.com"
	emailB       = "other@example.com"
	monthlyPrice = "pri_month"
	yearlyPrice  = "pri_year"
)

var paddleTime = time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)

type cliResult struct {
	code   int
	stdout string
	stderr string
}

// fakeGateway answers GetSubscription from a fixed map; the other calls are never made by the CLI.
type fakeGateway struct {
	usecase.PaddleGateway
	mu    sync.Mutex
	snaps map[string]paddle.Snapshot
	calls int
}

func (g *fakeGateway) GetSubscription(_ context.Context, id string) (paddle.Snapshot, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	snap, ok := g.snaps[id]
	if !ok {
		return paddle.Snapshot{}, errors.New("paddle: not found")
	}
	return snap, nil
}

func snapshot(id, status, priceID string) paddle.Snapshot {
	start, end := paddleTime, paddleTime.AddDate(0, 1, 0)
	return paddle.Snapshot{
		ID: id, CustomerID: "ctm_" + id, Status: status, PriceIDs: []string{priceID},
		CurrentPeriodStart: &start, CurrentPeriodEnd: &end, CreatedAt: paddleTime, UpdatedAt: paddleTime.Add(time.Hour),
	}
}

func useGateway(t *testing.T, snaps ...paddle.Snapshot) *fakeGateway {
	t.Helper()
	gw := &fakeGateway{snaps: map[string]paddle.Snapshot{}}
	for _, s := range snaps {
		gw.snaps[s.ID] = s
	}
	prev := newGateway
	newGateway = func(string, string) (usecase.PaddleGateway, error) { return gw, nil }
	t.Cleanup(func() { newGateway = prev })
	return gw
}

func run(t *testing.T, dbPath string, extra map[string]string, args ...string) cliResult {
	t.Helper()
	env := map[string]string{
		"MOADM_DB_PATH":                 dbPath,
		"MOADM_PADDLE_API_KEY":          "pdl_test_key_value",
		"MOADM_PADDLE_PRICE_ID_MONTHLY": monthlyPrice,
		"MOADM_PADDLE_PRICE_ID_YEARLY":  yearlyPrice,
	}
	for k, v := range extra {
		if v == "" {
			delete(env, k)
			continue
		}
		env[k] = v
	}
	var stdout, stderr bytes.Buffer
	code := runCLI(args, &stdout, &stderr, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func newDB(t *testing.T) (string, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "moadm.db")
	db, err := app.OpenDatabase(context.Background(), path, app.EmbeddedMigrations())
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for id, email := range map[string]string{accountA: emailA, accountB: emailB} {
		if _, err := db.Exec(`INSERT INTO accounts (id, email, password_hash, created_at) VALUES (?, ?, 'hash', '2026-01-01T00:00:00.000Z')`, id, email); err != nil {
			t.Fatalf("insert account: %v", err)
		}
	}
	return path, db
}

func link(t *testing.T, db *sql.DB, accountID, subscriptionID string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO account_subscriptions (account_id, subscription_id, created_at, updated_at) VALUES (?, ?, '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`,
		accountID, subscriptionID); err != nil {
		t.Fatalf("insert link: %v", err)
	}
}

func subscriptionRows(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM subscriptions`).Scan(&n); err != nil {
		t.Fatalf("count subscriptions: %v", err)
	}
	return n
}

func TestCLI_List(t *testing.T) {
	path, db := newDB(t)
	link(t, db, accountA, "sub_x")

	res := run(t, path, nil, "list")
	if res.code != exitOK {
		t.Fatalf("list exit = %d stderr %q, want 0", res.code, res.stderr)
	}
	if !strings.Contains(res.stdout, emailA) || !strings.Contains(res.stdout, "sub_x") {
		t.Errorf("list output %q missing email or subscription", res.stdout)
	}
}

func TestCLI_RemovedCommandsAreUnknown(t *testing.T) {
	path, _ := newDB(t)
	for _, name := range []string{"link", "unlink"} {
		if res := run(t, path, nil, name, "--email", emailA); res.code != exitUsage {
			t.Errorf("%s exit = %d, want %d", name, res.code, exitUsage)
		}
	}
}

func TestCLI_Backfill_CopiesLinkAndIsIdempotent(t *testing.T) {
	path, db := newDB(t)
	link(t, db, accountA, "sub_x")
	useGateway(t, snapshot("sub_x", "past_due", monthlyPrice))

	for i := 1; i <= 2; i++ {
		res := run(t, path, nil, "backfill")
		if res.code != exitOK {
			t.Fatalf("backfill #%d exit = %d stdout %q stderr %q, want 0", i, res.code, res.stdout, res.stderr)
		}
	}
	if n := subscriptionRows(t, db); n != 1 {
		t.Fatalf("subscriptions rows = %d, want 1 after running twice", n)
	}
	var account, status, plan string
	if err := db.QueryRow(`SELECT account_id, status, plan_code FROM subscriptions WHERE paddle_subscription_id = 'sub_x'`).Scan(&account, &status, &plan); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if account != accountA || status != "past_due" || plan != "pro" {
		t.Errorf("row = account %q status %q plan %q, want %s past_due pro", account, status, plan, accountA)
	}
}

func TestCLI_Backfill_DryRunWritesNothing(t *testing.T) {
	path, db := newDB(t)
	link(t, db, accountA, "sub_x")
	gw := useGateway(t, snapshot("sub_x", "active", monthlyPrice))

	res := run(t, path, nil, "backfill", "--dry-run")
	if res.code != exitOK {
		t.Fatalf("dry run exit = %d stdout %q stderr %q, want 0", res.code, res.stdout, res.stderr)
	}
	if n := subscriptionRows(t, db); n != 0 {
		t.Errorf("subscriptions rows = %d, want 0 after a dry run", n)
	}
	if gw.calls != 1 {
		t.Errorf("Paddle calls = %d, want 1", gw.calls)
	}
	if !strings.Contains(res.stdout, "dry run") {
		t.Errorf("output %q does not say it was a dry run", res.stdout)
	}
}

// One bad link must not stop the others, and the exit code must tell the operator something was left behind.
func TestCLI_Backfill_ReportsFailuresAndContinues(t *testing.T) {
	path, db := newDB(t)
	link(t, db, accountA, "sub_unknown_price")
	link(t, db, accountB, "sub_good")
	useGateway(t,
		snapshot("sub_unknown_price", "active", "pri_other"),
		snapshot("sub_good", "active", yearlyPrice),
	)

	res := run(t, path, nil, "backfill")
	if res.code != exitFailure {
		t.Fatalf("exit = %d, want %d", res.code, exitFailure)
	}
	if !strings.Contains(res.stdout, "FAIL") || !strings.Contains(res.stdout, "sub_unknown_price") {
		t.Errorf("output %q does not report the unknown price", res.stdout)
	}
	if n := subscriptionRows(t, db); n != 1 {
		t.Errorf("subscriptions rows = %d, want 1 (the good link still copied)", n)
	}
}

func TestCLI_Backfill_PaddleErrorIsReported(t *testing.T) {
	path, db := newDB(t)
	link(t, db, accountA, "sub_gone")
	useGateway(t)

	res := run(t, path, nil, "backfill")
	if res.code != exitFailure || !strings.Contains(res.stdout, "sub_gone") {
		t.Errorf("exit = %d stdout %q, want %d naming sub_gone", res.code, res.stdout, exitFailure)
	}
}

func TestCLI_Backfill_NeedsPaddleSettings(t *testing.T) {
	path, db := newDB(t)
	link(t, db, accountA, "sub_x")
	gw := useGateway(t, snapshot("sub_x", "active", monthlyPrice))

	for _, missing := range []string{"MOADM_PADDLE_API_KEY", "MOADM_PADDLE_PRICE_ID_MONTHLY", "MOADM_PADDLE_PRICE_ID_YEARLY"} {
		res := run(t, path, map[string]string{missing: ""}, "backfill")
		if res.code != exitFailure || !strings.Contains(res.stderr, missing) {
			t.Errorf("without %s: exit = %d stderr %q, want %d naming it", missing, res.code, res.stderr, exitFailure)
		}
	}
	if gw.calls != 0 || subscriptionRows(t, db) != 0 {
		t.Errorf("Paddle calls = %d, rows = %d, want nothing done without settings", gw.calls, subscriptionRows(t, db))
	}
}

// flag stops at the first non-flag word, so `backfill dry-run` must not run as a real backfill.
func TestCLI_RejectsStrayArguments(t *testing.T) {
	path, db := newDB(t)
	link(t, db, accountA, "sub_x")
	gw := useGateway(t, snapshot("sub_x", "active", monthlyPrice))

	for _, args := range [][]string{{"backfill", "dry-run"}, {"list", "extra"}} {
		if res := run(t, path, nil, args...); res.code != exitUsage {
			t.Errorf("%v exit = %d, want %d", args, res.code, exitUsage)
		}
	}
	if gw.calls != 0 || subscriptionRows(t, db) != 0 {
		t.Errorf("Paddle calls = %d, rows = %d, want nothing done", gw.calls, subscriptionRows(t, db))
	}
}
