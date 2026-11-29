package token_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
	"testing/iotest"

	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

func TestQR03_NewUUID_VersionFourFormat(t *testing.T) {
	id, err := token.NewUUID(rand.Reader)
	if err != nil {
		t.Fatalf("NewUUID: %v", err)
	}
	if !token.IsUUID(id) {
		t.Fatalf("NewUUID = %q, not canonical", id)
	}
	if id[14] != '4' {
		t.Errorf("version nibble = %q, want 4 in %q", id[14], id)
	}
	if v := id[19]; v != '8' && v != '9' && v != 'a' && v != 'b' {
		t.Errorf("variant nibble = %q, want 8, 9, a or b in %q", v, id)
	}
	if fixed, _ := token.NewUUID(bytes.NewReader(make([]byte, 16))); fixed != "00000000-0000-4000-8000-000000000000" {
		t.Errorf("NewUUID(zero bytes) = %q, want the version and variant bits set", fixed)
	}
	if _, err := token.NewUUID(iotest.ErrReader(errors.New("no entropy"))); err == nil {
		t.Error("NewUUID ignored a failing reader")
	}
}

func TestQR03_IsUUID(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5b", true},
		{"8B4F1C2E-3D5A-4E6F-9A7B-0C1D2E3F4A5B", true},
		{"", false},
		{"8b4f1c2e3d5a4e6f9a7b0c1d2e3f4a5b", false},
		{"8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5", false},
		{"8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5bb", false},
		{"8b4f1c2e_3d5a-4e6f-9a7b-0c1d2e3f4a5b", false},
		{"8b4f1c2e-3d5a-4e6f-9a7b-0c1d2e3f4a5g", false},
		{"not-a-uuid", false},
	}
	for _, tc := range cases {
		if got := token.IsUUID(tc.in); got != tc.want {
			t.Errorf("IsUUID(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
