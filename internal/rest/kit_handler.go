package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// KitHandler serves the saved kits of the signed-in account.
type KitHandler struct {
	kits *usecase.KitUsecase
	log  *slog.Logger
}

// NewKitHandler returns a KitHandler.
func NewKitHandler(kits *usecase.KitUsecase, log *slog.Logger) *KitHandler {
	return &KitHandler{kits: kits, log: log}
}

// Create handles POST /v1/kits.
func (h *KitHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req kitRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	answers, err := answersFrom(req.Answers)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	raw := kit.DefaultName
	if req.Name != nil {
		raw = *req.Name
	}
	name, err := kit.NewName(raw)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	k, err := h.kits.Create(r.Context(), httpx.AccountID(r.Context()), name, answers)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, toKitResponse(k))
}

// List handles GET /v1/kits.
func (h *KitHandler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.kits.List(r.Context(), httpx.AccountID(r.Context()))
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toKitListResponse(items))
}

// Get handles GET /v1/kits/{kitId}.
func (h *KitHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := kitIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	k, err := h.kits.Get(r.Context(), httpx.AccountID(r.Context()), id)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toKitResponse(k))
}

// Update handles PUT /v1/kits/{kitId}. A missing or null field keeps the stored value.
func (h *KitHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := kitIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	var req kitRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	if req.Name == nil && req.Answers == nil {
		httpx.RespondError(w, r, h.log, httpx.ErrInvalidRequest)
		return
	}
	var answers survey.Answers
	if req.Answers != nil {
		if answers, err = answersFrom(req.Answers); err != nil {
			httpx.RespondError(w, r, h.log, err)
			return
		}
	}
	var name *kit.Name
	if req.Name != nil {
		n, err := kit.NewName(*req.Name)
		if err != nil {
			httpx.RespondError(w, r, h.log, err)
			return
		}
		name = &n
	}
	k, err := h.kits.Update(r.Context(), httpx.AccountID(r.Context()), id, name, answers)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toKitResponse(k))
}

// Delete handles DELETE /v1/kits/{kitId}.
func (h *KitHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := kitIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	if err := h.kits.Delete(r.Context(), httpx.AccountID(r.Context()), id); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.NoContent(w)
}
