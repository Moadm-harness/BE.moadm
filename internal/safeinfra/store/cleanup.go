package store

import (
	"context"
	"database/sql"
	"log/slog"
	"time"
)

const (
	cleanupBatch = 500
	cleanupDelay = 24 * time.Hour
)

var expiringTables = []string{"login_links", "oauth_auth_requests", "oauth_codes", "refresh_tokens", "oauth_tokens"}

// Cleanup deletes rows that expired more than 24 hours before now, in batches of 500 rows.
func Cleanup(ctx context.Context, db *sql.DB, now time.Time) error {
	cutoff := now.Add(-cleanupDelay).Unix()
	for _, table := range expiringTables {
		query := `DELETE FROM ` + table + ` WHERE id IN (SELECT id FROM ` + table + ` WHERE expires_at <= ? LIMIT ?)` //nolint:gosec // Why: table comes from the fixed expiringTables list.
		for {
			res, err := db.ExecContext(ctx, query, cutoff, cleanupBatch)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n < cleanupBatch {
				break
			}
		}
	}
	return nil
}

// RunCleanup runs Cleanup now and then every interval until ctx is done.
func RunCleanup(ctx context.Context, db *sql.DB, now func() time.Time, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := Cleanup(ctx, db, now()); err != nil && ctx.Err() == nil {
			log.Error("expired row cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
