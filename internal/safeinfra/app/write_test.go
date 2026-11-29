package app_test

import (
	"database/sql"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

type auditRow struct {
	userID, tool, alias, args, outcome string
	errorCode                          sql.NullString
}

func (e *env) lastAudit(t *testing.T) auditRow {
	t.Helper()
	var r auditRow
	err := e.db.QueryRow(`SELECT user_id, tool_name, credential_alias, arguments, outcome, error_code
		FROM audit_logs ORDER BY id DESC LIMIT 1`).Scan(&r.userID, &r.tool, &r.alias, &r.args, &r.outcome, &r.errorCode)
	if err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	return r
}

// expectAudit checks that exactly one audit row was added and that it has the outcome and error code.
func expectAudit(t *testing.T, e *env, before int, userID, tool, alias, outcome, errorCode string) {
	t.Helper()
	if n := e.count(t, "audit_logs"); n != before+1 {
		t.Fatalf("audit_logs = %d, want %d (one row added)", n, before+1)
	}
	r := e.lastAudit(t)
	if r.userID != userID || r.tool != tool || r.alias != alias || r.outcome != outcome {
		t.Errorf("audit row user=%q tool=%q alias=%q outcome=%q, want %q, %q, %q, %q", r.userID, r.tool, r.alias, r.outcome,
			userID, tool, alias, outcome)
	}
	if want := (sql.NullString{String: errorCode, Valid: errorCode != ""}); r.errorCode != want {
		t.Errorf("audit error_code = %+v, want %+v", r.errorCode, want)
	}
}

func decodeField[T any](t *testing.T, r toolResult, key string) T {
	t.Helper()
	var v T
	raw, ok := r.fields[key]
	if !ok {
		t.Fatalf("result has no %q; %s", key, r.all)
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("result %q = %s: %v", key, raw, err)
	}
	return v
}

// expectTagResult checks {id, applied, previous}. wantPrevious maps a key to its old value, or to nil for a new key.
func expectTagResult(t *testing.T, r toolResult, id string, applied map[string]string, wantPrevious map[string]*string) {
	t.Helper()
	expectToolOK(t, r)
	if r.str("id") != id {
		t.Errorf("id = %q, want %q", r.str("id"), id)
	}
	if got := decodeField[map[string]string](t, r, "applied"); !maps.Equal(got, applied) {
		t.Errorf("applied = %v, want %v", got, applied)
	}
	previous := decodeField[map[string]*string](t, r, "previous")
	if len(previous) != len(wantPrevious) {
		t.Fatalf("previous = %s, want keys of %v", r.fields["previous"], applied)
	}
	for k, want := range wantPrevious {
		got, ok := previous[k]
		switch {
		case !ok:
			t.Errorf("previous has no key %q", k)
		case want == nil && got != nil:
			t.Errorf("previous[%q] = %q, want null (a new key)", k, *got)
		case want != nil && (got == nil || *got != *want):
			t.Errorf("previous[%q] = %v, want %q", k, got, *want)
		}
	}
}

func ptr(s string) *string { return &s }

type tagTarget struct {
	tool, method, id string
}

func awsTagTargets(f *fakeAWS) []tagTarget {
	return []tagTarget{
		{"aws_tag_ec2_instance", "TagEC2Resource", f.ec2[0].ID},
		{"aws_tag_s3_bucket", "TagS3Bucket", f.s3[0].Name},
		{"aws_tag_rds_instance", "TagRDSInstance", f.rds[0].ID},
		{"aws_tag_vpc", "TagEC2Resource", f.vpcs[0].ID},
		{"aws_tag_subnet", "TagEC2Resource", f.subnets[0].ID},
		{"aws_tag_security_group", "TagEC2Resource", f.groups[0].ID},
	}
}

func TestAWSTagTools_AC07(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	applied := map[string]string{"env": "prod", "owner": "ops"}
	for _, tc := range awsTagTargets(e.aws) {
		t.Run(tc.tool, func(t *testing.T) {
			e.aws.setTags(tc.id, map[string]string{"Name": "keep-me", "env": "dev"})
			calls, audits := len(e.aws.tagCallsSoFar()), e.count(t, "audit_logs")

			res := callTool(t, a.cs, tc.tool, toolArgs("prod", "id", tc.id, "tags", map[string]any{"env": "prod", "owner": "ops"}))

			expectTagResult(t, res, tc.id, applied, map[string]*string{"env": ptr("dev"), "owner": nil})
			got := e.aws.tagCallsSoFar()[calls:]
			if len(got) != 1 || got[0].method != tc.method || got[0].id != tc.id || !maps.Equal(got[0].tags, applied) {
				t.Errorf("provider tag calls = %+v, want one %s(%s, %v)", got, tc.method, tc.id, applied)
			}
			expectAudit(t, e, audits, a.browser.userID, tc.tool, "prod", "success", "")
		})
	}
}

func TestAWSStartTool_AC09(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	id := e.aws.ec2[3].ID
	e.aws.setInstanceState(id, "stopped")
	audits := e.count(t, "audit_logs")

	res := callTool(t, a.cs, "aws_start_ec2_instance", toolArgs("prod", "id", id))

	expectToolOK(t, res)
	if !decodeField[bool](t, res, "changed") || res.str("previous_state") != "stopped" || res.str("state") != "pending" || res.str("id") != id {
		t.Errorf("result = %s, want id %s, previous_state stopped, state pending, changed true", res.all, id)
	}
	if got := e.aws.startCallsSoFar(); len(got) != 1 || got[0] != id {
		t.Errorf("provider start calls = %v, want [%s]", got, id)
	}
	expectAudit(t, e, audits, a.browser.userID, "aws_start_ec2_instance", "prod", "success", "")
}

func TestCriticalToolsBlocked_AC10(t *testing.T) {
	g := newFakeGCP()
	e := newEnv(t, withGCP(g))
	a := e.newMixedActor(t, "a@example.com", []string{"prod"}, []string{"gcp-prod"})
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"aws_terminate_ec2_instance", toolArgs("prod", "id", e.aws.ec2[0].ID)},
		{"aws_delete_s3_bucket", toolArgs("prod", "id", e.aws.s3[0].Name)},
		{"aws_delete_rds_instance", toolArgs("prod", "id", e.aws.rds[0].ID)},
		{"aws_delete_security_group", toolArgs("prod", "id", e.aws.groups[0].ID)},
		{"aws_stop_ec2_instance", toolArgs("prod", "id", e.aws.ec2[0].ID)},
		{"gcp_stop_instance", gcpArgs("gcp-prod", "id", g.instances[0].ID)},
		{"gcp_delete_instance", gcpArgs("gcp-prod", "id", g.instances[0].ID)},
		{"gcp_delete_bucket", gcpArgs("gcp-prod", "id", g.buckets[0].ID)},
		{"gcp_delete_sql_instance", gcpArgs("gcp-prod", "id", g.sql[0].ID)},
		{"gcp_delete_firewall", gcpArgs("gcp-prod", "id", g.firewalls[0].ID)},
	}
	if len(cases) != 10 {
		t.Fatalf("cases = %d, want the 10 critical tools", len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			awsCalls, gcpCalls, audits := e.aws.calls(), g.calls(), e.count(t, "audit_logs")

			res := callTool(t, a.cs, tc.tool, tc.args)

			expectToolError(t, res, "CRITICAL_OPERATION_BLOCKED")
			if d1, d2 := e.aws.calls()-awsCalls, g.calls()-gcpCalls; d1 != 0 || d2 != 0 {
				t.Errorf("AWS calls = %d, GCP calls = %d; want 0", d1, d2)
			}
			expectAudit(t, e, audits, a.browser.userID, tc.tool, tc.args["credential_alias"].(string), "blocked", "")
		})
	}
}

func TestWriteProviderError_AC16(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	const message = "You are not authorized to perform this operation."
	e.aws.setCallErr(&cloud.Error{Code: cloud.CodeAccessDenied, Message: message})
	cases := []struct{ tool, id string }{
		{"aws_tag_ec2_instance", e.aws.ec2[0].ID},
		{"aws_start_ec2_instance", e.aws.ec2[0].ID},
	}
	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			audits := e.count(t, "audit_logs")
			args := toolArgs("prod", "id", tc.id)
			if strings.Contains(tc.tool, "_tag_") {
				args["tags"] = map[string]any{"env": "prod"}
			}

			res := callTool(t, a.cs, tc.tool, args)

			expectToolError(t, res, "AWS_ACCESS_DENIED")
			if !strings.Contains(res.str("message"), message) {
				t.Errorf("message = %q, want the AWS message", res.str("message"))
			}
			expectAudit(t, e, audits, a.browser.userID, tc.tool, "prod", "failed", "AWS_ACCESS_DENIED")
		})
	}
}

func TestTagArguments_EC10(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	id := e.aws.ec2[0].ID
	eleven := map[string]any{}
	for _, k := range strings.Split("a b c d e f g h i j k", " ") {
		eleven[k] = "v"
	}
	cases := []struct {
		name string
		tags any
	}{
		{"tags 없음", nil},
		{"0개", map[string]any{}},
		{"11개", eleven},
		{"빈 key", map[string]any{"": "x"}},
		{"key 129자", map[string]any{strings.Repeat("k", 129): "x"}},
		{"value 257자", map[string]any{"env": strings.Repeat("v", 257)}},
		{"aws: 접두사", map[string]any{"aws:createdBy": "x"}},
		{"AWS: 대문자 접두사", map[string]any{"AWS:createdBy": "x"}},
		{"값이 null", map[string]any{"env": nil}},
		{"값이 숫자", map[string]any{"env": 1}},
		{"tags가 문자열", "env=prod"},
		{"tags가 배열", []any{"env"}},
	}
	calls, audits := e.aws.calls(), e.count(t, "audit_logs")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := toolArgs("prod", "id", id)
			if tc.tags != nil {
				args["tags"] = tc.tags
			}
			expectToolError(t, callTool(t, a.cs, "aws_tag_ec2_instance", args), "INVALID_ARGUMENT")
		})
	}
	if d := e.aws.calls() - calls; d != 0 {
		t.Errorf("AWS calls = %d, want 0", d)
	}
	if n := e.count(t, "audit_logs"); n != audits {
		t.Errorf("audit_logs = %d, want %d (no row)", n, audits)
	}
}

func TestWriteCredentialNotFound_EC11(t *testing.T) {
	e := newEnv(t)
	owner := e.login(t, "owner@example.com")
	e.addCredential(t, owner.access, "owner-key")
	other := e.newActor(t, "other@example.com")
	calls, audits := e.aws.calls(), e.count(t, "audit_logs")
	id := e.aws.ec2[0].ID
	cases := []struct {
		name, tool string
		args       map[string]any
	}{
		{"다른 사용자의 별칭 태그", "aws_tag_ec2_instance", toolArgs("owner-key", "id", id, "tags", map[string]any{"env": "prod"})},
		{"없는 별칭 태그", "aws_tag_ec2_instance", toolArgs("missing", "id", id, "tags", map[string]any{"env": "prod"})},
		{"다른 사용자의 별칭 시작", "aws_start_ec2_instance", toolArgs("owner-key", "id", id)},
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
		t.Errorf("audit_logs = %d, want %d (no row)", n, audits)
	}
}

func TestWriteResourceNotFound_EC12(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	const missing = "i-0fffffffffffffff0"
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"aws_tag_ec2_instance", toolArgs("prod", "id", missing, "tags", map[string]any{"env": "prod"})},
		{"aws_start_ec2_instance", toolArgs("prod", "id", missing)},
	}
	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			audits := e.count(t, "audit_logs")

			res := callTool(t, a.cs, tc.tool, tc.args)

			expectToolError(t, res, "RESOURCE_NOT_FOUND")
			expectAudit(t, e, audits, a.browser.userID, tc.tool, "prod", "failed", "RESOURCE_NOT_FOUND")
		})
	}
}

func TestAWSStartRunning_EC14(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com", "prod")
	id := e.aws.ec2[0].ID
	audits := e.count(t, "audit_logs")

	res := callTool(t, a.cs, "aws_start_ec2_instance", toolArgs("prod", "id", id))

	expectToolOK(t, res)
	if decodeField[bool](t, res, "changed") || res.str("previous_state") != "running" || res.str("state") != "running" {
		t.Errorf("result = %s, want previous_state running, state running, changed false", res.all)
	}
	if got := e.aws.startCallsSoFar(); len(got) != 0 {
		t.Errorf("provider start calls = %v, want none", got)
	}
	expectAudit(t, e, audits, a.browser.userID, "aws_start_ec2_instance", "prod", "success", "")
}
