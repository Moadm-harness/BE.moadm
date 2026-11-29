package app_test

import (
	"net/http"
	"reflect"
	"testing"
)

const catalogV4Plugins = "catalog_v4_plugins.json"

type pluginView struct {
	ID          string   `json:"id"`
	Marketplace string   `json:"marketplace"`
	Matched     []string `json:"matched"`
	RequiredBy  string   `json:"requiredBy"`
}

type pluginsBody struct {
	Plugins         []pluginView `json:"plugins"`
	InstallCommands []string     `json:"installCommands"`
	Warnings        []string     `json:"warnings"`
}

type remotePluginsBody struct {
	Plugins []struct {
		ID string `json:"id"`
	} `json:"plugins"`
	InstallCommands []string `json:"installCommands"`
}

var wantGoCommands = []string{
	"/plugin marketplace add acme/own-market",
	"/plugin install base-kit@own-market",
	"/plugin install be-kit@own-market",
}

func TestPlugins_PreviewSaveAndRemote(t *testing.T) {
	e := newEnv(t).variant(catalogV4Plugins, nil)
	acc := e.newAccount()
	answers := map[string][]string{"tool": {"claude"}, "lang": {"go"}, "go_detail": {"none"}}

	r := e.do(http.MethodPost, "/v1/kits/preview", bearer(acc.Token), map[string]any{"answers": answers})
	expectStatus(t, r, http.StatusOK)
	var preview pluginsBody
	r.decode(t, &preview)
	if len(preview.Plugins) != 2 || preview.Plugins[0].ID != "base-kit" || preview.Plugins[1].ID != "be-kit" {
		t.Fatalf("plugins = %+v, want base-kit then be-kit", preview.Plugins)
	}
	if !reflect.DeepEqual(preview.InstallCommands, wantGoCommands) {
		t.Errorf("installCommands = %v, want %v", preview.InstallCommands, wantGoCommands)
	}

	k := e.saveKit(acc, "plugins", answers)
	got := e.getKit(acc, k.KitID)
	expectStatus(t, got, http.StatusOK)
	var saved pluginsBody
	got.decode(t, &saved)
	if !reflect.DeepEqual(saved.Plugins, preview.Plugins) || !reflect.DeepEqual(saved.InstallCommands, preview.InstallCommands) {
		t.Errorf("saved kit plugins differ from preview: %+v vs %+v", saved, preview)
	}

	key := e.connect(acc, k.KitID).AccountKey
	rr := e.remote(key, k.KitID)
	expectStatus(t, rr, http.StatusOK)
	var remote remotePluginsBody
	rr.decode(t, &remote)
	if len(remote.Plugins) != 2 || !reflect.DeepEqual(remote.InstallCommands, wantGoCommands) {
		t.Errorf("remote = %+v, want 2 plugins and %v", remote, wantGoCommands)
	}
}

func TestPlugins_OtherToolGetsEmptyLists(t *testing.T) {
	e := newEnv(t).variant(catalogV4Plugins, nil)
	acc := e.newAccount()
	r := e.do(http.MethodPost, "/v1/kits/preview", bearer(acc.Token), map[string]any{"answers": map[string][]string{"tool": {"codex"}, "lang": {"go"}, "go_detail": {"none"}}})
	expectStatus(t, r, http.StatusOK)
	var body pluginsBody
	r.decode(t, &body)
	if body.Plugins == nil || len(body.Plugins) != 0 || body.InstallCommands == nil || len(body.InstallCommands) != 0 {
		t.Errorf("plugins=%v commands=%v, want empty non-nil lists", body.Plugins, body.InstallCommands)
	}
}

// A kit saved before plugin matching has no plugin keys in composition_json. It must still read fine.
func TestPlugins_LegacySnapshotDecodes(t *testing.T) {
	e := newEnv(t).variant(catalogV4Plugins, nil)
	acc := e.newAccount()
	k := e.saveKit(acc, "legacy", map[string][]string{"tool": {"claude"}, "lang": {"go"}, "go_detail": {"none"}})
	if _, err := e.db.Exec(`UPDATE kits SET composition_json = json_remove(json_remove(composition_json, '$.plugins'), '$.installCommands') WHERE id = ?`, k.KitID); err != nil {
		t.Fatalf("strip plugin keys: %v", err)
	}
	r := e.getKit(acc, k.KitID)
	expectStatus(t, r, http.StatusOK)
	var body pluginsBody
	r.decode(t, &body)
	if body.Plugins == nil || len(body.Plugins) != 0 || body.InstallCommands == nil || len(body.InstallCommands) != 0 {
		t.Errorf("legacy kit plugins=%v commands=%v, want empty non-nil lists", body.Plugins, body.InstallCommands)
	}
}
