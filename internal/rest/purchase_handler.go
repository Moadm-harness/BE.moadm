package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// PurchaseHandler serves buying presets and the account's purchase list.
type PurchaseHandler struct {
	purchases *usecase.PurchaseUsecase
	log       *slog.Logger
}

// NewPurchaseHandler returns a PurchaseHandler.
func NewPurchaseHandler(purchases *usecase.PurchaseUsecase, log *slog.Logger) *PurchaseHandler {
	return &PurchaseHandler{purchases: purchases, log: log}
}

// Create handles POST /v1/presets/{presetId}/purchases. The body is not read: the price comes from the server only.
func (h *PurchaseHandler) Create(w http.ResponseWriter, r *http.Request) {
	id, err := presetIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	p, created, err := h.purchases.Create(r.Context(), httpx.AccountID(r.Context()), id)
	if err != nil {
		respondError(w, r, h.log, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, toPurchaseResponse(p))
}

// ListMine handles GET /v1/account/purchases.
func (h *PurchaseHandler) ListMine(w http.ResponseWriter, r *http.Request) {
	page, err := pageFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	items, next, err := h.purchases.ListMine(r.Context(), httpx.AccountID(r.Context()), page)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toPurchaseListResponse(items, next))
}
