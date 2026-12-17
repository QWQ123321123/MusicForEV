package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/source"
)

// StateStore combines per-plugin isolated KV storage and non-secret setting persistence.
type StateStore interface {
	KVStore
	LoadPluginSettings(ctx context.Context, pluginID string) (map[string]string, error)
	SavePluginSettings(ctx context.Context, pluginID string, values map[string]string) error
	DeletePluginState(ctx context.Context, pluginID string) error
}

// ManagerOptions supplies directories, stores, stream cache, and initial enablement/grant maps.
type ManagerOptions struct {
	PluginsDir    string
	Store         StateStore
	Secrets       SecretStore
	Cache         *cache.Manager
	Registry      *source.Registry
	AACSupported  bool
	HookTimeout   time.Duration
	Enabled       map[string]bool
	LocalGrants   map[string][]string
	ProcessGrants map[string][]string
	PluginGains   map[string]float64
	Logger        func(level, pluginID, message string)
	OnNotice      func(string)
	OnAuthPrompt  func(pluginID string, session domain.PluginAuthSession)
	OnOpenURL     func(rawURL string)
	OnWebSignIn   func(ctx context.Context, req domain.PluginWebSignInRequest) (domain.PluginWebSignInResult, error)
}

type managedEntry struct {
	id        string
	dir       string
	manifest  domain.PluginManifest
	valid     bool
	enabled   bool
	settings  map[string]string
	lastError string
	instance  *Instance
}

// Manager discovers installed plugins, manages sandboxed runtime lifecycles, separates public config from
// keyring secrets, and keeps source.Registry synchronized with enabled stream-capable plugins.
type Manager struct {
	pluginsDir   string
	store        StateStore
	secrets      SecretStore
	cacheMgr     *cache.Manager
	registry     *source.Registry
	aacSupported bool
	hookTimeout  time.Duration
	logger       func(level, pluginID, message string)
	onNotice     func(string)
	onAuthPrompt func(pluginID string, session domain.PluginAuthSession)
	onOpenURL    func(rawURL string)
	onWebSignIn  func(ctx context.Context, req domain.PluginWebSignInRequest) (domain.PluginWebSignInResult, error)

	mu            sync.RWMutex
	entries       map[string]*managedEntry
	enabled       map[string]bool
	localGrants   map[string][]string
	processGrants map[string][]string
	pluginGains   map[string]float64
	closed        bool
}

// NewManager constructs a plugin Manager without starting scripts until ReloadAll is called.
func NewManager(opts ManagerOptions) *Manager {
	enabled := maps.Clone(opts.Enabled)
	if enabled == nil {
		enabled = map[string]bool{}
	}
	grants := make(map[string][]string, len(opts.LocalGrants))
	for k, v := range opts.LocalGrants {
		grants[k] = slices.Clone(v)
	}
	procGrants := make(map[string][]string, len(opts.ProcessGrants))
	for k, v := range opts.ProcessGrants {
		procGrants[k] = slices.Clone(v)
	}
	gains := maps.Clone(opts.PluginGains)
	if gains == nil {
		gains = map[string]float64{}
	}
	return &Manager{
		pluginsDir:    filepath.Clean(opts.PluginsDir),
		store:         opts.Store,
		secrets:       opts.Secrets,
		cacheMgr:      opts.Cache,
		registry:      opts.Registry,
		aacSupported:  opts.AACSupported,
		hookTimeout:   opts.HookTimeout,
		logger:        opts.Logger,
		onNotice:      opts.OnNotice,
		onAuthPrompt:  opts.OnAuthPrompt,
		onOpenURL:     opts.OnOpenURL,
		onWebSignIn:   opts.OnWebSignIn,
		entries:       map[string]*managedEntry{},
		enabled:       enabled,
		localGrants:   grants,
		processGrants: procGrants,
		pluginGains:   gains,
	}
}

// PreviewImport validates sourcePath (directory or .zip) without modifying pluginsDir.
func (m *Manager) PreviewImport(sourcePath string) (domain.PluginImportPreview, error) {
	return PreviewImport(sourcePath, m.pluginsDir)
}

// Install extracts a validated folder or ZIP into pluginsDir and enables it immediately since the user explicitly approved permissions.
func (m *Manager) Install(ctx context.Context, sourcePath string) (domain.PluginManifest, error) {
	manifest, err := Install(sourcePath, m.pluginsDir)
	if err != nil {
		return domain.PluginManifest{}, err
	}
	m.mu.Lock()
	m.enabled[manifest.ID] = true
	m.mu.Unlock()
	if err := m.Reload(ctx, manifest.ID); err != nil {
		return manifest, err
	}
	return manifest, nil
}

// Uninstall stops a running plugin, deletes its directory, clears plugin-local KV/settings, and keeps user track metadata untouched.
func (m *Manager) Uninstall(ctx context.Context, pluginID string) error {
	if err := ValidatePluginID(pluginID); err != nil {
		return err
	}
	m.mu.Lock()
	entry := m.entries[pluginID]
	var inst *Instance
	if entry != nil {
		inst = entry.instance
		delete(m.entries, pluginID)
	}
	delete(m.enabled, pluginID)
	delete(m.localGrants, pluginID)
	delete(m.processGrants, pluginID)
	delete(m.pluginGains, pluginID)
	m.mu.Unlock()

	if inst != nil {
		inst.Close()
	}
	m.syncRegistry()
	if err := Uninstall(m.pluginsDir, pluginID); err != nil {
		return err
	}
	if m.store != nil {
		if err := m.store.DeletePluginState(ctx, pluginID); err != nil {
			return err
		}
	}
	return nil
}

// ReloadAll scans pluginsDir, restarts enabled plugins cleanly, and updates source.Registry.
func (m *Manager) ReloadAll(ctx context.Context) error {
	if err := os.MkdirAll(m.pluginsDir, 0o755); err != nil {
		return fmt.Errorf("创建插件根目录失败：%w", err)
	}
	dirEntries, err := os.ReadDir(m.pluginsDir)
	if err != nil {
		return fmt.Errorf("读取插件目录失败：%w", err)
	}

	next := make(map[string]*managedEntry)
	for _, de := range dirEntries {
		if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		entry := m.loadEntry(ctx, de.Name())
		next[entry.id] = entry
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		for _, e := range next {
			if e.instance != nil {
				e.instance.Close()
			}
		}
		return errPluginClosed
	}
	old := m.entries
	m.entries = next
	m.mu.Unlock()

	for _, e := range old {
		if e.instance != nil {
			e.instance.Close()
		}
	}
	m.syncRegistry()
	return nil
}

// Reload stops and reloads a single installed plugin by directory/ID.
func (m *Manager) Reload(ctx context.Context, pluginID string) error {
	if err := ValidatePluginID(pluginID); err != nil {
		return err
	}
	entry := m.loadEntry(ctx, pluginID)

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		if entry.instance != nil {
			entry.instance.Close()
		}
		return errPluginClosed
	}
	prev := m.entries[pluginID]
	m.entries[pluginID] = entry
	m.mu.Unlock()

	if prev != nil && prev.instance != nil {
		prev.instance.Close()
	}
	m.syncRegistry()
	if entry.lastError != "" {
		return fmt.Errorf("%s", entry.lastError)
	}
	return nil
}

// SetEnabled toggles whether pluginID runs in a sandboxed goja instance.
func (m *Manager) SetEnabled(ctx context.Context, pluginID string, on bool) error {
	m.mu.Lock()
	m.enabled[pluginID] = on
	m.mu.Unlock()
	return m.Reload(ctx, pluginID)
}

// SaveConfig stores non-secret fields in SQLite (or in-memory if store is nil) and writes secret fields exclusively to SecretStore.
func (m *Manager) SaveConfig(ctx context.Context, pluginID string, publicVals, secretVals map[string]string) error {
	m.mu.RLock()
	entry := m.entries[pluginID]
	m.mu.RUnlock()
	if entry == nil || !entry.valid {
		return fmt.Errorf("未找到有效插件 %q", pluginID)
	}
	filtered := filterPublicSettings(entry.manifest, publicVals)
	secretKeys := map[string]bool{}
	for _, f := range entry.manifest.Settings {
		if f.Type == domain.SettingSecret {
			secretKeys[f.Key] = true
		}
	}
	if m.store != nil {
		if err := m.store.SavePluginSettings(ctx, pluginID, filtered); err != nil {
			return err
		}
	}
	scoped := newScopedSecrets(pluginID, m.secrets)
	for k, v := range secretVals {
		if !secretKeys[k] {
			continue
		}
		if strings.TrimSpace(v) == "" {
			continue
		}
		if err := scoped.Set(k, v); err != nil {
			return fmt.Errorf("保存插件凭据 %q 失败：%w", k, err)
		}
	}
	m.mu.Lock()
	if cur := m.entries[pluginID]; cur != nil {
		cur.settings = maps.Clone(filtered)
		if cur.instance != nil {
			cur.instance.SetSettings(filtered)
		}
	}
	m.mu.Unlock()
	return nil
}

// ClearSecret deletes one schema-declared secret key from the plugin's isolated OS keyring namespace.
func (m *Manager) ClearSecret(pluginID, key string) error {
	if err := ValidatePluginID(pluginID); err != nil {
		return err
	}
	return newScopedSecrets(pluginID, m.secrets).Delete(key)
}

// SetLocalGrants updates explicitly authorized local/LAN hosts for pluginID and applies them immediately if running.
func (m *Manager) SetLocalGrants(pluginID string, grants []string) {
	cloned := slices.Clone(grants)
	m.mu.Lock()
	m.localGrants[pluginID] = cloned
	if entry := m.entries[pluginID]; entry != nil && entry.instance != nil {
		entry.instance.SetLocalGrants(cloned)
	}
	m.mu.Unlock()
}

// SetProcessGrants updates explicitly authorized external executables for pluginID and applies them immediately if running.
func (m *Manager) SetProcessGrants(pluginID string, grants []string) {
	cloned := slices.Clone(grants)
	m.mu.Lock()
	m.processGrants[pluginID] = cloned
	if entry := m.entries[pluginID]; entry != nil && entry.instance != nil {
		entry.instance.SetProcessGrants(cloned)
	}
	m.mu.Unlock()
}

// SetGainDB records the plugin-level loudness offset displayed inside PluginInfo snapshots.
func (m *Manager) SetGainDB(pluginID string, db float64) {
	m.mu.Lock()
	m.pluginGains[pluginID] = db
	m.mu.Unlock()
}

const maxCoverBytes = 4 << 20

// Use a single allocation for a known length, but never trust the header
// to enforce the byte limit. Chunked and decompressed bodies have no size.
func readCoverResponse(body io.Reader, size int64) ([]byte, error) {
	if size < 0 {
		return readBoundedAll(body, maxCoverBytes)
	}
	if size > maxCoverBytes {
		return nil, fmt.Errorf("内容超过上限（%d bytes）", maxCoverBytes)
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(body, data); err != nil {
		return nil, err
	}
	var extra [1]byte
	if _, err := io.ReadFull(body, extra[:]); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("封面响应超过声明长度")
	}
	return data, nil
}

// FetchCover downloads a remote cover image through pluginID's NetGuard with bounded size and timeout.
func (m *Manager) FetchCover(ctx context.Context, pluginID, rawURL string) ([]byte, error) {
	inst := m.Instance(pluginID)
	if inst == nil || inst.guard == nil {
		return nil, fmt.Errorf("插件 %q 未启用，无法拉取封面", pluginID)
	}
	mg := inst.mediaGuard
	if mg == nil {
		mg = inst.guard
	}
	if _, err := mg.ValidateURL(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(rawURL), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MusicForEV/1.0")
	req.Header.Set("Accept", "image/*,*/*;q=0.8")
	if extra := inst.ResolveHeadersForURL(ctx, rawURL, "image"); len(extra) > 0 {
		for k, vals := range extra {
			if len(vals) > 0 {
				req.Header.Set(k, vals[0])
			}
		}
	}
	client := inst.CoverHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("封面请求返回 HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "text/") || strings.Contains(ct, "html") || strings.Contains(ct, "json") {
		return nil, fmt.Errorf("封面响应类型非图片：%s", ct)
	}
	data, err := readCoverResponse(resp.Body, resp.ContentLength)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("封面响应为空")
	}
	return data, nil
}

// List returns detached snapshots of every discovered plugin sorted lexically by ID without ever exposing secret values.
func (m *Manager) List() []domain.PluginInfo {
	m.mu.RLock()
	entries := make([]*managedEntry, 0, len(m.entries))
	for _, e := range m.entries {
		entries = append(entries, e)
	}
	grantsMap := make(map[string][]string, len(entries))
	procGrantsMap := make(map[string][]string, len(entries))
	gainsMap := make(map[string]float64, len(entries))
	for _, e := range entries {
		grantsMap[e.id] = slices.Clone(m.localGrants[e.id])
		procGrantsMap[e.id] = slices.Clone(m.processGrants[e.id])
		gainsMap[e.id] = m.pluginGains[e.id]
	}
	m.mu.RUnlock()

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].id < entries[j].id
	})
	out := make([]domain.PluginInfo, 0, len(entries))
	for _, e := range entries {
		secretSet := map[string]bool{}
		scoped := newScopedSecrets(e.id, m.secrets)
		for _, f := range e.manifest.Settings {
			if f.Type != domain.SettingSecret {
				continue
			}
			if _, ok, err := scoped.Get(f.Key); err == nil && ok {
				secretSet[f.Key] = true
			}
		}
		procTargets := CanonicalProcessTargets(e.manifest.Permissions.Process)
		var procAvail map[string]bool
		if len(procTargets) > 0 {
			procAvail = make(map[string]bool, len(procTargets))
			for _, target := range procTargets {
				_, ok := CheckProcessAvailable(e.dir, target)
				procAvail[target] = ok
			}
		}
		out = append(out, domain.PluginInfo{
			Manifest:         e.manifest.Clone(),
			Enabled:          e.enabled,
			Loaded:           e.instance != nil,
			Dir:              e.dir,
			LastError:        e.lastError,
			Settings:         maps.Clone(e.settings),
			SecretSet:        secretSet,
			GainDB:           gainsMap[e.id],
			LocalHosts:       grantsMap[e.id],
			ProcessTargets:   procTargets,
			ProcessGrants:    procGrantsMap[e.id],
			ProcessAvailable: procAvail,
		})
	}
	return out
}

// Instance returns the live runtime Instance for an enabled plugin ID, or nil if disabled/missing.
func (m *Manager) Instance(pluginID string) *Instance {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if e := m.entries[pluginID]; e != nil {
		return e.instance
	}
	return nil
}

// BrowseProviders returns live plugins declaring CapBrowse sorted by ID.
func (m *Manager) BrowseProviders() []source.BrowseProvider {
	insts := m.liveInstances()
	out := make([]source.BrowseProvider, 0, len(insts))
	for _, inst := range insts {
		if inst.manifest.HasCapability(domain.CapBrowse) {
			out = append(out, inst)
		}
	}
	return out
}

// SearchProviders returns live plugins declaring CapSearch sorted by ID.
func (m *Manager) SearchProviders() []source.SearchProvider {
	insts := m.liveInstances()
	out := make([]source.SearchProvider, 0, len(insts))
	for _, inst := range insts {
		if inst.manifest.HasCapability(domain.CapSearch) {
			out = append(out, inst)
		}
	}
	return out
}

// LyricsProviders returns live plugins declaring CapLyrics sorted by ID.
func (m *Manager) LyricsProviders() []source.LyricsProvider {
	insts := m.liveInstances()
	out := make([]source.LyricsProvider, 0, len(insts))
	for _, inst := range insts {
		if inst.manifest.HasCapability(domain.CapLyrics) {
			out = append(out, inst)
		}
	}
	return out
}

// Close shuts down every live plugin runtime cleanly.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	old := m.entries
	m.entries = map[string]*managedEntry{}
	m.mu.Unlock()

	for _, e := range old {
		if e.instance != nil {
			e.instance.Close()
		}
	}
	m.syncRegistry()
}

func (m *Manager) liveInstances() []*Instance {
	m.mu.RLock()
	out := make([]*Instance, 0, len(m.entries))
	for _, e := range m.entries {
		if e.instance != nil {
			out = append(out, e.instance)
		}
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID() < out[j].ID()
	})
	return out
}

func (m *Manager) syncRegistry() {
	if m.registry == nil {
		return
	}
	insts := m.liveInstances()
	streams := make([]source.StreamProvider, 0, len(insts))
	for _, inst := range insts {
		if inst.manifest.HasCapability(domain.CapStream) {
			streams = append(streams, inst)
		}
	}
	m.registry.ReplaceNonLocal(streams)
}

func (m *Manager) loadEntry(ctx context.Context, folderName string) *managedEntry {
	dir := filepath.Join(m.pluginsDir, folderName)
	entry := &managedEntry{
		id:  folderName,
		dir: dir,
		manifest: domain.PluginManifest{
			ID:   folderName,
			Name: folderName,
		},
	}
	mfPath, err := ResolveContainedPath(dir, "plugin.json")
	if err != nil {
		entry.lastError = err.Error()
		return entry
	}
	f, err := os.Open(mfPath)
	if err != nil {
		entry.lastError = "缺少 plugin.json：" + err.Error()
		return entry
	}
	raw, readErr := readBoundedAll(f, maxManifestBytes)
	_ = f.Close()
	if readErr != nil {
		entry.lastError = "读取 plugin.json 失败：" + readErr.Error()
		return entry
	}
	manifest, err := ParseAndValidateManifest(raw)
	if err != nil {
		entry.lastError = err.Error()
		return entry
	}
	if manifest.ID != folderName {
		entry.lastError = fmt.Sprintf("插件目录名 %q 与插件标识 %q 不一致", folderName, manifest.ID)
		return entry
	}
	entry.id = manifest.ID
	entry.manifest = manifest
	entry.valid = true

	var saved map[string]string
	if m.store != nil {
		if loaded, lerr := m.store.LoadPluginSettings(ctx, manifest.ID); lerr == nil {
			saved = loaded
		}
	}
	entry.settings = filterPublicSettings(manifest, saved)

	m.mu.RLock()
	enabled := m.enabled[manifest.ID]
	grants := slices.Clone(m.localGrants[manifest.ID])
	procGrants := slices.Clone(m.processGrants[manifest.ID])
	m.mu.RUnlock()
	entry.enabled = enabled
	if !enabled {
		return entry
	}

	inst, err := NewInstance(InstanceOptions{
		Manifest:      manifest,
		Dir:           dir,
		Settings:      entry.settings,
		LocalGrants:   grants,
		ProcessGrants: procGrants,
		KV:            m.store,
		Secrets:       newScopedSecrets(manifest.ID, m.secrets),
		Cache:         m.cacheMgr,
		AACSupported:  m.aacSupported,
		HookTimeout:   m.hookTimeout,
		Logger:        m.logger,
		OnNotice:      m.onNotice,
		OnAuthPrompt:  m.onAuthPrompt,
		OnOpenURL:     m.onOpenURL,
		OnWebSignIn:   m.onWebSignIn,
	})
	if err != nil {
		entry.lastError = err.Error()
		return entry
	}
	entry.manifest = inst.Manifest()
	entry.instance = inst
	return entry
}
