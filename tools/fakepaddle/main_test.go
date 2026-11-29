package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

const testSecret = "pdl_ntfset_fakepaddle_secret_0123456789"

func TestPrintSignature(t *testing.T) {
	body := `{"event_id":"evt_1","event_type":"transaction.completed","data":{"id":"txn_1"}}`
	var out bytes.Buffer
	if err := printSignature(strings.NewReader(body), &out, testSecret); err != nil {
		t.Fatalf("printSignature: %v", err)
	}
	sig := strings.TrimSpace(out.String())
	if !strings.HasPrefix(sig, "ts=") || !strings.Contains(sig, ";h1=") {
		t.Errorf("signature = %q", sig)
	}
	v, err := paddle.NewWebhookVerifier(testSecret, clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.ParseWebhook(sig, []byte(body)); err != nil {
		t.Errorf("server rejects the printed signature: %v", err)
	}
	if err := printSignature(strings.NewReader("x"), &out, ""); err == nil {
		t.Errorf("printSignature without a secret succeeded")
	}
	if err := printSignature(strings.NewReader(strings.Repeat("x", 1<<20+1)), &out, testSecret); err == nil {
		t.Errorf("printSignature of a body over 1MB succeeded")
	}
}

func TestRun_SignUsesWebhookSecretEnv(t *testing.T) {
	t.Setenv(signingKeyEnv, testSecret)
	var out bytes.Buffer
	if err := run([]string{"-sign"}, strings.NewReader(`{}`), &out); err != nil {
		t.Fatalf("run -sign: %v", err)
	}
	if !strings.HasPrefix(out.String(), "ts=") {
		t.Errorf("output = %q, want a Paddle-Signature value", out.String())
	}
	t.Setenv(signingKeyEnv, "")
	if err := run([]string{"-sign"}, strings.NewReader(`{}`), &out); err == nil {
		t.Errorf("run -sign without %s succeeded", signingKeyEnv)
	}
}

func TestRun_RefusesNonLoopback(t *testing.T) {
	for _, addr := range []string{":8090", "0.0.0.0:8090", "192.168.0.10:8090", "example.com:8090", "no-port"} {
		if err := run([]string{"-addr", addr, "-key", "k"}, strings.NewReader(""), &bytes.Buffer{}); err == nil {
			t.Errorf("run -addr %q started, want a refusal", addr)
		}
	}
}
