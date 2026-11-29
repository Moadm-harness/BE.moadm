package preset

import "time"

// Cursor is the last item of a page in (CreatedAt, ID) descending order.
type Cursor struct {
	CreatedAt time.Time
	ID        string
}

// Page asks for at most Limit items after After. A nil After starts from the newest item.
type Page struct {
	After *Cursor
	Limit int
}
