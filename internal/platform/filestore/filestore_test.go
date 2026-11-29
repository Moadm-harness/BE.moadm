package filestore_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/platform/filestore"
)

func openStore(t *testing.T) (*filestore.Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "files")
	s, err := filestore.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s, dir
}

func regularFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return out
}

func TestStage_ExactlyAtLimit(t *testing.T) {
	s, dir := openStore(t)
	data := bytes.Repeat([]byte("z"), 1024)
	f, err := s.Stage(context.Background(), bytes.NewReader(data), 1024)
	if err != nil {
		t.Fatalf("Stage(limit bytes) error = %v", err)
	}
	defer f.Discard()
	sum := sha256.Sum256(data)
	if f.Size() != 1024 || f.SHA256() != hex.EncodeToString(sum[:]) {
		t.Errorf("staged size=%d sha=%s, want 1024 and the content hash", f.Size(), f.SHA256())
	}
	got := make([]byte, 4)
	if _, err := f.ReaderAt().ReadAt(got, 1020); err != nil || string(got) != "zzzz" {
		t.Errorf("ReadAt = %q, %v", got, err)
	}
	if files := regularFiles(t, dir); len(files) != 1 || !strings.HasPrefix(files[0], "tmp/") {
		t.Errorf("files = %v, want one file under tmp/", files)
	}
}

func TestStage_OverLimit(t *testing.T) {
	s, dir := openStore(t)
	_, err := s.Stage(context.Background(), bytes.NewReader(make([]byte, 1025)), 1024)
	if !errors.Is(err, preset.ErrFileTooLarge) {
		t.Fatalf("Stage(limit+1 bytes) error = %v, want ErrFileTooLarge", err)
	}
	if files := regularFiles(t, dir); len(files) != 0 {
		t.Errorf("files = %v after the rejected stage, want none", files)
	}
}

type failingReader struct{ after int }

func (r *failingReader) Read(p []byte) (int, error) {
	if r.after <= 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := min(len(p), r.after)
	r.after -= n
	return n, nil
}

func TestStage_ReadErrorLeavesNoFile(t *testing.T) {
	s, dir := openStore(t)
	_, err := s.Stage(context.Background(), &failingReader{after: 100}, 1024)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("Stage error = %v, want the read error", err)
	}
	if files := regularFiles(t, dir); len(files) != 0 {
		t.Errorf("files = %v after a read error, want none", files)
	}
}

func TestStage_CanceledContext(t *testing.T) {
	s, dir := openStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := s.Stage(ctx, strings.NewReader("data"), 1024)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Stage error = %v, want context.Canceled", err)
	}
	if files := regularFiles(t, dir); len(files) != 0 {
		t.Errorf("files = %v after cancel, want none", files)
	}
}

func TestDiscard_RemovesStagedFile(t *testing.T) {
	s, dir := openStore(t)
	f, err := s.Stage(context.Background(), strings.NewReader("data"), 1024)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	f.Discard()
	f.Discard()
	if files := regularFiles(t, dir); len(files) != 0 {
		t.Errorf("files = %v after Discard, want none", files)
	}
}

func TestCommit_ThenOpen(t *testing.T) {
	s, dir := openStore(t)
	f, err := s.Stage(context.Background(), strings.NewReader("zip bytes"), 1024)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if err := f.Commit("v1.zip"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if err := f.Commit("v2.zip"); err == nil {
		t.Errorf("second Commit succeeded, want an error")
	}
	if files := regularFiles(t, dir); len(files) != 1 || files[0] != "v1.zip" {
		t.Errorf("files = %v, want only v1.zip", files)
	}
	rc, mod, err := s.Open("v1.zip")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	body, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(body) != "zip bytes" || mod.IsZero() {
		t.Errorf("Open = %q mod=%v", body, mod)
	}
}

func TestDiscard_AfterCommitRemovesFinalFile(t *testing.T) {
	s, dir := openStore(t)
	f, err := s.Stage(context.Background(), strings.NewReader("zip bytes"), 1024)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if err := f.Commit("v1.zip"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	f.Discard()
	if files := regularFiles(t, dir); len(files) != 0 {
		t.Errorf("files = %v after Discard of a committed file, want none", files)
	}
}

func TestCommit_RejectsPathNames(t *testing.T) {
	s, _ := openStore(t)
	for _, name := range []string{"", "tmp", "../x.zip", "sub/x.zip", `sub\x.zip`, "C:x.zip", ".."} {
		f, err := s.Stage(context.Background(), strings.NewReader("x"), 10)
		if err != nil {
			t.Fatalf("Stage: %v", err)
		}
		if err := f.Commit(name); err == nil {
			t.Errorf("Commit(%q) succeeded, want an error", name)
		}
		f.Discard()
	}
}

func TestOpen_Missing(t *testing.T) {
	s, _ := openStore(t)
	for _, name := range []string{"missing.zip", "../outside.zip", "tmp"} {
		if _, _, err := s.Open(name); err == nil {
			t.Errorf("Open(%q) succeeded, want an error", name)
		}
	}
}

func TestOpen_EmptiesTmpOnStart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files")
	if err := os.MkdirAll(filepath.Join(dir, "tmp"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tmp", "left.part"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kept.zip"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := filestore.Open(dir); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if files := regularFiles(t, dir); len(files) != 1 || files[0] != "kept.zip" {
		t.Errorf("files = %v, want only kept.zip", files)
	}
}
