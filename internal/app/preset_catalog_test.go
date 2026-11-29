package app_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestPresetAC06_ListPublic_CursorNewestFirst(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	var published []string
	for i := range 3 {
		p := e.publishPreset(seller, admin, 0, makeZip(t, string(rune('a'+i))))
		published = append(published, p.PresetID)
		e.clock.Advance(time.Second)
	}
	unapproved := e.createZipPreset(seller, 0, makeZip(t, "pending"))
	want := []string{published[2], published[1], published[0]}

	type page struct {
		Presets    []presetView `json:"presets"`
		NextCursor *string      `json:"nextCursor"`
	}
	first := e.do(http.MethodGet, "/v1/presets?limit=2", "", nil)
	expectStatus(t, first, http.StatusOK)
	var p1 page
	first.decode(t, &p1)
	if len(p1.Presets) != 2 || p1.NextCursor == nil || *p1.NextCursor == "" {
		t.Fatalf("first page = %s, want 2 presets and a nextCursor", first)
	}

	second := e.do(http.MethodGet, "/v1/presets?limit=2&cursor="+url.QueryEscape(*p1.NextCursor), "", nil)
	expectStatus(t, second, http.StatusOK)
	var p2 page
	second.decode(t, &p2)
	if p2.NextCursor != nil {
		t.Errorf("last page nextCursor = %q, want null", *p2.NextCursor)
	}

	var got []string
	for _, p := range append(p1.Presets, p2.Presets...) {
		got = append(got, p.PresetID)
	}
	if !slices.Equal(got, want) {
		t.Errorf("listed ids = %v, want newest first %v", got, want)
	}
	if slices.Contains(got, unapproved.PresetID) {
		t.Errorf("unapproved preset %s is listed", unapproved.PresetID)
	}
}

func TestPresetAC07_DetailPublic(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	r := e.createPresetResponse(seller, zipFields("상세 프리셋", 12000), makeZip(t, "v1"))
	expectStatus(t, r, http.StatusCreated)
	p := decodeMyPreset(t, r)
	e.approve(admin, p.LatestVersion.VersionID)

	got := e.getPublicPreset(p.PresetID)
	expectStatus(t, got, http.StatusOK)
	var raw map[string]json.RawMessage
	got.decode(t, &raw)
	for _, key := range []string{"presetId", "sellerId", "title", "description", "priceKrw", "createdAt", "updatedAt"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("public detail has no %s: %s", key, got.Body)
		}
	}
	var v presetView
	got.decode(t, &v)
	if v.PresetID != p.PresetID || v.SellerID != seller.ID || v.Title != "상세 프리셋" || v.Description != "설명: 상세 프리셋" || v.PriceKrw != 12000 {
		t.Errorf("public detail = %+v, want the registered values", v)
	}
}

func TestPresetAC14_UnlistOrDelete_HidesButKeepsDownload(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()

	t.Run("unlist", func(t *testing.T) {
		file := makeZip(t, "unlist")
		p := e.publishPreset(seller, admin, 0, file)
		e.purchase(buyer, p.PresetID, http.StatusCreated)
		expectStatus(t, e.patchPreset(seller, p.PresetID, map[string]any{"listed": false}), http.StatusOK)
		expectError(t, e.getPublicPreset(p.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
		if slices.Contains(e.publicIDs(), p.PresetID) {
			t.Errorf("unlisted preset %s is in the public list", p.PresetID)
		}
		expectZipBody(t, e.download(buyer, p.PresetID), file)
	})

	t.Run("delete", func(t *testing.T) {
		file := makeZip(t, "delete")
		p := e.publishPreset(seller, admin, 0, file)
		e.purchase(buyer, p.PresetID, http.StatusCreated)
		expectStatus(t, e.deletePreset(seller, p.PresetID), http.StatusNoContent)
		expectError(t, e.getPublicPreset(p.PresetID), http.StatusNotFound, "PRESET_NOT_FOUND")
		if slices.Contains(e.publicIDs(), p.PresetID) {
			t.Errorf("deleted preset %s is in the public list", p.PresetID)
		}
		expectZipBody(t, e.download(buyer, p.PresetID), file)
	})
}

func TestPresetEC01_AuthRequired(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	now := e.clock.Now()
	expired := signToken(t, jwt.SigningMethodHS256, []byte(testJWTSecret), validClaims(acc.ID, now.Add(-2*time.Hour)))
	badSig := signToken(t, jwt.SigningMethodHS256, []byte("another-secret-0123456789abcdef-0123"), validClaims(acc.ID, now))
	tokens := map[string]string{"no_token": "", "expired": bearer(expired), "bad_signature": bearer(badSig)}

	id, vid := missingPresetID, "6a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	endpoints := []struct{ method, path string }{
		{http.MethodPost, "/v1/presets"},
		{http.MethodPatch, "/v1/presets/" + id},
		{http.MethodDelete, "/v1/presets/" + id},
		{http.MethodPost, "/v1/presets/" + id + "/versions"},
		{http.MethodGet, "/v1/account/presets"},
		{http.MethodPost, "/v1/presets/" + id + "/purchases"},
		{http.MethodGet, "/v1/account/purchases"},
		{http.MethodGet, "/v1/presets/" + id + "/download"},
		{http.MethodGet, "/v1/admin/preset-versions"},
		{http.MethodGet, "/v1/admin/preset-versions/" + vid + "/download"},
		{http.MethodPost, "/v1/admin/preset-versions/" + vid + "/approve"},
		{http.MethodPost, "/v1/admin/preset-versions/" + vid + "/reject"},
	}
	for _, ep := range endpoints {
		for name, auth := range tokens {
			t.Run(ep.method+" "+ep.path+"/"+name, func(t *testing.T) {
				expectError(t, e.do(ep.method, ep.path, auth, nil), http.StatusUnauthorized, "UNAUTHORIZED")
			})
		}
	}
}

func TestPresetEC03_OtherSellerForbidden(t *testing.T) {
	e := newEnv(t)
	owner := e.newAccount()
	other := e.newAccount()
	p := e.createZipPreset(owner, 0, makeZip(t, "v1"))

	t.Run("patch", func(t *testing.T) {
		expectError(t, e.patchPreset(other, p.PresetID, map[string]any{"title": "가로챈 제목"}), http.StatusForbidden, "FORBIDDEN")
	})
	t.Run("delete", func(t *testing.T) {
		expectError(t, e.deletePreset(other, p.PresetID), http.StatusForbidden, "FORBIDDEN")
	})
	t.Run("submit_version", func(t *testing.T) {
		r := e.submitVersionResponse(other, p.PresetID, map[string]string{"sourceType": "zip"}, makeZip(t, "v2"))
		expectError(t, r, http.StatusForbidden, "FORBIDDEN")
	})

	mine := e.myPresets(owner)
	if len(mine) != 1 || mine[0].Title != "프리셋" || mine[0].LatestVersion.VersionID != p.LatestVersion.VersionID {
		t.Errorf("owner presets = %+v, want the original preset unchanged", mine)
	}
}

func TestPresetEC16_NotPublicNotFound(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()

	unapproved := e.createZipPreset(seller, 0, makeZip(t, "pending"))
	unlisted := e.publishPreset(seller, admin, 0, makeZip(t, "unlisted"))
	expectStatus(t, e.patchPreset(seller, unlisted.PresetID, map[string]any{"listed": false}), http.StatusOK)
	deleted := e.publishPreset(seller, admin, 0, makeZip(t, "deleted"))
	expectStatus(t, e.deletePreset(seller, deleted.PresetID), http.StatusNoContent)

	ids := map[string]string{
		"missing":    missingPresetID,
		"not_uuid":   "not-a-uuid",
		"unapproved": unapproved.PresetID,
		"unlisted":   unlisted.PresetID,
		"deleted":    deleted.PresetID,
	}
	for name, id := range ids {
		t.Run(name+"/detail", func(t *testing.T) {
			expectError(t, e.getPublicPreset(id), http.StatusNotFound, "PRESET_NOT_FOUND")
		})
		t.Run(name+"/purchase", func(t *testing.T) {
			expectError(t, e.purchaseResponse(buyer, id), http.StatusNotFound, "PRESET_NOT_FOUND")
		})
	}
}
