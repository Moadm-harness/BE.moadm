package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/auth"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/token"
)

// Auth implements auth.Repository.
type Auth struct {
	db *sql.DB
}

var _ auth.Repository = (*Auth)(nil)

// NewAuth returns an Auth backed by db.
func NewAuth(db *sql.DB) *Auth {
	return &Auth{db: db}
}

var browserRefreshReuse = reuseCheck{
	lookup: `SELECT used_at, revoked_at, family_id, user_id FROM refresh_tokens WHERE token_hash = ?`,
	revoke: `UPDATE refresh_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at IS NULL`,
}

// CreateLoginLink stores a link in one statement, unless the same email got a link after RecentSince.
func (s *Auth) CreateLoginLink(ctx context.Context, l auth.NewLoginLink) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO login_links (email, token_hash, created_at, expires_at)
		SELECT ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM login_links WHERE email = ? AND created_at > ?)`,
		l.Email, l.TokenHash, l.CreatedAt.Unix(), l.ExpiresAt.Unix(), l.Email, l.RecentSince.Unix())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, auth.ErrRateLimited
	}
	return res.LastInsertId()
}

// DeleteLoginLink deletes the link row with id.
func (s *Auth) DeleteLoginLink(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM login_links WHERE id = ?`, id)
	return err
}

// ConsumeLinkAndIssue consumes a link, creates the user on first login and stores a new refresh family.
func (s *Auth) ConsumeLinkAndIssue(ctx context.Context, p auth.LinkIssue) (auth.User, token.Outcome, error) {
	var user auth.User
	outcome := token.Missing
	now := p.Now.Unix()
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			UPDATE login_links SET used_at = ?
			WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?
			RETURNING email`, now, p.TokenHash, now).Scan(&user.Email)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, created_at) VALUES (?, ?, ?) ON CONFLICT (email) DO NOTHING`,
			p.NewUserID, user.Email, now); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, user.Email).Scan(&user.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO refresh_tokens (token_hash, family_id, user_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
			p.RefreshHash, p.FamilyID, user.ID, now, p.RefreshExpiresAt.Unix()); err != nil {
			return err
		}
		outcome = token.Consumed
		return nil
	})
	if err != nil {
		return auth.User{}, token.Missing, err
	}
	return user, outcome, nil
}

// RotateRefresh consumes a browser refresh token and stores its replacement in the same family.
func (s *Auth) RotateRefresh(ctx context.Context, p auth.RefreshRotation) (auth.RotationResult, error) {
	var res auth.RotationResult
	now := p.Now.Unix()
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			UPDATE refresh_tokens SET used_at = ?
			WHERE token_hash = ? AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?
			RETURNING user_id, family_id`, now, p.OldHash, now).Scan(&res.UserID, &res.FamilyID)
		if errors.Is(err, sql.ErrNoRows) {
			r, err := browserRefreshReuse.run(ctx, tx, p.OldHash, p.Now, p.Grace)
			res = auth.RotationResult{Outcome: r.outcome, UserID: r.userID, FamilyID: r.familyID}
			return err
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO refresh_tokens (token_hash, family_id, user_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
			p.NewHash, res.FamilyID, res.UserID, now, p.NewExpiresAt.Unix()); err != nil {
			return err
		}
		res.Outcome = token.Consumed
		return nil
	})
	if err != nil {
		return auth.RotationResult{}, err
	}
	return res, nil
}
