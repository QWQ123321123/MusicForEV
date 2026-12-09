package store

import (
	"os"
	"path/filepath"
	"testing"

	"musicforev/internal/domain"
)

func TestResolvePathsStandardAndCustomCache(t *testing.T) {
	root := t.TempDir()
	userData := filepath.Join(root, "roaming", "MusicForEV")
	sysCache := filepath.Join(root, "local", "MusicForEV", "cache")
	customCache := filepath.Join(root, "custom-cache")
	exePath := filepath.Join(root, "bin", "MusicForEV.exe")

	p, err := ResolvePaths(PathOptions{
		UserDataDir:    userData,
		SystemCacheDir: sysCache,
		ExecutablePath: exePath,
	})
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}
	if p.Portable {
		t.Fatal("expected standard mode without portable.flag")
	}
	if p.DataDir != userData || p.CacheDir != sysCache {
		t.Fatalf("unexpected paths: %+v", p)
	}

	p = p.WithCacheDir("relative/ignored")
	if p.CacheDir != sysCache {
		t.Fatalf("relative custom cache should fall back to default, got %q", p.CacheDir)
	}
	p = p.WithCacheDir(customCache)
	if p.CacheDir != customCache || p.AudioCacheDir != filepath.Join(customCache, "audio") {
		t.Fatalf("unexpected custom cache paths: %+v", p)
	}
	if err := p.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs failed: %v", err)
	}
	for _, dir := range []string{p.DataDir, p.PluginsDir, p.ThemesDir, p.AudioCacheDir, p.CoversCacheDir} {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Fatalf("expected directory %s to exist: %v", dir, err)
		}
	}
}

func TestResolvePathsPortableMode(t *testing.T) {
	binDir := t.TempDir()
	flagPath := filepath.Join(binDir, domain.PortableFlagFile)
	if err := os.WriteFile(flagPath, nil, 0o644); err != nil {
		t.Fatalf("write portable flag: %v", err)
	}
	p, err := ResolvePaths(PathOptions{
		UserDataDir:    filepath.Join(binDir, "ignored-roaming"),
		SystemCacheDir: filepath.Join(binDir, "ignored-cache"),
		ExecutablePath: filepath.Join(binDir, "MusicForEV.exe"),
	})
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}
	wantData := filepath.Join(binDir, "data")
	wantCache := filepath.Join(wantData, "cache")
	if !p.Portable || p.DataDir != wantData || p.CacheDir != wantCache {
		t.Fatalf("unexpected portable paths: %+v", p)
	}
}
