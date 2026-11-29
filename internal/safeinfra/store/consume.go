package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/token"
)

func inTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type reuseCheck struct {
	// Why: lookup returns used_at, revoked_at, family_id and user_id for one hash.
	lookup string
	// Why: revoke takes (now, family_id) and must skip rows that are already revoked.
	revoke string
}

type reuseResult struct {
	outcome  token.Outcome
	familyID string
	userID   string
}

// Why: used_at is checked before expiry so that any reuse is detected; only a reuse after the grace
// period revokes the family, and an already revoked value is not revoked again.
func (c reuseCheck) run(ctx context.Context, tx *sql.Tx, hash string, now time.Time, grace time.Duration) (reuseResult, error) {
	var usedAt, revokedAt sql.NullInt64
	var res reuseResult
	err := tx.QueryRowContext(ctx, c.lookup, hash).Scan(&usedAt, &revokedAt, &res.familyID, &res.userID)
	if errors.Is(err, sql.ErrNoRows) {
		res.outcome = token.Missing
		return res, nil
	}
	if err != nil {
		return res, err
	}
	switch {
	case !usedAt.Valid:
		res.outcome = token.Missing
	case revokedAt.Valid, now.Before(time.Unix(usedAt.Int64, 0).Add(grace)):
		res.outcome = token.Reused
	default:
		if _, err := tx.ExecContext(ctx, c.revoke, now.Unix(), res.familyID); err != nil {
			return res, err
		}
		res.outcome = token.Revoked
	}
	return res, nil
}
