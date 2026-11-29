package aws

import (
	"context"
	"errors"
	"maps"
	"slices"

	sdkaws "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

// TagEC2Resource reads the current values of the given keys, then adds or changes them with CreateTags.
// CreateTags never removes a tag that is not listed.
func (s *session) TagEC2Resource(ctx context.Context, id string, tags map[string]string) (cloud.TagResult, error) {
	keys := sortedKeys(tags)
	out, err := s.c.EC2.DescribeTags(ctx, &ec2.DescribeTagsInput{Filters: []ec2types.Filter{
		{Name: sdkaws.String("resource-id"), Values: []string{id}},
		{Name: sdkaws.String("key"), Values: keys},
	}})
	if err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	current := map[string]string{}
	for _, t := range out.Tags {
		if k := sdkaws.ToString(t.Key); sdkaws.ToString(t.ResourceId) == id && slices.Contains(keys, k) {
			current[k] = sdkaws.ToString(t.Value)
		}
	}
	ec2Tags := make([]ec2types.Tag, 0, len(keys))
	for _, k := range keys {
		ec2Tags = append(ec2Tags, ec2types.Tag{Key: sdkaws.String(k), Value: sdkaws.String(tags[k])})
	}
	if _, err := s.c.EC2.CreateTags(ctx, &ec2.CreateTagsInput{Resources: []string{id}, Tags: ec2Tags}); err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	return cloud.NewTagResult(id, current, tags), nil
}

// TagS3Bucket merges tags into the bucket's tag set and writes the whole set back.
func (s *session) TagS3Bucket(ctx context.Context, name string, tags map[string]string) (cloud.TagResult, error) {
	if _, err := s.GetS3Bucket(ctx, name); err != nil {
		return cloud.TagResult{}, err
	}
	current := map[string]string{}
	out, err := s.c.S3.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: &name})
	switch {
	case err == nil:
		for _, t := range out.TagSet {
			current[sdkaws.ToString(t.Key)] = sdkaws.ToString(t.Value)
		}
	case !hasErrorCode(err, "NoSuchTagSet"):
		return cloud.TagResult{}, toCloudError(err)
	}
	merged := cloud.MergeTags(current, tags)
	set := make([]s3types.Tag, 0, len(merged))
	for _, k := range sortedKeys(merged) {
		set = append(set, s3types.Tag{Key: sdkaws.String(k), Value: sdkaws.String(merged[k])})
	}
	// Why: PutBucketTagging replaces the whole tag set, so the merged set keeps the tags that are not listed.
	if _, err := s.c.S3.PutBucketTagging(ctx, &s3.PutBucketTaggingInput{Bucket: &name, Tagging: &s3types.Tagging{TagSet: set}}); err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	return cloud.NewTagResult(name, current, tags), nil
}

// TagRDSInstance finds the instance ARN, reads its tags and adds or changes the given tags.
func (s *session) TagRDSInstance(ctx context.Context, id string, tags map[string]string) (cloud.TagResult, error) {
	out, err := s.c.RDS.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: &id})
	if err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	var arn string
	for _, db := range out.DBInstances {
		if sdkaws.ToString(db.DBInstanceIdentifier) == id {
			arn = sdkaws.ToString(db.DBInstanceArn)
		}
	}
	if arn == "" {
		return cloud.TagResult{}, s.notFound("RDS instance", id)
	}
	listed, err := s.c.RDS.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: &arn})
	if err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	current := map[string]string{}
	for _, t := range listed.TagList {
		current[sdkaws.ToString(t.Key)] = sdkaws.ToString(t.Value)
	}
	rdsTags := make([]rdstypes.Tag, 0, len(tags))
	for _, k := range sortedKeys(tags) {
		rdsTags = append(rdsTags, rdstypes.Tag{Key: sdkaws.String(k), Value: sdkaws.String(tags[k])})
	}
	if _, err := s.c.RDS.AddTagsToResource(ctx, &rds.AddTagsToResourceInput{ResourceName: &arn, Tags: rdsTags}); err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	return cloud.NewTagResult(id, current, tags), nil
}

// StartEC2Instance starts the instance unless it is already running or pending.
func (s *session) StartEC2Instance(ctx context.Context, id string) (cloud.StartResult, error) {
	inst, err := s.GetEC2Instance(ctx, id)
	if err != nil {
		return cloud.StartResult{}, err
	}
	res := cloud.StartResult{ID: id, PreviousState: inst.State, State: inst.State}
	if inst.State == string(ec2types.InstanceStateNameRunning) || inst.State == string(ec2types.InstanceStateNamePending) {
		return res, nil
	}
	out, err := s.c.EC2.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		return cloud.StartResult{}, toCloudError(err)
	}
	res.Changed = true
	for _, ch := range out.StartingInstances {
		if sdkaws.ToString(ch.InstanceId) != id {
			continue
		}
		if ch.PreviousState != nil {
			res.PreviousState = string(ch.PreviousState.Name)
		}
		if ch.CurrentState != nil {
			res.State = string(ch.CurrentState.Name)
		}
	}
	return res, nil
}

func hasErrorCode(err error, code string) bool {
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == code
}

func sortedKeys(m map[string]string) []string {
	return slices.Sorted(maps.Keys(m))
}
