package updater

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testSource(t *testing.T, primary, mirror *httptest.Server) *Source {
	t.Helper()
	// A non-nil empty list keeps tests off the real default mirrors.
	mirrors := []string{}
	if mirror != nil {
		mirrors = append(mirrors, mirror.URL)
	}
	return NewSource(Options{
		Repo:       "owner/app",
		Target:     "windows-amd64",
		GitHubBase: primary.URL,
		Mirrors:    mirrors,
		Client:     &http.Client{CheckRedirect: httpsOnly},
	})
}

func TestManifestFallsBackToMirror(t *testing.T) {
	manifest := `{"version":"0.2.0"}`
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusServiceUnavailable)
	}))
	defer primary.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/owner/app/releases/latest/download/update-windows-amd64.json") {
			t.Errorf("mirror received unexpected path %q", r.URL.Path)
		}
		io.WriteString(w, manifest)
	}))
	defer mirror.Close()

	src := testSource(t, primary, mirror)
	body, err := src.Manifest(context.Background(), false)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	got, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if string(got) != manifest {
		t.Fatalf("manifest = %q, want %q", got, manifest)
	}
	if !src.preferM.Load() {
		t.Fatal("a failed direct attempt should make later asset downloads try mirrors first")
	}
}

func TestOpenFallsBackToMirror(t *testing.T) {
	payload := "signed archive bytes"
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusBadGateway)
	}))
	defer primary.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/releases/download/v0.2.0/app-windows-amd64.tar.gz") {
			t.Errorf("mirror received unexpected path %q", r.URL.Path)
		}
		io.WriteString(w, payload)
	}))
	defer mirror.Close()

	src := testSource(t, primary, mirror)
	body, err := src.Open(context.Background(), primary.URL+"/owner/app/releases/download/v0.2.0/app-windows-amd64.tar.gz")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		t.Fatalf("read asset: %v", err)
	}
	if string(got) != payload {
		t.Fatalf("asset = %q, want %q", got, payload)
	}
}

func TestOpenRejectsForeignAsset(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	src := testSource(t, srv, nil)
	if _, err := src.Open(context.Background(), "https://evil.example/update.tar.gz"); err == nil {
		t.Fatal("expected an error for an asset outside the repository")
	}
}

func TestManifestSizeLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, maxManifestBytes+16))
	}))
	defer srv.Close()
	src := testSource(t, srv, nil)
	body, err := src.Manifest(context.Background(), false)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	defer body.Close()
	if _, err := io.ReadAll(body); !errors.Is(err, ErrManifestTooLarge) {
		t.Fatalf("read error = %v, want ErrManifestTooLarge", err)
	}
}
