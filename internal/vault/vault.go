package vault

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"time"
)

// Options configures a Vault.
type Options struct {
	Dir        string
	ScryptLogN int
	Now        func() time.Time
}

// Vault is the encrypted secret store in Options.Dir.
type Vault struct {
	dir  string
	logN int
	now  func() time.Time
}

// Open returns a Vault for o. It does not touch the file system.
func Open(o Options) *Vault {
	logN := o.ScryptLogN
	if logN <= 0 || logN > maxScryptLogN {
		logN = maxScryptLogN
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Vault{dir: o.Dir, logN: logN, now: now}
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

func (v *Vault) stamp() time.Time { return v.now().UTC() }

// Initialized reports whether the vault file exists.
func (v *Vault) Initialized() (bool, error) {
	_, err := os.Stat(v.filePath())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("저장 파일 확인 실패: %w", err)
	}
	return true, nil
}

// Init creates the vault file with the master password pw.
func (v *Vault) Init(pw string) error {
	if err := checkPassword(pw); err != nil {
		return err
	}
	if ok, err := v.Initialized(); err != nil {
		return err
	} else if ok {
		return ErrAlreadyInitialized
	}
	k, err := newKeys()
	if err != nil {
		return err
	}
	wrapped, err := wrapKeys(k, pw, v.logN)
	if err != nil {
		return err
	}
	return v.create(&fileData{
		Version:         fileVersion,
		Recipient:       k.recipient,
		WrappedIdentity: wrapped,
		Secrets:         map[string]*secretEntry{},
	})
}

// Set adds a new secret. It needs no password.
func (v *Vault) Set(name, value string) error {
	if err := checkName(name); err != nil {
		return err
	}
	if err := checkValue(value); err != nil {
		return err
	}
	return v.update(func(f *fileData) error {
		if _, ok := f.Secrets[name]; ok {
			return ErrExists
		}
		ct, err := seal(f.Recipient, name, value)
		if err != nil {
			return err
		}
		now := v.stamp()
		f.Secrets[name] = &secretEntry{Ciphertext: ct, CreatedAt: now, UpdatedAt: now}
		return nil
	})
}

// List returns the public part of all secrets.
func (v *Vault) List() ([]Info, error) {
	f, err := v.readFile()
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(f.Secrets))
	for name, e := range f.Secrets {
		out = append(out, Info{Name: name, RemoteAllowed: e.RemoteAllowed, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Has reports whether a secret with the name exists.
func (v *Vault) Has(name string) (bool, error) {
	f, err := v.readFile()
	if err != nil {
		return false, err
	}
	_, ok := f.Secrets[name]
	return ok, nil
}

// Why: the scrypt work (about one second) runs without the file lock, so other commands are not blocked.
func (v *Vault) unlockFile(pw string) (*fileData, *keys, error) {
	f, err := v.readFile()
	if err != nil {
		return nil, nil, err
	}
	k, err := unwrapKeys(f.WrappedIdentity, f.Recipient, pw)
	if err != nil {
		return nil, nil, err
	}
	return f, k, nil
}

// Get returns the plaintext value of the secret.
func (v *Vault) Get(pw, name string) (string, error) {
	f, err := v.readFile()
	if err != nil {
		return "", err
	}
	e, ok := f.Secrets[name]
	if !ok {
		return "", ErrNotFound
	}
	k, err := unwrapKeys(f.WrappedIdentity, f.Recipient, pw)
	if err != nil {
		return "", err
	}
	return open(k, name, e.Ciphertext)
}

func (v *Vault) requireEntry(name string) error {
	ok, err := v.Has(name)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

func sameKeys(f *fileData, k *keys) error {
	if f.Recipient != k.recipient {
		return fmt.Errorf("잠금 해제 뒤에 공개 키가 바뀜: %w", ErrCorrupt)
	}
	return nil
}

// Update replaces the value of an existing secret.
func (v *Vault) Update(pw, name, value string) (allowCleared bool, err error) {
	if err := checkValue(value); err != nil {
		return false, err
	}
	if err := v.requireEntry(name); err != nil {
		return false, err
	}
	_, k, err := v.unlockFile(pw)
	if err != nil {
		return false, err
	}
	err = v.update(func(f *fileData) error {
		allowCleared = false
		if err := sameKeys(f, k); err != nil {
			return err
		}
		e, ok := f.Secrets[name]
		if !ok {
			return ErrNotFound
		}
		wasAllowed := e.RemoteAllowed && verifyMAC(k.macKey, e.RemoteMAC, purposeRemote, name, e.Ciphertext, k.recipient, "")
		ct, err := seal(k.recipient, name, value)
		if err != nil {
			return err
		}
		e.Ciphertext = ct
		e.UpdatedAt = v.stamp()
		switch {
		case wasAllowed:
			e.RemoteMAC = remoteMAC(k, name, e)
		case e.RemoteAllowed:
			e.RemoteAllowed, e.RemoteMAC, allowCleared = false, "", true
		default:
			e.RemoteMAC = ""
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return allowCleared, nil
}

// Delete removes the secret.
func (v *Vault) Delete(pw, name string) error {
	if err := v.requireEntry(name); err != nil {
		return err
	}
	_, k, err := v.unlockFile(pw)
	if err != nil {
		return err
	}
	return v.update(func(f *fileData) error {
		if err := sameKeys(f, k); err != nil {
			return err
		}
		if _, ok := f.Secrets[name]; !ok {
			return ErrNotFound
		}
		delete(f.Secrets, name)
		return nil
	})
}

// RemoteAllow allows the secret to be sent to the server.
func (v *Vault) RemoteAllow(pw, name string) error {
	if err := v.requireEntry(name); err != nil {
		return err
	}
	_, k, err := v.unlockFile(pw)
	if err != nil {
		return err
	}
	return v.update(func(f *fileData) error {
		if err := sameKeys(f, k); err != nil {
			return err
		}
		e, ok := f.Secrets[name]
		if !ok {
			return ErrNotFound
		}
		// Why: the MAC must only ever cover a ciphertext that really holds this name.
		if _, err := open(k, name, e.Ciphertext); err != nil {
			return err
		}
		e.RemoteAllowed = true
		e.RemoteMAC = remoteMAC(k, name, e)
		e.UpdatedAt = v.stamp()
		return nil
	})
}

// RemoteDeny stops the secret from being sent to the server. It needs no password.
func (v *Vault) RemoteDeny(name string) error {
	return v.update(func(f *fileData) error {
		e, ok := f.Secrets[name]
		if !ok {
			return ErrNotFound
		}
		e.RemoteAllowed = false
		e.RemoteMAC = ""
		e.UpdatedAt = v.stamp()
		return nil
	})
}

// ChangePassword re-wraps the identity with newPW.
func (v *Vault) ChangePassword(oldPW, newPW string) error {
	if err := checkPassword(newPW); err != nil {
		return err
	}
	before, k, err := v.unlockFile(oldPW)
	if err != nil {
		return err
	}
	wrapped, err := wrapKeys(k, newPW, v.logN)
	if err != nil {
		return err
	}
	return v.update(func(f *fileData) error {
		if f.WrappedIdentity != before.WrappedIdentity || f.Recipient != before.Recipient {
			return fmt.Errorf("비밀번호를 바꾸는 동안 저장 파일이 바뀜: %w", ErrBusy)
		}
		f.WrappedIdentity = wrapped
		return nil
	})
}

// Login stores the server address and the account key.
func (v *Vault) Login(pw, serverURL, accountKey string) error {
	norm, err := NormalizeServerURL(serverURL)
	if err != nil {
		return err
	}
	if err := checkValue(accountKey); err != nil {
		return err
	}
	_, k, err := v.unlockFile(pw)
	if err != nil {
		return err
	}
	return v.update(func(f *fileData) error {
		if err := sameKeys(f, k); err != nil {
			return err
		}
		ct, err := seal(k.recipient, accountItemName, accountKey)
		if err != nil {
			return err
		}
		a := &accountEntry{Ciphertext: ct, ServerURL: norm}
		a.MAC = accountMAC(k, a)
		f.Account = a
		return nil
	})
}

// UnlockRemote decrypts the account and all MAC-verified remote-allowed secrets.
func (v *Vault) UnlockRemote(pw string) (*RemoteMaterial, error) {
	f, err := v.readFile()
	if err != nil {
		return nil, err
	}
	if f.Account == nil {
		return nil, ErrNotLoggedIn
	}
	k, err := unwrapKeys(f.WrappedIdentity, f.Recipient, pw)
	if err != nil {
		return nil, err
	}
	a := f.Account
	if !verifyMAC(k.macKey, a.MAC, purposeAccount, accountItemName, a.Ciphertext, k.recipient, a.ServerURL) {
		return nil, ErrAccountTampered
	}
	accountKey, err := open(k, accountItemName, a.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("계정의 키 복호화 실패: %w", ErrAccountTampered)
	}
	values := map[string]CachedValue{}
	for name, e := range f.Secrets {
		if !e.RemoteAllowed || !verifyMAC(k.macKey, e.RemoteMAC, purposeRemote, name, e.Ciphertext, k.recipient, "") {
			continue
		}
		value, err := open(k, name, e.Ciphertext)
		if err != nil {
			return nil, err
		}
		values[name] = CachedValue{CiphertextHash: ciphertextHash(e.Ciphertext), Value: value}
	}
	return &RemoteMaterial{
		ServerURL:  a.ServerURL,
		AccountKey: accountKey,
		MACKey:     k.macKey,
		Recipient:  k.recipient,
		Values:     values,
	}, nil
}

// DecryptAllowed decrypts the named MAC-verified remote-allowed secrets.
func (v *Vault) DecryptAllowed(pw string, names []string) (map[string]CachedValue, error) {
	f, k, err := v.unlockFile(pw)
	if err != nil {
		return nil, err
	}
	out := make(map[string]CachedValue, len(names))
	for _, name := range names {
		e, ok := f.Secrets[name]
		if !ok {
			return nil, ErrNotFound
		}
		if !e.RemoteAllowed || !verifyMAC(k.macKey, e.RemoteMAC, purposeRemote, name, e.Ciphertext, k.recipient, "") {
			return nil, ErrNotRemoteAllowed
		}
		value, err := open(k, name, e.Ciphertext)
		if err != nil {
			return nil, err
		}
		out[name] = CachedValue{CiphertextHash: ciphertextHash(e.Ciphertext), Value: value}
	}
	return out, nil
}

// Snapshot is a read-only view of the vault file.
type Snapshot struct {
	f *fileData
}

// Snapshot reads the vault file without a password.
func (v *Vault) Snapshot() (*Snapshot, error) {
	f, err := v.readFile()
	if err != nil {
		return nil, err
	}
	return &Snapshot{f: f}, nil
}

// Recipient returns the age recipient in the file.
func (s *Snapshot) Recipient() string { return s.f.Recipient }

// HasAccount reports whether an account is stored.
func (s *Snapshot) HasAccount() bool { return s.f.Account != nil }

// ServerURL returns the stored server address.
func (s *Snapshot) ServerURL() string {
	if s.f.Account == nil {
		return ""
	}
	return s.f.Account.ServerURL
}

// AccountHash returns sha256 of the account ciphertext and the server address.
func (s *Snapshot) AccountHash() [32]byte {
	if s.f.Account == nil {
		return [32]byte{}
	}
	h := sha256.New()
	h.Write([]byte(s.f.Account.Ciphertext))
	h.Write([]byte{0})
	h.Write([]byte(s.f.Account.ServerURL))
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// Has reports whether a secret with the name exists.
func (s *Snapshot) Has(name string) bool {
	_, ok := s.f.Secrets[name]
	return ok
}

// CiphertextHash returns sha256 of the secret ciphertext.
func (s *Snapshot) CiphertextHash(name string) [32]byte {
	e, ok := s.f.Secrets[name]
	if !ok {
		return [32]byte{}
	}
	return ciphertextHash(e.Ciphertext)
}

// RemoteAllowedVerified reports whether the secret is remote-allowed with a valid MAC.
func (s *Snapshot) RemoteAllowedVerified(name string, macKey []byte) bool {
	e, ok := s.f.Secrets[name]
	if !ok || !e.RemoteAllowed {
		return false
	}
	return verifyMAC(macKey, e.RemoteMAC, purposeRemote, name, e.Ciphertext, s.f.Recipient, "")
}
