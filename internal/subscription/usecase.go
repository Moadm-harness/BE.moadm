package subscription

import (
	"context"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/db"
)

// Service runs the subscription queries, Paddle changes, entitlements, and webhook sync.
type Service struct {
	db      *db.DB
	catalog *Catalog
	gateway PaddleGateway
	now     func() time.Time
}

// NewService returns a Service.
func NewService(d *db.DB, catalog *Catalog, gateway PaddleGateway, now func() time.Time) *Service {
	return &Service{db: d, catalog: catalog, gateway: gateway, now: now}
}

// Own returns the latest valid subscription of the user, else the latest one, else nil.
func (s *Service) Own(ctx context.Context, userID string) (*Subscription, error) {
	return nil, nil
}

// ScheduleCancellation cancels the valid subscription of the user at the end of the billing period.
func (s *Service) ScheduleCancellation(ctx context.Context, userID string) (*Subscription, error) {
	return nil, nil
}

// RemoveCancellation removes the scheduled cancellation of the valid subscription of the user.
func (s *Service) RemoveCancellation(ctx context.Context, userID string) (*Subscription, error) {
	return nil, nil
}

// ChangeInterval moves the valid subscription of the user to the price of interval.
func (s *Service) ChangeInterval(ctx context.Context, userID, interval string) (*Subscription, error) {
	return nil, nil
}
