package app

// Config is the validated server configuration.
type Config struct {
	Port                int
	DBPath              string
	JWTSecret           string
	KeyEncryptionSecret string
	PublicBaseURL       string
	CORSAllowedOrigins  []string
}

// LoadConfig reads and validates configuration through lookup.
func LoadConfig(lookup func(string) (string, bool)) (Config, error) {
	return Config{}, nil
}
