package plugin

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

func TestInternetArchivePluginManifestAndInstall(t *testing.T) {
	srcDir := filepath.Join("..", "..", "plugins-example", "internet-archive")
	pluginsDir := filepath.Join(t.TempDir(), "plugins")

	preview, err := PreviewImport(srcDir, pluginsDir)
	if err != nil {
		t.Fatalf("PreviewImport internet-archive: %v", err)
	}
	mf := preview.Manifest
	if mf.ID != "internet-archive" || mf.Permissions.LocalNetwork || mf.Permissions.Secrets {
		t.Fatalf("unexpected internet-archive manifest permissions: %+v", mf)
	}
	if preview.PendingHostAuth {
		t.Fatalf("internet-archive should not require manual host authorization, got hints=%v", preview.HostAuthHints)
	}
	if !mf.HasCapability(domain.CapBrowse) || !mf.HasCapability(domain.CapSearch) || !mf.HasCapability(domain.CapStream) {
		t.Fatalf("expected browse/search/stream capabilities, got %+v", mf.Capabilities)
	}

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ia.db"))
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
		Enabled:    map[string]bool{"internet-archive": true},
	})
	t.Cleanup(mgr.Close)

	if _, err := mgr.Install(ctx, srcDir); err != nil {
		t.Fatalf("Install internet-archive: %v", err)
	}
	inst := mgr.Instance("internet-archive")
	if inst == nil {
		t.Fatal("expected internet-archive instance loaded")
	}
	// resolveStream is pure/stateless and must produce a properly encoded archive.org download URL.
	raw, err := inst.callHook(ctx, "resolveStream", "ird059/01 track name.mp3", "high")
	if err != nil {
		t.Fatalf("callHook resolveStream: %v", err)
	}
	cands, err := decodeStreamCandidates(raw)
	if err != nil || len(cands) != 1 {
		t.Fatalf("decodeStreamCandidates = (%+v, %v)", cands, err)
	}
	res := cands[0]
	wantURL := "https://archive.org/download/ird059/01%20track%20name.mp3"
	if res.URL != wantURL || res.Format != "mp3" || res.Codec != "mp3" {
		t.Fatalf("unexpected stream resolution: %+v (want %s)", res, wantURL)
	}
}

func TestManagerFetchCoverEnforcesNetGuardAndContentType(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.SetRGBA(x, y, color.RGBA{R: 120, G: 150, B: 180, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cover.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBuf.Bytes())
		case "/bad.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html>error</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	parsed, _ := url.Parse(srv.URL)

	ctx := context.Background()
	pluginsDir := filepath.Join(t.TempDir(), "plugins")
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "fc.db"))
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
	})
	t.Cleanup(mgr.Close)

	subsonicDir := filepath.Join("..", "..", "plugins-example", "subsonic")
	if _, err := mgr.Install(ctx, subsonicDir); err != nil {
		t.Fatalf("Install subsonic: %v", err)
	}

	// Before granting loopback host, FetchCover must block SSRF cleanly.
	if _, err := mgr.FetchCover(ctx, "subsonic", srv.URL+"/cover.png"); err == nil {
		t.Fatal("expected FetchCover to block ungranted loopback host")
	}

	// After granting exact host, FetchCover succeeds for PNG and rejects HTML error bodies.
	mgr.SetLocalGrants("subsonic", []string{parsed.Host})
	got, err := mgr.FetchCover(ctx, "subsonic", srv.URL+"/cover.png")
	if err != nil || !bytes.Equal(got, pngBuf.Bytes()) {
		t.Fatalf("FetchCover valid PNG = (%d bytes, %v)", len(got), err)
	}
	if _, err := mgr.FetchCover(ctx, "subsonic", srv.URL+"/bad.html"); err == nil || !strings.Contains(err.Error(), "非图片") {
		t.Fatalf("expected HTML cover rejection, got %v", err)
	}
}

func TestCoverResponseLengthBounds(t *testing.T) {
	payload := bytes.Repeat([]byte{0x5a}, maxCoverBytes+1)
	for _, tc := range []struct {
		name   string
		size   int64
		actual int
		ok     bool
	}{
		{"exact limit", maxCoverBytes, maxCoverBytes, true},
		{"over limit", maxCoverBytes + 1, maxCoverBytes + 1, false},
		{"truncated", 101, 100, false},
		{"extra", 100, 101, false},
		{"chunked", -1, 100, true},
		{"chunked over limit", -1, maxCoverBytes + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := bytes.NewReader(payload[:tc.actual])
			data, err := readCoverResponse(body, tc.size)
			if (err == nil) != tc.ok || (tc.ok && !bytes.Equal(data, payload[:tc.actual])) || (!tc.ok && data != nil) {
				t.Fatalf("got %d bytes, err=%v", len(data), err)
			}
			if tc.size > maxCoverBytes && body.Len() != tc.actual {
				t.Fatal("oversized response read before rejection")
			}
		})
	}
}

func BenchmarkCoverResponse1MiB(b *testing.B) {
	payload := make([]byte, 1<<20)
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	for b.Loop() {
		data, err := readCoverResponse(bytes.NewReader(payload), int64(len(payload)))
		if err != nil || len(data) != len(payload) {
			b.Fatalf("read=%d, err=%v", len(data), err)
		}
	}
}
