package dbtest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/db"
)

// Open returns a migrated database in a new temporary file for one test.
func Open(t testing.TB) *db.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	d, err := db.Open(path)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	if d == nil || d.DB == nil {
		t.Fatal("db.Open returned no database")
	}
	// Why: Cleanup runs LIFO, so Close runs before TempDir removal (Windows cannot delete open WAL files).
	t.Cleanup(func() { _ = d.Close() })
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}
	return d
}
