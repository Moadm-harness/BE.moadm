package config

import "errors"

var errNotImplemented = errors.New("not implemented")

// Config holds the validated server settings.
type Config struct {
	Env           string
	Addr          string
	PublicBaseURL string
	FEBaseURL     string
	DatabasePath  string
	JWTSecret     []byte
	MasterKey     []byte
	MailDriver    string
	SMTP          SMTPConfig
}

// SMTPConfig holds the SMTP mail settings.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

// Load reads and validates the settings from getenv.
func Load(getenv func(string) string) (Config, error) {
	return Config{}, errNotImplemented
}
