package app_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

func gcpArgs(alias string, extra ...any) map[string]any {
	args := toolArgs(alias, extra...)
	args["region"] = gcpRegion
	return args
}

func TestGCPCredentialRegister_AC01(t *testing.T) {
	logs := captureLogs(t)
	g := newFakeGCP()
	e := newEnv(t, withGCP(g))
	s := e.login(t, "a@example.com")
	key := serviceAccountJSON(t, nil)

	r := e.request(t, http.MethodPost, "/cloud-credentials", gcpCredentialBody("gcp-prod", key), s.access)

	if r.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201; %s", r.status, r)
	}
	b := r.object(t)
	if b["provider"] != "gcp" || b["alias"] != "gcp-prod" || b["account_id"] != testProjectID || b["id"] == "" {
		t.Errorf("response = %v, want provider gcp, alias gcp-prod, account_id %s", b, testProjectID)
	}
	masked, _ := b["access_key_id_masked"].(string)
	if !strings.HasSuffix(masked, testKeyID[len(testKeyID)-4:]) || strings.Contains(masked, testKeyID[:8]) {
		t.Errorf("access_key_id_masked = %q, want only the last 4 characters of private_key_id", masked)
	}
	if n, validated := g.validations(); n != 1 || validated[0].ServiceAccountJSON != key {
		t.Fatalf("ValidateCredential calls = %d, want 1 with the registered JSON", n)
	}
	var provider, keyID, accountID string
	if err := e.db.QueryRow(`SELECT provider, access_key_id, account_id FROM cloud_credentials`).Scan(&provider, &keyID, &accountID); err != nil {
		t.Fatalf("read credential row: %v", err)
	}
	if provider != "gcp" || keyID != testKeyID || accountID != testProjectID {
		t.Errorf("row provider=%q access_key_id=%q account_id=%q, want gcp, %s, %s", provider, keyID, accountID, testKeyID, testProjectID)
	}
	marker := privateKeyMarker(t)
	if e.dbContains(t, "cloud_credentials", marker) || e.dbContains(t, "cloud_credentials", "BEGIN PRIVATE KEY") {
		t.Fatal("cloud_credentials stores the private key in plain text")
	}
	listed, items := e.listCredentials(t, s.access)
	cs := e.connectMCP(t, e.mcpLogin(t, s).access)
	res := callTool(t, cs, "gcp_list_instances", gcpArgs("gcp-prod", "limit", 1))
	expectToolOK(t, res)
	if opened := g.openedWith(); len(opened) != 1 || opened[0].cred.ServiceAccountJSON != key || opened[0].region != gcpRegion {
		t.Errorf("Open got %d calls; want 1 with the decrypted JSON and region %s", len(opened), gcpRegion)
	}
	if len(items) != 1 || items[0]["provider"] != "gcp" {
		t.Errorf("list items = %v, want the gcp key", items)
	}
	captured := logs()
	for name, text := range map[string]string{"register response": string(r.body), "list response": string(listed.body), "MCP result": res.all, "server logs": captured} {
		if strings.Contains(text, marker) || strings.Contains(text, "PRIVATE KEY") {
			t.Errorf("%s contains the private key", name)
		}
	}
}

type gcpListCase struct {
	tool string
	ids  []string
}

func gcpListCases(f *fakeGCP) []gcpListCase {
	ids := func(n int, at func(int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = at(i)
		}
		return out
	}
	return []gcpListCase{
		{"gcp_list_instances", ids(len(f.instances), func(i int) string { return f.instances[i].ID })},
		{"gcp_list_buckets", ids(len(f.buckets), func(i int) string { return f.buckets[i].ID })},
		{"gcp_list_sql_instances", ids(len(f.sql), func(i int) string { return f.sql[i].ID })},
		{"gcp_list_networks", ids(len(f.networks), func(i int) string { return f.networks[i].ID })},
		{"gcp_list_firewalls", ids(len(f.firewalls), func(i int) string { return f.firewalls[i].ID })},
		{"gcp_list_subnets", ids(len(f.subnets), func(i int) string { return f.subnets[i].ID })},
	}
}

func TestGCPListTools_AC02(t *testing.T) {
	t.Run("limit 생략 시 50개씩 돌려주고 next_cursor로 끝까지 이어진다", func(t *testing.T) {
		g := newFakeGCP()
		e := newEnv(t, withGCP(g))
		a := e.newMixedActor(t, "a@example.com", nil, []string{"gcp-prod"})
		var got []string
		cursor := ""
		for page := 1; ; page++ {
			if page > 5 {
				t.Fatalf("still has next_cursor after %d pages", page-1)
			}
			args := gcpArgs("gcp-prod")
			if cursor != "" {
				args["cursor"] = cursor
			}
			ids, next, hasNext := listPage(t, callTool(t, a.cs, "gcp_list_instances", args), "id")
			if len(ids) > 50 || (hasNext && len(ids) != 50) {
				t.Fatalf("page %d has %d items, want 50 (default limit)", page, len(ids))
			}
			got = append(got, ids...)
			if !hasNext {
				break
			}
			cursor = next
		}
		if want := gcpListCases(g)[0].ids; !slices.Equal(got, want) {
			t.Fatalf("ids across pages = %v, want all %d instances in order", got, len(want))
		}
	})

	t.Run("목록 tool 6개가 limit과 cursor로 자원을 돌려준다", func(t *testing.T) {
		g := newFakeGCP()
		e := newEnv(t, withGCP(g))
		a := e.newMixedActor(t, "a@example.com", nil, []string{"gcp-prod"})
		for _, tc := range gcpListCases(g) {
			t.Run(tc.tool, func(t *testing.T) {
				ids, cursor, hasNext := listPage(t, callTool(t, a.cs, tc.tool, gcpArgs("gcp-prod", "limit", 2)), "id")
				if !slices.Equal(ids, tc.ids[:2]) || !hasNext {
					t.Fatalf("first page = %v (next %v), want %v with a next_cursor", ids, hasNext, tc.ids[:2])
				}
				ids, _, hasNext = listPage(t, callTool(t, a.cs, tc.tool, gcpArgs("gcp-prod", "limit", 2, "cursor", cursor)), "id")
				end := min(4, len(tc.ids))
				if !slices.Equal(ids, tc.ids[2:end]) || hasNext != (len(tc.ids) > end) {
					t.Fatalf("second page = %v (next %v), want %v (next %v)", ids, hasNext, tc.ids[2:end], len(tc.ids) > end)
				}
			})
		}
	})
}

func TestGCPGetTools_AC03(t *testing.T) {
	g := newFakeGCP()
	e := newEnv(t, withGCP(g))
	a := e.newMixedActor(t, "a@example.com", nil, []string{"gcp-prod"})
	cases := []struct {
		tool, id, field, want string
	}{
		{"gcp_get_instance", g.instances[1].ID, "zone", gcpRegion + "-b"},
		{"gcp_get_bucket", g.buckets[0].ID, "location", strings.ToUpper(gcpRegion)},
		{"gcp_get_sql_instance", g.sql[0].ID, "database_version", "POSTGRES_16"},
		{"gcp_get_network", g.networks[0].ID, "routing_mode", "REGIONAL"},
		{"gcp_get_firewall", g.firewalls[0].ID, "direction", "INGRESS"},
		{"gcp_get_subnet", g.subnets[1].ID, "ip_cidr_range", "10.2.0.0/20"},
	}
	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			res := callTool(t, a.cs, tc.tool, gcpArgs("gcp-prod", "id", tc.id))

			expectToolOK(t, res)
			if res.str("id") != tc.id || res.str(tc.field) != tc.want {
				t.Fatalf("result id=%q %s=%q, want %q and %q; %s", res.str("id"), tc.field, res.str(tc.field), tc.id, tc.want, res.all)
			}
		})
	}
}

func TestGCPCredentialFormat_EC01(t *testing.T) {
	g := newFakeGCP()
	e := newEnv(t, withGCP(g))
	s := e.login(t, "a@example.com")
	cases := []struct {
		name, body string
	}{
		{"JSON이 아님", "not json"},
		{"JSON 배열", `["service_account"]`},
		{"service_account_json 없음", ""},
		{"project_id 없음", serviceAccountJSON(t, map[string]any{"project_id": nil})},
		{"private_key 없음", serviceAccountJSON(t, map[string]any{"private_key": nil})},
		{"client_email 없음", serviceAccountJSON(t, map[string]any{"client_email": nil})},
		{"type이 authorized_user", serviceAccountJSON(t, map[string]any{"type": "authorized_user"})},
		{"token_uri가 다른 주소", serviceAccountJSON(t, map[string]any{"token_uri": "https://evil.example.com/token"})},
		{"token_uri 없음", serviceAccountJSON(t, map[string]any{"token_uri": nil})},
		{"private_key가 PEM이 아님", serviceAccountJSON(t, map[string]any{"private_key": "not a key"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := e.request(t, http.MethodPost, "/cloud-credentials", gcpCredentialBody("gcp-prod", tc.body), s.access)

			expectError(t, r, http.StatusBadRequest, "INVALID_ARGUMENT")
			if strings.Contains(string(r.body), privateKeyMarker(t)) {
				t.Errorf("error response contains the private key: %s", r)
			}
		})
	}
	if n, _ := g.validations(); n != 0 {
		t.Errorf("ValidateCredential calls = %d, want 0", n)
	}
	if n := e.count(t, "cloud_credentials"); n != 0 {
		t.Errorf("cloud_credentials = %d, want 0", n)
	}
}

func TestGCPCredentialRejected_EC02(t *testing.T) {
	g := newFakeGCP()
	e := newEnv(t, withGCP(g))
	s := e.login(t, "a@example.com")
	g.setValidateErr(&cloud.Error{Code: cloud.CodeGCPAuthFailed, Message: "invalid_grant: Invalid JWT Signature."})

	r := e.request(t, http.MethodPost, "/cloud-credentials", gcpCredentialBody("gcp-prod", serviceAccountJSON(t, nil)), s.access)

	expectError(t, r, http.StatusBadRequest, "CREDENTIAL_INVALID")
	if !strings.Contains(string(r.body), "invalid_grant") {
		t.Errorf("response = %s, want the GCP reason", r)
	}
	if n := e.count(t, "cloud_credentials"); n != 0 {
		t.Fatalf("cloud_credentials = %d, want 0", n)
	}
}

func TestProviderMismatch_EC03(t *testing.T) {
	g := newFakeGCP()
	e := newEnv(t, withGCP(g))
	a := e.newMixedActor(t, "a@example.com", []string{"aws-key"}, []string{"gcp-key"})
	awsCalls, gcpCalls, audits := e.aws.calls(), g.calls(), e.count(t, "audit_logs")
	cases := []struct {
		name, tool string
		args       map[string]any
	}{
		{"AWS 별칭으로 GCP 조회", "gcp_list_instances", gcpArgs("aws-key")},
		{"AWS 별칭으로 GCP 크리티컬", "gcp_delete_bucket", gcpArgs("aws-key", "id", g.buckets[0].ID)},
		{"GCP 별칭으로 AWS 조회", "aws_list_ec2_instances", toolArgs("gcp-key")},
		{"GCP 별칭으로 AWS 크리티컬", "aws_terminate_ec2_instance", toolArgs("gcp-key", "id", e.aws.ec2[0].ID)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectToolError(t, callTool(t, a.cs, tc.tool, tc.args), "CREDENTIAL_NOT_FOUND")
		})
	}
	if d1, d2 := e.aws.calls()-awsCalls, g.calls()-gcpCalls; d1 != 0 || d2 != 0 {
		t.Errorf("AWS calls = %d, GCP calls = %d; want 0", d1, d2)
	}
	if n := e.count(t, "audit_logs"); n != audits {
		t.Errorf("audit_logs = %d, want %d (no row)", n, audits)
	}
}

func TestGCPErrors_EC13(t *testing.T) {
	g := newFakeGCP()
	e := newEnv(t, withGCP(g))
	a := e.newMixedActor(t, "a@example.com", nil, []string{"gcp-prod"})
	cases := []struct {
		code    cloud.ErrorCode
		message string
	}{
		{cloud.CodeGCPAuthFailed, "Request had invalid authentication credentials."},
		{cloud.CodeGCPAccessDenied, "Required 'compute.instances.list' permission for 'projects/safeinfra-test-123'"},
		{cloud.CodeGCPThrottled, "Quota exceeded for quota metric 'Read requests'"},
	}
	for _, tc := range cases {
		t.Run(string(tc.code), func(t *testing.T) {
			g.setCallErr(&cloud.Error{Code: tc.code, Message: tc.message})

			res := callTool(t, a.cs, "gcp_list_instances", gcpArgs("gcp-prod"))

			expectToolError(t, res, string(tc.code))
			if !strings.Contains(res.str("message"), tc.message) {
				t.Errorf("message = %q, want the GCP message %q", res.str("message"), tc.message)
			}
			if strings.Contains(res.all, privateKeyMarker(t)) || strings.Contains(res.all, "PRIVATE KEY") {
				t.Errorf("result contains the private key: %s", res.all)
			}
		})
	}
}

func TestGCPGetNotFound_EC16(t *testing.T) {
	g := newFakeGCP()
	e := newEnv(t, withGCP(g))
	a := e.newMixedActor(t, "a@example.com", nil, []string{"gcp-prod"})
	cases := []struct{ tool, id string }{
		{"gcp_get_instance", gcpRegion + "-a/missing"},
		{"gcp_get_bucket", "missing-bucket"},
		{"gcp_get_sql_instance", "missing-db"},
	}
	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			expectToolError(t, callTool(t, a.cs, tc.tool, gcpArgs("gcp-prod", "id", tc.id)), "RESOURCE_NOT_FOUND")
		})
	}
}
