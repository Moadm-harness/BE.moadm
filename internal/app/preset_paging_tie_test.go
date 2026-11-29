package app_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// Why: the clock never moves here, so every item has the same createdAt and only the id breaks the tie at the page edge.
func collectTwoPages[T any](t *testing.T, e *testEnv, path, auth string, items func(r *response) ([]T, *string), id func(T) string) []string {
	t.Helper()
	first := e.do(http.MethodGet, path+"?limit=2", auth, nil)
	expectStatus(t, first, http.StatusOK)
	page1, next := items(first)
	if len(page1) != 2 || next == nil || *next == "" {
		t.Fatalf("first page = %s, want 2 items and a nextCursor", first)
	}
	second := e.do(http.MethodGet, path+"?limit=2&cursor="+url.QueryEscape(*next), auth, nil)
	expectStatus(t, second, http.StatusOK)
	page2, last := items(second)
	if last != nil {
		t.Errorf("last page nextCursor = %q, want null", *last)
	}
	var got []string
	for _, item := range append(page1, page2...) {
		got = append(got, id(item))
	}
	return got
}

func expectSameIDs(t *testing.T, got, want []string) {
	t.Helper()
	sortedGot, sortedWant := slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(sortedGot, sortedWant) {
		t.Errorf("ids over two pages = %v, want each of %v exactly once", got, want)
	}
}

func TestPresetPaging_SameTimestamp_PublicList(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	var want []string
	for _, label := range []string{"a", "b", "c"} {
		want = append(want, e.publishPreset(seller, admin, 0, makeZip(t, label)).PresetID)
	}
	got := collectTwoPages(t, e, "/v1/presets", "", func(r *response) ([]presetView, *string) {
		var body struct {
			Presets    []presetView `json:"presets"`
			NextCursor *string      `json:"nextCursor"`
		}
		r.decode(t, &body)
		return body.Presets, body.NextCursor
	}, func(p presetView) string { return p.PresetID })
	expectSameIDs(t, got, want)
}

func TestPresetPaging_SameTimestamp_MyPresets(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	var want []string
	for _, label := range []string{"a", "b", "c"} {
		want = append(want, e.createZipPreset(seller, 0, makeZip(t, label)).PresetID)
	}
	got := collectTwoPages(t, e, "/v1/account/presets", bearer(seller.Token), func(r *response) ([]myPresetView, *string) {
		var body struct {
			Presets    []myPresetView `json:"presets"`
			NextCursor *string        `json:"nextCursor"`
		}
		r.decode(t, &body)
		return body.Presets, body.NextCursor
	}, func(p myPresetView) string { return p.PresetID })
	expectSameIDs(t, got, want)
}

func TestPresetPaging_SameTimestamp_MyPurchases(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	var want []string
	for _, label := range []string{"a", "b", "c"} {
		p := e.publishPreset(seller, admin, 0, makeZip(t, label))
		want = append(want, e.purchase(buyer, p.PresetID, http.StatusCreated).PurchaseID)
	}
	got := collectTwoPages(t, e, "/v1/account/purchases", bearer(buyer.Token), func(r *response) ([]purchaseView, *string) {
		var body struct {
			Purchases  []purchaseView `json:"purchases"`
			NextCursor *string        `json:"nextCursor"`
		}
		r.decode(t, &body)
		return body.Purchases, body.NextCursor
	}, func(p purchaseView) string { return p.PurchaseID })
	expectSameIDs(t, got, want)
}
