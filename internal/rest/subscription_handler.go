package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// SubscriptionHandler serves the plan, subscription, and entitlement API.
type SubscriptionHandler struct{}

// NewSubscriptionHandler returns a SubscriptionHandler.
func NewSubscriptionHandler(subs *usecase.SubscriptionUsecase, log *slog.Logger) *SubscriptionHandler {
	return &SubscriptionHandler{}
}

// Plans handles GET /v1/plans.
func (h *SubscriptionHandler) Plans(w http.ResponseWriter, r *http.Request) {}

// Get handles GET /v1/subscription.
func (h *SubscriptionHandler) Get(w http.ResponseWriter, r *http.Request) {}

// ScheduleCancellation handles POST /v1/subscription/cancellation.
func (h *SubscriptionHandler) ScheduleCancellation(w http.ResponseWriter, r *http.Request) {}

// RemoveCancellation handles DELETE /v1/subscription/cancellation.
func (h *SubscriptionHandler) RemoveCancellation(w http.ResponseWriter, r *http.Request) {}

// ChangeInterval handles PATCH /v1/subscription.
func (h *SubscriptionHandler) ChangeInterval(w http.ResponseWriter, r *http.Request) {}

// Entitlements handles GET /v1/entitlements.
func (h *SubscriptionHandler) Entitlements(w http.ResponseWriter, r *http.Request) {}
