package app

import (
	"fmt"
	"net/url"
	"strings"
)

const (
	envPaddleHookKeyName      = "MOADM_PADDLE_WEBHOOK_SECRET"
	envPaddleMonthlyPriceName = "MOADM_PADDLE_PRICE_ID_MONTHLY"
	envPaddleYearlyPriceName  = "MOADM_PADDLE_PRICE_ID_YEARLY"
)

func loadSubscription(get func(string) string, cfg *Config) []error {
	cfg.PaddleWebhookSecret = get(envPaddleHookKeyName)
	cfg.PaddlePriceIDMonthly = get(envPaddleMonthlyPriceName)
	cfg.PaddlePriceIDYearly = get(envPaddleYearlyPriceName)
	if !cfg.SubscriptionEnabled() {
		return nil
	}
	problems := []error{
		checkPaddleValue(envPaddleKeyName, cfg.PaddleAPIKey),
		checkPaddleValue(envPaddleHookKeyName, cfg.PaddleWebhookSecret),
		checkPaddleValue(envPaddleMonthlyPriceName, cfg.PaddlePriceIDMonthly),
		checkPaddleValue(envPaddleYearlyPriceName, cfg.PaddlePriceIDYearly),
	}
	if cfg.PaddlePriceIDMonthly != "" && cfg.PaddlePriceIDMonthly == cfg.PaddlePriceIDYearly {
		problems = append(problems, fmt.Errorf("%s must differ from %s", envPaddleYearlyPriceName, envPaddleMonthlyPriceName))
	}
	// Why: the Paddle SDK keeps only the scheme and host of the base URL, so a path would be dropped without notice.
	if u, err := url.Parse(cfg.PaddleBaseURL); err == nil && u.Host != "" && u.Path != "" && u.Path != "/" {
		problems = append(problems, fmt.Errorf("%s must not have a path when %s is set", envPaddleBaseURL, envPaddleHookKeyName))
	}
	return problems
}

// SubscriptionEnabled reports whether the subscription API and webhook are served and the kit APIs check the subscription.
func (c Config) SubscriptionEnabled() bool {
	return c.PaddleWebhookSecret != ""
}

func checkPaddleValue(key, value string) error {
	switch {
	case value == "":
		return fmt.Errorf("%s is required when %s is set", key, envPaddleHookKeyName)
	case strings.HasPrefix(value, placeholderPrefix):
		return fmt.Errorf("%s still has the %s placeholder value", key, placeholderPrefix)
	}
	return nil
}
