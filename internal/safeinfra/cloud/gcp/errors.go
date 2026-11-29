package gcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"golang.org/x/oauth2"
	"google.golang.org/api/googleapi"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const maxMessageLength = 1024

var fallbackMessages = map[cloud.ErrorCode]string{
	cloud.CodeGCPAuthFailed:   "Google did not accept the service account key",
	cloud.CodeGCPAccessDenied: "the service account is not allowed to perform this operation",
	cloud.CodeGCPThrottled:    "GCP throttled the request; try again later",
	cloud.CodeNotFound:        "the resource does not exist",
	cloud.CodeGCPUpstream:     "GCP returned an error",
}

var rateLimitReasons = map[string]bool{"rateLimitExceeded": true, "userRateLimitExceeded": true}

// Why: SDK error strings can include the request URL and the raw body; only the API message is returned,
// and a token error is reduced to the OAuth error code and description.
func toCloudError(err error) error {
	if err == nil {
		return nil
	}
	var cerr *cloud.Error
	if errors.As(err, &cerr) {
		return cerr
	}
	var gerr *googleapi.Error
	if errors.As(err, &gerr) {
		code := codeForStatus(gerr.Code)
		if gerr.Code == http.StatusForbidden && hasRateLimitReason(gerr) {
			code = cloud.CodeGCPThrottled
		}
		return &cloud.Error{Code: code, Message: message(code, gerr.Message)}
	}
	var rerr *oauth2.RetrieveError
	if errors.As(err, &rerr) {
		return tokenError(rerr)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &cloud.Error{Code: cloud.CodeGCPUpstream, Message: "the GCP request timed out"}
	}
	if errors.Is(err, context.Canceled) {
		return &cloud.Error{Code: cloud.CodeGCPUpstream, Message: "the GCP request was canceled"}
	}
	return &cloud.Error{Code: cloud.CodeGCPUpstream, Message: "the GCP request failed; check the network and try again"}
}

func codeForStatus(status int) cloud.ErrorCode {
	switch status {
	case http.StatusUnauthorized:
		return cloud.CodeGCPAuthFailed
	case http.StatusForbidden:
		return cloud.CodeGCPAccessDenied
	case http.StatusNotFound:
		return cloud.CodeNotFound
	case http.StatusTooManyRequests:
		return cloud.CodeGCPThrottled
	default:
		return cloud.CodeGCPUpstream
	}
}

func hasRateLimitReason(e *googleapi.Error) bool {
	for _, item := range e.Errors {
		if rateLimitReasons[item.Reason] {
			return true
		}
	}
	return false
}

func tokenError(e *oauth2.RetrieveError) error {
	status := 0
	if e.Response != nil {
		status = e.Response.StatusCode
	}
	code := cloud.CodeGCPAuthFailed
	switch {
	case status == http.StatusTooManyRequests:
		code = cloud.CodeGCPThrottled
	case status == 0 || status >= http.StatusInternalServerError:
		code = cloud.CodeGCPUpstream
	}
	errCode, desc := e.ErrorCode, e.ErrorDescription
	if errCode == "" {
		var body struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		if json.Unmarshal(e.Body, &body) == nil {
			errCode, desc = body.Error, body.Description
		}
	}
	text := strings.TrimSpace(errCode)
	if d := strings.TrimSpace(desc); d != "" {
		if text != "" {
			text += ": "
		}
		text += d
	}
	return &cloud.Error{Code: code, Message: message(code, text)}
}

func message(code cloud.ErrorCode, text string) string {
	if text = clip(strings.TrimSpace(text), maxMessageLength); text != "" {
		return text
	}
	return fallbackMessages[code]
}

// Why: names, labels and messages are user-controlled text that reaches the model, so each is capped.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
