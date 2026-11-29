package vault_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"filippo.io/age/armor"

	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	testPW     = "correct-horse-1"
	testLogN   = 10
	testServer = "https://moadm.example.com"
	testAcct   = "acct-key-0123456789"
)

var fixedNow = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

func nowFunc() time.Time { return fixedNow }

func openVault(t *testing.T, dir string) *vault.Vault {
	t.Helper()
	v := vault.Open(vault.Options{Dir: dir, ScryptLogN: testLogN, Now: nowFunc})
	if v == nil {
		t.Fatal("vault.Open returned nil")
	}
	return v
}

// newVault returns an initialized vault in a fresh temp dir.
func newVault(t *testing.T) (*vault.Vault, string) {
	t.Helper()
	dir := t.TempDir()
	v := openVault(t, dir)
	if err := v.Init(testPW); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return v, dir
}

func vaultFile(dir string) string { return filepath.Join(dir, "vault.json") }

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

func mustSet(t *testing.T, v *vault.Vault, name, value string) {
	t.Helper()
	if err := v.Set(name, value); err != nil {
		t.Fatalf("Set(%s): %v", name, err)
	}
}

func mustAllow(t *testing.T, v *vault.Vault, name string) {
	t.Helper()
	if err := v.RemoteAllow(testPW, name); err != nil {
		t.Fatalf("RemoteAllow(%s): %v", name, err)
	}
}

func mustLogin(t *testing.T, v *vault.Vault) {
	t.Helper()
	if err := v.Login(testPW, testServer, testAcct); err != nil {
		t.Fatalf("Login: %v", err)
	}
}

func mustUnlock(t *testing.T, v *vault.Vault) *vault.RemoteMaterial {
	t.Helper()
	rm, err := v.UnlockRemote(testPW)
	if err != nil {
		t.Fatalf("UnlockRemote: %v", err)
	}
	if rm == nil {
		t.Fatal("UnlockRemote returned nil material")
	}
	return rm
}

func mustSnapshot(t *testing.T, v *vault.Vault) *vault.Snapshot {
	t.Helper()
	s, err := v.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if s == nil {
		t.Fatal("Snapshot returned nil")
	}
	return s
}

func findInfo(list []vault.Info, name string) (vault.Info, bool) {
	for _, i := range list {
		if i.Name == name {
			return i, true
		}
	}
	return vault.Info{}, false
}

func mustList(t *testing.T, v *vault.Vault) []vault.Info {
	t.Helper()
	l, err := v.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return l
}

// editJSON rewrites vault.json through a generic map, like a user or an AI with a shell would.
func editJSON(t *testing.T, dir string, edit func(m map[string]any)) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(readFile(t, vaultFile(dir)), &m); err != nil {
		t.Fatalf("parse vault.json: %v", err)
	}
	edit(m)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vaultFile(dir), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func secretEntry(t *testing.T, m map[string]any, name string) map[string]any {
	t.Helper()
	secrets, ok := m["secrets"].(map[string]any)
	if !ok {
		t.Fatalf("vault.json has no secrets object: %v", m["secrets"])
	}
	e, ok := secrets[name].(map[string]any)
	if !ok {
		t.Fatalf("vault.json has no secret %q", name)
	}
	return e
}

func accountEntry(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	a, ok := m["account"].(map[string]any)
	if !ok {
		t.Fatalf("vault.json has no account object: %v", m["account"])
	}
	return a
}

var scryptStanza = regexp.MustCompile(`(?m)^(-> scrypt \S+ )(\d+)$`)

// raiseScryptWorkFactor rewrites the work factor in an armored age scrypt file.
func raiseScryptWorkFactor(t *testing.T, armored string, logN string) string {
	t.Helper()
	raw, err := io.ReadAll(armor.NewReader(strings.NewReader(armored)))
	if err != nil {
		t.Fatalf("dearmor wrappedIdentity: %v", err)
	}
	if !scryptStanza.Match(raw) {
		t.Fatal("wrappedIdentity has no scrypt stanza")
	}
	raw = scryptStanza.ReplaceAll(raw, []byte("${1}"+logN))
	var buf bytes.Buffer
	w := armor.NewWriter(&buf)
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func wantErr(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("error = %v, want %v", err, target)
	}
}
