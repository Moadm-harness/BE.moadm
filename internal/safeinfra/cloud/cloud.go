package cloud

import (
	"context"
	"errors"
	"time"
)

// ProviderAWS is the provider name used in credentials and the provider map.
const ProviderAWS = "aws"

// ErrCredentialNotFound is returned when the credential does not exist for the user.
var ErrCredentialNotFound = errors.New("credential not found")

// ErrCredentialUnreadable is returned when the stored secret cannot be decrypted.
var ErrCredentialUnreadable = errors.New("credential unreadable")

// Credentials is a decrypted provider key.
type Credentials struct {
	AccessKeyID     string
	SecretAccessKey string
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

// Session runs read calls in one region with one credential.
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
