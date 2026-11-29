package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// RemoteHandler serves kit manifests to AI tools that hold the account key.
type RemoteHandler struct {
	conn *usecase.ConnectionUsecase
	log  *slog.Logger
}

// NewRemoteHandler returns a RemoteHandler.
func NewRemoteHandler(conn *usecase.ConnectionUsecase, log *slog.Logger) *RemoteHandler {
	return &RemoteHandler{conn: conn, log: log}
}

// Get handles GET /v1/remote/kits/{kitId}.
func (h *RemoteHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := kitIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	m, err := h.conn.Remote(r.Context(), httpx.AccountID(r.Context()), id)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toRemoteResponse(m))
}
