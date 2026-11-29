package subscription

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
	return nil
}

// Plans returns all plans in display order.
func (c *Catalog) Plans() []Plan {
	return nil
}
