package credential

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/httpx"
)

// Handler serves the /cloud-credentials endpoints.
type Handler struct {
	svc *Service
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Register adds the routes to mux behind requireUser.
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /cloud-credentials", requireUser(http.HandlerFunc(h.list)))
	mux.Handle("POST /cloud-credentials", requireUser(http.HandlerFunc(h.create)))
	mux.Handle("DELETE /cloud-credentials/{id}", requireUser(http.HandlerFunc(h.delete)))
}

type credentialBody struct {
	ID                string `json:"id"`
	Provider          string `json:"provider"`
	Alias             string `json:"alias"`
	AccessKeyIDMasked string `json:"access_key_id_masked"`
	AccountID         string `json:"account_id"`
	CreatedAt         string `json:"created_at"`
}

func toBody(c Credential) credentialBody {
	return credentialBody{
		ID:                c.ID,
		Provider:          c.Provider,
		Alias:             c.Alias,
		AccessKeyIDMasked: MaskKeyID(c.AccessKeyID),
		AccountID:         c.AccountID,
		CreatedAt:         c.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	creds, err := h.svc.List(r.Context(), httpx.UserID(r.Context()))
	if err != nil {
		httpx.WriteInternal(w, r, err)
		return
	}
	items := make([]credentialBody, 0, len(creds))
	for _, c := range creds {
		items = append(items, toBody(c))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider           string `json:"provider"`
		Alias              string `json:"alias"`
		AccessKeyID        string `json:"access_key_id"`
		SecretAccessKey    string `json:"secret_access_key"`
		ServiceAccountJSON string `json:"service_account_json"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteDecodeError(w, err)
		return
	}
	c, err := h.svc.Register(r.Context(), httpx.UserID(r.Context()), RegisterInput(in))
	var argErr *ArgumentError
	var valErr *ValidationError
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusCreated, toBody(c))
	case errors.Is(err, ErrUnsupportedProvider):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeUnsupportedProvider, "provider must be aws or gcp")
	case errors.As(err, &argErr):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidArgument, argErr.Message)
	case errors.Is(err, ErrAliasConflict):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeAliasConflict, "you already have a key with this alias")
	case errors.As(err, &valErr) && valErr.Invalid:
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeCredentialInvalid, strings.ToUpper(in.Provider)+" rejected the key: "+valErr.Message)
	case errors.As(err, &valErr):
		httpx.WriteError(w, http.StatusBadGateway, httpx.CodeUpstream, valErr.Message)
	default:
		httpx.WriteInternal(w, r, err)
	}
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	err := h.svc.Delete(r.Context(), httpx.UserID(r.Context()), r.PathValue("id"))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "the key does not exist")
	default:
		httpx.WriteInternal(w, r, err)
	}
}
