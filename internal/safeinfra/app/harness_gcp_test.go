package app_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/app"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const (
	gcpRegion       = "asia-northeast3"
	testProjectID   = "safeinfra-test-123"
	testKeyID       = "0123456789abcdef0123456789abcdef0123abcd"
	testClientEmail = "safeinfra@safeinfra-test-123.iam.gserviceaccount.com"
)

var testKey struct {
	once sync.Once
	pem  string
	err  error
}

// testPrivateKeyPEM returns one RSA key for the whole test binary; generating it is slow.
func testPrivateKeyPEM(t *testing.T) string {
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

// privateKeyMarker is a line of the PEM body; finding it anywhere means the private key leaked.
func privateKeyMarker(t *testing.T) string {
	t.Helper()
	return strings.Split(testPrivateKeyPEM(t), "\n")[2]
}

// serviceAccountJSON returns a key file like the one GCP issues. A nil value in overrides removes the field.
func serviceAccountJSON(t *testing.T, overrides map[string]any) string {
	t.Helper()
	fields := map[string]any{
		"type":                        "service_account",
		"project_id":                  testProjectID,
		"private_key_id":              testKeyID,
		"private_key":                 testPrivateKeyPEM(t),
		"client_email":                testClientEmail,
		"client_id":                   "111111111111111111111",
		"auth_uri":                    "https://accounts.google.com/o/oauth2/auth",
		"token_uri":                   cloud.GCPTokenURL,
		"auth_provider_x509_cert_url": "https://www.googleapis.com/oauth2/v1/certs",
		"universe_domain":             "googleapis.com",
	}
	for k, v := range overrides {
		if v == nil {
			delete(fields, k)
		} else {
			fields[k] = v
		}
	}
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal service account: %v", err)
	}
	return string(b)
}

func gcpCredentialBody(alias, serviceAccount string) map[string]any {
	return map[string]any{"provider": "gcp", "alias": alias, "service_account_json": serviceAccount}
}

func (e *env) addGCPCredential(t *testing.T, access, alias string) map[string]any {
	t.Helper()
	r := e.request(t, http.MethodPost, "/cloud-credentials", gcpCredentialBody(alias, serviceAccountJSON(t, nil)), access)
	if r.status != http.StatusCreated {
		t.Fatalf("register GCP credential %s: %s", alias, r)
	}
	return r.object(t)
}

// newMixedActor logs in, registers AWS aliases and GCP aliases, and connects an MCP client.
func (e *env) newMixedActor(t *testing.T, email string, awsAliases, gcpAliases []string) actor {
	t.Helper()
	s := e.login(t, email)
	for _, a := range awsAliases {
		e.addCredential(t, s.access, a)
	}
	for _, a := range gcpAliases {
		e.addGCPCredential(t, s.access, a)
	}
	m := e.mcpLogin(t, s)
	return actor{browser: s, tokens: m, cs: e.connectMCP(t, m.access)}
}

func withGCP(f *fakeGCP) envOption {
	return func(d *app.Deps) { d.GCP = f }
}

// fakeGCP is the GCP provider fake. Every call (validation, Open, session) is counted.
type fakeGCP struct {
	mu            sync.Mutex
	validateErr   error
	callErr       error
	validateCalls int
	openCalls     int
	sessionCalls  int
	validated     []cloud.Credentials
	opened        []openArgs

	instances []cloud.GCPInstance
	buckets   []cloud.GCPBucket
	sql       []cloud.GCPSQLInstance
	networks  []cloud.GCPNetwork
	subnets   []cloud.GCPSubnet
	firewalls []cloud.GCPFirewall

	labelCalls []tagCall
	startCalls []string
}

func newFakeGCP() *fakeGCP {
	f := &fakeGCP{}
	for i := range 120 {
		zone := gcpRegion + "-" + string(rune('a'+i%2))
		name := fmt.Sprintf("web-%d", i+1)
		f.instances = append(f.instances, cloud.GCPInstance{ID: zone + "/" + name, Name: name, Zone: zone, Status: "RUNNING",
			MachineType: "e2-small", InternalIP: "10.0.0.2", Network: "default", Labels: map[string]string{"team": "core"}})
	}
	for i := range 3 {
		n := i + 1
		f.buckets = append(f.buckets, cloud.GCPBucket{ID: fmt.Sprintf("bucket-%d", n), Name: fmt.Sprintf("bucket-%d", n),
			Location: strings.ToUpper(gcpRegion), LocationType: "region", StorageClass: "STANDARD",
			CreatedAt: time.Date(2024, 1, n, 0, 0, 0, 0, time.UTC), Labels: map[string]string{"team": "core"}})
		f.sql = append(f.sql, cloud.GCPSQLInstance{ID: fmt.Sprintf("db-%d", n), Name: fmt.Sprintf("db-%d", n),
			DatabaseVersion: "POSTGRES_16", State: "RUNNABLE", Tier: "db-f1-micro", Region: gcpRegion,
			IPAddresses: []cloud.GCPIPAddress{{Type: "PRIVATE", Address: fmt.Sprintf("10.1.0.%d", n)}}, Labels: map[string]string{"team": "core"}})
		f.networks = append(f.networks, cloud.GCPNetwork{ID: fmt.Sprintf("net-%d", n), Name: fmt.Sprintf("net-%d", n),
			RoutingMode: "REGIONAL", MTU: 1460, SubnetCount: n})
		f.subnets = append(f.subnets, cloud.GCPSubnet{ID: fmt.Sprintf("subnet-%d", n), Name: fmt.Sprintf("subnet-%d", n),
			Network: "net-1", Region: gcpRegion, IPCIDRRange: fmt.Sprintf("10.%d.0.0/20", n)})
		f.firewalls = append(f.firewalls, cloud.GCPFirewall{ID: fmt.Sprintf("allow-%d", n), Name: fmt.Sprintf("allow-%d", n),
			Network: "net-1", Direction: "INGRESS", Priority: 1000, SourceRanges: []string{"0.0.0.0/0"},
			Allowed: []cloud.GCPFirewallRule{{Protocol: "tcp", Ports: []string{"443"}}}})
	}
	return f
}

func (f *fakeGCP) ValidateCredential(_ context.Context, cred cloud.Credentials) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.validateCalls++
	f.validated = append(f.validated, cred)
	if f.validateErr != nil {
		return "", f.validateErr
	}
	var key struct {
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal([]byte(cred.ServiceAccountJSON), &key); err != nil {
		return "", fmt.Errorf("fake: service account JSON: %w", err)
	}
	return key.ProjectID, nil
}

func (f *fakeGCP) Open(_ context.Context, cred cloud.Credentials, region string) (cloud.GCPSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.openCalls++
	f.opened = append(f.opened, openArgs{cred: cred, region: region})
	return &fakeGCPSession{f: f}, nil
}

func (f *fakeGCP) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validateCalls + f.openCalls + f.sessionCalls
}

func (f *fakeGCP) validations() (int, []cloud.Credentials) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validateCalls, slices.Clone(f.validated)
}

func (f *fakeGCP) openedWith() []openArgs {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.opened)
}

func (f *fakeGCP) setValidateErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.validateErr = err
}

func (f *fakeGCP) setCallErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callErr = err
}

func (f *fakeGCP) enter() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessionCalls++
	return f.callErr
}

func (f *fakeGCP) labelCallsSoFar() []tagCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.labelCalls)
}

func (f *fakeGCP) startCallsSoFar() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.startCalls)
}

func (f *fakeGCP) setInstanceStatus(id, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.instances {
		if f.instances[i].ID == id {
			f.instances[i].Status = status
		}
	}
}

func (f *fakeGCP) labelsRef(method, id string) *map[string]string {
	switch method {
	case "LabelBucket":
		for i := range f.buckets {
			if f.buckets[i].ID == id {
				return &f.buckets[i].Labels
			}
		}
	case "LabelSQLInstance":
		for i := range f.sql {
			if f.sql[i].ID == id {
				return &f.sql[i].Labels
			}
		}
	default:
		for i := range f.instances {
			if f.instances[i].ID == id {
				return &f.instances[i].Labels
			}
		}
	}
	return nil
}

func (f *fakeGCP) label(method, id string, labels map[string]string) (cloud.TagResult, error) {
	if err := f.enter(); err != nil {
		return cloud.TagResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := f.labelsRef(method, id)
	if ref == nil {
		return cloud.TagResult{}, &cloud.Error{Code: cloud.CodeNotFound, Message: "resource " + id + " does not exist"}
	}
	res := cloud.NewTagResult(id, *ref, labels)
	*ref = cloud.MergeTags(*ref, labels)
	f.labelCalls = append(f.labelCalls, tagCall{method: method, id: id, tags: maps.Clone(labels)})
	return res, nil
}

type fakeGCPSession struct{ f *fakeGCP }

func (s *fakeGCPSession) ListInstances(_ context.Context, r cloud.PageReq) ([]cloud.GCPInstance, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.instances, r)
}

func (s *fakeGCPSession) GetInstance(_ context.Context, id string) (cloud.GCPInstance, error) {
	if err := s.f.enter(); err != nil {
		return cloud.GCPInstance{}, err
	}
	return fakeGet(s.f.instances, id, func(v cloud.GCPInstance) string { return v.ID })
}

func (s *fakeGCPSession) ListBuckets(_ context.Context, r cloud.PageReq) ([]cloud.GCPBucket, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.buckets, r)
}

func (s *fakeGCPSession) GetBucket(_ context.Context, name string) (cloud.GCPBucket, error) {
	if err := s.f.enter(); err != nil {
		return cloud.GCPBucket{}, err
	}
	return fakeGet(s.f.buckets, name, func(v cloud.GCPBucket) string { return v.ID })
}

func (s *fakeGCPSession) ListSQLInstances(_ context.Context, r cloud.PageReq) ([]cloud.GCPSQLInstance, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.sql, r)
}

func (s *fakeGCPSession) GetSQLInstance(_ context.Context, name string) (cloud.GCPSQLInstance, error) {
	if err := s.f.enter(); err != nil {
		return cloud.GCPSQLInstance{}, err
	}
	return fakeGet(s.f.sql, name, func(v cloud.GCPSQLInstance) string { return v.ID })
}

func (s *fakeGCPSession) ListNetworks(_ context.Context, r cloud.PageReq) ([]cloud.GCPNetwork, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.networks, r)
}

func (s *fakeGCPSession) GetNetwork(_ context.Context, name string) (cloud.GCPNetwork, error) {
	if err := s.f.enter(); err != nil {
		return cloud.GCPNetwork{}, err
	}
	return fakeGet(s.f.networks, name, func(v cloud.GCPNetwork) string { return v.ID })
}

func (s *fakeGCPSession) ListSubnets(_ context.Context, r cloud.PageReq) ([]cloud.GCPSubnet, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.subnets, r)
}

func (s *fakeGCPSession) GetSubnet(_ context.Context, name string) (cloud.GCPSubnet, error) {
	if err := s.f.enter(); err != nil {
		return cloud.GCPSubnet{}, err
	}
	return fakeGet(s.f.subnets, name, func(v cloud.GCPSubnet) string { return v.ID })
}

func (s *fakeGCPSession) ListFirewalls(_ context.Context, r cloud.PageReq) ([]cloud.GCPFirewall, *cloud.PageNext, error) {
	if err := s.f.enter(); err != nil {
		return nil, nil, err
	}
	return fakePage(s.f.firewalls, r)
}

func (s *fakeGCPSession) GetFirewall(_ context.Context, name string) (cloud.GCPFirewall, error) {
	if err := s.f.enter(); err != nil {
		return cloud.GCPFirewall{}, err
	}
	return fakeGet(s.f.firewalls, name, func(v cloud.GCPFirewall) string { return v.ID })
}

func (s *fakeGCPSession) LabelInstance(_ context.Context, id string, labels map[string]string) (cloud.TagResult, error) {
	return s.f.label("LabelInstance", id, labels)
}

func (s *fakeGCPSession) LabelBucket(_ context.Context, name string, labels map[string]string) (cloud.TagResult, error) {
	return s.f.label("LabelBucket", name, labels)
}

func (s *fakeGCPSession) LabelSQLInstance(_ context.Context, name string, labels map[string]string) (cloud.TagResult, error) {
	return s.f.label("LabelSQLInstance", name, labels)
}

// StartInstance mirrors the provider rule: a RUNNING instance is not started again.
func (s *fakeGCPSession) StartInstance(_ context.Context, id string) (cloud.StartResult, error) {
	if err := s.f.enter(); err != nil {
		return cloud.StartResult{}, err
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	for i := range s.f.instances {
		if s.f.instances[i].ID != id {
			continue
		}
		prev := s.f.instances[i].Status
		if prev == "RUNNING" {
			return cloud.StartResult{ID: id, PreviousState: prev, State: prev}, nil
		}
		s.f.startCalls = append(s.f.startCalls, id)
		s.f.instances[i].Status = "PROVISIONING"
		return cloud.StartResult{ID: id, PreviousState: prev, State: "PROVISIONING", Changed: true}, nil
	}
	return cloud.StartResult{}, &cloud.Error{Code: cloud.CodeNotFound, Message: "instance " + id + " does not exist"}
}
