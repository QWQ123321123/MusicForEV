package plugin

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

const streamCacheFixtureManifest = `{
  "id": "stream-cache-fixture",
  "name": "Stream Cache Fixture",
  "version": "1.0.0",
  "main": "index.js",
  "playback": "stream",
  "permissions": {"network": ["*"]},
  "settings": [
    {"key": "server", "label": "Server", "type": "text", "required": true}
  ]
}`

// streamCacheFixtureScript performs a real host.http.fetch in the resolve hook so tests
// can count how often the plugin actually performs a remote lookup.
const streamCacheFixtureScript = `
async function stream({id}) {
  const base = host.setting("server");
  const response = await fetch(base + "/resolve?id=" + encodeURIComponent(id));
  const data = await response.json();
  return {url: base + data.path, type: "wav"};
}
export { stream };
`

type streamCacheFixture struct {
	inst *Instance
	reg  *source.Registry
}

func newStreamCacheFixture(t *testing.T, srv *httptest.Server) *streamCacheFixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	cacheMgr, err := cache.NewManagerWithChunkSize(filepath.Join(t.TempDir(), "cache"), 8*1024*1024, 4096)
	if err != nil {
		t.Fatal(err)
	}
	reg := source.NewRegistry()
	mgr := NewManager(ManagerOptions{
		PluginsDir:   filepath.Join(t.TempDir(), "plugins"),
		Store:        st,
		Secrets:      NewMemorySecretStore(),
		Cache:        cacheMgr,
		Registry:     reg,
		AACSupported: true,
	})
	t.Cleanup(func() {
		mgr.Close()
		_ = st.Close()
	})
	fixture := writeMyGoFixture(t, streamCacheFixtureManifest, streamCacheFixtureScript)
	if _, err := mgr.Install(ctx, fixture); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := mgr.SaveConfig(ctx, "stream-cache-fixture", map[string]string{"server": srv.URL}, nil); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	inst := mgr.Instance("stream-cache-fixture")
	if inst == nil {
		t.Fatal("expected the fixture runtime to be active")
	}
	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetLocalGrants("stream-cache-fixture", []string{parsed.Host})
	return &streamCacheFixture{inst: inst, reg: reg}
}

func streamCacheTestTrack() domain.Track {
	return domain.Track{
		Key:        "stream-cache-fixture:track-1",
		SourceID:   "stream-cache-fixture",
		ItemID:     "track-1",
		Title:      "Track",
		DurationMS: 1000,
	}
}

func TestOpenStreamReusesResolvedCandidates(t *testing.T) {
	wavData := buildTinyWAV(400)
	var mu sync.Mutex
	resolves := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/resolve":
			mu.Lock()
			resolves++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"path":"/stream/track-1.wav"}`)
		case "/stream/track-1.wav":
			w.Header().Set("Content-Type", "audio/wav")
			http.ServeContent(w, r, "track-1.wav", time.Unix(1, 0), bytes.NewReader(wavData))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	fx := newStreamCacheFixture(t, srv)

	for attempt := 1; attempt <= 2; attempt++ {
		handle, err := fx.reg.OpenStream(context.Background(), streamCacheTestTrack())
		if err != nil {
			t.Fatalf("OpenStream #%d: %v", attempt, err)
		}
		got, readErr := io.ReadAll(handle.Reader)
		_ = handle.Close()
		if readErr != nil || !bytes.Equal(got, wavData) {
			t.Fatalf("stream #%d mismatch: len=%d want=%d err=%v", attempt, len(got), len(wavData), readErr)
		}
	}

	mu.Lock()
	got := resolves
	mu.Unlock()
	if got != 1 {
		t.Fatalf("resolve calls = %d, want 1 (prewarm and playback must share one lookup)", got)
	}
}

func TestResolveStreamCachedCoalescesConcurrentLookups(t *testing.T) {
	var mu sync.Mutex
	resolves := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/resolve" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		resolves++
		mu.Unlock()
		time.Sleep(150 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"path":"/stream/track-1.wav"}`)
	}))
	defer srv.Close()
	fx := newStreamCacheFixture(t, srv)

	const workers = 4
	var wg sync.WaitGroup
	errs := make([]error, workers)
	fromCache := make([]bool, workers)
	for idx := 0; idx < workers; idx++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, fromCache[idx], errs[idx] = fx.inst.resolveStreamCached(context.Background(), streamCacheTestTrack(), "high")
		}(idx)
	}
	wg.Wait()

	leaders := 0
	for idx, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", idx, err)
		}
		if !fromCache[idx] {
			leaders++
		}
	}
	mu.Lock()
	got := resolves
	mu.Unlock()
	if got != 1 {
		t.Fatalf("resolve calls = %d, want 1", got)
	}
	if leaders != 1 {
		t.Fatalf("uncached lookups = %d, want exactly 1 leader", leaders)
	}
}

func TestOpenStreamReresolvesExpiredCachedCandidate(t *testing.T) {
	wavData := buildTinyWAV(400)
	var mu sync.Mutex
	resolves := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/resolve":
			mu.Lock()
			resolves++
			attempt := resolves
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if attempt == 1 {
				_, _ = io.WriteString(w, `{"path":"/stream/stale.wav"}`)
			} else {
				_, _ = io.WriteString(w, `{"path":"/stream/fresh.wav"}`)
			}
		case "/stream/stale.wav":
			http.Error(w, "expired", http.StatusForbidden)
		case "/stream/fresh.wav":
			w.Header().Set("Content-Type", "audio/wav")
			http.ServeContent(w, r, "fresh.wav", time.Unix(1, 0), bytes.NewReader(wavData))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	fx := newStreamCacheFixture(t, srv)

	// Warm only the resolve cache, mimicking a prewarm that resolved the track but did
	// not get to stream it before the signed URL expired.
	if _, fromCache, err := fx.inst.resolveStreamCached(context.Background(), streamCacheTestTrack(), "high"); err != nil || fromCache {
		t.Fatalf("prime resolve = (fromCache=%v, err=%v)", fromCache, err)
	}

	handle, err := fx.reg.OpenStream(context.Background(), streamCacheTestTrack())
	if err != nil {
		t.Fatalf("OpenStream after stale cached URL: %v", err)
	}
	got, readErr := io.ReadAll(handle.Reader)
	_ = handle.Close()
	if readErr != nil || !bytes.Equal(got, wavData) {
		t.Fatalf("stream mismatch: len=%d want=%d err=%v", len(got), len(wavData), readErr)
	}

	mu.Lock()
	gotResolves := resolves
	mu.Unlock()
	if gotResolves != 2 {
		t.Fatalf("resolve calls = %d, want 2 (one stale lookup plus one refresh)", gotResolves)
	}
}
