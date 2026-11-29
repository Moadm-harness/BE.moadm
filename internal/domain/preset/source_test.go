package preset_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
)

func TestNewRepoSource_Accepted(t *testing.T) {
	cases := []struct {
		url, ref           string
		owner, repo, wantR string
	}{
		{"https://github.com/octo/harness", "", "octo", "harness", ""},
		{"https://github.com/octo/harness/", "", "octo", "harness", ""},
		{"https://github.com/octo/harness.git", "", "octo", "harness", ""},
		{"  https://github.com/Octo-Org/my_repo.v2  ", " main ", "Octo-Org", "my_repo.v2", "main"},
		{"https://github.com/octo/harness", "feature/zip-v1.2", "octo", "harness", "feature/zip-v1.2"},
		{"https://github.com/octo/harness", strings.Repeat("r", 200), "octo", "harness", strings.Repeat("r", 200)},
	}
	for _, tc := range cases {
		t.Run(tc.url+"@"+tc.ref, func(t *testing.T) {
			src, err := preset.NewRepoSource(tc.url, tc.ref)
			if err != nil {
				t.Fatalf("NewRepoSource error = %v", err)
			}
			if src.Owner != tc.owner || src.Repo != tc.repo || src.Ref != tc.wantR {
				t.Errorf("source = %+v, want %s/%s@%s", src, tc.owner, tc.repo, tc.wantR)
			}
			if want := "https://github.com/" + tc.owner + "/" + tc.repo; src.URL() != want {
				t.Errorf("URL() = %q, want %q", src.URL(), want)
			}
		})
	}
}

func TestNewRepoSource_Rejected(t *testing.T) {
	urls := []string{
		"http://github.com/octo/harness",
		"https://gitlab.com/octo/harness",
		"https://github.com.evil.example/octo/harness",
		"https://user@github.com/octo/harness",
		"https://github.com/octo",
		"https://github.com/octo/harness/tree/main",
		"https://github.com/../harness",
		"https://github.com/octo/..",
		"https://github.com/./harness",
		"https://127.0.0.1/octo/harness",
		"https://github.com/octo/harness?x=1",
		"https://github.com/octo/harness#readme",
		"https://github.com:8443/octo/harness",
		"https://github.com/octo/har ness",
		"https://github.com/octo/har\nness",
		"",
	}
	for _, u := range urls {
		t.Run(u, func(t *testing.T) {
			if _, err := preset.NewRepoSource(u, ""); !errors.Is(err, preset.ErrInvalidRepository) {
				t.Errorf("NewRepoSource(%q) error = %v, want ErrInvalidRepository", u, err)
			}
		})
	}
	refs := []string{"../../etc", "a..b", "main;rm", "main?x", "main#x", "with space", "탭", strings.Repeat("r", 201), "%2e%2e"}
	for _, ref := range refs {
		t.Run("ref "+ref, func(t *testing.T) {
			if _, err := preset.NewRepoSource("https://github.com/octo/harness", ref); !errors.Is(err, preset.ErrInvalidRepository) {
				t.Errorf("NewRepoSource(ref %q) error = %v, want ErrInvalidRepository", ref, err)
			}
		})
	}
}

func TestRepoSource_ValidateRejectsHandBuiltValues(t *testing.T) {
	bad := []preset.RepoSource{
		{Owner: "", Repo: "harness"},
		{Owner: "octo", Repo: "a/b"},
		{Owner: "..", Repo: "harness"},
		{Owner: "octo", Repo: "harness", Ref: "../x"},
		{Owner: "octo@evil", Repo: "harness"},
	}
	for _, src := range bad {
		if err := src.Validate(); !errors.Is(err, preset.ErrInvalidRepository) {
			t.Errorf("Validate(%+v) error = %v, want ErrInvalidRepository", src, err)
		}
	}
}

func TestParseSourceType(t *testing.T) {
	for _, ok := range []string{"zip", "git"} {
		if got, err := preset.ParseSourceType(ok); err != nil || string(got) != ok {
			t.Errorf("ParseSourceType(%q) = %q, %v", ok, got, err)
		}
	}
	for _, bad := range []string{"ai_kit", "ZIP", "", "tar"} {
		if _, err := preset.ParseSourceType(bad); !errors.Is(err, preset.ErrUnsupportedSourceType) {
			t.Errorf("ParseSourceType(%q) error = %v, want ErrUnsupportedSourceType", bad, err)
		}
	}
}
