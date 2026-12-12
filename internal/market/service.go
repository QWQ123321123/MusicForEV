package market

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"musicforev/internal/domain"
	"musicforev/internal/plugin"
)

const (
	indexFetchTimeout   = 15 * time.Second
	packageFetchTimeout = 60 * time.Second
	demoSourceName      = "内置官方源（开放音乐 / Subsonic / 示例）"
)

var nonSlugRe = regexp.MustCompile(`[^a-z0-9-]+`)

// SourceStore persists user-configured marketplace subscriptions and install origins.
type SourceStore interface {
	ListMarketSources(ctx context.Context) ([]domain.MarketSource, error)
	UpsertMarketSource(ctx context.Context, src domain.MarketSource) error
	UpdateMarketSourceFetchStatus(ctx context.Context, id, name, homepage, etag, lastModified string, fetchedAt int64, lastErr string) error
	ReorderMarketSources(ctx context.Context, orderedIDs []string) error
	DeleteMarketSource(ctx context.Context, id string) error
	ListPluginOrigins(ctx context.Context) (map[string]domain.PluginOrigin, error)
	SavePluginOrigin(ctx context.Context, origin domain.PluginOrigin) error
}

// Options configures a marketplace Service.
type Options struct {
	Store       SourceStore
	CacheDir    string
	PluginsDir  string
	DemoFilesFS fs.FS // optional embedded folder rooted at plugins-example (each immediate subdirectory is one built-in plugin)

	// Test seams (nil in production so strict public HTTPS + SSRF enforcement always runs).
	indexClient   *http.Client
	packageClient *http.Client
	validateURL   func(string) (*url.URL, error)
	githubAPI     string
}

type demoPlugin struct {
	manifest domain.PluginManifest
	zipBytes []byte
	sha256   string
}

type demoBundle struct {
	rawIndex []byte
	plugins  map[string]demoPlugin
}

// Service manages subscription feeds, conditional-GET offline index caching, deterministic aggregation,
// and verified archive downloads staged into plugin.PreviewImport records.
type Service struct {
	store         SourceStore
	cacheDir      string
	pluginsDir    string
	demoFS        fs.FS
	indexClient   *http.Client
	packageClient *http.Client
	validateURL   func(string) (*url.URL, error)
	githubAPI     string

	demoOnce sync.Once
	demo     *demoBundle
	demoErr  error
}

// NewService constructs a hardened marketplace Service.
func NewService(opts Options) *Service {
	idxClient := opts.indexClient
	if idxClient == nil {
		idxClient = plugin.NewPublicHTTPSClient(indexFetchTimeout)
	}
	pkgClient := opts.packageClient
	if pkgClient == nil {
		pkgClient = plugin.NewPublicHTTPSClient(packageFetchTimeout)
	}
	valURL := opts.validateURL
	if valURL == nil {
		valURL = plugin.ValidatePublicHTTPSURL
	}
	return &Service{
		store:         opts.Store,
		cacheDir:      filepath.Clean(opts.CacheDir),
		pluginsDir:    filepath.Clean(opts.PluginsDir),
		demoFS:        opts.DemoFilesFS,
		indexClient:   idxClient,
		packageClient: pkgClient,
		validateURL:   valURL,
		githubAPI:     opts.githubAPI,
	}
}

// AddSource validates and stores a new HTTPS marketplace subscription feed without fetching it automatically.
func (s *Service) AddSource(ctx context.Context, rawURL, customName string) (domain.MarketSource, error) {
	u, err := s.validateURL(rawURL)
	if err != nil {
		return domain.MarketSource{}, fmt.Errorf("订阅源地址无效：%w", err)
	}
	normURL := u.String()
	existing, err := s.store.ListMarketSources(ctx)
	if err != nil {
		return domain.MarketSource{}, err
	}
	for _, cur := range existing {
		if strings.EqualFold(cur.URL, normURL) {
			return domain.MarketSource{}, errors.New("该订阅源已在列表中")
		}
	}
	name := strings.TrimSpace(customName)
	if name == "" {
		name = u.Hostname()
	}
	src := domain.MarketSource{
		ID:        deriveSourceID(u.Hostname(), normURL),
		URL:       normURL,
		Name:      name,
		Enabled:   true,
		SortOrder: len(existing),
	}
	if err := s.store.UpsertMarketSource(ctx, src); err != nil {
		return domain.MarketSource{}, err
	}
	return src, nil
}

// AddBuiltinDemoSource inserts the offline built-in example feed (mock-catalog + subsonic, idempotent) with zero network access.
func (s *Service) AddBuiltinDemoSource(ctx context.Context) (domain.MarketSource, bool, error) {
	if _, err := s.getDemoBundle(); err != nil {
		return domain.MarketSource{}, false, err
	}
	existing, err := s.store.ListMarketSources(ctx)
	if err != nil {
		return domain.MarketSource{}, false, err
	}
	for _, cur := range existing {
		if cur.URL == domain.BuiltinDemoMarketURL || cur.ID == domain.BuiltinDemoMarketID {
			if !cur.Enabled {
				cur.Enabled = true
				_ = s.store.UpsertMarketSource(ctx, cur)
			}
			return cur, false, nil
		}
	}
	src := domain.MarketSource{
		ID:            domain.BuiltinDemoMarketID,
		URL:           domain.BuiltinDemoMarketURL,
		Name:          demoSourceName,
		Enabled:       true,
		SortOrder:     len(existing),
		LastFetchedAt: time.Now().Unix(),
		Builtin:       true,
	}
	if err := s.store.UpsertMarketSource(ctx, src); err != nil {
		return domain.MarketSource{}, false, err
	}
	return src, true, nil
}

// LoadCached reads stored sources and previously cached index snapshots from disk with zero network traffic.
func (s *Service) LoadCached(ctx context.Context, installed []domain.PluginInfo) ([]domain.MarketSource, []domain.MarketEntry, map[string]domain.PluginOrigin, error) {
	sources, err := s.store.ListMarketSources(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	origins, err := s.store.ListPluginOrigins(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	catalogs := make([]SourceCatalog, 0, len(sources))
	for i := range sources {
		parsed, ok, _ := s.readSourceSnapshot(sources[i])
		if ok {
			sources[i].PluginCount = len(parsed.Entries)
			catalogs = append(catalogs, SourceCatalog{Source: sources[i], Entries: parsed.Entries})
		}
	}
	entries := Aggregate(catalogs, installed, origins)
	return sources, entries, origins, nil
}

// Refresh manually fetches enabled subscription sources (or only targetSourceID when non-empty) using ETag /
// Last-Modified conditional headers, updating disk snapshots and returning the aggregated catalog.
func (s *Service) Refresh(ctx context.Context, targetSourceID string, installed []domain.PluginInfo) ([]domain.MarketSource, []domain.MarketEntry, map[string]domain.PluginOrigin, error) {
	if err := os.MkdirAll(s.cacheDir, 0o755); err != nil {
		return nil, nil, nil, fmt.Errorf("创建市场缓存目录失败：%w", err)
	}
	sources, err := s.store.ListMarketSources(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	var firstErr error
	for _, src := range sources {
		if targetSourceID != "" && src.ID != targetSourceID {
			continue
		}
		if targetSourceID == "" && !src.Enabled {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		if ferr := s.fetchSingleSource(ctx, src); ferr != nil && firstErr == nil {
			firstErr = ferr
		}
	}
	updated, entries, origins, lerr := s.LoadCached(ctx, installed)
	if lerr != nil {
		return nil, nil, nil, lerr
	}
	return updated, entries, origins, firstErr
}

// RemoveSourceCache drops the cached index JSON file for sourceID.
func (s *Service) RemoveSourceCache(sourceID string) {
	if err := plugin.ValidatePluginID(sourceID); err != nil {
		return
	}
	_ = os.Remove(s.snapshotPath(sourceID))
}

// PrepareInstall downloads (or materializes for the offline builtin demo feed) entry's ZIP archive into a temp file,
// verifies exact byte size, mandatory SHA-256 digest, optional Ed25519 signature, plugin.json ID/version parity,
// and ensures actual permissions do not exceed what the marketplace index declared.
// Caller owns removing preview.SourcePath when preview.TempFile is true.
func (s *Service) PrepareInstall(ctx context.Context, entry domain.MarketEntry) (domain.PluginImportPreview, error) {
	tmpDir := filepath.Join(s.cacheDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("创建临时下载目录失败：%w", err)
	}
	tmpFile, err := os.CreateTemp(tmpDir, "pkg-*.zip")
	if err != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("创建临时安装包失败：%w", err)
	}
	tmpPath := tmpFile.Name()
	keep := false
	defer func() {
		_ = tmpFile.Close()
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()

	var reader io.ReadCloser
	if entry.SourceID == domain.BuiltinDemoMarketID {
		bundle, berr := s.getDemoBundle()
		if berr != nil {
			return domain.PluginImportPreview{}, berr
		}
		demo, ok := bundle.plugins[entry.ID]
		if !ok || entry.Download.URL != builtinPackageURL(entry.ID) {
			return domain.PluginImportPreview{}, errors.New("内置市场插件包索引与本地资源不一致，已拒绝安装")
		}
		reader = io.NopCloser(bytes.NewReader(demo.zipBytes))
	} else {
		if _, verr := s.validateURL(entry.Download.URL); verr != nil {
			return domain.PluginImportPreview{}, fmt.Errorf("下载地址非法：%w", verr)
		}
		dlCtx, cancel := context.WithTimeout(ctx, packageFetchTimeout)
		defer cancel()
		req, rerr := http.NewRequestWithContext(dlCtx, http.MethodGet, entry.Download.URL, nil)
		if rerr != nil {
			return domain.PluginImportPreview{}, plugin.ErrInvalidURL
		}
		resp, derr := s.packageClient.Do(req)
		if derr != nil {
			return domain.PluginImportPreview{}, fmt.Errorf("下载 %s 失败：%s", plugin.RedactURL(entry.Download.URL), plugin.RedactText(derr.Error()))
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return domain.PluginImportPreview{}, fmt.Errorf("下载 %s 失败：HTTP %d", plugin.RedactURL(entry.Download.URL), resp.StatusCode)
		}
		reader = resp.Body
	}
	defer reader.Close()

	if entry.Download.Size <= 0 || entry.Download.Size > MaxPackageBytes {
		return domain.PluginImportPreview{}, ErrSizeMismatch
	}
	hasher := sha256.New()
	limited := io.LimitReader(reader, entry.Download.Size+1)
	written, cerr := io.Copy(tmpFile, io.TeeReader(limited, hasher))
	if cerr != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("写入插件安装包失败：%s", plugin.RedactText(cerr.Error()))
	}
	if err := tmpFile.Close(); err != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("关闭临时安装包失败：%w", err)
	}
	if written != entry.Download.Size {
		return domain.PluginImportPreview{}, fmt.Errorf("%w（期望 %d 字节，实际 %d 字节）", ErrSizeMismatch, entry.Download.Size, written)
	}
	actualDigest := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualDigest, entry.Download.SHA256) {
		return domain.PluginImportPreview{}, ErrDigestMismatch
	}
	signed, serr := VerifySignature(actualDigest, entry.Signature, entry.PublisherKeys)
	if serr != nil {
		return domain.PluginImportPreview{}, serr
	}

	preview, perr := plugin.PreviewImport(tmpPath, s.pluginsDir)
	if perr != nil {
		return domain.PluginImportPreview{}, perr
	}
	if preview.Manifest.ID != entry.ID {
		return domain.PluginImportPreview{}, fmt.Errorf("插件包内 id（%s）与市场索引（%s）不一致，已拒绝安装", preview.Manifest.ID, entry.ID)
	}
	if preview.Manifest.Version != entry.Version {
		return domain.PluginImportPreview{}, fmt.Errorf("插件包内版本（v%s）与市场索引（v%s）不一致，已拒绝安装", preview.Manifest.Version, entry.Version)
	}
	if err := plugin.CheckPermissionsWithinDeclared(entry.Permissions, preview.Manifest.Permissions); err != nil {
		return domain.PluginImportPreview{}, err
	}

	preview.SourcePath = tmpPath
	preview.TempFile = true
	preview.FromMarket = true
	preview.MarketSourceID = entry.SourceID
	preview.MarketSourceName = entry.SourceName
	preview.SHA256 = actualDigest
	preview.Signed = signed
	if !signed {
		preview.Warnings = append(preview.Warnings, "该插件包未附带 Ed25519 发布者签名，仅通过了 SHA-256 完整性校验，请确认信任此订阅源。")
	}
	keep = true
	return preview, nil
}

// CleanupTempDir removes any leftover staged ZIP archives from interrupted sessions.
func (s *Service) CleanupTempDir() {
	_ = os.RemoveAll(filepath.Join(s.cacheDir, "tmp"))
}

// Close closes idle outbound HTTP connections.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.indexClient.CloseIdleConnections()
	s.packageClient.CloseIdleConnections()
}

func (s *Service) fetchSingleSource(ctx context.Context, src domain.MarketSource) error {
	now := time.Now().Unix()
	if src.URL == domain.BuiltinDemoMarketURL {
		bundle, err := s.getDemoBundle()
		if err != nil {
			_ = s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", "", "", now, err.Error())
			return err
		}
		parsed, err := ParseAndValidateIndex(bundle.rawIndex, src.ID, demoSourceName, true, s.validateURL)
		if err != nil {
			_ = s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", "", "", now, err.Error())
			return err
		}
		_ = s.writeSnapshotAtomic(src.ID, bundle.rawIndex)
		return s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, parsed.Name, parsed.Homepage, "", "", now, "")
	}

	if _, err := s.validateURL(src.URL); err != nil {
		msg := plugin.RedactText(err.Error())
		_ = s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", src.ETag, src.LastModified, src.LastFetchedAt, msg)
		return fmt.Errorf("%s：%s", src.Name, msg)
	}
	reqCtx, cancel := context.WithTimeout(ctx, indexFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, src.URL, nil)
	if err != nil {
		return plugin.ErrInvalidURL
	}
	req.Header.Set("Accept", "application/json")
	if _, hasCached := s.statSnapshot(src.ID); hasCached {
		if src.ETag != "" {
			req.Header.Set("If-None-Match", src.ETag)
		}
		if src.LastModified != "" {
			req.Header.Set("If-Modified-Since", src.LastModified)
		}
	}
	resp, err := s.indexClient.Do(req)
	if err != nil {
		msg := plugin.RedactText(err.Error())
		_ = s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", src.ETag, src.LastModified, src.LastFetchedAt, msg)
		return fmt.Errorf("%s 同步失败：%s", src.Name, msg)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		return s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", src.ETag, src.LastModified, now, "")
	}
	if resp.StatusCode != http.StatusOK {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		_ = s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", src.ETag, src.LastModified, src.LastFetchedAt, msg)
		return fmt.Errorf("%s 同步失败：%s", src.Name, msg)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxIndexBytes+1))
	if err != nil {
		msg := plugin.RedactText(err.Error())
		_ = s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", src.ETag, src.LastModified, src.LastFetchedAt, msg)
		return fmt.Errorf("%s 读取失败：%s", src.Name, msg)
	}
	if int64(len(raw)) > MaxIndexBytes {
		msg := fmt.Sprintf("索引体积超过 %d MiB 上限", MaxIndexBytes/(1024*1024))
		_ = s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", src.ETag, src.LastModified, src.LastFetchedAt, msg)
		return fmt.Errorf("%s：%s", src.Name, msg)
	}
	parsed, err := ParseAndValidateIndex(raw, src.ID, src.Name, false, s.validateURL)
	if err != nil {
		msg := plugin.RedactText(err.Error())
		_ = s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, "", "", src.ETag, src.LastModified, src.LastFetchedAt, msg)
		return fmt.Errorf("%s 校验失败：%s", src.Name, msg)
	}
	if err := s.writeSnapshotAtomic(src.ID, raw); err != nil {
		return err
	}
	etag := strings.TrimSpace(resp.Header.Get("ETag"))
	lastMod := strings.TrimSpace(resp.Header.Get("Last-Modified"))
	return s.store.UpdateMarketSourceFetchStatus(ctx, src.ID, parsed.Name, parsed.Homepage, etag, lastMod, now, "")
}

func (s *Service) readSourceSnapshot(src domain.MarketSource) (ParsedIndex, bool, error) {
	if src.URL == domain.BuiltinDemoMarketURL {
		bundle, err := s.getDemoBundle()
		if err != nil {
			return ParsedIndex{}, false, err
		}
		parsed, err := ParseAndValidateIndex(bundle.rawIndex, src.ID, demoSourceName, true, s.validateURL)
		return parsed, err == nil, err
	}
	raw, err := os.ReadFile(s.snapshotPath(src.ID))
	if err != nil {
		return ParsedIndex{}, false, err
	}
	parsed, err := ParseAndValidateIndex(raw, src.ID, src.Name, false, s.validateURL)
	return parsed, err == nil, err
}

func (s *Service) snapshotPath(sourceID string) string {
	sum := sha256.Sum256([]byte(sourceID))
	return filepath.Join(s.cacheDir, hex.EncodeToString(sum[:16])+".json")
}

func (s *Service) statSnapshot(sourceID string) (os.FileInfo, bool) {
	info, err := os.Stat(s.snapshotPath(sourceID))
	if err != nil || info.IsDir() {
		return nil, false
	}
	return info, true
}

func (s *Service) writeSnapshotAtomic(sourceID string, data []byte) error {
	if err := os.MkdirAll(s.cacheDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.cacheDir, ".idx-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, s.snapshotPath(sourceID)); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func builtinPackageURL(pluginID string) string {
	return "builtin:" + pluginID
}

func (s *Service) getDemoBundle() (*demoBundle, error) {
	s.demoOnce.Do(func() {
		if s.demoFS == nil {
			s.demoErr = errors.New("当前构建未内嵌本地示例插件资源")
			return
		}
		dirs, err := fs.ReadDir(s.demoFS, ".")
		if err != nil {
			s.demoErr = fmt.Errorf("读取内嵌示例插件失败：%w", err)
			return
		}
		plugins := map[string]demoPlugin{}
		rawEntries := make([]RawIndexEntry, 0, len(dirs))
		for _, dir := range dirs {
			if !dir.IsDir() {
				continue
			}
			pluginFS, err := fs.Sub(s.demoFS, dir.Name())
			if err != nil {
				s.demoErr = err
				return
			}
			var names []string
			if err := fs.WalkDir(pluginFS, ".", func(p string, d fs.DirEntry, werr error) error {
				if werr != nil || d.IsDir() {
					return werr
				}
				names = append(names, p)
				return nil
			}); err != nil || len(names) == 0 {
				s.demoErr = fmt.Errorf("读取内嵌示例插件 %s 失败", dir.Name())
				return
			}
			sort.Strings(names)

			var rawMF []byte
			var zipBuf bytes.Buffer
			zw := zip.NewWriter(&zipBuf)
			for _, name := range names {
				data, rerr := fs.ReadFile(pluginFS, name)
				if rerr != nil {
					s.demoErr = rerr
					return
				}
				if path.Clean(name) == "plugin.json" {
					rawMF = data
				}
				hdr := &zip.FileHeader{Name: path.Clean(name), Method: zip.Deflate}
				hdr.SetMode(0o644)
				hdr.Modified = time.Unix(0, 0).UTC()
				w, cerr := zw.CreateHeader(hdr)
				if cerr != nil {
					s.demoErr = cerr
					return
				}
				if _, werr := w.Write(data); werr != nil {
					s.demoErr = werr
					return
				}
			}
			if err := zw.Close(); err != nil {
				s.demoErr = err
				return
			}
			mf, err := plugin.ParseAndValidateManifest(rawMF)
			if err != nil {
				s.demoErr = fmt.Errorf("内嵌示例插件 %s 清单无效：%w", dir.Name(), err)
				return
			}
			if _, dup := plugins[mf.ID]; dup {
				s.demoErr = fmt.Errorf("内嵌示例插件存在重复 id %q", mf.ID)
				return
			}
			zipBytes := zipBuf.Bytes()
			sum := sha256.Sum256(zipBytes)
			plugins[mf.ID] = demoPlugin{manifest: mf, zipBytes: zipBytes, sha256: hex.EncodeToString(sum[:])}
			rawEntries = append(rawEntries, RawIndexEntry{
				ID:            mf.ID,
				Name:          mf.Name,
				Version:       mf.Version,
				MinAppVersion: mf.MinAppVersion,
				Author:        mf.Author,
				License:       "MIT",
				Description:   mf.Description,
				Tags:          demoTags(mf.ID, mf.Capabilities),
				Capabilities:  mf.Capabilities,
				Permissions:   mf.Permissions,
				Download: domain.MarketDownload{
					URL:    builtinPackageURL(mf.ID),
					SHA256: hex.EncodeToString(sum[:]),
					Size:   int64(len(zipBytes)),
				},
				Changelog: "内置离线插件包，零外部下载，完整走 SHA-256 与权限预览安装流程。",
			})
		}
		if len(rawEntries) == 0 {
			s.demoErr = errors.New("内嵌示例插件目录为空")
			return
		}
		sort.Slice(rawEntries, func(i, j int) bool { return rawEntries[i].ID < rawEntries[j].ID })
		doc := RawIndex{
			SchemaVersion: domain.MarketIndexSchemaVersion,
			ID:            domain.BuiltinDemoMarketID,
			Name:          demoSourceName,
			Plugins:       rawEntries,
		}
		rawIdx, err := json.Marshal(doc)
		if err != nil {
			s.demoErr = err
			return
		}
		s.demo = &demoBundle{rawIndex: rawIdx, plugins: plugins}
	})
	return s.demo, s.demoErr
}

func demoTags(id string, capabilities []domain.PluginCapability) []string {
	switch id {
	case "mock-catalog":
		return []string{"demo", "lyrics", "offline"}
	case "subsonic":
		return []string{"subsonic", "navidrome", "self-hosted"}
	default:
		tags := make([]string, 0, len(capabilities))
		for _, cap := range capabilities {
			tags = append(tags, string(cap))
		}
		return tags
	}
}

func deriveSourceID(host, rawURL string) string {
	slug := nonSlugRe.ReplaceAllString(strings.ToLower(host), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "source"
	}
	if len(slug) > 36 {
		slug = strings.TrimRight(slug[:36], "-")
	}
	sum := sha256.Sum256([]byte(strings.ToLower(rawURL)))
	return slug + "-" + hex.EncodeToString(sum[:4])
}
