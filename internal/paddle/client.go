package paddle

import (
	"context"
	"errors"
	"net/http"
)

const (
	SandboxBaseURL    = "https://sandbox-api.paddle.com"
	ProductionBaseURL = "https://api.paddle.com"
)

var (
	ErrNotFound     = errors.New("paddle: subscription not found")
	ErrUnauthorized = errors.New("paddle: unauthorized")
	ErrUnavailable  = errors.New("paddle: unavailable")
)

type Config struct {
	APIKey     string
	BaseURL    string
	HTTPClient *http.Client
}

type Subscription struct {
	ID       string
	Status   string
	PriceIDs []string
}

type Client struct {
	cfg Config
}

func NewClient(cfg Config) *Client {
	return nil
}

func (c *Client) GetSubscription(ctx context.Context, id string) (Subscription, error) {
	return Subscription{}, nil
}
