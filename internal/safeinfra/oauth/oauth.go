package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/token"
)

const (
	Scope      = "mcp"
	RequestTTL = 10 * time.Minute
	CodeTTL    = time.Minute
	AccessTTL  = time.Hour
	RefreshTTL = 30 * 24 * time.Hour
	ReuseGrace = 30 * time.Second

	maxValueLength = 512
	maxStateLength = 1024
)

var (
	ErrNotFound     = errors.New("oauth: not found")
	ErrInvalidToken = errors.New("oauth: invalid access token")

	errRedirectMismatch = errors.New("redirect_uri does not match the authorization request")
	errPKCEMismatch     = errors.New("code_verifier does not match code_challenge")
)

// Why: RFC 7636 allows 43 to 128 unreserved characters for both the verifier and the S256 challenge.
var pkcePattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// Error is an OAuth protocol error, written as {error, error_description}.
type Error struct {
	Status      int
	Code        string
	Description string
}

func (e *Error) Error() string { return "oauth: " + e.Code + ": " + e.Description }

func invalidRequest(desc string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: "invalid_request", Description: desc}
}

func invalidTarget(resource string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: "invalid_target", Description: "resource must be " + resource}
}

func rejectRepeated(v url.Values) error {
	for k, vals := range v {
		if len(vals) > 1 {
			return invalidRequest("parameter " + k + " is repeated")
		}
	}
	return nil
}

func invalidGrant() *Error {
	return &Error{Status: http.StatusBadRequest, Code: "invalid_grant", Description: "the grant is invalid, expired, used or issued to another client"}
}

// Client is a registered public client.
type Client struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
}

// AuthRequest is a stored authorization request waiting for the user's decision.
type AuthRequest struct {
	ClientID      string
	ClientName    string
	RedirectURI   string
	CodeChallenge string
	State         string
	Scope         string
	Resource      string
}

// Decision consumes an authorization request. When Approve is set, a code with a new family is stored.
type Decision struct {
	RequestHash   string
	UserID        string
	Approve       bool
	Now           time.Time
	CodeHash      string
	FamilyID      string
	CodeExpiresAt time.Time
}

// Code is a consumed authorization code, passed to the exchange check.
type Code struct {
	ClientID      string
	UserID        string
	RedirectURI   string
	CodeChallenge string
	Scope         string
	Resource      string
	FamilyID      string
}

// TokenIssue is the access and refresh token pair to store.
type TokenIssue struct {
	AccessHash       string
	AccessExpiresAt  time.Time
	RefreshHash      string
	RefreshExpiresAt time.Time
}

// CodeExchange consumes a code of ClientID and stores tokens in the code's family.
type CodeExchange struct {
	CodeHash string
	ClientID string
	Now      time.Time
	Grace    time.Duration
	Tokens   TokenIssue
}

// RefreshRotation consumes a refresh token of ClientID and stores new tokens in the same family.
type RefreshRotation struct {
	RefreshHash string
	ClientID    string
	Now         time.Time
	Grace       time.Duration
	Tokens      TokenIssue
}

// GrantResult is the outcome of a code exchange or refresh rotation. Reason is set when Outcome is Rejected.
type GrantResult struct {
	Outcome  token.Outcome
	UserID   string
	FamilyID string
	Scope    string
	Reason   error
}

// AccessToken is a stored MCP access token.
type AccessToken struct {
	UserID    string
	Resource  string
	ExpiresAt time.Time
	Revoked   bool
}

// Repository stores clients, authorization requests, codes and MCP tokens.
type Repository interface {
	CreateClient(ctx context.Context, c Client) error
	GetClient(ctx context.Context, id string) (Client, error)
	CreateAuthRequest(ctx context.Context, requestHash string, r AuthRequest, now, expiresAt time.Time) error
	GetAuthRequest(ctx context.Context, requestHash string, now time.Time) (AuthRequest, error)
	DecideRequest(ctx context.Context, d Decision) (AuthRequest, error)
	ExchangeCode(ctx context.Context, p CodeExchange, check func(Code) error) (GrantResult, error)
	RotateOAuthRefresh(ctx context.Context, p RefreshRotation) (GrantResult, error)
	AccessToken(ctx context.Context, tokenHash string) (AccessToken, error)
}

// TokenResponse is the /oauth/token success body.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
}

// Service is the OAuth 2.1 authorization server for the MCP resource.
type Service struct {
	repo      Repository
	issuer    string
	resource  string
	feBaseURL string
	now       func() time.Time
	log       *slog.Logger
}

// NewService returns a Service. The issuer is publicBaseURL and the only resource is publicBaseURL/mcp.
func NewService(repo Repository, publicBaseURL, feBaseURL string, now func() time.Time, log *slog.Logger) *Service {
	return &Service{repo: repo, issuer: publicBaseURL, resource: publicBaseURL + "/mcp", feBaseURL: feBaseURL, now: now, log: log}
}

// Issuer returns the authorization server issuer.
func (s *Service) Issuer() string { return s.issuer }

// Resource returns the MCP resource that every token is bound to.
func (s *Service) Resource() string { return s.resource }

// Authorize checks an authorization request, stores it and returns the FE consent URL.
func (s *Service) Authorize(ctx context.Context, q url.Values) (string, error) {
	if err := rejectRepeated(q); err != nil {
		return "", err
	}
	clientID := q.Get("client_id")
	if clientID == "" || len(clientID) > maxValueLength {
		return "", invalidRequest("client_id is required")
	}
	client, err := s.repo.GetClient(ctx, clientID)
	if errors.Is(err, ErrNotFound) {
		return "", invalidRequest("client_id is unknown")
	}
	if err != nil {
		return "", err
	}
	redirect := q.Get("redirect_uri")
	if !slices.Contains(client.RedirectURIs, redirect) {
		return "", invalidRequest("redirect_uri does not match a registered value")
	}
	if q.Get("response_type") != "code" {
		return "", invalidRequest("response_type must be code")
	}
	if q.Get("code_challenge_method") != "S256" || !pkcePattern.MatchString(q.Get("code_challenge")) {
		return "", invalidRequest("PKCE with code_challenge_method=S256 is required")
	}
	if !validScope(q.Get("scope")) {
		return "", invalidRequest("scope must be " + Scope)
	}
	if r := q.Get("resource"); r != "" && r != s.resource {
		return "", invalidTarget(s.resource)
	}
	state := q.Get("state")
	if len(state) > maxStateLength {
		return "", invalidRequest("state is too long")
	}

	requestID := token.New()
	now := s.now()
	err = s.repo.CreateAuthRequest(ctx, token.Hash(requestID), AuthRequest{
		ClientID:      client.ID,
		RedirectURI:   redirect,
		CodeChallenge: q.Get("code_challenge"),
		State:         state,
		Scope:         Scope,
		Resource:      s.resource,
	}, now, now.Add(RequestTTL))
	if err != nil {
		return "", err
	}
	return withQuery(s.feBaseURL+"/oauth/consent", url.Values{"request_id": {requestID}})
}

// Request returns a pending authorization request for the consent screen.
func (s *Service) Request(ctx context.Context, requestID string) (AuthRequest, error) {
	if requestID == "" || len(requestID) > maxValueLength {
		return AuthRequest{}, ErrNotFound
	}
	return s.repo.GetAuthRequest(ctx, token.Hash(requestID), s.now())
}

// Decide records the user's decision and returns the client redirect URL with a code or access_denied.
func (s *Service) Decide(ctx context.Context, requestID, userID string, approve bool) (string, error) {
	if requestID == "" || len(requestID) > maxValueLength {
		return "", ErrNotFound
	}
	now := s.now()
	d := Decision{RequestHash: token.Hash(requestID), UserID: userID, Approve: approve, Now: now}
	var code string
	if approve {
		code = token.New()
		d.CodeHash, d.FamilyID, d.CodeExpiresAt = token.Hash(code), token.NewID(), now.Add(CodeTTL)
	}
	req, err := s.repo.DecideRequest(ctx, d)
	if err != nil {
		return "", err
	}
	params := url.Values{"iss": {s.issuer}}
	if approve {
		params.Set("code", code)
	} else {
		params.Set("error", "access_denied")
	}
	if req.State != "" {
		params.Set("state", req.State)
	}
	return withQuery(req.RedirectURI, params)
}

// Token runs the authorization_code and refresh_token grants.
func (s *Service) Token(ctx context.Context, form url.Values) (TokenResponse, error) {
	if err := rejectRepeated(form); err != nil {
		return TokenResponse{}, err
	}
	if r := form.Get("resource"); r != "" && r != s.resource {
		return TokenResponse{}, invalidTarget(s.resource)
	}
	switch form.Get("grant_type") {
	case "authorization_code":
		return s.exchangeCode(ctx, form)
	case "refresh_token":
		return s.refresh(ctx, form)
	case "":
		return TokenResponse{}, invalidRequest("grant_type is required")
	default:
		return TokenResponse{}, &Error{Status: http.StatusBadRequest, Code: "unsupported_grant_type", Description: "grant_type must be authorization_code or refresh_token"}
	}
}

func (s *Service) exchangeCode(ctx context.Context, form url.Values) (TokenResponse, error) {
	code, redirect, clientID, verifier := form.Get("code"), form.Get("redirect_uri"), form.Get("client_id"), form.Get("code_verifier")
	if code == "" || redirect == "" || clientID == "" || verifier == "" {
		return TokenResponse{}, invalidRequest("code, redirect_uri, client_id and code_verifier are required")
	}
	now := s.now()
	issue, resp := s.newTokens(now)
	res, err := s.repo.ExchangeCode(ctx, CodeExchange{CodeHash: token.Hash(code), ClientID: clientID, Now: now, Grace: ReuseGrace, Tokens: issue},
		func(c Code) error {
			if c.RedirectURI != redirect {
				return errRedirectMismatch
			}
			if !pkceMatches(verifier, c.CodeChallenge) {
				return errPKCEMismatch
			}
			return nil
		})
	if err != nil {
		return TokenResponse{}, err
	}
	return s.grant(res, resp, "authorization code")
}

func (s *Service) refresh(ctx context.Context, form url.Values) (TokenResponse, error) {
	refresh, clientID := form.Get("refresh_token"), form.Get("client_id")
	if refresh == "" || clientID == "" {
		return TokenResponse{}, invalidRequest("refresh_token and client_id are required")
	}
	now := s.now()
	issue, resp := s.newTokens(now)
	res, err := s.repo.RotateOAuthRefresh(ctx, RefreshRotation{RefreshHash: token.Hash(refresh), ClientID: clientID, Now: now, Grace: ReuseGrace, Tokens: issue})
	if err != nil {
		return TokenResponse{}, err
	}
	return s.grant(res, resp, "MCP refresh token")
}

func (s *Service) grant(res GrantResult, resp TokenResponse, kind string) (TokenResponse, error) {
	switch res.Outcome {
	case token.Consumed:
		resp.Scope = res.Scope
		return resp, nil
	case token.Reused:
		s.log.Warn(kind+" reused within the grace period", "user_id", res.UserID, "family_id", res.FamilyID)
	case token.Revoked:
		s.log.Warn(kind+" reused; token family revoked", "user_id", res.UserID, "family_id", res.FamilyID)
	case token.Rejected:
		s.log.Info(kind+" rejected", "user_id", res.UserID, "reason", res.Reason)
	}
	return TokenResponse{}, invalidGrant()
}

func (s *Service) newTokens(now time.Time) (TokenIssue, TokenResponse) {
	access, refresh := token.New(), token.New()
	issue := TokenIssue{
		AccessHash:       token.Hash(access),
		AccessExpiresAt:  now.Add(AccessTTL),
		RefreshHash:      token.Hash(refresh),
		RefreshExpiresAt: now.Add(RefreshTTL),
	}
	return issue, TokenResponse{AccessToken: access, RefreshToken: refresh, TokenType: "Bearer", ExpiresIn: int(AccessTTL / time.Second)}
}

// VerifyAccessToken checks an MCP bearer token without writing and returns its user and expiry.
func (s *Service) VerifyAccessToken(ctx context.Context, raw string) (string, time.Time, error) {
	if raw == "" || len(raw) > maxValueLength {
		return "", time.Time{}, ErrInvalidToken
	}
	t, err := s.repo.AccessToken(ctx, token.Hash(raw))
	if errors.Is(err, ErrNotFound) {
		return "", time.Time{}, ErrInvalidToken
	}
	if err != nil {
		return "", time.Time{}, err
	}
	if t.Revoked || !s.now().Before(t.ExpiresAt) || t.Resource != s.resource {
		return "", time.Time{}, ErrInvalidToken
	}
	return t.UserID, t.ExpiresAt, nil
}

func validScope(scope string) bool {
	for _, s := range strings.Fields(scope) {
		if s != Scope {
			return false
		}
	}
	return true
}

func pkceMatches(verifier, challenge string) bool {
	if !pkcePattern.MatchString(verifier) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

// Why: url.Parse + Query().Set keeps any query the registered redirect URI already has.
func withQuery(base string, params url.Values) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	q := u.Query()
	for k, v := range params {
		q[k] = v
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}
