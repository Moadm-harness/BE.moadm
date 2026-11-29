package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
)

func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	return path
}

func TestQR03_ReadEnvFile_Formats(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    map[string]string
	}{
		{"bom_is_removed", "\xef\xbb\xbfFIRST=one\nSECOND=two\n", map[string]string{"FIRST": "one", "SECOND": "two"}},
		{"crlf_line_endings", "A=1\r\nB=2\r\n", map[string]string{"A": "1", "B": "2"}},
		{"bom_and_crlf_together", "\xef\xbb\xbfA=1\r\nB=2", map[string]string{"A": "1", "B": "2"}},
		{"double_quotes", `A="hello world"` + "\n", map[string]string{"A": "hello world"}},
		{"single_quotes", "A='hello world'\n", map[string]string{"A": "hello world"}},
		{"mismatched_quotes_are_kept", `A="open` + "\n", map[string]string{"A": `"open`}},
		{"comment_and_blank_lines", "# comment\n\n  # indented comment\nA=1\n", map[string]string{"A": "1"}},
		{"hash_inside_value_is_kept", "A=abc#def\n", map[string]string{"A": "abc#def"}},
		{"equals_inside_value_is_kept", "A=x=y\n", map[string]string{"A": "x=y"}},
		{"spaces_around_key_and_value", "  A  =  value  \n", map[string]string{"A": "value"}},
		{"empty_value", "A=\n", map[string]string{"A": ""}},
		{"later_line_wins", "A=1\nA=2\n", map[string]string{"A": "2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := app.ReadEnvFile(writeEnvFile(t, tc.content))
			if err != nil {
				t.Fatalf("ReadEnvFile: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("%s = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestQR03_ReadEnvFile_MissingFileIsEmpty(t *testing.T) {
	got, err := app.ReadEnvFile(filepath.Join(t.TempDir(), "absent.env"))
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("ReadEnvFile(missing) = %v, %v, want an empty map and no error", got, err)
	}
}

func TestQR03_ReadEnvFile_BadLineErrorHidesValue(t *testing.T) {
	const secret = "super-secret-value-12345"
	cases := map[string]string{
		"no_equals_sign": "OK=1\n" + secret + "\n",
		"empty_key":      "OK=1\n=" + secret + "\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := app.ReadEnvFile(writeEnvFile(t, content))
			if err == nil {
				t.Fatal("ReadEnvFile accepted a line that is not KEY=VALUE")
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error %q contains the line's value", err)
			}
			if !strings.Contains(err.Error(), "line 2") {
				t.Errorf("error %q does not name line 2", err)
			}
		})
	}
}

func TestQR03_EnvLookup_ProcessEnvironmentWinsOverFile(t *testing.T) {
	t.Setenv("MOADM_TEST_BOTH", "from-process")
	t.Setenv("MOADM_TEST_EMPTY_PROCESS", "")
	file := map[string]string{
		"MOADM_TEST_BOTH":          "from-file",
		"MOADM_TEST_FILE_ONLY":     "only-file",
		"MOADM_TEST_EMPTY_PROCESS": "from-file",
	}
	lookup := app.EnvLookup(file)

	cases := []struct {
		key, want string
		ok        bool
	}{
		{"MOADM_TEST_BOTH", "from-process", true},
		{"MOADM_TEST_FILE_ONLY", "only-file", true},
		{"MOADM_TEST_EMPTY_PROCESS", "", true},
		{"MOADM_TEST_NOWHERE", "", false},
	}
	for _, tc := range cases {
		got, ok := lookup(tc.key)
		if got != tc.want || ok != tc.ok {
			t.Errorf("lookup(%s) = %q, %v, want %q, %v", tc.key, got, ok, tc.want, tc.ok)
		}
	}
}

func TestQR03_PlainHTTPOutsideLocalhost(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"http://localhost:8080", false},
		{"http://localhost", false},
		{"http://127.0.0.1:8080", false},
		{"http://[::1]:8080", false},
		{"https://kit.example.com", false},
		{"https://localhost", false},
		{"http://kit.example.com", true},
		{"http://192.168.0.5:8080", true},
		{"http://10.0.0.1", true},
		{"://not a url", false},
		{"", false},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			if got := (app.Config{PublicBaseURL: tc.url}).PlainHTTPOutsideLocalhost(); got != tc.want {
				t.Errorf("PlainHTTPOutsideLocalhost(%q) = %v, want %v", tc.url, got, tc.want)
			}
		})
	}
}
