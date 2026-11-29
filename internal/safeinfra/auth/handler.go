package auth

import (
	"errors"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/httpx"
)

// Handler serves the login link and browser session endpoints.
type Handler struct {
	svc *Service
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Register adds the routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/login-links", h.requestLink)
	mux.HandleFunc("POST /auth/login-links/verify", h.verify)
	mux.HandleFunc("POST /auth/refresh", h.refresh)
}

type userBody struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type sessionBody struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresIn    int       `json:"expires_in"`
	User         *userBody `json:"user,omitempty"`
}

func (h *Handler) requestLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteDecodeError(w, err)
		return
	}
	switch err := h.svc.RequestLink(r.Context(), in.Email); {
	case err == nil:
		w.WriteHeader(http.StatusAccepted)
	case errors.Is(err, ErrInvalidEmail):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidEmail, "email must be a valid mail address")
	case errors.Is(err, ErrRateLimited):
		httpx.WriteError(w, http.StatusTooManyRequests, httpx.CodeRateLimited, "a login link was sent less than a minute ago; try again later")
	case errors.Is(err, ErrMailUnavailable):
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeMailUnavailable, "the login mail could not be sent; try again later")
	default:
		httpx.WriteInternal(w, r, err)
	}
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteDecodeError(w, err)
		return
	}
	s, err := h.svc.VerifyLink(r.Context(), in.Token)
	switch {
	case errors.Is(err, ErrInvalidLoginToken):
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeInvalidLoginToken, "the login link is invalid, used or expired")
	case err != nil:
		httpx.WriteInternal(w, r, err)
	default:
		writeSession(w, s)
	}
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteDecodeError(w, err)
		return
	}
	s, err := h.svc.Refresh(r.Context(), in.RefreshToken)
	switch {
	case errors.Is(err, ErrInvalidRefresh):
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "the refresh token is invalid, used or expired")
	case err != nil:
		httpx.WriteInternal(w, r, err)
	default:
		writeSession(w, s)
	}
}

func writeSession(w http.ResponseWriter, s Session) {
	body := sessionBody{AccessToken: s.AccessToken, RefreshToken: s.RefreshToken, ExpiresIn: s.ExpiresIn}
	if s.User != nil {
		body.User = &userBody{ID: s.User.ID, Email: s.User.Email}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, body)
}
