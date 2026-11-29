package auth_test

import (
	"context"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
)

func TestVerifier_Q4_IncompleteOKIsNotCachedAsDeny(t *testing.T) {
	cases := map[string]string{
		"missing id":     `{"data":{"status":"active","items":[{"price":{"id":"pri_allowed"}}]}}`,
		"missing status": `{"data":{"id":"sub_active","items":[{"price":{"id":"pri_allowed"}}]}}`,
		"id mismatch":    `{"data":{"id":"sub_other","status":"active","items":[{"price":{"id":"pri_allowed"}}]}}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			env := newVerifierEnv(t, paddleKey)
			env.fake.SetRawBody("sub_active", raw)
			if got := env.verifier.Check(context.Background(), "sub_active"); got != auth.DecisionUnavailable {
				t.Fatalf("Check = %v, want unavailable", got)
			}

			env.fake.SetRawBody("sub_active", "")
			env.fake.SetSubscription("sub_active", "active", allowedPrice)
			env.clock.Advance(auth.FailureBackoff)
			if got := env.verifier.Check(context.Background(), "sub_active"); got != auth.DecisionAllow {
				t.Fatalf("Check after recovery = %v, want allow (no cached deny)", got)
			}
			if got := env.fake.Calls("sub_active"); got != 2 {
				t.Errorf("paddle calls = %d, want 2", got)
			}
		})
	}
}
