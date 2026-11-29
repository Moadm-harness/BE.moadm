package subscription

import "net/http"

// Handler serves the plan, subscription, and entitlement API.
type Handler struct {
	svc *Service
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service) *Handler {
	return nil
}

// ListPlans serves GET /api/v1/plans.
func (h *Handler) ListPlans(w http.ResponseWriter, r *http.Request) {}

// GetSubscription serves GET /api/v1/subscription.
func (h *Handler) GetSubscription(w http.ResponseWriter, r *http.Request) {}

// ScheduleCancellation serves POST /api/v1/subscription/cancellation.
func (h *Handler) ScheduleCancellation(w http.ResponseWriter, r *http.Request) {}

// RemoveCancellation serves DELETE /api/v1/subscription/cancellation.
func (h *Handler) RemoveCancellation(w http.ResponseWriter, r *http.Request) {}

// ChangeInterval serves PATCH /api/v1/subscription.
func (h *Handler) ChangeInterval(w http.ResponseWriter, r *http.Request) {}

// ListEntitlements serves GET /api/v1/entitlements.
func (h *Handler) ListEntitlements(w http.ResponseWriter, r *http.Request) {}
