package auth

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/httpx"
)

// Handler serves the auth API.
type Handler struct {
	svc *Service
}

type emailRequest struct {
	Email string `json:"email"`
}

type magicTokenRequest struct {
	Token string `json:"token"`
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

type tokenResponse struct {
	AccessToken  string        `json:"accessToken"`
	RefreshToken string        `json:"refreshToken"`
	ExpiresIn    int           `json:"expiresIn"`
	User         *userResponse `json:"user,omitempty"`
}

type userResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RequestMagicLink serves POST /api/v1/auth/magic-link.
func (h *Handler) RequestMagicLink(w http.ResponseWriter, r *http.Request) {
	var req emailRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, ErrInvalidEmail, errorMappings)
		return
	}
	if err := h.svc.RequestMagicLink(r.Context(), req.Email); err != nil {
		httpx.WriteError(w, err, errorMappings)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// VerifyMagicLink serves POST /api/v1/auth/magic-link/verify.
func (h *Handler) VerifyMagicLink(w http.ResponseWriter, r *http.Request) {
	var req magicTokenRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, ErrInvalidMagicLink, errorMappings)
		return
	}
	pair, user, err := h.svc.VerifyMagicLink(r.Context(), req.Token)
	if err != nil {
		httpx.WriteError(w, err, errorMappings)
		return
	}
	writeTokens(w, pair, &userResponse{ID: user.ID, Email: user.Email})
}

// Refresh serves POST /api/v1/auth/refresh.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, ErrInvalidRefreshToken, errorMappings)
		return
	}
	pair, err := h.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		httpx.WriteError(w, err, errorMappings)
		return
	}
	writeTokens(w, pair, nil)
}

// Logout serves POST /api/v1/auth/logout.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err == nil {
		if err := h.svc.Logout(r.Context(), req.RefreshToken); err != nil {
			slog.ErrorContext(r.Context(), "logout: revoke refresh token", "err", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeTokens(w http.ResponseWriter, pair TokenPair, user *userResponse) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, tokenResponse{
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
		ExpiresIn:    pair.ExpiresIn,
		User:         user,
	})
}
