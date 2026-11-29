package main

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestEC22_Run_WithoutToken_FailsToStart(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"missing", map[string]string{}},
		{"empty", map[string]string{"MOADM_ACCOUNT_TOKEN": ""}},
		{"spaces only", map[string]string{"MOADM_ACCOUNT_TOKEN": " \t "}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Why: a free port keeps a wrong implementation from colliding with a real server.
			tt.env["MOADM_ADDR"] = "127.0.0.1:0"
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()

			done := make(chan error, 1)
			var stderr bytes.Buffer
			go func() { done <- run(ctx, func(k string) string { return tt.env[k] }, &stderr) }()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("run returned nil without a token")
				}
			case <-time.After(2 * time.Second):
				cancel()
				select {
				case err := <-done:
					t.Logf("run returned %v after cancel", err)
				case <-time.After(2 * time.Second):
				}
				t.Fatal("run started a server without a token")
			}
		})
	}
}
