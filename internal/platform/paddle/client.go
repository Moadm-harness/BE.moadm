package paddle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

const (
	apiVersion          = "1"
	requestTimeout      = 10 * time.Second
	maxResponseBytes    = 1 << 20
	currencyKRW         = "KRW"
	taxCategory         = "standard"
	priceNotePrefix     = "Moadm purchase "
	maxPriceNameRunes   = 150
	maxProductNameRunes = 200
	maxErrorCodeLen     = 64
)

// TransactionIDPattern is the format of a Paddle transaction ID.
var TransactionIDPattern = regexp.MustCompile(`^txn_[a-z\d]{26}$`)

var errorCodePattern = regexp.MustCompile(`^[a-z0-9_]+$`)

// Config is what the Paddle client needs.
type Config struct {
	APIKey        string
	WebhookSecret string
	APIBase       string
}

// Client creates Paddle Billing transactions and verifies Paddle webhooks. It uses no Paddle SDK.
type Client struct {
	apiKey string
	secret []byte
	base   string
	http   *http.Client
	clock  clock.Clock
}

// New validates cfg and returns a Client. The clock decides whether a webhook timestamp is too old.
func New(cfg Config, c clock.Clock) (*Client, error) {
	switch {
	case strings.TrimSpace(cfg.APIKey) == "":
		return nil, errors.New("paddle API key is empty")
	case cfg.WebhookSecret == "":
		return nil, errors.New("paddle webhook secret is empty")
	}
	if err := CheckAPIBase(cfg.APIBase); err != nil {
		return nil, err
	}
	return &Client{
		apiKey: cfg.APIKey,
		secret: []byte(cfg.WebhookSecret),
		base:   strings.TrimRight(cfg.APIBase, "/"),
		http: &http.Client{
			Timeout:       requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		clock: c,
	}, nil
}

type transactionRequest struct {
	Items        []transactionItem `json:"items"`
	CurrencyCode string            `json:"currency_code"`
	CustomData   map[string]string `json:"custom_data"`
}

type transactionItem struct {
	Quantity int              `json:"quantity"`
	Price    transactionPrice `json:"price"`
}

type transactionPrice struct {
	Description string  `json:"description"`
	Name        string  `json:"name"`
	UnitPrice   money   `json:"unit_price"`
	Product     product `json:"product"`
}

type money struct {
	Amount       string `json:"amount"`
	CurrencyCode string `json:"currency_code"`
}

type product struct {
	Name        string `json:"name"`
	TaxCategory string `json:"tax_category"`
}

// CreateTransaction opens a draft transaction for one non-catalog item and returns its txn_ ID.
// The buyer pays it in Paddle.js checkout; custom_data.purchase_id links it back to the purchase.
func (c *Client) CreateTransaction(ctx context.Context, in purchase.PaymentRequest) (string, error) {
	body, err := json.Marshal(transactionRequest{
		Items: []transactionItem{{
			Quantity: 1,
			Price: transactionPrice{
				Description: priceNotePrefix + in.PurchaseID,
				Name:        truncateRunes(in.Title, maxPriceNameRunes),
				UnitPrice:   money{Amount: strconv.FormatInt(in.AmountKrw, 10), CurrencyCode: currencyKRW},
				Product:     product{Name: truncateRunes(in.Title, maxProductNameRunes), TaxCategory: taxCategory},
			},
		}},
		CurrencyCode: currencyKRW,
		CustomData:   map[string]string{"purchase_id": in.PurchaseID},
	})
	if err != nil {
		return "", fmt.Errorf("encode paddle transaction: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/transactions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build paddle request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Paddle-Version", apiVersion)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("paddle create transaction: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("read paddle response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("paddle create transaction: status %d, error code %q", resp.StatusCode, errorCode(data))
	}
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("decode paddle response: %w", err)
	}
	if !TransactionIDPattern.MatchString(out.Data.ID) {
		return "", errors.New("paddle response has no valid transaction id")
	}
	return out.Data.ID, nil
}

// Why: only Paddle's short error code goes into our logs, never the detail text, which can echo request values.
func errorCode(data []byte) string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &body) != nil || len(body.Error.Code) > maxErrorCodeLen || !errorCodePattern.MatchString(body.Error.Code) {
		return ""
	}
	return body.Error.Code
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
