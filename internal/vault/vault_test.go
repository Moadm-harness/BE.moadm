package vault_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"filippo.io/age"

	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

func TestAC01_Init_CreatesFileAndEmptyList(t *testing.T) {
	dir := t.TempDir()
	v := openVault(t, dir)

	ok, err := v.Initialized()
	if err != nil || ok {
		t.Fatalf("Initialized before Init = %v, %v; want false, nil", ok, err)
	}
	if err := v.Init(testPW); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if _, err := os.Stat(vaultFile(dir)); err != nil {
		t.Fatalf("vault.json not created: %v", err)
	}
	ok, err = v.Initialized()
	if err != nil || !ok {
		t.Fatalf("Initialized after Init = %v, %v; want true, nil", ok, err)
	}
	list, err := v.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("List = %v, want 0 entries", list)
	}
}

func TestAC02_Set_StoresNoPlaintext(t *testing.T) {
	const value = "plain-SECRET-value-7781"
	v, dir := newVault(t)

	if err := v.Set("API_KEY", value); err != nil {
		t.Fatalf("Set: %v", err)
	}
	info, ok := findInfo(mustList(t, v), "API_KEY")
	if !ok {
		t.Fatal("List has no API_KEY")
	}
	if info.RemoteAllowed {
		t.Fatal("new secret is remote-allowed, want off")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("vault dir is empty")
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b := readFile(t, filepath.Join(dir, e.Name()))
		if bytes.Contains(b, []byte(value)) {
			t.Errorf("%s contains the plaintext value", e.Name())
		}
		// Business rule: the store file never holds the master password.
		if bytes.Contains(b, []byte(testPW)) {
			t.Errorf("%s contains the master password", e.Name())
		}
	}
}

func TestAC04_Get_ReturnsValue(t *testing.T) {
	v, _ := newVault(t)
	mustSet(t, v, "DB_PASS", "p@ss word\twith\nlines")

	got, err := v.Get(testPW, "DB_PASS")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != "p@ss word\twith\nlines" {
		t.Fatalf("Get = %q", got)
	}
}

func TestAC05_Update_NewValueKeepsRemoteAllow(t *testing.T) {
	v, _ := newVault(t)
	mustSet(t, v, "TOKEN", "old-value")
	mustAllow(t, v, "TOKEN")
	mustLogin(t, v)

	cleared, err := v.Update(testPW, "TOKEN", "new-value")
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if cleared {
		t.Fatal("Update cleared a valid remote allow")
	}
	got, err := v.Get(testPW, "TOKEN")
	if err != nil || got != "new-value" {
		t.Fatalf("Get after Update = %q, %v; want new-value", got, err)
	}
	info, _ := findInfo(mustList(t, v), "TOKEN")
	if !info.RemoteAllowed {
		t.Fatal("List shows remote allow off after Update")
	}
	rm := mustUnlock(t, v)
	if !mustSnapshot(t, v).RemoteAllowedVerified("TOKEN", rm.MACKey) {
		t.Fatal("remote allow MAC is not valid after Update")
	}
	if rm.Values["TOKEN"].Value != "new-value" {
		t.Fatalf("UnlockRemote value = %q, want new-value", rm.Values["TOKEN"].Value)
	}
}

func TestAC06_Delete_RemovesFromList(t *testing.T) {
	v, _ := newVault(t)
	mustSet(t, v, "GONE", "x")
	mustSet(t, v, "KEEP", "y")

	if err := v.Delete(testPW, "GONE"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	list := mustList(t, v)
	if _, ok := findInfo(list, "GONE"); ok {
		t.Fatal("List still has GONE")
	}
	if _, ok := findInfo(list, "KEEP"); !ok {
		t.Fatal("Delete removed another secret")
	}
}

func TestAC07_RemoteAllowThenDeny(t *testing.T) {
	v, _ := newVault(t)
	mustSet(t, v, "SVC", "v")

	if err := v.RemoteAllow(testPW, "SVC"); err != nil {
		t.Fatalf("RemoteAllow: %v", err)
	}
	if info, _ := findInfo(mustList(t, v), "SVC"); !info.RemoteAllowed {
		t.Fatal("List shows off after allow")
	}
	if err := v.RemoteDeny("SVC"); err != nil {
		t.Fatalf("RemoteDeny: %v", err)
	}
	if info, _ := findInfo(mustList(t, v), "SVC"); info.RemoteAllowed {
		t.Fatal("List shows on after deny")
	}
}

func TestAC08_ChangePassword_OldRejectedNewWorks(t *testing.T) {
	const newPW = "battery-staple-2"
	v, _ := newVault(t)
	mustSet(t, v, "K", "value-k")

	if err := v.ChangePassword(testPW, newPW); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if _, err := v.Get(testPW, "K"); !errors.Is(err, vault.ErrWrongPassword) {
		t.Fatalf("Get with old password: err = %v, want ErrWrongPassword", err)
	}
	got, err := v.Get(newPW, "K")
	if err != nil || got != "value-k" {
		t.Fatalf("Get with new password = %q, %v", got, err)
	}
}

func TestAC09_Login_StoresEncryptedAccount(t *testing.T) {
	v, dir := newVault(t)

	if err := v.Login(testPW, testServer, testAcct); err != nil {
		t.Fatalf("Login: %v", err)
	}
	s := mustSnapshot(t, v)
	if !s.HasAccount() || s.ServerURL() != testServer {
		t.Fatalf("Snapshot account = %v, %q", s.HasAccount(), s.ServerURL())
	}
	rm := mustUnlock(t, v)
	if rm.AccountKey != testAcct || rm.ServerURL != testServer {
		t.Fatalf("UnlockRemote = %q, %q", rm.AccountKey, rm.ServerURL)
	}
	if bytes.Contains(readFile(t, vaultFile(dir)), []byte(testAcct)) {
		t.Fatal("vault.json contains the account key in plaintext")
	}
}

func TestEC01_InitTwice_FailsFileUnchanged(t *testing.T) {
	v, dir := newVault(t)
	before := readFile(t, vaultFile(dir))

	wantErr(t, v.Init("another-password-9"), vault.ErrAlreadyInitialized)
	if !bytes.Equal(before, readFile(t, vaultFile(dir))) {
		t.Fatal("second Init changed vault.json")
	}
}

func TestEC03_SetDuplicate_KeepsOriginal(t *testing.T) {
	v, _ := newVault(t)
	mustSet(t, v, "DUP", "first")

	wantErr(t, v.Set("DUP", "second"), vault.ErrExists)
	got, err := v.Get(testPW, "DUP")
	if err != nil || got != "first" {
		t.Fatalf("Get = %q, %v; want first", got, err)
	}
}

func TestEC04_InvalidNameOrValue_NotStored(t *testing.T) {
	tests := []struct {
		name, key, value string
		want             error
	}{
		{"empty name", "", "v", vault.ErrInvalidName},
		{"starts with digit", "1KEY", "v", vault.ErrInvalidName},
		{"dash", "MY-KEY", "v", vault.ErrInvalidName},
		{"non ascii", "키", "v", vault.ErrInvalidName},
		{"name 65 chars", "A" + strings.Repeat("b", 64), "v", vault.ErrInvalidName},
		{"empty value", "OK_NAME", "", vault.ErrInvalidValue},
		{"value 8193 bytes", "OK_NAME", strings.Repeat("x", 8193), vault.ErrInvalidValue},
		{"value not utf8", "OK_NAME", "\xff\xfe", vault.ErrInvalidValue},
		{"name 64 chars ok", "A" + strings.Repeat("b", 63), "v", nil},
		{"value 8192 bytes ok", "OK_NAME", strings.Repeat("x", 8192), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, _ := newVault(t)
			err := v.Set(tt.key, tt.value)
			if tt.want == nil {
				if err != nil {
					t.Fatalf("Set: %v", err)
				}
				if _, ok := findInfo(mustList(t, v), tt.key); !ok {
					t.Fatal("valid boundary input was not stored")
				}
				return
			}
			wantErr(t, err, tt.want)
			if l := mustList(t, v); len(l) != 0 {
				t.Fatalf("invalid input stored: %v", l)
			}
		})
	}
}

func TestEC10_ChangePassword_WrongOldKeepsPassword(t *testing.T) {
	const newPW = "battery-staple-2"
	v, _ := newVault(t)
	mustSet(t, v, "K", "value-k")

	wantErr(t, v.ChangePassword("wrong-password-0", newPW), vault.ErrWrongPassword)
	if got, err := v.Get(testPW, "K"); err != nil || got != "value-k" {
		t.Fatalf("Get with old password = %q, %v", got, err)
	}
	if _, err := v.Get(newPW, "K"); !errors.Is(err, vault.ErrWrongPassword) {
		t.Fatalf("Get with new password: err = %v, want ErrWrongPassword", err)
	}
}

func TestEC11_RemoteFlagEditedInFile_NotAllowed(t *testing.T) {
	setFlag := func(t *testing.T, dir, name string) {
		editJSON(t, dir, func(m map[string]any) {
			secretEntry(t, m, name)["remoteAllowed"] = true
		})
	}
	assertNotSendable := func(t *testing.T, v *vault.Vault, name string) {
		t.Helper()
		rm := mustUnlock(t, v)
		if _, ok := rm.Values[name]; ok {
			t.Error("UnlockRemote decrypted a secret whose flag was edited in the file")
		}
		if mustSnapshot(t, v).RemoteAllowedVerified(name, rm.MACKey) {
			t.Error("RemoteAllowedVerified = true for an edited flag")
		}
		if _, err := v.DecryptAllowed(testPW, []string{name}); !errors.Is(err, vault.ErrNotRemoteAllowed) {
			t.Errorf("DecryptAllowed err = %v, want ErrNotRemoteAllowed", err)
		}
	}

	t.Run("flag only set true", func(t *testing.T) {
		v, dir := newVault(t)
		mustSet(t, v, "X", "x-value")
		mustLogin(t, v)
		setFlag(t, dir, "X")
		assertNotSendable(t, v, "X")
	})
	t.Run("deny then flag set true", func(t *testing.T) {
		v, dir := newVault(t)
		mustSet(t, v, "X", "x-value")
		mustAllow(t, v, "X")
		mustLogin(t, v)
		if err := v.RemoteDeny("X"); err != nil {
			t.Fatalf("RemoteDeny: %v", err)
		}
		setFlag(t, dir, "X")
		assertNotSendable(t, v, "X")
	})
	t.Run("flag set true then update clears it", func(t *testing.T) {
		v, dir := newVault(t)
		mustSet(t, v, "X", "x-value")
		setFlag(t, dir, "X")
		cleared, err := v.Update(testPW, "X", "x-new")
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if !cleared {
			t.Fatal("Update did not report allowCleared for an edited flag")
		}
		if info, _ := findInfo(mustList(t, v), "X"); info.RemoteAllowed {
			t.Fatal("List shows remote allow on after Update cleared it")
		}
	})
}

func TestEC12_CorruptFile_ErrorAndNotOverwritten(t *testing.T) {
	tests := []struct {
		name    string
		corrupt func(t *testing.T, dir string)
		op      func(v *vault.Vault) error
		want    error
	}{
		{
			name: "truncated json / List",
			corrupt: func(t *testing.T, dir string) {
				b := readFile(t, vaultFile(dir))
				if err := os.WriteFile(vaultFile(dir), b[:len(b)/2], 0o600); err != nil {
					t.Fatal(err)
				}
			},
			op:   func(v *vault.Vault) error { _, err := v.List(); return err },
			want: vault.ErrCorrupt,
		},
		{
			name: "truncated json / Set",
			corrupt: func(t *testing.T, dir string) {
				b := readFile(t, vaultFile(dir))
				if err := os.WriteFile(vaultFile(dir), b[:len(b)/2], 0o600); err != nil {
					t.Fatal(err)
				}
			},
			op:   func(v *vault.Vault) error { return v.Set("NEW", "v") },
			want: vault.ErrCorrupt,
		},
		{
			name: "version 2 / Set",
			corrupt: func(t *testing.T, dir string) {
				editJSON(t, dir, func(m map[string]any) { m["version"] = 2 })
			},
			op:   func(v *vault.Vault) error { return v.Set("NEW", "v") },
			want: vault.ErrUnsupportedVersion,
		},
		{
			name: "version 2 / List",
			corrupt: func(t *testing.T, dir string) {
				editJSON(t, dir, func(m map[string]any) { m["version"] = 2 })
			},
			op:   func(v *vault.Vault) error { _, err := v.List(); return err },
			want: vault.ErrUnsupportedVersion,
		},
		{
			name: "scrypt work factor too large / Get",
			corrupt: func(t *testing.T, dir string) {
				editJSON(t, dir, func(m map[string]any) {
					w, _ := m["wrappedIdentity"].(string)
					m["wrappedIdentity"] = raiseScryptWorkFactor(t, w, "30")
				})
			},
			op:   func(v *vault.Vault) error { _, err := v.Get(testPW, "EXISTING"); return err },
			want: vault.ErrCorrupt,
		},
		{
			name: "recipient replaced / Get",
			corrupt: func(t *testing.T, dir string) {
				id, err := age.GenerateX25519Identity()
				if err != nil {
					t.Fatal(err)
				}
				editJSON(t, dir, func(m map[string]any) { m["recipient"] = id.Recipient().String() })
			},
			op:   func(v *vault.Vault) error { _, err := v.Get(testPW, "EXISTING"); return err },
			want: vault.ErrCorrupt,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, dir := newVault(t)
			mustSet(t, v, "EXISTING", "existing-value")
			tt.corrupt(t, dir)
			before := readFile(t, vaultFile(dir))

			wantErr(t, tt.op(v), tt.want)
			if !bytes.Equal(before, readFile(t, vaultFile(dir))) {
				t.Fatal("vault.json was overwritten after a corrupt read")
			}
		})
	}
}

func TestEC12_CiphertextCopiedFromOtherKey_Corrupt(t *testing.T) {
	v, dir := newVault(t)
	mustSet(t, v, "A", "value-a")
	mustSet(t, v, "B", "value-b")
	editJSON(t, dir, func(m map[string]any) {
		secretEntry(t, m, "A")["ciphertext"] = secretEntry(t, m, "B")["ciphertext"]
	})

	got, err := v.Get(testPW, "A")
	wantErr(t, err, vault.ErrCorrupt)
	if got == "value-b" {
		t.Fatal("Get returned the value of another secret")
	}
	wantErr(t, v.RemoteAllow(testPW, "A"), vault.ErrCorrupt)
}

func TestEC17_AccountTampered_UnlockFailsGetWorksLoginRecovers(t *testing.T) {
	tamper := map[string]func(t *testing.T, m map[string]any){
		"ciphertext replaced": func(t *testing.T, m map[string]any) {
			accountEntry(t, m)["ciphertext"] = secretEntry(t, m, "X")["ciphertext"]
		},
		"server url edited": func(t *testing.T, m map[string]any) {
			accountEntry(t, m)["serverURL"] = "https://evil.example.com"
		},
	}
	for name, edit := range tamper {
		t.Run(name, func(t *testing.T) {
			v, dir := newVault(t)
			mustSet(t, v, "X", "x-value")
			mustLogin(t, v)
			editJSON(t, dir, func(m map[string]any) { edit(t, m) })

			rm, err := v.UnlockRemote(testPW)
			if err == nil {
				t.Fatalf("UnlockRemote on a tampered account succeeded: %+v", rm)
			}
			if name == "server url edited" && !errors.Is(err, vault.ErrAccountTampered) {
				t.Fatalf("UnlockRemote err = %v, want ErrAccountTampered", err)
			}
			if got, err := v.Get(testPW, "X"); err != nil || got != "x-value" {
				t.Fatalf("Get with tampered account = %q, %v; want the value", got, err)
			}
			mustLogin(t, v)
			if rm := mustUnlock(t, v); rm.AccountKey != testAcct {
				t.Fatalf("after re-login AccountKey = %q", rm.AccountKey)
			}
		})
	}
}

func TestEC16_Login_RejectsInsecureURL(t *testing.T) {
	v, _ := newVault(t)

	wantErr(t, v.Login(testPW, "http://example.com", testAcct), vault.ErrInvalidServerURL)
	if mustSnapshot(t, v).HasAccount() {
		t.Fatal("rejected Login stored an account")
	}
}

func TestEC16_NormalizeServerURL(t *testing.T) {
	ok := []struct{ in, want string }{
		{"https://moadm.example.com", "https://moadm.example.com"},
		{"HTTPS://Moadm.Example.COM", "https://moadm.example.com"},
		{"https://moadm.example.com.", "https://moadm.example.com"},
		{"https://moadm.example.com:443", "https://moadm.example.com:443"},
		{"https://moadm.example.com:8443", "https://moadm.example.com:8443"},
		{"http://localhost:8080", "http://localhost:8080"},
		{"http://localhost.:8080", "http://localhost:8080"},
		{"http://127.0.0.1:9000", "http://127.0.0.1:9000"},
		{"http://[::1]:8080", "http://[::1]:8080"},
		{"http://[::ffff:127.0.0.1]:8080", "http://[::ffff:127.0.0.1]:8080"},
	}
	for _, tt := range ok {
		t.Run("accept "+tt.in, func(t *testing.T) {
			got, err := vault.NormalizeServerURL(tt.in)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
	t.Run("accept root path", func(t *testing.T) {
		got, err := vault.NormalizeServerURL("https://moadm.example.com/")
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got != "https://moadm.example.com" && got != "https://moadm.example.com/" {
			t.Fatalf("got %q", got)
		}
	})

	bad := []string{
		"http://example.com",
		"http://localhost.evil.com",
		"http://127.0.0.1.evil.com",
		"ftp://moadm.example.com",
		"https://user:pw@moadm.example.com",
		"https://moadm.example.com?x=1",
		"https://moadm.example.com#frag",
		"https://moadm.example.com/x",
		"https:moadm.example.com",
		"https://",
		"https://moadm.example.com:0",
		"https://moadm.example.com:",
		"https://moadm.example.com:70000",
	}
	for _, in := range bad {
		t.Run("reject "+in, func(t *testing.T) {
			_, err := vault.NormalizeServerURL(in)
			wantErr(t, err, vault.ErrInvalidServerURL)
		})
	}
}

func TestEC23_ConcurrentSet_AllChangesKept(t *testing.T) {
	_, dir := newVault(t)
	const n = 8

	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Why: a separate Vault per goroutine gives each its own file lock handle, like separate processes.
			v := vault.Open(vault.Options{Dir: dir, ScryptLogN: testLogN, Now: nowFunc})
			errs[i] = v.Set(fmt.Sprintf("KEY_%d", i), fmt.Sprintf("value-%d", i))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("Set KEY_%d: %v", i, err)
		}
	}

	v := openVault(t, dir)
	list := mustList(t, v)
	if len(list) != n {
		t.Fatalf("List has %d entries, want %d", len(list), n)
	}
	for _, i := range []int{0, n - 1} {
		got, err := v.Get(testPW, fmt.Sprintf("KEY_%d", i))
		if err != nil || got != fmt.Sprintf("value-%d", i) {
			t.Fatalf("Get KEY_%d = %q, %v", i, got, err)
		}
	}
}

func TestEC23_ConcurrentInit_OneWinsFileValid(t *testing.T) {
	dir := t.TempDir()
	pws := []string{"first-password-1", "second-password-2"}
	errs := make([]error, len(pws))

	var wg sync.WaitGroup
	for i, pw := range pws {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = vault.Open(vault.Options{Dir: dir, ScryptLogN: testLogN, Now: nowFunc}).Init(pw)
		}()
	}
	wg.Wait()

	winner := -1
	for i, err := range errs {
		switch {
		case err == nil:
			if winner >= 0 {
				t.Fatal("both Init calls succeeded")
			}
			winner = i
		case !errors.Is(err, vault.ErrAlreadyInitialized):
			t.Fatalf("Init %d: %v", i, err)
		}
	}
	if winner < 0 {
		t.Fatal("no Init succeeded")
	}
	v := openVault(t, dir)
	mustSet(t, v, "AFTER", "after-value")
	if got, err := v.Get(pws[winner], "AFTER"); err != nil || got != "after-value" {
		t.Fatalf("Get with winner password = %q, %v", got, err)
	}
}

func TestEC23_UpdateRacesRemoteDeny_BothKept(t *testing.T) {
	v, dir := newVault(t)
	mustSet(t, v, "RACE", "old")
	mustAllow(t, v, "RACE")
	mustLogin(t, v)

	start := make(chan struct{})
	var wg sync.WaitGroup
	var updErr, denyErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, updErr = vault.Open(vault.Options{Dir: dir, ScryptLogN: testLogN, Now: nowFunc}).Update(testPW, "RACE", "new")
	}()
	go func() {
		defer wg.Done()
		<-start
		denyErr = vault.Open(vault.Options{Dir: dir, ScryptLogN: testLogN, Now: nowFunc}).RemoteDeny("RACE")
	}()
	close(start)
	wg.Wait()
	if updErr != nil || denyErr != nil {
		t.Fatalf("Update err = %v, RemoteDeny err = %v", updErr, denyErr)
	}

	if got, err := v.Get(testPW, "RACE"); err != nil || got != "new" {
		t.Fatalf("Get = %q, %v; want new", got, err)
	}
	if info, _ := findInfo(mustList(t, v), "RACE"); info.RemoteAllowed {
		t.Fatal("remote allow is on after a concurrent deny")
	}
	if _, ok := mustUnlock(t, v).Values["RACE"]; ok {
		t.Fatal("denied secret is still sendable")
	}
}
