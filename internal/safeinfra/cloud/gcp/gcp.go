package gcp

import (
	"context"

	"google.golang.org/api/compute/v1"
	sqladmin "google.golang.org/api/sqladmin/v1"
	"google.golang.org/api/storage/v1"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

// TokenAPI issues one OAuth access token for the service account.
type TokenAPI interface {
	Token(ctx context.Context) error
}

// ComputeAPI is the Compute Engine calls used by a session.
type ComputeAPI interface {
	AggregatedListInstances(ctx context.Context, project, pageToken string) (*compute.InstanceAggregatedList, error)
	GetInstance(ctx context.Context, project, zone, name string) (*compute.Instance, error)
	SetInstanceLabels(ctx context.Context, project, zone, name string, req *compute.InstancesSetLabelsRequest) error
	StartInstance(ctx context.Context, project, zone, name string) error
	ListNetworks(ctx context.Context, project, pageToken string) (*compute.NetworkList, error)
	GetNetwork(ctx context.Context, project, name string) (*compute.Network, error)
	ListSubnetworks(ctx context.Context, project, region, pageToken string) (*compute.SubnetworkList, error)
	GetSubnetwork(ctx context.Context, project, region, name string) (*compute.Subnetwork, error)
	ListFirewalls(ctx context.Context, project, pageToken string) (*compute.FirewallList, error)
	GetFirewall(ctx context.Context, project, name string) (*compute.Firewall, error)
}

// StorageAPI is the Cloud Storage calls used by a session.
type StorageAPI interface {
	ListBuckets(ctx context.Context, project, prefix, pageToken string) (*storage.Buckets, error)
	PatchBucketLabels(ctx context.Context, bucket string, labels map[string]string) error
}

// SQLAPI is the Cloud SQL Admin calls used by a session.
type SQLAPI interface {
	ListInstances(ctx context.Context, project, pageToken string) (*sqladmin.InstancesListResponse, error)
	GetInstance(ctx context.Context, project, name string) (*sqladmin.DatabaseInstance, error)
	PatchInstanceLabels(ctx context.Context, project, name string, labels map[string]string) error
}

// Clients is the set of API clients for one service account.
type Clients struct {
	Token   TokenAPI
	Compute ComputeAPI
	Storage StorageAPI
	SQL     SQLAPI
}

// ClientFactory builds the API clients for one service account. It makes no API call.
type ClientFactory func(ctx context.Context, key cloud.ServiceAccount) (Clients, error)

// Provider is the GCP implementation of cloud.GCPProvider.
type Provider struct {
	factory ClientFactory
}

var _ cloud.GCPProvider = (*Provider)(nil)

// NewProvider returns a Provider that builds clients with factory. A nil factory means the real API clients.
func NewProvider(factory ClientFactory) *Provider {
	if factory == nil {
		factory = sdkClients
	}
	return &Provider{factory: factory}
}

// ValidateCredential issues one access token with the key and returns the key's project id.
// It does not read the project, so a key with no project permission is still accepted.
func (p *Provider) ValidateCredential(ctx context.Context, cred cloud.Credentials) (string, error) {
	key, err := cloud.ParseServiceAccount(cred.ServiceAccountJSON)
	if err != nil {
		return "", &cloud.Error{Code: cloud.CodeInvalidArgument, Message: err.Error()}
	}
	c, err := p.factory(ctx, key)
	if err != nil {
		return "", toCloudError(err)
	}
	if err := c.Token.Token(ctx); err != nil {
		return "", toCloudError(err)
	}
	return key.ProjectID, nil
}

// Open returns a session for the key's project and one region. It makes no API call.
func (p *Provider) Open(ctx context.Context, cred cloud.Credentials, region string) (cloud.GCPSession, error) {
	key, err := cloud.ParseServiceAccount(cred.ServiceAccountJSON)
	if err != nil {
		return nil, &cloud.Error{Code: cloud.CodeGCPAuthFailed, Message: "the stored service account key cannot be used; delete it and register it again"}
	}
	c, err := p.factory(ctx, key)
	if err != nil {
		return nil, toCloudError(err)
	}
	return &session{project: key.ProjectID, region: region, c: c}, nil
}
