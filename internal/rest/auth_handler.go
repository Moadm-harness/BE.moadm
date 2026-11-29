package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// AuthHandler serves sign-up and login.
type AuthHandler struct {
	auth *usecase.AuthUsecase
	log  *slog.Logger
}

// NewAuthHandler returns an AuthHandler.
func NewAuthHandler(auth *usecase.AuthUsecase, log *slog.Logger) *AuthHandler {
	return &AuthHandler{auth: auth, log: log}
}

// Signup handles POST /v1/auth/signup.
func (h *AuthHandler) Signup(w http.ResponseWriter, r *http.Request) {
	req, err := decodeCredentials(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	email, err := account.NewEmail(*req.Email)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	password, err := account.NewPassword(*req.Password)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	a, err := h.auth.Signup(r.Context(), email, password)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, signupResponse{AccountID: a.ID, Email: a.Email})
}

// Login handles POST /v1/auth/login.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	req, err := decodeCredentials(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	tok, err := h.auth.Login(r.Context(), *req.Email, *req.Password)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, loginResponse{AccessToken: tok.Token, TokenType: httpx.BearerScheme, ExpiresIn: int(tok.ExpiresIn.Seconds())})
}

func decodeCredentials(r *http.Request) (credentialsRequest, error) {
	var req credentialsRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return credentialsRequest{}, err
	}
	if req.Email == nil || req.Password == nil {
		return credentialsRequest{}, httpx.ErrInvalidRequest
	}
	return req, nil
}
