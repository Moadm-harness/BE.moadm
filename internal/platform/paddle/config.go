package paddle

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// ErrInvalidAPIBase means the API base URL is not https, or is http to a host that is not loopback.
var ErrInvalidAPIBase = errors.New("paddle API base must be an https URL (http only for a loopback host) without userinfo, query, or fragment")

// CheckAPIBase validates the Paddle API base URL.
func CheckAPIBase(raw string) error {
	if strings.ContainsAny(raw, "?#") {
		return ErrInvalidAPIBase
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return ErrInvalidAPIBase
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopback(u.Hostname()) {
			return nil
		}
	}
	return ErrInvalidAPIBase
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
