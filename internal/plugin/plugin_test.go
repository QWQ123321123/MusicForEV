package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/lyrics"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

func TestManifestValidation(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"wrong schema", `{"schemaVersion":2,"id":"ok","name":"Ok","version":"1.0","main":"index.js","capabilities":["search"]}`},
		{"bad id chars", `{"schemaVersion":1,"id":"Bad/Id","name":"Ok","version":"1.0","main":"index.js","capabilities":["search"]}`},
		{"reserved local", `{"schemaVersion":1,"id":"local","name":"Ok","version":"1.0","main":"index.js","capabilities":["search"]}`},
		{"main traversal", `{"schemaVersion":1,"id":"ok","name":"Ok","version":"1.0","main":"../evil.js","capabilities":["search"]}`},
		{"main non js", `{"schemaVersion":1,"id":"ok","name":"Ok","version":"1.0","main":"index.exe","capabilities":["search"]}`},
		{"bare wildcard", `{"schemaVersion":1,"id":"ok","name":"Ok","version":"1.0","main":"index.js","capabilities":["search"],"permissions":{"network":["*"]}}`},
		{"wide wildcard", `{"schemaVersion":1,"id":"ok","name":"Ok","version":"1.0","main":"index.js","capabilities":["search"],"permissions":{"network":["*.com"]}}`},
		{"url in network", `{"schemaVersion":1,"id":"ok","name":"Ok","version":"1.0","main":"index.js","capabilities":["search"],"permissions":{"network":["https://api.example.com"]}}`},
		{"select no options", `{"schemaVersion":1,"id":"ok","name":"Ok","version":"1.0","main":"index.js","capabilities":["search"],"settings":[{"key":"q","label":"Q","type":"select"}]}`},
		{"duplicate setting", `{"schemaVersion":1,"id":"ok","name":"Ok","version":"1.0","main":"index.js","capabilities":["search"],"settings":[{"key":"a","label":"A","type":"text"},{"key":"a","label":"B","type":"text"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndValidateManifest([]byte(tc.raw)); err == nil {
				t.Fatalf("expected error for case %q", tc.name)
			}
		})
	}
}

func TestNetGuardAllowlistSSRFRedirectAndRedaction(t *testing.T) {
	g := NewNetGuard([]string{"api.example.com", "*.cdn.example.com"}, false, []string{"127.0.0.1"})
	if _, err := g.ValidateURL("https://api.example.com/v1/tracks"); err != nil {
		t.Fatalf("expected exact domain allowed: %v", err)
	}
	if _, err := g.ValidateURL("https://a.cdn.example.com/1.flac"); err != nil {
		t.Fatalf("expected subdomain wildcard allowed: %v", err)
	}
	if _, err := g.ValidateURL("https://cdn.example.com/1.flac"); !errors.Is(err, ErrDomainNotAllowed) {
		t.Fatalf("expected bare apex rejected by wildcard, got %v", err)
	}
	if _, err := g.ValidateURL("https://evil.example.org/steal"); !errors.Is(err, ErrDomainNotAllowed) {
		t.Fatalf("expected non-allowlisted domain rejected, got %v", err)
	}
	// Grant must have no effect when manifest does not declare localNetwork: true.
	for _, target := range []string{"http://127.0.0.1:8080/", "http://localhost:3000/", "http://192.168.1.5/", "http://169.254.169.254/latest/meta-data/", "http://100.64.0.1/"} {
		if _, err := g.ValidateURL(target); !errors.Is(err, ErrLocalNetworkDenied) {
			t.Fatalf("expected SSRF block for %s, got %v", target, err)
		}
	}

	// DNS rebinding: allowlisted public hostname resolving to loopback must be blocked at dial time.
	g.resolveIPsFn = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	client := g.NewHTTPClient(2 * time.Second)
	if _, err := client.Get("http://api.example.com/rebind"); !errors.Is(err, ErrLocalNetworkDenied) {
		t.Fatalf("expected DNS rebinding to loopback blocked, got %v", err)
	}

	// Redirect from granted loopback server to ungranted loopback server must be blocked.
	forbiddenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secret-internal"))
	}))
	defer forbiddenSrv.Close()
	allowedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, forbiddenSrv.URL+"/internal", http.StatusFound)
	}))
	defer allowedSrv.Close()
	allowedURL, _ := url.Parse(allowedSrv.URL)

	localGuard := NewNetGuard(nil, true, []string{allowedURL.Host})
	if _, err := localGuard.NewHTTPClient(2 * time.Second).Get(allowedSrv.URL); !errors.Is(err, ErrLocalNetworkDenied) {
		t.Fatalf("expected redirect to ungranted host rejected, got %v", err)
	}

	redacted := RedactText("Authorization: Bearer supersecret123 url=https://user:pw@cdn.example.com/a.mp3?sig=xyz")
	if strings.Contains(redacted, "supersecret123") || strings.Contains(redacted, "pw") || strings.Contains(redacted, "xyz") {
		t.Fatalf("sensitive material leaked in RedactText: %q", redacted)
	}
}

func TestStreamingHTTPClientTunesKeepAliveAndRawBytes(t *testing.T) {
	g := NewNetGuard([]string{"cdn.example.com"}, false, nil)
	client := g.NewStreamingHTTPClient()
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("streaming client transport = %T, want *http.Transport", client.Transport)
	}
	if tr.MaxIdleConnsPerHost != 8 || tr.MaxConnsPerHost != 8 {
		t.Fatalf("expected 8 keep-alive connections per CDN host, got idle=%d max=%d", tr.MaxIdleConnsPerHost, tr.MaxConnsPerHost)
	}
	if !tr.DisableCompression {
		t.Fatal("streaming client must not negotiate compressed range bodies")
	}
	if tr.ReadBufferSize != 64*1024 {
		t.Fatalf("streaming read buffer = %d, want 64 KiB", tr.ReadBufferSize)
	}
}

func TestInstallerZipSlipSymlinkAndCountLimits(t *testing.T) {
	tmp := t.TempDir()
	pluginsDir := filepath.Join(tmp, "plugins")

	makeZip := func(name string, populate func(zw *zip.Writer)) string {
		p := filepath.Join(tmp, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		populate(zw)
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		return p
	}

	slipZip := makeZip("slip.zip", func(zw *zip.Writer) {
		w, _ := zw.Create("../escape.txt")
		_, _ = w.Write([]byte("pwn"))
	})
	if _, err := Install(slipZip, pluginsDir); err == nil {
		t.Fatal("expected ZipSlip archive rejected")
	}

	symlinkZip := makeZip("symlink.zip", func(zw *zip.Writer) {
		hdr := &zip.FileHeader{Name: "link.js"}
		hdr.SetMode(os.ModeSymlink | 0o777)
		w, _ := zw.CreateHeader(hdr)
		_, _ = w.Write([]byte("/etc/passwd"))
	})
	if _, err := Install(symlinkZip, pluginsDir); err == nil {
		t.Fatal("expected symlink archive rejected")
	}

	tooManyZip := makeZip("many.zip", func(zw *zip.Writer) {
		for i := range maxPluginFiles + 2 {
			w, _ := zw.Create(filepath.ToSlash(filepath.Join("dir", string(rune('a'+i%26))+string(rune('0'+i/26))+".txt")))
			_, _ = w.Write([]byte("x"))
		}
	})
	if _, err := Install(tooManyZip, pluginsDir); err == nil {
		t.Fatal("expected oversized file-count archive rejected")
	}

	// Valid wrapped ZIP installs cleanly and strips single root folder.
	goodZip := makeZip("wrapped.zip", func(zw *zip.Writer) {
		w1, _ := zw.Create("demo-wrap/plugin.json")
		_, _ = w1.Write([]byte(`{"schemaVersion":1,"id":"demo-zip","name":"Demo Zip","version":"0.2.0","main":"index.js","capabilities":["search"]}`))
		w2, _ := zw.Create("demo-wrap/index.js")
		_, _ = w2.Write([]byte(`module.exports = { search: function() { return { tracks: [] }; } };`))
	})
	mf, err := Install(goodZip, pluginsDir)
	if err != nil || mf.ID != "demo-zip" {
		t.Fatalf("expected valid wrapped zip to install, got (%+v, %v)", mf, err)
	}
}

func TestRuntimeInfiniteLoopTimeoutRecoveryAndSandboxGlobals(t *testing.T) {
	dir := t.TempDir()
	script := `
	module.exports = {
		search: function(q) {
			if (q === "spin") { while (true) {} }
			if (q === "secret") { return { tracks: [{ id: String(host.secrets.get("k")) }] }; }
			if (q === "globals") {
				return { tracks: [{ id: "1", title: [typeof require, typeof process, typeof child_process, typeof fs].join(",") }] };
			}
			return { tracks: [{ id: "ok", title: "recovered" }] };
		}
	};`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	inst, err := NewInstance(InstanceOptions{
		Manifest: domain.PluginManifest{
			SchemaVersion: 1,
			ID:            "loop-test",
			Name:          "Loop Test",
			Version:       "1.0.0",
			Main:          "index.js",
			Capabilities:  []domain.PluginCapability{domain.CapSearch},
		},
		Dir:         dir,
		Secrets:     newScopedSecrets("loop-test", NewMemorySecretStore()),
		HookTimeout: 120 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewInstance: %v", err)
	}
	defer inst.Close()

	// Ensure dangerous host globals do not exist.
	res, err := inst.Search(context.Background(), "globals", domain.CatalogTrack, 1)
	if err != nil || len(res.Tracks) != 1 || res.Tracks[0].Title != "undefined,undefined,undefined,undefined" {
		t.Fatalf("unexpected globals probe: (%+v, %v)", res, err)
	}
	// Secrets rejected without permissions.secrets: true.
	if _, err := inst.Search(context.Background(), "secret", domain.CatalogTrack, 1); err == nil {
		t.Fatal("expected secrets access denied when undeclared")
	}
	// Infinite loop must interrupt cleanly near deadline.
	start := time.Now()
	if _, err := inst.Search(context.Background(), "spin", domain.CatalogTrack, 1); !errors.Is(err, errHookTimeout) {
		t.Fatalf("expected errHookTimeout, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("infinite loop took too long to interrupt: %v", elapsed)
	}
	// Subsequent hook rebuilds fresh runtime and succeeds.
	rec, err := inst.Search(context.Background(), "ok", domain.CatalogTrack, 1)
	if err != nil || len(rec.Tracks) != 1 || rec.Tracks[0].Title != "recovered" {
		t.Fatalf("expected recovery after interrupt, got (%+v, %v)", rec, err)
	}
}

func TestMockCatalogEndToEndAuthLyricsFallbackStreamAndCache(t *testing.T) {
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
	var gotAuthHeader string
	var srvMu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srvMu.Lock()
		gotAuthHeader = r.Header.Get("Authorization")
		srvMu.Unlock()
		if !strings.HasSuffix(r.URL.Path, ".wav") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		http.ServeContent(w, r, "washi-morning.wav", time.Unix(1, 0), bytes.NewReader(wavData))
	}))
	defer srv.Close()
	parsedSrv, _ := url.Parse(srv.URL)

	var notices []string
	var noticeMu sync.Mutex
	var logs []string
	secrets := NewMemorySecretStore()
	reg := source.NewRegistry()
	mgr := NewManager(ManagerOptions{
		PluginsDir:   filepath.Join(tmp, "plugins"),
		Store:        st,
		Secrets:      secrets,
		Cache:        cacheMgr,
		Registry:     reg,
		AACSupported: true,
		Logger: func(level, pluginID, msg string) {
			noticeMu.Lock()
			logs = append(logs, msg)
			noticeMu.Unlock()
		},
		OnNotice: func(msg string) {
			noticeMu.Lock()
			notices = append(notices, msg)
			noticeMu.Unlock()
		},
	})
	defer mgr.Close()

	mockSrc := filepath.Join("..", "..", "plugins-example", "mock-catalog")
	preview, err := mgr.PreviewImport(mockSrc)
	if err != nil || preview.Manifest.ID != "mock-catalog" {
		t.Fatalf("PreviewImport mock-catalog = (%+v, %v)", preview, err)
	}
	if _, err := mgr.Install(ctx, mockSrc); err != nil {
		t.Fatalf("Install mock-catalog: %v", err)
	}

	// Save non-secret streamBaseUrl and secret apiKey; ensure apiKey never lands in SQLite plugin_settings.
	// Build the fixture values at runtime so the test carries no credential-shaped literals.
	strayValue := strings.Repeat("x", 24)
	secretValue := strings.Repeat("s", 24)
	if err := mgr.SaveConfig(ctx, "mock-catalog",
		map[string]string{"streamBaseUrl": srv.URL, "apiKey": strayValue, "quality": "lossless"},
		map[string]string{"apiKey": secretValue},
	); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	dbCfg, err := st.LoadPluginSettings(ctx, "mock-catalog")
	if err != nil || dbCfg["apiKey"] != "" || dbCfg["streamBaseUrl"] != srv.URL {
		t.Fatalf("unexpected persisted public settings: %+v err=%v", dbCfg, err)
	}
	list := mgr.List()
	if len(list) != 1 || !list[0].SecretSet["apiKey"] || list[0].Settings["apiKey"] != "" {
		t.Fatalf("unexpected PluginInfo secret projection: %+v", list)
	}

	inst := mgr.Instance("mock-catalog")
	if inst == nil {
		t.Fatal("expected mock-catalog runtime active")
	}

	// Browse, search, collection, and enhanced LRC lyrics.
	page, err := inst.Browse(ctx, "", "featured")
	if err != nil || len(page.Tracks) != 2 || len(page.Collections) != 1 {
		t.Fatalf("Browse = (%+v, %v)", page, err)
	}
	sPage, err := inst.Search(ctx, "midnight", domain.CatalogTrack, 1)
	if err != nil || len(sPage.Tracks) != 1 || sPage.Tracks[0].ItemID != "sumi-after-midnight" {
		t.Fatalf("Search = (%+v, %v)", sPage, err)
	}
	col, err := inst.GetCollection(ctx, domain.CatalogAlbum, "quiet-rooms", 1)
	if err != nil || len(col.Tracks) != 2 {
		t.Fatalf("GetCollection = (%+v, %v)", col, err)
	}
	coord := lyrics.NewCoordinator(mgr.LyricsProviders, nil, st)
	doc, err := coord.Resolve(ctx, page.Tracks[0], false)
	if err != nil || doc == nil || doc.Format != domain.LyricFormatEnhanced || doc.Lines[0].Translation == "" {
		t.Fatalf("lyrics Resolve = (%+v, %v)", doc, err)
	}

	// QR / device-code auth flow transitions pending -> authorized -> logout.
	authStart, err := inst.AuthStart(ctx)
	if err != nil || authStart.Status != domain.AuthPending || len(authStart.QRMatrix) == 0 {
		t.Fatalf("AuthStart = (%+v, %v)", authStart, err)
	}
	p1, err := inst.AuthPoll(ctx, authStart.SessionID)
	if err != nil || p1.Status != domain.AuthPending {
		t.Fatalf("first AuthPoll = (%+v, %v)", p1, err)
	}
	p2, err := inst.AuthPoll(ctx, authStart.SessionID)
	if err != nil || p2.Status != domain.AuthAuthorized || p2.AccountLabel != "Mock Listener" {
		t.Fatalf("second AuthPoll = (%+v, %v)", p2, err)
	}

	// Stream must be denied before explicit localNetwork grant.
	if _, err := reg.OpenStream(ctx, page.Tracks[0]); !errors.Is(err, ErrLocalNetworkDenied) {
		t.Fatalf("expected loopback stream denied prior to grant, got %v", err)
	}
	// After granting exact host:port, HE-AAC candidate is skipped and WAV fallback streams cleanly through Range cache.
	mgr.SetLocalGrants("mock-catalog", []string{parsedSrv.Host})
	handle, err := reg.OpenStream(ctx, page.Tracks[0])
	if err != nil {
		t.Fatalf("OpenStream after local grant: %v", err)
	}
	gotBytes, err := io.ReadAll(handle.Reader)
	_ = handle.Close()
	if err != nil || !bytes.Equal(gotBytes, wavData) {
		t.Fatalf("stream bytes mismatch: len=%d want=%d err=%v", len(gotBytes), len(wavData), err)
	}
	srvMu.Lock()
	authHdr := gotAuthHeader
	srvMu.Unlock()
	if !strings.HasPrefix(authHdr, "Bearer mock-token-") {
		t.Fatalf("expected Bearer token from isolated secrets, got %q", authHdr)
	}
	noticeMu.Lock()
	hasFallbackNotice := len(notices) > 0 && strings.Contains(notices[0], "HE-AAC")
	noticeMu.Unlock()
	if !hasFallbackNotice || !strings.Contains(handle.Notice, "HE-AAC") {
		t.Fatalf("expected HE-AAC fallback notice, handle=%q notices=%v", handle.Notice, notices)
	}

	if err := inst.AuthLogout(ctx); err != nil {
		t.Fatalf("AuthLogout: %v", err)
	}
	if _, err := secrets.Get("plugin:mock-catalog:sessionToken"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("expected sessionToken removed on logout, err=%v", err)
	}
}

func buildTinyWAV(samples int) []byte {
	dataSize := samples * 2
	buf := bytes.NewBuffer(make([]byte, 0, 44+dataSize))
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint32(44100))
	_ = binary.Write(buf, binary.LittleEndian, uint32(88200))
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataSize))
	for i := range samples {
		_ = binary.Write(buf, binary.LittleEndian, int16((i%32)*256))
	}
	return buf.Bytes()
}
