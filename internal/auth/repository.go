package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/db"
)

func newSecretToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func newUserID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate user id: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func hasRecentMagicLink(ctx context.Context, q db.DBTX, email string, since time.Time) (bool, error) {
	var exists bool
	err := q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM magic_link_tokens WHERE email = ? AND created_at > ?)`,
		email, since.UnixMicro()).Scan(&exists)
	return exists, err
}

func insertMagicLink(ctx context.Context, q db.DBTX, email, tokenHash string, expiresAt, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`INSERT INTO magic_link_tokens (email, token_hash, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		email, tokenHash, expiresAt.UnixMicro(), now.UnixMicro())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func deleteMagicLink(ctx context.Context, q db.DBTX, id int64) error {
	_, err := q.ExecContext(ctx, `DELETE FROM magic_link_tokens WHERE id = ?`, id)
	return err
}

// Why: the conditional UPDATE marks the token used and reads it in one statement, so two concurrent verifies cannot both win.
func consumeMagicLink(ctx context.Context, q db.DBTX, tokenHash string, now time.Time) (string, error) {
	var email string
	err := q.QueryRowContext(ctx,
		`UPDATE magic_link_tokens SET used_at = ?
		 WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?
		 RETURNING email`,
		now.UnixMicro(), tokenHash, now.UnixMicro()).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrInvalidMagicLink
	}
	return email, err
}

func ensureUser(ctx context.Context, q db.DBTX, newID, email string, now time.Time) (User, error) {
	_, err := q.ExecContext(ctx,
		`INSERT INTO users (id, email, created_at) VALUES (?, ?, ?) ON CONFLICT (email) DO NOTHING`,
		newID, email, now.UnixMicro())
	if err != nil {
		return User{}, err
	}
	var (
		u         User
		createdAt int64
	)
	err = q.QueryRowContext(ctx, `SELECT id, email, created_at FROM users WHERE email = ?`, email).
		Scan(&u.ID, &u.Email, &createdAt)
	if err != nil {
		return User{}, err
	}
	u.CreatedAt = time.UnixMicro(createdAt).UTC()
	return u, nil
}

func insertRefreshToken(ctx context.Context, q db.DBTX, userID, tokenHash string, expiresAt, now time.Time) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		userID, tokenHash, expiresAt.UnixMicro(), now.UnixMicro())
	return err
}

func revokeRefreshToken(ctx context.Context, q db.DBTX, tokenHash string, now time.Time) (string, error) {
	var userID string
	err := q.QueryRowContext(ctx,
		`UPDATE refresh_tokens SET revoked_at = ?
		 WHERE token_hash = ? AND revoked_at IS NULL AND expires_at > ?
		 RETURNING user_id`,
		now.UnixMicro(), tokenHash, now.UnixMicro()).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrInvalidRefreshToken
	}
	return userID, err
}
