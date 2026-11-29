package paddle_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
)

func TestClient_GetSubscription_Q3_InvalidIDNotSent(t *testing.T) {
	ids := []string{
		"",
		"sub_",
		"sub_X/../a",
		"sub_a/../../customers",
		"sub_ABC",
		"sub_a?x=1",
		"sub_a%2F",
		"pri_abc",
		"sub_" + strings.Repeat("a", 65),
	}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			client, fake := newClient(t, apiKey)
			_, err := client.GetSubscription(context.Background(), id)
			if !errors.Is(err, paddle.ErrInvalidSubscriptionID) {
				t.Errorf("error = %v, want ErrInvalidSubscriptionID", err)
			}
			if n := fake.TotalCalls(); n != 0 {
				t.Errorf("paddle calls = %d, want 0", n)
			}
		})
	}
}
