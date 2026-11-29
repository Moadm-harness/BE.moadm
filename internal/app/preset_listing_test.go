package app_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"
)

func TestPresetList_InvalidPageParams(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	badCursor := base64.RawURLEncoding.EncodeToString([]byte("2026-01-01T00:00:00.000Z|not-a-uuid"))
	queries := []string{"limit=0", "limit=101", "limit=abc", "limit=", "cursor=", "cursor=%%%", "cursor=" + badCursor, "cursor=" + base64.RawURLEncoding.EncodeToString([]byte("yesterday|"+missingPresetID))}
	paths := map[string]account{"/v1/presets": {}, "/v1/account/presets": seller, "/v1/admin/preset-versions": admin}
	for path, acc := range paths {
		for _, q := range queries {
			t.Run(path+"?"+q, func(t *testing.T) {
				auth := ""
				if acc.Token != "" {
					auth = bearer(acc.Token)
				}
				expectError(t, e.do(http.MethodGet, path+"?"+q, auth, nil), http.StatusBadRequest, "INVALID_REQUEST")
			})
		}
	}
	t.Run("bad_review_status", func(t *testing.T) {
		expectError(t, e.do(http.MethodGet, "/v1/admin/preset-versions?status=done", bearer(admin.Token), nil), http.StatusBadRequest, "INVALID_REQUEST")
	})
}

func TestPresetList_MyPresetsPageAndLatestVersion(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	other := e.newAccount()
	admin := e.newAdmin()
	var ids []string
	for i := range 3 {
		p := e.createZipPreset(seller, 0, makeZip(t, string(rune('a'+i))))
		ids = append(ids, p.PresetID)
		e.clock.Advance(time.Second)
	}
	e.createZipPreset(other, 0, makeZip(t, "other"))
	e.reject(admin, e.myPresets(seller)[2].LatestVersion.VersionID, "다시")
	second := e.submitZipVersion(seller, ids[0], makeZip(t, "a2"))

	type page struct {
		Presets    []myPresetView `json:"presets"`
		NextCursor *string        `json:"nextCursor"`
	}
	var p1, p2 page
	r1 := e.do(http.MethodGet, "/v1/account/presets?limit=2", bearer(seller.Token), nil)
	expectStatus(t, r1, http.StatusOK)
	r1.decode(t, &p1)
	if len(p1.Presets) != 2 || p1.NextCursor == nil {
		t.Fatalf("first page = %s", r1)
	}
	r2 := e.do(http.MethodGet, "/v1/account/presets?limit=2&cursor="+url.QueryEscape(*p1.NextCursor), bearer(seller.Token), nil)
	expectStatus(t, r2, http.StatusOK)
	r2.decode(t, &p2)
	if len(p2.Presets) != 1 || p2.NextCursor != nil {
		t.Fatalf("second page = %s", r2)
	}
	all := append(p1.Presets, p2.Presets...)
	if got := []string{all[0].PresetID, all[1].PresetID, all[2].PresetID}; !slices.Equal(got, []string{ids[2], ids[1], ids[0]}) {
		t.Errorf("ids = %v, want newest first %v", got, []string{ids[2], ids[1], ids[0]})
	}
	if all[2].LatestVersion.VersionID != second.LatestVersion.VersionID || all[2].LatestVersion.Status != "pending" || all[2].LatestVersion.RejectReason != nil {
		t.Errorf("latestVersion of the resubmitted preset = %+v, want the new pending version", all[2].LatestVersion)
	}
}

func TestPresetReview_ListDefaultsToPendingAndSkipsDeleted(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	kept := e.createZipPreset(seller, 0, makeZip(t, "kept"))
	gone := e.createZipPreset(seller, 0, makeZip(t, "gone"))
	expectStatus(t, e.deletePreset(seller, gone.PresetID), http.StatusNoContent)

	versionIDs := func(query string) []string {
		r := e.do(http.MethodGet, "/v1/admin/preset-versions"+query, bearer(admin.Token), nil)
		expectStatus(t, r, http.StatusOK)
		var body struct {
			Versions []versionView `json:"versions"`
		}
		r.decode(t, &body)
		var out []string
		for _, v := range body.Versions {
			out = append(out, v.VersionID)
		}
		return out
	}
	if got := versionIDs(""); !slices.Equal(got, []string{kept.LatestVersion.VersionID}) {
		t.Errorf("pending list = %v, want only %s", got, kept.LatestVersion.VersionID)
	}
	if got := versionIDs("?status=approved"); len(got) != 0 {
		t.Errorf("approved list = %v, want empty", got)
	}
	e.approve(admin, kept.LatestVersion.VersionID)
	if got := versionIDs("?status=approved"); !slices.Equal(got, []string{kept.LatestVersion.VersionID}) {
		t.Errorf("approved list = %v, want %s", got, kept.LatestVersion.VersionID)
	}
	for _, action := range []string{"approve", "reject"} {
		expectError(t, e.reviewResponse(admin, gone.LatestVersion.VersionID, action, map[string]string{"reason": "r"}), http.StatusNotFound, "PRESET_VERSION_NOT_FOUND")
	}
	expectError(t, e.do(http.MethodGet, "/v1/admin/preset-versions/"+gone.LatestVersion.VersionID+"/download", bearer(admin.Token), nil), http.StatusNotFound, "PRESET_VERSION_NOT_FOUND")
	expectError(t, e.reviewResponse(admin, "not-a-uuid", "approve", nil), http.StatusNotFound, "PRESET_VERSION_NOT_FOUND")
	expectError(t, e.reviewResponse(admin, missingPresetID, "approve", nil), http.StatusNotFound, "PRESET_VERSION_NOT_FOUND")
}

func TestPresetReview_AdminMayReviewOwnPreset(t *testing.T) {
	e := newEnv(t)
	admin := e.newAdmin()
	p := e.createZipPreset(admin, 0, makeZip(t, "own"))
	v := e.approve(admin, p.LatestVersion.VersionID)
	if v.Status != "approved" || v.PresetID != p.PresetID {
		t.Errorf("approved version = %+v", v)
	}
}

func TestPresetDownload_SellerAndAdminHeaders(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	stranger := e.newAccount()
	file := makeZip(t, "v1")
	sum := sha256.Sum256(file)

	pending := e.createZipPreset(seller, 0, makeZip(t, "pending"))
	expectError(t, e.download(seller, pending.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
	expectError(t, e.download(admin, pending.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
	expectError(t, e.download(stranger, pending.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")

	p := e.publishPreset(seller, admin, 1000, file)
	for _, acc := range []account{seller, admin} {
		r := e.download(acc, p.PresetID)
		expectZipBody(t, r, file)
		if got, want := r.Header.Get("Content-Disposition"), `attachment; filename="`+p.PresetID+`.zip"`; got != want {
			t.Errorf("Content-Disposition = %q, want %q", got, want)
		}
		if got, want := r.Header.Get("ETag"), `"`+hex.EncodeToString(sum[:])+`"`; got != want {
			t.Errorf("ETag = %q, want %q", got, want)
		}
	}
	expectStatus(t, e.patchPreset(seller, p.PresetID, map[string]any{"listed": false}), http.StatusOK)
	expectError(t, e.download(stranger, p.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
	expectZipBody(t, e.download(seller, p.PresetID), file)

	expectStatus(t, e.deletePreset(seller, p.PresetID), http.StatusNoContent)
	expectZipBody(t, e.download(seller, p.PresetID), file)
	expectZipBody(t, e.download(admin, p.PresetID), file)
	expectError(t, e.download(stranger, missingPresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
}

func TestPresetPatch_Rules(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	p := e.createZipPreset(seller, 1000, makeZip(t, "v1"))
	bad := map[string]any{
		"empty_object":   map[string]any{},
		"all_null":       map[string]any{"title": nil, "description": nil, "priceKrw": nil, "listed": nil},
		"negative_price": map[string]any{"priceKrw": -1},
		"price_too_high": map[string]any{"priceKrw": 100000001},
		"price_fraction": `{"priceKrw":1.5}`,
		"price_string":   `{"priceKrw":"1000"}`,
		"empty_title":    map[string]any{"title": "  "},
		"unknown_field":  map[string]any{"title": "새 제목", "status": "approved"},
		"listed_string":  `{"listed":"false"}`,
	}
	for name, body := range bad {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.patchPreset(seller, p.PresetID, body), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}

	r := e.patchPreset(seller, p.PresetID, map[string]any{"title": " 새 제목 ", "priceKrw": 0, "listed": false})
	expectStatus(t, r, http.StatusOK)
	var got myPresetView
	r.decode(t, &got)
	if got.Title != "새 제목" || got.PriceKrw != 0 || got.Listed || got.Description != "설명: 프리셋" || got.LatestVersion.Status != "pending" {
		t.Errorf("patched preset = %+v", got)
	}

	expectError(t, e.patchPreset(seller, "not-a-uuid", map[string]any{"title": "x"}), http.StatusNotFound, "PRESET_NOT_FOUND")
	expectError(t, e.patchPreset(seller, missingPresetID, map[string]any{"title": "x"}), http.StatusNotFound, "PRESET_NOT_FOUND")
	expectStatus(t, e.deletePreset(seller, p.PresetID), http.StatusNoContent)
	expectError(t, e.patchPreset(seller, p.PresetID, map[string]any{"title": "x"}), http.StatusNotFound, "PRESET_NOT_FOUND")
	expectError(t, e.deletePreset(seller, p.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
	if got := e.myPresets(seller); len(got) != 0 {
		t.Errorf("account presets after delete = %d, want 0", len(got))
	}
}
