package cloud

import (
	"context"
	"errors"
	"maps"
	"time"
)

// ProviderAWS is the provider name used in credentials and the provider map.
const ProviderAWS = "aws"

// ProviderGCP is the provider name of Google Cloud service account keys.
const ProviderGCP = "gcp"

// ErrCredentialNotFound is returned when the credential does not exist for the user.
var ErrCredentialNotFound = errors.New("credential not found")

// ErrCredentialUnreadable is returned when the stored secret cannot be decrypted.
var ErrCredentialUnreadable = errors.New("credential unreadable")

// Credentials is a decrypted provider key. AWS uses the access key fields, GCP uses ServiceAccountJSON.
type Credentials struct {
	AccessKeyID        string
	SecretAccessKey    string
	ServiceAccountJSON string
}

// Ref points to a stored credential row without its secret.
type Ref struct {
	ID       string
	Provider string
}

// PageReq asks for Limit items, starting Skip items after the provider page that Token starts.
type PageReq struct {
	Token string
	Skip  int
	Limit int
}

// PageNext is the position of the next page.
type PageNext struct {
	Token string
	Skip  int
}

// Provider opens sessions for one cloud provider.
type Provider interface {
	ValidateCredential(ctx context.Context, cred Credentials) (accountID string, err error)
	Open(ctx context.Context, cred Credentials, region string) (Session, error)
}

// Session runs AWS calls in one region with one credential.
type Session interface {
	ListEC2Instances(ctx context.Context, req PageReq) ([]EC2Instance, *PageNext, error)
	GetEC2Instance(ctx context.Context, id string) (EC2Instance, error)
	ListS3Buckets(ctx context.Context, req PageReq) ([]S3Bucket, *PageNext, error)
	GetS3Bucket(ctx context.Context, name string) (S3Bucket, error)
	ListRDSInstances(ctx context.Context, req PageReq) ([]RDSInstance, *PageNext, error)
	GetRDSInstance(ctx context.Context, id string) (RDSInstance, error)
	ListVPCs(ctx context.Context, req PageReq) ([]VPC, *PageNext, error)
	GetVPC(ctx context.Context, id string) (VPC, error)
	ListSubnets(ctx context.Context, req PageReq) ([]Subnet, *PageNext, error)
	GetSubnet(ctx context.Context, id string) (Subnet, error)
	ListSecurityGroups(ctx context.Context, req PageReq) ([]SecurityGroup, *PageNext, error)
	GetSecurityGroup(ctx context.Context, id string) (SecurityGroup, error)

	// Why: EC2 tags instances, VPCs, subnets and security groups with one API, so one method serves all four.
	TagEC2Resource(ctx context.Context, id string, tags map[string]string) (TagResult, error)
	TagS3Bucket(ctx context.Context, name string, tags map[string]string) (TagResult, error)
	TagRDSInstance(ctx context.Context, id string, tags map[string]string) (TagResult, error)
	StartEC2Instance(ctx context.Context, id string) (StartResult, error)
}

// GCPProvider validates GCP service account keys and opens sessions with them.
type GCPProvider interface {
	ValidateCredential(ctx context.Context, cred Credentials) (projectID string, err error)
	Open(ctx context.Context, cred Credentials, region string) (GCPSession, error)
}

// GCPSession runs calls in one GCP project and region with one service account key.
type GCPSession interface {
	ListInstances(ctx context.Context, req PageReq) ([]GCPInstance, *PageNext, error)
	GetInstance(ctx context.Context, id string) (GCPInstance, error)
	ListBuckets(ctx context.Context, req PageReq) ([]GCPBucket, *PageNext, error)
	GetBucket(ctx context.Context, name string) (GCPBucket, error)
	ListSQLInstances(ctx context.Context, req PageReq) ([]GCPSQLInstance, *PageNext, error)
	GetSQLInstance(ctx context.Context, name string) (GCPSQLInstance, error)
	ListNetworks(ctx context.Context, req PageReq) ([]GCPNetwork, *PageNext, error)
	GetNetwork(ctx context.Context, name string) (GCPNetwork, error)
	ListSubnets(ctx context.Context, req PageReq) ([]GCPSubnet, *PageNext, error)
	GetSubnet(ctx context.Context, name string) (GCPSubnet, error)
	ListFirewalls(ctx context.Context, req PageReq) ([]GCPFirewall, *PageNext, error)
	GetFirewall(ctx context.Context, name string) (GCPFirewall, error)

	LabelInstance(ctx context.Context, id string, labels map[string]string) (TagResult, error)
	LabelBucket(ctx context.Context, name string, labels map[string]string) (TagResult, error)
	LabelSQLInstance(ctx context.Context, name string, labels map[string]string) (TagResult, error)
	StartInstance(ctx context.Context, id string) (StartResult, error)
}

// ErrorCode is a fixed error code returned to MCP clients.
type ErrorCode string

const (
	CodeAuthFailed      ErrorCode = "AWS_AUTH_FAILED"
	CodeAccessDenied    ErrorCode = "AWS_ACCESS_DENIED"
	CodeThrottled       ErrorCode = "AWS_THROTTLED"
	CodeNotFound        ErrorCode = "RESOURCE_NOT_FOUND"
	CodeInvalidArgument ErrorCode = "INVALID_ARGUMENT"
	CodeUpstream        ErrorCode = "AWS_ERROR"

	CodeGCPAuthFailed   ErrorCode = "GCP_AUTH_FAILED"
	CodeGCPAccessDenied ErrorCode = "GCP_ACCESS_DENIED"
	CodeGCPThrottled    ErrorCode = "GCP_THROTTLED"
	CodeGCPUpstream     ErrorCode = "GCP_ERROR"
)

// Error is a provider error with a fixed code and a safe message.
type Error struct {
	Code    ErrorCode
	Message string
}

// Error returns the code and the message.
func (e *Error) Error() string {
	return string(e.Code) + ": " + e.Message
}

// EC2Instance is the summary of one EC2 instance.
type EC2Instance struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	State        string `json:"state"`
	InstanceType string `json:"instance_type"`
	PrivateIP    string `json:"private_ip"`
	PublicIP     string `json:"public_ip"`
	VPCID        string `json:"vpc_id"`
}

// S3Bucket is the summary of one S3 bucket.
type S3Bucket struct {
	Name      string    `json:"name"`
	Region    string    `json:"region"`
	CreatedAt time.Time `json:"created_at"`
}

// RDSInstance is the summary of one RDS instance.
type RDSInstance struct {
	ID            string `json:"id"`
	Engine        string `json:"engine"`
	Status        string `json:"status"`
	InstanceClass string `json:"instance_class"`
	Endpoint      string `json:"endpoint"`
	Port          int32  `json:"port"`
}

// VPC is the summary of one VPC.
type VPC struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CIDRBlock string `json:"cidr_block"`
	State     string `json:"state"`
	IsDefault bool   `json:"is_default"`
}

// Subnet is the summary of one subnet.
type Subnet struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	VPCID            string `json:"vpc_id"`
	CIDRBlock        string `json:"cidr_block"`
	AvailabilityZone string `json:"availability_zone"`
	State            string `json:"state"`
}

// SecurityGroup is the summary of one security group.
type SecurityGroup struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	VPCID string              `json:"vpc_id"`
	Rules []SecurityGroupRule `json:"rules"`
}

// SecurityGroupRule is one ingress or egress rule.
type SecurityGroupRule struct {
	Direction string   `json:"direction"`
	Protocol  string   `json:"protocol"`
	FromPort  int32    `json:"from_port"`
	ToPort    int32    `json:"to_port"`
	Sources   []string `json:"sources"`
}

// TagResult is the result of adding or changing tags or labels on one resource.
type TagResult struct {
	ID       string             `json:"id"`
	Applied  map[string]string  `json:"applied"`
	Previous map[string]*string `json:"previous"`
}

// NewTagResult returns the result of applying applied to a resource that had the tags current.
// Previous holds nil for a key that did not exist.
func NewTagResult(id string, current, applied map[string]string) TagResult {
	previous := make(map[string]*string, len(applied))
	for k := range applied {
		if v, ok := current[k]; ok {
			previous[k] = &v
		} else {
			previous[k] = nil
		}
	}
	return TagResult{ID: id, Applied: maps.Clone(applied), Previous: previous}
}

// MergeTags returns a copy of current with applied added or changed. No key is removed.
func MergeTags(current, applied map[string]string) map[string]string {
	out := make(map[string]string, len(current)+len(applied))
	maps.Copy(out, current)
	maps.Copy(out, applied)
	return out
}

// StartResult is the result of a start call. Changed is false when the instance was already running.
type StartResult struct {
	ID            string `json:"id"`
	PreviousState string `json:"previous_state"`
	State         string `json:"state"`
	Changed       bool   `json:"changed"`
}

// GCPInstance is the summary of one Compute Engine instance. ID is "{zone}/{name}".
type GCPInstance struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Zone        string            `json:"zone"`
	Status      string            `json:"status"`
	MachineType string            `json:"machine_type"`
	InternalIP  string            `json:"internal_ip"`
	ExternalIP  string            `json:"external_ip"`
	Network     string            `json:"network"`
	Labels      map[string]string `json:"labels"`
}

// GCPBucket is the summary of one Cloud Storage bucket. ID is the bucket name.
type GCPBucket struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Location     string            `json:"location"`
	LocationType string            `json:"location_type"`
	StorageClass string            `json:"storage_class"`
	CreatedAt    time.Time         `json:"created_at"`
	Labels       map[string]string `json:"labels"`
}

// GCPSQLInstance is the summary of one Cloud SQL instance. ID is the instance name.
type GCPSQLInstance struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	DatabaseVersion string            `json:"database_version"`
	State           string            `json:"state"`
	Tier            string            `json:"tier"`
	Region          string            `json:"region"`
	Zone            string            `json:"zone"`
	IPAddresses     []GCPIPAddress    `json:"ip_addresses"`
	Labels          map[string]string `json:"labels"`
}

// GCPIPAddress is one IP address of a Cloud SQL instance.
type GCPIPAddress struct {
	Type    string `json:"type"`
	Address string `json:"address"`
}

// GCPNetwork is the summary of one VPC network. ID is the network name.
type GCPNetwork struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	AutoCreateSubnetworks bool   `json:"auto_create_subnetworks"`
	RoutingMode           string `json:"routing_mode"`
	MTU                   int64  `json:"mtu"`
	SubnetCount           int    `json:"subnet_count"`
}

// GCPSubnet is the summary of one subnet. ID is the subnet name.
type GCPSubnet struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Network               string `json:"network"`
	Region                string `json:"region"`
	IPCIDRRange           string `json:"ip_cidr_range"`
	GatewayAddress        string `json:"gateway_address"`
	PrivateIPGoogleAccess bool   `json:"private_ip_google_access"`
}

// GCPFirewall is the summary of one firewall rule. ID is the rule name.
type GCPFirewall struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Network           string            `json:"network"`
	Direction         string            `json:"direction"`
	Priority          int64             `json:"priority"`
	Disabled          bool              `json:"disabled"`
	SourceRanges      []string          `json:"source_ranges"`
	DestinationRanges []string          `json:"destination_ranges"`
	TargetTags        []string          `json:"target_tags"`
	Allowed           []GCPFirewallRule `json:"allowed"`
	Denied            []GCPFirewallRule `json:"denied"`
}

// GCPFirewallRule is one protocol and its ports in a firewall rule.
type GCPFirewallRule struct {
	Protocol string   `json:"protocol"`
	Ports    []string `json:"ports"`
}
