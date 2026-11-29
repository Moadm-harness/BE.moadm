package gcp

import (
	"context"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
	"google.golang.org/api/compute/v1"
	"google.golang.org/api/option"
	sqladmin "google.golang.org/api/sqladmin/v1"
	"google.golang.org/api/storage/v1"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const (
	requestTimeout  = 15 * time.Second
	scope           = "https://www.googleapis.com/auth/cloud-platform"
	computePageSize = 500
	storagePageSize = 1000
	sqlPageSize     = 500
)

// Why: one shared transport keeps connection reuse while every client gets its own token source.
var sharedTransport http.RoundTripper = http.DefaultTransport.(*http.Transport).Clone()

// Why: WithHTTPClient makes the SDK skip Application Default Credentials and the JSON credential
// loaders, so only this key and the fixed token URL are used.
func sdkClients(ctx context.Context, key cloud.ServiceAccount) (Clients, error) {
	conf := &jwt.Config{
		Email:        key.ClientEmail,
		PrivateKey:   []byte(key.PrivateKey),
		PrivateKeyID: key.PrivateKeyID,
		Scopes:       []string{scope},
		TokenURL:     cloud.GCPTokenURL,
	}
	// Why: the JWT token request does not use a context, so its HTTP client must carry the timeout.
	tokenCtx := context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: requestTimeout, Transport: sharedTransport})
	ts := conf.TokenSource(tokenCtx)
	hc := &http.Client{Timeout: requestTimeout, Transport: &oauth2.Transport{Source: ts, Base: sharedTransport}}
	opt := option.WithHTTPClient(hc)
	computeSvc, err := compute.NewService(ctx, opt)
	if err != nil {
		return Clients{}, err
	}
	storageSvc, err := storage.NewService(ctx, opt)
	if err != nil {
		return Clients{}, err
	}
	sqlSvc, err := sqladmin.NewService(ctx, opt)
	if err != nil {
		return Clients{}, err
	}
	return Clients{
		Token:   tokenSource{ts: ts},
		Compute: computeClient{svc: computeSvc},
		Storage: storageClient{svc: storageSvc},
		SQL:     sqlClient{svc: sqlSvc},
	}, nil
}

type tokenSource struct{ ts oauth2.TokenSource }

func (t tokenSource) Token(context.Context) error {
	_, err := t.ts.Token()
	return err
}

type computeClient struct{ svc *compute.Service }

func (c computeClient) AggregatedListInstances(ctx context.Context, project, pageToken string) (*compute.InstanceAggregatedList, error) {
	call := c.svc.Instances.AggregatedList(project).MaxResults(computePageSize).Context(ctx)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	return call.Do()
}

func (c computeClient) GetInstance(ctx context.Context, project, zone, name string) (*compute.Instance, error) {
	return c.svc.Instances.Get(project, zone, name).Context(ctx).Do()
}

func (c computeClient) SetInstanceLabels(ctx context.Context, project, zone, name string, req *compute.InstancesSetLabelsRequest) error {
	_, err := c.svc.Instances.SetLabels(project, zone, name, req).Context(ctx).Do()
	return err
}

func (c computeClient) StartInstance(ctx context.Context, project, zone, name string) error {
	_, err := c.svc.Instances.Start(project, zone, name).Context(ctx).Do()
	return err
}

func (c computeClient) ListNetworks(ctx context.Context, project, pageToken string) (*compute.NetworkList, error) {
	call := c.svc.Networks.List(project).MaxResults(computePageSize).Context(ctx)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	return call.Do()
}

func (c computeClient) GetNetwork(ctx context.Context, project, name string) (*compute.Network, error) {
	return c.svc.Networks.Get(project, name).Context(ctx).Do()
}

func (c computeClient) ListSubnetworks(ctx context.Context, project, region, pageToken string) (*compute.SubnetworkList, error) {
	call := c.svc.Subnetworks.List(project, region).MaxResults(computePageSize).Context(ctx)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	return call.Do()
}

func (c computeClient) GetSubnetwork(ctx context.Context, project, region, name string) (*compute.Subnetwork, error) {
	return c.svc.Subnetworks.Get(project, region, name).Context(ctx).Do()
}

func (c computeClient) ListFirewalls(ctx context.Context, project, pageToken string) (*compute.FirewallList, error) {
	call := c.svc.Firewalls.List(project).MaxResults(computePageSize).Context(ctx)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	return call.Do()
}

func (c computeClient) GetFirewall(ctx context.Context, project, name string) (*compute.Firewall, error) {
	return c.svc.Firewalls.Get(project, name).Context(ctx).Do()
}

type storageClient struct{ svc *storage.Service }

func (c storageClient) ListBuckets(ctx context.Context, project, prefix, pageToken string) (*storage.Buckets, error) {
	call := c.svc.Buckets.List(project).MaxResults(storagePageSize).Context(ctx)
	if prefix != "" {
		call = call.Prefix(prefix)
	}
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	return call.Do()
}

func (c storageClient) PatchBucketLabels(ctx context.Context, bucket string, labels map[string]string) error {
	_, err := c.svc.Buckets.Patch(bucket, &storage.Bucket{Labels: labels}).Context(ctx).Do()
	return err
}

type sqlClient struct{ svc *sqladmin.Service }

func (c sqlClient) ListInstances(ctx context.Context, project, pageToken string) (*sqladmin.InstancesListResponse, error) {
	call := c.svc.Instances.List(project).MaxResults(sqlPageSize).Context(ctx)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	return call.Do()
}

func (c sqlClient) GetInstance(ctx context.Context, project, name string) (*sqladmin.DatabaseInstance, error) {
	return c.svc.Instances.Get(project, name).Context(ctx).Do()
}

func (c sqlClient) PatchInstanceLabels(ctx context.Context, project, name string, labels map[string]string) error {
	_, err := c.svc.Instances.Patch(project, name, &sqladmin.DatabaseInstance{Settings: &sqladmin.Settings{UserLabels: labels}}).Context(ctx).Do()
	return err
}
