package paddle_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

const apiKey = "pdl_test_key"

func newClient(t *testing.T, key string) (*paddle.Client, *paddletest.Fake) {
	t.Helper()
	fake, srv := paddletest.NewServer(apiKey)
	t.Cleanup(srv.Close)
	return paddle.NewClient(paddle.Config{APIKey: key, BaseURL: srv.URL, HTTPClient: srv.Client()}), fake
}

func TestClient_GetSubscription_AC10_ParsesSubscription(t *testing.T) {
	client, fake := newClient(t, apiKey)
	fake.SetSubscription("sub_trial", "trialing", "pri_a", "pri_b")

	got, err := client.GetSubscription(context.Background(), "sub_trial")
	if err != nil {
		t.Fatalf("GetSubscription: %v", err)
	}
	want := paddle.Subscription{ID: "sub_trial", Status: "trialing", PriceIDs: []string{"pri_a", "pri_b"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetSubscription = %+v, want %+v", got, want)
	}
}

func TestClient_GetSubscription_EC20_NotFound(t *testing.T) {
	client, _ := newClient(t, apiKey)
	_, err := client.GetSubscription(context.Background(), "sub_missing")
	if !errors.Is(err, paddle.ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestClient_GetSubscription_EC28_Unauthorized(t *testing.T) {
	t.Run("401 wrong api key", func(t *testing.T) {
		client, fake := newClient(t, "wrong_key")
		fake.SetSubscription("sub_active", "active", "pri_a")
		_, err := client.GetSubscription(context.Background(), "sub_active")
		if !errors.Is(err, paddle.ErrUnauthorized) {
			t.Errorf("error = %v, want ErrUnauthorized", err)
		}
	})
	t.Run("403 forbidden", func(t *testing.T) {
		client, fake := newClient(t, apiKey)
		fake.SetResponseCode("sub_active", http.StatusForbidden)
		_, err := client.GetSubscription(context.Background(), "sub_active")
		if !errors.Is(err, paddle.ErrUnauthorized) {
			t.Errorf("error = %v, want ErrUnauthorized", err)
		}
	})
}

func TestClient_GetSubscription_EC29_RateLimited(t *testing.T) {
	client, fake := newClient(t, apiKey)
	fake.SetResponseCode("sub_active", http.StatusTooManyRequests)
	_, err := client.GetSubscription(context.Background(), "sub_active")
	if !errors.Is(err, paddle.ErrUnavailable) {
		t.Errorf("error = %v, want ErrUnavailable", err)
	}
}

func TestClient_GetSubscription_EC22_Unavailable(t *testing.T) {
	t.Run("5xx", func(t *testing.T) {
		client, fake := newClient(t, apiKey)
		fake.SetResponseCode("sub_active", http.StatusBadGateway)
		_, err := client.GetSubscription(context.Background(), "sub_active")
		if !errors.Is(err, paddle.ErrUnavailable) {
			t.Errorf("error = %v, want ErrUnavailable", err)
		}
	})
	t.Run("malformed 200 body", func(t *testing.T) {
		client, fake := newClient(t, apiKey)
		fake.SetRawBody("sub_active", `{"data":`)
		_, err := client.GetSubscription(context.Background(), "sub_active")
		if !errors.Is(err, paddle.ErrUnavailable) {
			t.Errorf("error = %v, want ErrUnavailable", err)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		client, fake := newClient(t, apiKey)
		fake.SetSubscription("sub_active", "active", "pri_a")
		gate := make(chan struct{})
		t.Cleanup(func() { close(gate) })
		fake.SetGate(gate)
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, err := client.GetSubscription(ctx, "sub_active")
		if !errors.Is(err, paddle.ErrUnavailable) {
			t.Errorf("error = %v, want ErrUnavailable", err)
		}
	})
}
