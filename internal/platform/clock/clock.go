package clock

import "time"

// Clock gives the current time so callers can inject a fake one in tests.
type Clock interface {
	Now() time.Time
}
