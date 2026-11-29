package app_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSubAC17_KitRoutes_ValidSubscriptionKeepsDevResults(t *testing.T) {
	for _, status := range []string{"active", "trialing", "past_due"} {
		t.Run(status, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			acc, _ := e.subscribedAccount(storedSub{status: status})
			k := e.saveKit(acc, nil, answersPy)
			expectStatus(t, e.do(http.MethodPut, "/v1/kits/"+k.KitID, bearer(acc.Token), map[string]any{"name": "renamed"}), http.StatusOK)
			key := e.connect(acc, k.KitID).AccountKey
			e.remoteKit(key, k.KitID)
		})
	}
	t.Run("newer_subscription_canceled_older_still_valid", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		acc := e.newAccountWithoutSubscription()
		e.insertSubscription(acc.ID, storedSub{paddleID: "sub_old", status: "active", createdAt: paddleStart})
		e.insertSubscription(acc.ID, storedSub{paddleID: "sub_new", status: "canceled", createdAt: paddleStart.Add(24 * time.Hour)})
		expectStatus(t, e.saveKitResponse(acc, nil, answersPy), http.StatusCreated)
	})
}

type kitRouteCall struct {
	name, method, path, auth string
	body                     any
}

func expectAll403(t *testing.T, e *testEnv, calls []kitRouteCall) {
	t.Helper()
	for _, c := range calls {
		r := e.do(c.method, c.path, c.auth, c.body)
		if r.Code != http.StatusForbidden || r.errorCode() != "SUBSCRIPTION_REQUIRED" {
			t.Errorf("%s = %s, want 403 SUBSCRIPTION_REQUIRED", c.name, r)
		}
	}
}

func TestSubEC22_KitRoutes_WithoutValidSubscriptionAre403(t *testing.T) {
	big := `{"name":"` + strings.Repeat("a", 70*1024) + `","answers":{"tool":["claude"],"lang":["py"]}}`

	t.Run("no_history", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		other, _ := e.subscribedAccount(storedSub{status: "active"})
		otherKit := e.saveKit(other, "theirs", answersPy)
		acc := e.newAccountWithoutSubscription()
		key := e.rotateKey(acc)
		auth := bearer(acc.Token)
		otherBefore := e.getKit(other, otherKit.KitID)
		kitsBefore := e.count(`SELECT COUNT(*) FROM kits`)
		keysBefore := e.tableSnapshot("account_keys")

		expectAll403(t, e, []kitRouteCall{
			{"save", http.MethodPost, "/v1/kits", auth, kitBody(nil, answersPy)},
			{"save_invalid_json", http.MethodPost, "/v1/kits", auth, `{"answers":`},
			{"save_over_64KB", http.MethodPost, "/v1/kits", auth, big},
			{"update_other_account_kit", http.MethodPut, "/v1/kits/" + otherKit.KitID, auth, map[string]any{"name": "stolen"}},
			{"update_missing_kit", http.MethodPut, "/v1/kits/" + missingKitID, auth, map[string]any{"name": "x"}},
			{"connect_other_account_kit", http.MethodPost, "/v1/kits/" + otherKit.KitID + "/connection", auth, nil},
			{"connect_missing_kit", http.MethodPost, "/v1/kits/" + missingKitID + "/connection", auth, nil},
			{"remote_other_account_kit", http.MethodGet, "/v1/remote/kits/" + otherKit.KitID, bearer(key), nil},
			{"remote_missing_kit", http.MethodGet, "/v1/remote/kits/" + missingKitID, bearer(key), nil},
		})

		if n := e.count(`SELECT COUNT(*) FROM kits`); n != kitsBefore {
			t.Errorf("kits rows = %d, want %d", n, kitsBefore)
		}
		if got := e.tableSnapshot("account_keys"); got != keysBefore {
			t.Errorf("account_keys changed:\nbefore %s\nafter  %s", keysBefore, got)
		}
		if after := e.getKit(other, otherKit.KitID); !bytes.Equal(after.Body, otherBefore.Body) {
			t.Errorf("other account's kit changed: %s, want %s", after.Body, otherBefore.Body)
		}
	})

	for _, status := range []string{"canceled", "paused"} {
		t.Run(status, func(t *testing.T) {
			e := newEnv(t, withSubscription())
			acc, paddleID := e.subscribedAccount(storedSub{status: "active"})
			k := e.saveKit(acc, "mine", answersPy)
			key := e.connect(acc, k.KitID).AccountKey
			e.exec(`UPDATE subscriptions SET status = ? WHERE paddle_subscription_id = ?`, status, paddleID)
			auth := bearer(acc.Token)
			kitBefore := e.getKit(acc, k.KitID)
			kitsBefore := e.count(`SELECT COUNT(*) FROM kits`)
			keysBefore := e.tableSnapshot("account_keys")

			expectAll403(t, e, []kitRouteCall{
				{"save", http.MethodPost, "/v1/kits", auth, kitBody(nil, answersGo)},
				{"update_own_kit", http.MethodPut, "/v1/kits/" + k.KitID, auth, map[string]any{"name": "changed", "answers": answersGo}},
				{"connect_own_kit", http.MethodPost, "/v1/kits/" + k.KitID + "/connection", auth, nil},
				{"remote_own_kit", http.MethodGet, "/v1/remote/kits/" + k.KitID, bearer(key), nil},
			})

			if n := e.count(`SELECT COUNT(*) FROM kits`); n != kitsBefore {
				t.Errorf("kits rows = %d, want %d", n, kitsBefore)
			}
			if got := e.tableSnapshot("account_keys"); got != keysBefore {
				t.Errorf("account_keys changed:\nbefore %s\nafter  %s", keysBefore, got)
			}
			if after := e.getKit(acc, k.KitID); !bytes.Equal(after.Body, kitBefore.Body) {
				t.Errorf("kit changed: %s, want %s", after.Body, kitBefore.Body)
			}
		})
	}
}

func TestSubEC23_KitRoutes_EntitlementLookupErrorIs500(t *testing.T) {
	e := newEnv(t, withSubscription())
	acc, _ := e.subscribedAccount(storedSub{status: "active"})
	k := e.saveKit(acc, nil, answersPy)
	key := e.connect(acc, k.KitID).AccountKey
	kitsBefore := e.count(`SELECT COUNT(*) FROM kits`)
	e.exec(`DROP TABLE subscriptions`)

	expectError(t, e.saveKitResponse(acc, nil, answersPy), http.StatusInternalServerError, "INTERNAL_ERROR")
	expectError(t, e.remote(key, k.KitID), http.StatusInternalServerError, "INTERNAL_ERROR")
	if n := e.count(`SELECT COUNT(*) FROM kits`); n != kitsBefore {
		t.Errorf("kits rows = %d, want %d (the save handler must not run)", n, kitsBefore)
	}
}

func TestSubEC25_FreeRoutes_WithoutValidSubscriptionKeepDevResults(t *testing.T) {
	t.Run("no_history", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		acc := e.newAccountWithoutSubscription()
		auth := bearer(acc.Token)
		expectStatus(t, e.do(http.MethodGet, "/v1/survey", auth, nil), http.StatusOK)
		expectStatus(t, e.do(http.MethodPost, "/v1/kits/preview", auth, map[string]any{"answers": answersPy}), http.StatusOK)
		expectStatus(t, e.do(http.MethodGet, "/v1/kits", auth, nil), http.StatusOK)
		expectError(t, e.getKit(acc, missingKitID), http.StatusNotFound, "KIT_NOT_FOUND")
		expectError(t, e.do(http.MethodDelete, "/v1/kits/"+missingKitID, auth, nil), http.StatusNotFound, "KIT_NOT_FOUND")
		expectStatus(t, e.do(http.MethodGet, "/v1/account/key", auth, nil), http.StatusOK)
		expectStatus(t, e.do(http.MethodPost, "/v1/account/key", auth, nil), http.StatusCreated)
		expectStatus(t, e.do(http.MethodDelete, "/v1/account/key", auth, nil), http.StatusNoContent)
	})
	t.Run("canceled_owner", func(t *testing.T) {
		e := newEnv(t, withSubscription())
		acc, paddleID := e.subscribedAccount(storedSub{status: "active"})
		k := e.saveKit(acc, nil, answersPy)
		e.exec(`UPDATE subscriptions SET status = 'canceled' WHERE paddle_subscription_id = ?`, paddleID)
		auth := bearer(acc.Token)
		expectStatus(t, e.getKit(acc, k.KitID), http.StatusOK)
		list := e.do(http.MethodGet, "/v1/kits", auth, nil)
		expectStatus(t, list, http.StatusOK)
		if !bytes.Contains(list.Body, []byte(k.KitID)) {
			t.Errorf("kit list %s does not contain %s", list.Body, k.KitID)
		}
		expectStatus(t, e.do(http.MethodDelete, "/v1/kits/"+k.KitID, auth, nil), http.StatusNoContent)
	})
}
