package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	gcpReadTools = []string{"gcp_list_instances", "gcp_get_instance", "gcp_list_buckets", "gcp_get_bucket", "gcp_list_sql_instances",
		"gcp_get_sql_instance", "gcp_list_networks", "gcp_get_network", "gcp_list_firewalls", "gcp_get_firewall", "gcp_list_subnets", "gcp_get_subnet"}
	awsTagTools        = []string{"aws_tag_ec2_instance", "aws_tag_s3_bucket", "aws_tag_rds_instance", "aws_tag_vpc", "aws_tag_subnet", "aws_tag_security_group"}
	gcpLabelTools      = []string{"gcp_label_instance", "gcp_label_bucket", "gcp_label_sql_instance"}
	startTools         = []string{"aws_start_ec2_instance", "gcp_start_instance"}
	addedCriticalTools = []string{"aws_stop_ec2_instance", "gcp_stop_instance", "gcp_delete_instance", "gcp_delete_bucket",
		"gcp_delete_sql_instance", "gcp_delete_firewall"}
)

// addedTools are the tools added after the first 16 (readTools and criticalTools).
func addedTools() []string {
	out := slices.Clone(gcpReadTools)
	out = append(out, awsTagTools...)
	out = append(out, gcpLabelTools...)
	out = append(out, startTools...)
	return append(out, addedCriticalTools...)
}

func TestToolsList_AC06(t *testing.T) {
	e := newEnv(t)
	a := e.newActor(t, "a@example.com")

	res, err := a.cs.ListTools(context.Background(), &mcp.ListToolsParams{})

	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	if res.NextCursor != "" {
		t.Fatalf("tools/list has a next cursor %q, want every tool on one page", res.NextCursor)
	}
	var read, write, critical []string
	for _, tool := range res.Tools {
		ann := tool.Annotations
		switch {
		case ann == nil:
			t.Errorf("tool %s has no annotations", tool.Name)
		case ann.ReadOnlyHint && ann.DestructiveHint == nil:
			read = append(read, tool.Name)
		case !ann.ReadOnlyHint && ann.DestructiveHint != nil && !*ann.DestructiveHint:
			write = append(write, tool.Name)
		case !ann.ReadOnlyHint && ann.DestructiveHint != nil && *ann.DestructiveHint:
			critical = append(critical, tool.Name)
		default:
			t.Errorf("tool %s has annotations %+v that match no risk level", tool.Name, ann)
		}
	}
	if len(res.Tools) != 45 || len(read) != 24 || len(write) != 11 || len(critical) != 10 {
		t.Fatalf("tools = %d (read %d, write %d, critical %d), want 45 (24, 11, 10)", len(res.Tools), len(read), len(write), len(critical))
	}
	sorted := func(lists ...[]string) []string {
		out := slices.Concat(lists...)
		slices.Sort(out)
		return out
	}
	for _, c := range []struct {
		name      string
		got, want []string
	}{
		{"read", sorted(read), sorted(readTools, gcpReadTools)},
		{"write", sorted(write), sorted(awsTagTools, gcpLabelTools, startTools)},
		{"critical", sorted(critical), sorted(criticalTools, addedCriticalTools)},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s tools = %v, want %v", c.name, c.got, c.want)
		}
	}
	for _, name := range slices.Concat(readTools, criticalTools) {
		if !slices.Contains(read, name) && !slices.Contains(critical, name) {
			t.Errorf("the existing tool %s is missing or changed its risk level", name)
		}
	}
}
