package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"musicforev/internal/domain"
)

// PathOptions supplies platform-resolved root directories so storage paths are never hardcoded.
type PathOptions struct {
	UserDataDir        string
	SystemCacheDir     string
	ExecutablePath     string
	CustomCacheDir     string
	DefaultDownloadDir string
}

// Paths holds canonical cleaned filesystem paths used across MusicForEV.
type Paths struct {
	Portable           bool
	DataDir            string
	DBPath             string
	PluginsDir         string
	ThemesDir          string
	WallpapersDir      string
	LogsDir            string
	DefaultCacheDir    string
	CacheDir           string
	AudioCacheDir      string
	CoversCacheDir     string
	WallpaperThumbsDir string
	MarketCacheDir     string
	DefaultDownloadDir string
	DownloadDir        string
}

// ResolvePaths computes either standard OS directories or portable ./data beside the executable.
func ResolvePaths(opts PathOptions) (Paths, error) {
	var p Paths
	if exe := strings.TrimSpace(opts.ExecutablePath); exe != "" {
		exeDir := filepath.Dir(filepath.Clean(exe))
		flagPath := filepath.Join(exeDir, domain.PortableFlagFile)
		if info, err := os.Stat(flagPath); err == nil && !info.IsDir() {
			p.Portable = true
			p.DataDir = filepath.Join(exeDir, "data")
			p.DefaultCacheDir = filepath.Join(p.DataDir, "cache")
		}
	}
	if !p.Portable {
		userData := strings.TrimSpace(opts.UserDataDir)
		sysCache := strings.TrimSpace(opts.SystemCacheDir)
		if userData == "" {
			return Paths{}, errors.New("store: user data directory is required")
		}
		if sysCache == "" {
			return Paths{}, errors.New("store: system cache directory is required")
		}
		p.DataDir = filepath.Clean(userData)
		p.DefaultCacheDir = filepath.Clean(sysCache)
	}
	p.DBPath = filepath.Join(p.DataDir, "musicforev.db")
	p.PluginsDir = filepath.Join(p.DataDir, "plugins")
	p.ThemesDir = filepath.Join(p.DataDir, "themes")
	p.WallpapersDir = filepath.Join(p.DataDir, "wallpapers")
	p.LogsDir = filepath.Join(p.DataDir, "logs")
	p.DefaultDownloadDir = strings.TrimSpace(opts.DefaultDownloadDir)
	if p.Portable || p.DefaultDownloadDir == "" {
		p.DefaultDownloadDir = filepath.Join(p.DataDir, "downloads")
	} else {
		p.DefaultDownloadDir = filepath.Clean(p.DefaultDownloadDir)
	}
	return p.WithCacheDir(opts.CustomCacheDir).WithDownloadDir(""), nil
}

// WithCacheDir returns a copy using custom when it is a non-empty absolute path, or DefaultCacheDir otherwise.
func (p Paths) WithCacheDir(custom string) Paths {
	out := p
	cacheRoot := p.DefaultCacheDir
	if cleaned := strings.TrimSpace(custom); cleaned != "" {
		cleaned = filepath.Clean(cleaned)
		if filepath.IsAbs(cleaned) {
			cacheRoot = cleaned
		}
	}
	out.CacheDir = cacheRoot
	out.AudioCacheDir = filepath.Join(cacheRoot, "audio")
	out.CoversCacheDir = filepath.Join(cacheRoot, "covers")
	out.WallpaperThumbsDir = filepath.Join(cacheRoot, "wallpapers")
	out.MarketCacheDir = filepath.Join(cacheRoot, "market")
	return out
}

// WithDownloadDir returns a copy using custom when it is a non-empty absolute path,
// or DefaultDownloadDir otherwise.
func (p Paths) WithDownloadDir(custom string) Paths {
	out := p
	root := p.DefaultDownloadDir
	if cleaned := strings.TrimSpace(custom); cleaned != "" {
		cleaned = filepath.Clean(cleaned)
		if filepath.IsAbs(cleaned) {
			root = cleaned
		}
	}
	out.DownloadDir = root
	return out
}

// EnsureDirs creates every canonical application directory.
func (p Paths) EnsureDirs() error {
	dirs := []string{
		p.DataDir,
		p.PluginsDir,
		p.ThemesDir,
		p.WallpapersDir,
		p.LogsDir,
		p.CacheDir,
		p.AudioCacheDir,
		p.CoversCacheDir,
		p.WallpaperThumbsDir,
		p.MarketCacheDir,
		p.DownloadDir,
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("store: create dir %s: %w", dir, err)
		}
	}
	return nil
}

// StorageInfo converts resolved paths to a read-only domain projection for the UI layer.
func (p Paths) StorageInfo() domain.StorageInfo {
	return domain.StorageInfo{
		Portable:      p.Portable,
		DataDir:       p.DataDir,
		DBPath:        p.DBPath,
		PluginsDir:    p.PluginsDir,
		ThemesDir:     p.ThemesDir,
		WallpapersDir: p.WallpapersDir,
		CacheDir:      p.CacheDir,
		DownloadDir:   p.DownloadDir,
	}
}
