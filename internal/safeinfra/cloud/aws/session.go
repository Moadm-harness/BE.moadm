package aws

import (
	"context"
	"fmt"

	sdkaws "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const maxFieldLength = 256

type session struct {
	region string
	c      Clients
}

var _ cloud.Session = (*session)(nil)

func (s *session) notFound(kind, id string) error {
	return &cloud.Error{Code: cloud.CodeNotFound, Message: fmt.Sprintf("%s %s does not exist in %s", kind, id, s.region)}
}

func (s *session) ListEC2Instances(ctx context.Context, req cloud.PageReq) ([]cloud.EC2Instance, *cloud.PageNext, error) {
	return page(ctx, req, ec2PageSize, func(ctx context.Context, token string, size int32) ([]cloud.EC2Instance, string, error) {
		out, err := s.c.EC2.DescribeInstances(ctx, &ec2.DescribeInstancesInput{NextToken: optional(token), MaxResults: &size})
		if err != nil {
			return nil, "", err
		}
		return ec2Instances(out.Reservations), sdkaws.ToString(out.NextToken), nil
	})
}

func (s *session) GetEC2Instance(ctx context.Context, id string) (cloud.EC2Instance, error) {
	out, err := s.c.EC2.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		return cloud.EC2Instance{}, toCloudError(err)
	}
	for _, inst := range ec2Instances(out.Reservations) {
		if inst.ID == id {
			return inst, nil
		}
	}
	return cloud.EC2Instance{}, s.notFound("EC2 instance", id)
}

func (s *session) ListS3Buckets(ctx context.Context, req cloud.PageReq) ([]cloud.S3Bucket, *cloud.PageNext, error) {
	return page(ctx, req, s3PageSize, func(ctx context.Context, token string, size int32) ([]cloud.S3Bucket, string, error) {
		out, err := s.c.S3.ListBuckets(ctx, &s3.ListBucketsInput{BucketRegion: &s.region, ContinuationToken: optional(token), MaxBuckets: &size})
		if err != nil {
			return nil, "", err
		}
		return s.buckets(out.Buckets), sdkaws.ToString(out.ContinuationToken), nil
	})
}

// GetS3Bucket finds the bucket by exact name among the buckets of this region. A bucket that is in
// another region is reported as not found.
func (s *session) GetS3Bucket(ctx context.Context, name string) (cloud.S3Bucket, error) {
	var token string
	for range maxPagesPerCall {
		out, err := s.c.S3.ListBuckets(ctx, &s3.ListBucketsInput{Prefix: &name, BucketRegion: &s.region, ContinuationToken: optional(token)})
		if err != nil {
			return cloud.S3Bucket{}, toCloudError(err)
		}
		for _, b := range s.buckets(out.Buckets) {
			if b.Name == name {
				return b, nil
			}
		}
		if token = sdkaws.ToString(out.ContinuationToken); token == "" {
			break
		}
	}
	return cloud.S3Bucket{}, s.notFound("S3 bucket", name)
}

func (s *session) ListRDSInstances(ctx context.Context, req cloud.PageReq) ([]cloud.RDSInstance, *cloud.PageNext, error) {
	return page(ctx, req, rdsPageSize, func(ctx context.Context, token string, size int32) ([]cloud.RDSInstance, string, error) {
		out, err := s.c.RDS.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{Marker: optional(token), MaxRecords: &size})
		if err != nil {
			return nil, "", err
		}
		return convert(out.DBInstances, rdsInstance), sdkaws.ToString(out.Marker), nil
	})
}

func (s *session) GetRDSInstance(ctx context.Context, id string) (cloud.RDSInstance, error) {
	out, err := s.c.RDS.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: &id})
	if err != nil {
		return cloud.RDSInstance{}, toCloudError(err)
	}
	for _, db := range out.DBInstances {
		if sdkaws.ToString(db.DBInstanceIdentifier) == id {
			return rdsInstance(db), nil
		}
	}
	return cloud.RDSInstance{}, s.notFound("RDS instance", id)
}

func (s *session) ListVPCs(ctx context.Context, req cloud.PageReq) ([]cloud.VPC, *cloud.PageNext, error) {
	return page(ctx, req, ec2PageSize, func(ctx context.Context, token string, size int32) ([]cloud.VPC, string, error) {
		out, err := s.c.EC2.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{NextToken: optional(token), MaxResults: &size})
		if err != nil {
			return nil, "", err
		}
		return convert(out.Vpcs, vpc), sdkaws.ToString(out.NextToken), nil
	})
}

func (s *session) GetVPC(ctx context.Context, id string) (cloud.VPC, error) {
	out, err := s.c.EC2.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{VpcIds: []string{id}})
	if err != nil {
		return cloud.VPC{}, toCloudError(err)
	}
	for _, v := range out.Vpcs {
		if sdkaws.ToString(v.VpcId) == id {
			return vpc(v), nil
		}
	}
	return cloud.VPC{}, s.notFound("VPC", id)
}

func (s *session) ListSubnets(ctx context.Context, req cloud.PageReq) ([]cloud.Subnet, *cloud.PageNext, error) {
	return page(ctx, req, ec2PageSize, func(ctx context.Context, token string, size int32) ([]cloud.Subnet, string, error) {
		out, err := s.c.EC2.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{NextToken: optional(token), MaxResults: &size})
		if err != nil {
			return nil, "", err
		}
		return convert(out.Subnets, subnet), sdkaws.ToString(out.NextToken), nil
	})
}

func (s *session) GetSubnet(ctx context.Context, id string) (cloud.Subnet, error) {
	out, err := s.c.EC2.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{SubnetIds: []string{id}})
	if err != nil {
		return cloud.Subnet{}, toCloudError(err)
	}
	for _, sn := range out.Subnets {
		if sdkaws.ToString(sn.SubnetId) == id {
			return subnet(sn), nil
		}
	}
	return cloud.Subnet{}, s.notFound("subnet", id)
}

func (s *session) ListSecurityGroups(ctx context.Context, req cloud.PageReq) ([]cloud.SecurityGroup, *cloud.PageNext, error) {
	return page(ctx, req, ec2PageSize, func(ctx context.Context, token string, size int32) ([]cloud.SecurityGroup, string, error) {
		out, err := s.c.EC2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{NextToken: optional(token), MaxResults: &size})
		if err != nil {
			return nil, "", err
		}
		return convert(out.SecurityGroups, securityGroup), sdkaws.ToString(out.NextToken), nil
	})
}

func (s *session) GetSecurityGroup(ctx context.Context, id string) (cloud.SecurityGroup, error) {
	out, err := s.c.EC2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{id}})
	if err != nil {
		return cloud.SecurityGroup{}, toCloudError(err)
	}
	for _, g := range out.SecurityGroups {
		if sdkaws.ToString(g.GroupId) == id {
			return securityGroup(g), nil
		}
	}
	return cloud.SecurityGroup{}, s.notFound("security group", id)
}

func (s *session) buckets(in []s3types.Bucket) []cloud.S3Bucket {
	out := make([]cloud.S3Bucket, 0, len(in))
	for _, b := range in {
		region := s.region
		if b.BucketRegion != nil {
			region = normalizeRegion(*b.BucketRegion)
		}
		if region != s.region {
			continue
		}
		out = append(out, cloud.S3Bucket{Name: str(b.Name), Region: region, CreatedAt: sdkaws.ToTime(b.CreationDate).UTC()})
	}
	return out
}

// Why: S3 location values use "" for us-east-1 and the legacy "EU" for eu-west-1.
func normalizeRegion(v string) string {
	switch v {
	case "":
		return "us-east-1"
	case "EU":
		return "eu-west-1"
	default:
		return v
	}
}

func convert[S, T any](in []S, f func(S) T) []T {
	out := make([]T, 0, len(in))
	for _, v := range in {
		out = append(out, f(v))
	}
	return out
}

func str(p *string) string {
	return clip(sdkaws.ToString(p), maxFieldLength)
}

func nameTag(tags []ec2types.Tag) string {
	for _, t := range tags {
		if sdkaws.ToString(t.Key) == "Name" {
			return str(t.Value)
		}
	}
	return ""
}

func ec2Instances(reservations []ec2types.Reservation) []cloud.EC2Instance {
	var out []cloud.EC2Instance
	for _, r := range reservations {
		for _, i := range r.Instances {
			inst := cloud.EC2Instance{
				ID:           str(i.InstanceId),
				Name:         nameTag(i.Tags),
				InstanceType: clip(string(i.InstanceType), maxFieldLength),
				PrivateIP:    str(i.PrivateIpAddress),
				PublicIP:     str(i.PublicIpAddress),
				VPCID:        str(i.VpcId),
			}
			if i.State != nil {
				inst.State = clip(string(i.State.Name), maxFieldLength)
			}
			out = append(out, inst)
		}
	}
	return out
}

func rdsInstance(db rdstypes.DBInstance) cloud.RDSInstance {
	r := cloud.RDSInstance{
		ID:            str(db.DBInstanceIdentifier),
		Engine:        str(db.Engine),
		Status:        str(db.DBInstanceStatus),
		InstanceClass: str(db.DBInstanceClass),
	}
	if db.Endpoint != nil {
		r.Endpoint = str(db.Endpoint.Address)
		r.Port = sdkaws.ToInt32(db.Endpoint.Port)
	}
	return r
}

func vpc(v ec2types.Vpc) cloud.VPC {
	return cloud.VPC{
		ID:        str(v.VpcId),
		Name:      nameTag(v.Tags),
		CIDRBlock: str(v.CidrBlock),
		State:     clip(string(v.State), maxFieldLength),
		IsDefault: sdkaws.ToBool(v.IsDefault),
	}
}

func subnet(sn ec2types.Subnet) cloud.Subnet {
	return cloud.Subnet{
		ID:               str(sn.SubnetId),
		Name:             nameTag(sn.Tags),
		VPCID:            str(sn.VpcId),
		CIDRBlock:        str(sn.CidrBlock),
		AvailabilityZone: str(sn.AvailabilityZone),
		State:            clip(string(sn.State), maxFieldLength),
	}
}

func securityGroup(g ec2types.SecurityGroup) cloud.SecurityGroup {
	rules := make([]cloud.SecurityGroupRule, 0, len(g.IpPermissions)+len(g.IpPermissionsEgress))
	rules = appendRules(rules, "ingress", g.IpPermissions)
	rules = appendRules(rules, "egress", g.IpPermissionsEgress)
	return cloud.SecurityGroup{ID: str(g.GroupId), Name: str(g.GroupName), VPCID: str(g.VpcId), Rules: rules}
}

func appendRules(rules []cloud.SecurityGroupRule, direction string, perms []ec2types.IpPermission) []cloud.SecurityGroupRule {
	for _, p := range perms {
		sources := []string{}
		for _, r := range p.IpRanges {
			sources = append(sources, str(r.CidrIp))
		}
		for _, r := range p.Ipv6Ranges {
			sources = append(sources, str(r.CidrIpv6))
		}
		for _, r := range p.PrefixListIds {
			sources = append(sources, str(r.PrefixListId))
		}
		for _, r := range p.UserIdGroupPairs {
			sources = append(sources, str(r.GroupId))
		}
		rules = append(rules, cloud.SecurityGroupRule{
			Direction: direction,
			Protocol:  str(p.IpProtocol),
			FromPort:  sdkaws.ToInt32(p.FromPort),
			ToPort:    sdkaws.ToInt32(p.ToPort),
			Sources:   sources,
		})
	}
	return rules
}
