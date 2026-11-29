package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

const (
	resendEndpoint    = "https://api.resend.com/emails"
	resendTimeout     = 10 * time.Second
	resendMaxErrBytes = 1024
)

// Resend sends mail through the Resend HTTP API.
// Why: some hosts (for example Railway Hobby) block outbound SMTP ports, but allow HTTPS.
type Resend struct {
	APIKey   string
	From     string
	Endpoint string       // empty means the Resend production endpoint
	Client   *http.Client // nil means http.DefaultClient
}

type resendRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
}

// resendFrom formats the sender as `Name <email>` for the Resend API.
// Why: net/mail.Address.String() quotes the name or encodes a non-ASCII name as RFC 2047
// (`=?utf-8?q?...?=`). Resend rejects both forms with a 422 "Invalid `from` field".
func resendFrom(a *mail.Address) string {
	// Drop characters that would break the `Name <email>` shape.
	name := strings.TrimSpace(strings.NewReplacer(`"`, "", "<", "", ">", "", "\r", "", "\n", "").Replace(a.Name))
	if name == "" {
		return a.Address
	}
	return name + " <" + a.Address + ">"
}

// Send delivers msg. The request must finish in 10 seconds.
func (r Resend) Send(ctx context.Context, msg Message) error {
	from, err := mail.ParseAddress(r.From)
	if err != nil {
		return fmt.Errorf("resend: invalid from address: %w", err)
	}
	to, err := mail.ParseAddress(msg.To)
	if err != nil {
		return fmt.Errorf("resend: invalid recipient: %w", err)
	}
	body, err := json.Marshal(resendRequest{
		From:    resendFrom(from),
		To:      []string{to.Address},
		Subject: msg.Subject,
		Text:    msg.Body,
	})
	if err != nil {
		return fmt.Errorf("resend: encode: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, resendTimeout)
	defer cancel()
	endpoint := r.Endpoint
	if endpoint == "" {
		endpoint = resendEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("resend: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")

	client := r.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("resend: request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, resendMaxErrBytes))
		return fmt.Errorf("resend: status %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, resendMaxErrBytes))
	return nil
}
