package subscription

// PlanPro is the code of the paid plan.
const PlanPro = "pro"

const planProName = "Pro"

// Plan is a paid plan with its products and Paddle prices.
type Plan struct {
	Code     string
	Name     string
	Products []string
	Prices   []Price
}

// Price is one billing interval of a plan and its Paddle price ID.
type Price struct {
	Interval      Interval
	PaddlePriceID string
}

// Catalog maps Paddle price IDs to plans and plans to product codes.
type Catalog struct {
	monthlyPriceID string
	yearlyPriceID  string
}

// NewCatalog returns the catalog of the pro plan with its monthly and yearly Paddle price IDs.
// An empty ID means that interval is not sold, so the plan has only the other price.
func NewCatalog(monthlyPriceID, yearlyPriceID string) Catalog {
	return Catalog{monthlyPriceID: monthlyPriceID, yearlyPriceID: yearlyPriceID}
}

// Plans returns every plan in display order.
func (c Catalog) Plans() []Plan {
	prices := make([]Price, 0, 2)
	if c.monthlyPriceID != "" {
		prices = append(prices, Price{Interval: IntervalMonth, PaddlePriceID: c.monthlyPriceID})
	}
	if c.yearlyPriceID != "" {
		prices = append(prices, Price{Interval: IntervalYear, PaddlePriceID: c.yearlyPriceID})
	}
	return []Plan{{Code: PlanPro, Name: planProName, Products: []string{ProductAIKit, ProductSaaSInfo}, Prices: prices}}
}

// Products returns the product codes of planCode. An unknown plan has none.
func (c Catalog) Products(planCode string) []string {
	for _, p := range c.Plans() {
		if p.Code == planCode {
			return p.Products
		}
	}
	return []string{}
}

// PriceID returns the Paddle price ID of planCode for interval.
func (c Catalog) PriceID(planCode string, interval Interval) (string, bool) {
	for _, p := range c.Plans() {
		if p.Code != planCode {
			continue
		}
		for _, price := range p.Prices {
			if price.Interval == interval {
				return price.PaddlePriceID, true
			}
		}
	}
	return "", false
}

type planPrice struct {
	planCode string
	interval Interval
	priceID  string
}

func (c Catalog) firstKnownPrice(priceIDs []string) (planPrice, bool) {
	for _, id := range priceIDs {
		for _, p := range c.Plans() {
			for _, price := range p.Prices {
				if price.PaddlePriceID == id {
					return planPrice{planCode: p.Code, interval: price.Interval, priceID: id}, true
				}
			}
		}
	}
	return planPrice{}, false
}
