package main

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestPrintSignature(t *testing.T) {
	var out bytes.Buffer
	if err := printSignature(strings.NewReader(`{"event_id":"evt_1"}`), &out, "secret"); err != nil {
		t.Fatalf("printSignature: %v", err)
	}
	if s := out.String(); !strings.HasPrefix(s, "ts=") || !strings.Contains(s, ";h1=") {
		t.Errorf("signature = %q", s)
	}
	if err := printSignature(strings.NewReader("x"), &out, ""); err == nil {
		t.Errorf("printSignature without a secret succeeded")
	}
	if err := printSignature(strings.NewReader(strings.Repeat("x", 1<<20+1)), &out, "secret"); err == nil {
		t.Errorf("printSignature of a body over 1MB succeeded")
	}
}

func TestServe_RefusesNonLoopback(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, addr := range []string{":8090", "0.0.0.0:8090", "192.168.0.10:8090", "example.com:8090", "no-port"} {
		if err := serve(addr, logger); err == nil {
			t.Errorf("serve(%q) started, want a refusal", addr)
		}
	}
}
