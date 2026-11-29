package oauth

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/httpx"
)

const msgRequestNotFound = "the authorization request does not exist, expired or was decided"

// Handler serves the metadata, registration, authorization and token endpoints.
type Handler struct {
	svc *Service
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Register adds the routes to mux. The consent endpoints are behind requireUser.
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", h.resourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", h.serverMetadata)
	mux.HandleFunc("POST /oauth/register", h.register)
	mux.HandleFunc("GET /oauth/authorize", h.authorize)
	mux.Handle("GET /oauth/authorize/requests/{id}", requireUser(http.HandlerFunc(h.request)))
	mux.Handle("POST /oauth/authorize/requests/{id}/decision", requireUser(http.HandlerFunc(h.decide)))
	mux.HandleFunc("POST /oauth/token", h.token)
}

// ResourceMetadataPath is the path of the protected resource metadata document.
const ResourceMetadataPath = "/.well-known/oauth-protected-resource"

func (h *Handler) resourceMetadata(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"resource":                 h.svc.Resource(),
		"authorization_servers":    []string{h.svc.Issuer()},
		"scopes_supported":         []string{Scope},
		"bearer_methods_supported": []string{"header"},
	})
}

func (h *Handler) serverMetadata(w http.ResponseWriter, _ *http.Request) {
	iss := h.svc.Issuer()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         iss,
		"authorization_endpoint":                         iss + "/oauth/authorize",
		"token_endpoint":                                 iss + "/oauth/token",
		"registration_endpoint":                          iss + "/oauth/register",
		"scopes_supported":                               []string{Scope},
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"code_challenge_methods_supported":               []string{"S256"},
		"authorization_response_iss_parameter_supported": true,
	})
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var in Registration
	if err := httpx.DecodeJSON(r, &in); err != nil {
		if errors.Is(err, httpx.ErrBodyTooLarge) {
			httpx.WriteDecodeError(w, err)
			return
		}
		writeError(w, &Error{Status: http.StatusBadRequest, Code: "invalid_client_metadata", Description: err.Error()})
		return
	}
	c, err := h.svc.RegisterClient(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ID,
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

func (h *Handler) authorize(w http.ResponseWriter, r *http.Request) {
	location, err := h.svc.Authorize(r.Context(), r.URL.Query())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	http.Redirect(w, r, location, http.StatusFound) //nolint:gosec // Why: location is the configured FE consent URL plus a server-made request id.
}

func (h *Handler) request(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	req, err := h.svc.Request(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, msgRequestNotFound)
		return
	}
	if err != nil {
		httpx.WriteInternal(w, r, err)
		return
	}
	host := ""
	if u, err := url.Parse(req.RedirectURI); err == nil {
		host = u.Host
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"request_id":    id,
		"client_name":   req.ClientName,
		"redirect_host": host,
		"scope":         req.Scope,
	})
}

func (h *Handler) decide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Approve *bool `json:"approve"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteDecodeError(w, err)
		return
	}
	if in.Approve == nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidArgument, "approve is required")
		return
	}
	redirect, err := h.svc.Decide(r.Context(), r.PathValue("id"), httpx.UserID(r.Context()), *in.Approve)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, msgRequestNotFound)
		return
	}
	if err != nil {
		httpx.WriteInternal(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"redirect_url": redirect})
}

func (h *Handler) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		if httpx.IsTooLarge(err) {
			httpx.WriteDecodeError(w, httpx.ErrBodyTooLarge)
			return
		}
		writeError(w, invalidRequest("the body must be application/x-www-form-urlencoded"))
		return
	}
	resp, err := h.svc.Token(r.Context(), r.PostForm)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var oe *Error
	if errors.As(err, &oe) {
		writeError(w, oe)
		return
	}
	httpx.WriteInternal(w, r, err)
}

func writeError(w http.ResponseWriter, e *Error) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, e.Status, map[string]string{"error": e.Code, "error_description": e.Description})
}
