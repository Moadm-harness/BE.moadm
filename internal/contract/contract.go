// Package contract holds the names and limits shared by moadm-vault and the Moadm server.
package contract

import "regexp"

// MetaSecrets is the tools/call _meta key that carries secret values (name → value).
const MetaSecrets = "moadm/secrets"

// MetaRequiredSecrets is the tool _meta key that lists the secret names a tool requires.
const MetaRequiredSecrets = "moadm/requiredSecrets"

// MaxValueBytes is the largest secret value in bytes.
const MaxValueBytes = 8192

// NamePattern is the rule for secret names.
var NamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

// ValidName reports whether name follows NamePattern.
func ValidName(name string) bool {
	return NamePattern.MatchString(name)
}
