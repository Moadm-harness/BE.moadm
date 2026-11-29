package cloud

import (
	"bytes"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// GCPTokenURL is the only OAuth token endpoint a service account key may use.
const GCPTokenURL = "https://oauth2.googleapis.com/token" //nolint:gosec // Why: a public endpoint URL, not a credential.

// MaxServiceAccountJSONBytes is the largest service account JSON accepted.
const MaxServiceAccountJSONBytes = 64 << 10

const (
	maxKeyIDLength = 128
	maxEmailLength = 254
)

var projectIDPattern = regexp.MustCompile(`^(?:[a-z0-9.-]{1,63}:)?[a-z][-a-z0-9]{4,28}[a-z0-9]$`)

// ServiceAccount is the part of a GCP service account JSON key that Safe Infra uses.
type ServiceAccount struct {
	ProjectID    string
	PrivateKeyID string
	PrivateKey   string
	ClientEmail  string
}

// ParseServiceAccount checks a service account JSON key. Errors never contain values from the key.
func ParseServiceAccount(raw string) (ServiceAccount, error) {
	if len(raw) > MaxServiceAccountJSONBytes {
		return ServiceAccount{}, fmt.Errorf("service_account_json must be at most %d bytes", MaxServiceAccountJSONBytes)
	}
	var f struct {
		Type         string `json:"type"`
		ProjectID    string `json:"project_id"`
		PrivateKeyID string `json:"private_key_id"`
		PrivateKey   string `json:"private_key"`
		ClientEmail  string `json:"client_email"`
		TokenURI     string `json:"token_uri"`
	}
	trimmed := bytes.TrimSpace([]byte(raw))
	if len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(trimmed, &f) != nil {
		return ServiceAccount{}, errors.New("service_account_json must be the JSON key file of a service account")
	}
	switch {
	case f.Type != "service_account":
		return ServiceAccount{}, errors.New("service_account_json type must be service_account")
	case f.ProjectID == "" || f.PrivateKeyID == "" || f.PrivateKey == "" || f.ClientEmail == "":
		return ServiceAccount{}, errors.New("service_account_json needs project_id, private_key_id, private_key and client_email")
	case !projectIDPattern.MatchString(f.ProjectID):
		return ServiceAccount{}, errors.New("service_account_json project_id is not a valid project id")
	case len(f.PrivateKeyID) > maxKeyIDLength || strings.ContainsFunc(f.PrivateKeyID, isControl):
		return ServiceAccount{}, errors.New("service_account_json private_key_id is not valid")
	case len(f.ClientEmail) > maxEmailLength || !strings.Contains(f.ClientEmail, "@") || strings.ContainsFunc(f.ClientEmail, isControl):
		return ServiceAccount{}, errors.New("service_account_json client_email is not a mail address")
	// Why: token_uri is user input and the server posts a signed assertion to it, so any other URL is a request forgery risk.
	case f.TokenURI != GCPTokenURL:
		return ServiceAccount{}, errors.New("service_account_json token_uri must be " + GCPTokenURL)
	case !isRSAPrivateKey(f.PrivateKey):
		return ServiceAccount{}, errors.New("service_account_json private_key must be a PEM RSA private key")
	}
	return ServiceAccount{ProjectID: f.ProjectID, PrivateKeyID: f.PrivateKeyID, PrivateKey: f.PrivateKey, ClientEmail: f.ClientEmail}, nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

// Why: the same PKCS#8-then-PKCS#1 order as golang.org/x/oauth2, so a key accepted here also signs there.
func isRSAPrivateKey(pemText string) bool {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return false
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		_, ok := key.(*rsa.PrivateKey)
		return ok
	}
	_, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	return err == nil
}
