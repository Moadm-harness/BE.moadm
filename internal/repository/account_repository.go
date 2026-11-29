package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

// AccountRepository stores accounts in SQLite.
type AccountRepository struct {
	db *sql.DB
}

// NewAccountRepository returns a repository backed by db.
func NewAccountRepository(db *sql.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

// Create inserts a new account. A taken email gives account.ErrEmailTaken.
func (r *AccountRepository) Create(ctx context.Context, a account.Account) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO accounts (id, email, password_hash, created_at) VALUES (?, ?, ?, ?)`,
		a.ID, a.Email, a.PasswordHash, clock.Format(a.CreatedAt))
	if isUniqueViolation(err) {
		return account.ErrEmailTaken
	}
	if err != nil {
		return fmt.Errorf("insert account: %w", err)
	}
	return nil
}

// FindByEmail returns the account with a normalized email, or account.ErrNotFound.
func (r *AccountRepository) FindByEmail(ctx context.Context, email string) (account.Account, error) {
	var a account.Account
	var created string
	var verified sql.NullString
	err := r.db.QueryRowContext(ctx,
		`SELECT id, email, password_hash, created_at, email_verified_at FROM accounts WHERE email = ?`, email).
		Scan(&a.ID, &a.Email, &a.PasswordHash, &created, &verified)
	if errors.Is(err, sql.ErrNoRows) {
		return account.Account{}, account.ErrNotFound
	}
	if err != nil {
		return account.Account{}, fmt.Errorf("select account: %w", err)
	}
	if a.CreatedAt, err = parseTime("accounts.created_at", created); err != nil {
		return account.Account{}, err
	}
	if verified.Valid {
		if a.EmailVerifiedAt, err = parseTime("accounts.email_verified_at", verified.String); err != nil {
			return account.Account{}, err
		}
	}
	return a, nil
}

// Exists reports whether an account with id exists.
func (r *AccountRepository) Exists(ctx context.Context, id string) (bool, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE id = ?`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("count account: %w", err)
	}
	return n > 0, nil
}

// IsAdmin reports whether the account with id is an operator. A missing account is not one.
func (r *AccountRepository) IsAdmin(ctx context.Context, id string) (bool, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE id = ? AND is_admin = 1`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("read account is_admin: %w", err)
	}
	return n > 0, nil
}
