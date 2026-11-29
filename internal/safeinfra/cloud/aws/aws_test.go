package aws_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	sdkaws "github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	awsprovider "github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud/aws"
)

const (
	testRegion = "ap-northeast-2"
	testSecret = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	requestID  = "req-0123456789"
)

var testCred = cloud.Credentials{AccessKeyID: "AKIAIOSFODNN7EXAMPLE", SecretAccessKey: testSecret}

// The mocks return errors in the same wrapping as the real SDK:
// OperationError -> awshttp.ResponseError -> smithyhttp.ResponseError -> API error.
func wrapAPIError(service, op string, status int, apiErr error) error {
	return &smithy.OperationError{
		ServiceID:     service,
		OperationName: op,
		Err: &awshttp.ResponseError{
			ResponseError: &smithyhttp.ResponseError{
				Response: &smithyhttp.Response{Response: &http.Response{StatusCode: status, Header: http.Header{}}},
				Err:      apiErr,
			},
			RequestID: requestID,
		},
	}
}

func apiError(service, op string, status int, code, msg string) error {
	return wrapAPIError(service, op, status, &smithy.GenericAPIError{Code: code, Message: msg})
}

// pageRange applies NextToken/MaxResults paging the way AWS does, including
// the provider minimum and maximum page sizes.
func pageRange(service, op string, total int, token *string, max *int32, minSize, maxSize int32) (int, int, *string, error) {
	start := 0
	if token != nil && *token != "" {
		n, err := strconv.Atoi(*token)
		if err != nil || n < 0 || n > total {
			return 0, 0, nil, apiError(service, op, 400, "InvalidParameterValue", "invalid pagination token")
		}
		start = n
	}
	size := maxSize
	if max != nil {
		if *max < minSize || *max > maxSize {
			return 0, 0, nil, apiError(service, op, 400, "InvalidParameterValue",
				fmt.Sprintf("page size %d is out of range [%d, %d]", *max, minSize, maxSize))
		}
		size = *max
	}
	end := min(start+int(size), total)
	var next *string
	if end < total {
		next = sdkaws.String(strconv.Itoa(end))
	}
	return start, end, next, nil
}

func pickByID[T any](all []T, ids []string, idOf func(T) string) ([]T, string) {
	var out []T
	for _, id := range ids {
		found := false
		for _, item := range all {
			if idOf(item) == id {
				out = append(out, item)
				found = true
				break
			}
		}
		if !found {
			return nil, id
		}
	}
	return out, ""
}

func nameTag(name string) []ec2types.Tag {
	return []ec2types.Tag{{Key: sdkaws.String("Name"), Value: sdkaws.String(name)}}
}

type ec2Mock struct {
	// Embedded so the mock still compiles if Green adds methods; an unexpected call panics.
	awsprovider.EC2API

	mu        sync.Mutex
	instances []ec2types.Instance
	vpcs      []ec2types.Vpc
	subnets   []ec2types.Subnet
	groups    []ec2types.SecurityGroup
	err       error
}

func (m *ec2Mock) DescribeInstances(_ context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	var page []ec2types.Instance
	var next *string
	if len(in.InstanceIds) > 0 {
		found, missing := pickByID(m.instances, in.InstanceIds, func(i ec2types.Instance) string { return sdkaws.ToString(i.InstanceId) })
		if missing != "" {
			return nil, apiError("EC2", "DescribeInstances", 400, "InvalidInstanceID.NotFound",
				fmt.Sprintf("The instance ID '%s' does not exist", missing))
		}
		page = found
	} else {
		start, end, tok, err := pageRange("EC2", "DescribeInstances", len(m.instances), in.NextToken, in.MaxResults, 5, 1000)
		if err != nil {
			return nil, err
		}
		page, next = m.instances[start:end], tok
	}
	out := &ec2.DescribeInstancesOutput{NextToken: next}
	for _, inst := range page {
		out.Reservations = append(out.Reservations, ec2types.Reservation{Instances: []ec2types.Instance{inst}})
	}
	return out, nil
}

func (m *ec2Mock) DescribeVpcs(_ context.Context, in *ec2.DescribeVpcsInput, _ ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	if len(in.VpcIds) > 0 {
		found, missing := pickByID(m.vpcs, in.VpcIds, func(v ec2types.Vpc) string { return sdkaws.ToString(v.VpcId) })
		if missing != "" {
			return nil, apiError("EC2", "DescribeVpcs", 400, "InvalidVpcID.NotFound", fmt.Sprintf("The vpc ID '%s' does not exist", missing))
		}
		return &ec2.DescribeVpcsOutput{Vpcs: found}, nil
	}
	start, end, next, err := pageRange("EC2", "DescribeVpcs", len(m.vpcs), in.NextToken, in.MaxResults, 5, 1000)
	if err != nil {
		return nil, err
	}
	return &ec2.DescribeVpcsOutput{Vpcs: m.vpcs[start:end], NextToken: next}, nil
}

func (m *ec2Mock) DescribeSubnets(_ context.Context, in *ec2.DescribeSubnetsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	if len(in.SubnetIds) > 0 {
		found, missing := pickByID(m.subnets, in.SubnetIds, func(s ec2types.Subnet) string { return sdkaws.ToString(s.SubnetId) })
		if missing != "" {
			return nil, apiError("EC2", "DescribeSubnets", 400, "InvalidSubnetID.NotFound", fmt.Sprintf("The subnet ID '%s' does not exist", missing))
		}
		return &ec2.DescribeSubnetsOutput{Subnets: found}, nil
	}
	start, end, next, err := pageRange("EC2", "DescribeSubnets", len(m.subnets), in.NextToken, in.MaxResults, 5, 1000)
	if err != nil {
		return nil, err
	}
	return &ec2.DescribeSubnetsOutput{Subnets: m.subnets[start:end], NextToken: next}, nil
}

func (m *ec2Mock) DescribeSecurityGroups(_ context.Context, in *ec2.DescribeSecurityGroupsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	if len(in.GroupIds) > 0 {
		found, missing := pickByID(m.groups, in.GroupIds, func(g ec2types.SecurityGroup) string { return sdkaws.ToString(g.GroupId) })
		if missing != "" {
			return nil, apiError("EC2", "DescribeSecurityGroups", 400, "InvalidGroup.NotFound", fmt.Sprintf("The security group '%s' does not exist", missing))
		}
		return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: found}, nil
	}
	start, end, next, err := pageRange("EC2", "DescribeSecurityGroups", len(m.groups), in.NextToken, in.MaxResults, 5, 1000)
	if err != nil {
		return nil, err
	}
	return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: m.groups[start:end], NextToken: next}, nil
}

type rdsMock struct {
	awsprovider.RDSAPI

	mu        sync.Mutex
	instances []rdstypes.DBInstance
	err       error
}

func (m *rdsMock) DescribeDBInstances(_ context.Context, in *rds.DescribeDBInstancesInput, _ ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	if id := sdkaws.ToString(in.DBInstanceIdentifier); id != "" {
		found, missing := pickByID(m.instances, []string{id}, func(d rdstypes.DBInstance) string { return sdkaws.ToString(d.DBInstanceIdentifier) })
		if missing != "" {
			return nil, wrapAPIError("RDS", "DescribeDBInstances", 404,
				&rdstypes.DBInstanceNotFoundFault{Message: sdkaws.String("DBInstance " + id + " not found.")})
		}
		return &rds.DescribeDBInstancesOutput{DBInstances: found}, nil
	}
	start, end, next, err := pageRange("RDS", "DescribeDBInstances", len(m.instances), in.Marker, in.MaxRecords, 20, 100)
	if err != nil {
		return nil, err
	}
	return &rds.DescribeDBInstancesOutput{DBInstances: m.instances[start:end], Marker: next}, nil
}

type s3Bucket struct {
	name     string
	region   string
	location string
	created  time.Time
}

type s3Mock struct {
	awsprovider.S3API

	mu      sync.Mutex
	buckets []s3Bucket
	err     error
}

func (m *s3Mock) find(name string) (s3Bucket, bool) {
	for _, b := range m.buckets {
		if b.name == name {
			return b, true
		}
	}
	return s3Bucket{}, false
}

func (m *s3Mock) ListBuckets(_ context.Context, in *s3.ListBucketsInput, _ ...func(*s3.Options)) (*s3.ListBucketsOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	var matched []s3Bucket
	for _, b := range m.buckets {
		if r := sdkaws.ToString(in.BucketRegion); r != "" && r != b.region {
			continue
		}
		if p := sdkaws.ToString(in.Prefix); p != "" && !strings.HasPrefix(b.name, p) {
			continue
		}
		matched = append(matched, b)
	}
	start, end, next, err := pageRange("S3", "ListBuckets", len(matched), in.ContinuationToken, in.MaxBuckets, 1, 10000)
	if err != nil {
		return nil, err
	}
	out := &s3.ListBucketsOutput{ContinuationToken: next}
	for _, b := range matched[start:end] {
		out.Buckets = append(out.Buckets, s3types.Bucket{
			Name:         sdkaws.String(b.name),
			BucketRegion: sdkaws.String(b.region),
			CreationDate: sdkaws.Time(b.created),
		})
	}
	return out, nil
}

func (m *s3Mock) GetBucketLocation(_ context.Context, in *s3.GetBucketLocationInput, _ ...func(*s3.Options)) (*s3.GetBucketLocationOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	b, ok := m.find(sdkaws.ToString(in.Bucket))
	if !ok {
		return nil, wrapAPIError("S3", "GetBucketLocation", 404, &s3types.NoSuchBucket{Message: sdkaws.String("The specified bucket does not exist")})
	}
	return &s3.GetBucketLocationOutput{LocationConstraint: s3types.BucketLocationConstraint(b.location)}, nil
}

func (m *s3Mock) HeadBucket(_ context.Context, in *s3.HeadBucketInput, _ ...func(*s3.Options)) (*s3.HeadBucketOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	b, ok := m.find(sdkaws.ToString(in.Bucket))
	if !ok {
		return nil, wrapAPIError("S3", "HeadBucket", 404, &s3types.NotFound{Message: sdkaws.String("Not Found")})
	}
	return &s3.HeadBucketOutput{BucketRegion: sdkaws.String(b.region)}, nil
}

func openSession(t *testing.T, region string, clients awsprovider.Clients) cloud.Session {
	t.Helper()
	p := awsprovider.NewProvider(func(cloud.Credentials, string) awsprovider.Clients { return clients })
	s, err := p.Open(context.Background(), testCred, region)
	if err != nil {
		t.Fatalf("Open(%q) error = %v", region, err)
	}
	if s == nil {
		t.Fatalf("Open(%q) returned a nil session", region)
	}
	return s
}

func ec2Instances(n int) []ec2types.Instance {
	out := make([]ec2types.Instance, n)
	for i := range out {
		out[i] = ec2types.Instance{
			InstanceId:   sdkaws.String(fmt.Sprintf("i-%017x", i+1)),
			InstanceType: ec2types.InstanceTypeT3Micro,
			State:        &ec2types.InstanceState{Name: ec2types.InstanceStateNameRunning},
			VpcId:        sdkaws.String("vpc-0000000a"),
			Tags:         nameTag(fmt.Sprintf("web-%d", i+1)),
		}
	}
	return out
}

func rdsInstances(n int) []rdstypes.DBInstance {
	out := make([]rdstypes.DBInstance, n)
	for i := range out {
		out[i] = rdstypes.DBInstance{
			DBInstanceIdentifier: sdkaws.String(fmt.Sprintf("db-%03d", i)),
			Engine:               sdkaws.String("postgres"),
			DBInstanceStatus:     sdkaws.String("available"),
			DBInstanceClass:      sdkaws.String("db.t3.micro"),
		}
	}
	return out
}

func ec2IDs(items []cloud.EC2Instance) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func rdsIDs(items []cloud.RDSInstance) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

type lister func(context.Context, cloud.PageReq) ([]string, *cloud.PageNext, error)

// readAll follows PageNext until it is nil and returns every page.
func readAll(t *testing.T, list lister, limit int) [][]string {
	t.Helper()
	var pages [][]string
	req := cloud.PageReq{Limit: limit}
	for range 50 {
		ids, next, err := list(context.Background(), req)
		if err != nil {
			t.Fatalf("list(%+v) error = %v", req, err)
		}
		pages = append(pages, ids)
		if next == nil {
			return pages
		}
		req = cloud.PageReq{Token: next.Token, Skip: next.Skip, Limit: limit}
	}
	t.Fatalf("list did not finish in 50 calls; pages=%v", pages)
	return nil
}

func flatten(pages [][]string) []string {
	var out []string
	for _, p := range pages {
		out = append(out, p...)
	}
	return out
}

func pageSizes(pages [][]string) []int {
	out := make([]int, len(pages))
	for i, p := range pages {
		out[i] = len(p)
	}
	return out
}

func TestSessionList_AC14(t *testing.T) {
	t.Run("EC2 목록은 limit만큼 채우고 next로 끝까지 이어진다", func(t *testing.T) {
		instances := ec2Instances(120)
		s := openSession(t, testRegion, awsprovider.Clients{EC2: &ec2Mock{instances: instances}})
		pages := readAll(t, func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
			items, next, err := s.ListEC2Instances(ctx, r)
			return ec2IDs(items), next, err
		}, 50)
		if got, want := pageSizes(pages), []int{50, 50, 20}; !reflect.DeepEqual(got, want) {
			t.Fatalf("page sizes = %v, want %v", got, want)
		}
		want := make([]string, len(instances))
		for i, inst := range instances {
			want[i] = sdkaws.ToString(inst.InstanceId)
		}
		if got := flatten(pages); !reflect.DeepEqual(got, want) {
			t.Fatalf("ids across pages = %v, want %v", got, want)
		}
	})

	t.Run("provider 최소 페이지보다 작은 limit은 같은 페이지를 다시 읽고 건너뛴다", func(t *testing.T) {
		instances := ec2Instances(7)
		s := openSession(t, testRegion, awsprovider.Clients{EC2: &ec2Mock{instances: instances}})
		pages := readAll(t, func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
			items, next, err := s.ListEC2Instances(ctx, r)
			return ec2IDs(items), next, err
		}, 2)
		if got, want := pageSizes(pages), []int{2, 2, 2, 1}; !reflect.DeepEqual(got, want) {
			t.Fatalf("page sizes = %v, want %v", got, want)
		}
		var want []string
		for _, inst := range instances {
			want = append(want, sdkaws.ToString(inst.InstanceId))
		}
		if got := flatten(pages); !reflect.DeepEqual(got, want) {
			t.Fatalf("ids across pages = %v, want %v", got, want)
		}
	})

	t.Run("skip이 provider 페이지 길이를 넘으면 남은 skip을 다음 페이지로 넘긴다", func(t *testing.T) {
		s := openSession(t, testRegion, awsprovider.Clients{RDS: &rdsMock{instances: rdsInstances(300)}})
		items, next, err := s.ListRDSInstances(context.Background(), cloud.PageReq{Skip: 150, Limit: 10})
		if err != nil {
			t.Fatalf("ListRDSInstances error = %v", err)
		}
		var want []string
		for i := 150; i < 160; i++ {
			want = append(want, fmt.Sprintf("db-%03d", i))
		}
		if got := rdsIDs(items); !reflect.DeepEqual(got, want) {
			t.Fatalf("ids = %v, want %v", got, want)
		}
		if next == nil {
			t.Fatal("next = nil, want the position of db-160")
		}
		items, _, err = s.ListRDSInstances(context.Background(), cloud.PageReq{Token: next.Token, Skip: next.Skip, Limit: 10})
		if err != nil {
			t.Fatalf("ListRDSInstances(next) error = %v", err)
		}
		if got := rdsIDs(items); len(got) == 0 || got[0] != "db-160" {
			t.Fatalf("next page ids = %v, want to start at db-160", got)
		}
	})

	t.Run("skip이 남은 항목보다 크고 다음 토큰이 없으면 빈 결과와 nil next", func(t *testing.T) {
		s := openSession(t, testRegion, awsprovider.Clients{EC2: &ec2Mock{instances: ec2Instances(7)}})
		items, next, err := s.ListEC2Instances(context.Background(), cloud.PageReq{Skip: 10, Limit: 2})
		if err != nil {
			t.Fatalf("ListEC2Instances error = %v", err)
		}
		if len(items) != 0 || next != nil {
			t.Fatalf("items = %v, next = %+v; want empty and nil", ec2IDs(items), next)
		}
	})

	t.Run("VPC·서브넷·보안 그룹·RDS 목록도 끝까지 이어진다", func(t *testing.T) {
		vpcs := []ec2types.Vpc{{VpcId: sdkaws.String("vpc-0000000a")}, {VpcId: sdkaws.String("vpc-0000000b")}, {VpcId: sdkaws.String("vpc-0000000c")}}
		subnets := []ec2types.Subnet{{SubnetId: sdkaws.String("subnet-0000000a")}, {SubnetId: sdkaws.String("subnet-0000000b")}, {SubnetId: sdkaws.String("subnet-0000000c")}}
		groups := []ec2types.SecurityGroup{{GroupId: sdkaws.String("sg-0000000a")}, {GroupId: sdkaws.String("sg-0000000b")}, {GroupId: sdkaws.String("sg-0000000c")}}
		s := openSession(t, testRegion, awsprovider.Clients{
			EC2: &ec2Mock{vpcs: vpcs, subnets: subnets, groups: groups},
			RDS: &rdsMock{instances: rdsInstances(3)},
		})
		cases := []struct {
			name string
			list lister
			want []string
		}{
			{"VPC", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
				items, next, err := s.ListVPCs(ctx, r)
				ids := make([]string, len(items))
				for i, it := range items {
					ids[i] = it.ID
				}
				return ids, next, err
			}, []string{"vpc-0000000a", "vpc-0000000b", "vpc-0000000c"}},
			{"서브넷", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
				items, next, err := s.ListSubnets(ctx, r)
				ids := make([]string, len(items))
				for i, it := range items {
					ids[i] = it.ID
				}
				return ids, next, err
			}, []string{"subnet-0000000a", "subnet-0000000b", "subnet-0000000c"}},
			{"보안 그룹", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
				items, next, err := s.ListSecurityGroups(ctx, r)
				ids := make([]string, len(items))
				for i, it := range items {
					ids[i] = it.ID
				}
				return ids, next, err
			}, []string{"sg-0000000a", "sg-0000000b", "sg-0000000c"}},
			{"RDS", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
				items, next, err := s.ListRDSInstances(ctx, r)
				return rdsIDs(items), next, err
			}, []string{"db-000", "db-001", "db-002"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				pages := readAll(t, tc.list, 2)
				if got := pageSizes(pages); !reflect.DeepEqual(got, []int{2, 1}) {
					t.Fatalf("page sizes = %v, want [2 1]", got)
				}
				if got := flatten(pages); !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("ids = %v, want %v", got, tc.want)
				}
			})
		}
	})

	t.Run("S3 목록은 요청 region의 버킷만 돌려준다", func(t *testing.T) {
		created := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		buckets := []s3Bucket{
			{name: "eu-legacy", region: "eu-west-1", location: "EU", created: created},
			{name: "seoul-a", region: "ap-northeast-2", location: "ap-northeast-2", created: created},
			{name: "seoul-b", region: "ap-northeast-2", location: "ap-northeast-2", created: created},
			{name: "virginia-a", region: "us-east-1", location: "", created: created},
		}
		cases := []struct {
			region string
			want   []string
		}{
			{"ap-northeast-2", []string{"seoul-a", "seoul-b"}},
			{"us-east-1", []string{"virginia-a"}},
			{"eu-west-1", []string{"eu-legacy"}},
		}
		for _, tc := range cases {
			t.Run(tc.region, func(t *testing.T) {
				s := openSession(t, tc.region, awsprovider.Clients{S3: &s3Mock{buckets: buckets}})
				items, next, err := s.ListS3Buckets(context.Background(), cloud.PageReq{Limit: 10})
				if err != nil {
					t.Fatalf("ListS3Buckets error = %v", err)
				}
				var names []string
				for _, b := range items {
					names = append(names, b.Name)
					if b.Region != tc.region {
						t.Errorf("bucket %s region = %q, want %q", b.Name, b.Region, tc.region)
					}
				}
				if !reflect.DeepEqual(names, tc.want) || next != nil {
					t.Fatalf("names = %v, next = %+v; want %v and nil", names, next, tc.want)
				}
			})
		}
	})
}

func TestSessionGet_AC15(t *testing.T) {
	ctx := context.Background()

	t.Run("EC2 인스턴스", func(t *testing.T) {
		m := &ec2Mock{instances: []ec2types.Instance{{
			InstanceId:       sdkaws.String("i-0123456789abcdef0"),
			InstanceType:     ec2types.InstanceTypeT3Micro,
			State:            &ec2types.InstanceState{Name: ec2types.InstanceStateNameRunning},
			PrivateIpAddress: sdkaws.String("10.0.0.10"),
			PublicIpAddress:  sdkaws.String("3.35.0.10"),
			VpcId:            sdkaws.String("vpc-0000000a"),
			Tags:             nameTag("web-1"),
		}}}
		s := openSession(t, testRegion, awsprovider.Clients{EC2: m})
		got, err := s.GetEC2Instance(ctx, "i-0123456789abcdef0")
		if err != nil {
			t.Fatalf("GetEC2Instance error = %v", err)
		}
		want := cloud.EC2Instance{ID: "i-0123456789abcdef0", Name: "web-1", State: "running", InstanceType: "t3.micro",
			PrivateIP: "10.0.0.10", PublicIP: "3.35.0.10", VPCID: "vpc-0000000a"}
		if got != want {
			t.Fatalf("GetEC2Instance = %+v, want %+v", got, want)
		}
	})

	t.Run("RDS 인스턴스", func(t *testing.T) {
		m := &rdsMock{instances: []rdstypes.DBInstance{{
			DBInstanceIdentifier: sdkaws.String("db-prod"),
			Engine:               sdkaws.String("postgres"),
			DBInstanceStatus:     sdkaws.String("available"),
			DBInstanceClass:      sdkaws.String("db.t3.micro"),
			Endpoint:             &rdstypes.Endpoint{Address: sdkaws.String("db-prod.abc.ap-northeast-2.rds.amazonaws.com"), Port: sdkaws.Int32(5432)},
		}}}
		s := openSession(t, testRegion, awsprovider.Clients{RDS: m})
		got, err := s.GetRDSInstance(ctx, "db-prod")
		if err != nil {
			t.Fatalf("GetRDSInstance error = %v", err)
		}
		want := cloud.RDSInstance{ID: "db-prod", Engine: "postgres", Status: "available", InstanceClass: "db.t3.micro",
			Endpoint: "db-prod.abc.ap-northeast-2.rds.amazonaws.com", Port: 5432}
		if got != want {
			t.Fatalf("GetRDSInstance = %+v, want %+v", got, want)
		}
	})

	t.Run("VPC", func(t *testing.T) {
		m := &ec2Mock{vpcs: []ec2types.Vpc{{VpcId: sdkaws.String("vpc-0000000a"), CidrBlock: sdkaws.String("10.0.0.0/16"),
			State: ec2types.VpcStateAvailable, IsDefault: sdkaws.Bool(false), Tags: nameTag("main")}}}
		s := openSession(t, testRegion, awsprovider.Clients{EC2: m})
		got, err := s.GetVPC(ctx, "vpc-0000000a")
		if err != nil {
			t.Fatalf("GetVPC error = %v", err)
		}
		want := cloud.VPC{ID: "vpc-0000000a", Name: "main", CIDRBlock: "10.0.0.0/16", State: "available", IsDefault: false}
		if got != want {
			t.Fatalf("GetVPC = %+v, want %+v", got, want)
		}
	})

	t.Run("서브넷", func(t *testing.T) {
		m := &ec2Mock{subnets: []ec2types.Subnet{{SubnetId: sdkaws.String("subnet-0000000a"), VpcId: sdkaws.String("vpc-0000000a"),
			CidrBlock: sdkaws.String("10.0.1.0/24"), AvailabilityZone: sdkaws.String("ap-northeast-2a"),
			State: ec2types.SubnetStateAvailable, Tags: nameTag("public-a")}}}
		s := openSession(t, testRegion, awsprovider.Clients{EC2: m})
		got, err := s.GetSubnet(ctx, "subnet-0000000a")
		if err != nil {
			t.Fatalf("GetSubnet error = %v", err)
		}
		want := cloud.Subnet{ID: "subnet-0000000a", Name: "public-a", VPCID: "vpc-0000000a", CIDRBlock: "10.0.1.0/24",
			AvailabilityZone: "ap-northeast-2a", State: "available"}
		if got != want {
			t.Fatalf("GetSubnet = %+v, want %+v", got, want)
		}
	})

	t.Run("보안 그룹", func(t *testing.T) {
		m := &ec2Mock{groups: []ec2types.SecurityGroup{{
			GroupId: sdkaws.String("sg-0000000a"), GroupName: sdkaws.String("web"), VpcId: sdkaws.String("vpc-0000000a"),
			IpPermissions: []ec2types.IpPermission{{IpProtocol: sdkaws.String("tcp"), FromPort: sdkaws.Int32(443), ToPort: sdkaws.Int32(443),
				IpRanges: []ec2types.IpRange{{CidrIp: sdkaws.String("0.0.0.0/0")}}}},
			IpPermissionsEgress: []ec2types.IpPermission{{IpProtocol: sdkaws.String("tcp"), FromPort: sdkaws.Int32(0), ToPort: sdkaws.Int32(65535),
				IpRanges: []ec2types.IpRange{{CidrIp: sdkaws.String("10.0.0.0/16")}}}},
		}}}
		s := openSession(t, testRegion, awsprovider.Clients{EC2: m})
		got, err := s.GetSecurityGroup(ctx, "sg-0000000a")
		if err != nil {
			t.Fatalf("GetSecurityGroup error = %v", err)
		}
		if got.ID != "sg-0000000a" || got.Name != "web" || got.VPCID != "vpc-0000000a" {
			t.Fatalf("GetSecurityGroup = %+v, want id sg-0000000a, name web, vpc vpc-0000000a", got)
		}
		wantRules := []cloud.SecurityGroupRule{
			{Direction: "ingress", Protocol: "tcp", FromPort: 443, ToPort: 443, Sources: []string{"0.0.0.0/0"}},
			{Direction: "egress", Protocol: "tcp", FromPort: 0, ToPort: 65535, Sources: []string{"10.0.0.0/16"}},
		}
		if len(got.Rules) != len(wantRules) {
			t.Fatalf("rules = %+v, want %+v", got.Rules, wantRules)
		}
		for _, w := range wantRules {
			found := false
			for _, r := range got.Rules {
				if reflect.DeepEqual(r, w) {
					found = true
				}
			}
			if !found {
				t.Errorf("rule %+v missing in %+v", w, got.Rules)
			}
		}
	})

	t.Run("S3 버킷과 region 정규화", func(t *testing.T) {
		created := time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)
		m := &s3Mock{buckets: []s3Bucket{
			{name: "eu-legacy", region: "eu-west-1", location: "EU", created: created},
			{name: "seoul-a", region: "ap-northeast-2", location: "ap-northeast-2", created: created},
			{name: "virginia-a", region: "us-east-1", location: "", created: created},
		}}
		cases := []struct{ region, bucket string }{
			{"ap-northeast-2", "seoul-a"},
			{"eu-west-1", "eu-legacy"},
			{"us-east-1", "virginia-a"},
		}
		for _, tc := range cases {
			t.Run(tc.bucket, func(t *testing.T) {
				s := openSession(t, tc.region, awsprovider.Clients{S3: m})
				got, err := s.GetS3Bucket(ctx, tc.bucket)
				if err != nil {
					t.Fatalf("GetS3Bucket error = %v", err)
				}
				if got.Name != tc.bucket || got.Region != tc.region || !got.CreatedAt.Equal(created) {
					t.Fatalf("GetS3Bucket = %+v, want name %s, region %s, created %s", got, tc.bucket, tc.region, created)
				}
			})
		}
	})
}

func expectCloudError(t *testing.T, err error, want cloud.ErrorCode) *cloud.Error {
	t.Helper()
	var cerr *cloud.Error
	if !errors.As(err, &cerr) {
		t.Fatalf("error = %v (%T), want *cloud.Error with code %s", err, err, want)
	}
	if cerr.Code != want {
		t.Fatalf("code = %s, want %s (message %q)", cerr.Code, want, cerr.Message)
	}
	return cerr
}

func TestSessionErrors_EC14(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		want    cloud.ErrorCode
		message string
	}{
		{"인증 실패 AuthFailure", apiError("EC2", "DescribeInstances", 401, "AuthFailure", "AWS was not able to validate the provided access credentials"),
			cloud.CodeAuthFailed, "AWS was not able to validate the provided access credentials"},
		{"인증 실패 InvalidClientTokenId", apiError("EC2", "DescribeInstances", 403, "InvalidClientTokenId", "The security token included in the request is invalid."),
			cloud.CodeAuthFailed, "The security token included in the request is invalid."},
		{"권한 부족 UnauthorizedOperation", apiError("EC2", "DescribeInstances", 403, "UnauthorizedOperation", "You are not authorized to perform this operation."),
			cloud.CodeAccessDenied, "You are not authorized to perform this operation."},
		{"권한 부족 AccessDenied", apiError("EC2", "DescribeInstances", 403, "AccessDenied", "User is not authorized to perform ec2:DescribeInstances"),
			cloud.CodeAccessDenied, "User is not authorized to perform ec2:DescribeInstances"},
		{"호출 제한 RequestLimitExceeded", apiError("EC2", "DescribeInstances", 503, "RequestLimitExceeded", "Request limit exceeded."),
			cloud.CodeThrottled, "Request limit exceeded."},
		{"호출 제한 Throttling", apiError("EC2", "DescribeInstances", 400, "Throttling", "Rate exceeded"),
			cloud.CodeThrottled, "Rate exceeded"},
		{"기타 API 오류 InternalError", apiError("EC2", "DescribeInstances", 500, "InternalError", "An internal error has occurred"),
			cloud.CodeUpstream, "An internal error has occurred"},
		{"네트워크 오류는 고정 문구", &smithy.OperationError{ServiceID: "EC2", OperationName: "DescribeInstances",
			Err: fmt.Errorf("https response error: dial tcp 52.95.0.1:443: i/o timeout (secret %s)", testSecret)},
			cloud.CodeUpstream, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openSession(t, testRegion, awsprovider.Clients{EC2: &ec2Mock{err: tc.err}})
			_, _, err := s.ListEC2Instances(context.Background(), cloud.PageReq{Limit: 10})
			cerr := expectCloudError(t, err, tc.want)
			if tc.message != "" && !strings.Contains(cerr.Message, tc.message) {
				t.Errorf("message = %q, want it to contain the AWS message %q", cerr.Message, tc.message)
			}
			for _, leak := range []string{testSecret, "operation error", requestID, "dial tcp"} {
				if strings.Contains(cerr.Message, leak) {
					t.Errorf("message = %q, must not contain %q", cerr.Message, leak)
				}
			}
		})
	}
}

func TestSessionErrors_EC15(t *testing.T) {
	ctx := context.Background()
	buckets := []s3Bucket{{name: "virginia-a", region: "us-east-1", location: "", created: time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)}}
	cases := []struct {
		name string
		call func(cloud.Session) error
		mock awsprovider.Clients
	}{
		{"EC2 InvalidInstanceID.NotFound", func(s cloud.Session) error {
			_, err := s.GetEC2Instance(ctx, "i-0fffffffffffffff0")
			return err
		}, awsprovider.Clients{EC2: &ec2Mock{}}},
		{"EC2 InvalidInstanceID.Malformed", func(s cloud.Session) error {
			_, err := s.GetEC2Instance(ctx, "i-0fffffffffffffff0")
			return err
		}, awsprovider.Clients{EC2: &ec2Mock{err: apiError("EC2", "DescribeInstances", 400, "InvalidInstanceID.Malformed", "Invalid id: \"i-0fffffffffffffff0\"")}}},
		{"보안 그룹 InvalidGroup.NotFound", func(s cloud.Session) error {
			_, err := s.GetSecurityGroup(ctx, "sg-0fffffff")
			return err
		}, awsprovider.Clients{EC2: &ec2Mock{}}},
		{"VPC InvalidVpcID.NotFound", func(s cloud.Session) error {
			_, err := s.GetVPC(ctx, "vpc-0fffffff")
			return err
		}, awsprovider.Clients{EC2: &ec2Mock{}}},
		{"서브넷 InvalidSubnetID.NotFound", func(s cloud.Session) error {
			_, err := s.GetSubnet(ctx, "subnet-0fffffff")
			return err
		}, awsprovider.Clients{EC2: &ec2Mock{}}},
		{"RDS DBInstanceNotFound", func(s cloud.Session) error {
			_, err := s.GetRDSInstance(ctx, "db-missing")
			return err
		}, awsprovider.Clients{RDS: &rdsMock{}}},
		{"S3 버킷 없음 404", func(s cloud.Session) error {
			_, err := s.GetS3Bucket(ctx, "missing-bucket")
			return err
		}, awsprovider.Clients{S3: &s3Mock{buckets: buckets}}},
		{"S3 버킷이 다른 region", func(s cloud.Session) error {
			_, err := s.GetS3Bucket(ctx, "virginia-a")
			return err
		}, awsprovider.Clients{S3: &s3Mock{buckets: buckets}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openSession(t, testRegion, tc.mock)
			_ = expectCloudError(t, tc.call(s), cloud.CodeNotFound)
		})
	}
}
