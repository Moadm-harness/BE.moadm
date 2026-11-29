package paddle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	SandboxBaseURL    = "https://sandbox-api.paddle.com"
	ProductionBaseURL = "https://api.paddle.com"
)

var (
	ErrNotFound              = errors.New("paddle: subscription not found")
	ErrUnauthorized          = errors.New("paddle: unauthorized")
	ErrUnavailable           = errors.New("paddle: unavailable")
	ErrInvalidSubscriptionID = errors.New("paddle: invalid subscription id")
)

const (
	defaultHTTPTimeout       = 10 * time.Second
	maxResponseBytes   int64 = 1 << 20
)

var subscriptionIDPattern = regexp.MustCompile(`^sub_[a-z0-9]{1,64}$`)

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

// Client calls the Paddle Billing API.
type Client struct {
	cfg Config
}

// NewClient returns a Client. An empty BaseURL means the sandbox API.
func NewClient(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = SandboxBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &Client{cfg: cfg}
}

// ValidSubscriptionID reports whether id has the Paddle subscription id format.
func ValidSubscriptionID(id string) bool { return subscriptionIDPattern.MatchString(id) }

type subscriptionResponse struct {
	Data struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Items  []struct {
			Price struct {
				ID string `json:"id"`
			} `json:"price"`
		} `json:"items"`
	} `json:"data"`
}

// GetSubscription fetches GET /subscriptions/{id}. Errors carry only the HTTP status, never the body or headers.
func (c *Client) GetSubscription(ctx context.Context, id string) (Subscription, error) {
	if !ValidSubscriptionID(id) {
		return Subscription{}, ErrInvalidSubscriptionID
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+"/subscriptions/"+url.PathEscape(id), nil)
	if err != nil {
		return Subscription{}, fmt.Errorf("%w: 요청 생성 실패: %w", ErrUnavailable, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Accept", "application/json")

	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Subscription{}, fmt.Errorf("%w: %w", ErrUnavailable, ctxErr)
		}
		return Subscription{}, fmt.Errorf("%w: 요청 실패", ErrUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Subscription{}, ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return Subscription{}, fmt.Errorf("%w: 상태 코드 %d", ErrUnauthorized, resp.StatusCode)
	default:
		return Subscription{}, fmt.Errorf("%w: 상태 코드 %d", ErrUnavailable, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return Subscription{}, fmt.Errorf("%w: 본문 읽기 실패", ErrUnavailable)
	}
	if int64(len(body)) > maxResponseBytes {
		return Subscription{}, fmt.Errorf("%w: 응답 크기 초과", ErrUnavailable)
	}
	var parsed subscriptionResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return Subscription{}, fmt.Errorf("%w: 응답 형식 오류", ErrUnavailable)
	}
	// Why: an incomplete or mismatched 200 is a Paddle fault, so it must not become a cached deny.
	if parsed.Data.ID == "" || parsed.Data.Status == "" || parsed.Data.ID != id {
		return Subscription{}, fmt.Errorf("%w: 불완전한 구독 응답", ErrUnavailable)
	}
	sub := Subscription{ID: parsed.Data.ID, Status: parsed.Data.Status, PriceIDs: []string{}}
	for _, item := range parsed.Data.Items {
		if item.Price.ID != "" {
			sub.PriceIDs = append(sub.PriceIDs, item.Price.ID)
		}
	}
	return sub, nil
}
