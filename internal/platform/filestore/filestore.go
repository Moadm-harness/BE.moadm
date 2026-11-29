package filestore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
)

const (
	tmpDir   = "tmp"
	dirPerm  = 0o750
	filePerm = 0o600
)

var errNotStaged = errors.New("staged file was already committed or discarded")

// Store keeps preset files in one folder. Staged files live in tmp/ until Commit renames them.
type Store struct {
	dir string
}

// Open creates dir when it is missing and empties its tmp/ folder.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("create storage folder: %w", err)
	}
	s := &Store{dir: dir}
	err := s.withRoot(func(root *os.Root) error {
		if err := root.RemoveAll(tmpDir); err != nil {
			return fmt.Errorf("empty storage tmp folder: %w", err)
		}
		if err := root.Mkdir(tmpDir, dirPerm); err != nil {
			return fmt.Errorf("create storage tmp folder: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

// Stage copies r into tmp/ and hashes it. More than maxBytes gives preset.ErrFileTooLarge and leaves no file.
func (s *Store) Stage(ctx context.Context, r io.Reader, maxBytes int64) (preset.StagedFile, error) {
	name, err := tempName()
	if err != nil {
		return nil, err
	}
	f := &stagedFile{store: s, path: tmpDir + "/" + name}
	err = s.withRoot(func(root *os.Root) error {
		file, err := root.OpenFile(f.path, os.O_RDWR|os.O_CREATE|os.O_EXCL, filePerm)
		f.file = file
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("create staged file: %w", err)
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f.file, sum), io.LimitReader(contextReader{ctx: ctx, r: r}, maxBytes+1))
	if err != nil {
		f.Discard()
		return nil, fmt.Errorf("stage file: %w", err)
	}
	if n > maxBytes {
		f.Discard()
		return nil, preset.ErrFileTooLarge
	}
	if err := f.file.Sync(); err != nil {
		f.Discard()
		return nil, fmt.Errorf("sync staged file: %w", err)
	}
	f.size, f.sha256 = n, hex.EncodeToString(sum.Sum(nil))
	return f, nil
}

// Open opens a committed file for reading.
func (s *Store) Open(name string) (io.ReadSeekCloser, time.Time, error) {
	if !plainName(name) {
		return nil, time.Time{}, fmt.Errorf("open stored file: bad name %q", name)
	}
	var file *os.File
	err := s.withRoot(func(root *os.Root) error {
		var err error
		file, err = root.Open(name)
		return err
	})
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("open stored file: %w", err)
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, time.Time{}, fmt.Errorf("open stored file %s: not a regular file (%w)", name, err)
	}
	return file, info.ModTime(), nil
}

// Why: a Root kept open holds a folder handle, and on Windows that blocks deleting the folder.
func (s *Store) withRoot(fn func(*os.Root) error) error {
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return fmt.Errorf("open storage folder: %w", err)
	}
	defer func() { _ = root.Close() }()
	return fn(root)
}

type stagedFile struct {
	store  *Store
	path   string
	file   *os.File
	size   int64
	sha256 string
}

func (f *stagedFile) Size() int64 { return f.size }

func (f *stagedFile) SHA256() string { return f.sha256 }

func (f *stagedFile) ReaderAt() io.ReaderAt { return f.file }

// Why: Windows cannot rename an open file, so the file is closed before the rename.
func (f *stagedFile) Commit(name string) error {
	if f.file == nil || f.path == "" {
		return errNotStaged
	}
	if !plainName(name) {
		return fmt.Errorf("commit staged file: bad name %q", name)
	}
	if err := f.file.Close(); err != nil {
		f.file = nil
		return fmt.Errorf("close staged file: %w", err)
	}
	f.file = nil
	err := f.store.withRoot(func(root *os.Root) error { return root.Rename(f.path, name) })
	if err != nil {
		return fmt.Errorf("commit staged file: %w", err)
	}
	f.path = name
	return nil
}

// Discard removes the file, staged or committed. It is safe to call more than once.
func (f *stagedFile) Discard() {
	if f.file != nil {
		_ = f.file.Close()
		f.file = nil
	}
	if f.path == "" {
		return
	}
	path := f.path
	f.path = ""
	_ = f.store.withRoot(func(root *os.Root) error { return root.Remove(path) })
}

func plainName(name string) bool {
	return name != "" && name != tmpDir && name != "." && name != ".." && !strings.ContainsAny(name, `/\:`)
}

func tempName() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("staged file name: %w", err)
	}
	return hex.EncodeToString(b[:]) + ".part", nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
