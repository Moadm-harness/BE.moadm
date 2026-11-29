package account_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
)

func TestEC03_NewEmail_RejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"empty":           "",
		"no_at":           "user.example.com",
		"display_name":    "Name <a@b.c>",
		"over_254_bytes":  strings.Repeat("a", 64) + "@" + strings.Repeat("b", 186) + ".com",
		"non_ascii_local": "사용자@example.com",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := account.NewEmail(raw); !errors.Is(err, account.ErrInvalidEmail) {
				t.Errorf("NewEmail(%q) error = %v, want ErrInvalidEmail", raw, err)
			}
		})
	}
}

func TestEC04_NewPassword_LengthBounds(t *testing.T) {
	rejected := map[string]string{
		"empty":    "",
		"7_bytes":  strings.Repeat("p", 7),
		"73_bytes": strings.Repeat("p", 73),
	}
	for name, raw := range rejected {
		t.Run(name, func(t *testing.T) {
			if _, err := account.NewPassword(raw); !errors.Is(err, account.ErrInvalidPassword) {
				t.Errorf("NewPassword(%d bytes) error = %v, want ErrInvalidPassword", len(raw), err)
			}
		})
	}
	for _, n := range []int{8, 72} {
		raw := strings.Repeat("p", n)
		if _, err := account.NewPassword(raw); err != nil {
			t.Errorf("NewPassword(%d bytes) error = %v, want nil", n, err)
		}
	}
}
