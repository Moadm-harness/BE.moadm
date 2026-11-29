package db_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/db"
)

func TestAC15_MigrateEmptyFileTwice(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "empty.db")

	for run := 1; run <= 2; run++ {
		d, err := db.Open(path)
		if err != nil {
			t.Fatalf("run %d: Open: %v", run, err)
		}
		if d == nil || d.DB == nil {
			t.Fatalf("run %d: Open returned no database", run)
		}
		if err := d.Migrate(ctx); err != nil {
			_ = d.Close()
			t.Fatalf("run %d: Migrate: %v", run, err)
		}
		for _, table := range []string{"users", "magic_link_tokens", "refresh_tokens", "subscriptions", "webhook_events"} {
			var n int
			err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n)
			if err != nil || n != 1 {
				t.Errorf("run %d: table %s exists = %d (err %v), want 1", run, table, n, err)
			}
		}
		if err := d.Close(); err != nil {
			t.Fatalf("run %d: Close: %v", run, err)
		}
	}
}
