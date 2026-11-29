package app

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	envPaddleMonthlyPriceName = "MOADM_PADDLE_PRICE_ID_MONTHLY"
	envPaddleYearlyPriceName  = "MOADM_PADDLE_PRICE_ID_YEARLY"
)

// Why: this runs after the webhook secret is loaded, and checkSecret already rejects a weak one, so only a missing secret is reported here.
func loadSubscription(get func(string) string, cfg *Config) []error {
	cfg.PaddlePriceIDMonthly = get(envPaddleMonthlyPriceName)
	cfg.PaddlePriceIDYearly = get(envPaddleYearlyPriceName)
	if !cfg.SubscriptionEnabled() {
		return nil
	}
	problems := []error{checkPaddleValue(envPaddleKeyName, cfg.PaddleAPIKey)}
	// Why: one price alone is a valid setup (a single billing interval). A price that is not set is simply not sold, so only a set one is checked.
	if cfg.PaddlePriceIDMonthly != "" {
		problems = append(problems, checkPaddleValue(envPaddleMonthlyPriceName, cfg.PaddlePriceIDMonthly))
	}
	if cfg.PaddlePriceIDYearly != "" {
		problems = append(problems, checkPaddleValue(envPaddleYearlyPriceName, cfg.PaddlePriceIDYearly))
	}
	if cfg.PaddleWebhookSecret == "" {
		problems = append(problems, checkPaddleValue(envPaddleWebhookName, ""))
	}
	if cfg.PaddlePriceIDMonthly != "" && cfg.PaddlePriceIDMonthly == cfg.PaddlePriceIDYearly {
		problems = append(problems, fmt.Errorf("%s must differ from %s", envPaddleYearlyPriceName, envPaddleMonthlyPriceName))
	}
	// Why: the Paddle SDK keeps only the scheme and host of the base URL, so a path would be dropped without notice.
	if u, err := url.Parse(cfg.PaddleBaseURL); err == nil && u.Host != "" && u.Path != "" && u.Path != "/" {
		problems = append(problems, fmt.Errorf("%s must not have a path when the subscription price IDs are set", envPaddleBaseURL))
	}
	return problems
}

// SubscriptionEnabled reports whether the subscription API is served, subscription webhooks are applied, and the kit APIs check the subscription.
// It is on when at least one of the monthly and yearly price IDs is set.
func (c Config) SubscriptionEnabled() bool {
	return c.PaddlePriceIDMonthly != "" || c.PaddlePriceIDYearly != ""
}

func checkPaddleValue(key, value string) error {
	switch {
	case value == "":
		return fmt.Errorf("%s is required when the subscription price IDs are set", key)
	case strings.HasPrefix(value, placeholderPrefix):
		return fmt.Errorf("%s still has the %s placeholder value", key, placeholderPrefix)
	}
	return nil
}

// LoadPaddleAPIConfig reads only the Paddle API settings the subscription tools need: the API key, the environment,
// the base URL, and both price IDs.
// Why: tools such as cmd/subscription run without the server secrets, so they must not go through LoadConfig.
func LoadPaddleAPIConfig(lookup func(string) (string, bool)) (Config, error) {
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}
	var cfg Config
	problems := loadPaddle(get, &cfg)
	cfg.PaddlePriceIDMonthly = get(envPaddleMonthlyPriceName)
	cfg.PaddlePriceIDYearly = get(envPaddleYearlyPriceName)
	problems = append(problems,
		checkPaddleValue(envPaddleKeyName, cfg.PaddleAPIKey),
		checkPaddleValue(envPaddleMonthlyPriceName, cfg.PaddlePriceIDMonthly),
		checkPaddleValue(envPaddleYearlyPriceName, cfg.PaddlePriceIDYearly),
	)
	if cfg.PaddlePriceIDMonthly != "" && cfg.PaddlePriceIDMonthly == cfg.PaddlePriceIDYearly {
		problems = append(problems, fmt.Errorf("%s must differ from %s", envPaddleYearlyPriceName, envPaddleMonthlyPriceName))
	}
	if err := errors.Join(problems...); err != nil {
		return Config{}, fmt.Errorf("invalid Paddle settings: %w", err)
	}
	return cfg, nil
}
