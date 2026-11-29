package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/oauth"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/token"
)

// OAuth implements oauth.Repository.
type OAuth struct {
	db *sql.DB
}

var _ oauth.Repository = (*OAuth)(nil)

// NewOAuth returns an OAuth backed by db.
func NewOAuth(db *sql.DB) *OAuth {
	return &OAuth{db: db}
}

var (
	codeReuse = reuseCheck{
		lookup: `SELECT used_at, NULL, family_id, user_id FROM oauth_codes WHERE code_hash = ?`,
		revoke: `UPDATE oauth_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at IS NULL`,
	}
	mcpRefreshReuse = reuseCheck{
		lookup: `SELECT used_at, revoked_at, family_id, user_id FROM oauth_tokens WHERE token_hash = ? AND kind = 'refresh'`,
		revoke: `UPDATE oauth_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at IS NULL`,
	}
)

// CreateClient stores a registered client.
func (s *OAuth) CreateClient(ctx context.Context, c oauth.Client) error {
	uris, err := json.Marshal(c.RedirectURIs)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO oauth_clients (id, client_name, redirect_uris, created_at) VALUES (?, ?, ?, ?)`,
		c.ID, c.Name, string(uris), c.CreatedAt.Unix())
	return err
}

// GetClient returns the client with id or oauth.ErrNotFound.
func (s *OAuth) GetClient(ctx context.Context, id string) (oauth.Client, error) {
	c := oauth.Client{ID: id}
	var uris string
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT client_name, redirect_uris, created_at FROM oauth_clients WHERE id = ?`, id).
		Scan(&c.Name, &uris, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return oauth.Client{}, oauth.ErrNotFound
	}
	if err != nil {
		return oauth.Client{}, err
	}
	if err := json.Unmarshal([]byte(uris), &c.RedirectURIs); err != nil {
		return oauth.Client{}, err
	}
	c.CreatedAt = time.Unix(created, 0)
	return c, nil
}

// CreateAuthRequest stores an authorization request under the hash of its request_id.
func (s *OAuth) CreateAuthRequest(ctx context.Context, requestHash string, r oauth.AuthRequest, now, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO oauth_auth_requests
			(request_hash, client_id, redirect_uri, code_challenge, state, scope, resource, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		requestHash, r.ClientID, r.RedirectURI, r.CodeChallenge, r.State, r.Scope, r.Resource, now.Unix(), expiresAt.Unix())
	return err
}

// GetAuthRequest returns an undecided, unexpired request with its client name, or oauth.ErrNotFound.
func (s *OAuth) GetAuthRequest(ctx context.Context, requestHash string, now time.Time) (oauth.AuthRequest, error) {
	var r oauth.AuthRequest
	err := s.db.QueryRowContext(ctx, `
		SELECT r.client_id, c.client_name, r.redirect_uri, r.code_challenge, r.state, r.scope, r.resource
		FROM oauth_auth_requests r JOIN oauth_clients c ON c.id = r.client_id
		WHERE r.request_hash = ? AND r.used_at IS NULL AND r.expires_at > ?`, requestHash, now.Unix()).
		Scan(&r.ClientID, &r.ClientName, &r.RedirectURI, &r.CodeChallenge, &r.State, &r.Scope, &r.Resource)
	if errors.Is(err, sql.ErrNoRows) {
		return oauth.AuthRequest{}, oauth.ErrNotFound
	}
	return r, err
}

// DecideRequest consumes a request, records who decided it and stores a code when approved.
func (s *OAuth) DecideRequest(ctx context.Context, d oauth.Decision) (oauth.AuthRequest, error) {
	var r oauth.AuthRequest
	now := d.Now.Unix()
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			UPDATE oauth_auth_requests SET used_at = ?, decided_by = ?
			WHERE request_hash = ? AND used_at IS NULL AND expires_at > ?
			RETURNING client_id, redirect_uri, code_challenge, state, scope, resource`,
			now, d.UserID, d.RequestHash, now).
			Scan(&r.ClientID, &r.RedirectURI, &r.CodeChallenge, &r.State, &r.Scope, &r.Resource)
		if errors.Is(err, sql.ErrNoRows) {
			return oauth.ErrNotFound
		}
		if err != nil || !d.Approve {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO oauth_codes
				(code_hash, family_id, client_id, user_id, redirect_uri, code_challenge, scope, resource, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			d.CodeHash, d.FamilyID, r.ClientID, d.UserID, r.RedirectURI, r.CodeChallenge, r.Scope, r.Resource, now, d.CodeExpiresAt.Unix())
		return err
	})
	if err != nil {
		return oauth.AuthRequest{}, err
	}
	return r, nil
}

// ExchangeCode consumes a code, runs check on it and stores tokens in the code's family.
// Why: a failed check still commits the consumption, so a code cannot be retried with another verifier.
func (s *OAuth) ExchangeCode(ctx context.Context, p oauth.CodeExchange, check func(oauth.Code) error) (oauth.GrantResult, error) {
	var res oauth.GrantResult
	now := p.Now.Unix()
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var c oauth.Code
		err := tx.QueryRowContext(ctx, `
			UPDATE oauth_codes SET used_at = ?
			WHERE code_hash = ? AND client_id = ? AND used_at IS NULL AND expires_at > ?
			RETURNING client_id, user_id, redirect_uri, code_challenge, scope, resource, family_id`,
			now, p.CodeHash, p.ClientID, now).
			Scan(&c.ClientID, &c.UserID, &c.RedirectURI, &c.CodeChallenge, &c.Scope, &c.Resource, &c.FamilyID)
		if errors.Is(err, sql.ErrNoRows) {
			r, err := codeReuse.run(ctx, tx, p.CodeHash, p.Now, p.Grace)
			res = oauth.GrantResult{Outcome: r.outcome, UserID: r.userID, FamilyID: r.familyID}
			return err
		}
		if err != nil {
			return err
		}
		res = oauth.GrantResult{UserID: c.UserID, FamilyID: c.FamilyID, Scope: c.Scope}
		if reason := check(c); reason != nil {
			res.Outcome, res.Reason = token.Rejected, reason
			return nil
		}
		if err := insertTokens(ctx, tx, c.FamilyID, c.ClientID, c.UserID, c.Scope, c.Resource, p.Now, p.Tokens); err != nil {
			return err
		}
		res.Outcome = token.Consumed
		return nil
	})
	if err != nil {
		return oauth.GrantResult{}, err
	}
	return res, nil
}

// RotateOAuthRefresh consumes an MCP refresh token of the client and stores new tokens in the same family.
func (s *OAuth) RotateOAuthRefresh(ctx context.Context, p oauth.RefreshRotation) (oauth.GrantResult, error) {
	var res oauth.GrantResult
	now := p.Now.Unix()
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var resource string
		err := tx.QueryRowContext(ctx, `
			UPDATE oauth_tokens SET used_at = ?
			WHERE token_hash = ? AND kind = 'refresh' AND client_id = ?
				AND used_at IS NULL AND revoked_at IS NULL AND expires_at > ?
			RETURNING user_id, family_id, scope, resource`,
			now, p.RefreshHash, p.ClientID, now).
			Scan(&res.UserID, &res.FamilyID, &res.Scope, &resource)
		if errors.Is(err, sql.ErrNoRows) {
			r, err := mcpRefreshReuse.run(ctx, tx, p.RefreshHash, p.Now, p.Grace)
			res = oauth.GrantResult{Outcome: r.outcome, UserID: r.userID, FamilyID: r.familyID}
			return err
		}
		if err != nil {
			return err
		}
		if err := insertTokens(ctx, tx, res.FamilyID, p.ClientID, res.UserID, res.Scope, resource, p.Now, p.Tokens); err != nil {
			return err
		}
		res.Outcome = token.Consumed
		return nil
	})
	if err != nil {
		return oauth.GrantResult{}, err
	}
	return res, nil
}

// AccessToken returns the MCP access token with tokenHash or oauth.ErrNotFound.
func (s *OAuth) AccessToken(ctx context.Context, tokenHash string) (oauth.AccessToken, error) {
	var t oauth.AccessToken
	var expires int64
	var revoked sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT user_id, resource, expires_at, revoked_at FROM oauth_tokens WHERE token_hash = ? AND kind = 'access'`, tokenHash).
		Scan(&t.UserID, &t.Resource, &expires, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return oauth.AccessToken{}, oauth.ErrNotFound
	}
	if err != nil {
		return oauth.AccessToken{}, err
	}
	t.ExpiresAt, t.Revoked = time.Unix(expires, 0), revoked.Valid
	return t, nil
}

func insertTokens(ctx context.Context, tx *sql.Tx, familyID, clientID, userID, scope, resource string, now time.Time, t oauth.TokenIssue) error {
	const q = `
		INSERT INTO oauth_tokens (token_hash, kind, family_id, client_id, user_id, scope, resource, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err := tx.ExecContext(ctx, q, t.AccessHash, "access", familyID, clientID, userID, scope, resource, now.Unix(), t.AccessExpiresAt.Unix()); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, q, t.RefreshHash, "refresh", familyID, clientID, userID, scope, resource, now.Unix(), t.RefreshExpiresAt.Unix())
	return err
}
