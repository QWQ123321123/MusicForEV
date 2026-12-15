package plugin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

const myGoFixtureManifest = `{
  "id": "mygo-fixture",
  "name": "MyGo Fixture",
  "version": "1.2.0",
  "description": "fixture for the limited MyGo Music compatibility adapter",
  "main": "index.js",
  "playback": "stream",
  "minAppVersion": "1.0.0",
  "permissions": {"network": ["*"]},
  "settings": [
    {"key": "server", "label": "Server", "type": "text", "required": true},
    {"key": "password", "label": "Password", "type": "password", "required": true}
  ]
}`

const myGoFixtureScript = `
async function search({query}) {
  const base = host.setting("server");
  const password = host.setting("password");
  const response = await fetch(base + "/rest/search3?q=" + encodeURIComponent(query) + "&p=" + encodeURIComponent(password));
  const data = await response.json();
  return {
    tracks: (data.songs || []).map((song) => ({
      id: song.id,
      name: song.title,
      duration: song.duration,
      artists: [{id: "artist-1", name: song.artist}],
      album: {id: "album-1", name: song.album},
    })),
    more: false,
  };
}

function stream({id}) {
  const base = host.setting("server");
  return {url: base + "/rest/stream?id=" + id, type: "wav"};
}

async function lyrics({id}) {
  return {lrc: "[00:01.00]fixture " + id};
}

export { search, stream, lyrics };
`

func writeMyGoFixture(t *testing.T, manifest, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func randomTestSecret(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buf)
}

func TestMyGoImportNormalizesManifestAndPersistsV1(t *testing.T) {
	fixture := writeMyGoFixture(t, myGoFixtureManifest, myGoFixtureScript)
	pluginsDir := filepath.Join(t.TempDir(), "plugins")
	preview, err := PreviewImport(fixture, pluginsDir)
	if err != nil {
		t.Fatalf("PreviewImport: %v", err)
	}
	if preview.Manifest.Runtime != domain.PluginRuntimeMyGoMusic || preview.Manifest.SchemaVersion != domain.PluginSchemaVersion {
		t.Fatalf("manifest was not normalized: %+v", preview.Manifest)
	}
	if !preview.Manifest.HasCapability(domain.CapSearch) || !preview.Manifest.HasCapability(domain.CapStream) || !preview.Manifest.HasCapability(domain.CapLyrics) {
		t.Fatalf("capabilities were not derived: %+v", preview.Manifest.Capabilities)
	}
	if !preview.Manifest.Permissions.LocalNetwork || !preview.Manifest.Permissions.Secrets || len(preview.Manifest.Permissions.Network) != 0 {
		t.Fatalf("wildcard/secret permissions were not mapped safely: %+v", preview.Manifest.Permissions)
	}
	if preview.Manifest.Settings[1].Type != domain.SettingSecret {
		t.Fatalf("password setting was not mapped to a keyring secret: %+v", preview.Manifest.Settings)
	}
	if len(preview.Warnings) == 0 {
		t.Fatal("expected explicit compatibility warnings in the preview")
	}

	manifest, err := Install(fixture, pluginsDir)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(pluginsDir, manifest.ID, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted domain.PluginManifest
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.SchemaVersion != 1 || persisted.Runtime != domain.PluginRuntimeMyGoMusic {
		t.Fatalf("installed plugin.json was not normalized: %s", raw)
	}
	installedScript, err := os.ReadFile(filepath.Join(pluginsDir, manifest.ID, "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(installedScript, []byte("export { search, stream, lyrics };")) {
		t.Fatal("installer should keep the original ESM entry; transformation happens inside the sandbox")
	}
}

func TestMyGoImportRejectsUnsupportedPlugins(t *testing.T) {
	cases := map[string]struct{ manifest, script string }{
		"shell process permission": {
			`{"id":"bad","name":"Bad","version":"1","main":"index.js","playback":"stream","permissions":{"process":["sh"]}}`,
			`export function search() { return {}; }`,
		},
		"commonjs esm mix": {
			`{"id":"bad","name":"Bad","version":"1","main":"index.js","playback":"stream"}`,
			`export function search() { return {}; } module.exports = { search };`,
		},
		"bare package import": {
			`{"id":"bad","name":"Bad","version":"1","main":"index.js","playback":"stream"}`,
			"import x from 'x';\nexport function search() { return {}; }",
		},
		"no compatible capability": {
			`{"id":"bad","name":"Bad","version":"1","main":"index.js","playback":"stream"}`,
			`export function unknownHook() { return {}; }`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fixture := writeMyGoFixture(t, tc.manifest, tc.script)
			if _, err := PreviewImport(fixture, filepath.Join(t.TempDir(), "plugins")); err == nil {
				t.Fatal("expected the import to be rejected")
			}
		})
	}
}

func TestMyGoRuntimeSearchStreamLyricsAndSecretSettings(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cacheMgr, err := cache.NewManagerWithChunkSize(filepath.Join(tmp, "cache"), 8*1024*1024, 4096)
	if err != nil {
		t.Fatal(err)
	}
	wavData := buildTinyWAV(400)
	secretValue := randomTestSecret(t)
	var mu sync.Mutex
	var gotPassword, gotAuthorization string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPassword = r.URL.Query().Get("p")
		gotAuthorization = r.Header.Get("Authorization")
		mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/rest/search3"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"songs":[{"id":"track-1","title":"Autumn","artist":"Fixture","album":"Season","duration":180000}]}`)
		case strings.HasPrefix(r.URL.Path, "/rest/stream"):
			w.Header().Set("Content-Type", "audio/wav")
			http.ServeContent(w, r, "fixture.wav", time.Unix(1, 0), bytes.NewReader(wavData))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	parsedSrv, _ := url.Parse(srv.URL)

	fixture := writeMyGoFixture(t, myGoFixtureManifest, myGoFixtureScript)
	reg := source.NewRegistry()
	secrets := NewMemorySecretStore()
	mgr := NewManager(ManagerOptions{
		PluginsDir:   filepath.Join(tmp, "plugins"),
		Store:        st,
		Secrets:      secrets,
		Cache:        cacheMgr,
		Registry:     reg,
		AACSupported: true,
	})
	defer mgr.Close()
	if _, err := mgr.Install(ctx, fixture); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := mgr.SaveConfig(ctx, "mygo-fixture",
		map[string]string{"server": srv.URL},
		map[string]string{"password": secretValue},
	); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	inst := mgr.Instance("mygo-fixture")
	if inst == nil {
		t.Fatal("expected the MyGo fixture runtime to be active")
	}

	// Fetch to loopback must be blocked until the user grants the exact host.
	if _, err := inst.Search(ctx, "autumn", domain.CatalogTrack, 1); err == nil || !strings.Contains(err.Error(), "本机") {
		t.Fatalf("expected loopback fetch denial before grant, got %v", err)
	} else if strings.Contains(err.Error(), secretValue) {
		t.Fatal("secret must never appear in surfaced errors")
	}

	mgr.SetLocalGrants("mygo-fixture", []string{parsedSrv.Host})
	page, err := inst.Search(ctx, "autumn", domain.CatalogTrack, 1)
	if err != nil || len(page.Tracks) != 1 {
		t.Fatalf("Search = (%+v, %v)", page, err)
	}
	track := page.Tracks[0]
	if track.ItemID != "track-1" || track.Title != "Autumn" || track.Artist != "Fixture" || track.DurationMS != 180000 {
		t.Fatalf("unexpected mapped track: %+v", track)
	}
	mu.Lock()
	if gotPassword != secretValue {
		t.Fatalf("host.setting did not read the keyring secret")
	}
	mu.Unlock()

	lyrics, err := inst.ResolveLyrics(ctx, track)
	if err != nil || lyrics == nil || !strings.Contains(lyrics.RawLRC, "fixture track-1") {
		t.Fatalf("ResolveLyrics = (%+v, %v)", lyrics, err)
	}
	if results, err := inst.SearchLyrics(ctx, "autumn"); err != nil || results != nil {
		t.Fatalf("SearchLyrics should be empty in compatibility mode, got (%+v, %v)", results, err)
	}

	handle, err := reg.OpenStream(ctx, track)
	if err != nil {
		t.Fatalf("OpenStream: %v", err)
	}
	gotBytes, readErr := io.ReadAll(handle.Reader)
	_ = handle.Close()
	if readErr != nil || !bytes.Equal(gotBytes, wavData) {
		t.Fatalf("stream mismatch: len=%d want=%d err=%v", len(gotBytes), len(wavData), readErr)
	}
	mu.Lock()
	if gotAuthorization != "" {
		t.Fatalf("no Authorization header should be invented, got %q", gotAuthorization)
	}
	mu.Unlock()
}

func TestMyGoDefaultExportPreviewHostHintsAndConfigSuggestions(t *testing.T) {
	manifest := `{
  "id": "mygo-default-export",
  "name": "MyGo Default Export",
  "version": "1.0.0",
  "main": "index.js",
  "playback": "stream",
  "permissions": {"network": ["*"]},
  "settings": [
    {"key": "serverUrl", "label": "Server URL", "type": "text", "default": "https://demo.navidrome.org"}
  ]
}`
	script := `
export default {
  async search({query}) {
    return {tracks: [{id: "def-1", name: "Song " + query, duration: 120000, artists: [{name: "A"}]}]};
  },
  stream({id}) {
    return {url: host.setting("serverUrl") + "/stream/" + id};
  }
};
`
	fixture := writeMyGoFixture(t, manifest, script)
	pluginsDir := filepath.Join(t.TempDir(), "plugins")

	preview, err := PreviewImport(fixture, pluginsDir)
	if err != nil {
		t.Fatalf("PreviewImport default export: %v", err)
	}
	if !preview.PendingHostAuth || len(preview.HostAuthHints) == 0 {
		t.Fatalf("expected PendingHostAuth and HostAuthHints, got pending=%v hints=%v", preview.PendingHostAuth, preview.HostAuthHints)
	}
	if !strings.Contains(strings.Join(preview.HostAuthHints, "\n"), "demo.navidrome.org") {
		t.Fatalf("expected default server host in preview hints, got %v", preview.HostAuthHints)
	}
	if !preview.Manifest.HasCapability(domain.CapSearch) || !preview.Manifest.HasCapability(domain.CapStream) {
		t.Fatalf("expected search + stream capabilities from default export, got %+v", preview.Manifest.Capabilities)
	}

	// Verify SuggestPluginHosts extracts both explicit port LAN hosts and bare public domains, and filters already-granted ones.
	suggested := domain.SuggestPluginHosts(preview.Manifest, map[string]string{
		"serverUrl": "http://192.168.1.50:4533/rest",
	}, nil)
	if len(suggested) != 1 || suggested[0] != "192.168.1.50:4533" {
		t.Fatalf("expected suggested=[192.168.1.50:4533], got %v", suggested)
	}
	if afterGrant := domain.SuggestPluginHosts(preview.Manifest, map[string]string{
		"serverUrl": "http://192.168.1.50:4533/rest",
	}, []string{"192.168.1.50:4533"}); len(afterGrant) != 0 {
		t.Fatalf("expected empty suggestions after grant, got %v", afterGrant)
	}

	// Install and execute search hook through the real sandboxed Manager.
	ctx := context.Background()
	if _, err := Install(fixture, pluginsDir); err != nil {
		t.Fatalf("Install default export: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cm, err := cache.NewManager(filepath.Join(t.TempDir(), "cache"), 64*1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(ManagerOptions{
		PluginsDir: pluginsDir,
		Store:      st,
		Secrets:    NewMemorySecretStore(),
		Cache:      cm,
		Registry:   source.NewRegistry(),
		Enabled:    map[string]bool{"mygo-default-export": true},
	})
	t.Cleanup(mgr.Close)
	if err := mgr.ReloadAll(ctx); err != nil {
		t.Fatalf("ReloadAll: %v", err)
	}
	inst := mgr.Instance("mygo-default-export")
	if inst == nil {
		t.Fatal("default export plugin was not loaded")
	}
	page, err := inst.Search(ctx, "mist", domain.CatalogTrack, 1)
	if err != nil || len(page.Tracks) != 1 || page.Tracks[0].Title != "Song mist" {
		t.Fatalf("Search via default export = (%+v, %v)", page, err)
	}
}

func TestMyGoCollectionPaging(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tmp := t.TempDir()
	mgr := NewManager(ManagerOptions{PluginsDir: filepath.Join(tmp, "plugins"), Store: st, Secrets: NewMemorySecretStore(), Registry: source.NewRegistry()})
	defer mgr.Close()
	fixture := writeMyGoFixture(t, myGoFixtureManifest, myGoFixtureScript+`
export function artist({id,page}) {
 const tracks=Array.from({length:page===1?100:1},(_,n)=>({id:String(100*(page-1)+n+1),name:'Song',popularity:42,releaseDate:'2025-10-20'}));
 return {artist:{id,name:'Singer'},tracks,hotTracks:[tracks[0]],albums:[{id:'al',name:'Album'}],total:101,more:page===1};
}
export function album({id,page}) {return {album:{id,name:'Album',trackCount:200},hasMore:page===2,tracks:[{id:String(page)}]}}
export function playlist({id,page}) {return {id,name:'Mix',trackCount:18,tracks:[{id:String(page)}]}}
`)
	if _, err = mgr.Install(ctx, fixture); err != nil {
		t.Fatal(err)
	}
	inst := mgr.Instance("mygo-fixture")
	if inst == nil {
		t.Fatal("missing fixture")
	}
	first, err := inst.GetCollection(ctx, domain.CatalogArtist, "s", 0)
	if err != nil || first.Page != 1 || !first.HasMore || len(first.Tracks) != 100 || first.Collection.TrackCount != 101 || len(first.HotTracks) != 1 || len(first.Albums) != 1 || first.Albums[0].Kind != domain.CatalogAlbum || first.Albums[0].SourceID != "mygo-fixture" {
		t.Fatalf("first page: %v %+v", err, first.Collection)
	}
	last, err := inst.GetCollection(ctx, domain.CatalogArtist, "s", 2)
	if err != nil || last.HasMore || len(last.Tracks) != 1 || last.Tracks[0].ItemID != "101" || last.Tracks[0].Popularity != 42 || last.Tracks[0].ReleaseDate != "2025-10-20" {
		t.Fatalf("second page: %v %+v", err, last)
	}
	album, err := inst.GetCollection(ctx, domain.CatalogAlbum, "al", 2)
	if err != nil || !album.HasMore || album.Collection.TrackCount != 200 || len(album.Tracks) != 1 || album.Tracks[0].ItemID != "2" {
		t.Fatalf("album: %v %+v", err, album)
	}
	mix, err := inst.GetCollection(ctx, domain.CatalogPlaylist, "mix", 3)
	if err != nil || mix.HasMore || mix.Collection.TrackCount != 18 || mix.Collection.Title != "Mix" || len(mix.Tracks) != 1 || mix.Tracks[0].ItemID != "3" {
		t.Fatalf("playlist: %v %+v", err, mix)
	}
}
