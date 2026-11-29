package preset

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxPriceKrw is the highest accepted price.
const MaxPriceKrw = 100_000_000

// MinPaidPriceKrw is the lowest accepted price above 0.
// Why: 980 KRW is Paddle's minimum charge in KRW, so a lower paid price could never be checked out.
const MinPaidPriceKrw = 980

const (
	maxTitleRunes        = 100
	maxDescriptionRunes  = 5000
	maxRejectReasonRunes = 1000
)

var pricePattern = regexp.MustCompile(`^[0-9]{1,9}$`)

// Title is a trimmed preset title of 1 to 100 characters.
type Title struct{ value string }

// NewTitle validates and trims a raw title.
func NewTitle(raw string) (Title, error) {
	s, ok := boundedText(raw, maxTitleRunes)
	if !ok {
		return Title{}, ErrInvalidTitle
	}
	return Title{value: s}, nil
}

// String returns the trimmed title.
func (t Title) String() string { return t.value }

// Description is a trimmed preset description of 1 to 5000 characters.
type Description struct{ value string }

// NewDescription validates and trims a raw description.
func NewDescription(raw string) (Description, error) {
	s, ok := boundedText(raw, maxDescriptionRunes)
	if !ok {
		return Description{}, ErrInvalidDescription
	}
	return Description{value: s}, nil
}

// String returns the trimmed description.
func (d Description) String() string { return d.value }

// Price is a price in KRW: 0, or MinPaidPriceKrw to MaxPriceKrw.
type Price struct{ krw int64 }

// ParsePrice reads a decimal price with digits only: no sign, space, or exponent.
func ParsePrice(raw string) (Price, error) {
	if !pricePattern.MatchString(raw) {
		return Price{}, ErrInvalidPrice
	}
	krw, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return Price{}, ErrInvalidPrice
	}
	return NewPrice(krw)
}

// NewPrice validates a price given as a number.
func NewPrice(krw int64) (Price, error) {
	if krw < 0 || krw > MaxPriceKrw || (krw > 0 && krw < MinPaidPriceKrw) {
		return Price{}, ErrInvalidPrice
	}
	return Price{krw: krw}, nil
}

// Krw returns the price in KRW.
func (p Price) Krw() int64 { return p.krw }

// RejectReason is a trimmed review comment of 1 to 1000 characters.
type RejectReason struct{ value string }

// NewRejectReason validates and trims a raw reason.
func NewRejectReason(raw string) (RejectReason, error) {
	s, ok := boundedText(raw, maxRejectReasonRunes)
	if !ok {
		return RejectReason{}, ErrInvalidRejectReason
	}
	return RejectReason{value: s}, nil
}

// String returns the trimmed reason.
func (r RejectReason) String() string { return r.value }

func boundedText(raw string, maxRunes int) (string, bool) {
	if !utf8.ValidString(raw) {
		return "", false
	}
	s := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(s)
	return s, n >= 1 && n <= maxRunes
}
