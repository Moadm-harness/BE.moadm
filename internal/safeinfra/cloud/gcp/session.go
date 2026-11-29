package gcp

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"google.golang.org/api/compute/v1"
	sqladmin "google.golang.org/api/sqladmin/v1"
	"google.golang.org/api/storage/v1"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const maxFieldLength = 256

type session struct {
	project string
	region  string
	c       Clients
}

var _ cloud.GCPSession = (*session)(nil)

func (s *session) notFound(kind, id string) error {
	return &cloud.Error{Code: cloud.CodeNotFound, Message: fmt.Sprintf("%s %s does not exist in %s", kind, id, s.region)}
}

// Why: a zone name is "{region}-{letter}"; the check after the prefix keeps europe-west1 from matching europe-west10-a.
func (s *session) inRegion(zone string) bool {
	rest, ok := strings.CutPrefix(zone, s.region+"-")
	return ok && rest != "" && !strings.Contains(rest, "-")
}

// Why: an id "{zone}/{name}" outside the session region is reported as not found, like a resource of another region.
func (s *session) instanceRef(id string) (zone, name string, err error) {
	zone, name, ok := strings.Cut(id, "/")
	if !ok || name == "" || !s.inRegion(zone) {
		return "", "", s.notFound("Compute Engine instance", id)
	}
	return zone, name, nil
}

func (s *session) ListInstances(ctx context.Context, req cloud.PageReq) ([]cloud.GCPInstance, *cloud.PageNext, error) {
	return page(ctx, req, func(ctx context.Context, token string) ([]cloud.GCPInstance, string, error) {
		out, err := s.c.Compute.AggregatedListInstances(ctx, s.project, token)
		if err != nil {
			return nil, "", err
		}
		return s.regionInstances(out.Items), out.NextPageToken, nil
	})
}

// Why: map order is random, so zones are sorted to keep the item order of a page stable for the cursor skip.
func (s *session) regionInstances(items map[string]compute.InstancesScopedList) []cloud.GCPInstance {
	var out []cloud.GCPInstance
	for _, key := range slices.Sorted(maps.Keys(items)) {
		if zone, ok := strings.CutPrefix(key, "zones/"); !ok || !s.inRegion(zone) {
			continue
		}
		for _, inst := range items[key].Instances {
			if inst != nil {
				out = append(out, instance(inst))
			}
		}
	}
	return out
}

func (s *session) GetInstance(ctx context.Context, id string) (cloud.GCPInstance, error) {
	zone, name, err := s.instanceRef(id)
	if err != nil {
		return cloud.GCPInstance{}, err
	}
	inst, err := s.c.Compute.GetInstance(ctx, s.project, zone, name)
	if err != nil {
		return cloud.GCPInstance{}, toCloudError(err)
	}
	return instance(inst), nil
}

func (s *session) ListBuckets(ctx context.Context, req cloud.PageReq) ([]cloud.GCPBucket, *cloud.PageNext, error) {
	return page(ctx, req, func(ctx context.Context, token string) ([]cloud.GCPBucket, string, error) {
		out, err := s.c.Storage.ListBuckets(ctx, s.project, "", token)
		if err != nil {
			return nil, "", err
		}
		var items []cloud.GCPBucket
		for _, b := range s.regionBuckets(out.Items) {
			items = append(items, bucket(b))
		}
		return items, out.NextPageToken, nil
	})
}

func (s *session) GetBucket(ctx context.Context, name string) (cloud.GCPBucket, error) {
	b, err := s.findBucket(ctx, name)
	if err != nil {
		return cloud.GCPBucket{}, err
	}
	return bucket(b), nil
}

// Why: like the list tool, only the project's buckets in the session region count, so a bucket elsewhere is not found.
func (s *session) findBucket(ctx context.Context, name string) (*storage.Bucket, error) {
	var token string
	for range maxPagesPerCall {
		out, err := s.c.Storage.ListBuckets(ctx, s.project, name, token)
		if err != nil {
			return nil, toCloudError(err)
		}
		for _, b := range s.regionBuckets(out.Items) {
			if b.Name == name {
				return b, nil
			}
		}
		if token = out.NextPageToken; token == "" {
			break
		}
	}
	return nil, s.notFound("Cloud Storage bucket", name)
}

func (s *session) regionBuckets(in []*storage.Bucket) []*storage.Bucket {
	var out []*storage.Bucket
	for _, b := range in {
		if b != nil && strings.EqualFold(b.Location, s.region) {
			out = append(out, b)
		}
	}
	return out
}

func (s *session) ListSQLInstances(ctx context.Context, req cloud.PageReq) ([]cloud.GCPSQLInstance, *cloud.PageNext, error) {
	return page(ctx, req, func(ctx context.Context, token string) ([]cloud.GCPSQLInstance, string, error) {
		out, err := s.c.SQL.ListInstances(ctx, s.project, token)
		if err != nil {
			return nil, "", err
		}
		var items []cloud.GCPSQLInstance
		for _, db := range out.Items {
			if db != nil && db.Region == s.region {
				items = append(items, sqlInstance(db))
			}
		}
		return items, out.NextPageToken, nil
	})
}

func (s *session) GetSQLInstance(ctx context.Context, name string) (cloud.GCPSQLInstance, error) {
	db, err := s.findSQLInstance(ctx, name)
	if err != nil {
		return cloud.GCPSQLInstance{}, err
	}
	return sqlInstance(db), nil
}

func (s *session) findSQLInstance(ctx context.Context, name string) (*sqladmin.DatabaseInstance, error) {
	db, err := s.c.SQL.GetInstance(ctx, s.project, name)
	if err != nil {
		return nil, toCloudError(err)
	}
	if db == nil || db.Region != s.region {
		return nil, s.notFound("Cloud SQL instance", name)
	}
	return db, nil
}

func (s *session) ListNetworks(ctx context.Context, req cloud.PageReq) ([]cloud.GCPNetwork, *cloud.PageNext, error) {
	return page(ctx, req, func(ctx context.Context, token string) ([]cloud.GCPNetwork, string, error) {
		out, err := s.c.Compute.ListNetworks(ctx, s.project, token)
		if err != nil {
			return nil, "", err
		}
		return convert(out.Items, network), out.NextPageToken, nil
	})
}

func (s *session) GetNetwork(ctx context.Context, name string) (cloud.GCPNetwork, error) {
	n, err := s.c.Compute.GetNetwork(ctx, s.project, name)
	if err != nil {
		return cloud.GCPNetwork{}, toCloudError(err)
	}
	return network(n), nil
}

func (s *session) ListSubnets(ctx context.Context, req cloud.PageReq) ([]cloud.GCPSubnet, *cloud.PageNext, error) {
	return page(ctx, req, func(ctx context.Context, token string) ([]cloud.GCPSubnet, string, error) {
		out, err := s.c.Compute.ListSubnetworks(ctx, s.project, s.region, token)
		if err != nil {
			return nil, "", err
		}
		return convert(out.Items, subnet), out.NextPageToken, nil
	})
}

func (s *session) GetSubnet(ctx context.Context, name string) (cloud.GCPSubnet, error) {
	sn, err := s.c.Compute.GetSubnetwork(ctx, s.project, s.region, name)
	if err != nil {
		return cloud.GCPSubnet{}, toCloudError(err)
	}
	return subnet(sn), nil
}

func (s *session) ListFirewalls(ctx context.Context, req cloud.PageReq) ([]cloud.GCPFirewall, *cloud.PageNext, error) {
	return page(ctx, req, func(ctx context.Context, token string) ([]cloud.GCPFirewall, string, error) {
		out, err := s.c.Compute.ListFirewalls(ctx, s.project, token)
		if err != nil {
			return nil, "", err
		}
		return convert(out.Items, firewall), out.NextPageToken, nil
	})
}

func (s *session) GetFirewall(ctx context.Context, name string) (cloud.GCPFirewall, error) {
	f, err := s.c.Compute.GetFirewall(ctx, s.project, name)
	if err != nil {
		return cloud.GCPFirewall{}, toCloudError(err)
	}
	return firewall(f), nil
}

func convert[S, T any](in []*S, f func(*S) T) []T {
	out := make([]T, 0, len(in))
	for _, v := range in {
		if v != nil {
			out = append(out, f(v))
		}
	}
	return out
}

func str(s string) string { return clip(s, maxFieldLength) }

func lastSegment(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	return str(s)
}

func strs(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, str(s))
	}
	return out
}

func labels(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[str(k)] = str(v)
	}
	return out
}

func instance(i *compute.Instance) cloud.GCPInstance {
	zone := lastSegment(i.Zone)
	out := cloud.GCPInstance{
		ID:          zone + "/" + str(i.Name),
		Name:        str(i.Name),
		Zone:        zone,
		Status:      str(i.Status),
		MachineType: lastSegment(i.MachineType),
		Labels:      labels(i.Labels),
	}
	if len(i.NetworkInterfaces) > 0 && i.NetworkInterfaces[0] != nil {
		ni := i.NetworkInterfaces[0]
		out.InternalIP = str(ni.NetworkIP)
		out.Network = lastSegment(ni.Network)
		for _, ac := range ni.AccessConfigs {
			if ac != nil && ac.NatIP != "" {
				out.ExternalIP = str(ac.NatIP)
				break
			}
		}
	}
	return out
}

func bucket(b *storage.Bucket) cloud.GCPBucket {
	created, _ := time.Parse(time.RFC3339Nano, b.TimeCreated)
	return cloud.GCPBucket{
		ID:           str(b.Name),
		Name:         str(b.Name),
		Location:     str(b.Location),
		LocationType: str(b.LocationType),
		StorageClass: str(b.StorageClass),
		CreatedAt:    created.UTC(),
		Labels:       labels(b.Labels),
	}
}

func sqlInstance(db *sqladmin.DatabaseInstance) cloud.GCPSQLInstance {
	out := cloud.GCPSQLInstance{
		ID:              str(db.Name),
		Name:            str(db.Name),
		DatabaseVersion: str(db.DatabaseVersion),
		State:           str(db.State),
		Region:          str(db.Region),
		Zone:            str(db.GceZone),
		IPAddresses:     []cloud.GCPIPAddress{},
		Labels:          map[string]string{},
	}
	if db.Settings != nil {
		out.Tier = str(db.Settings.Tier)
		out.Labels = labels(db.Settings.UserLabels)
	}
	for _, ip := range db.IpAddresses {
		if ip != nil {
			out.IPAddresses = append(out.IPAddresses, cloud.GCPIPAddress{Type: str(ip.Type), Address: str(ip.IpAddress)})
		}
	}
	return out
}

func network(n *compute.Network) cloud.GCPNetwork {
	out := cloud.GCPNetwork{
		ID:                    str(n.Name),
		Name:                  str(n.Name),
		AutoCreateSubnetworks: n.AutoCreateSubnetworks,
		MTU:                   n.Mtu,
		SubnetCount:           len(n.Subnetworks),
	}
	if n.RoutingConfig != nil {
		out.RoutingMode = str(n.RoutingConfig.RoutingMode)
	}
	return out
}

func subnet(sn *compute.Subnetwork) cloud.GCPSubnet {
	return cloud.GCPSubnet{
		ID:                    str(sn.Name),
		Name:                  str(sn.Name),
		Network:               lastSegment(sn.Network),
		Region:                lastSegment(sn.Region),
		IPCIDRRange:           str(sn.IpCidrRange),
		GatewayAddress:        str(sn.GatewayAddress),
		PrivateIPGoogleAccess: sn.PrivateIpGoogleAccess,
	}
}

func firewall(f *compute.Firewall) cloud.GCPFirewall {
	allowed := make([]cloud.GCPFirewallRule, 0, len(f.Allowed))
	for _, a := range f.Allowed {
		if a != nil {
			allowed = append(allowed, cloud.GCPFirewallRule{Protocol: str(a.IPProtocol), Ports: strs(a.Ports)})
		}
	}
	denied := make([]cloud.GCPFirewallRule, 0, len(f.Denied))
	for _, d := range f.Denied {
		if d != nil {
			denied = append(denied, cloud.GCPFirewallRule{Protocol: str(d.IPProtocol), Ports: strs(d.Ports)})
		}
	}
	return cloud.GCPFirewall{
		ID:                str(f.Name),
		Name:              str(f.Name),
		Network:           lastSegment(f.Network),
		Direction:         str(f.Direction),
		Priority:          f.Priority,
		Disabled:          f.Disabled,
		SourceRanges:      strs(f.SourceRanges),
		DestinationRanges: strs(f.DestinationRanges),
		TargetTags:        strs(f.TargetTags),
		Allowed:           allowed,
		Denied:            denied,
	}
}
