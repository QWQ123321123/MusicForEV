package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/plugin"
)

func writeBundledPluginFixture(t *testing.T, root, dirName string, manifest map[string]any) {
	t.Helper()
	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte("function search() { return { tracks: [] }; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func bundledManifest(id string) map[string]any {
	return map[string]any{
		"schemaVersion": 1,
		"id":            id,
		"name":          id,
		"version":       "1.0.0",
		"main":          "index.js",
		"capabilities":  []string{"search"},
		"permissions":   map[string]any{"network": []string{"example.com"}},
	}
}

func directPluginInstall(pluginsDir string, calls *[]string) bundledPluginInstaller {
	return func(_ context.Context, sourcePath string) (domain.PluginManifest, error) {
		*calls = append(*calls, filepath.Base(sourcePath))
		return plugin.Install(sourcePath, pluginsDir)
	}
}

func TestSeedBundledPluginsInstallsAllowlistOnly(t *testing.T) {
	base := t.TempDir()
	bundledRoot := filepath.Join(base, "resources", "plugins")
	pluginsDir := filepath.Join(base, "plugins")
	statePath := filepath.Join(base, "data", bundledPluginsStateFile)

	for _, id := range bundledPluginIDs {
		writeBundledPluginFixture(t, bundledRoot, id, bundledManifest(id))
	}
	// A bundled example must never be seeded even if packaging leaked it.
	writeBundledPluginFixture(t, bundledRoot, "mock-catalog", bundledManifest("mock-catalog"))

	var calls []string
	installed, err := seedBundledPlugins(context.Background(), bundledRoot, pluginsDir, statePath, directPluginInstall(pluginsDir, &calls))
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if !slices.Equal(installed, bundledPluginIDs) {
		t.Fatalf("installed = %v, want %v", installed, bundledPluginIDs)
	}
	if !slices.Equal(calls, bundledPluginIDs) {
		t.Fatalf("install calls = %v, want %v", calls, bundledPluginIDs)
	}
	for _, id := range bundledPluginIDs {
		if _, err := os.Stat(filepath.Join(pluginsDir, id, "plugin.json")); err != nil {
			t.Fatalf("plugin %s not installed: %v", id, err)
		}
	}
	if _, err := os.Stat(filepath.Join(pluginsDir, "mock-catalog")); !os.IsNotExist(err) {
		t.Fatal("example plugin must not be installed")
	}

	state := loadBundledPluginsState(statePath)
	if !slices.Equal(state.Seeded, bundledPluginIDs) {
		t.Fatalf("seeded state = %v, want %v", state.Seeded, bundledPluginIDs)
	}
}

func TestSeedBundledPluginsDoesNotResurrectRemovedPlugins(t *testing.T) {
	base := t.TempDir()
	bundledRoot := filepath.Join(base, "resources", "plugins")
	pluginsDir := filepath.Join(base, "plugins")
	statePath := filepath.Join(base, "data", bundledPluginsStateFile)
	for _, id := range bundledPluginIDs {
		writeBundledPluginFixture(t, bundledRoot, id, bundledManifest(id))
	}

	first := directPluginInstall(pluginsDir, new([]string))
	if _, err := seedBundledPlugins(context.Background(), bundledRoot, pluginsDir, statePath, first); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	// Simulate the user uninstalling both preinstalled plugins.
	for _, id := range bundledPluginIDs {
		if err := os.RemoveAll(filepath.Join(pluginsDir, id)); err != nil {
			t.Fatal(err)
		}
	}

	var calls []string
	installed, err := seedBundledPlugins(context.Background(), bundledRoot, pluginsDir, statePath, directPluginInstall(pluginsDir, &calls))
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if len(installed) != 0 || len(calls) != 0 {
		t.Fatalf("second seed must not reinstall: installed=%v calls=%v", installed, calls)
	}
}

func TestSeedBundledPluginsKeepsExistingInstall(t *testing.T) {
	base := t.TempDir()
	bundledRoot := filepath.Join(base, "resources", "plugins")
	pluginsDir := filepath.Join(base, "plugins")
	statePath := filepath.Join(base, "data", bundledPluginsStateFile)
	writeBundledPluginFixture(t, bundledRoot, "netease", bundledManifest("netease"))
	writeBundledPluginFixture(t, bundledRoot, "kugou-lite", bundledManifest("kugou-lite"))

	// The user already has a newer netease copy from the market.
	existingDir := filepath.Join(pluginsDir, "netease")
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existingDir, "plugin.json"), []byte(`{"keep":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var calls []string
	installed, err := seedBundledPlugins(context.Background(), bundledRoot, pluginsDir, statePath, directPluginInstall(pluginsDir, &calls))
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if !slices.Equal(installed, []string{"kugou-lite"}) || !slices.Equal(calls, []string{"kugou-lite"}) {
		t.Fatalf("installed=%v calls=%v, want only kugou-lite", installed, calls)
	}
	raw, err := os.ReadFile(filepath.Join(existingDir, "plugin.json"))
	if err != nil || string(raw) != `{"keep":true}` {
		t.Fatalf("existing install was overwritten: %q err=%v", raw, err)
	}
}

func TestSeedBundledPluginsRejectsEscalatedPermissions(t *testing.T) {
	base := t.TempDir()
	bundledRoot := filepath.Join(base, "resources", "plugins")
	pluginsDir := filepath.Join(base, "plugins")
	statePath := filepath.Join(base, "data", bundledPluginsStateFile)
	manifest := bundledManifest("netease")
	manifest["permissions"] = map[string]any{"network": []string{"example.com"}, "localNetwork": true}
	writeBundledPluginFixture(t, bundledRoot, "netease", manifest)

	calls := 0
	install := func(context.Context, string) (domain.PluginManifest, error) {
		calls++
		return domain.PluginManifest{}, nil
	}
	installed, err := seedBundledPlugins(context.Background(), bundledRoot, pluginsDir, statePath, install)
	if err == nil {
		t.Fatal("expected permission rejection error")
	}
	if len(installed) != 0 || calls != 0 {
		t.Fatalf("escalated plugin must not install: installed=%v calls=%d", installed, calls)
	}
	if _, statErr := os.Stat(filepath.Join(pluginsDir, "netease")); !os.IsNotExist(statErr) {
		t.Fatal("escalated plugin directory must not exist")
	}
}

func TestSeedBundledPluginsNoBundledDir(t *testing.T) {
	base := t.TempDir()
	statePath := filepath.Join(base, "data", bundledPluginsStateFile)
	installed, err := seedBundledPlugins(context.Background(), filepath.Join(base, "missing"), filepath.Join(base, "plugins"), statePath, nil)
	if err != nil || len(installed) != 0 {
		t.Fatalf("missing bundle must be a no-op: installed=%v err=%v", installed, err)
	}
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Fatal("no marker should be written without a bundled directory")
	}
}

func TestStartupDiscoverLoadsWhenVisible(t *testing.T) {
	const id = "bench-mock"
	root := t.TempDir()
	mf := bundledManifest(id)
	mf["capabilities"] = []string{"browse", "search"}
	mf["permissions"] = map[string]any{"network": []string{}}
	writeBundledPluginFixture(t, root, id, mf)
	script, err := os.ReadFile(filepath.Join("plugins-example", "mock-catalog", "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, id, "index.js"), script, 0600); err != nil {
		t.Fatal(err)
	}
	mgr := plugin.NewManager(plugin.ManagerOptions{PluginsDir: root, Enabled: map[string]bool{id: true}})
	defer mgr.Close()
	if err := mgr.ReloadAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	inst := mgr.Instance(id)
	if inst == nil {
		t.Fatal("offline fixture not loaded")
	}
	if page, err := inst.Browse(t.Context(), "", ""); err != nil || len(page.Tracks) != 2 {
		t.Fatalf("mock catalog: %d tracks, %v", len(page.Tracks), err)
	}
	tracks := []domain.Track{{Key: "local:a", Available: true}}
	for _, test := range []string{"empty", "catalog-first", "provider-first", "hidden", "collection"} {
		t.Run(test, func(t *testing.T) {
			cfg := domain.DefaultSettings()
			cfg.Home.HideDiscover = test == "hidden"
			ctrl := app.New(app.Options{Settings: cfg})
			defer ctrl.Close()
			h := &pluginHost{ctrl: ctrl, mgr: mgr}
			var requests []string
			ctrl.SetHooks(app.Hooks{OnPluginAction: func(a domain.Action) {
				if a.Kind == domain.ActionSelectDiscoverSource {
					requests = append(requests, a.PluginID)
					return
				}
				h.HandleAction(a)
			}})
			if test == "catalog-first" || test == "hidden" {
				ctrl.SetLibraryCatalog(tracks, tracks, true, domain.TagsState{})
			}
			if test == "collection" {
				ctrl.SetDiscover(domain.DiscoverState{CollectionReq: &domain.CatalogCollection{ID: "detail"}})
			}
			h.ensureDefaultDiscover()
			cur := ctrl.ViewSnapshot().Discover
			if cur.SourceID != id || (test != "catalog-first" && len(requests) != 0) {
				t.Fatalf("source=%s requests=%v", cur.SourceID, requests)
			}
			switch test {
			case "collection":
				if cur.CollectionReq == nil || cur.CollectionReq.ID != "detail" {
					t.Fatal("startup discarded active detail")
				}
				return
			case "empty":
				ctrl.Dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavDiscover})
			case "hidden":
				ctrl.Dispatch(domain.Action{Kind: domain.ActionSetHomePreferences, Home: domain.HomePreferences{}})
			case "provider-first":
				ctrl.SetLibraryCatalog(tracks, tracks, true, domain.TagsState{})
				h.loadDeferredBrowse()
			}
			if !slices.Equal(requests, []string{id}) {
				t.Fatalf("browse requests: %v", requests)
			}
			if test != "empty" {
				h.loadDeferredBrowse()
				if len(requests) != 1 {
					t.Fatalf("repeated catalog refresh triggered another request: %v", requests)
				}
			}
		})
	}
}
