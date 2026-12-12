package market

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"musicforev/internal/domain"
	"musicforev/internal/store"
)

func TestParseGitHubRepoRef(t *testing.T) {
	valid := []struct {
		in        string
		wantFull  string
		wantRef   string
	}{
		{"egoist/mygo-music-youtube-music", "egoist/mygo-music-youtube-music", ""},
		{"owner/my-plugin@v1.2.3", "owner/my-plugin", "v1.2.3"},
		{"https://github.com/owner/my-plugin", "owner/my-plugin", ""},
		{"https://github.com/owner/my-plugin.git", "owner/my-plugin", ""},
		{"https://github.com/owner/my-plugin/tree/main", "owner/my-plugin", "main"},
		{"https://github.com/owner/my-plugin/releases/tag/v2.0", "owner/my-plugin", "v2.0"},
		{"mygo-music://install-plugin?repo=egoist/mygo-music-youtube-music", "egoist/mygo-music-youtube-music", ""},
		{"musicforev://install-plugin?repo=owner/my-plugin&ref=v1.0", "owner/my-plugin", "v1.0"},
	}
	for _, tc := range valid {
		got, err := ParseGitHubRepoRef(tc.in)
		if err != nil {
			t.Fatalf("ParseGitHubRepoRef(%q) failed: %v", tc.in, err)
		}
		if got.FullName() != tc.wantFull || got.Ref != tc.wantRef {
			t.Fatalf("ParseGitHubRepoRef(%q) = (%q, %q), want (%q, %q)", tc.in, got.FullName(), got.Ref, tc.wantFull, tc.wantRef)
		}
	}

	invalid := []string{
		"",
		"not-a-repo",
		"https://evil.example.com/owner/repo",
		"mygo-music://other-action?repo=owner/repo",
		"mygo-music://install-plugin",
		"owner/..",
		"owner/repo@../../etc/passwd",
	}
	for _, raw := range invalid {
		if _, err := ParseGitHubRepoRef(raw); err == nil {
			t.Fatalf("expected ParseGitHubRepoRef(%q) to fail", raw)
		}
	}
}

func buildWrappedZipBytes(t *testing.T, prefix, manifestJSON, indexJS string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w1, _ := zw.Create(prefix + "plugin.json")
	_, _ = w1.Write([]byte(manifestJSON))
	w2, _ := zw.Create(prefix + "index.js")
	_, _ = w2.Write([]byte(indexJS))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSearchCommunityReposAndPrepareGitHubInstall(t *testing.T) {
	goodZip := buildWrappedZipBytes(t, "alice-navidrome-abc123/", `{
		"id": "alice-navidrome",
		"name": "Alice Navidrome",
		"version": "1.0.0",
		"main": "index.js",
		"playback": "stream",
		"permissions": {"network": ["*"]},
		"settings": [{"key": "server", "label": "Server", "type": "text"}]
	}`, `export default { search({query}) { return {tracks: []}; }, stream({id}) { return {url: "https://example.com/" + id}; } };`)

	procZip := buildWrappedZipBytes(t, "egoist-ytm-def456/", `{
		"id": "ytm-proc",
		"name": "YTM Proc",
		"version": "1.0.0",
		"main": "index.js",
		"playback": "stream",
		"permissions": {"process": ["yt-dlp", "ffmpeg"]}
	}`, `export function search() { return {tracks: []}; }`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search/repositories":
			if !strings.Contains(r.URL.Query().Get("q"), "topic:mygo-music-plugin") {
				http.Error(w, "missing topic", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"full_name":        "alice/navidrome-plugin",
						"name":             "navidrome-plugin",
						"description":      "Community Navidrome plugin",
						"html_url":         "https://github.com/alice/navidrome-plugin",
						"default_branch":   "main",
						"stargazers_count": 42,
						"topics":           []string{"mygo-music-plugin", "navidrome"},
						"updated_at":       "2026-12-01T12:00:00Z",
						"owner":            map[string]any{"login": "alice"},
						"license":          map[string]any{"spdx_id": "MIT"},
					},
				},
			})
		case r.URL.Path == "/repos/alice/navidrome-plugin/releases/latest":
			http.NotFound(w, r) // fall back to zipball
		case r.URL.Path == "/repos/alice/navidrome-plugin/zipball":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(goodZip)
		case r.URL.Path == "/repos/egoist/ytm-proc/releases/latest":
			http.NotFound(w, r)
		case r.URL.Path == "/repos/egoist/ytm-proc/zipball":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(procZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := NewService(Options{
		Store:         st,
		CacheDir:      filepath.Join(tmp, "cache"),
		PluginsDir:    filepath.Join(tmp, "plugins"),
		indexClient:   srv.Client(),
		packageClient: srv.Client(),
		validateURL:   func(raw string) (*url.URL, error) { return url.Parse(raw) },
		githubAPI:     srv.URL,
	})

	repos, err := svc.SearchCommunityRepos(ctx, "")
	if err != nil || len(repos) != 1 {
		t.Fatalf("SearchCommunityRepos = (%+v, %v)", repos, err)
	}
	if repos[0].FullName != "alice/navidrome-plugin" || repos[0].Stars != 42 || repos[0].License != "MIT" {
		t.Fatalf("unexpected repo metadata: %+v", repos[0])
	}

	// Installing a compatible MyGo plugin via deep-link stages a normalized preview with AllowAllPublic + LocalNetwork.
	prev, err := svc.PrepareGitHubInstall(ctx, "mygo-music://install-plugin?repo=alice/navidrome-plugin")
	if err != nil {
		t.Fatalf("PrepareGitHubInstall compatible repo failed: %v", err)
	}
	defer os.Remove(prev.SourcePath)
	if !prev.TempFile || !prev.FromMarket || prev.Manifest.Runtime != domain.PluginRuntimeMyGoMusic || !prev.Manifest.Permissions.AllowAllPublic || !prev.Manifest.Permissions.LocalNetwork {
		t.Fatalf("unexpected GitHub preview: %+v", prev)
	}

	// A repo declaring allowlisted permissions.process (yt-dlp/ffmpeg) now produces an explicit permission preview
	// with default-deny process warnings instead of rejecting at import time.
	procPrev, err := svc.PrepareGitHubInstall(ctx, "egoist/ytm-proc")
	if err != nil {
		t.Fatalf("PrepareGitHubInstall allowlisted process repo failed: %v", err)
	}
	defer os.Remove(procPrev.SourcePath)
	if len(procPrev.Manifest.Permissions.Process) != 2 {
		t.Fatalf("expected process permissions preserved in preview, got %+v", procPrev.Manifest.Permissions.Process)
	}
	joinedWarn := strings.Join(procPrev.Warnings, "\n")
	if !strings.Contains(joinedWarn, "默认禁止执行") {
		t.Fatalf("expected explicit default-deny process warning, got %+v", procPrev.Warnings)
	}
}
