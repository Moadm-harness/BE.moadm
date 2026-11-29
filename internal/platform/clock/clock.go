package clock

import "time"

// Layout is the UTC timestamp format stored in the database and sent in responses.
const Layout = "2006-01-02T15:04:05.000Z"

// Clock gives the current time so callers can inject a fake one in tests.
type Clock interface {
	Now() time.Time
}

// System is the real wall clock.
type System struct{}

// Now returns the current time.
func (System) Now() time.Time {
	return time.Now()
}

// Format renders t in Layout.
func Format(t time.Time) string {
	return t.UTC().Format(Layout)
}

// Parse reads a timestamp written by Format.
func Parse(s string) (time.Time, error) {
	return time.Parse(Layout, s)
}
