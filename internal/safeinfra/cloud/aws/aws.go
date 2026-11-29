package aws

import (
	"context"
	"errors"
	"time"

	sdkaws "github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const (
	requestTimeout   = 15 * time.Second
	maxAttempts      = 3
	validationRegion = "us-east-1"
)

var errNotImplemented = errors.New("not implemented")

// STSAPI is the STS call used to validate a key.
type STSAPI interface {
	GetCallerIdentity(ctx context.Context, in *sts.GetCallerIdentityInput, optFns ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error)
}

// EC2API is the EC2 calls used by a session.
type EC2API interface {
	DescribeInstances(ctx context.Context, in *ec2.DescribeInstancesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
	DescribeVpcs(ctx context.Context, in *ec2.DescribeVpcsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error)
	DescribeSubnets(ctx context.Context, in *ec2.DescribeSubnetsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error)
	DescribeSecurityGroups(ctx context.Context, in *ec2.DescribeSecurityGroupsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
}

// S3API is the S3 calls used by a session.
type S3API interface {
	ListBuckets(ctx context.Context, in *s3.ListBucketsInput, optFns ...func(*s3.Options)) (*s3.ListBucketsOutput, error)
	GetBucketLocation(ctx context.Context, in *s3.GetBucketLocationInput, optFns ...func(*s3.Options)) (*s3.GetBucketLocationOutput, error)
	HeadBucket(ctx context.Context, in *s3.HeadBucketInput, optFns ...func(*s3.Options)) (*s3.HeadBucketOutput, error)
}

// RDSAPI is the RDS call used by a session.
type RDSAPI interface {
	DescribeDBInstances(ctx context.Context, in *rds.DescribeDBInstancesInput, optFns ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error)
}

// Clients is the set of SDK clients for one credential and region.
type Clients struct {
	STS STSAPI
	EC2 EC2API
	S3  S3API
	RDS RDSAPI
}

// ClientFactory builds the SDK clients for one credential and region.
type ClientFactory func(cred cloud.Credentials, region string) Clients

// Provider is the AWS implementation of cloud.Provider.
type Provider struct {
	factory ClientFactory
}

var _ cloud.Provider = (*Provider)(nil)

// NewProvider returns a Provider that builds clients with factory. A nil factory means the real SDK clients.
func NewProvider(factory ClientFactory) *Provider {
	if factory == nil {
		factory = sdkClients
	}
	return &Provider{factory: factory}
}

// ValidateCredential checks the key with STS and returns the AWS account ID.
func (p *Provider) ValidateCredential(ctx context.Context, cred cloud.Credentials) (string, error) {
	c := p.factory(cred, validationRegion)
	out, err := c.STS.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", toCloudError(err)
	}
	return sdkaws.ToString(out.Account), nil
}

// Open returns a read session for one region.
func (p *Provider) Open(ctx context.Context, cred cloud.Credentials, region string) (cloud.Session, error) {
	return nil, errNotImplemented
}

// Why: one shared HTTP client keeps connection reuse while every client gets its own static key.
var sharedHTTPClient = awshttp.NewBuildableClient().WithTimeout(requestTimeout)

func sdkClients(cred cloud.Credentials, region string) Clients {
	cfg := sdkaws.Config{
		Region: region,
		Credentials: sdkaws.CredentialsProviderFunc(func(context.Context) (sdkaws.Credentials, error) {
			return sdkaws.Credentials{AccessKeyID: cred.AccessKeyID, SecretAccessKey: cred.SecretAccessKey, Source: "safeinfra"}, nil
		}),
		HTTPClient:       sharedHTTPClient,
		RetryMaxAttempts: maxAttempts,
	}
	return Clients{
		STS: sts.NewFromConfig(cfg),
		EC2: ec2.NewFromConfig(cfg),
		S3:  s3.NewFromConfig(cfg),
		RDS: rds.NewFromConfig(cfg),
	}
}
