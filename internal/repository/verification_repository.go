package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

// VerificationRepository stores email verification tokens by their hash.
type VerificationRepository struct {
	db *sql.DB
}

// NewVerificationRepository returns a repository backed by db.
func NewVerificationRepository(db *sql.DB) *VerificationRepository {
	return &VerificationRepository{db: db}
}

// Replace gives the account exactly one live token.
// Why: the link in an older mail must stop working once a newer mail is sent.
func (r *VerificationRepository) Replace(ctx context.Context, accountID, tokenHash string, createdAt, expiresAt time.Time) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace verification: %w", err)
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, `DELETE FROM email_verifications WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("delete old verification: %w", err)
	}
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO email_verifications (token_hash, account_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash, accountID, clock.Format(createdAt), clock.Format(expiresAt)); err != nil {
		return fmt.Errorf("insert verification: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit replace verification: %w", err)
	}
	return nil
}

// LatestCreatedAt returns when the account's live token was made. The bool is false when it has none.
func (r *VerificationRepository) LatestCreatedAt(ctx context.Context, accountID string) (time.Time, bool, error) {
	var created string
	err := r.db.QueryRowContext(ctx,
		`SELECT created_at FROM email_verifications WHERE account_id = ?`, accountID).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("select verification: %w", err)
	}
	t, err := parseTime("email_verifications.created_at", created)
	if err != nil {
		return time.Time{}, false, err
	}
	return t, true, nil
}

// Consume marks the token's account verified and drops its tokens in one transaction.
// An unknown or expired token gives account.ErrInvalidVerificationToken.
func (r *VerificationRepository) Consume(ctx context.Context, tokenHash string, now time.Time) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin consume verification: %w", err)
	}
	defer rollback(tx, &err)

	var accountID, expires string
	err = tx.QueryRowContext(ctx,
		`SELECT account_id, expires_at FROM email_verifications WHERE token_hash = ?`, tokenHash).Scan(&accountID, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		err = account.ErrInvalidVerificationToken
		return err
	}
	if err != nil {
		return fmt.Errorf("select verification: %w", err)
	}
	expiresAt, err := parseTime("email_verifications.expires_at", expires)
	if err != nil {
		return err
	}
	if !now.Before(expiresAt) {
		err = account.ErrInvalidVerificationToken
		return err
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE accounts SET email_verified_at = COALESCE(email_verified_at, ?) WHERE id = ?`, clock.Format(now), accountID); err != nil {
		return fmt.Errorf("mark account verified: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM email_verifications WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("delete verification: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit consume verification: %w", err)
	}
	return nil
}
