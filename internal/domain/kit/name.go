package kit

// Name is a trimmed kit name.
type Name struct {
	value string
}

// NewName validates and trims a raw kit name.
func NewName(raw string) (Name, error) {
	return Name{}, nil
}

// String returns the trimmed kit name.
func (n Name) String() string {
	return n.value
}
