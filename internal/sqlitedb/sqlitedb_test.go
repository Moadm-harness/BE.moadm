package sqlitedb_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sqlitedb.Open(path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	if db == nil {
		t.Fatalf("Open(%q) returned nil db", path)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestOpen_EC34_PathWithSpecialCharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "my dir %20 #1 한글", "moadm db.db")
	ctx := context.Background()

	db := openDB(t, path)
	if _, err := db.ExecContext(ctx, `CREATE TABLE t (v TEXT)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO t (v) VALUES ('ok')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file not created at exact path %q: %v", path, err)
	}

	reopened := openDB(t, path)
	var v string
	if err := reopened.QueryRowContext(ctx, `SELECT v FROM t`).Scan(&v); err != nil || v != "ok" {
		t.Fatalf("reopen read = %q, %v; want ok", v, err)
	}
}

func TestMigrate_EC33_DatabaseVersionNewerThanCode(t *testing.T) {
	ctx := context.Background()
	db := openDB(t, filepath.Join(t.TempDir(), "m.db"))

	newer := []sqlitedb.Migration{
		{Module: "demo", Version: 1, SQL: `CREATE TABLE a (id INTEGER PRIMARY KEY)`},
		{Module: "demo", Version: 2, SQL: `CREATE TABLE b (id INTEGER PRIMARY KEY)`},
	}
	if err := sqlitedb.Migrate(ctx, db, newer); err != nil {
		t.Fatalf("Migrate v2: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('a','b')`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("tables after migrate = %d, %v; want 2", n, err)
	}

	err := sqlitedb.Migrate(ctx, db, newer[:1])
	if err == nil {
		t.Fatal("Migrate with older code error = nil, want failure")
	}
	if !errors.Is(err, sqlitedb.ErrSchemaTooNew) {
		t.Errorf("error = %v, want ErrSchemaTooNew", err)
	}
}
