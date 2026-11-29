package app_test

import (
	"fmt"
	"net/http"
	"testing"
)

func TestPresetPrice_CreateNeedsZeroOrAtLeast980(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	file := makeZip(t, "v1")
	for _, price := range []string{"1", "500", "979"} {
		t.Run("rejects_"+price, func(t *testing.T) {
			fields := zipFields("프리셋", 0)
			fields["priceKrw"] = price
			expectError(t, e.createPresetResponse(seller, fields, file), http.StatusBadRequest, "INVALID_REQUEST")
		})
	}
	if got := e.myPresets(seller); len(got) != 0 {
		t.Fatalf("account presets after rejected prices = %d, want 0", len(got))
	}
	for _, price := range []int64{0, 980} {
		t.Run(fmt.Sprintf("accepts_%d", price), func(t *testing.T) {
			if p := e.createZipPreset(seller, price, file); p.PriceKrw != price {
				t.Errorf("priceKrw = %d, want %d", p.PriceKrw, price)
			}
		})
	}
}

func TestPresetPrice_PatchNeedsZeroOrAtLeast980(t *testing.T) {
	e := newEnv(t)
	seller := e.newAccount()
	p := e.createZipPreset(seller, 1000, makeZip(t, "v1"))
	for _, price := range []int64{1, 979} {
		t.Run(fmt.Sprintf("rejects_%d", price), func(t *testing.T) {
			expectError(t, e.patchPreset(seller, p.PresetID, map[string]any{"priceKrw": price}), http.StatusBadRequest, "INVALID_REQUEST")
			if got := e.myPresets(seller); len(got) != 1 || got[0].PriceKrw != 1000 {
				t.Errorf("presets after a rejected price = %+v, want the price kept at 1000", got)
			}
		})
	}
	for _, price := range []int64{980, 0} {
		t.Run(fmt.Sprintf("accepts_%d", price), func(t *testing.T) {
			r := e.patchPreset(seller, p.PresetID, map[string]any{"priceKrw": price})
			expectStatus(t, r, http.StatusOK)
			var got myPresetView
			r.decode(t, &got)
			if got.PriceKrw != price {
				t.Errorf("priceKrw = %d, want %d", got.PriceKrw, price)
			}
		})
	}
}
