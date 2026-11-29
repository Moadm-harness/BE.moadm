package kit

import (
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
)

// MaxPerAccount is how many kits one account can keep.
const MaxPerAccount = 50

// Kit is a saved composition. Composition is the snapshot taken when the answers were saved.
type Kit struct {
	ID          string
	AccountID   string
	Name        string
	Answers     survey.Answers
	Composition survey.Composition
	Version     int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Summary is one row of the kit list.
type Summary struct {
	ID            string
	Name          string
	Tool          string
	Version       int
	FragmentCount int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Changes is a partial kit update. A nil field keeps the stored value.
type Changes struct {
	Name        *string
	Answers     survey.Answers
	Composition *survey.Composition
	UpdatedAt   time.Time
}
