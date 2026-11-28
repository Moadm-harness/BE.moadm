package app

const (
	DefaultAddr   = ":8080"
	DefaultDBPath = "./moadm.db"
)

type Config struct {
	Addr            string
	DBPath          string
	PaddleAPIKey    string
	PaddleEnv       string
	PaddleBaseURL   string
	AllowedPriceIDs []string
}

func LoadConfig(getenv func(string) string) (Config, error) {
	return Config{}, nil
}
