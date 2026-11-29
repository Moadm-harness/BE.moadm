package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

func TestToolsList_AC13(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com")

	got := listToolNames(t, a.cs)

	want := append(slices.Clone(readTools), criticalTools...)
	want = append(want, addedTools()...)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("tools = %v, want the 12 read tools, 4 critical tools and the added tools %v", got, want)
	}
}

type listCase struct {
	tool  string
	idKey string
	ids   []string
}

func listCases(f *fakeAWS) []listCase {
	ids := func(n int, at func(int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = at(i)
		}
		return out
	}
	return []listCase{
		{"aws_list_ec2_instances", "id", ids(len(f.ec2), func(i int) string { return f.ec2[i].ID })},
		{"aws_list_s3_buckets", "name", ids(len(f.s3), func(i int) string { return f.s3[i].Name })},
		{"aws_list_rds_instances", "id", ids(len(f.rds), func(i int) string { return f.rds[i].ID })},
		{"aws_list_vpcs", "id", ids(len(f.vpcs), func(i int) string { return f.vpcs[i].ID })},
		{"aws_list_subnets", "id", ids(len(f.subnets), func(i int) string { return f.subnets[i].ID })},
		{"aws_list_security_groups", "id", ids(len(f.groups), func(i int) string { return f.groups[i].ID })},
	}
}

func TestListTools_AC14(t *testing.T) {
	t.Run("limit 생략 시 50개씩 돌려주고 next_cursor로 끝까지 이어진다", func(t *testing.T) {
		e := newEnv(t)
		a := e.newActor(t, "a@example.com", "prod")
		var got []string
		cursor := ""
		for page := 1; ; page++ {
			if page > 5 {
				t.Fatalf("still has next_cursor after %d pages", page-1)
			}
			args := toolArgs("prod")
			if cursor != "" {
				args["cursor"] = cursor
			}
			ids, next, hasNext := listPage(t, callTool(t, a.cs, "aws_list_ec2_instances", args), "id")
			if len(ids) > 50 || (hasNext && len(ids) != 50) {
				t.Fatalf("page %d has %d items, want 50 (default limit)", page, len(ids))
			}
			got = append(got, ids...)
			if !hasNext {
				break
			}
			cursor = next
		}
		if want := listCases(e.aws)[0].ids; !slices.Equal(got, want) {
			t.Fatalf("ids across pages = %v, want all %d instances in order", got, len(want))
		}
	})

	t.Run("목록 도구 6개가 limit과 cursor로 자원을 돌려준다", func(t *testing.T) {
		e := newEnv(t)
		a := e.newActor(t, "a@example.com", "prod")
		for _, tc := range listCases(e.aws) {
			t.Run(tc.tool, func(t *testing.T) {
				ids, cursor, hasNext := listPage(t, callTool(t, a.cs, tc.tool, toolArgs("prod", "limit", 2)), tc.idKey)
				if !slices.Equal(ids, tc.ids[:2]) || !hasNext {
					t.Fatalf("first page = %v (next %v), want %v with a next_cursor", ids, hasNext, tc.ids[:2])
				}
				ids, _, hasNext = listPage(t, callTool(t, a.cs, tc.tool, toolArgs("prod", "limit", 2, "cursor", cursor)), tc.idKey)
				end := min(4, len(tc.ids))
				if !slices.Equal(ids, tc.ids[2:end]) || hasNext != (len(tc.ids) > end) {
					t.Fatalf("second page = %v (next %v), want %v (next %v)", ids, hasNext, tc.ids[2:end], len(tc.ids) > end)
				}
			})
		}
	})
}

func TestGetTools_AC15(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	cases := []struct {
		tool, idKey, id, field, want string
	}{
		{"aws_get_ec2_instance", "id", e.aws.ec2[0].ID, "state", "running"},
		{"aws_get_s3_bucket", "name", e.aws.s3[0].Name, "region", testRegion},
		{"aws_get_rds_instance", "id", e.aws.rds[0].ID, "engine", "postgres"},
		{"aws_get_vpc", "id", e.aws.vpcs[0].ID, "cidr_block", e.aws.vpcs[0].CIDRBlock},
		{"aws_get_subnet", "id", e.aws.subnets[0].ID, "vpc_id", e.aws.subnets[0].VPCID},
		{"aws_get_security_group", "id", e.aws.groups[0].ID, "name", e.aws.groups[0].Name},
	}
	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			res := callTool(t, a.cs, tc.tool, toolArgs("prod", "id", tc.id))

			expectToolOK(t, res)
			if res.str(tc.idKey) != tc.id || res.str(tc.field) != tc.want {
				t.Fatalf("result %s=%q %s=%q, want %q and %q; %s", tc.idKey, res.str(tc.idKey), tc.field, res.str(tc.field), tc.id, tc.want, res.all)
			}
		})
	}
}

func TestCriticalTools_AC16(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	ids := map[string]string{
		"aws_terminate_ec2_instance": e.aws.ec2[0].ID,
		"aws_delete_s3_bucket":       e.aws.s3[0].Name,
		"aws_delete_rds_instance":    e.aws.rds[0].ID,
		"aws_delete_security_group":  e.aws.groups[0].ID,
	}
	for _, tool := range criticalTools {
		t.Run(tool, func(t *testing.T) {
			audits, calls := e.count(t, "audit_logs"), e.aws.calls()

			res := callTool(t, a.cs, tool, toolArgs("prod", "id", ids[tool]))

			expectToolError(t, res, "CRITICAL_OPERATION_BLOCKED")
			if d := e.aws.calls() - calls; d != 0 {
				t.Errorf("AWS calls = %d, want 0", d)
			}
			if n := e.count(t, "audit_logs"); n != audits+1 {
				t.Errorf("audit_logs = %d, want %d (one row added)", n, audits+1)
			}

			var userID, toolName, alias, rawArgs string
			var createdAt int64
			err := e.db.QueryRow(`SELECT user_id, tool_name, credential_alias, arguments, created_at
				FROM audit_logs ORDER BY id DESC LIMIT 1`).Scan(&userID, &toolName, &alias, &rawArgs, &createdAt)
			if err != nil {
				t.Fatalf("read audit row: %v", err)
			}
			if userID != a.browser.userID || toolName != tool || alias != "prod" {
				t.Errorf("audit row user_id=%q tool_name=%q credential_alias=%q, want %q, %q, %q",
					userID, toolName, alias, a.browser.userID, tool, "prod")
			}
			var args map[string]any
			if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
				t.Fatalf("audit arguments %q are not JSON: %v", rawArgs, err)
			}
			if args["credential_alias"] != "prod" || args["region"] != testRegion || args["id"] != ids[tool] {
				t.Errorf("audit arguments = %v, want credential_alias=prod, region=%s, id=%s", args, testRegion, ids[tool])
			}
			if want := e.clock.Now().Unix(); createdAt != want {
				t.Errorf("audit created_at = %d, want the fake clock time %d", createdAt, want)
			}
		})
	}
}

func TestCriticalToolsSkipDecrypt_AC16(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	res, err := e.db.Exec(`UPDATE cloud_credentials SET secret_ciphertext = ? WHERE alias = ?`,
		bytes.Repeat([]byte{0xff}, 48), "prod")
	if err != nil {
		t.Fatalf("corrupt ciphertext: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("corrupted rows = %d, want 1", n)
	}
	calls := e.aws.calls()

	t.Run("크리티컬 도구는 손상된 키로도 차단 경고를 돌려준다", func(t *testing.T) {
		res := callTool(t, a.cs, "aws_terminate_ec2_instance", toolArgs("prod", "id", e.aws.ec2[0].ID))
		expectToolError(t, res, "CRITICAL_OPERATION_BLOCKED")
	})

	t.Run("조회 도구는 같은 키를 복호화하지 못한다", func(t *testing.T) {
		res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod"))
		expectToolError(t, res, "CREDENTIAL_UNREADABLE")
	})

	if d := e.aws.calls() - calls; d != 0 {
		t.Errorf("AWS calls = %d, want 0", d)
	}
}

func TestReadToolCredentialPassthrough_AC14(t *testing.T) {
	stop := captureLogs(t)
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	const region = "us-west-2"
	args := toolArgs("prod", "limit", 1)
	args["region"] = region

	res := callTool(t, a.cs, "aws_list_ec2_instances", args)

	expectToolOK(t, res)
	opened := e.aws.openedWith()
	if len(opened) != 1 {
		t.Fatalf("Open calls = %d, want 1", len(opened))
	}
	want := cloud.Credentials{AccessKeyID: testAccessKey, SecretAccessKey: testSecret}
	if opened[0].cred != want || opened[0].region != region {
		t.Errorf("Open got key id %q, secret match %v, region %q; want the registered key and region %q",
			opened[0].cred.AccessKeyID, opened[0].cred.SecretAccessKey == testSecret, opened[0].region, region)
	}
	if strings.Contains(res.all, testSecret) {
		t.Errorf("result contains the secret: %s", res.all)
	}
	if logs := stop(); strings.Contains(logs, testSecret) {
		t.Errorf("logs contain the secret")
	}
}

func TestSubscriptionGate_AC17(t *testing.T) {
	e := newEnv(t, withSubscription(denyAll{}))
	a := e.newActor(t, "a@example.com", "prod")
	calls := e.aws.calls()

	res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod"))

	expectToolError(t, res, "SUBSCRIPTION_REQUIRED")
	if d := e.aws.calls() - calls; d != 0 {
		t.Fatalf("AWS calls = %d, want 0", d)
	}
}

func TestToolCredentialOwnership_EC11(t *testing.T) {
	e := newEnv(t)
	owner := e.login(t, "owner@example.com")
	e.addCredential(t, owner.access, "owner-key")
	other := e.newActor(t, "other@example.com")
	calls, audits := e.aws.calls(), e.count(t, "audit_logs")
	instanceID := e.aws.ec2[0].ID
	cases := []struct {
		name, tool string
		args       map[string]any
	}{
		{"다른 사용자의 별칭 조회 도구", "aws_list_ec2_instances", toolArgs("owner-key")},
		{"없는 별칭 조회 도구", "aws_get_ec2_instance", toolArgs("missing", "id", instanceID)},
		{"다른 사용자의 별칭 크리티컬 도구", "aws_terminate_ec2_instance", toolArgs("owner-key", "id", instanceID)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectToolError(t, callTool(t, other.cs, tc.tool, tc.args), "CREDENTIAL_NOT_FOUND")
		})
	}
	if d := e.aws.calls() - calls; d != 0 {
		t.Errorf("AWS calls = %d, want 0", d)
	}
	if n := e.count(t, "audit_logs"); n != audits {
		t.Errorf("audit_logs = %d, want %d (no row for an unknown alias)", n, audits)
	}
}

func TestToolRegion_EC12(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	withRegion := func(region string) map[string]any {
		args := toolArgs("prod")
		args["region"] = region
		return args
	}
	cases := []struct {
		name string
		args map[string]any
	}{
		{"region 없음", map[string]any{"credential_alias": "prod"}},
		{"region 형식 오류", withRegion("seoul")},
		{"region 대문자", withRegion("AP-NORTHEAST-2")},
		{"region 번호 없음", withRegion("ap-northeast")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectToolError(t, callTool(t, a.cs, "aws_list_ec2_instances", tc.args), "INVALID_ARGUMENT")
		})
	}
}

func tamper(s string) string {
	b := []byte(s)
	i := len(b) / 2
	if b[i] == 'A' {
		b[i] = 'B'
	} else {
		b[i] = 'A'
	}
	return string(b)
}

func TestListLimit_EC13(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	for _, limit := range []int{0, 101, -1} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			expectToolError(t, callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", limit)), "INVALID_ARGUMENT")
		})
	}

	t.Run("변조한 cursor", func(t *testing.T) {
		_, cursor, hasNext := listPage(t, callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2)), "id")
		if !hasNext {
			t.Fatal("want a next_cursor to tamper with")
		}
		for _, bad := range []string{tamper(cursor), cursor + "x", "not-a-cursor!"} {
			res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod", "limit", 2, "cursor", bad))
			expectToolError(t, res, "INVALID_ARGUMENT")
		}
	})
}

func TestAWSErrors_EC14(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	cases := []struct {
		code    cloud.ErrorCode
		message string
	}{
		{cloud.CodeAuthFailed, "AWS was not able to validate the provided access credentials"},
		{cloud.CodeAccessDenied, "You are not authorized to perform this operation."},
		{cloud.CodeThrottled, "Request limit exceeded."},
	}
	for _, tc := range cases {
		t.Run(string(tc.code), func(t *testing.T) {
			e.aws.setCallErr(&cloud.Error{Code: tc.code, Message: tc.message})

			res := callTool(t, a.cs, "aws_list_ec2_instances", toolArgs("prod"))

			expectToolError(t, res, string(tc.code))
			if !strings.Contains(res.str("message"), tc.message) {
				t.Errorf("message = %q, want it to contain the AWS message %q", res.str("message"), tc.message)
			}
			if strings.Contains(res.all, testSecret) {
				t.Errorf("result contains the secret: %s", res.all)
			}
		})
	}
}

func TestGetToolNotFound_EC15(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")

	res := callTool(t, a.cs, "aws_get_ec2_instance", toolArgs("prod", "id", "i-0fffffffffffffff0"))

	expectToolError(t, res, "RESOURCE_NOT_FOUND")
}

func TestMCPBearer_EC16(t *testing.T) {
	t.Run("잘못된 Bearer", func(t *testing.T) {
		e := newEnv(t)
		expectBearerChallenge(t, e.rawMCP(t, "not-a-valid-token"))
	})

	t.Run("만료된 Bearer", func(t *testing.T) {
		e := newEnv(t)
		a := e.newActor(t, "a@example.com")
		listToolNames(t, a.cs)
		e.clock.Advance(time.Hour)

		expectBearerChallenge(t, e.rawMCP(t, a.tokens.access))
	})
}

func TestTokenMixing_EC06_EC16(t *testing.T) {
	e := newEnv(t)
	s := e.login(t, "a@example.com")
	m := e.mcpLogin(t, s)

	t.Run("EC-06 MCP access token으로 REST 호출", func(t *testing.T) {
		expectError(t, e.request(t, http.MethodGet, "/cloud-credentials", nil, m.access), http.StatusUnauthorized, "UNAUTHORIZED")
	})

	t.Run("EC-16 브라우저 JWT로 MCP 호출", func(t *testing.T) {
		expectBearerChallenge(t, e.rawMCP(t, s.access))
	})
}
