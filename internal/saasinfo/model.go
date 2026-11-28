package saasinfo

type Category string

const (
	CategoryPaaS Category = "paas"
	CategoryIaaS Category = "iaas"
	CategoryEdge Category = "edge"
	CategoryBaaS Category = "baas"
)

var Categories = []Category{CategoryPaaS, CategoryIaaS, CategoryEdge, CategoryBaaS}

type SourceType string

const (
	SourceCommunityGlobal SourceType = "community_global"
	SourceCommunityKR     SourceType = "community_kr"
	SourceReviewSite      SourceType = "review_site"
	SourceBlog            SourceType = "blog"
)

var SourceTypes = []SourceType{SourceCommunityGlobal, SourceCommunityKR, SourceReviewSite, SourceBlog}

type Sentiment string

const (
	SentimentPositive Sentiment = "positive"
	SentimentNegative Sentiment = "negative"
	SentimentMixed    Sentiment = "mixed"
)

var Sentiments = []Sentiment{SentimentPositive, SentimentNegative, SentimentMixed}

type PointKind string

const (
	PointPro     PointKind = "pro"
	PointCon     PointKind = "con"
	PointFeature PointKind = "feature"
)

var PointKinds = []PointKind{PointPro, PointCon, PointFeature}

type Provider struct {
	ID               string
	Name             string
	Category         Category
	Summary          string
	Website          string
	PricingSummary   string
	FreeTier         string
	PricingAsOf      string
	PricingSourceURL string
	KoreaRegion      string
	Pros             []string
	Cons             []string
	Features         []string
	Reviews          []Review
}

type Review struct {
	ProviderID  string
	SourceType  SourceType
	SourceName  string
	URL         string
	Title       string
	Excerpt     string
	Sentiment   Sentiment
	Topics      []string
	PublishedAt string
	VerifiedAt  string
}

type SentimentCount struct {
	Positive int
	Negative int
	Mixed    int
}

type Comparison struct {
	Provider  Provider
	Sentiment SentimentCount
}

type ReviewFilter struct {
	Query       string
	ProviderIDs []string
	SourceType  SourceType
}

type SearchParams struct {
	Query       string
	ProviderIDs []string
	SourceType  string
	Limit       int
}

type SearchResult struct {
	Reviews   []Review
	Total     int
	Truncated bool
}
