package kit

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// DefaultName is used when a kit is saved without a name.
const DefaultName = "나만의 AI Kit"

const maxNameRunes = 50

// Name is a trimmed kit name.
type Name struct {
	value string
}

// NewName validates and trims a raw kit name.
func NewName(raw string) (Name, error) {
	s := strings.TrimSpace(raw)
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxNameRunes || strings.ContainsFunc(s, unicode.IsControl) {
		return Name{}, ErrInvalidKitName
	}
	return Name{value: s}, nil
}

// String returns the trimmed kit name.
func (n Name) String() string {
	return n.value
}
