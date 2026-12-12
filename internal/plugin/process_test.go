package plugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestProcessManifestValidationAndShellBlocking(t *testing.T) {
	badCases := []string{
		"sh",
		"bash",
		"cmd",
		"cmd.exe",
		"powershell.exe",
		"pwsh",
		"/bin/sh",
		"../ffmpeg",
		"ffmpeg -version",
		"ffmpeg;rm",
		`C:\tools\ffmpeg.exe`,
	}
	for _, cmd := range badCases {
		m := domain.PluginManifest{
			SchemaVersion: domain.PluginSchemaVersion,
			ID:            "proc-check",
			Name:          "Proc Check",
			Version:       "1.0.0",
			Main:          "index.js",
			Capabilities:  []domain.PluginCapability{domain.CapSearch},
			Permissions:   domain.PluginPermissions{Process: []string{cmd}},
		}
		if err := ValidateManifest(&m); err == nil {
			t.Errorf("expected ValidateManifest to reject dangerous process entry %q", cmd)
		}
	}

	okManifest := domain.PluginManifest{
		SchemaVersion: domain.PluginSchemaVersion,
		ID:            "proc-ok",
		Name:          "Proc OK",
		Version:       "1.0.0",
		Main:          "index.js",
		Capabilities:  []domain.PluginCapability{domain.CapSearch},
		Permissions: domain.PluginPermissions{
			Process: []string{"ffmpeg", "/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg", "yt-dlp"},
		},
	}
	if err := ValidateManifest(&okManifest); err != nil {
		t.Fatalf("expected valid allowlisted binaries to pass, got %v", err)
	}
	targets := CanonicalProcessTargets(okManifest.Permissions.Process)
	if len(targets) != 2 || targets[0] != "ffmpeg" || targets[1] != "yt-dlp" {
		t.Fatalf("unexpected canonical targets: %+v", targets)
	}
}

func TestMyGoControlledSubprocessAsyncWebGlobalsAuthAndCoverHeaders(t *testing.T) {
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

	var mu sync.Mutex
	var gotCoverReferer string
	var gotCoverCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cover.png":
			mu.Lock()
			gotCoverReferer = r.Header.Get("Referer")
			gotCoverCookie = r.Header.Get("Cookie")
			mu.Unlock()
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	parsedSrv, _ := url.Parse(srv.URL)

	manifest := `{
  "id": "mygo-proc-demo",
  "name": "MyGo Proc Demo",
  "version": "1.0.0",
  "main": "index.js",
  "playback": "stream",
  "permissions": {
    "network": ["*"],
    "process": ["go", "/usr/local/bin/go"]
  },
  "requestHeaders": [
    {
      "hosts": ["{setting:serverHost}"],
      "kinds": ["image"],
      "headers": {
        "Referer": "https://example.test/",
        "Cookie": "sess={storage:sessToken}"
      }
    }
  ],
  "settings": [
    {"key": "serverHost", "label": "Server", "type": "text"}
  ]
}`
	script := `
export async function search({ query }) {
  // Exercise Web globals, crypto, timers, JSON storage, and controlled host.spawn.
  const u = new URL("https://example.test/api?k=" + encodeURIComponent(query));
  u.searchParams.set("extra", "1");
  const enc = new TextEncoder().encode("hi");
  const dec = new TextDecoder().decode(enc);
  const md5Hex = host.crypto.md5("hello");
  const aesHex = host.crypto.aesEcbEncrypt("0123456789abcdef", "abc");
  host.storage.set("obj", { ok: true, count: 2 });
  const roundtrip = host.storage.get("obj");
  if (!roundtrip || roundtrip.count !== 2) throw new Error("storage json failed");

  const ac = new AbortController();
  const tid = setTimeout(() => ac.abort(), 5000);
  clearTimeout(tid);
  await new Promise((resolve) => setTimeout(resolve, 15));

  const proc = host.spawn("go", ["version"]);
  proc.closeStdin();
  const lines = [];
  for (let line; (line = await proc.readLine()) !== null; ) {
    lines.push(line);
  }
  const code = await proc.wait();
  if (code !== 0 || !lines.length || !lines[0].includes("go version")) {
    throw new Error("unexpected go version output: code=" + code + " err=" + proc.errorOutput());
  }
  return {
    tracks: [{
      id: "t1",
      name: lines[0] + "|" + dec + "|" + md5Hex.slice(0, 8) + "|" + aesHex.slice(0, 8) + "|" + u.searchParams.get("extra"),
      artists: [{ name: host.platform }],
      duration: 1000
    }]
  };
}

export async function signIn() {
  host.signInPrompt({ qr: "https://example.test/login?ticket=123", text: "Scan test QR" });
  await new Promise((resolve) => setTimeout(resolve, 15));
  host.storage.set("sessToken", "tok-999");
}

export function account() {
  return { id: "u1", name: "Tester" };
}

export function signOut() {
  host.storage.remove("sessToken");
}
`
	fixture := writeMyGoFixture(t, manifest, script)
	reg := source.NewRegistry()
	var promptMu sync.Mutex
	var prompts []domain.PluginAuthSession

	mgr := NewManager(ManagerOptions{
		PluginsDir:   filepath.Join(tmp, "plugins"),
		Store:        st,
		Secrets:      NewMemorySecretStore(),
		Cache:        cacheMgr,
		Registry:     reg,
		AACSupported: true,
		OnAuthPrompt: func(pluginID string, session domain.PluginAuthSession) {
			promptMu.Lock()
			prompts = append(prompts, session)
			promptMu.Unlock()
		},
	})
	defer mgr.Close()

	if _, err := mgr.Install(ctx, fixture); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := mgr.SaveConfig(ctx, "mygo-proc-demo", map[string]string{"serverHost": parsedSrv.Host}, nil); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	mgr.SetLocalGrants("mygo-proc-demo", []string{parsedSrv.Host})

	inst := mgr.Instance("mygo-proc-demo")
	if inst == nil {
		t.Fatal("expected active instance")
	}

	// Default-deny: host.spawn MUST fail before the user explicitly authorizes "go".
	if _, err := inst.Search(ctx, "demo", domain.CatalogTrack, 1); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("expected default-deny process error containing 'not allowed', got %v", err)
	}

	// Granting an unrelated program still denies "go".
	mgr.SetProcessGrants("mygo-proc-demo", []string{"ffmpeg"})
	if _, err := inst.Search(ctx, "demo", domain.CatalogTrack, 1); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("expected denial when only unrelated process granted, got %v", err)
	}

	// Explicitly granting "go" allows the allowlisted spawn + async readLine/wait/timers/globals to succeed.
	mgr.SetProcessGrants("mygo-proc-demo", []string{"go"})
	page, err := inst.Search(ctx, "demo", domain.CatalogTrack, 1)
	if err != nil {
		t.Fatalf("Search after process grant failed: %v", err)
	}
	if len(page.Tracks) != 1 || !strings.Contains(page.Tracks[0].Title, "go version") || !strings.Contains(page.Tracks[0].Title, "|hi|5d41402a|") {
		t.Fatalf("unexpected track title from MyGo runtime: %+v", page.Tracks)
	}

	// Sign-in via host.signInPrompt delivers QR matrix and saves storage token used by requestHeaders.
	signCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sess, err := inst.MyGoSignIn(signCtx)
	if err != nil {
		t.Fatalf("MyGoSignIn failed: %v", err)
	}
	if sess.Status != domain.AuthAuthorized || sess.AccountLabel != "Tester" {
		t.Fatalf("unexpected sign-in result: %+v", sess)
	}
	promptMu.Lock()
	gotPrompts := len(prompts)
	hasQR := gotPrompts > 0 && len(prompts[0].QRMatrix) > 0
	promptMu.Unlock()
	if !hasQR {
		t.Fatalf("expected OnAuthPrompt with rendered QRMatrix, got %d prompts", gotPrompts)
	}

	// FetchCover must attach interpolated requestHeaders (Referer + Cookie with {storage:sessToken}).
	coverData, err := mgr.FetchCover(ctx, "mygo-proc-demo", srv.URL+"/cover.png")
	if err != nil || len(coverData) == 0 {
		t.Fatalf("FetchCover failed: len=%d err=%v", len(coverData), err)
	}
	mu.Lock()
	ref, ck := gotCoverReferer, gotCoverCookie
	mu.Unlock()
	if ref != "https://example.test/" || ck != "sess=tok-999" {
		t.Fatalf("expected interpolated requestHeaders on cover fetch, got Referer=%q Cookie=%q", ref, ck)
	}

	// AuthLogout calls signOut() and clears sessToken.
	if err := inst.AuthLogout(ctx); err != nil {
		t.Fatalf("AuthLogout failed: %v", err)
	}
}
