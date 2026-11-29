package subscription

import (
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/httpx"
)

// Handler serves the plan, subscription, and entitlement API.
type Handler struct {
	svc *Service
}

type plansResponse struct {
	Plans []planView `json:"plans"`
}

type planView struct {
	Code     string      `json:"code"`
	Name     string      `json:"name"`
	Products []string    `json:"products"`
	Prices   []priceView `json:"prices"`
}

type priceView struct {
	Interval      string `json:"interval"`
	PaddlePriceID string `json:"paddlePriceId"`
}

// NewHandler returns a Handler for svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// ListPlans serves GET /api/v1/plans.
func (h *Handler) ListPlans(w http.ResponseWriter, r *http.Request) {
	plans := h.svc.catalog.Plans()
	out := plansResponse{Plans: make([]planView, 0, len(plans))}
	for _, p := range plans {
		view := planView{Code: p.Code, Name: p.Name, Products: p.Products, Prices: make([]priceView, 0, len(p.Prices))}
		for _, price := range p.Prices {
			view.Prices = append(view.Prices, priceView{Interval: price.Interval, PaddlePriceID: price.PaddlePriceID})
		}
		out.Plans = append(out.Plans, view)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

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
