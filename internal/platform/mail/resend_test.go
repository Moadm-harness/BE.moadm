package mail

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strings"
	"sync/atomic"
	"testing"
)

const testKey = "re_test_secret_key"

func TestResendSendSuccess(t *testing.T) {
	var got resendRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/emails" {
			t.Errorf("got %s %s, want POST /emails", r.Method, r.URL.Path)
		}
		if h := r.Header.Get("Authorization"); h != "Bearer "+testKey {
			t.Errorf("Authorization = %q", h)
		}
		if h := r.Header.Get("Content-Type"); h != "application/json" {
			t.Errorf("Content-Type = %q", h)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"id":"abc"}`))
	}))
	defer srv.Close()

	r := Resend{APIKey: testKey, From: "Moadm <no-reply@example.com>", Endpoint: srv.URL + "/emails", Client: srv.Client()}
	err := r.Send(context.Background(), Message{To: "user@example.com", Subject: "로그인", Body: "line1\nline2"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got.From != `Moadm <no-reply@example.com>` {
		t.Errorf("from = %q", got.From)
	}
	if len(got.To) != 1 || got.To[0] != "user@example.com" {
		t.Errorf("to = %v", got.To)
	}
	if got.Subject != "로그인" || got.Text != "line1\nline2" {
		t.Errorf("subject/text = %q / %q", got.Subject, got.Text)
	}
}

// Why: net/mail encodes a non-ASCII name as RFC 2047, which Resend rejects with 422 (issue #21).
func TestResendFrom(t *testing.T) {
	cases := map[string]string{
		"no-reply@example.com":                "no-reply@example.com",
		"Moadm <no-reply@example.com>":        "Moadm <no-reply@example.com>",
		"모아덤 <no-reply@example.com>":          "모아덤 <no-reply@example.com>",
		`"Moadm, Inc" <no-reply@example.com>`: "Moadm, Inc <no-reply@example.com>",
	}
	for in, want := range cases {
		addr, err := mail.ParseAddress(in)
		if err != nil {
			t.Fatalf("parse %q: %v", in, err)
		}
		if got := resendFrom(addr); got != want {
			t.Errorf("resendFrom(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResendSendErrorStatus(t *testing.T) {
	for _, status := range []int{http.StatusUnprocessableEntity, http.StatusInternalServerError} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"domain not verified"}`))
		}))
		r := Resend{APIKey: testKey, From: "no-reply@example.com", Endpoint: srv.URL, Client: srv.Client()}
		err := r.Send(context.Background(), Message{To: "user@example.com", Subject: "s", Body: "b"})
		srv.Close()
		if err == nil {
			t.Fatalf("status %d: want error", status)
		}
		if !strings.Contains(err.Error(), "domain not verified") {
			t.Errorf("status %d: error lacks detail: %v", status, err)
		}
		if strings.Contains(err.Error(), testKey) {
			t.Errorf("status %d: error leaks API key: %v", status, err)
		}
	}
}

func TestResendSendInvalidRecipient(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer srv.Close()

	r := Resend{APIKey: testKey, From: "no-reply@example.com", Endpoint: srv.URL, Client: srv.Client()}
	if err := r.Send(context.Background(), Message{To: "not-an-address"}); err == nil {
		t.Fatal("want error")
	}
	if calls.Load() != 0 {
		t.Errorf("server called %d times, want 0", calls.Load())
	}
}
