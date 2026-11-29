package subscription

import (
	"errors"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
)

var (
	ErrNotFound                     = errors.New("subscription: not found")
	ErrCancellationAlreadyScheduled = errors.New("subscription: cancellation already scheduled")
	ErrNoScheduledCancellation      = errors.New("subscription: no scheduled cancellation")
	ErrInvalidInterval              = errors.New("subscription: invalid interval")
	ErrSameInterval                 = errors.New("subscription: same interval")
	ErrNotChangeable                = errors.New("subscription: not changeable")
	ErrPaymentProvider              = errors.New("subscription: payment provider error")
	ErrSubscriptionRequired         = errors.New("subscription: subscription required")
)

// Why: ErrPaymentProvider stays before the paddle errors because it wraps the Gateway error chain.
var errorMappings = []httpx.ErrorMapping{
	httpx.UnauthorizedMapping,
	{Err: ErrNotFound, Status: http.StatusNotFound, Code: "SUBSCRIPTION_NOT_FOUND", Message: "There is no valid subscription."},
	{Err: ErrCancellationAlreadyScheduled, Status: http.StatusConflict, Code: "CANCELLATION_ALREADY_SCHEDULED", Message: "The cancellation is already scheduled."},
	{Err: ErrNoScheduledCancellation, Status: http.StatusConflict, Code: "NO_SCHEDULED_CANCELLATION", Message: "There is no scheduled cancellation."},
	{Err: ErrInvalidInterval, Status: http.StatusBadRequest, Code: "INVALID_INTERVAL", Message: "The interval must be month or year."},
	{Err: ErrSameInterval, Status: http.StatusConflict, Code: "SAME_INTERVAL", Message: "The subscription already uses this interval."},
	{Err: ErrNotChangeable, Status: http.StatusConflict, Code: "SUBSCRIPTION_NOT_CHANGEABLE", Message: "The subscription has a scheduled change or an unpaid bill."},
	{Err: ErrPaymentProvider, Status: http.StatusBadGateway, Code: "PAYMENT_PROVIDER_ERROR", Message: "The payment provider did not complete the request. Try again later."},
	{Err: ErrSubscriptionRequired, Status: http.StatusForbidden, Code: "SUBSCRIPTION_REQUIRED", Message: "A valid subscription is required."},
	{Err: paddle.ErrInvalidSignature, Status: http.StatusUnauthorized, Code: "INVALID_SIGNATURE", Message: "The webhook signature is not valid."},
	{Err: paddle.ErrInvalidPayload, Status: http.StatusBadRequest, Code: "INVALID_PAYLOAD", Message: "The webhook payload is not valid."},
}
