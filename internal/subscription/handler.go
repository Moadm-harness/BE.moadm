package subscription

import (
	"context"
	"net/http"
	"time"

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

type subscriptionResponse struct {
	Subscription *subscriptionView `json:"subscription"`
}

type subscriptionView struct {
	Status           string      `json:"status"`
	PlanCode         string      `json:"planCode"`
	Interval         string      `json:"interval"`
	CurrentPeriodEnd *string     `json:"currentPeriodEnd"`
	ScheduledChange  *changeView `json:"scheduledChange"`
}

type changeView struct {
	Action      string `json:"action"`
	EffectiveAt string `json:"effectiveAt"`
}

type intervalRequest struct {
	Interval string `json:"interval"`
}

type entitlementsResponse struct {
	Products []string `json:"products"`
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
			view.Prices = append(view.Prices, priceView(price))
		}
		out.Plans = append(out.Plans, view)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GetSubscription serves GET /api/v1/subscription.
func (h *Handler) GetSubscription(w http.ResponseWriter, r *http.Request) {
	h.serveSubscription(w, r, h.svc.Own)
}

// ScheduleCancellation serves POST /api/v1/subscription/cancellation.
func (h *Handler) ScheduleCancellation(w http.ResponseWriter, r *http.Request) {
	h.serveSubscription(w, r, h.svc.ScheduleCancellation)
}

// RemoveCancellation serves DELETE /api/v1/subscription/cancellation.
func (h *Handler) RemoveCancellation(w http.ResponseWriter, r *http.Request) {
	h.serveSubscription(w, r, h.svc.RemoveCancellation)
}

// ChangeInterval serves PATCH /api/v1/subscription.
func (h *Handler) ChangeInterval(w http.ResponseWriter, r *http.Request) {
	var req intervalRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, ErrInvalidInterval, errorMappings)
		return
	}
	h.serveSubscription(w, r, func(ctx context.Context, userID string) (*Subscription, error) {
		return h.svc.ChangeInterval(ctx, userID, req.Interval)
	})
}

func (h *Handler) serveSubscription(w http.ResponseWriter, r *http.Request, run func(context.Context, string) (*Subscription, error)) {
	userID, ok := httpx.UserID(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized, errorMappings)
		return
	}
	sub, err := run(r.Context(), userID)
	if err != nil {
		httpx.WriteError(w, err, errorMappings)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, subscriptionResponse{Subscription: newSubscriptionView(sub)})
}

func newSubscriptionView(s *Subscription) *subscriptionView {
	if s == nil {
		return nil
	}
	view := &subscriptionView{Status: string(s.Status), PlanCode: s.PlanCode, Interval: s.Interval}
	if s.CurrentPeriodEnd != nil {
		end := formatTime(*s.CurrentPeriodEnd)
		view.CurrentPeriodEnd = &end
	}
	if c := s.ScheduledChange; c != nil {
		view.ScheduledChange = &changeView{Action: c.Action, EffectiveAt: formatTime(c.EffectiveAt)}
	}
	return view
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// ListEntitlements serves GET /api/v1/entitlements.
func (h *Handler) ListEntitlements(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.UserID(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized, errorMappings)
		return
	}
	products, err := h.svc.EntitledProducts(r.Context(), userID)
	if err != nil {
		httpx.WriteError(w, err, errorMappings)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, entitlementsResponse{Products: products})
}
