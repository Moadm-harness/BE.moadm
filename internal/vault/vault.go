package vault

import "time"

// Options configures a Vault.
type Options struct {
	Dir        string
	ScryptLogN int
	Now        func() time.Time
}

// Vault is the encrypted secret store in Options.Dir.
type Vault struct{}

// Open returns a Vault for o. It does not touch the file system.
func Open(o Options) *Vault {
	return &Vault{}
}

// Info is the public part of one secret.
type Info struct {
	Name          string
	RemoteAllowed bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// CachedValue is a decrypted remote-allowed value and the hash of its ciphertext.
type CachedValue struct {
	CiphertextHash [32]byte
	Value          string
}

// RemoteMaterial is what an unlocked MCP process keeps in memory.
type RemoteMaterial struct {
	ServerURL  string
	AccountKey string
	MACKey     []byte
	Recipient  string
	Values     map[string]CachedValue
}

// Initialized reports whether the vault file exists.
func (v *Vault) Initialized() (bool, error) { return false, nil }

// Init creates the vault file with the master password pw.
func (v *Vault) Init(pw string) error { return nil }

// Set adds a new secret. It needs no password.
func (v *Vault) Set(name, value string) error { return nil }

// List returns the public part of all secrets.
func (v *Vault) List() ([]Info, error) { return nil, nil }

// Has reports whether a secret with the name exists.
func (v *Vault) Has(name string) (bool, error) { return false, nil }

// Get returns the plaintext value of the secret.
func (v *Vault) Get(pw, name string) (string, error) { return "", nil }

// Update replaces the value of an existing secret.
func (v *Vault) Update(pw, name, value string) (allowCleared bool, err error) { return false, nil }

// Delete removes the secret.
func (v *Vault) Delete(pw, name string) error { return nil }

// RemoteAllow allows the secret to be sent to the server.
func (v *Vault) RemoteAllow(pw, name string) error { return nil }

// RemoteDeny stops the secret from being sent to the server. It needs no password.
func (v *Vault) RemoteDeny(name string) error { return nil }

// ChangePassword re-wraps the identity with newPW.
func (v *Vault) ChangePassword(oldPW, newPW string) error { return nil }

// Login stores the server address and the account key.
func (v *Vault) Login(pw, serverURL, accountKey string) error { return nil }

// UnlockRemote decrypts the account and all MAC-verified remote-allowed secrets.
func (v *Vault) UnlockRemote(pw string) (*RemoteMaterial, error) { return nil, nil }

// DecryptAllowed decrypts the named MAC-verified remote-allowed secrets.
func (v *Vault) DecryptAllowed(pw string, names []string) (map[string]CachedValue, error) {
	return nil, nil
}

// Snapshot is a read-only view of the vault file.
type Snapshot struct{}

// Snapshot reads the vault file without a password.
func (v *Vault) Snapshot() (*Snapshot, error) { return nil, nil }

// Recipient returns the age recipient in the file.
func (s *Snapshot) Recipient() string { return "" }

// HasAccount reports whether an account is stored.
func (s *Snapshot) HasAccount() bool { return false }

// ServerURL returns the stored server address.
func (s *Snapshot) ServerURL() string { return "" }

// AccountHash returns sha256 of the account ciphertext and the server address.
func (s *Snapshot) AccountHash() [32]byte { return [32]byte{} }

// Has reports whether a secret with the name exists.
func (s *Snapshot) Has(name string) bool { return false }

// CiphertextHash returns sha256 of the secret ciphertext.
func (s *Snapshot) CiphertextHash(name string) [32]byte { return [32]byte{} }

// RemoteAllowedVerified reports whether the secret is remote-allowed with a valid MAC.
func (s *Snapshot) RemoteAllowedVerified(name string, macKey []byte) bool { return false }

// NormalizeServerURL checks and normalizes a server address for login.
func NormalizeServerURL(raw string) (string, error) { return "", nil }
