package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

// dbContains reports whether any column of any row in table holds s.
func (e *env) dbContains(t *testing.T, table, s string) bool {
	t.Helper()
	rows, err := e.db.Query("SELECT * FROM " + table)
	if err != nil {
		t.Fatalf("query %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan: %v", err)
		}
		for _, v := range vals {
			var text string
			switch x := v.(type) {
			case []byte:
				text = string(x)
			case nil:
				continue
			default:
				text = fmt.Sprint(x)
			}
			if strings.Contains(text, s) {
				return true
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return false
}

func TestRegisterCredential_AC05(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")

	r := e.request(t, http.MethodPost, "/cloud-credentials", credentialBody("prod", testAccessKey), s.access)

	if r.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201; %s", r.status, r)
	}
	var b struct {
		ID        string `json:"id"`
		Provider  string `json:"provider"`
		Alias     string `json:"alias"`
		MaskedKey string `json:"access_key_id_masked"`
		AccountID string `json:"account_id"`
		CreatedAt string `json:"created_at"`
	}
	r.decode(t, &b)
	if b.ID == "" || b.Provider != "aws" || b.Alias != "prod" || b.AccountID != testAccountID {
		t.Errorf("response = %+v, want id, provider aws, alias prod, account_id %s", b, testAccountID)
	}
	if !strings.HasSuffix(b.MaskedKey, testAccessKey[len(testAccessKey)-4:]) || strings.Contains(b.MaskedKey, testAccessKey[:len(testAccessKey)-4]) {
		t.Errorf("access_key_id_masked = %q, want only the last 4 characters shown", b.MaskedKey)
	}
	if _, err := time.Parse(time.RFC3339, b.CreatedAt); err != nil {
		t.Errorf("created_at = %q, want RFC 3339: %v", b.CreatedAt, err)
	}
	if n := e.count(t, "cloud_credentials"); n != 1 {
		t.Fatalf("cloud_credentials = %d, want 1", n)
	}
	if e.dbContains(t, "cloud_credentials", testSecret) {
		t.Fatal("cloud_credentials stores the secret access key in plain text")
	}
}

func TestListCredentials_AC06(t *testing.T) {
	e := newEnv(t)
	a := e.login(t, "a@example.com")
	b := e.login(t, "b@example.com")
	e.addCredential(t, a.access, "alpha")
	e.addCredential(t, b.access, "beta")

	r, items := e.listCredentials(t, a.access)

	if len(items) != 1 || items[0]["alias"] != "alpha" {
		t.Fatalf("items = %v, want only alias alpha", items)
	}
	if strings.Contains(string(r.body), testSecret) {
		t.Fatalf("list response contains the secret: %s", r)
	}
}

func TestDeleteCredential_AC07(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	id, _ := e.addCredential(t, s.access, "prod")["id"].(string)
	cs := e.connectMCP(t, e.mcpLogin(t, s).access)

	r := e.request(t, http.MethodDelete, "/cloud-credentials/"+id, nil, s.access)

	if r.status != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; %s", r.status, r)
	}
	if _, items := e.listCredentials(t, s.access); len(items) != 0 {
		t.Fatalf("items after delete = %v, want none", items)
	}
	expectToolError(t, callTool(t, cs, "aws_list_ec2_instances", toolArgs("prod")), "CREDENTIAL_NOT_FOUND")
}

func TestCredentialsWithoutJWT_EC06(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		name, method, path, bearer string
		body                       any
	}{
		{"목록 토큰 없음", http.MethodGet, "/cloud-credentials", "", nil},
		{"등록 토큰 없음", http.MethodPost, "/cloud-credentials", "", credentialBody("prod", testAccessKey)},
		{"삭제 토큰 없음", http.MethodDelete, "/cloud-credentials/some-id", "", nil},
		{"목록 잘못된 JWT", http.MethodGet, "/cloud-credentials", "not-a-jwt", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, e.request(t, tc.method, tc.path, tc.body, tc.bearer), http.StatusUnauthorized, "UNAUTHORIZED")
		})
	}
}

func TestRegisterCredential_EC07(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	e.addCredential(t, s.access, "prod")
	validations := e.aws.validations()

	r := e.request(t, http.MethodPost, "/cloud-credentials", credentialBody("prod", "AKIAZZZZZZZZZZZZ9999"), s.access)

	expectError(t, r, http.StatusConflict, "ALIAS_CONFLICT")
	if d := e.aws.validations() - validations; d != 0 {
		t.Errorf("ValidateCredential calls = %d, want 0 (the alias is checked before the provider)", d)
	}
	_, items := e.listCredentials(t, s.access)
	if len(items) != 1 {
		t.Fatalf("items = %v, want the original key only", items)
	}
	if masked, _ := items[0]["access_key_id_masked"].(string); !strings.HasSuffix(masked, "MPLE") {
		t.Fatalf("access_key_id_masked = %q, want the original key (ends with MPLE)", masked)
	}
}

func TestRegisterCredential_EC08(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	e.aws.setValidateErr(&cloud.Error{Code: cloud.CodeAuthFailed, Message: "The security token included in the request is invalid."})

	r := e.request(t, http.MethodPost, "/cloud-credentials", credentialBody("prod", testAccessKey), s.access)

	expectError(t, r, http.StatusBadRequest, "CREDENTIAL_INVALID")
	if n := e.count(t, "cloud_credentials"); n != 0 {
		t.Fatalf("cloud_credentials = %d, want 0", n)
	}
}

func TestRegisterCredential_EC09(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	body := credentialBody("prod", testAccessKey)
	body["provider"] = "gcp"

	expectError(t, e.request(t, http.MethodPost, "/cloud-credentials", body, s.access), http.StatusBadRequest, "UNSUPPORTED_PROVIDER")
}

func TestDeleteCredential_EC10(t *testing.T) {
	e := newEnv(t)
	owner := e.login(t, "owner@example.com")
	other := e.login(t, "other@example.com")
	id, _ := e.addCredential(t, owner.access, "prod")["id"].(string)

	expectError(t, e.request(t, http.MethodDelete, "/cloud-credentials/"+id, nil, other.access), http.StatusNotFound, "NOT_FOUND")

	if _, items := e.listCredentials(t, owner.access); len(items) != 1 {
		t.Fatalf("owner items = %v, want the key to remain", items)
	}
}

func TestCredentialSecretNotExposed_AC05_AC06(t *testing.T) {
	logs := captureLogs(t)
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	registered := e.request(t, http.MethodPost, "/cloud-credentials", credentialBody("prod", testAccessKey), s.access)
	listed, _ := e.listCredentials(t, s.access)
	cs := e.connectMCP(t, e.mcpLogin(t, s).access)
	ok := callTool(t, cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2))
	e.aws.setCallErr(&cloud.Error{Code: cloud.CodeAccessDenied, Message: "You are not authorized to perform this operation."})
	failed := callTool(t, cs, "aws_list_ec2_instances", toolArgs("prod"))
	captured := logs()

	t.Run("AC-05 등록 응답과 로그에 평문 없음", func(t *testing.T) {
		if registered.status != http.StatusCreated {
			t.Fatalf("register: %s", registered)
		}
		if strings.Contains(string(registered.body), testSecret) {
			t.Errorf("register response contains the secret: %s", registered)
		}
		if strings.Contains(captured, testSecret) {
			t.Errorf("server logs contain the secret")
		}
	})

	t.Run("AC-06 목록 응답과 MCP 결과에 평문 없음", func(t *testing.T) {
		if strings.Contains(string(listed.body), testSecret) {
			t.Errorf("list response contains the secret: %s", listed)
		}
		expectToolOK(t, ok)
		for _, res := range []toolResult{ok, failed} {
			if strings.Contains(res.all, testSecret) {
				t.Errorf("MCP result contains the secret: %s", res.all)
			}
		}
	})
}
