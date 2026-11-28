package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

var keyPattern = regexp.MustCompile(`mk_[A-Za-z0-9_-]{43}`)

type cliResult struct {
	code   int
	stdout string
	stderr string
}

func run(t *testing.T, dbPath string, args ...string) cliResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	env := func(k string) string {
		if k == "DB_PATH" {
			return dbPath
		}
		return ""
	}
	code := runCLI(args, &stdout, &stderr, env)
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sqlitedb.Open(path)
	if err != nil || db == nil {
		t.Fatalf("sqlitedb.Open = %v, %v", db, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func apiKeyRows(t *testing.T, db *sql.DB) [][]string {
	t.Helper()
	rows, err := db.Query(`SELECT * FROM api_keys`)
	if err != nil {
		t.Fatalf("select api_keys: %v", err)
	}
	defer func() { _ = rows.Close() }()
	cols, _ := rows.Columns()
	var out [][]string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan: %v", err)
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = v.String
		}
		out = append(out, row)
	}
	return out
}

func TestCLI_AC12_CreateListRevoke(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "moadm.db")

	created := run(t, dbPath, "create", "--subscription", "sub_x", "--label", "a")
	if created.code != 0 {
		t.Fatalf("create exit = %d stderr %q, want 0", created.code, created.stderr)
	}
	keys := keyPattern.FindAllString(created.stdout, -1)
	if len(keys) != 1 {
		t.Fatalf("stdout %q has %d keys, want exactly 1", created.stdout, len(keys))
	}
	key := keys[0]
	if strings.Contains(created.stderr, key) {
		t.Error("plaintext key written to stderr")
	}

	db := openDB(t, dbPath)
	rows := apiKeyRows(t, db)
	if len(rows) != 1 {
		t.Fatalf("api_keys rows = %d, want 1", len(rows))
	}
	hashStored := false
	for _, col := range rows[0] {
		if strings.Contains(col, key) {
			t.Errorf("api_keys column holds plaintext key")
		}
		if col == auth.Hash(key) {
			hashStored = true
		}
	}
	if !hashStored {
		t.Errorf("api_keys row %v does not hold auth.Hash(key)", rows[0])
	}

	listed := run(t, dbPath, "list")
	if listed.code != 0 {
		t.Fatalf("list exit = %d stderr %q", listed.code, listed.stderr)
	}
	if strings.Contains(listed.stdout, key) {
		t.Error("list output contains plaintext key")
	}
	if !strings.Contains(listed.stdout, "sub_x") || !strings.Contains(listed.stdout, "a") {
		t.Errorf("list output %q missing subscription or label", listed.stdout)
	}

	var id int64
	if err := db.QueryRow(`SELECT id FROM api_keys`).Scan(&id); err != nil {
		t.Fatalf("select id: %v", err)
	}
	revoked := run(t, dbPath, "revoke", "--id", strconv.FormatInt(id, 10))
	if revoked.code != 0 {
		t.Fatalf("revoke exit = %d stderr %q", revoked.code, revoked.stderr)
	}
	if _, err := auth.NewSQLiteKeyStore(db).SubscriptionForKey(ctx, auth.Hash(key)); !errors.Is(err, auth.ErrKeyNotFound) {
		t.Errorf("lookup after revoke error = %v, want ErrKeyNotFound", err)
	}

	t.Run("revoke unknown id", func(t *testing.T) {
		res := run(t, dbPath, "revoke", "--id", "9999")
		if res.code != 1 || !strings.Contains(res.stderr, "key not found") {
			t.Errorf("exit = %d stderr %q, want 1 and key not found", res.code, res.stderr)
		}
	})
}

func TestCLI_EC32_InvalidSubscriptionID(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "moadm.db")
	if res := run(t, dbPath, "create", "--subscription", "sub_ok", "--label", "seed"); res.code != 0 {
		t.Fatalf("baseline create exit = %d stderr %q", res.code, res.stderr)
	}

	res := run(t, dbPath, "create", "--subscription", "sub_x/../a", "--label", "bad")
	if res.code == 0 {
		t.Fatal("create with invalid subscription exit = 0, want failure")
	}
	if keyPattern.MatchString(res.stdout) {
		t.Error("key printed for invalid subscription")
	}
	if n := len(apiKeyRows(t, openDB(t, dbPath))); n != 1 {
		t.Errorf("api_keys rows = %d, want 1 (unchanged)", n)
	}
}
