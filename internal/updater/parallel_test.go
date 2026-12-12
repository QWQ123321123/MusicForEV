package updater

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// rangeAssetServer serves payload and supports Range requests, counting hits.
func rangeAssetServer(t *testing.T, payload []byte) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		rng := r.Header.Get("Range")
		if rng == "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.Write(payload)
			return
		}
		var start, end int64
		if _, err := fmt.Sscanf(rng, "bytes=%d-%d", &start, &end); err != nil {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if start < 0 || end < start || end >= int64(len(payload)) {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Accept-Ranges", "bytes")
		w.WriteHeader(http.StatusPartialContent)
		w.Write(payload[start : end+1])
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestOpenUsesParallelRanges(t *testing.T) {
	payload := bytes.Repeat([]byte("MusicForEV"), (1<<20)/10+123)
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusServiceUnavailable)
	}))
	defer primary.Close()
	mirror, hits := rangeAssetServer(t, payload)

	src := testSource(t, primary, mirror)
	raw := primary.URL + "/owner/app/releases/download/v0.3.0/app-windows-amd64.tar.gz"
	body, err := src.Open(context.Background(), raw)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("asset differs: got %d bytes, want %d", len(got), len(payload))
	}
	if hits.Load() < 3 {
		t.Fatalf("range hits = %d, want a probe plus several chunks", hits.Load())
	}
}

func TestOpenUsesAPIAssetRedirect(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789"), (1<<20)/10+7)
	blob, blobHits := rangeAssetServer(t, payload)
	var apiHits atomic.Int64
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiHits.Add(1)
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/tags/v0.3.0"):
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"assets":[{"id":42,"name":"app-windows-amd64.tar.gz"}]}`)
		case strings.HasSuffix(r.URL.Path, "/releases/assets/42"):
			if got := r.Header.Get("Accept"); got != "application/octet-stream" {
				t.Errorf("Accept = %q, want application/octet-stream", got)
			}
			http.Redirect(w, r, blob.URL+"/cdn/asset", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	src := NewSource(Options{
		Repo:       "owner/app",
		Target:     "windows-amd64",
		GitHubBase: api.URL,
		APIBase:    api.URL,
		Mirrors:    []string{},
		Client:     &http.Client{CheckRedirect: httpsOnly},
	})
	raw := api.URL + "/owner/app/releases/download/v0.3.0/app-windows-amd64.tar.gz"
	body, err := src.Open(context.Background(), raw)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("asset differs: got %d bytes, want %d", len(got), len(payload))
	}
	if blobHits.Load() < 3 {
		t.Fatalf("CDN hits = %d, want a probe plus several chunks", blobHits.Load())
	}
	if apiHits.Load() < 2 {
		t.Fatalf("API hits = %d, want release and asset lookups", apiHits.Load())
	}
}

func TestOpenFallsBackWhenRangesUnsupported(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 1<<20)
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A plain 200 ignores the probe's Range header.
		w.Write(payload)
	}))
	defer primary.Close()
	src := testSource(t, primary, nil)
	raw := primary.URL + "/owner/app/releases/download/v0.3.0/app-windows-amd64.tar.gz"
	body, err := src.Open(context.Background(), raw)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("asset differs: got %d bytes, want %d", len(got), len(payload))
	}
}

func TestRedactError(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://release-assets.githubusercontent.com/a?se=1&sig=secret", Err: io.EOF}
	got := redactError(err).Error()
	if strings.Contains(got, "sig=") || strings.Contains(got, "secret") {
		t.Fatalf("error still carries the signed URL: %s", got)
	}
	if !strings.Contains(got, "release-assets.githubusercontent.com/a") {
		t.Fatalf("error lost the host: %s", got)
	}
}

func TestAssetRedirectOK(t *testing.T) {
	cases := []struct {
		raw     string
		apiBase string
		want    bool
	}{
		{"https://release-assets.githubusercontent.com/a?sig=1", "https://api.github.com", true},
		{"https://objects.githubusercontent.com/a", "https://api.github.com", true},
		{"http://127.0.0.1:8080/a", "http://127.0.0.1:9", true},
		{"https://evil.example/a", "https://api.github.com", false},
		{"http://github.com/a", "https://api.github.com", false},
		{"http://127.0.0.1:8080/a", "https://api.github.com", false},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.raw, err)
		}
		if got := assetRedirectOK(u, tc.apiBase); got != tc.want {
			t.Errorf("assetRedirectOK(%q, %q) = %v, want %v", tc.raw, tc.apiBase, got, tc.want)
		}
	}
}
