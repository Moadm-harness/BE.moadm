package prompt

import (
	"context"
	"errors"
	"testing"
	"time"
)

func waitCalls(t *testing.T, f *Fake, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for len(f.Calls()) < n {
		if time.Now().After(deadline) {
			t.Fatalf("fake got %d calls, want %d", len(f.Calls()), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// One dialog at a time keeps the "one window" promise of AC-13 when calls overlap.
func TestAC13_Serialize_OneWindowAtATime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	release := make(chan struct{})
	fake := NewFake(Answer{Password: "first", Block: release}, Answer{Password: "second"})
	p := Serialize(fake)
	if p == nil {
		t.Fatal("Serialize returned nil")
	}

	type res struct {
		pw  string
		err error
	}
	first, second := make(chan res, 1), make(chan res, 1)
	go func() { pw, err := p.Password(ctx, Request{Action: "get"}); first <- res{pw, err} }()
	waitCalls(t, fake, 1)
	go func() { pw, err := p.Password(ctx, Request{Action: "unlock"}); second <- res{pw, err} }()

	time.Sleep(100 * time.Millisecond)
	if n := len(fake.Calls()); n != 1 {
		t.Fatalf("second dialog opened while the first is open: %d calls", n)
	}
	close(release)
	for _, ch := range []chan res{first, second} {
		select {
		case r := <-ch:
			if r.err != nil {
				t.Fatalf("Password: %v", r.err)
			}
		case <-ctx.Done():
			t.Fatal("Password did not return")
		}
	}
	if n := len(fake.Calls()); n != 2 {
		t.Fatalf("fake calls = %d, want 2", n)
	}
}

func TestEC09_Headless_Detection(t *testing.T) {
	env := func(kv map[string]string) func(string) string {
		return func(k string) string { return kv[k] }
	}
	tests := []struct {
		name string
		goos string
		env  map[string]string
		want bool
	}{
		{"linux without display", "linux", nil, true},
		{"linux with X11", "linux", map[string]string{"DISPLAY": ":0"}, false},
		{"linux with wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, false},
		{"windows", "windows", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := headless(tt.goos, env(tt.env)); got != tt.want {
				t.Fatalf("headless = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEC08_DialogTimeout_ReturnsErrTimeout(t *testing.T) {
	if dialogTimeout != 60*time.Second {
		t.Fatalf("dialogTimeout = %v, want 60s", dialogTimeout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := withDialogTimeout(ctx, 30*time.Millisecond, func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
}
