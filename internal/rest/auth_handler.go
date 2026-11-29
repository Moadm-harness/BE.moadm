package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// AuthHandler serves sign-up, login and email verification.
type AuthHandler struct {
	auth   *usecase.AuthUsecase
	verify *usecase.EmailVerificationUsecase
	log    *slog.Logger
}

// NewAuthHandler returns an AuthHandler.
func NewAuthHandler(auth *usecase.AuthUsecase, verify *usecase.EmailVerificationUsecase, log *slog.Logger) *AuthHandler {
	return &AuthHandler{auth: auth, verify: verify, log: log}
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
	res, err := h.auth.Signup(r.Context(), email, password)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, signupResponse{AccountID: res.Account.ID, Email: res.Account.Email, VerificationEmailSent: res.VerificationEmailSent})
}

// VerifyEmail handles POST /v1/auth/verify-email.
// Why: the link opens an FE page that posts the token here. A GET link would let mail scanners use the token up.
func (h *AuthHandler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	var req verifyEmailRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || req.Token == nil {
		httpx.RespondError(w, r, h.log, httpx.ErrInvalidRequest)
		return
	}
	if err := h.verify.Verify(r.Context(), *req.Token); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, verifyEmailResponse{Verified: true})
}

// ResendVerification handles POST /v1/auth/verify-email/resend. It answers 202 for every well-formed email.
func (h *AuthHandler) ResendVerification(w http.ResponseWriter, r *http.Request) {
	var req resendVerificationRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || req.Email == nil {
		httpx.RespondError(w, r, h.log, httpx.ErrInvalidRequest)
		return
	}
	if err := h.verify.Resend(r.Context(), *req.Email); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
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
