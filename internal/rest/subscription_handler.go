package rest

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// SubscriptionHandler serves the plan, subscription, and entitlement API.
type SubscriptionHandler struct {
	subs *usecase.SubscriptionUsecase
	log  *slog.Logger
}

// NewSubscriptionHandler returns a SubscriptionHandler.
func NewSubscriptionHandler(subs *usecase.SubscriptionUsecase, log *slog.Logger) *SubscriptionHandler {
	return &SubscriptionHandler{subs: subs, log: log}
}

// Plans handles GET /v1/plans.
func (h *SubscriptionHandler) Plans(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, toPlansResponse(h.subs.Plans()))
}

// Get handles GET /v1/subscription.
func (h *SubscriptionHandler) Get(w http.ResponseWriter, r *http.Request) {
	s, err := h.subs.Own(r.Context(), httpx.AccountID(r.Context()))
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toSubscriptionEnvelope(s))
}

// ScheduleCancellation handles POST /v1/subscription/cancellation.
func (h *SubscriptionHandler) ScheduleCancellation(w http.ResponseWriter, r *http.Request) {
	s, err := h.subs.ScheduleCancellation(r.Context(), httpx.AccountID(r.Context()))
	h.respondChanged(w, r, s, err)
}

// RemoveCancellation handles DELETE /v1/subscription/cancellation.
func (h *SubscriptionHandler) RemoveCancellation(w http.ResponseWriter, r *http.Request) {
	s, err := h.subs.RemoveCancellation(r.Context(), httpx.AccountID(r.Context()))
	h.respondChanged(w, r, s, err)
}

// ChangeInterval handles PATCH /v1/subscription.
func (h *SubscriptionHandler) ChangeInterval(w http.ResponseWriter, r *http.Request) {
	var req intervalRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	if req.Interval == nil {
		httpx.RespondError(w, r, h.log, httpx.ErrInvalidRequest)
		return
	}
	interval, err := subscription.NewInterval(*req.Interval)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	s, err := h.subs.ChangeInterval(r.Context(), httpx.AccountID(r.Context()), interval)
	h.respondChanged(w, r, s, err)
}

// Entitlements handles GET /v1/entitlements.
func (h *SubscriptionHandler) Entitlements(w http.ResponseWriter, r *http.Request) {
	products, err := h.subs.EntitledProducts(r.Context(), httpx.AccountID(r.Context()))
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, entitlementsResponse{Products: products})
}

func (h *SubscriptionHandler) respondChanged(w http.ResponseWriter, r *http.Request, s subscription.Subscription, err error) {
	if err != nil {
		// Why: RespondError does not log errors in its table, so the cause of a 502 would be lost without this line.
		if errors.Is(err, usecase.ErrPaymentProvider) {
			h.log.WarnContext(r.Context(), "payment provider request failed", "error", err)
		}
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toSubscriptionEnvelope(&s))
}
