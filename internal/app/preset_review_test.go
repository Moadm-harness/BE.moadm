package app_test

import (
	"net/http"
	"slices"
	"testing"
)

func TestPresetAC03_Approve_Publishes(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	p := e.createZipPreset(seller, 0, makeZip(t, "v1"))

	r := e.reviewResponse(admin, p.LatestVersion.VersionID, "approve", nil)
	expectStatus(t, r, http.StatusOK)
	var v versionView
	r.decode(t, &v)
	if v.VersionID != p.LatestVersion.VersionID || v.Status != "approved" {
		t.Errorf("approved version = %+v, want %s approved", v, p.LatestVersion.VersionID)
	}
	if !slices.Contains(e.publicIDs(), p.PresetID) {
		t.Errorf("approved preset %s is not in the public list", p.PresetID)
	}
	expectStatus(t, e.getPublicPreset(p.PresetID), http.StatusOK)
}

func TestPresetAC04_Reject_ShowsReason(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	p := e.createZipPreset(seller, 0, makeZip(t, "v1"))
	const reason = "README에 사용 방법이 없습니다."

	r := e.reviewResponse(admin, p.LatestVersion.VersionID, "reject", map[string]string{"reason": reason})
	expectStatus(t, r, http.StatusOK)
	var v versionView
	r.decode(t, &v)
	if v.Status != "rejected" {
		t.Errorf("rejected version status = %q, want rejected", v.Status)
	}

	mine := e.myPresets(seller)
	if len(mine) != 1 {
		t.Fatalf("account presets = %d, want 1", len(mine))
	}
	lv := mine[0].LatestVersion
	if lv.Status != "rejected" || lv.RejectReason == nil || *lv.RejectReason != reason {
		t.Errorf("latestVersion = %+v, want rejected with reason %q", lv, reason)
	}
}

func TestPresetAC05_ResubmitAfterReject(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	p := e.createZipPreset(seller, 0, makeZip(t, "v1"))
	e.reject(admin, p.LatestVersion.VersionID, "파일 구성이 부족합니다.")

	r := e.submitVersionResponse(seller, p.PresetID, map[string]string{"sourceType": "zip"}, makeZip(t, "v2"))
	expectStatus(t, r, http.StatusCreated)
	next := decodeMyPreset(t, r)
	if next.LatestVersion.Status != "pending" || next.LatestVersion.VersionID == p.LatestVersion.VersionID {
		t.Errorf("latestVersion = %+v, want a new pending version (old %s)", next.LatestVersion, p.LatestVersion.VersionID)
	}
}

func TestPresetAC12_NewVersionKeepsApprovedUntilReview(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	v1, v2 := makeZip(t, "v1"), makeZip(t, "v2")
	p := e.publishPreset(seller, admin, 0, v1)
	e.purchase(buyer, p.PresetID, http.StatusCreated)

	next := e.submitZipVersion(seller, p.PresetID, v2)
	expectStatus(t, e.getPublicPreset(p.PresetID), http.StatusOK)
	expectZipBody(t, e.download(buyer, p.PresetID), v1)

	e.approve(admin, next.LatestVersion.VersionID)
	expectZipBody(t, e.download(buyer, p.PresetID), v2)
}

func TestPresetEC02_NonAdminForbidden(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	user := e.newAccount()
	p := e.createZipPreset(seller, 0, makeZip(t, "v1"))
	vid := p.LatestVersion.VersionID

	cases := []struct {
		name, method, path string
		body               any
	}{
		{"list_versions", http.MethodGet, "/v1/admin/preset-versions?status=pending", nil},
		{"review_download", http.MethodGet, "/v1/admin/preset-versions/" + vid + "/download", nil},
		{"approve", http.MethodPost, "/v1/admin/preset-versions/" + vid + "/approve", nil},
		{"reject", http.MethodPost, "/v1/admin/preset-versions/" + vid + "/reject", map[string]string{"reason": "사유"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, e.do(tc.method, tc.path, bearer(user.Token), tc.body), http.StatusForbidden, "FORBIDDEN")
		})
	}
}

func TestPresetEC13_PendingVersionExists(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	p := e.createZipPreset(seller, 0, makeZip(t, "v1"))
	r := e.submitVersionResponse(seller, p.PresetID, map[string]string{"sourceType": "zip"}, makeZip(t, "v2"))
	expectError(t, r, http.StatusConflict, "VERSION_PENDING")
}

func TestPresetEC14_ReviewNonPending(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	approved := e.createZipPreset(seller, 0, makeZip(t, "a"))
	e.approve(admin, approved.LatestVersion.VersionID)
	rejected := e.createZipPreset(seller, 0, makeZip(t, "b"))
	e.reject(admin, rejected.LatestVersion.VersionID, "반려 사유")

	cases := []struct {
		name, versionID, action string
		body                    any
	}{
		{"approve_approved", approved.LatestVersion.VersionID, "approve", nil},
		{"reject_approved", approved.LatestVersion.VersionID, "reject", map[string]string{"reason": "다시 반려"}},
		{"approve_rejected", rejected.LatestVersion.VersionID, "approve", nil},
		{"reject_rejected", rejected.LatestVersion.VersionID, "reject", map[string]string{"reason": "다시 반려"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, e.reviewResponse(admin, tc.versionID, tc.action, tc.body), http.StatusConflict, "VERSION_NOT_PENDING")
		})
	}
}

func TestPresetEC15_RejectWithoutReason(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	p := e.createZipPreset(seller, 0, makeZip(t, "v1"))
	cases := map[string]any{
		"no_body":      nil,
		"empty_object": map[string]string{},
		"empty_reason": map[string]string{"reason": ""},
		"blank_reason": map[string]string{"reason": "   "},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.reviewResponse(admin, p.LatestVersion.VersionID, "reject", body), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
}
