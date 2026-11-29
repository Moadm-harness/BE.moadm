package subscription

// PlanPro is the code of the paid plan.
const PlanPro = "pro"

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
type Catalog struct{}

// NewCatalog returns the catalog of the pro plan with its monthly and yearly Paddle price IDs.
func NewCatalog(monthlyPriceID, yearlyPriceID string) Catalog {
	return Catalog{}
}

// Plans returns every plan in display order.
func (c Catalog) Plans() []Plan {
	return nil
}

// Products returns the product codes of planCode. An unknown plan has none.
func (c Catalog) Products(planCode string) []string {
	return nil
}
