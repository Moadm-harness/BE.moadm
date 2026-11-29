package oauth

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/token"
)

const (
	maxRedirectURIs      = 5
	maxRedirectURILength = 2048
	maxClientNameLength  = 100
)

// Registration is a dynamic client registration request. Other metadata is ignored and not stored.
type Registration struct {
	RedirectURIs []string `json:"redirect_uris"`
	ClientName   string   `json:"client_name"`
}

// RegisterClient validates the metadata and stores a new public client.
func (s *Service) RegisterClient(ctx context.Context, in Registration) (Client, error) {
	if len(in.RedirectURIs) < 1 || len(in.RedirectURIs) > maxRedirectURIs {
		return Client{}, &Error{Status: http.StatusBadRequest, Code: "invalid_redirect_uri", Description: "redirect_uris must have 1 to 5 entries"}
	}
	for _, raw := range in.RedirectURIs {
		if !validRedirectURI(raw) {
			return Client{}, &Error{Status: http.StatusBadRequest, Code: "invalid_redirect_uri",
				Description: "each redirect URI must be an https URL or a loopback http URL, without user info or a fragment"}
		}
	}
	if utf8.RuneCountInString(in.ClientName) > maxClientNameLength || strings.ContainsFunc(in.ClientName, unicode.IsControl) {
		return Client{}, &Error{Status: http.StatusBadRequest, Code: "invalid_client_metadata", Description: "client_name must be at most 100 characters"}
	}
	c := Client{ID: token.New(), Name: in.ClientName, RedirectURIs: in.RedirectURIs, CreatedAt: s.now()}
	if err := s.repo.CreateClient(ctx, c); err != nil {
		return Client{}, err
	}
	return c, nil
}

func validRedirectURI(raw string) bool {
	if raw == "" || len(raw) > maxRedirectURILength || strings.Contains(raw, "#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" || u.Opaque != "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		host := u.Hostname()
		if host == "localhost" {
			return true
		}
		ip := net.ParseIP(host)
		return ip != nil && ip.IsLoopback()
	default:
		return false
	}
}
