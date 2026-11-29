package mcpserver

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

// Risk is the risk level of a tool. The pipeline switches on it.
type Risk int

const (
	RiskRead Risk = iota
	RiskLightWrite
	RiskCritical
)

type argKind int

const (
	listArgs argKind = iota
	idArgs
)

var (
	ec2IDPattern    = regexp.MustCompile(`^i-[0-9a-f]{8,17}$`)
	sgIDPattern     = regexp.MustCompile(`^sg-[0-9a-f]{8,17}$`)
	vpcIDPattern    = regexp.MustCompile(`^vpc-[0-9a-f]{8,17}$`)
	subnetIDPattern = regexp.MustCompile(`^subnet-[0-9a-f]{8,17}$`)
	rdsIDPattern    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{0,62}$`)
	bucketPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

type toolDef struct {
	name        string
	description string
	provider    string
	risk        Risk
	args        argKind
	idPattern   *regexp.Regexp
	run         func(ctx context.Context, s cloud.Session, a toolArgs) (result any, next *cloud.PageNext, err error)
}

var tools = []toolDef{
	listTool("aws_list_ec2_instances", "EC2 instances", cloud.Session.ListEC2Instances),
	getTool("aws_get_ec2_instance", "EC2 instance", "instance ID, for example i-0123456789abcdef0", ec2IDPattern, cloud.Session.GetEC2Instance),
	listTool("aws_list_s3_buckets", "S3 buckets in the region", cloud.Session.ListS3Buckets),
	getTool("aws_get_s3_bucket", "S3 bucket in the region", "bucket name", bucketPattern, cloud.Session.GetS3Bucket),
	listTool("aws_list_rds_instances", "RDS DB instances", cloud.Session.ListRDSInstances),
	getTool("aws_get_rds_instance", "RDS DB instance", "DB instance identifier", rdsIDPattern, cloud.Session.GetRDSInstance),
	listTool("aws_list_vpcs", "VPCs", cloud.Session.ListVPCs),
	getTool("aws_get_vpc", "VPC", "VPC ID, for example vpc-0123456789abcdef0", vpcIDPattern, cloud.Session.GetVPC),
	listTool("aws_list_subnets", "subnets", cloud.Session.ListSubnets),
	getTool("aws_get_subnet", "subnet", "subnet ID, for example subnet-0123456789abcdef0", subnetIDPattern, cloud.Session.GetSubnet),
	listTool("aws_list_security_groups", "security groups", cloud.Session.ListSecurityGroups),
	getTool("aws_get_security_group", "security group", "security group ID, for example sg-0123456789abcdef0", sgIDPattern, cloud.Session.GetSecurityGroup),
	criticalTool("aws_terminate_ec2_instance", "Terminate an EC2 instance", "instance ID", ec2IDPattern),
	criticalTool("aws_delete_s3_bucket", "Delete an S3 bucket", "bucket name", bucketPattern),
	criticalTool("aws_delete_rds_instance", "Delete an RDS DB instance", "DB instance identifier", rdsIDPattern),
	criticalTool("aws_delete_security_group", "Delete a security group", "security group ID", sgIDPattern),
}

func listTool[T any](name, what string, list func(cloud.Session, context.Context, cloud.PageReq) ([]T, *cloud.PageNext, error)) toolDef {
	return toolDef{
		name: name,
		description: "List " + what + " for one registered AWS key and region. Returns {items, next_cursor}. " +
			"When next_cursor is not null, call again with it to get more; a page may have fewer items than limit.",
		provider: cloud.ProviderAWS,
		risk:     RiskRead,
		args:     listArgs,
		run: func(ctx context.Context, s cloud.Session, a toolArgs) (any, *cloud.PageNext, error) {
			items, next, err := list(s, ctx, a.page)
			if items == nil {
				items = []T{}
			}
			return items, next, err
		},
	}
}

func getTool[T any](name, what, idHelp string, pattern *regexp.Regexp, get func(cloud.Session, context.Context, string) (T, error)) toolDef {
	return toolDef{
		name:        name,
		description: "Get one " + what + " by id (" + idHelp + ") for one registered AWS key and region.",
		provider:    cloud.ProviderAWS,
		risk:        RiskRead,
		args:        idArgs,
		idPattern:   pattern,
		run: func(ctx context.Context, s cloud.Session, a toolArgs) (any, *cloud.PageNext, error) {
			v, err := get(s, ctx, a.id)
			return v, nil, err
		},
	}
}

func criticalTool(name, action, idHelp string, pattern *regexp.Regexp) toolDef {
	return toolDef{
		name: name,
		description: action + " (critical operation). Safe Infra MCP never runs this: it does not call AWS, " +
			"records the attempt in the audit log and returns CRITICAL_OPERATION_BLOCKED with a warning. id is the " + idHelp + ".",
		provider:  cloud.ProviderAWS,
		risk:      RiskCritical,
		args:      idArgs,
		idPattern: pattern,
	}
}

func (d toolDef) tool() *mcp.Tool {
	props := map[string]any{
		"credential_alias": map[string]any{"type": "string", "description": "Alias of an AWS key registered in Safe Infra"},
		"region":           map[string]any{"type": "string", "description": "AWS region, for example ap-northeast-2"},
	}
	if d.args == listArgs {
		props["limit"] = map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit, "description": "Items per call (default 50)"}
		props["cursor"] = map[string]any{"type": "string", "description": "next_cursor from the previous call"}
	} else {
		props["id"] = map[string]any{"type": "string", "description": "Resource identifier"}
	}
	// Why: no "required" list; the pipeline validates arguments so that errors come back as isError results.
	schema, _ := json.Marshal(map[string]any{"type": "object", "properties": props})
	t := &mcp.Tool{Name: d.name, Description: d.description, InputSchema: json.RawMessage(schema)}
	if d.risk == RiskRead {
		t.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
	} else {
		destructive := true
		t.Annotations = &mcp.ToolAnnotations{DestructiveHint: &destructive}
	}
	return t
}
