package main

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

const (
	accountA = "00000000-0000-4000-8000-00000000000a"
	emailA   = "owner@example.com"
)

type cliResult struct {
	code   int
	stdout string
	stderr string
}

func run(t *testing.T, dbPath string, args ...string) cliResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	lookup := func(k string) (string, bool) {
		if k == "MOADM_DB_PATH" {
			return dbPath, true
		}
		return "", false
	}
	code := runCLI(args, &stdout, &stderr, lookup)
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
	if _, err := db.Exec(`INSERT INTO accounts (id, email, password_hash, created_at) VALUES (?, ?, 'hash', '2026-01-01T00:00:00.000Z')`,
		accountA, emailA); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	return path, db
}

func linkedSub(t *testing.T, db *sql.DB) (string, int) {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM account_subscriptions`).Scan(&n); err != nil {
		t.Fatalf("count links: %v", err)
	}
	var sub string
	_ = db.QueryRow(`SELECT subscription_id FROM account_subscriptions WHERE account_id = ?`, accountA).Scan(&sub)
	return sub, n
}

func TestCLI_AC12_LinkListUnlink(t *testing.T) {
	path, db := newDB(t)

	if res := run(t, path, "link", "--email", "  Owner@Example.com ", "--subscription", "sub_x"); res.code != 0 {
		t.Fatalf("link exit = %d stderr %q, want 0", res.code, res.stderr)
	}
	if sub, n := linkedSub(t, db); sub != "sub_x" || n != 1 {
		t.Fatalf("link row = %q (rows %d), want sub_x and 1 row", sub, n)
	}

	if res := run(t, path, "link", "--email", emailA, "--subscription", "sub_y"); res.code != 0 {
		t.Fatalf("relink exit = %d stderr %q, want 0", res.code, res.stderr)
	}
	if sub, n := linkedSub(t, db); sub != "sub_y" || n != 1 {
		t.Fatalf("relink row = %q (rows %d), want sub_y replacing the old link", sub, n)
	}

	listed := run(t, path, "list")
	if listed.code != 0 {
		t.Fatalf("list exit = %d stderr %q", listed.code, listed.stderr)
	}
	if !strings.Contains(listed.stdout, emailA) || !strings.Contains(listed.stdout, "sub_y") {
		t.Errorf("list output %q missing email or subscription", listed.stdout)
	}

	if res := run(t, path, "unlink", "--email", emailA); res.code != 0 {
		t.Fatalf("unlink exit = %d stderr %q", res.code, res.stderr)
	}
	if _, n := linkedSub(t, db); n != 0 {
		t.Errorf("rows after unlink = %d, want 0", n)
	}
	if res := run(t, path, "unlink", "--email", emailA); res.code != exitFailure {
		t.Errorf("second unlink exit = %d, want %d", res.code, exitFailure)
	}
}

func TestCLI_EC32_InvalidSubscriptionID(t *testing.T) {
	path, db := newDB(t)
	if res := run(t, path, "link", "--email", emailA, "--subscription", "sub_ok"); res.code != 0 {
		t.Fatalf("baseline link exit = %d stderr %q", res.code, res.stderr)
	}

	res := run(t, path, "link", "--email", emailA, "--subscription", "sub_x/../a")
	if res.code != exitUsage {
		t.Fatalf("link with invalid subscription exit = %d, want %d", res.code, exitUsage)
	}
	if sub, n := linkedSub(t, db); sub != "sub_ok" || n != 1 {
		t.Errorf("link row = %q (rows %d), want sub_ok unchanged", sub, n)
	}
}

func TestCLI_UnknownOrInvalidEmail(t *testing.T) {
	path, db := newDB(t)
	cases := []struct {
		name  string
		email string
		want  int
	}{
		{"no account", "nobody@example.com", exitFailure},
		{"invalid email", "not-an-email", exitUsage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, path, "link", "--email", tc.email, "--subscription", "sub_x")
			if res.code != tc.want {
				t.Errorf("exit = %d stderr %q, want %d", res.code, res.stderr, tc.want)
			}
		})
	}
	if _, n := linkedSub(t, db); n != 0 {
		t.Errorf("rows = %d, want 0", n)
	}
}
