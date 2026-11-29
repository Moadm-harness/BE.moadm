package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// PresetReviewHandler serves the operator review of submitted versions.
type PresetReviewHandler struct {
	reviews *usecase.PresetReviewUsecase
	log     *slog.Logger
}

// NewPresetReviewHandler returns a PresetReviewHandler.
func NewPresetReviewHandler(reviews *usecase.PresetReviewUsecase, log *slog.Logger) *PresetReviewHandler {
	return &PresetReviewHandler{reviews: reviews, log: log}
}

// List handles GET /v1/admin/preset-versions. The status query defaults to pending.
func (h *PresetReviewHandler) List(w http.ResponseWriter, r *http.Request) {
	q, err := queryFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	status := preset.StatusPending
	if q.Has("status") {
		s, ok := preset.ParseStatus(q.Get("status"))
		if !ok {
			httpx.RespondError(w, r, h.log, httpx.ErrInvalidRequest)
			return
		}
		status = s
	}
	page, err := pageFromQuery(q)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	items, next, err := h.reviews.List(r.Context(), status, page)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toVersionListResponse(items, next))
}

// Download handles GET /v1/admin/preset-versions/{versionId}/download.
func (h *PresetReviewHandler) Download(w http.ResponseWriter, r *http.Request) {
	extendDeadlines(w, r, h.log, 0, downloadWriteTimeout)
	id, err := versionIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	f, err := h.reviews.File(r.Context(), id)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	serveZip(w, r, f)
}

// Approve handles POST /v1/admin/preset-versions/{versionId}/approve.
func (h *PresetReviewHandler) Approve(w http.ResponseWriter, r *http.Request) {
	id, err := versionIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	v, err := h.reviews.Approve(r.Context(), httpx.AccountID(r.Context()), id)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toVersionResponse(v))
}

// Reject handles POST /v1/admin/preset-versions/{versionId}/reject.
func (h *PresetReviewHandler) Reject(w http.ResponseWriter, r *http.Request) {
	id, err := versionIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	var req rejectRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	if req.Reason == nil {
		httpx.RespondError(w, r, h.log, httpx.ErrInvalidRequest)
		return
	}
	reason, err := preset.NewRejectReason(*req.Reason)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	v, err := h.reviews.Reject(r.Context(), httpx.AccountID(r.Context()), id, reason)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toVersionResponse(v))
}
