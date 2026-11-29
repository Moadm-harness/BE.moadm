package preset

import "time"

// Status is the review state of a preset version.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
)

// ParseStatus accepts the three review states.
func ParseStatus(raw string) (Status, bool) {
	switch s := Status(raw); s {
	case StatusPending, StatusApproved, StatusRejected:
		return s, true
	}
	return "", false
}

// Preset is a listing a seller offers. ApprovedVersionID is empty until a version is approved.
type Preset struct {
	ID                string
	SellerID          string
	Title             string
	Description       string
	PriceKrw          int64
	Listed            bool
	ApprovedVersionID string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	Deleted           bool
}

// Public reports whether anyone may see and buy the preset.
func (p Preset) Public() bool {
	return !p.Deleted && p.Listed && p.ApprovedVersionID != ""
}

// Version is one submitted file of a preset. Empty RepoURL, RepoRef, RejectReason, and ReviewedBy mean none.
type Version struct {
	ID           string
	PresetID     string
	SourceType   SourceType
	RepoURL      string
	RepoRef      string
	FileName     string
	FileSize     int64
	SHA256       string
	Status       Status
	RejectReason string
	ReviewedBy   string
	ReviewedAt   time.Time
	CreatedAt    time.Time
}

// FileNameFor returns the stored file name of a version.
func FileNameFor(versionID string) string {
	return versionID + ".zip"
}

// Detail is a preset with its newest version, as its seller sees it.
type Detail struct {
	Preset
	Latest Version
}

// Changes is a partial listing update. A nil field keeps the stored value.
type Changes struct {
	Title       *string
	Description *string
	PriceKrw    *int64
	Listed      *bool
	UpdatedAt   time.Time
}
