package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// ConnectionHandler serves connection commands and the account key.
type ConnectionHandler struct {
	conn    *usecase.ConnectionUsecase
	baseURL string
	log     *slog.Logger
}

// NewConnectionHandler returns a ConnectionHandler that builds manifest URLs from baseURL.
func NewConnectionHandler(conn *usecase.ConnectionUsecase, baseURL string, log *slog.Logger) *ConnectionHandler {
	return &ConnectionHandler{conn: conn, baseURL: baseURL, log: log}
}

// Connect handles POST /v1/kits/{kitId}/connection.
func (h *ConnectionHandler) Connect(w http.ResponseWriter, r *http.Request) {
	id, err := kitIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	key, err := h.conn.Connect(r.Context(), httpx.AccountID(r.Context()), id)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	url := manifestURL(h.baseURL, id)
	httpx.JSON(w, http.StatusOK, connectionResponse{
		ManifestURL: url,
		AccountKey:  key.Raw,
		KeyPrefix:   key.Prefix,
		Command:     connectionCommand(key.Raw, url),
		Prompt:      connectionPrompt(url),
	})
}

// KeyStatus handles GET /v1/account/key. The raw key is never returned here.
func (h *ConnectionHandler) KeyStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.conn.Status(r.Context(), httpx.AccountID(r.Context()))
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	body := keyStatusResponse{Exists: st.Exists}
	if st.Exists {
		body.KeyPrefix, body.CreatedAt = st.Prefix, clock.Format(st.CreatedAt)
	}
	httpx.JSON(w, http.StatusOK, body)
}

// RotateKey handles POST /v1/account/key.
func (h *ConnectionHandler) RotateKey(w http.ResponseWriter, r *http.Request) {
	key, err := h.conn.Rotate(r.Context(), httpx.AccountID(r.Context()))
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, issuedKeyResponse{AccountKey: key.Raw, KeyPrefix: key.Prefix, CreatedAt: clock.Format(key.CreatedAt)})
}

// RevokeKey handles DELETE /v1/account/key.
func (h *ConnectionHandler) RevokeKey(w http.ResponseWriter, r *http.Request) {
	if err := h.conn.Revoke(r.Context(), httpx.AccountID(r.Context())); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.NoContent(w)
}
