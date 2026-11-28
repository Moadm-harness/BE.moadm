package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

const selectKey = `SELECT account_id, key_hash, key_ciphertext, key_prefix, created_at FROM account_keys WHERE account_id = ?`

// AccountKeyRepository stores the one account key of each account.
type AccountKeyRepository struct {
	db *sql.DB
}

// NewAccountKeyRepository returns a repository backed by db.
func NewAccountKeyRepository(db *sql.DB) *AccountKeyRepository {
	return &AccountKeyRepository{db: db}
}

// GetOrCreate stores candidate only when the account has no key, then returns the stored key.
func (r *AccountKeyRepository) GetOrCreate(ctx context.Context, candidate account.Key) (_ account.Key, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return account.Key{}, fmt.Errorf("begin account key: %w", err)
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO account_keys (account_id, key_hash, key_ciphertext, key_prefix, created_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (account_id) DO NOTHING`,
		candidate.AccountID, candidate.Hash, candidate.Ciphertext, candidate.Prefix, clock.Format(candidate.CreatedAt)); err != nil {
		return account.Key{}, fmt.Errorf("insert account key: %w", err)
	}
	stored, err := scanKey(tx.QueryRowContext(ctx, selectKey, candidate.AccountID))
	if err != nil {
		return account.Key{}, err
	}
	if err = tx.Commit(); err != nil {
		return account.Key{}, fmt.Errorf("commit account key: %w", err)
	}
	return stored, nil
}

// Replace stores k as the account's only key. The previous key stops working at once.
func (r *AccountKeyRepository) Replace(ctx context.Context, k account.Key) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO account_keys (account_id, key_hash, key_ciphertext, key_prefix, created_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (account_id) DO UPDATE SET
		     key_hash = excluded.key_hash,
		     key_ciphertext = excluded.key_ciphertext,
		     key_prefix = excluded.key_prefix,
		     created_at = excluded.created_at`,
		k.AccountID, k.Hash, k.Ciphertext, k.Prefix, clock.Format(k.CreatedAt))
	if err != nil {
		return fmt.Errorf("replace account key: %w", err)
	}
	return nil
}

// Delete removes the account's key. It succeeds when there is no key.
func (r *AccountKeyRepository) Delete(ctx context.Context, accountID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM account_keys WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("delete account key: %w", err)
	}
	return nil
}

// FindByAccount returns the account's key, or account.ErrKeyNotFound.
func (r *AccountKeyRepository) FindByAccount(ctx context.Context, accountID string) (account.Key, error) {
	return scanKey(r.db.QueryRowContext(ctx, selectKey, accountID))
}

// FindAccountIDByHash returns the owner of the key with hash, or account.ErrKeyNotFound.
func (r *AccountKeyRepository) FindAccountIDByHash(ctx context.Context, hash string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT account_id FROM account_keys WHERE key_hash = ?`, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", account.ErrKeyNotFound
	}
	if err != nil {
		return "", fmt.Errorf("select account key by hash: %w", err)
	}
	return id, nil
}

func scanKey(row rowScanner) (account.Key, error) {
	var k account.Key
	var created string
	err := row.Scan(&k.AccountID, &k.Hash, &k.Ciphertext, &k.Prefix, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return account.Key{}, account.ErrKeyNotFound
	}
	if err != nil {
		return account.Key{}, fmt.Errorf("select account key: %w", err)
	}
	if k.CreatedAt, err = parseTime("account_keys.created_at", created); err != nil {
		return account.Key{}, err
	}
	return k, nil
}
