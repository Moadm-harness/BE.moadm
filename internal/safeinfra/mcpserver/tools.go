package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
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
	tagArgs
)

var (
	ec2IDPattern    = regexp.MustCompile(`^i-[0-9a-f]{8,17}$`)
	sgIDPattern     = regexp.MustCompile(`^sg-[0-9a-f]{8,17}$`)
	vpcIDPattern    = regexp.MustCompile(`^vpc-[0-9a-f]{8,17}$`)
	subnetIDPattern = regexp.MustCompile(`^subnet-[0-9a-f]{8,17}$`)
	rdsIDPattern    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{0,62}$`)
	bucketPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

	gcpInstancePattern = regexp.MustCompile(`^[a-z]+-[a-z]+[0-9]+-[a-z]/[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)
	gcpNamePattern     = regexp.MustCompile(`^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)
	gcsBucketPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$`)
	gcpSQLPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,97}$`)
)

var errSessionType = errors.New("mcpserver: the provider session does not match the tool")

type providerInfo struct {
	label         string
	aliasHelp     string
	regionHelp    string
	region        *regexp.Regexp
	regionExample string
	console       string
	upstream      cloud.ErrorCode
	tagField      string
	tagRuleHelp   string
	checkTag      func(key, value string) error
}

var providers = map[string]providerInfo{
	cloud.ProviderAWS: {
		label:         "AWS",
		aliasHelp:     "Alias of an AWS key registered in Safe Infra",
		regionHelp:    "AWS region, for example ap-northeast-2",
		region:        regionPattern,
		regionExample: "an AWS region such as ap-northeast-2",
		console:       "the AWS console or CLI",
		upstream:      cloud.CodeUpstream,
		tagField:      "tags",
		tagRuleHelp:   "Keys are 1 to 128 characters and must not start with aws:; values are up to 256 characters.",
		checkTag:      checkAWSTag,
	},
	cloud.ProviderGCP: {
		label:         "GCP",
		aliasHelp:     "Alias of a GCP service account key registered in Safe Infra",
		regionHelp:    "GCP region, for example asia-northeast3",
		region:        gcpRegionPattern,
		regionExample: "a GCP region such as asia-northeast3",
		console:       "the Google Cloud console or gcloud CLI",
		upstream:      cloud.CodeGCPUpstream,
		tagField:      "labels",
		tagRuleHelp: "Keys start with a lowercase letter and have up to 63 lowercase letters, digits, _ and -; " +
			"values have up to 63 of the same characters.",
		checkTag: checkGCPLabel,
	},
}

type toolDef struct {
	name        string
	description string
	provider    string
	risk        Risk
	args        argKind
	idPattern   *regexp.Regexp
	run         func(ctx context.Context, s any, a toolArgs) (result any, next *cloud.PageNext, err error)
}

var tools = []toolDef{
	listTool(cloud.ProviderAWS, "aws_list_ec2_instances", "EC2 instances", cloud.Session.ListEC2Instances),
	getTool(cloud.ProviderAWS, "aws_get_ec2_instance", "EC2 instance", "instance ID, for example i-0123456789abcdef0", ec2IDPattern, cloud.Session.GetEC2Instance),
	listTool(cloud.ProviderAWS, "aws_list_s3_buckets", "S3 buckets in the region", cloud.Session.ListS3Buckets),
	getTool(cloud.ProviderAWS, "aws_get_s3_bucket", "S3 bucket in the region", "bucket name", bucketPattern, cloud.Session.GetS3Bucket),
	listTool(cloud.ProviderAWS, "aws_list_rds_instances", "RDS DB instances", cloud.Session.ListRDSInstances),
	getTool(cloud.ProviderAWS, "aws_get_rds_instance", "RDS DB instance", "DB instance identifier", rdsIDPattern, cloud.Session.GetRDSInstance),
	listTool(cloud.ProviderAWS, "aws_list_vpcs", "VPCs", cloud.Session.ListVPCs),
	getTool(cloud.ProviderAWS, "aws_get_vpc", "VPC", "VPC ID, for example vpc-0123456789abcdef0", vpcIDPattern, cloud.Session.GetVPC),
	listTool(cloud.ProviderAWS, "aws_list_subnets", "subnets", cloud.Session.ListSubnets),
	getTool(cloud.ProviderAWS, "aws_get_subnet", "subnet", "subnet ID, for example subnet-0123456789abcdef0", subnetIDPattern, cloud.Session.GetSubnet),
	listTool(cloud.ProviderAWS, "aws_list_security_groups", "security groups", cloud.Session.ListSecurityGroups),
	getTool(cloud.ProviderAWS, "aws_get_security_group", "security group", "security group ID, for example sg-0123456789abcdef0", sgIDPattern, cloud.Session.GetSecurityGroup),
	criticalTool(cloud.ProviderAWS, "aws_terminate_ec2_instance", "Terminate an EC2 instance", "instance ID", ec2IDPattern),
	criticalTool(cloud.ProviderAWS, "aws_delete_s3_bucket", "Delete an S3 bucket", "bucket name", bucketPattern),
	criticalTool(cloud.ProviderAWS, "aws_delete_rds_instance", "Delete an RDS DB instance", "DB instance identifier", rdsIDPattern),
	criticalTool(cloud.ProviderAWS, "aws_delete_security_group", "Delete a security group", "security group ID", sgIDPattern),

	tagTool(cloud.ProviderAWS, "aws_tag_ec2_instance", "EC2 instance", "instance ID", ec2IDPattern, cloud.Session.TagEC2Resource),
	tagTool(cloud.ProviderAWS, "aws_tag_s3_bucket", "S3 bucket in the region", "bucket name", bucketPattern, cloud.Session.TagS3Bucket),
	tagTool(cloud.ProviderAWS, "aws_tag_rds_instance", "RDS DB instance", "DB instance identifier", rdsIDPattern, cloud.Session.TagRDSInstance),
	tagTool(cloud.ProviderAWS, "aws_tag_vpc", "VPC", "VPC ID", vpcIDPattern, cloud.Session.TagEC2Resource),
	tagTool(cloud.ProviderAWS, "aws_tag_subnet", "subnet", "subnet ID", subnetIDPattern, cloud.Session.TagEC2Resource),
	tagTool(cloud.ProviderAWS, "aws_tag_security_group", "security group", "security group ID", sgIDPattern, cloud.Session.TagEC2Resource),
	startTool(cloud.ProviderAWS, "aws_start_ec2_instance", "EC2 instance", "instance ID", ec2IDPattern, cloud.Session.StartEC2Instance),
	criticalTool(cloud.ProviderAWS, "aws_stop_ec2_instance", "Stop an EC2 instance", "instance ID", ec2IDPattern),

	listTool(cloud.ProviderGCP, "gcp_list_instances", "Compute Engine instances in every zone of the region", cloud.GCPSession.ListInstances),
	getTool(cloud.ProviderGCP, "gcp_get_instance", "Compute Engine instance", "{zone}/{name}, for example asia-northeast3-a/web-1", gcpInstancePattern, cloud.GCPSession.GetInstance),
	listTool(cloud.ProviderGCP, "gcp_list_buckets", "Cloud Storage buckets whose location is the region", cloud.GCPSession.ListBuckets),
	getTool(cloud.ProviderGCP, "gcp_get_bucket", "Cloud Storage bucket in the region", "bucket name", gcsBucketPattern, cloud.GCPSession.GetBucket),
	listTool(cloud.ProviderGCP, "gcp_list_sql_instances", "Cloud SQL instances in the region", cloud.GCPSession.ListSQLInstances),
	getTool(cloud.ProviderGCP, "gcp_get_sql_instance", "Cloud SQL instance in the region", "instance name", gcpSQLPattern, cloud.GCPSession.GetSQLInstance),
	listTool(cloud.ProviderGCP, "gcp_list_networks", "VPC networks (global: every network, whatever the region)", cloud.GCPSession.ListNetworks),
	getTool(cloud.ProviderGCP, "gcp_get_network", "VPC network (global)", "network name", gcpNamePattern, cloud.GCPSession.GetNetwork),
	listTool(cloud.ProviderGCP, "gcp_list_firewalls", "firewall rules (global: every rule, whatever the region)", cloud.GCPSession.ListFirewalls),
	getTool(cloud.ProviderGCP, "gcp_get_firewall", "firewall rule (global)", "firewall rule name", gcpNamePattern, cloud.GCPSession.GetFirewall),
	listTool(cloud.ProviderGCP, "gcp_list_subnets", "subnets in the region", cloud.GCPSession.ListSubnets),
	getTool(cloud.ProviderGCP, "gcp_get_subnet", "subnet in the region", "subnet name", gcpNamePattern, cloud.GCPSession.GetSubnet),
	tagTool(cloud.ProviderGCP, "gcp_label_instance", "Compute Engine instance", "{zone}/{name}", gcpInstancePattern, cloud.GCPSession.LabelInstance),
	tagTool(cloud.ProviderGCP, "gcp_label_bucket", "Cloud Storage bucket in the region", "bucket name", gcsBucketPattern, cloud.GCPSession.LabelBucket),
	tagTool(cloud.ProviderGCP, "gcp_label_sql_instance", "Cloud SQL instance in the region", "instance name", gcpSQLPattern, cloud.GCPSession.LabelSQLInstance),
	startTool(cloud.ProviderGCP, "gcp_start_instance", "Compute Engine instance", "{zone}/{name}", gcpInstancePattern, cloud.GCPSession.StartInstance),
	criticalTool(cloud.ProviderGCP, "gcp_stop_instance", "Stop a Compute Engine instance", "{zone}/{name}", gcpInstancePattern),
	criticalTool(cloud.ProviderGCP, "gcp_delete_instance", "Delete a Compute Engine instance", "{zone}/{name}", gcpInstancePattern),
	criticalTool(cloud.ProviderGCP, "gcp_delete_bucket", "Delete a Cloud Storage bucket", "bucket name", gcsBucketPattern),
	criticalTool(cloud.ProviderGCP, "gcp_delete_sql_instance", "Delete a Cloud SQL instance", "instance name", gcpSQLPattern),
	criticalTool(cloud.ProviderGCP, "gcp_delete_firewall", "Delete a firewall rule", "firewall rule name", gcpNamePattern),
}

func listTool[S, T any](provider, name, what string, list func(S, context.Context, cloud.PageReq) ([]T, *cloud.PageNext, error)) toolDef {
	return toolDef{
		name: name,
		description: "List " + what + " for one registered " + providers[provider].label + " key and region. Returns {items, next_cursor}. " +
			"When next_cursor is not null, call again with it to get more; a page may have fewer items than limit.",
		provider: provider,
		risk:     RiskRead,
		args:     listArgs,
		run: func(ctx context.Context, s any, a toolArgs) (any, *cloud.PageNext, error) {
			sess, ok := s.(S)
			if !ok {
				return nil, nil, errSessionType
			}
			items, next, err := list(sess, ctx, a.page)
			if items == nil {
				items = []T{}
			}
			return items, next, err
		},
	}
}

func getTool[S, T any](provider, name, what, idHelp string, pattern *regexp.Regexp, get func(S, context.Context, string) (T, error)) toolDef {
	return toolDef{
		name:        name,
		description: "Get one " + what + " by id (" + idHelp + ") for one registered " + providers[provider].label + " key and region.",
		provider:    provider,
		risk:        RiskRead,
		args:        idArgs,
		idPattern:   pattern,
		run: func(ctx context.Context, s any, a toolArgs) (any, *cloud.PageNext, error) {
			sess, ok := s.(S)
			if !ok {
				return nil, nil, errSessionType
			}
			v, err := get(sess, ctx, a.id)
			return v, nil, err
		},
	}
}

func tagTool[S any](provider, name, what, idHelp string, pattern *regexp.Regexp, tag func(S, context.Context, string, map[string]string) (cloud.TagResult, error)) toolDef {
	p := providers[provider]
	return toolDef{
		name: name,
		description: "Add or change " + p.tagField + " on one " + what + " (id is the " + idHelp + ") for one registered " + p.label +
			" key and region. " + p.tagField + " is an object of 1 to 10 string key-value pairs. " + p.tagRuleHelp +
			" Keys that are not listed stay unchanged and nothing is deleted. Returns {id, applied, previous}; previous is null " +
			"for a key that did not exist. The call is recorded in the audit log.",
		provider:  provider,
		risk:      RiskLightWrite,
		args:      tagArgs,
		idPattern: pattern,
		run: func(ctx context.Context, s any, a toolArgs) (any, *cloud.PageNext, error) {
			sess, ok := s.(S)
			if !ok {
				return nil, nil, errSessionType
			}
			v, err := tag(sess, ctx, a.id, a.tags)
			return v, nil, err
		},
	}
}

func startTool[S any](provider, name, what, idHelp string, pattern *regexp.Regexp, start func(S, context.Context, string) (cloud.StartResult, error)) toolDef {
	return toolDef{
		name: name,
		description: "Start one stopped " + what + " (id is the " + idHelp + ") for one registered " + providers[provider].label +
			" key and region. If it is already running, nothing is called and changed is false. " +
			"Returns {id, previous_state, state, changed}. The call is recorded in the audit log.",
		provider:  provider,
		risk:      RiskLightWrite,
		args:      idArgs,
		idPattern: pattern,
		run: func(ctx context.Context, s any, a toolArgs) (any, *cloud.PageNext, error) {
			sess, ok := s.(S)
			if !ok {
				return nil, nil, errSessionType
			}
			v, err := start(sess, ctx, a.id)
			return v, nil, err
		},
	}
}

func criticalTool(provider, name, action, idHelp string, pattern *regexp.Regexp) toolDef {
	return toolDef{
		name: name,
		description: action + " (critical operation). Safe Infra MCP never runs this: it does not call " + providers[provider].label + ", " +
			"records the attempt in the audit log and returns CRITICAL_OPERATION_BLOCKED with a warning. id is the " + idHelp + ".",
		provider:  provider,
		risk:      RiskCritical,
		args:      idArgs,
		idPattern: pattern,
	}
}

func (d toolDef) tool() *mcp.Tool {
	p := providers[d.provider]
	props := map[string]any{
		"credential_alias": map[string]any{"type": "string", "description": p.aliasHelp},
		"region":           map[string]any{"type": "string", "description": p.regionHelp},
	}
	switch d.args {
	case listArgs:
		props["limit"] = map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit, "description": "Items per call (default 50)"}
		props["cursor"] = map[string]any{"type": "string", "description": "next_cursor from the previous call"}
	case tagArgs:
		props["id"] = map[string]any{"type": "string", "description": "Resource identifier"}
		props[p.tagField] = map[string]any{
			"type":                 "object",
			"additionalProperties": map[string]any{"type": "string"},
			"minProperties":        1,
			"maxProperties":        maxTags,
			"description":          "Key-value pairs to add or change. A key cannot be deleted, so null is not allowed.",
		}
	default:
		props["id"] = map[string]any{"type": "string", "description": "Resource identifier"}
	}
	// Why: no "required" list; the pipeline validates arguments so that errors come back as isError results.
	schema, _ := json.Marshal(map[string]any{"type": "object", "properties": props})
	t := &mcp.Tool{Name: d.name, Description: d.description, InputSchema: json.RawMessage(schema)}
	switch d.risk {
	case RiskRead:
		t.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
	case RiskLightWrite:
		destructive := false
		t.Annotations = &mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: true}
	default:
		destructive := true
		t.Annotations = &mcp.ToolAnnotations{DestructiveHint: &destructive}
	}
	return t
}
