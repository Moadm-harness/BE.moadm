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
	"unicode/utf8"

	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
)

const (
	apiVersion          = "1"
	currencyKRW         = "KRW"
	taxCategory         = "standard"
	priceNotePrefix     = "Moadm purchase "
	maxPriceNameRunes   = 150
	maxProductNameRunes = 200
	maxErrorCodeLen     = 64
)

var (
	transactionIDPattern = regexp.MustCompile(`^txn_[a-z\d]{26}$`)
	errorCodePattern     = regexp.MustCompile(`^[a-z0-9_]+$`)
)

// ValidTransactionID reports whether id has the Paddle transaction id format.
func ValidTransactionID(id string) bool { return transactionIDPattern.MatchString(id) }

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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/transactions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build paddle request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Paddle-Version", apiVersion)
	resp, err := c.noRedirectHTTP().Do(req)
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
	if !ValidTransactionID(out.Data.ID) {
		return "", errors.New("paddle response has no valid transaction id")
	}
	return out.Data.ID, nil
}

// Why: a redirect would carry the API key and the purchase to another host, so the 3xx answer itself is the failure.
func (c *Client) noRedirectHTTP() *http.Client {
	hc := *c.cfg.HTTPClient
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &hc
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
