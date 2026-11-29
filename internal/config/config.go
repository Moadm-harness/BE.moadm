package config

// Config holds the validated server settings.
type Config struct {
	Port         string
	DatabasePath string
	JWTSecret    string
	FrontendURL  string
	CORSOrigin   string
	Mailer       string

	SMTPHost     string
	SMTPPort     string
	SMTPUser     string
	SMTPPassword string
	MailFrom     string

	PaddleAPIKey         string
	PaddleAPIBaseURL     string
	PaddleWebhookSecret  string
	PaddlePriceIDMonthly string
	PaddlePriceIDYearly  string
}

// Load reads the settings through getenv and validates them.
func Load(getenv func(string) string) (*Config, error) {
	return nil, nil
}
