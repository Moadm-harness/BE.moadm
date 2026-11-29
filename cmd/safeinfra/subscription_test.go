package main

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/store"
)

const (
	cliUserID = "user-0001"
	cliEmail  = "owner@example.com"
)

type cliResult struct {
	code   int
	stdout string
	stderr string
}

func runCLI(t *testing.T, dbPath string, args ...string) cliResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	getenv := func(k string) string {
		if k == "DATABASE_PATH" {
			return dbPath
		}
		return ""
	}
	code := run(args, getenv, &stdout, &stderr)
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func newCLIDB(t *testing.T) (string, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "safeinfra.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatalf("store.Migrate: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, email, created_at) VALUES (?, ?, 1)`, cliUserID, cliEmail); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	return path, db
}

func linkedSubscription(t *testing.T, db *sql.DB) (string, int) {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM user_subscriptions`).Scan(&n); err != nil {
		t.Fatalf("count links: %v", err)
	}
	var sub string
	_ = db.QueryRow(`SELECT subscription_id FROM user_subscriptions WHERE user_id = ?`, cliUserID).Scan(&sub)
	return sub, n
}

func TestSubscriptionCLI_AC14(t *testing.T) {
	path, db := newCLIDB(t)

	linked := runCLI(t, path, "subscription", "link", "--email", " Owner@Example.com ", "--subscription", "sub_01abc")
	if linked.code != exitOK {
		t.Fatalf("link exit = %d, stderr %q; want 0", linked.code, linked.stderr)
	}
	if sub, n := linkedSubscription(t, db); sub != "sub_01abc" || n != 1 {
		t.Fatalf("link row = %q (rows %d), want sub_01abc and 1 row", sub, n)
	}

	listed := runCLI(t, path, "subscription", "list")
	if listed.code != exitOK {
		t.Fatalf("list exit = %d, stderr %q; want 0", listed.code, listed.stderr)
	}
	if !strings.Contains(listed.stdout, cliEmail) || !strings.Contains(listed.stdout, "sub_01abc") {
		t.Fatalf("list output %q, want the email %s and sub_01abc", listed.stdout, cliEmail)
	}

	unlinked := runCLI(t, path, "subscription", "unlink", "--email", cliEmail)
	if unlinked.code != exitOK {
		t.Fatalf("unlink exit = %d, stderr %q; want 0", unlinked.code, unlinked.stderr)
	}
	if _, n := linkedSubscription(t, db); n != 0 {
		t.Fatalf("rows after unlink = %d, want 0", n)
	}
	after := runCLI(t, path, "subscription", "list")
	if after.code != exitOK || strings.Contains(after.stdout, cliEmail) || strings.Contains(after.stdout, "sub_01abc") {
		t.Fatalf("list after unlink: exit %d, output %q; want 0 and no link", after.code, after.stdout)
	}
}

func TestSubscriptionCLI_EC15(t *testing.T) {
	path, db := newCLIDB(t)
	cases := []struct {
		name  string
		email string
		sub   string
		want  int
	}{
		{"등록되지 않은 이메일", "nobody@example.com", "sub_01abc", exitFailure},
		{"형식이 틀린 구독 ID", cliEmail, "sub_x/../a", exitUsage},
		{"대문자가 있는 구독 ID", cliEmail, "sub_ABC", exitUsage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := runCLI(t, path, "subscription", "link", "--email", tc.email, "--subscription", tc.sub)
			if res.code != tc.want {
				t.Fatalf("exit = %d, stderr %q; want %d", res.code, res.stderr, tc.want)
			}
			if _, n := linkedSubscription(t, db); n != 0 {
				t.Fatalf("rows = %d, want 0 (nothing stored)", n)
			}
		})
	}
}

func TestSubscriptionCLIRelink_EC17(t *testing.T) {
	path, db := newCLIDB(t)
	for _, sub := range []string{"sub_first1", "sub_second1"} {
		if res := runCLI(t, path, "subscription", "link", "--email", cliEmail, "--subscription", sub); res.code != exitOK {
			t.Fatalf("link %s exit = %d, stderr %q", sub, res.code, res.stderr)
		}
	}
	if sub, n := linkedSubscription(t, db); sub != "sub_second1" || n != 1 {
		t.Fatalf("link row = %q (rows %d), want sub_second1 replacing sub_first1", sub, n)
	}
}
