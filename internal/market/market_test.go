package market

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"musicforev/internal/domain"
	"musicforev/internal/plugin"
	"musicforev/internal/store"
)

func buildPluginZipBytes(t *testing.T, manifestJSON, indexJS string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w1, _ := zw.Create("plugin.json")
	_, _ = w1.Write([]byte(manifestJSON))
	w2, _ := zw.Create("index.js")
	_, _ = w2.Write([]byte(indexJS))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestSemverAndAggregatePrecedence(t *testing.T) {
	if CompareVersion("v1.2.0", "1.10.0") >= 0 || CompareVersion("1.0.0", "1.0.0-rc.1") <= 0 || CompareVersion("2.0", "2.0.0") != 0 {
		t.Fatal("unexpected CompareVersion ordering")
	}
	catalogs := []SourceCatalog{
		{
			Source: domain.MarketSource{ID: "s1", Name: "Primary", Enabled: true, SortOrder: 0},
			Entries: []domain.MarketEntry{
				{ID: "p-ver", SourceID: "s1", SourceName: "Primary", Name: "Alpha", Version: "1.0.0"},
				{ID: "p-orig", SourceID: "s1", SourceName: "Primary", Name: "Beta", Version: "2.0.0"},
			},
		},
		{
			Source: domain.MarketSource{ID: "s2", Name: "Mirror", Enabled: true, SortOrder: 1},
			Entries: []domain.MarketEntry{
				{ID: "p-ver", SourceID: "s2", SourceName: "Mirror", Name: "Alpha", Version: "1.3.0"},
				{ID: "p-orig", SourceID: "s2", SourceName: "Mirror", Name: "Beta", Version: "1.5.0"},
			},
		},
	}
	installed := []domain.PluginInfo{{Manifest: domain.PluginManifest{ID: "p-orig", Version: "1.2.0"}}}
	origins := map[string]domain.PluginOrigin{"p-orig": {PluginID: "p-orig", SourceID: "s2"}}

	got := Aggregate(catalogs, installed, origins)
	byID := map[string]domain.MarketEntry{}
	for _, e := range got {
		byID[e.ID] = e
	}
	if byID["p-ver"].SourceID != "s2" || byID["p-ver"].Version != "1.3.0" || len(byID["p-ver"].AlsoInSources) != 1 {
		t.Fatalf("expected highest semver winner for p-ver, got %+v", byID["p-ver"])
	}
	if byID["p-orig"].SourceID != "s2" || !byID["p-orig"].UpdateAvailable {
		t.Fatalf("expected installed origin winner with UpdateAvailable for p-orig, got %+v", byID["p-orig"])
	}
}

func TestPublicHTTPSValidationRejectsInsecureAndLocal(t *testing.T) {
	for _, bad := range []string{
		"http://example.org/index.json",
		"file:///etc/passwd",
		"https://127.0.0.1/index.json",
		"https://localhost/index.json",
		"https://192.168.1.2/index.json",
		"https://user:pass@example.org/index.json",
	} {
		if _, err := plugin.ValidatePublicHTTPSURL(bad); err == nil {
			t.Fatalf("expected URL rejected: %s", bad)
		}
	}
	// Default redirect guard also rejects downgrade/loopback.
	client := plugin.NewPublicHTTPSClient(0)
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/evil.zip", nil)
	if err := client.CheckRedirect(req, nil); err == nil {
		t.Fatal("expected CheckRedirect to reject http loopback hop")
	}
}

func TestIndexFetchETagVerifySignatureDigestAndPermissions(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pluginsDir := filepath.Join(tmp, "plugins")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubStr := "ed25519:" + base64.StdEncoding.EncodeToString(pub)

	v1Manifest := `{"schemaVersion":1,"id":"sample-net","name":"Sample Net","version":"1.0.0","main":"index.js","capabilities":["search"],"permissions":{"network":["api.example.org"]}}`
	v2Manifest := `{"schemaVersion":1,"id":"sample-net","name":"Sample Net","version":"2.0.0","main":"index.js","capabilities":["search"],"permissions":{"network":["api.example.org","extra.example.org"],"secrets":true}}`
	js := `module.exports = { search: function() { return { tracks: [] }; } };`
	v1Zip, v1Sum := buildPluginZipBytes(t, v1Manifest, js)
	v2Zip, v2Sum := buildPluginZipBytes(t, v2Manifest, js)
	v1Sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(v1Sum)))

	var activeZip atomic.Pointer[[]byte]
	activeZip.Store(&v1Zip)
	var indexBytes atomic.Pointer[[]byte]
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			hits.Add(1)
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v1"`)
			_, _ = w.Write(*indexBytes.Load())
		case "/pkg.zip":
			_, _ = w.Write(*activeZip.Load())
		case "/huge.json":
			_, _ = w.Write(bytes.Repeat([]byte(" "), int(MaxIndexBytes)+16))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	makeIdx := func(ver string, zipLen int, sum, sig string, perms domain.PluginPermissions, keys []string) []byte {
		raw, _ := json.Marshal(RawIndex{
			SchemaVersion: 1,
			ID:            "test-feed",
			Name:          "Test Feed",
			PublisherKeys: keys,
			Plugins: []RawIndexEntry{{
				ID:           "sample-net",
				Name:         "Sample Net",
				Version:      ver,
				Capabilities: []domain.PluginCapability{domain.CapSearch},
				Permissions:  perms,
				Download:     domain.MarketDownload{URL: srv.URL + "/pkg.zip", SHA256: sum, Size: int64(zipLen)},
				Signature:    sig,
			}},
		})
		return raw
	}
	b := makeIdx("1.0.0", len(v1Zip), v1Sum, v1Sig, domain.PluginPermissions{Network: []string{"api.example.org"}}, []string{pubStr})
	indexBytes.Store(&b)

	allowTestURL := func(raw string) (*url.URL, error) { return url.Parse(raw) }
	svc := NewService(Options{
		Store:         st,
		CacheDir:      filepath.Join(tmp, "market-cache"),
		PluginsDir:    pluginsDir,
		indexClient:   srv.Client(),
		packageClient: srv.Client(),
		validateURL:   allowTestURL,
	})
	defer svc.Close()

	// Oversized index rejected.
	hugeSrc, err := svc.AddSource(ctx, srv.URL+"/huge.json", "Huge")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svc.Refresh(ctx, hugeSrc.ID, nil); err == nil {
		t.Fatal("expected oversized index rejected")
	}
	_ = st.DeleteMarketSource(ctx, hugeSrc.ID)

	src, err := svc.AddSource(ctx, srv.URL+"/index.json", "")
	if err != nil {
		t.Fatal(err)
	}
	_, entries, _, err := svc.Refresh(ctx, src.ID, nil)
	if err != nil || len(entries) != 1 {
		t.Fatalf("Refresh = (%+v, %v)", entries, err)
	}
	// Second refresh sends If-None-Match and reuses cached 304 snapshot.
	_, entries304, _, err := svc.Refresh(ctx, src.ID, nil)
	if err != nil || len(entries304) != 1 || hits.Load() != 2 {
		t.Fatalf("expected ETag 304 reuse, entries=%+v hits=%d err=%v", entries304, hits.Load(), err)
	}

	// Valid signed install preview passes and marks Signed=true.
	prev, err := svc.PrepareInstall(ctx, entries[0])
	if err != nil || !prev.Signed || prev.SHA256 != v1Sum {
		t.Fatalf("PrepareInstall signed = (%+v, %v)", prev, err)
	}
	if _, err := plugin.Install(prev.SourcePath, pluginsDir); err != nil {
		t.Fatalf("Install v1: %v", err)
	}
	_ = os.Remove(prev.SourcePath)

	// Tampered signature rejected.
	badSig := entries[0].Clone()
	badSig.Signature = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	if _, err := svc.PrepareInstall(ctx, badSig); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature, got %v", err)
	}

	// Digest mismatch rejected.
	corrupt := append([]byte(nil), v1Zip...)
	corrupt[0] ^= 0xff
	activeZip.Store(&corrupt)
	if _, err := svc.PrepareInstall(ctx, entries[0]); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch, got %v", err)
	}

	// Size mismatch rejected.
	shorter := v1Zip[:len(v1Zip)-2]
	activeZip.Store(&shorter)
	if _, err := svc.PrepareInstall(ctx, entries[0]); !errors.Is(err, ErrSizeMismatch) {
		t.Fatalf("expected ErrSizeMismatch, got %v", err)
	}

	// Real plugin.json permissions exceeding declared index summary rejected.
	activeZip.Store(&v2Zip)
	underDeclared := domain.MarketEntry{
		SourceID:    src.ID,
		SourceName:  "Test Feed",
		ID:          "sample-net",
		Version:     "2.0.0",
		Permissions: domain.PluginPermissions{Network: []string{"api.example.org"}}, // hides extra.example.org & secrets
		Download:    domain.MarketDownload{URL: srv.URL + "/pkg.zip", SHA256: v2Sum, Size: int64(len(v2Zip))},
	}
	if _, err := svc.PrepareInstall(ctx, underDeclared); err == nil || !strings.Contains(err.Error(), "超出市场索引声明") {
		t.Fatalf("expected under-declared permission error, got %v", err)
	}

	// Properly declared unsigned v2 update surfaces permission escalations and Signed=false.
	honestV2 := underDeclared.Clone()
	honestV2.Permissions = domain.PluginPermissions{Network: []string{"api.example.org", "extra.example.org"}, Secrets: true}
	prev2, err := svc.PrepareInstall(ctx, honestV2)
	if err != nil {
		t.Fatalf("PrepareInstall honest v2: %v", err)
	}
	defer os.Remove(prev2.SourcePath)
	if prev2.Signed || !prev2.Replacing || len(prev2.PermissionEscalations) != 2 {
		t.Fatalf("expected unsigned upgrade with 2 permission escalations, got %+v", prev2)
	}
}

func TestBuiltinDemoSourceOfflineInstall(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pluginsDir := filepath.Join(tmp, "plugins")
	demoFS := os.DirFS(filepath.Join("..", "..", "plugins-example"))

	svc := NewService(Options{
		Store:       st,
		CacheDir:    filepath.Join(tmp, "market-cache"),
		PluginsDir:  pluginsDir,
		DemoFilesFS: demoFS,
	})
	src, added, err := svc.AddBuiltinDemoSource(ctx)
	if err != nil || !added || !src.Builtin {
		t.Fatalf("AddBuiltinDemoSource = (%+v, %v, %v)", src, added, err)
	}
	_, entries, _, err := svc.LoadCached(ctx, nil)
	if err != nil || len(entries) != 3 {
		t.Fatalf("LoadCached demo = (%+v, %v)", entries, err)
	}
	byID := map[string]domain.MarketEntry{}
	for _, entry := range entries {
		byID[entry.ID] = entry
	}
	if _, ok := byID["mock-catalog"]; !ok {
		t.Fatalf("missing mock-catalog entry: %+v", entries)
	}
	subsonic, ok := byID["subsonic"]
	if !ok || !subsonic.Permissions.LocalNetwork || !subsonic.Permissions.Secrets {
		t.Fatalf("missing subsonic entry or permissions: %+v", entries)
	}
	archive, ok := byID["internet-archive"]
	if !ok || archive.Permissions.LocalNetwork || archive.Permissions.Secrets || len(archive.Permissions.Network) == 0 {
		t.Fatalf("missing internet-archive entry or permissions: %+v", entries)
	}
	for _, entry := range []domain.MarketEntry{byID["mock-catalog"], subsonic, archive} {
		prev, err := svc.PrepareInstall(ctx, entry)
		if err != nil || !prev.FromMarket || !prev.TempFile {
			t.Fatalf("PrepareInstall demo %s = (%+v, %v)", entry.ID, prev, err)
		}
		mf, err := plugin.Install(prev.SourcePath, pluginsDir)
		_ = os.Remove(prev.SourcePath)
		if err != nil || mf.ID != entry.ID {
			t.Fatalf("Install demo %s = (%+v, %v)", entry.ID, mf, err)
		}
	}
}
