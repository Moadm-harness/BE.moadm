package gcp_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/oauth2"
	"google.golang.org/api/compute/v1"
	"google.golang.org/api/googleapi"
	sqladmin "google.golang.org/api/sqladmin/v1"
	"google.golang.org/api/storage/v1"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	gcpprovider "github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud/gcp"
)

const (
	testRegion    = "asia-northeast3"
	testProjectID = "safeinfra-test-123"
	testKeyID     = "0123456789abcdef0123456789abcdef0123abcd"
	testEmail     = "safeinfra@safeinfra-test-123.iam.gserviceaccount.com"
	computeURL    = "https://www.googleapis.com/compute/v1/projects/" + testProjectID
)

var testKey struct {
	once sync.Once
	pem  string
	err  error
}

func privateKeyPEM(t *testing.T) string {
	t.Helper()
	testKey.once.Do(func() {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			testKey.err = err
			return
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			testKey.err = err
			return
		}
		testKey.pem = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	})
	if testKey.err != nil {
		t.Fatalf("generate RSA key: %v", testKey.err)
	}
	return testKey.pem
}

func keyMarker(t *testing.T) string {
	t.Helper()
	return strings.Split(privateKeyPEM(t), "\n")[2]
}

func serviceAccount(t *testing.T, overrides map[string]any) cloud.Credentials {
	t.Helper()
	fields := map[string]any{
		"type":           "service_account",
		"project_id":     testProjectID,
		"private_key_id": testKeyID,
		"private_key":    privateKeyPEM(t),
		"client_email":   testEmail,
		"token_uri":      cloud.GCPTokenURL,
	}
	for k, v := range overrides {
		fields[k] = v
	}
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return cloud.Credentials{ServiceAccountJSON: string(b)}
}

func apiError(status int, message string, reasons ...string) error {
	e := &googleapi.Error{Code: status, Message: message, Body: `{"error":{"message":"` + message + `"}}`}
	for _, r := range reasons {
		e.Errors = append(e.Errors, googleapi.ErrorItem{Reason: r, Message: message})
	}
	return e
}

func notFound(what string) error {
	return apiError(http.StatusNotFound, "The resource '"+what+"' was not found", "notFound")
}

// pageOf applies offset page tokens with a fixed page size, the way the GCP list calls page.
func pageOf(total int, token string, size int) (int, int, string, error) {
	start := 0
	if token != "" {
		n, err := strconv.Atoi(token)
		if err != nil || n < 0 || n > total {
			return 0, 0, "", apiError(http.StatusBadRequest, "Invalid page token", "invalid")
		}
		start = n
	}
	end := min(start+size, total)
	next := ""
	if end < total {
		next = strconv.Itoa(end)
	}
	return start, end, next, nil
}

type tokenMock struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (m *tokenMock) Token(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	return m.err
}

type labelsCall struct {
	zone, name string
	req        *compute.InstancesSetLabelsRequest
}

type computeMock struct {
	gcpprovider.ComputeAPI

	mu        sync.Mutex
	pageSize  int
	instances []*compute.Instance
	networks  []*compute.Network
	firewalls []*compute.Firewall
	subnets   map[string][]*compute.Subnetwork
	err       error
	gets      int
	setLabels []labelsCall
	starts    []string
}

func (m *computeMock) size() int {
	if m.pageSize == 0 {
		return 500
	}
	return m.pageSize
}

func zoneOf(i *compute.Instance) string { return i.Zone[strings.LastIndex(i.Zone, "/")+1:] }

func (m *computeMock) AggregatedListInstances(_ context.Context, project, token string) (*compute.InstanceAggregatedList, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	if project != testProjectID {
		return nil, fmt.Errorf("mock: project %q", project)
	}
	start, end, next, err := pageOf(len(m.instances), token, m.size())
	if err != nil {
		return nil, err
	}
	out := &compute.InstanceAggregatedList{Items: map[string]compute.InstancesScopedList{}, NextPageToken: next}
	for _, inst := range m.instances[start:end] {
		key := "zones/" + zoneOf(inst)
		scoped := out.Items[key]
		scoped.Instances = append(scoped.Instances, inst)
		out.Items[key] = scoped
	}
	out.Items["regions/"+testRegion] = compute.InstancesScopedList{}
	return out, nil
}

func (m *computeMock) GetInstance(_ context.Context, _, zone, name string) (*compute.Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gets++
	if m.err != nil {
		return nil, m.err
	}
	for _, inst := range m.instances {
		if zoneOf(inst) == zone && inst.Name == name {
			c := *inst
			return &c, nil
		}
	}
	return nil, notFound("projects/" + testProjectID + "/zones/" + zone + "/instances/" + name)
}

func (m *computeMock) SetInstanceLabels(_ context.Context, _, zone, name string, req *compute.InstancesSetLabelsRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setLabels = append(m.setLabels, labelsCall{zone: zone, name: name, req: req})
	return nil
}

func (m *computeMock) StartInstance(_ context.Context, _, zone, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.starts = append(m.starts, zone+"/"+name)
	for _, inst := range m.instances {
		if zoneOf(inst) == zone && inst.Name == name {
			inst.Status = "PROVISIONING"
		}
	}
	return nil
}

func (m *computeMock) ListNetworks(_ context.Context, _, token string) (*compute.NetworkList, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	start, end, next, err := pageOf(len(m.networks), token, m.size())
	if err != nil {
		return nil, err
	}
	return &compute.NetworkList{Items: m.networks[start:end], NextPageToken: next}, nil
}

func (m *computeMock) GetNetwork(_ context.Context, _, name string) (*compute.Network, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range m.networks {
		if n.Name == name {
			return n, nil
		}
	}
	return nil, notFound("networks/" + name)
}

func (m *computeMock) ListSubnetworks(_ context.Context, _, region, token string) (*compute.SubnetworkList, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	all := m.subnets[region]
	start, end, next, err := pageOf(len(all), token, m.size())
	if err != nil {
		return nil, err
	}
	return &compute.SubnetworkList{Items: all[start:end], NextPageToken: next}, nil
}

func (m *computeMock) GetSubnetwork(_ context.Context, _, region, name string) (*compute.Subnetwork, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sn := range m.subnets[region] {
		if sn.Name == name {
			return sn, nil
		}
	}
	return nil, notFound("regions/" + region + "/subnetworks/" + name)
}

func (m *computeMock) ListFirewalls(_ context.Context, _, token string) (*compute.FirewallList, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	start, end, next, err := pageOf(len(m.firewalls), token, m.size())
	if err != nil {
		return nil, err
	}
	return &compute.FirewallList{Items: m.firewalls[start:end], NextPageToken: next}, nil
}

func (m *computeMock) GetFirewall(_ context.Context, _, name string) (*compute.Firewall, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, f := range m.firewalls {
		if f.Name == name {
			return f, nil
		}
	}
	return nil, notFound("firewalls/" + name)
}

type patchCall struct {
	name   string
	labels map[string]string
}

type storageMock struct {
	gcpprovider.StorageAPI

	mu       sync.Mutex
	pageSize int
	buckets  []*storage.Bucket
	err      error
	patches  []patchCall
}

func (m *storageMock) ListBuckets(_ context.Context, _, prefix, token string) (*storage.Buckets, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	var matched []*storage.Bucket
	for _, b := range m.buckets {
		if strings.HasPrefix(b.Name, prefix) {
			matched = append(matched, b)
		}
	}
	size := m.pageSize
	if size == 0 {
		size = 1000
	}
	start, end, next, err := pageOf(len(matched), token, size)
	if err != nil {
		return nil, err
	}
	return &storage.Buckets{Items: matched[start:end], NextPageToken: next}, nil
}

func (m *storageMock) PatchBucketLabels(_ context.Context, bucket string, labels map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.patches = append(m.patches, patchCall{name: bucket, labels: labels})
	return nil
}

type sqlMock struct {
	gcpprovider.SQLAPI

	mu        sync.Mutex
	pageSize  int
	instances []*sqladmin.DatabaseInstance
	err       error
	patches   []patchCall
}

func (m *sqlMock) ListInstances(_ context.Context, _, token string) (*sqladmin.InstancesListResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	size := m.pageSize
	if size == 0 {
		size = 500
	}
	start, end, next, err := pageOf(len(m.instances), token, size)
	if err != nil {
		return nil, err
	}
	return &sqladmin.InstancesListResponse{Items: m.instances[start:end], NextPageToken: next}, nil
}

func (m *sqlMock) GetInstance(_ context.Context, _, name string) (*sqladmin.DatabaseInstance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, db := range m.instances {
		if db.Name == name {
			return db, nil
		}
	}
	return nil, apiError(http.StatusNotFound, "The Cloud SQL instance does not exist.", "instanceDoesNotExist")
}

func (m *sqlMock) PatchInstanceLabels(_ context.Context, _, name string, labels map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.patches = append(m.patches, patchCall{name: name, labels: labels})
	return nil
}

func provider(clients gcpprovider.Clients, got *cloud.ServiceAccount) *gcpprovider.Provider {
	return gcpprovider.NewProvider(func(_ context.Context, key cloud.ServiceAccount) (gcpprovider.Clients, error) {
		if got != nil {
			*got = key
		}
		return clients, nil
	})
}

func openSession(t *testing.T, region string, clients gcpprovider.Clients) cloud.GCPSession {
	t.Helper()
	s, err := provider(clients, nil).Open(context.Background(), serviceAccount(t, nil), region)
	if err != nil {
		t.Fatalf("Open(%q) error = %v", region, err)
	}
	return s
}

func inst(zone, name, status string) *compute.Instance {
	return &compute.Instance{
		Name:        name,
		Zone:        computeURL + "/zones/" + zone,
		Status:      status,
		MachineType: computeURL + "/zones/" + zone + "/machineTypes/e2-small",
		Labels:      map[string]string{"team": "core"},
		NetworkInterfaces: []*compute.NetworkInterface{{
			Network: computeURL + "/global/networks/default", NetworkIP: "10.178.0.2",
			AccessConfigs: []*compute.AccessConfig{{NatIP: "34.64.0.2"}},
		}},
		LabelFingerprint: "fp-" + name,
	}
}

type lister func(context.Context, cloud.PageReq) ([]string, *cloud.PageNext, error)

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

func ids[T any](items []T, idOf func(T) string) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = idOf(it)
	}
	return out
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

func TestValidateCredential_AC01(t *testing.T) {
	tok := &tokenMock{}
	var got cloud.ServiceAccount
	p := provider(gcpprovider.Clients{Token: tok}, &got)

	projectID, err := p.ValidateCredential(context.Background(), serviceAccount(t, nil))

	if err != nil {
		t.Fatalf("ValidateCredential error = %v", err)
	}
	if projectID != testProjectID {
		t.Errorf("project id = %q, want %q", projectID, testProjectID)
	}
	if tok.calls != 1 {
		t.Errorf("token requests = %d, want 1", tok.calls)
	}
	if got.ProjectID != testProjectID || got.PrivateKeyID != testKeyID || got.ClientEmail != testEmail || got.PrivateKey != privateKeyPEM(t) {
		t.Errorf("factory got %+v, want the fields of the JSON key", got)
	}
}

func TestValidateCredentialTokenURI_EC01(t *testing.T) {
	tok := &tokenMock{}
	factoryCalls := 0
	p := gcpprovider.NewProvider(func(context.Context, cloud.ServiceAccount) (gcpprovider.Clients, error) {
		factoryCalls++
		return gcpprovider.Clients{Token: tok}, nil
	})

	_, err := p.ValidateCredential(context.Background(), serviceAccount(t, map[string]any{"token_uri": "http://169.254.169.254/token"}))

	cerr := expectCloudError(t, err, cloud.CodeInvalidArgument)
	if !strings.Contains(cerr.Message, "token_uri") || factoryCalls != 0 || tok.calls != 0 {
		t.Errorf("message %q, factory calls %d, token requests %d; want a token_uri error and no request", cerr.Message, factoryCalls, tok.calls)
	}
}

func TestValidateCredential_EC02(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   cloud.ErrorCode
		msg    string
	}{
		{"서명 거부", http.StatusBadRequest, `{"error":"invalid_grant","error_description":"Invalid JWT Signature."}`, cloud.CodeGCPAuthFailed, "invalid_grant: Invalid JWT Signature."},
		{"계정 비활성", http.StatusUnauthorized, `{"error":"unauthorized_client"}`, cloud.CodeGCPAuthFailed, "unauthorized_client"},
		{"Google 장애는 키 거부가 아님", http.StatusServiceUnavailable, `{"error":"backend_error"}`, cloud.CodeGCPUpstream, "backend_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok := &tokenMock{err: &oauth2.RetrieveError{Response: &http.Response{StatusCode: tc.status}, Body: []byte(tc.body)}}
			p := provider(gcpprovider.Clients{Token: tok}, nil)

			_, err := p.ValidateCredential(context.Background(), serviceAccount(t, nil))

			cerr := expectCloudError(t, err, tc.want)
			if cerr.Message != tc.msg {
				t.Errorf("message = %q, want %q", cerr.Message, tc.msg)
			}
			if strings.Contains(cerr.Message, keyMarker(t)) {
				t.Errorf("message contains the private key")
			}
		})
	}
}

func TestSessionList_AC02(t *testing.T) {
	var instances []*compute.Instance
	for i := range 7 {
		instances = append(instances, inst(testRegion+"-"+string(rune('a'+i%3)), fmt.Sprintf("web-%d", i), "RUNNING"))
	}
	var buckets []*storage.Bucket
	var dbs []*sqladmin.DatabaseInstance
	var networks []*compute.Network
	var firewalls []*compute.Firewall
	var subnets []*compute.Subnetwork
	for i := range 5 {
		buckets = append(buckets, &storage.Bucket{Name: fmt.Sprintf("bucket-%d", i), Location: "ASIA-NORTHEAST3"})
		dbs = append(dbs, &sqladmin.DatabaseInstance{Name: fmt.Sprintf("db-%d", i), Region: testRegion})
		networks = append(networks, &compute.Network{Name: fmt.Sprintf("net-%d", i)})
		firewalls = append(firewalls, &compute.Firewall{Name: fmt.Sprintf("fw-%d", i)})
		subnets = append(subnets, &compute.Subnetwork{Name: fmt.Sprintf("subnet-%d", i), Region: computeURL + "/regions/" + testRegion})
	}
	c := &computeMock{pageSize: 3, instances: instances, networks: networks, firewalls: firewalls, subnets: map[string][]*compute.Subnetwork{testRegion: subnets}}
	s := openSession(t, testRegion, gcpprovider.Clients{Compute: c, Storage: &storageMock{pageSize: 2, buckets: buckets}, SQL: &sqlMock{pageSize: 2, instances: dbs}})

	t.Run("인스턴스는 zone 순서로 provider 페이지를 넘어 이어진다", func(t *testing.T) {
		pages := readAll(t, func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
			items, next, err := s.ListInstances(ctx, r)
			return ids(items, func(v cloud.GCPInstance) string { return v.ID }), next, err
		}, 2)
		got := flatten(pages)
		var want []string
		for _, i := range instances {
			want = append(want, zoneOf(i)+"/"+i.Name)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) || len(flatten(pages)) != 7 {
			t.Fatalf("ids across pages = %v, want each of %v once", flatten(pages), want)
		}
	})

	cases := []struct {
		name string
		list lister
		want []string
	}{
		{"버킷", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
			items, next, err := s.ListBuckets(ctx, r)
			return ids(items, func(v cloud.GCPBucket) string { return v.ID }), next, err
		}, []string{"bucket-0", "bucket-1", "bucket-2", "bucket-3", "bucket-4"}},
		{"Cloud SQL", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
			items, next, err := s.ListSQLInstances(ctx, r)
			return ids(items, func(v cloud.GCPSQLInstance) string { return v.ID }), next, err
		}, []string{"db-0", "db-1", "db-2", "db-3", "db-4"}},
		{"네트워크", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
			items, next, err := s.ListNetworks(ctx, r)
			return ids(items, func(v cloud.GCPNetwork) string { return v.ID }), next, err
		}, []string{"net-0", "net-1", "net-2", "net-3", "net-4"}},
		{"방화벽", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
			items, next, err := s.ListFirewalls(ctx, r)
			return ids(items, func(v cloud.GCPFirewall) string { return v.ID }), next, err
		}, []string{"fw-0", "fw-1", "fw-2", "fw-3", "fw-4"}},
		{"서브넷", func(ctx context.Context, r cloud.PageReq) ([]string, *cloud.PageNext, error) {
			items, next, err := s.ListSubnets(ctx, r)
			return ids(items, func(v cloud.GCPSubnet) string { return v.ID }), next, err
		}, []string{"subnet-0", "subnet-1", "subnet-2", "subnet-3", "subnet-4"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pages := readAll(t, tc.list, 3)
			if got := flatten(pages); !slices.Equal(got, tc.want) || len(pages) != 2 || len(pages[0]) != 3 {
				t.Fatalf("pages = %v, want %v in pages of 3 and 2", pages, tc.want)
			}
		})
	}
}

func TestSessionGet_AC03(t *testing.T) {
	ctx := context.Background()
	c := &computeMock{
		instances: []*compute.Instance{inst(testRegion+"-b", "web-1", "RUNNING")},
		networks:  []*compute.Network{{Name: "default", AutoCreateSubnetworks: true, Mtu: 1460, RoutingConfig: &compute.NetworkRoutingConfig{RoutingMode: "REGIONAL"}, Subnetworks: []string{"a", "b"}}},
		firewalls: []*compute.Firewall{{Name: "allow-https", Network: computeURL + "/global/networks/default", Direction: "INGRESS", Priority: 1000,
			SourceRanges: []string{"0.0.0.0/0"}, TargetTags: []string{"web"}, Allowed: []*compute.FirewallAllowed{{IPProtocol: "tcp", Ports: []string{"443"}}}}},
		subnets: map[string][]*compute.Subnetwork{testRegion: {{Name: "default", Network: computeURL + "/global/networks/default",
			Region: computeURL + "/regions/" + testRegion, IpCidrRange: "10.178.0.0/20", GatewayAddress: "10.178.0.1", PrivateIpGoogleAccess: true}}},
	}
	st := &storageMock{buckets: []*storage.Bucket{{Name: "logs", Location: "ASIA-NORTHEAST3", LocationType: "region", StorageClass: "STANDARD",
		TimeCreated: "2024-05-01T12:00:00.000Z", Labels: map[string]string{"env": "prod"}}}}
	sq := &sqlMock{instances: []*sqladmin.DatabaseInstance{{Name: "db-prod", DatabaseVersion: "POSTGRES_16", State: "RUNNABLE", Region: testRegion,
		GceZone: testRegion + "-a", Settings: &sqladmin.Settings{Tier: "db-custom-1-3840", UserLabels: map[string]string{"env": "prod"}},
		IpAddresses: []*sqladmin.IpMapping{{Type: "PRIVATE", IpAddress: "10.10.0.3"}}, RootPassword: "never-shown"}}}
	s := openSession(t, testRegion, gcpprovider.Clients{Compute: c, Storage: st, SQL: sq})

	gotInst, err := s.GetInstance(ctx, testRegion+"-b/web-1")
	if err != nil {
		t.Fatalf("GetInstance error = %v", err)
	}
	wantInst := cloud.GCPInstance{ID: testRegion + "-b/web-1", Name: "web-1", Zone: testRegion + "-b", Status: "RUNNING", MachineType: "e2-small",
		InternalIP: "10.178.0.2", ExternalIP: "34.64.0.2", Network: "default", Labels: map[string]string{"team": "core"}}
	if !reflect.DeepEqual(gotInst, wantInst) {
		t.Errorf("GetInstance = %+v, want %+v", gotInst, wantInst)
	}
	gotBucket, err := s.GetBucket(ctx, "logs")
	if err != nil {
		t.Fatalf("GetBucket error = %v", err)
	}
	if gotBucket.ID != "logs" || gotBucket.Location != "ASIA-NORTHEAST3" || gotBucket.StorageClass != "STANDARD" ||
		gotBucket.CreatedAt.Format("2006-01-02T15:04:05Z") != "2024-05-01T12:00:00Z" || gotBucket.Labels["env"] != "prod" {
		t.Errorf("GetBucket = %+v", gotBucket)
	}
	gotDB, err := s.GetSQLInstance(ctx, "db-prod")
	if err != nil {
		t.Fatalf("GetSQLInstance error = %v", err)
	}
	wantDB := cloud.GCPSQLInstance{ID: "db-prod", Name: "db-prod", DatabaseVersion: "POSTGRES_16", State: "RUNNABLE", Tier: "db-custom-1-3840",
		Region: testRegion, Zone: testRegion + "-a", IPAddresses: []cloud.GCPIPAddress{{Type: "PRIVATE", Address: "10.10.0.3"}}, Labels: map[string]string{"env": "prod"}}
	if !reflect.DeepEqual(gotDB, wantDB) {
		t.Errorf("GetSQLInstance = %+v, want %+v", gotDB, wantDB)
	}
	gotNet, err := s.GetNetwork(ctx, "default")
	if err != nil {
		t.Fatalf("GetNetwork error = %v", err)
	}
	if want := (cloud.GCPNetwork{ID: "default", Name: "default", AutoCreateSubnetworks: true, RoutingMode: "REGIONAL", MTU: 1460, SubnetCount: 2}); gotNet != want {
		t.Errorf("GetNetwork = %+v, want %+v", gotNet, want)
	}
	gotSubnet, err := s.GetSubnet(ctx, "default")
	if err != nil {
		t.Fatalf("GetSubnet error = %v", err)
	}
	if want := (cloud.GCPSubnet{ID: "default", Name: "default", Network: "default", Region: testRegion, IPCIDRRange: "10.178.0.0/20",
		GatewayAddress: "10.178.0.1", PrivateIPGoogleAccess: true}); gotSubnet != want {
		t.Errorf("GetSubnet = %+v, want %+v", gotSubnet, want)
	}
	gotFW, err := s.GetFirewall(ctx, "allow-https")
	if err != nil {
		t.Fatalf("GetFirewall error = %v", err)
	}
	wantFW := cloud.GCPFirewall{ID: "allow-https", Name: "allow-https", Network: "default", Direction: "INGRESS", Priority: 1000,
		SourceRanges: []string{"0.0.0.0/0"}, DestinationRanges: []string{}, TargetTags: []string{"web"},
		Allowed: []cloud.GCPFirewallRule{{Protocol: "tcp", Ports: []string{"443"}}}, Denied: []cloud.GCPFirewallRule{}}
	if !reflect.DeepEqual(gotFW, wantFW) {
		t.Errorf("GetFirewall = %+v, want %+v", gotFW, wantFW)
	}
}

func TestListInstancesRegion_AC04(t *testing.T) {
	cases := []struct {
		region string
		zones  []string
		want   []string
	}{
		{testRegion, []string{testRegion + "-a", "us-central1-a", testRegion + "-c", "asia-northeast1-a"}, []string{testRegion + "-a/vm-0", testRegion + "-c/vm-2"}},
		{"europe-west1", []string{"europe-west1-b", "europe-west10-a", "europe-west1-c"}, []string{"europe-west1-b/vm-0", "europe-west1-c/vm-2"}},
	}
	for _, tc := range cases {
		t.Run(tc.region, func(t *testing.T) {
			var instances []*compute.Instance
			for i, z := range tc.zones {
				instances = append(instances, inst(z, fmt.Sprintf("vm-%d", i), "RUNNING"))
			}
			s := openSession(t, tc.region, gcpprovider.Clients{Compute: &computeMock{instances: instances}})

			items, next, err := s.ListInstances(context.Background(), cloud.PageReq{Limit: 50})

			if err != nil {
				t.Fatalf("ListInstances error = %v", err)
			}
			if got := ids(items, func(v cloud.GCPInstance) string { return v.ID }); !slices.Equal(got, tc.want) || next != nil {
				t.Fatalf("ids = %v (next %+v), want %v and nil", got, next, tc.want)
			}
		})
	}
}

func TestGlobalLists_AC05(t *testing.T) {
	c := &computeMock{
		networks:  []*compute.Network{{Name: "default"}, {Name: "prod-vpc"}},
		firewalls: []*compute.Firewall{{Name: "allow-ssh"}, {Name: "allow-https"}},
	}
	var networks, firewalls [][]string
	for _, region := range []string{"asia-northeast3", "us-central1"} {
		s := openSession(t, region, gcpprovider.Clients{Compute: c})
		n, _, err := s.ListNetworks(context.Background(), cloud.PageReq{Limit: 50})
		if err != nil {
			t.Fatalf("ListNetworks(%s) error = %v", region, err)
		}
		f, _, err := s.ListFirewalls(context.Background(), cloud.PageReq{Limit: 50})
		if err != nil {
			t.Fatalf("ListFirewalls(%s) error = %v", region, err)
		}
		networks = append(networks, ids(n, func(v cloud.GCPNetwork) string { return v.ID }))
		firewalls = append(firewalls, ids(f, func(v cloud.GCPFirewall) string { return v.ID }))
	}
	if !slices.Equal(networks[0], networks[1]) || !slices.Equal(networks[0], []string{"default", "prod-vpc"}) {
		t.Errorf("networks per region = %v, want both [default prod-vpc]", networks)
	}
	if !slices.Equal(firewalls[0], firewalls[1]) || !slices.Equal(firewalls[0], []string{"allow-ssh", "allow-https"}) {
		t.Errorf("firewalls per region = %v, want both [allow-ssh allow-https]", firewalls)
	}
}

func TestSessionErrors_EC13(t *testing.T) {
	tokenErr := &url.Error{Op: "Get", URL: "https://compute.googleapis.com/compute/v1/projects/p/aggregated/instances",
		Err: &oauth2.RetrieveError{Response: &http.Response{StatusCode: http.StatusBadRequest}, Body: []byte(`{"error":"invalid_grant","error_description":"Invalid JWT Signature."}`)}}
	cases := []struct {
		name    string
		err     error
		want    cloud.ErrorCode
		message string
	}{
		{"인증 실패 401", apiError(http.StatusUnauthorized, "Request had invalid authentication credentials.", "authError"), cloud.CodeGCPAuthFailed, "Request had invalid authentication credentials."},
		{"토큰 발급 실패", tokenErr, cloud.CodeGCPAuthFailed, "invalid_grant: Invalid JWT Signature."},
		{"권한 부족 403", apiError(http.StatusForbidden, "Required 'compute.instances.list' permission", "forbidden"), cloud.CodeGCPAccessDenied, "Required 'compute.instances.list' permission"},
		{"호출 제한 403 rateLimitExceeded", apiError(http.StatusForbidden, "Rate Limit Exceeded", "rateLimitExceeded"), cloud.CodeGCPThrottled, "Rate Limit Exceeded"},
		{"호출 제한 429", apiError(http.StatusTooManyRequests, "Quota exceeded for quota metric 'Read requests'", "rateLimitExceeded"), cloud.CodeGCPThrottled, "Quota exceeded for quota metric 'Read requests'"},
		{"기타 500", apiError(http.StatusInternalServerError, "Internal error", "backendError"), cloud.CodeGCPUpstream, "Internal error"},
		{"네트워크 오류는 고정 문구", fmt.Errorf("dial tcp 142.250.0.1:443: i/o timeout (%s)", privateKeyPEM(t)), cloud.CodeGCPUpstream, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openSession(t, testRegion, gcpprovider.Clients{Compute: &computeMock{err: tc.err}})

			_, _, err := s.ListInstances(context.Background(), cloud.PageReq{Limit: 10})

			cerr := expectCloudError(t, err, tc.want)
			if tc.message != "" && cerr.Message != tc.message {
				t.Errorf("message = %q, want the GCP message %q", cerr.Message, tc.message)
			}
			for _, leak := range []string{keyMarker(t), "PRIVATE KEY", "googleapi:", "dial tcp", "compute.googleapis.com"} {
				if strings.Contains(cerr.Message, leak) {
					t.Errorf("message = %q, must not contain %q", cerr.Message, leak)
				}
			}
		})
	}
}

func TestSessionGet_EC16(t *testing.T) {
	ctx := context.Background()
	c := &computeMock{instances: []*compute.Instance{inst("us-central1-a", "web-1", "RUNNING")}, subnets: map[string][]*compute.Subnetwork{"us-central1": {{Name: "default"}}}}
	st := &storageMock{buckets: []*storage.Bucket{{Name: "us-logs", Location: "US-CENTRAL1"}, {Name: "multi", Location: "US"}}}
	sq := &sqlMock{instances: []*sqladmin.DatabaseInstance{{Name: "db-us", Region: "us-central1"}}}
	s := openSession(t, testRegion, gcpprovider.Clients{Compute: c, Storage: st, SQL: sq})
	cases := []struct {
		name string
		call func() error
	}{
		{"다른 region zone의 인스턴스", func() error { _, err := s.GetInstance(ctx, "us-central1-a/web-1"); return err }},
		{"없는 인스턴스", func() error { _, err := s.GetInstance(ctx, testRegion+"-a/missing"); return err }},
		{"다른 location의 버킷", func() error { _, err := s.GetBucket(ctx, "us-logs"); return err }},
		{"multi-region 버킷", func() error { _, err := s.GetBucket(ctx, "multi"); return err }},
		{"다른 region의 Cloud SQL", func() error { _, err := s.GetSQLInstance(ctx, "db-us"); return err }},
		{"없는 Cloud SQL", func() error { _, err := s.GetSQLInstance(ctx, "db-missing"); return err }},
		{"다른 region의 서브넷", func() error { _, err := s.GetSubnet(ctx, "default"); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_ = expectCloudError(t, tc.call(), cloud.CodeNotFound)
		})
	}
	if c.gets != 1 {
		t.Errorf("compute GetInstance calls = %d, want 1 (an instance id of another region is rejected without a call)", c.gets)
	}
}

func TestSessionLabel_AC08(t *testing.T) {
	ctx := context.Background()
	applied := map[string]string{"env": "prod", "team": "infra"}
	wantMerged := map[string]string{"env": "prod", "team": "infra", "owner": "ops"}
	wantPrevious := map[string]*string{"env": nil, "team": strp("core")}

	t.Run("인스턴스는 기존 라벨과 합친 전체와 fingerprint를 보낸다", func(t *testing.T) {
		vm := inst(testRegion+"-a", "web-1", "RUNNING")
		vm.Labels = map[string]string{"team": "core", "owner": "ops"}
		c := &computeMock{instances: []*compute.Instance{vm}}
		s := openSession(t, testRegion, gcpprovider.Clients{Compute: c})

		got, err := s.LabelInstance(ctx, testRegion+"-a/web-1", applied)

		if err != nil {
			t.Fatalf("LabelInstance error = %v", err)
		}
		if len(c.setLabels) != 1 || c.setLabels[0].zone != testRegion+"-a" || c.setLabels[0].name != "web-1" ||
			!reflect.DeepEqual(c.setLabels[0].req.Labels, wantMerged) || c.setLabels[0].req.LabelFingerprint != "fp-web-1" {
			t.Fatalf("setLabels calls = %+v, want one call with %v and fingerprint fp-web-1", c.setLabels, wantMerged)
		}
		expectTagResult(t, got, testRegion+"-a/web-1", applied, wantPrevious)
	})

	t.Run("버킷은 합친 라벨로 patch한다", func(t *testing.T) {
		st := &storageMock{buckets: []*storage.Bucket{{Name: "logs", Location: "ASIA-NORTHEAST3", Labels: map[string]string{"team": "core", "owner": "ops"}}}}
		s := openSession(t, testRegion, gcpprovider.Clients{Storage: st})

		got, err := s.LabelBucket(ctx, "logs", applied)

		if err != nil {
			t.Fatalf("LabelBucket error = %v", err)
		}
		if len(st.patches) != 1 || st.patches[0].name != "logs" || !reflect.DeepEqual(st.patches[0].labels, wantMerged) {
			t.Fatalf("bucket patches = %+v, want one patch with %v", st.patches, wantMerged)
		}
		expectTagResult(t, got, "logs", applied, wantPrevious)
	})

	t.Run("Cloud SQL은 합친 user label로 patch한다", func(t *testing.T) {
		sq := &sqlMock{instances: []*sqladmin.DatabaseInstance{{Name: "db-prod", Region: testRegion,
			Settings: &sqladmin.Settings{UserLabels: map[string]string{"team": "core", "owner": "ops"}}}}}
		s := openSession(t, testRegion, gcpprovider.Clients{SQL: sq})

		got, err := s.LabelSQLInstance(ctx, "db-prod", applied)

		if err != nil {
			t.Fatalf("LabelSQLInstance error = %v", err)
		}
		if len(sq.patches) != 1 || sq.patches[0].name != "db-prod" || !reflect.DeepEqual(sq.patches[0].labels, wantMerged) {
			t.Fatalf("SQL patches = %+v, want one patch with %v", sq.patches, wantMerged)
		}
		expectTagResult(t, got, "db-prod", applied, wantPrevious)
	})

	t.Run("다른 region의 자원은 수정 호출 없이 RESOURCE_NOT_FOUND", func(t *testing.T) {
		c := &computeMock{instances: []*compute.Instance{inst("us-central1-a", "web-1", "RUNNING")}}
		st := &storageMock{buckets: []*storage.Bucket{{Name: "us-logs", Location: "US-CENTRAL1"}}}
		sq := &sqlMock{instances: []*sqladmin.DatabaseInstance{{Name: "db-us", Region: "us-central1"}}}
		s := openSession(t, testRegion, gcpprovider.Clients{Compute: c, Storage: st, SQL: sq})
		_, err1 := s.LabelInstance(ctx, "us-central1-a/web-1", applied)
		_, err2 := s.LabelBucket(ctx, "us-logs", applied)
		_, err3 := s.LabelSQLInstance(ctx, "db-us", applied)
		for _, err := range []error{err1, err2, err3} {
			_ = expectCloudError(t, err, cloud.CodeNotFound)
		}
		if len(c.setLabels)+len(st.patches)+len(sq.patches) != 0 {
			t.Errorf("label calls = %d, want 0", len(c.setLabels)+len(st.patches)+len(sq.patches))
		}
	})
}

func expectTagResult(t *testing.T, got cloud.TagResult, id string, applied map[string]string, previous map[string]*string) {
	t.Helper()
	if got.ID != id || !reflect.DeepEqual(got.Applied, applied) || len(got.Previous) != len(previous) {
		t.Fatalf("result = %+v, want id %s, applied %v, previous keys of %v", got, id, applied, applied)
	}
	for k, w := range previous {
		g, ok := got.Previous[k]
		if !ok || (w == nil) != (g == nil) || (w != nil && *g != *w) {
			t.Errorf("previous[%q] = %v, want %v", k, g, w)
		}
	}
}

func strp(s string) *string { return &s }

func TestSessionStart_AC09(t *testing.T) {
	c := &computeMock{instances: []*compute.Instance{inst(testRegion+"-a", "web-1", "TERMINATED")}}
	s := openSession(t, testRegion, gcpprovider.Clients{Compute: c})

	got, err := s.StartInstance(context.Background(), testRegion+"-a/web-1")

	if err != nil {
		t.Fatalf("StartInstance error = %v", err)
	}
	if !slices.Equal(c.starts, []string{testRegion + "-a/web-1"}) {
		t.Fatalf("start calls = %v, want one call", c.starts)
	}
	want := cloud.StartResult{ID: testRegion + "-a/web-1", PreviousState: "TERMINATED", State: "PROVISIONING", Changed: true}
	if got != want {
		t.Errorf("result = %+v, want %+v (state read again after the start call)", got, want)
	}
}

func TestSessionStart_EC14(t *testing.T) {
	c := &computeMock{instances: []*compute.Instance{inst(testRegion+"-a", "web-1", "RUNNING")}}
	s := openSession(t, testRegion, gcpprovider.Clients{Compute: c})

	got, err := s.StartInstance(context.Background(), testRegion+"-a/web-1")

	if err != nil {
		t.Fatalf("StartInstance error = %v", err)
	}
	if len(c.starts) != 0 {
		t.Fatalf("start calls = %v, want none", c.starts)
	}
	want := cloud.StartResult{ID: testRegion + "-a/web-1", PreviousState: "RUNNING", State: "RUNNING", Changed: false}
	if got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}
