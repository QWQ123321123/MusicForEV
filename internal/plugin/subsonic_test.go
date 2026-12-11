package plugin

import (
	"bytes"
	"context"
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

	"github.com/dop251/goja"

	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

func subsonicPluginDir() string {
	return filepath.Join("..", "..", "plugins-example", "subsonic")
}

// loadSubsonicMD5 evaluates the plugin entry and returns its protocol MD5 helper.
// The helper is kept separate so known-answer tests prove the implementation
// before the same code is used to validate fake server tokens.
func loadSubsonicMD5(t *testing.T) func(string) string {
	t.Helper()
	source, err := os.ReadFile(filepath.Join(subsonicPluginDir(), "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	rt := goja.New()
	module := rt.NewObject()
	_ = module.Set("exports", rt.NewObject())
	_ = rt.Set("module", module)
	if _, err := rt.RunScript("subsonic/index.js", string(source)); err != nil {
		t.Fatal(err)
	}
	fn, ok := goja.AssertFunction(rt.Get("md5Hex"))
	if !ok {
		t.Fatal("md5Hex helper was not defined")
	}
	return func(input string) string {
		value, err := fn(goja.Undefined(), rt.ToValue(input))
		if err != nil {
			t.Fatal(err)
		}
		return value.String()
	}
}

func TestSubsonicPluginMD5KnownAnswers(t *testing.T) {
	digest := loadSubsonicMD5(t)
	cases := map[string]string{
		"":    "d41d8cd98f00b204e9800998ecf8427e",
		"abc": "900150983cd24fb0d6963f7d28e17f72",
		"The quick brown fox jumps over the lazy dog": "9e107d9d372bb6826bd81d3542a419d6",
		"中文 + ünïcode":                                "e4a874303c755c413293901506b32bde",
	}
	for input, want := range cases {
		if got := digest(input); got != want {
			t.Fatalf("md5Hex(%q) = %s, want %s", input, got, want)
		}
	}
}

func TestSubsonicPluginManifestAndBrowseSearchStreamLyrics(t *testing.T) {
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
	plainPassword := strings.Repeat("p", 24) + "-fixture"
	digest := loadSubsonicMD5(t)
	var digestMu sync.Mutex
	var mu sync.Mutex
	var authFailures []string
	var sawPasswordInQuery bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		digestMu.Lock()
		expected := digest(plainPassword + query.Get("s"))
		digestMu.Unlock()
		valid := query.Get("u") == "tester" &&
			query.Get("v") == "1.16.1" &&
			query.Get("c") == "MusicForEV" &&
			query.Get("f") == "json" &&
			query.Get("s") != "" &&
			query.Get("t") == expected
		mu.Lock()
		if !valid {
			authFailures = append(authFailures, r.URL.Path)
		}
		if strings.Contains(r.URL.RawQuery, plainPassword) {
			sawPasswordInQuery = true
		}
		mu.Unlock()
		if !valid {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"failed","error":{"code":40,"message":"Wrong username or password"}}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/getAlbumList2":
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"ok","albumList2":{"album":[
				{"id":"al-1","name":"Autumn Rooms","artist":"Fixture Artist","songCount":2},
				{"id":"al-2","name":"Winter Light","artist":"Fixture Artist","songCount":1}]}}}`)
		case "/rest/search3":
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"ok","searchResult3":{"song":[
				{"id":"s-1","title":"Autumn","artist":"Fixture Artist","album":"Autumn Rooms","duration":180,"isDir":false}]}}}`)
		case "/rest/getAlbum":
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"ok","album":{"id":"al-1","name":"Autumn Rooms","artist":"Fixture Artist","song":[
				{"id":"s-1","title":"Autumn","artist":"Fixture Artist","duration":180},
				{"id":"s-2","title":"Amber","artist":"Fixture Artist","duration":200}]}}}`)
		case "/rest/getArtist":
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"ok","artist":{"id":"ar-1","name":"Fixture Artist","albumCount":1,"album":[{"id":"al-1","name":"Autumn Rooms"}]}}}`)
		case "/rest/getTopSongs":
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"ok","topSongs":{}}}`)
		case "/rest/getLyricsBySongId":
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"ok","lyricsList":{"structuredLyrics":[{"synced":true,"line":[
				{"start":1000,"value":"First line"},{"start":4000,"value":"Second line"}]}]}}}`)
		case "/rest/stream":
			w.Header().Set("Content-Type", "audio/wav")
			http.ServeContent(w, r, "fixture.wav", time.Unix(1, 0), bytes.NewReader(wavData))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	parsedSrv, _ := url.Parse(srv.URL)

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
	if _, err := mgr.Install(ctx, subsonicPluginDir()); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := mgr.SaveConfig(ctx, "subsonic",
		map[string]string{"server": srv.URL, "username": "tester", "quality": "high", "maxBitRate": "0"},
		map[string]string{"password": plainPassword},
	); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	inst := mgr.Instance("subsonic")
	if inst == nil {
		t.Fatal("expected subsonic runtime")
	}

	// The server is loopback: blocked until the exact host grant is added.
	if _, err := inst.Browse(ctx, "", "newest"); err == nil {
		t.Fatal("expected loopback denial before grant")
	}
	mgr.SetLocalGrants("subsonic", []string{parsedSrv.Host})

	page, err := inst.Browse(ctx, "", "newest")
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(page.Collections) != 2 || page.Collections[0].ID != "al-1" {
		t.Fatalf("unexpected browse collections: %+v", page.Collections)
	}
	if page.Sections[0].ID != "newest" || page.Title == "" {
		t.Fatalf("unexpected browse metadata: %+v", page)
	}

	searchPage, err := inst.Search(ctx, "autumn", domain.CatalogTrack, 1)
	if err != nil || len(searchPage.Tracks) != 1 {
		t.Fatalf("Search = (%+v, %v)", searchPage, err)
	}
	track := searchPage.Tracks[0]
	if track.ItemID != "s-1" || track.Title != "Autumn" || track.DurationMS != 180000 {
		t.Fatalf("unexpected track mapping: %+v", track)
	}

	collection, err := inst.GetCollection(ctx, domain.CatalogAlbum, "al-1", 1)
	if err != nil || len(collection.Tracks) != 2 || collection.Collection.Title != "Autumn Rooms" {
		t.Fatalf("GetCollection = (%+v, %v)", collection, err)
	}
	artistCol, err := inst.GetCollection(ctx, domain.CatalogArtist, "ar-1", 1)
	if err != nil || len(artistCol.Tracks) != 2 || artistCol.Collection.Title != "Fixture Artist" {
		t.Fatalf("GetCollection(artist) fallback = (%+v, %v)", artistCol, err)
	}

	lyrics, err := inst.ResolveLyrics(ctx, track)
	if err != nil || lyrics == nil || len(lyrics.Lines) != 2 || lyrics.Lines[1].StartMS != 4000 {
		t.Fatalf("ResolveLyrics = (%+v, %v)", lyrics, err)
	}
	if lyrics.Lines[0].Text != "First line" || lyrics.Format != domain.LyricFormatLRC {
		t.Fatalf("unexpected lyrics payload: %+v", lyrics)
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
	defer mu.Unlock()
	if len(authFailures) > 0 {
		t.Fatalf("requests with invalid Subsonic token: %v", authFailures)
	}
	if sawPasswordInQuery {
		t.Fatal("plaintext password must never be sent in the query string")
	}
}
