package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/credential"
)

// Credentials implements credential.Repository.
type Credentials struct {
	db *sql.DB
}

var _ credential.Repository = (*Credentials)(nil)

// NewCredentials returns a Credentials backed by db.
func NewCredentials(db *sql.DB) *Credentials {
	return &Credentials{db: db}
}

// AliasExists reports whether the user has a key with alias.
func (s *Credentials) AliasExists(ctx context.Context, userID, alias string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_credentials WHERE user_id = ? AND alias = ?)`,
		userID, alias).Scan(&exists)
	return exists, err
}

// Insert stores a key. A duplicate alias for the same user returns credential.ErrAliasConflict.
func (s *Credentials) Insert(ctx context.Context, c credential.Credential, ciphertext []byte) error {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO cloud_credentials (id, user_id, provider, alias, access_key_id, secret_ciphertext, account_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id, alias) DO NOTHING`,
		c.ID, c.UserID, c.Provider, c.Alias, c.AccessKeyID, ciphertext, c.AccountID, c.CreatedAt.Unix())
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return credential.ErrAliasConflict
	}
	return nil
}

// List returns the user's keys, oldest first.
func (s *Credentials) List(ctx context.Context, userID string) ([]credential.Credential, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, provider, alias, access_key_id, account_id, created_at
		FROM cloud_credentials WHERE user_id = ? ORDER BY created_at, alias`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []credential.Credential
	for rows.Next() {
		c := credential.Credential{UserID: userID}
		var created int64
		if err := rows.Scan(&c.ID, &c.Provider, &c.Alias, &c.AccessKeyID, &c.AccountID, &created); err != nil {
			return nil, err
		}
		c.CreatedAt = time.Unix(created, 0)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Delete deletes the user's key. A key of another user returns credential.ErrNotFound.
func (s *Credentials) Delete(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM cloud_credentials WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return credential.ErrNotFound
	}
	return nil
}

// FindByAlias returns the row id and provider of the user's key with alias.
func (s *Credentials) FindByAlias(ctx context.Context, userID, alias string) (cloud.Ref, error) {
	var ref cloud.Ref
	err := s.db.QueryRowContext(ctx, `SELECT id, provider FROM cloud_credentials WHERE user_id = ? AND alias = ?`,
		userID, alias).Scan(&ref.ID, &ref.Provider)
	if errors.Is(err, sql.ErrNoRows) {
		return cloud.Ref{}, credential.ErrNotFound
	}
	return ref, err
}

// Secret returns the owner, key id and ciphertext of the key with id.
func (s *Credentials) Secret(ctx context.Context, id string) (credential.Secret, error) {
	var sec credential.Secret
	err := s.db.QueryRowContext(ctx, `SELECT user_id, access_key_id, secret_ciphertext FROM cloud_credentials WHERE id = ?`,
		id).Scan(&sec.UserID, &sec.AccessKeyID, &sec.Ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return credential.Secret{}, credential.ErrNotFound
	}
	return sec, err
}
