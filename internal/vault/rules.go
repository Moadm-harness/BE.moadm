package vault

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Moadm-harness/BE.moadm/internal/contract"
)

const minPasswordChars = 8

func checkName(name string) error {
	if !contract.ValidName(name) {
		return ErrInvalidName
	}
	return nil
}

func checkValue(value string) error {
	if !contract.ValidValue(value) {
		return ErrInvalidValue
	}
	return nil
}

func checkPassword(pw string) error {
	if utf8.RuneCountInString(pw) < minPasswordChars {
		return ErrWeakPassword
	}
	return nil
}

// NormalizeServerURL checks and normalizes a server address for login.
func NormalizeServerURL(raw string) (string, error) {
	// Why: url.Parse keeps an empty "?" or "#" silently, so the raw text is checked as well.
	if strings.ContainsAny(raw, "?#") {
		return "", ErrInvalidServerURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrInvalidServerURL
	}
	if u.Path != "" && u.Path != "/" {
		return "", ErrInvalidServerURL
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", ErrInvalidServerURL
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return "", ErrInvalidServerURL
	}
	port := u.Port()
	if strings.HasSuffix(u.Host, ":") {
		return "", ErrInvalidServerURL
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", ErrInvalidServerURL
		}
	}
	if scheme == "http" && !isLoopbackHost(host) {
		return "", ErrInvalidServerURL
	}

	hostPort := host
	if strings.Contains(host, ":") {
		hostPort = "[" + host + "]"
	}
	if port != "" {
		hostPort += ":" + port
	}
	return scheme + "://" + hostPort, nil
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
