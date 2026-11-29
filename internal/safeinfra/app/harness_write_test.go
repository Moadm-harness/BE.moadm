package app_test

import (
	"context"
	"maps"
	"slices"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

// tagCall is one tag or label call that reached a fake provider.
type tagCall struct {
	method string
	id     string
	tags   map[string]string
}

func (f *fakeAWS) exists(method, id string) bool {
	has := func(n int, idOf func(int) string) bool {
		for i := range n {
			if idOf(i) == id {
				return true
			}
		}
		return false
	}
	switch method {
	case "TagS3Bucket":
		return has(len(f.s3), func(i int) string { return f.s3[i].Name })
	case "TagRDSInstance":
		return has(len(f.rds), func(i int) string { return f.rds[i].ID })
	default:
		return has(len(f.ec2), func(i int) string { return f.ec2[i].ID }) ||
			has(len(f.vpcs), func(i int) string { return f.vpcs[i].ID }) ||
			has(len(f.subnets), func(i int) string { return f.subnets[i].ID }) ||
			has(len(f.groups), func(i int) string { return f.groups[i].ID })
	}
}

func (f *fakeAWS) tag(method, id string, tags map[string]string) (cloud.TagResult, error) {
	if err := f.enter(); err != nil {
		return cloud.TagResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.exists(method, id) {
		return cloud.TagResult{}, &cloud.Error{Code: cloud.CodeNotFound, Message: "resource " + id + " does not exist"}
	}
	if f.tags == nil {
		f.tags = map[string]map[string]string{}
	}
	res := cloud.NewTagResult(id, f.tags[id], tags)
	f.tags[id] = cloud.MergeTags(f.tags[id], tags)
	f.tagCalls = append(f.tagCalls, tagCall{method: method, id: id, tags: maps.Clone(tags)})
	return res, nil
}

func (f *fakeAWS) setTags(id string, tags map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tags == nil {
		f.tags = map[string]map[string]string{}
	}
	f.tags[id] = maps.Clone(tags)
}

func (f *fakeAWS) tagCallsSoFar() []tagCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.tagCalls)
}

func (f *fakeAWS) setInstanceState(id, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.ec2 {
		if f.ec2[i].ID == id {
			f.ec2[i].State = state
		}
	}
}

func (f *fakeAWS) startCallsSoFar() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.startCalls)
}

func (s *fakeSession) TagEC2Resource(_ context.Context, id string, tags map[string]string) (cloud.TagResult, error) {
	return s.f.tag("TagEC2Resource", id, tags)
}

func (s *fakeSession) TagS3Bucket(_ context.Context, name string, tags map[string]string) (cloud.TagResult, error) {
	return s.f.tag("TagS3Bucket", name, tags)
}

func (s *fakeSession) TagRDSInstance(_ context.Context, id string, tags map[string]string) (cloud.TagResult, error) {
	return s.f.tag("TagRDSInstance", id, tags)
}

// StartEC2Instance mirrors the provider rule: a running or pending instance is not started again.
func (s *fakeSession) StartEC2Instance(_ context.Context, id string) (cloud.StartResult, error) {
	if err := s.f.enter(); err != nil {
		return cloud.StartResult{}, err
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	for i := range s.f.ec2 {
		if s.f.ec2[i].ID != id {
			continue
		}
		prev := s.f.ec2[i].State
		if prev == "running" || prev == "pending" {
			return cloud.StartResult{ID: id, PreviousState: prev, State: prev}, nil
		}
		s.f.startCalls = append(s.f.startCalls, id)
		s.f.ec2[i].State = "pending"
		return cloud.StartResult{ID: id, PreviousState: prev, State: "pending", Changed: true}, nil
	}
	return cloud.StartResult{}, &cloud.Error{Code: cloud.CodeNotFound, Message: "instance " + id + " does not exist"}
}
