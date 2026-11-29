package gcp

import (
	"context"

	"google.golang.org/api/compute/v1"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const (
	statusRunning = "RUNNING"
	stateUnknown  = "UNKNOWN"
)

// LabelInstance sends the merged labels with the current fingerprint, because setLabels replaces all labels.
func (s *session) LabelInstance(ctx context.Context, id string, labels map[string]string) (cloud.TagResult, error) {
	zone, name, err := s.instanceRef(id)
	if err != nil {
		return cloud.TagResult{}, err
	}
	inst, err := s.c.Compute.GetInstance(ctx, s.project, zone, name)
	if err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	req := &compute.InstancesSetLabelsRequest{Labels: cloud.MergeTags(inst.Labels, labels), LabelFingerprint: inst.LabelFingerprint}
	if err := s.c.Compute.SetInstanceLabels(ctx, s.project, zone, name, req); err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	return cloud.NewTagResult(id, inst.Labels, labels), nil
}

// LabelBucket patches the bucket with the merged labels.
func (s *session) LabelBucket(ctx context.Context, name string, labels map[string]string) (cloud.TagResult, error) {
	b, err := s.findBucket(ctx, name)
	if err != nil {
		return cloud.TagResult{}, err
	}
	if err := s.c.Storage.PatchBucketLabels(ctx, name, cloud.MergeTags(b.Labels, labels)); err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	return cloud.NewTagResult(name, b.Labels, labels), nil
}

// LabelSQLInstance patches the instance settings with the merged user labels.
func (s *session) LabelSQLInstance(ctx context.Context, name string, labels map[string]string) (cloud.TagResult, error) {
	db, err := s.findSQLInstance(ctx, name)
	if err != nil {
		return cloud.TagResult{}, err
	}
	var current map[string]string
	if db.Settings != nil {
		current = db.Settings.UserLabels
	}
	if err := s.c.SQL.PatchInstanceLabels(ctx, s.project, name, cloud.MergeTags(current, labels)); err != nil {
		return cloud.TagResult{}, toCloudError(err)
	}
	return cloud.NewTagResult(name, current, labels), nil
}

// StartInstance starts the instance unless it is RUNNING. State is the status read right after the start call.
func (s *session) StartInstance(ctx context.Context, id string) (cloud.StartResult, error) {
	zone, name, err := s.instanceRef(id)
	if err != nil {
		return cloud.StartResult{}, err
	}
	inst, err := s.c.Compute.GetInstance(ctx, s.project, zone, name)
	if err != nil {
		return cloud.StartResult{}, toCloudError(err)
	}
	res := cloud.StartResult{ID: id, PreviousState: str(inst.Status), State: str(inst.Status)}
	if inst.Status == statusRunning {
		return res, nil
	}
	if err := s.c.Compute.StartInstance(ctx, s.project, zone, name); err != nil {
		return cloud.StartResult{}, toCloudError(err)
	}
	res.Changed = true
	// Why: start returns only an operation, so the new status is read once; the instance is already starting
	// even if that read fails.
	res.State = stateUnknown
	if after, err := s.c.Compute.GetInstance(ctx, s.project, zone, name); err == nil && after != nil {
		res.State = str(after.Status)
	}
	return res, nil
}
