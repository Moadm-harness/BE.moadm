package app_test

import (
	"net/http"
	"testing"
)

func TestPresetAC11_Download_PaidBuyer(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	buyer := e.newAccount()
	file := makeZip(t, "v1")
	p := e.publishPreset(seller, admin, 0, file)
	e.purchase(buyer, p.PresetID, http.StatusCreated)

	for range 3 {
		expectZipBody(t, e.download(buyer, p.PresetID), file)
	}
}

func TestPresetEC04_DownloadWithoutPurchase(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	admin := e.newAdmin()
	stranger := e.newAccount()
	p := e.publishPreset(seller, admin, 0, makeZip(t, "v1"))
	expectError(t, e.download(stranger, p.PresetID), http.StatusForbidden, "FORBIDDEN")
}

func TestPresetEC05_DownloadPendingPurchase(t *testing.T) {
	e := newEnv(t)
	buyer, p, _ := pendingPurchase(t, e)
	expectError(t, e.download(buyer, p.PresetID), http.StatusForbidden, "FORBIDDEN")
}
