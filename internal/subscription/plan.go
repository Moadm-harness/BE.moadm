package subscription

const (
	planPro       = "pro"
	intervalMonth = "month"
	intervalYear  = "year"
)

// Plan is a paid plan with its products and Paddle prices.
type Plan struct {
	Code     string
	Name     string
	Products []string
	Prices   []Price
}

// Price is one billing interval of a plan.
type Price struct {
	Interval      string
	PaddlePriceID string
}

// Catalog maps Paddle price IDs to plans and plans to product codes.
type Catalog struct {
	monthlyPriceID string
	yearlyPriceID  string
}

// NewCatalog returns the catalog of the pro plan with its monthly and yearly price IDs.
func NewCatalog(monthlyPriceID, yearlyPriceID string) *Catalog {
	return &Catalog{monthlyPriceID: monthlyPriceID, yearlyPriceID: yearlyPriceID}
}

// Plans returns all plans in display order.
func (c *Catalog) Plans() []Plan {
	return []Plan{{
		Code:     planPro,
		Name:     "Pro",
		Products: []string{"ai-kit"},
		Prices: []Price{
			{Interval: intervalMonth, PaddlePriceID: c.monthlyPriceID},
			{Interval: intervalYear, PaddlePriceID: c.yearlyPriceID},
		},
	}}
}

type planPrice struct {
	planCode string
	interval string
	priceID  string
}

func (c *Catalog) firstKnownPrice(priceIDs []string) (planPrice, bool) {
	for _, id := range priceIDs {
		for _, plan := range c.Plans() {
			for _, price := range plan.Prices {
				if price.PaddlePriceID == id {
					return planPrice{planCode: plan.Code, interval: price.Interval, priceID: id}, true
				}
			}
		}
	}
	return planPrice{}, false
}

func (c *Catalog) priceID(planCode, interval string) (string, bool) {
	for _, plan := range c.Plans() {
		if plan.Code != planCode {
			continue
		}
		for _, price := range plan.Prices {
			if price.Interval == interval {
				return price.PaddlePriceID, true
			}
		}
	}
	return "", false
}

func (c *Catalog) products(planCode string) []string {
	for _, plan := range c.Plans() {
		if plan.Code == planCode {
			return plan.Products
		}
	}
	return []string{}
}
