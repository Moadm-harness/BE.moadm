package auth

import "net/http"

// Handler serves the auth API.
type Handler struct {
	svc *Service
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service) *Handler {
	return nil
}

// RequestMagicLink serves POST /api/v1/auth/magic-link.
func (h *Handler) RequestMagicLink(w http.ResponseWriter, r *http.Request) {}

// VerifyMagicLink serves POST /api/v1/auth/magic-link/verify.
func (h *Handler) VerifyMagicLink(w http.ResponseWriter, r *http.Request) {}

// Refresh serves POST /api/v1/auth/refresh.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {}

// Logout serves POST /api/v1/auth/logout.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {}
