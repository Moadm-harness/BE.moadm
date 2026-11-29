package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

const (
	fileVersion    = 1
	vaultFileName  = "vault.json"
	lockFileName   = "vault.lock"
	tempFilePrefix = "vault.json.tmp-"
	lockTimeout    = 5 * time.Second
	lockRetry      = 20 * time.Millisecond
	renameAttempts = 5
	renameBackoff  = 50 * time.Millisecond
	dirPerm        = 0o700
)

type fileData struct {
	Version         int                     `json:"version"`
	Recipient       string                  `json:"recipient"`
	WrappedIdentity string                  `json:"wrappedIdentity"`
	Secrets         map[string]*secretEntry `json:"secrets"`
	Account         *accountEntry           `json:"account,omitempty"`
}

type secretEntry struct {
	Ciphertext    string    `json:"ciphertext"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	RemoteAllowed bool      `json:"remoteAllowed"`
	RemoteMAC     string    `json:"remoteMac,omitempty"`
}

type accountEntry struct {
	Ciphertext string `json:"ciphertext"`
	ServerURL  string `json:"serverURL"`
	MAC        string `json:"mac"`
}

func (v *Vault) filePath() string { return filepath.Join(v.dir, vaultFileName) }

func (v *Vault) lockPath() string { return filepath.Join(v.dir, lockFileName) }

func parseFile(b []byte) (*fileData, error) {
	var probe struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return nil, fmt.Errorf("저장 파일 해석 실패: %w", ErrCorrupt)
	}
	if probe.Version == nil {
		return nil, fmt.Errorf("저장 파일에 version이 없음: %w", ErrCorrupt)
	}
	if *probe.Version != fileVersion {
		return nil, ErrUnsupportedVersion
	}
	var f fileData
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("저장 파일 해석 실패: %w", ErrCorrupt)
	}
	if f.Recipient == "" || f.WrappedIdentity == "" {
		return nil, fmt.Errorf("저장 파일의 필수 항목 없음: %w", ErrCorrupt)
	}
	if f.Secrets == nil {
		f.Secrets = map[string]*secretEntry{}
	}
	for name, e := range f.Secrets {
		if e == nil || e.Ciphertext == "" || !validStoredName(name) {
			return nil, fmt.Errorf("저장 파일의 비밀값 항목 손상: %w", ErrCorrupt)
		}
	}
	return &f, nil
}

func validStoredName(name string) bool { return checkName(name) == nil }

func (v *Vault) readFile() (*fileData, error) {
	if _, err := os.Stat(v.dir); errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotInitialized
	}
	lock, err := v.lock(true)
	if err != nil {
		return nil, err
	}
	defer unlock(lock)
	return v.loadLocked()
}

func (v *Vault) loadLocked() (*fileData, error) {
	b, err := os.ReadFile(v.filePath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotInitialized
	}
	if err != nil {
		return nil, fmt.Errorf("저장 파일 읽기 실패: %w", err)
	}
	return parseFile(b)
}

// Why: change runs on the state reread under the lock, so two processes never drop each other's fields.
func (v *Vault) update(change func(f *fileData) error) error {
	if _, err := os.Stat(v.dir); errors.Is(err, fs.ErrNotExist) {
		return ErrNotInitialized
	}
	lock, err := v.lock(false)
	if err != nil {
		return err
	}
	defer unlock(lock)
	f, err := v.loadLocked()
	if err != nil {
		return err
	}
	if err := change(f); err != nil {
		return err
	}
	return v.writeLocked(f)
}

func (v *Vault) create(f *fileData) error {
	if err := os.MkdirAll(v.dir, dirPerm); err != nil {
		return fmt.Errorf("저장 폴더 만들기 실패: %w", err)
	}
	lock, err := v.lock(false)
	if err != nil {
		return err
	}
	defer unlock(lock)
	if _, err := os.Lstat(v.filePath()); err == nil {
		return ErrAlreadyInitialized
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("저장 파일 확인 실패: %w", err)
	}
	return v.writeLocked(f)
}

func (v *Vault) lock(shared bool) (*flock.Flock, error) {
	l := flock.New(v.lockPath())
	ctx, cancel := context.WithTimeout(context.Background(), lockTimeout)
	defer cancel()
	var ok bool
	var err error
	if shared {
		ok, err = l.TryRLockContext(ctx, lockRetry)
	} else {
		ok, err = l.TryLockContext(ctx, lockRetry)
	}
	if errors.Is(err, context.DeadlineExceeded) || (err == nil && !ok) {
		return nil, ErrBusy
	}
	if err != nil {
		return nil, fmt.Errorf("저장 파일 잠금 실패: %w", err)
	}
	return l, nil
}

func unlock(l *flock.Flock) { _ = l.Unlock() }

func (v *Vault) writeLocked(f *fileData) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("저장 파일 만들기 실패: %w", err)
	}
	b = append(b, '\n')
	v.removeStaleTemps()

	tmp, err := os.CreateTemp(v.dir, tempFilePrefix+"*")
	if err != nil {
		return fmt.Errorf("임시 파일 만들기 실패: %w", err)
	}
	tmpName := tmp.Name()
	if err := writeAndSync(tmp, b); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := renameWithRetry(tmpName, v.filePath()); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("저장 파일 바꾸기 실패: %w", err)
	}
	return nil
}

func writeAndSync(tmp *os.File, b []byte) error {
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("임시 파일 쓰기 실패: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("임시 파일 동기화 실패: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("임시 파일 닫기 실패: %w", err)
	}
	return nil
}

// Why: on Windows a virus scanner or indexer may hold the target for a moment and make the rename fail.
func renameWithRetry(from, to string) error {
	var err error
	for i := range renameAttempts {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(time.Duration(i+1) * renameBackoff)
	}
	return err
}

func (v *Vault) removeStaleTemps() {
	matches, err := filepath.Glob(filepath.Join(v.dir, tempFilePrefix+"*"))
	if err != nil {
		return
	}
	for _, m := range matches {
		_ = os.Remove(m)
	}
}
