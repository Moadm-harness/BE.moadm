package paddle_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

func TestClient_GetSubscription_Q4_IncompleteOKIsUnavailable(t *testing.T) {
	cases := map[string]string{
		"empty data":     `{"data":{}}`,
		"missing id":     `{"data":{"status":"active","items":[{"price":{"id":"pri_a"}}]}}`,
		"missing status": `{"data":{"id":"sub_active","items":[{"price":{"id":"pri_a"}}]}}`,
		"id mismatch":    `{"data":{"id":"sub_other","status":"active","items":[{"price":{"id":"pri_a"}}]}}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			client, fake := newClient(t, apiKey)
			fake.SetRawBody("sub_active", raw)
			_, err := client.GetSubscription(context.Background(), "sub_active")
			if !errors.Is(err, paddle.ErrUnavailable) {
				t.Errorf("error = %v, want ErrUnavailable", err)
			}
		})
	}
}
