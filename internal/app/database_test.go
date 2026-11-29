package app_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"

	_ "modernc.org/sqlite"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

func schemaSnapshot(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT type || ':' || name || ':' || COALESCE(sql, '') FROM sqlite_master ORDER BY type, name`)
	if err != nil {
		t.Fatalf("read sqlite_master: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scan sqlite_master: %v", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate sqlite_master: %v", err)
	}
	return out
}

func countRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func TestEC36_Migrations(t *testing.T) {
	ctx := context.Background()

	t.Run("reopen_applied_db_changes_nothing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "moadm.db")
		db, err := app.OpenDatabase(ctx, path, app.EmbeddedMigrations())
		if err != nil || db == nil {
			t.Fatalf("first OpenDatabase: db=%v err=%v", db != nil, err)
		}
		if _, err := db.Exec(`INSERT INTO accounts (id, email, password_hash, created_at) VALUES (?, ?, ?, ?)`,
			"00000000-0000-4000-8000-000000000001", "keep@example.com", "hash", "2026-01-01T00:00:00.000Z"); err != nil {
			_ = db.Close()
			t.Fatalf("insert account: %v", err)
		}
		before := schemaSnapshot(t, db)
		versionsBefore := countRows(t, db, `SELECT COUNT(*) FROM schema_migrations`)
		if err := db.Close(); err != nil {
			t.Fatalf("close first db: %v", err)
		}

		db2, err := app.OpenDatabase(ctx, path, app.EmbeddedMigrations())
		if err != nil || db2 == nil {
			t.Fatalf("second OpenDatabase: db=%v err=%v", db2 != nil, err)
		}
		t.Cleanup(func() { _ = db2.Close() })
		if after := schemaSnapshot(t, db2); !reflect.DeepEqual(after, before) {
			t.Errorf("schema changed on reopen:\nbefore=%v\nafter=%v", before, after)
		}
		if got := countRows(t, db2, `SELECT COUNT(*) FROM schema_migrations`); got != versionsBefore {
			t.Errorf("schema_migrations rows = %d, want %d", got, versionsBefore)
		}
		if got := countRows(t, db2, `SELECT COUNT(*) FROM accounts WHERE email = ?`, "keep@example.com"); got != 1 {
			t.Errorf("existing account rows = %d, want 1", got)
		}
	})

	t.Run("failed_migration_leaves_no_table", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "moadm.db")
		broken := fstest.MapFS{
			"0001_init.sql": &fstest.MapFile{Data: []byte("CREATE TABLE ec_partial (x INTEGER);\nTHIS IS NOT VALID SQL;\n")},
		}
		db, err := app.OpenDatabase(ctx, path, broken)
		if db != nil {
			_ = db.Close()
		}
		if err == nil {
			t.Errorf("OpenDatabase with a broken migration returned nil error")
		}

		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("open raw db: %v", err)
		}
		t.Cleanup(func() { _ = raw.Close() })
		if got := countRows(t, raw, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'ec_partial'`); got != 0 {
			t.Errorf("table from the failed migration remains (count %d)", got)
		}
	})
}
