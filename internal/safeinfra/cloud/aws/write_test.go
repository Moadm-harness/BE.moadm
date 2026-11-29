package aws_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	sdkaws "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	awsprovider "github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud/aws"
)

// ec2TagMock keeps tags per existing resource id; CreateTags on an unknown id fails like EC2 does.
type ec2TagMock struct {
	*ec2Mock

	mu           sync.Mutex
	tags         map[string]map[string]string
	describeTags []*ec2.DescribeTagsInput
	createTags   []*ec2.CreateTagsInput
	starts       []*ec2.StartInstancesInput
}

func filterValues(filters []ec2types.Filter, name string) []string {
	for _, f := range filters {
		if sdkaws.ToString(f.Name) == name {
			return f.Values
		}
	}
	return nil
}

func (m *ec2TagMock) DescribeTags(_ context.Context, in *ec2.DescribeTagsInput, _ ...func(*ec2.Options)) (*ec2.DescribeTagsOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.describeTags = append(m.describeTags, in)
	out := &ec2.DescribeTagsOutput{}
	keys := filterValues(in.Filters, "key")
	for _, id := range filterValues(in.Filters, "resource-id") {
		for k, v := range m.tags[id] {
			if len(keys) == 0 || slices.Contains(keys, k) {
				out.Tags = append(out.Tags, ec2types.TagDescription{ResourceId: sdkaws.String(id), Key: sdkaws.String(k), Value: sdkaws.String(v)})
			}
		}
	}
	return out, nil
}

func (m *ec2TagMock) CreateTags(_ context.Context, in *ec2.CreateTagsInput, _ ...func(*ec2.Options)) (*ec2.CreateTagsOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.createTags = append(m.createTags, in)
	for _, id := range in.Resources {
		if _, ok := m.tags[id]; !ok {
			return nil, apiError("EC2", "CreateTags", 400, "InvalidInstanceID.NotFound", fmt.Sprintf("The instance ID '%s' does not exist", id))
		}
		for _, t := range in.Tags {
			m.tags[id][sdkaws.ToString(t.Key)] = sdkaws.ToString(t.Value)
		}
	}
	return &ec2.CreateTagsOutput{}, nil
}

func (m *ec2TagMock) StartInstances(_ context.Context, in *ec2.StartInstancesInput, _ ...func(*ec2.Options)) (*ec2.StartInstancesOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.starts = append(m.starts, in)
	out := &ec2.StartInstancesOutput{}
	for _, id := range in.InstanceIds {
		out.StartingInstances = append(out.StartingInstances, ec2types.InstanceStateChange{
			InstanceId:    sdkaws.String(id),
			PreviousState: &ec2types.InstanceState{Name: ec2types.InstanceStateNameStopped},
			CurrentState:  &ec2types.InstanceState{Name: ec2types.InstanceStateNamePending},
		})
	}
	return out, nil
}

type s3TagMock struct {
	*s3Mock

	mu   sync.Mutex
	tags map[string][]s3types.Tag
	gets int
	puts []*s3.PutBucketTaggingInput
}

func (m *s3TagMock) GetBucketTagging(_ context.Context, in *s3.GetBucketTaggingInput, _ ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gets++
	set, ok := m.tags[sdkaws.ToString(in.Bucket)]
	if !ok {
		return nil, apiError("S3", "GetBucketTagging", 404, "NoSuchTagSet", "The TagSet does not exist")
	}
	return &s3.GetBucketTaggingOutput{TagSet: set}, nil
}

func (m *s3TagMock) PutBucketTagging(_ context.Context, in *s3.PutBucketTaggingInput, _ ...func(*s3.Options)) (*s3.PutBucketTaggingOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.puts = append(m.puts, in)
	return &s3.PutBucketTaggingOutput{}, nil
}

type rdsTagMock struct {
	*rdsMock

	mu     sync.Mutex
	tags   map[string][]rdstypes.Tag
	listed []string
	added  []*rds.AddTagsToResourceInput
}

func (m *rdsTagMock) ListTagsForResource(_ context.Context, in *rds.ListTagsForResourceInput, _ ...func(*rds.Options)) (*rds.ListTagsForResourceOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listed = append(m.listed, sdkaws.ToString(in.ResourceName))
	return &rds.ListTagsForResourceOutput{TagList: m.tags[sdkaws.ToString(in.ResourceName)]}, nil
}

func (m *rdsTagMock) AddTagsToResource(_ context.Context, in *rds.AddTagsToResourceInput, _ ...func(*rds.Options)) (*rds.AddTagsToResourceOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.added = append(m.added, in)
	return &rds.AddTagsToResourceOutput{}, nil
}

func ec2TagMap(tags []ec2types.Tag) map[string]string {
	out := map[string]string{}
	for _, t := range tags {
		out[sdkaws.ToString(t.Key)] = sdkaws.ToString(t.Value)
	}
	return out
}

func s3TagMap(tags []s3types.Tag) map[string]string {
	out := map[string]string{}
	for _, t := range tags {
		out[sdkaws.ToString(t.Key)] = sdkaws.ToString(t.Value)
	}
	return out
}

func expectPrevious(t *testing.T, got cloud.TagResult, want map[string]*string) {
	t.Helper()
	if len(got.Previous) != len(want) {
		t.Fatalf("previous = %v, want keys %v", got.Previous, slices.Sorted(maps.Keys(want)))
	}
	for k, w := range want {
		g, ok := got.Previous[k]
		if !ok || (w == nil) != (g == nil) || (w != nil && *g != *w) {
			t.Errorf("previous[%q] = %v, want %v", k, g, w)
		}
	}
}

func strp(s string) *string { return &s }

func TestSessionTag_AC07(t *testing.T) {
	ctx := context.Background()
	applied := map[string]string{"env": "prod", "owner": "ops"}

	for _, id := range []string{"i-0123456789abcdef0", "vpc-0000000a", "subnet-0000000a", "sg-0000000a"} {
		t.Run("EC2 "+id, func(t *testing.T) {
			m := &ec2TagMock{ec2Mock: &ec2Mock{}, tags: map[string]map[string]string{id: {"Name": "web", "env": "dev"}}}
			s := openSession(t, testRegion, awsprovider.Clients{EC2: m})

			got, err := s.TagEC2Resource(ctx, id, applied)

			if err != nil {
				t.Fatalf("TagEC2Resource error = %v", err)
			}
			if len(m.createTags) != 1 || !slices.Equal(m.createTags[0].Resources, []string{id}) || !maps.Equal(ec2TagMap(m.createTags[0].Tags), applied) {
				t.Fatalf("CreateTags calls = %+v, want one call on %s with exactly %v", m.createTags, id, applied)
			}
			if f := m.describeTags[0].Filters; !slices.Equal(filterValues(f, "resource-id"), []string{id}) || !slices.Equal(filterValues(f, "key"), []string{"env", "owner"}) {
				t.Errorf("DescribeTags filters = %+v, want resource-id %s and keys [env owner]", f, id)
			}
			if got.ID != id || !maps.Equal(got.Applied, applied) {
				t.Errorf("result = %+v, want id %s and applied %v", got, id, applied)
			}
			expectPrevious(t, got, map[string]*string{"env": strp("dev"), "owner": nil})
			if m.tags[id]["Name"] != "web" {
				t.Errorf("tags after the call = %v, want Name kept", m.tags[id])
			}
		})
	}

	t.Run("S3는 기존 태그와 합친 전체 집합을 쓴다", func(t *testing.T) {
		m := &s3TagMock{
			s3Mock: &s3Mock{buckets: []s3Bucket{{name: "seoul-a", region: testRegion, created: time.Now()}}},
			tags:   map[string][]s3types.Tag{"seoul-a": {{Key: sdkaws.String("team"), Value: sdkaws.String("a")}, {Key: sdkaws.String("env"), Value: sdkaws.String("dev")}}},
		}
		s := openSession(t, testRegion, awsprovider.Clients{S3: m})

		got, err := s.TagS3Bucket(ctx, "seoul-a", map[string]string{"env": "prod"})

		if err != nil {
			t.Fatalf("TagS3Bucket error = %v", err)
		}
		if len(m.puts) != 1 || sdkaws.ToString(m.puts[0].Bucket) != "seoul-a" ||
			!maps.Equal(s3TagMap(m.puts[0].Tagging.TagSet), map[string]string{"team": "a", "env": "prod"}) {
			t.Fatalf("PutBucketTagging calls = %+v, want one call with {team: a, env: prod}", m.puts)
		}
		expectPrevious(t, got, map[string]*string{"env": strp("dev")})
	})

	t.Run("S3 태그가 없으면 NoSuchTagSet을 빈 집합으로 본다", func(t *testing.T) {
		m := &s3TagMock{s3Mock: &s3Mock{buckets: []s3Bucket{{name: "seoul-a", region: testRegion, created: time.Now()}}}}
		s := openSession(t, testRegion, awsprovider.Clients{S3: m})

		got, err := s.TagS3Bucket(ctx, "seoul-a", map[string]string{"env": "prod"})

		if err != nil {
			t.Fatalf("TagS3Bucket error = %v", err)
		}
		if len(m.puts) != 1 || !maps.Equal(s3TagMap(m.puts[0].Tagging.TagSet), map[string]string{"env": "prod"}) {
			t.Fatalf("PutBucketTagging calls = %+v, want one call with {env: prod}", m.puts)
		}
		expectPrevious(t, got, map[string]*string{"env": nil})
	})

	t.Run("RDS는 ARN으로 태그를 읽고 추가한다", func(t *testing.T) {
		const arn = "arn:aws:rds:ap-northeast-2:123456789012:db:db-prod"
		m := &rdsTagMock{
			rdsMock: &rdsMock{instances: []rdstypes.DBInstance{{DBInstanceIdentifier: sdkaws.String("db-prod"), DBInstanceArn: sdkaws.String(arn)}}},
			tags:    map[string][]rdstypes.Tag{arn: {{Key: sdkaws.String("env"), Value: sdkaws.String("dev")}}},
		}
		s := openSession(t, testRegion, awsprovider.Clients{RDS: m})

		got, err := s.TagRDSInstance(ctx, "db-prod", map[string]string{"env": "prod"})

		if err != nil {
			t.Fatalf("TagRDSInstance error = %v", err)
		}
		if !slices.Equal(m.listed, []string{arn}) || len(m.added) != 1 || sdkaws.ToString(m.added[0].ResourceName) != arn ||
			len(m.added[0].Tags) != 1 || sdkaws.ToString(m.added[0].Tags[0].Key) != "env" || sdkaws.ToString(m.added[0].Tags[0].Value) != "prod" {
			t.Fatalf("ListTagsForResource %v, AddTagsToResource %+v; want one call each on %s with env=prod", m.listed, m.added, arn)
		}
		expectPrevious(t, got, map[string]*string{"env": strp("dev")})
	})
}

func startMock(state ec2types.InstanceStateName) *ec2TagMock {
	return &ec2TagMock{ec2Mock: &ec2Mock{instances: []ec2types.Instance{{
		InstanceId: sdkaws.String("i-0123456789abcdef0"),
		State:      &ec2types.InstanceState{Name: state},
	}}}}
}

func TestSessionStart_AC09(t *testing.T) {
	m := startMock(ec2types.InstanceStateNameStopped)
	s := openSession(t, testRegion, awsprovider.Clients{EC2: m})

	got, err := s.StartEC2Instance(context.Background(), "i-0123456789abcdef0")

	if err != nil {
		t.Fatalf("StartEC2Instance error = %v", err)
	}
	if len(m.starts) != 1 || !slices.Equal(m.starts[0].InstanceIds, []string{"i-0123456789abcdef0"}) {
		t.Fatalf("StartInstances calls = %+v, want one call", m.starts)
	}
	want := cloud.StartResult{ID: "i-0123456789abcdef0", PreviousState: "stopped", State: "pending", Changed: true}
	if got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

func TestSessionStart_EC14(t *testing.T) {
	for _, state := range []ec2types.InstanceStateName{ec2types.InstanceStateNameRunning, ec2types.InstanceStateNamePending} {
		t.Run(string(state), func(t *testing.T) {
			m := startMock(state)
			s := openSession(t, testRegion, awsprovider.Clients{EC2: m})

			got, err := s.StartEC2Instance(context.Background(), "i-0123456789abcdef0")

			if err != nil {
				t.Fatalf("StartEC2Instance error = %v", err)
			}
			if len(m.starts) != 0 {
				t.Fatalf("StartInstances calls = %d, want 0", len(m.starts))
			}
			want := cloud.StartResult{ID: "i-0123456789abcdef0", PreviousState: string(state), State: string(state), Changed: false}
			if got != want {
				t.Errorf("result = %+v, want %+v", got, want)
			}
		})
	}
}

func TestSessionWriteNotFound_EC12(t *testing.T) {
	ctx := context.Background()
	tags := map[string]string{"env": "prod"}

	t.Run("EC2 태그 대상 없음", func(t *testing.T) {
		m := &ec2TagMock{ec2Mock: &ec2Mock{}, tags: map[string]map[string]string{}}
		s := openSession(t, testRegion, awsprovider.Clients{EC2: m})
		_, err := s.TagEC2Resource(ctx, "i-0fffffffffffffff0", tags)
		_ = expectCloudError(t, err, cloud.CodeNotFound)
	})

	t.Run("S3 버킷이 다른 region", func(t *testing.T) {
		m := &s3TagMock{s3Mock: &s3Mock{buckets: []s3Bucket{{name: "virginia-a", region: "us-east-1", created: time.Now()}}}}
		s := openSession(t, testRegion, awsprovider.Clients{S3: m})
		_, err := s.TagS3Bucket(ctx, "virginia-a", tags)
		_ = expectCloudError(t, err, cloud.CodeNotFound)
		if m.gets != 0 || len(m.puts) != 0 {
			t.Errorf("GetBucketTagging %d, PutBucketTagging %d calls; want 0", m.gets, len(m.puts))
		}
	})

	t.Run("RDS 인스턴스 없음", func(t *testing.T) {
		m := &rdsTagMock{rdsMock: &rdsMock{}}
		s := openSession(t, testRegion, awsprovider.Clients{RDS: m})
		_, err := s.TagRDSInstance(ctx, "db-missing", tags)
		_ = expectCloudError(t, err, cloud.CodeNotFound)
		if len(m.added) != 0 {
			t.Errorf("AddTagsToResource calls = %d, want 0", len(m.added))
		}
	})

	t.Run("시작 대상 없음", func(t *testing.T) {
		m := &ec2TagMock{ec2Mock: &ec2Mock{}}
		s := openSession(t, testRegion, awsprovider.Clients{EC2: m})
		_, err := s.StartEC2Instance(ctx, "i-0fffffffffffffff0")
		_ = expectCloudError(t, err, cloud.CodeNotFound)
		if len(m.starts) != 0 {
			t.Errorf("StartInstances calls = %d, want 0", len(m.starts))
		}
	})
}
