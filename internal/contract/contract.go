package contract

import (
	"regexp"
	"unicode/utf8"
)

// MetaKeyValues is the tools/call _meta key that carries secret values (name → value).
const MetaKeyValues = "moadm/secrets"

// MetaKeyRequired is the tool _meta key that lists the secret names a tool requires.
const MetaKeyRequired = "moadm/requiredSecrets"

// MaxValueBytes is the largest secret value in bytes.
const MaxValueBytes = 8192

// NamePattern is the rule for secret names.
var NamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

// ValidName reports whether name follows NamePattern.
func ValidName(name string) bool {
	return NamePattern.MatchString(name)
}

// ValidValue reports whether value is 1 to MaxValueBytes bytes of valid UTF-8.
func ValidValue(value string) bool {
	return len(value) > 0 && len(value) <= MaxValueBytes && utf8.ValidString(value)
}
