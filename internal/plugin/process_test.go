package plugin

import (
	"context"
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

func TestMyGoFullCompatibilityMultiFileNavigationCryptoOAuthAndWebSignIn(t *testing.T) {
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

	srcDir := filepath.Join(tmp, "multi-mygo-src")
	if err := os.MkdirAll(filepath.Join(srcDir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srcDir, "locales"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "id": "multi-mygo",
  "name": "Multi MyGo",
  "version": "1.2.0",
  "permissions": {
    "network": ["*"]
  },
  "navigation": [
    { "builtin": "home" },
    { "title": "Charts", "page": "charts", "icon": "chart" },
    { "title": "New Releases", "page": "new", "icon": "star" }
  ],
  "settings": [
    {
      "key": "quality",
      "label": "Quality",
      "type": "select",
      "default": "lossless",
      "options": [
        { "label": "Standard", "value": "standard" },
        { "label": "Lossless", "value": "lossless" }
      ]
    },
    { "key": "autoplay", "label": "Autoplay", "type": "boolean", "default": true }
  ]
}`
	locales := `{"Charts": "热歌榜", "New Releases": "新歌速递"}`
	helperJS := `
export function formatLabel(a, b) {
  return a + "::" + b;
}
export default function tag() { return "MOD"; }
`
	dataJSON := `{"prefix": "MULTI"}`
	entryJS := `
import makeTag, { formatLabel } from "./lib/helper.js";
const meta = require("./lib/data.json");

export async function home() {
  const cbc = host.crypto.aesCbcEncrypt("0123456789abcdef", "abcdef0123456789", "secret-msg", "base64");
  const plain = host.crypto.aesCbcDecrypt("0123456789abcdef", "abcdef0123456789", cbc, "base64");
  const ecb = host.crypto.aesEcbEncrypt("0123456789abcdef", "ecb-ok");
  const ecbPlain = host.crypto.aesEcbDecrypt("0123456789abcdef", ecb);
  const b64 = Buffer.from("music", "utf8").toString("base64");
  const h = new Headers({ "X-Test": "ok" });
  host.writeFile("state/hello.txt", plain + "|" + ecbPlain);
  const readBack = host.readFile("state/hello.txt");
  let ticks = 0;
  await new Promise((resolve) => {
    const iv = setInterval(() => {
      ticks++;
      if (ticks >= 2) {
        clearInterval(iv);
        resolve();
      }
    }, 15);
  });
  return {
    title: host.t("Charts"),
    sections: [{
      title: "Featured",
      tracks: [{
        id: "m1",
        name: formatLabel(meta.prefix + "-" + makeTag(), readBack + "|" + b64 + "|" + h.get("x-test") + "|" + ticks),
        artists: [{ name: "Artist" }],
        duration: 120000
      }]
    }]
  };
}

export async function signIn() {
  const res = await host.webSignIn({
    url: "https://accounts.example.test/login",
    cookiesOf: ["https://accounts.example.test"],
    until: "https://accounts.example.test/done"
  });
  host.storage.set("webCookie", res.cookie);
  const cbPromise = host.waitForRedirect({ port: 0, path: "/callback", timeout: 5000 });
  void cbPromise;
}

export function account() {
  return { id: "u2", name: host.storage.get("webCookie") || "" };
}
`
	if err := os.WriteFile(filepath.Join(srcDir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "locales", "zh-CN.json"), []byte(locales), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "lib", "helper.js"), []byte(helperJS), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "lib", "data.json"), []byte(dataJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "index.js"), []byte(entryJS), 0o644); err != nil {
		t.Fatal(err)
	}

	var gotWebReq domain.PluginWebSignInRequest
	mgr := NewManager(ManagerOptions{
		PluginsDir:   filepath.Join(tmp, "plugins"),
		Store:        st,
		Secrets:      NewMemorySecretStore(),
		Cache:        cacheMgr,
		Registry:     source.NewRegistry(),
		AACSupported: true,
		OnWebSignIn: func(ctx context.Context, req domain.PluginWebSignInRequest) (domain.PluginWebSignInResult, error) {
			gotWebReq = req
			return domain.PluginWebSignInResult{
				Cookie:  "SID=xyz123",
				Cookies: map[string]string{"SID": "xyz123"},
				URL:     "https://accounts.example.test/done",
			}, nil
		},
	})
	defer mgr.Close()

	mf, err := mgr.Install(ctx, srcDir)
	if err != nil {
		t.Fatalf("Install multi-file MyGo plugin failed: %v", err)
	}
	if !mf.Permissions.AllowAllPublic || len(mf.Navigation) != 3 || len(mf.Settings) != 2 || len(mf.Settings[0].Options) != 2 || mf.Settings[1].Default != "true" {
		t.Fatalf("unexpected converted manifest: %+v", mf)
	}

	inst := mgr.Instance("multi-mygo")
	if inst == nil {
		t.Fatal("expected active multi-mygo instance")
	}

	// Verify AllowAllPublic permits public domains while still blocking loopback SSRF by default.
	if _, err := inst.guard.ValidateURL("https://cdn.public-example.org/track.mp3"); err != nil {
		t.Fatalf("expected AllowAllPublic to allow public domain, got %v", err)
	}
	if _, err := inst.guard.ValidateURL("http://127.0.0.1:8080/secret"); err == nil {
		t.Fatal("expected AllowAllPublic to still block loopback SSRF without local grant")
	}

	// Verify multi-file ESM import + JSON require + full crypto + Buffer + Headers + setInterval + writeFile/readFile + localized navigation tabs.
	browse, err := inst.Browse(ctx, "", "")
	if err != nil {
		t.Fatalf("Browse failed: %v", err)
	}
	if len(browse.Sections) < 2 || browse.Sections[0].ID != "charts" || browse.Sections[0].Title != "热歌榜" || browse.Sections[1].ID != "new" || browse.Sections[1].Title != "新歌速递" {
		t.Fatalf("expected localized navigation sections, got %+v", browse.Sections)
	}
	if len(browse.Tracks) != 1 || browse.Tracks[0].Title != "MULTI-MOD::secret-msg|ecb-ok|bXVzaWM=|ok|2" {
		t.Fatalf("unexpected multi-file track output: %+v", browse.Tracks)
	}

	// Verify host.webSignIn callback bridge captures cookie and updates account().
	sess, err := inst.MyGoSignIn(ctx)
	if err != nil {
		t.Fatalf("MyGoSignIn with webSignIn failed: %v", err)
	}
	if gotWebReq.URL != "https://accounts.example.test/login" || sess.AccountLabel != "SID=xyz123" {
		t.Fatalf("unexpected webSignIn result: req=%+v sess=%+v", gotWebReq, sess)
	}
}

func TestMyGoCollectionSourceIDMediaCDNAndAuthAutoDetect(t *testing.T) {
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

	// Simulate an already-installed MyGo plugin whose normalized plugin.json only lists music.163.com
	// and omitted "auth" in capabilities even though index.js exports signIn().
	plgDir := filepath.Join(tmp, "plugins", "netease-like")
	if err := os.MkdirAll(plgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schemaVersion": 1,
  "runtime": "mygo-music",
  "id": "netease-like",
  "name": "NetEase Like",
  "version": "1.0.0",
  "main": "index.js",
  "capabilities": ["browse", "search", "stream"],
  "permissions": {
    "network": ["music.163.com"]
  }
}`
	script := `
export function home() {
  return {
    title: "Discover",
    sections: [{
      title: "Playlists",
      playlists: [{ id: "pl-42", name: "Midnight Jazz", imageUrl: "https://p2.music.126.net/cover.jpg" }]
    }]
  };
}
export function playlist({ id }) {
  return {
    playlist: { id, name: "Midnight Jazz" },
    tracks: [{ id: "s1", name: "Blue Note", artists: [{ name: "Miles" }], duration: 200000 }]
  };
}
export function signIn() {}
`
	if err := os.WriteFile(filepath.Join(plgDir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plgDir, "index.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(ManagerOptions{
		PluginsDir:   filepath.Join(tmp, "plugins"),
		Store:        st,
		Secrets:      NewMemorySecretStore(),
		Cache:        cacheMgr,
		Registry:     source.NewRegistry(),
		AACSupported: true,
		Enabled:      map[string]bool{"netease-like": true},
	})
	defer mgr.Close()
	if err := mgr.ReloadAll(ctx); err != nil {
		t.Fatalf("ReloadAll: %v", err)
	}
	inst := mgr.Instance("netease-like")
	if inst == nil {
		t.Fatal("expected netease-like instance")
	}

	// 1. Auto-detect signIn export -> CapAuth added on load without requiring reinstall.
	if !inst.Manifest().HasCapability(domain.CapAuth) {
		t.Fatalf("expected CapAuth auto-detected from signIn export, got %+v", inst.Manifest().Capabilities)
	}
	list := mgr.List()
	if len(list) != 1 || !list[0].Manifest.HasCapability(domain.CapAuth) {
		t.Fatalf("expected Manager.List() to reflect auto-detected CapAuth, got %+v", list)
	}

	// 2. Browse collections MUST carry SourceID so opening playlist & fetching covers work.
	browse, err := inst.Browse(ctx, "", "")
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(browse.Collections) != 1 || browse.Collections[0].SourceID != "netease-like" {
		t.Fatalf("expected collection SourceID=netease-like, got %+v", browse.Collections)
	}
	colPage, err := inst.GetCollection(ctx, domain.CatalogPlaylist, browse.Collections[0].ID, 1)
	if err != nil || len(colPage.Tracks) != 1 || colPage.Tracks[0].Title != "Blue Note" {
		t.Fatalf("GetCollection playlist failed: (%+v, %v)", colPage, err)
	}

	// 3. mediaGuard allows public CDN cover/audio hosts (e.g. p2.music.126.net / m701.music.126.net)
	// while fetch guard still restricts JS fetch() to music.163.com and mediaGuard still blocks loopback SSRF.
	if _, err := inst.guard.ValidateURL("https://p2.music.126.net/cover.jpg"); err == nil {
		t.Fatal("JS fetch guard should still enforce permissions.network")
	}
	if _, err := inst.mediaGuard.ValidateURL("https://p2.music.126.net/cover.jpg"); err != nil {
		t.Fatalf("mediaGuard should allow public CDN cover URL: %v", err)
	}
	if _, err := inst.mediaGuard.ValidateURL("https://m701.music.126.net/song.mp3"); err != nil {
		t.Fatalf("mediaGuard should allow public CDN audio URL: %v", err)
	}
	if _, err := inst.mediaGuard.ValidateURL("http://127.0.0.1:8080/private"); err == nil {
		t.Fatal("mediaGuard must still block loopback SSRF")
	}
}

func TestMyGoCrossSourceLyricsSearchFallback(t *testing.T) {
	if got := cleanLyricSearchQuery("在百万豪装录音棚大声听 进击的巨人ost《Call your name》", "JLRS-LeoFM"); got != "Call your name" {
		t.Fatalf("expected book-title extraction 'Call your name', got %q", got)
	}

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

	manifest := `{
  "id": "netease-lyrics-mock",
  "name": "NetEase Lyrics Mock",
  "version": "1.0.0",
  "main": "index.js",
  "playback": "stream"
}`
	script := `
export function search({ query }) {
  if (query === "Call your name") {
    return { tracks: [{ id: "ne-777", name: "Call your name", artists: [{ name: "SawanoHiroyuki" }], duration: 268000 }] };
  }
  return { tracks: [] };
}
export function lyrics({ id }) {
  if (id === "ne-777") {
    return { lrc: "[00:12.00]She lost her brother a month ago", translation: "[00:12.00]一个月前她失去了兄长" };
  }
  return null;
}
`
	fixture := writeMyGoFixture(t, manifest, script)
	mgr := NewManager(ManagerOptions{
		PluginsDir:   filepath.Join(tmp, "plugins"),
		Store:        st,
		Secrets:      NewMemorySecretStore(),
		Cache:        cacheMgr,
		Registry:     source.NewRegistry(),
		AACSupported: true,
	})
	defer mgr.Close()
	if _, err := mgr.Install(ctx, fixture); err != nil {
		t.Fatalf("Install: %v", err)
	}
	inst := mgr.Instance("netease-lyrics-mock")
	if inst == nil {
		t.Fatal("expected active instance")
	}

	// Resolving lyrics for a foreign Bilibili track should automatically search NetEase by cleaned title and fetch lyrics.
	foreignTrack := domain.Track{
		Key:      "bilibili:BV1xx411c7mD",
		SourceID: "bilibili",
		ItemID:   "BV1xx411c7mD",
		Title:    "在百万豪装录音棚大声听 进击的巨人ost《Call your name》",
		Artist:   "JLRS-LeoFM",
	}
	payload, err := inst.ResolveLyrics(ctx, foreignTrack)
	if err != nil || payload == nil || !strings.Contains(payload.RawLRC, "She lost her brother") || !strings.Contains(payload.TranslationLRC, "失去了兄长") {
		t.Fatalf("expected cross-source NetEase lyrics fallback, got (%+v, %v)", payload, err)
	}
}
