package kit_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
)

func TestEC17_NewName_Rules(t *testing.T) {
	fifty := strings.Repeat("가", 50)
	t.Run("50_runes_trimmed", func(t *testing.T) {
		n, err := kit.NewName("  " + fifty + "  ")
		if err != nil {
			t.Fatalf("NewName(50 runes) error = %v, want nil", err)
		}
		if n.String() != fifty {
			t.Errorf("NewName(50 runes).String() = %q, want the trimmed value", n.String())
		}
	})
	rejected := map[string]string{
		"empty":        "",
		"spaces_only":  "   ",
		"51_runes":     strings.Repeat("가", 51),
		"control_char": "my\u0007kit",
		"newline":      "my\nkit",
	}
	for name, raw := range rejected {
		t.Run(name, func(t *testing.T) {
			if _, err := kit.NewName(raw); !errors.Is(err, kit.ErrInvalidKitName) {
				t.Errorf("NewName(%q) error = %v, want ErrInvalidKitName", raw, err)
			}
		})
	}
}
