package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/app"
	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/lyrics"
	"musicforev/internal/player"
	"musicforev/internal/plugin"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

type genGate struct {
	mu     sync.Mutex
	gen    uint64
	cancel context.CancelFunc
}

func (g *genGate) next(parent context.Context, timeout time.Duration) (uint64, context.Context, context.CancelFunc) {
	g.mu.Lock()
	if g.cancel != nil {
		g.cancel()
	}
	g.gen++
	gen := g.gen
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(parent, timeout)
	} else {
		ctx, cancel = context.WithCancel(parent)
	}
	g.cancel = cancel
	g.mu.Unlock()
	return gen, ctx, cancel
}

func (g *genGate) generation() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.gen
}

func (g *genGate) cancelCurrent() {
	g.mu.Lock()
	g.gen++
	if g.cancel != nil {
		g.cancel()
		g.cancel = nil
	}
	g.mu.Unlock()
}

func (g *genGate) isCurrent(gen uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.gen == gen
}

// pluginHost bridges UI commands to the sandboxed plugin.Manager, lyrics.Coordinator,
// native import file pickers, and cancellable background catalog/auth jobs.
type pluginHost struct {
	win        *mainWindow
	st         *store.Store
	ctrl       *app.Controller
	audHost    *audioHost
	pluginsDir string
	dataDir    string
	mgr        *plugin.Manager
	lyrics     *lyrics.Coordinator

	browseGate genGate
	colGate    genGate
	searchGate genGate
	lyricsGate genGate

	authMu      sync.Mutex
	authCancels map[string]context.CancelFunc

	onPluginsChanged func(initial bool)
	deferredBrowse   string // Window thread only; never retry an empty or failed response automatically.
	closed           bool
}

func newPluginHost(win *mainWindow, st *store.Store, ctrl *app.Controller, audHost *audioHost, cacheMgr *cache.Manager, paths store.Paths, settings domain.AppSettings) *pluginHost {
	h := &pluginHost{
		win:         win,
		st:          st,
		ctrl:        ctrl,
		audHost:     audHost,
		pluginsDir:  paths.PluginsDir,
		dataDir:     paths.DataDir,
		authCancels: map[string]context.CancelFunc{},
	}
	h.mgr = plugin.NewManager(plugin.ManagerOptions{
		PluginsDir:    paths.PluginsDir,
		Store:         st,
		Secrets:       plugin.NewMyGoSecretStore(mygo.Secrets),
		Cache:         cacheMgr,
		Registry:      audHost.registry,
		AACSupported:  player.AACSupported(),
		Enabled:       settings.EnabledPlugins,
		LocalGrants:   settings.LocalNetworkGrants,
		ProcessGrants: settings.ProcessGrants,
		PluginGains:   settings.PluginGainDB,
		OnNotice: func(msg string) {
			h.win.Update(func() {
				if !h.closed {
					h.ctrl.SetNotice(msg)
				}
			})
		},
		OnAuthPrompt: func(pluginID string, session domain.PluginAuthSession) {
			h.win.Update(func() {
				if !h.closed {
					h.ctrl.SetPluginAuth(pluginID, session)
				}
			})
		},
		OnOpenURL: func(rawURL string) {
			openSafeExternalURL(rawURL, h.postNotice)
		},
		OnWebSignIn: h.runWebSignIn,
	})
	h.lyrics = lyrics.NewCoordinator(
		h.mgr.LyricsProviders,
		func() []string { return h.ctrl.SettingsSnapshot().LyricsSourcePriority },
		st,
	)
	return h
}

// Start discovers installed plugins off the UI thread and primes Discover when a browse-capable plugin is active.
func (h *pluginHost) Start() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		// Install already starts each new plugin. Scan existing entries first so
		// first-run plugins do not execute their module initialization twice.
		err := h.mgr.ReloadAll(ctx)
		var seedErr error
		if root := bundledPluginsRoot(); root != "" {
			installed, err := seedBundledPlugins(ctx, root, h.pluginsDir, filepath.Join(h.dataDir, bundledPluginsStateFile), h.mgr.Install)
			for _, id := range installed {
				// Persist enablement so later launches load the preinstalled
				// sources without depending on the in-memory manager state.
				h.ctrl.SetPluginEnabledSetting(id, true)
			}
			seedErr = err
			logSeedErr(seedErr)
		}
		list := h.mgr.List()
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetPlugins(list)
			switch {
			case err != nil:
				h.ctrl.SetNotice("加载插件目录失败：" + err.Error())
			case seedErr != nil:
				h.ctrl.SetNotice("部分预装插件未能安装：" + truncateNotice(seedErr.Error(), 160))
			}
			h.ensureDefaultDiscover()
			h.notifyPluginsChanged(true)
			if cur := h.ctrl.OverlaySnapshot().Playback.Current; cur != nil {
				cp := *cur
				h.LoadLyrics(&cp, false)
			}
		})
	}()
}

// HandleAction dispatches user actions belonging to plugin management, Discover, Search, and lyrics.
func (h *pluginHost) HandleAction(action domain.Action) {
	if h.closed {
		return
	}
	switch action.Kind {
	case domain.ActionImportPluginFolder:
		h.pickImport(true)
	case domain.ActionImportPluginZip:
		h.pickImport(false)
	case domain.ActionImportPluginPath:
		h.previewImportPath(action.StringValue)
	case domain.ActionConfirmPluginImport:
		h.confirmImport(action.BoolValue)
	case domain.ActionCancelPluginImport:
		cleanupPreviewTemp(h.ctrl.SetImportPreview(nil))
	case domain.ActionSetPluginEnabled:
		h.setEnabled(action.PluginID, action.BoolValue)
	case domain.ActionReloadPlugin:
		h.reloadOne(action.PluginID)
	case domain.ActionReloadAllPlugins:
		h.reloadAll()
	case domain.ActionUninstallPlugin:
		h.uninstall(action.PluginID)
	case domain.ActionOpenPluginsDir:
		go func() {
			if err := mygo.Shell.OpenPath(h.pluginsDir); err != nil {
				h.postNotice("无法打开插件目录：" + err.Error())
			}
		}()
	case domain.ActionSavePluginConfig:
		h.saveConfig(action.PluginID, action.SettingsMap, action.SecretMap)
	case domain.ActionClearPluginSecret:
		h.clearSecret(action.PluginID, action.StringValue)
	case domain.ActionSetPluginGainDB:
		h.mgr.SetGainDB(action.PluginID, action.FloatValue)
		h.audHost.SetPluginGains(h.ctrl.SettingsSnapshot().PluginGainDB)
	case domain.ActionGrantLocalNetwork:
		h.grantLocalHost(action.PluginID, action.StringValue)
	case domain.ActionRevokeLocalNetwork:
		h.revokeLocalHost(action.PluginID, action.StringValue)
	case domain.ActionGrantPluginProcess:
		h.grantPluginProcess(action.PluginID, action.StringValue)
	case domain.ActionRevokePluginProcess:
		h.revokePluginProcess(action.PluginID, action.StringValue)
	case domain.ActionStartPluginAuth:
		h.startAuth(action.PluginID)
	case domain.ActionCancelPluginAuth:
		h.cancelAuth(action.PluginID)
		h.ctrl.SetPluginAuth(action.PluginID, domain.PluginAuthSession{})
	case domain.ActionLogoutPluginAuth:
		h.logoutAuth(action.PluginID)
	case domain.ActionOpenExternalURL:
		openSafeExternalURL(action.StringValue, h.postNotice)
	case domain.ActionSetHomePreferences:
		h.loadDeferredBrowse()
	case domain.ActionSelectDiscoverSource:
		h.loadBrowse(action.PluginID, "", "", false)
	case domain.ActionSelectDiscoverTab:
		srcID := action.PluginID
		if srcID == "" {
			srcID = h.ctrl.ViewSnapshot().Discover.SourceID
		}
		h.loadBrowse(srcID, "", action.StringValue, false)
	case domain.ActionLoadMoreDiscover:
		cur := h.ctrl.ViewSnapshot().Discover
		if !cur.Busy && cur.Page.HasMore && cur.Page.NextCursor != "" {
			h.loadBrowse(cur.SourceID, cur.Page.NextCursor, cur.Section, true)
		}
	case domain.ActionOpenCollection:
		if action.Collection != nil {
			h.loadCollection(*action.Collection, 1, action.ReturnTo)
		}
	case domain.ActionLoadMoreCollection:
		if action.Collection != nil && action.PageNumber > 1 {
			h.loadCollection(*action.Collection, action.PageNumber, domain.CollectionPosition{})
		}
	case domain.ActionCloseCollection:
		h.colGate.cancelCurrent()
	case domain.ActionRunSearch:
		kind := action.CatalogKind
		if !kind.Valid() {
			kind = h.ctrl.ViewSnapshot().Search.Kind
		}
		h.runSearch(action.StringValue, action.PluginID, kind)
	case domain.ActionRefreshLyrics:
		if cur := h.ctrl.OverlaySnapshot().Playback.Current; cur != nil {
			cp := *cur
			h.LoadLyrics(&cp, true)
		}
	}
}

// LoadLyrics resolves lyrics asynchronously for track, cancelling any prior in-flight request.
func (h *pluginHost) LoadLyrics(track *domain.Track, forceRefresh bool) {
	if h.closed {
		return
	}
	if track == nil || track.Key == "" {
		h.lyricsGate.cancelCurrent()
		h.ctrl.SetLyrics(nil, false)
		return
	}
	gen, ctx, cancel := h.lyricsGate.next(context.Background(), 15*time.Second)
	target := *track
	h.ctrl.SetLyrics(nil, true)
	go func() {
		defer cancel()
		doc, _ := h.lyrics.Resolve(ctx, target, forceRefresh)
		h.win.Update(func() {
			if h.closed || !h.lyricsGate.isCurrent(gen) {
				return
			}
			h.ctrl.SetLyrics(doc, false)
		})
	}()
}

// Close halts active auth pollers, cancels in-flight hooks, and closes every plugin runtime.
func (h *pluginHost) Close() {
	if h == nil || h.closed {
		return
	}
	h.closed = true
	h.browseGate.cancelCurrent()
	h.colGate.cancelCurrent()
	h.searchGate.cancelCurrent()
	h.lyricsGate.cancelCurrent()
	h.authMu.Lock()
	for id, cancel := range h.authCancels {
		cancel()
		delete(h.authCancels, id)
	}
	h.authMu.Unlock()
	if h.mgr != nil {
		h.mgr.Close()
	}
}

func (h *pluginHost) postNotice(msg string) {
	h.win.Update(func() {
		if !h.closed {
			h.ctrl.SetNotice(msg)
		}
	})
}

func (h *pluginHost) previewImportPath(path string) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return
	}
	go func() {
		preview, perr := h.mgr.PreviewImport(trimmed)
		h.win.Update(func() {
			if h.closed {
				return
			}
			if perr != nil {
				h.ctrl.SetNotice("拖入项不是有效的插件包：" + perr.Error())
				return
			}
			cleanupPreviewTemp(h.ctrl.SetImportPreview(&preview))
		})
	}()
}

func (h *pluginHost) pickImport(directory bool) {
	opts := mygo.OpenDialogOptions{
		Parent:    h.win.Window,
		Title:     "选择插件 ZIP 压缩包",
		Directory: directory,
	}
	if directory {
		opts.Title = "选择本地插件文件夹"
	} else {
		opts.Filters = []mygo.FileFilter{{Name: "MusicForEV 插件包 (.zip)", Extensions: []string{"zip"}}}
	}
	go func() {
		selected, err := mygo.Dialog.Open(opts)
		if err != nil {
			h.postNotice("打开插件选择器失败：" + err.Error())
			return
		}
		if len(selected) == 0 {
			return
		}
		preview, perr := h.mgr.PreviewImport(selected[0])
		h.win.Update(func() {
			if h.closed {
				return
			}
			if perr != nil {
				h.ctrl.SetNotice("插件文件检查未通过：" + perr.Error())
				return
			}
			cleanupPreviewTemp(h.ctrl.SetImportPreview(&preview))
		})
	}()
}

func (h *pluginHost) confirmImport(grantDeclaredProcs bool) {
	preview := h.ctrl.SetImportPreview(nil)
	if preview == nil {
		return
	}
	go func() {
		defer cleanupPreviewTemp(preview)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		mf, err := h.mgr.Install(ctx, preview.SourcePath)
		var grantedProcs []string
		if err == nil && grantDeclaredProcs && len(mf.Permissions.Process) > 0 {
			grantedProcs = plugin.CanonicalProcessTargets(mf.Permissions.Process)
			h.mgr.SetProcessGrants(mf.ID, grantedProcs)
		}
		if err == nil && preview.FromMarket {
			_ = h.st.SavePluginOrigin(ctx, domain.PluginOrigin{
				PluginID:    mf.ID,
				SourceID:    preview.MarketSourceID,
				SourceName:  preview.MarketSourceName,
				Version:     mf.Version,
				SHA256:      preview.SHA256,
				Signed:      preview.Signed,
				InstalledAt: time.Now().Unix(),
			})
		}
		list := h.mgr.List()
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			if err != nil {
				h.ctrl.SetPlugins(list)
				h.ctrl.SetNotice("安装插件失败：" + err.Error())
				return
			}
			h.ctrl.SetPluginEnabledSetting(mf.ID, true)
			if len(grantedProcs) > 0 {
				h.ctrl.SetPluginProcessGrants(mf.ID, grantedProcs)
			}
			h.ctrl.SetPlugins(list)
			h.ctrl.SelectPlugin(mf.ID)
			h.ctrl.SetPluginsTab(domain.PluginsTabInstalled)
			if len(grantedProcs) > 0 {
				h.ctrl.SetNotice(fmt.Sprintf("已安装、启用插件“%s”（v%s），并授权外部程序：%s", mf.Name, mf.Version, strings.Join(grantedProcs, "、")))
			} else {
				h.ctrl.SetNotice(fmt.Sprintf("已安装并启用插件“%s”（v%s）", mf.Name, mf.Version))
			}
			h.ensureDefaultDiscover()
			h.notifyPluginsChanged(false)
		})
	}()
}

// runWebSignIn opens an ephemeral, isolated mygo login popup window for plugins calling host.webSignIn(...)
// (e.g., YouTube Music, Apple Music, Bilibili web login) while keeping the main UI 100% pure Go Native UI.
func (h *pluginHost) runWebSignIn(ctx context.Context, req domain.PluginWebSignInRequest) (domain.PluginWebSignInResult, error) {
	sess := mygo.NewEphemeralSession()
	closedCh := make(chan struct{})
	var closeOnce sync.Once
	markClosed := func() { closeOnce.Do(func() { close(closedCh) }) }

	title := req.Title
	if title == "" {
		title = "插件账号登录"
	}
	loginWin := mygo.NewWindow(mygo.WindowOptions{
		Title:  title,
		URL:    req.URL,
		Width:  540,
		Height: 700,
		Parent: h.win.Window,
		Page: mygo.PageOptions{
			Session:   sess,
			UserAgent: req.UserAgent,
			DevTools:  mygo.DevToolsDisabled,
		},
	})
	offClose := loginWin.OnClose(func(*mygo.CloseEvent) {
		markClosed()
	})
	defer func() {
		offClose()
		loginWin.Close()
		_ = sess.ClearData(mygo.SiteDataAll)
	}()

	cookieTargets := req.CookiesOf
	if len(cookieTargets) == 0 {
		cookieTargets = []string{req.URL}
	}
	collectCookies := func() (string, map[string]string) {
		byName := map[string]string{}
		var parts []string
		for _, rawTarget := range cookieTargets {
			filter := mygo.CookieFilter{}
			t := strings.TrimSpace(rawTarget)
			if strings.Contains(t, "://") {
				filter.URL = t
			} else if t != "" {
				filter.Domain = t
			}
			list, err := sess.Cookies.List(filter)
			if err != nil {
				continue
			}
			for _, c := range list {
				if c.Name == "" {
					continue
				}
				if _, exists := byName[c.Name]; !exists {
					byName[c.Name] = c.Value
					parts = append(parts, c.Name+"="+c.Value)
				}
			}
		}
		return strings.Join(parts, "; "), byName
	}

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	until := strings.TrimSpace(req.Until)
	for {
		select {
		case <-ctx.Done():
			return domain.PluginWebSignInResult{}, ctx.Err()
		case <-closedCh:
			cookieHeader, cookieMap := collectCookies()
			if cookieHeader != "" {
				return domain.PluginWebSignInResult{Cookie: cookieHeader, Cookies: cookieMap, URL: req.URL}, nil
			}
			return domain.PluginWebSignInResult{}, fmt.Errorf("登录窗口已关闭")
		case <-ticker.C:
			pg := loginWin.Page()
			curURL := ""
			if pg != nil {
				curURL = pg.URL()
			}
			if until != "" && curURL != "" && strings.Contains(curURL, until) {
				cookieHeader, cookieMap := collectCookies()
				if cookieHeader != "" {
					return domain.PluginWebSignInResult{Cookie: cookieHeader, Cookies: cookieMap, URL: curURL}, nil
				}
			}
		}
	}
}

func (h *pluginHost) notifyPluginsChanged(initial bool) {
	if h.onPluginsChanged != nil {
		h.onPluginsChanged(initial)
	}
}

func cleanupPreviewTemp(p *domain.PluginImportPreview) {
	if p != nil && p.TempFile && p.SourcePath != "" {
		_ = os.Remove(p.SourcePath)
	}
}

func (h *pluginHost) setEnabled(pluginID string, on bool) {
	if pluginID == "" {
		return
	}
	if !on {
		h.cancelAuth(pluginID)
	}
	h.ctrl.SetPluginEnabledSetting(pluginID, on)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := h.mgr.SetEnabled(ctx, pluginID, on)
		list := h.mgr.List()
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetPlugins(list)
			if err != nil {
				h.ctrl.SetNotice(fmt.Sprintf("切换插件 %s 状态失败：%v", pluginID, err))
			}
			h.ensureDefaultDiscover()
		})
	}()
}

func (h *pluginHost) reloadOne(pluginID string) {
	if pluginID == "" {
		return
	}
	h.cancelAuth(pluginID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := h.mgr.Reload(ctx, pluginID)
		list := h.mgr.List()
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetPlugins(list)
			if err != nil {
				h.ctrl.SetNotice(fmt.Sprintf("重载插件 %s 失败：%v", pluginID, err))
				return
			}
			h.ctrl.SetNotice("已重载插件 " + pluginID)
			h.refreshDiscoverIfRelevant(pluginID)
		})
	}()
}

func (h *pluginHost) reloadAll() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := h.mgr.ReloadAll(ctx)
		list := h.mgr.List()
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetPlugins(list)
			if err != nil {
				h.ctrl.SetNotice("扫描插件目录失败：" + err.Error())
				return
			}
			h.ensureDefaultDiscover()
			h.notifyPluginsChanged(false)
		})
	}()
}

func (h *pluginHost) uninstall(pluginID string) {
	if pluginID == "" {
		return
	}
	h.cancelAuth(pluginID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := h.mgr.Uninstall(ctx, pluginID)
		list := h.mgr.List()
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			if err != nil {
				h.ctrl.SetNotice("卸载插件失败：" + err.Error())
				return
			}
			h.ctrl.RemovePluginSettings(pluginID)
			h.audHost.SetPluginGains(h.ctrl.SettingsSnapshot().PluginGainDB)
			h.ctrl.SetPlugins(list)
			h.ctrl.SetNotice(fmt.Sprintf("已卸载插件 %s（个人曲库标签、歌单与听歌记录均已保留）", pluginID))
			h.ensureDefaultDiscover()
			h.notifyPluginsChanged(false)
		})
	}()
}

func (h *pluginHost) saveConfig(pluginID string, publicVals, secretVals map[string]string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := h.mgr.SaveConfig(ctx, pluginID, publicVals, secretVals)
		list := h.mgr.List()
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetPlugins(list)
			if err != nil {
				h.ctrl.SetNotice("保存插件配置失败：" + err.Error())
				return
			}
			for _, p := range list {
				if p.Manifest.ID == pluginID {
					if suggested := domain.SuggestPluginHosts(p.Manifest, p.Settings, p.LocalHosts); len(suggested) > 0 {
						h.ctrl.SetNotice(fmt.Sprintf("已保存插件配置；检测到未授权地址 %s，请在下方点击「一键授权」放行。", strings.Join(suggested, "、")))
						h.refreshDiscoverIfRelevant(pluginID)
						return
					}
					break
				}
			}
			h.ctrl.SetNotice("已保存插件配置（敏感信息已安全保存）")
			h.refreshDiscoverIfRelevant(pluginID)
		})
	}()
}

func (h *pluginHost) clearSecret(pluginID, key string) {
	go func() {
		err := h.mgr.ClearSecret(pluginID, key)
		list := h.mgr.List()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetPlugins(list)
			if err != nil {
				h.ctrl.SetNotice("清除保存的登录信息失败：" + err.Error())
				return
			}
			h.ctrl.SetNotice("已清除保存的登录信息 " + key)
		})
	}()
}

func (h *pluginHost) grantLocalHost(pluginID, rawHost string) {
	norm, err := plugin.NormalizeLocalGrant(rawHost)
	if err != nil {
		h.ctrl.SetNotice(err.Error())
		return
	}
	cur := h.ctrl.SettingsSnapshot().LocalNetworkGrants[pluginID]
	if slices.Contains(cur, norm) {
		return
	}
	cur = append(cur, norm)
	h.mgr.SetLocalGrants(pluginID, cur)
	h.ctrl.SetPluginLocalGrants(pluginID, cur)
	h.ctrl.SetNotice(fmt.Sprintf("已授权插件 %s 访问 %s", pluginID, norm))
	h.refreshDiscoverIfRelevant(pluginID)
}

func (h *pluginHost) refreshDiscoverIfRelevant(pluginID string) {
	if h == nil || h.closed || pluginID == "" {
		return
	}
	inst := h.mgr.Instance(pluginID)
	if inst == nil || !inst.Manifest().HasCapability(domain.CapBrowse) {
		return
	}
	cur := h.ctrl.ViewSnapshot().Discover
	if cur.SourceID == "" || cur.SourceID == pluginID || cur.Error != "" {
		sec := cur.Section
		if cur.SourceID != pluginID {
			sec = ""
		}
		h.loadBrowse(pluginID, "", sec, false)
	}
}

func (h *pluginHost) revokeLocalHost(pluginID, target string) {
	cur := h.ctrl.SettingsSnapshot().LocalNetworkGrants[pluginID]
	next := make([]string, 0, len(cur))
	for _, g := range cur {
		if !strings.EqualFold(g, target) {
			next = append(next, g)
		}
	}
	h.mgr.SetLocalGrants(pluginID, next)
	h.ctrl.SetPluginLocalGrants(pluginID, next)
}

func (h *pluginHost) grantPluginProcess(pluginID, target string) {
	if pluginID == "" {
		return
	}
	snap := h.ctrl.ViewSnapshot()
	var targets []string
	for _, p := range snap.Plugins {
		if p.Manifest.ID == pluginID {
			targets = p.ProcessTargets
			if len(targets) == 0 {
				targets = plugin.CanonicalProcessTargets(p.Manifest.Permissions.Process)
			}
			break
		}
	}
	cur := slices.Clone(snap.Settings.ProcessGrants[pluginID])
	if target == "*" || strings.TrimSpace(target) == "" {
		for _, t := range targets {
			if !slices.Contains(cur, t) {
				cur = append(cur, t)
			}
		}
		h.mgr.SetProcessGrants(pluginID, cur)
		h.ctrl.SetPluginProcessGrants(pluginID, cur)
		h.ctrl.SetNotice(fmt.Sprintf("已授权插件运行以下程序：%s", strings.Join(cur, "、")))
		return
	}
	trimmed := strings.TrimSpace(target)
	if !slices.Contains(targets, trimmed) {
		h.ctrl.SetNotice("目标程序不在该插件声明的程序列表中：" + trimmed)
		return
	}
	if !slices.Contains(cur, trimmed) {
		cur = append(cur, trimmed)
	}
	h.mgr.SetProcessGrants(pluginID, cur)
	h.ctrl.SetPluginProcessGrants(pluginID, cur)
	h.ctrl.SetNotice(fmt.Sprintf("已授权插件运行外部程序 %s", trimmed))
}

func (h *pluginHost) revokePluginProcess(pluginID, target string) {
	if pluginID == "" {
		return
	}
	cur := h.ctrl.SettingsSnapshot().ProcessGrants[pluginID]
	var next []string
	if target != "*" && strings.TrimSpace(target) != "" {
		for _, g := range cur {
			if !strings.EqualFold(g, strings.TrimSpace(target)) {
				next = append(next, g)
			}
		}
	}
	h.mgr.SetProcessGrants(pluginID, next)
	h.ctrl.SetPluginProcessGrants(pluginID, next)
	if len(next) == 0 {
		h.ctrl.SetNotice("已撤销该插件的全部外部程序权限")
	} else {
		h.ctrl.SetNotice("已撤销该插件运行 " + target + " 的权限")
	}
}

func (h *pluginHost) startAuth(pluginID string) {
	inst := h.mgr.Instance(pluginID)
	if inst == nil {
		h.ctrl.SetNotice("请先启用该插件后再登录")
		return
	}
	h.cancelAuth(pluginID)
	ctx, cancel := context.WithCancel(context.Background())
	h.authMu.Lock()
	h.authCancels[pluginID] = cancel
	h.authMu.Unlock()

	h.ctrl.SetPluginAuth(pluginID, domain.PluginAuthSession{
		PluginID: pluginID,
		Status:   domain.AuthPending,
		Message:  "正在发起登录会话…",
	})
	if inst.IsMyGo() {
		go func() {
			defer h.cancelAuth(pluginID)
			signCtx, signCancel := context.WithTimeout(ctx, 3*time.Minute)
			session, err := inst.MyGoSignIn(signCtx)
			signCancel()
			if ctx.Err() != nil {
				return
			}
			h.win.Update(func() {
				if h.closed {
					return
				}
				if err != nil {
					h.ctrl.SetPluginAuth(pluginID, domain.PluginAuthSession{
						PluginID: pluginID,
						Status:   domain.AuthError,
						Message:  err.Error(),
					})
					return
				}
				h.ctrl.SetPluginAuth(pluginID, session)
				h.ctrl.SetNotice(session.Message)
				h.refreshDiscoverIfRelevant(pluginID)
			})
		}()
		return
	}
	go func() {
		defer h.cancelAuth(pluginID)
		startCtx, startCancel := context.WithTimeout(ctx, 15*time.Second)
		session, err := inst.AuthStart(startCtx)
		startCancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			h.win.Update(func() {
				if !h.closed {
					h.ctrl.SetPluginAuth(pluginID, domain.PluginAuthSession{
						PluginID: pluginID,
						Status:   domain.AuthError,
						Message:  err.Error(),
					})
				}
			})
			return
		}
		h.win.Update(func() {
			if !h.closed {
				h.ctrl.SetPluginAuth(pluginID, session)
			}
		})

		ticker := time.NewTicker(time.Duration(max(session.IntervalSec, 1)) * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if session.ExpiresAtUnix > 0 && time.Now().Unix() > session.ExpiresAtUnix {
					expired := session.Clone()
					expired.Status = domain.AuthExpired
					expired.Message = "登录二维码已过期，请重新发起。"
					h.win.Update(func() {
						if !h.closed {
							h.ctrl.SetPluginAuth(pluginID, expired)
						}
					})
					return
				}
				pollCtx, pollCancel := context.WithTimeout(ctx, 12*time.Second)
				res, perr := inst.AuthPoll(pollCtx, session.SessionID)
				pollCancel()
				if ctx.Err() != nil {
					return
				}
				updated := session.Clone()
				if perr != nil {
					updated.Status = domain.AuthError
					updated.Message = perr.Error()
				} else {
					updated.Status = res.Status
					if res.Message != "" {
						updated.Message = res.Message
					}
					if res.AccountLabel != "" {
						updated.AccountLabel = res.AccountLabel
					}
				}
				done := updated.Status != domain.AuthPending
				h.win.Update(func() {
					if !h.closed {
						h.ctrl.SetPluginAuth(pluginID, updated)
					}
				})
				if done {
					return
				}
			}
		}
	}()
}

func (h *pluginHost) cancelAuth(pluginID string) {
	h.authMu.Lock()
	if cancel, ok := h.authCancels[pluginID]; ok {
		cancel()
		delete(h.authCancels, pluginID)
	}
	h.authMu.Unlock()
}

func (h *pluginHost) logoutAuth(pluginID string) {
	h.cancelAuth(pluginID)
	inst := h.mgr.Instance(pluginID)
	if inst == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := inst.AuthLogout(ctx)
		list := h.mgr.List()
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetPlugins(list)
			h.ctrl.SetPluginAuth(pluginID, domain.PluginAuthSession{})
			if err != nil {
				h.ctrl.SetNotice("退出登录失败：" + err.Error())
				return
			}
			h.ctrl.SetNotice("已退出插件账号登录")
		})
	}()
}

func (h *pluginHost) ensureDefaultDiscover() {
	providers := h.mgr.BrowseProviders()
	cur := h.ctrl.ViewSnapshot().Discover
	if len(providers) == 0 {
		h.browseGate.cancelCurrent()
		h.deferredBrowse = ""
		if cur.SourceID != "" || len(cur.Page.Tracks) > 0 || cur.Collection != nil {
			h.ctrl.SetDiscover(domain.DiscoverState{})
		}
		return
	}
	stillActive := false
	for _, p := range providers {
		if p.ID() == cur.SourceID {
			stillActive = true
			break
		}
	}
	if !stillActive {
		h.browseGate.cancelCurrent()
		h.deferredBrowse = providers[0].ID()
		// Only replace the shelf; a collection opened from search may still be active.
		cur.SourceID, cur.Section, cur.Busy, cur.Error = h.deferredBrowse, "", false, ""
		cur.Page = domain.BrowsePage{}
		h.ctrl.SetDiscover(cur)
		h.loadDeferredBrowse()
	}
}

// An empty Home shows only the welcome card. Remember the source for explicit
// Discover navigation, but don't run a browse hook for an invisible shelf.
func (h *pluginHost) loadDeferredBrowse() {
	if h.closed || h.deferredBrowse == "" {
		return
	}
	snap := h.ctrl.ViewSnapshot()
	if snap.Discover.SourceID != h.deferredBrowse || snap.Discover.Busy {
		return
	}
	homeShelf := snap.Section == domain.NavHome && !snap.Settings.Home.HideDiscover &&
		len(snap.LibraryAllTracks) > 0
	if snap.Section == domain.NavDiscover || homeShelf {
		id := h.deferredBrowse
		h.deferredBrowse = ""
		h.ctrl.Dispatch(domain.Action{Kind: domain.ActionSelectDiscoverSource, PluginID: id})
	}
}

func (h *pluginHost) loadBrowse(sourceID, cursor, section string, appendPage bool) {
	inst := h.mgr.Instance(sourceID)
	if inst == nil {
		return
	}
	h.deferredBrowse = ""
	gen, ctx, cancel := h.browseGate.next(context.Background(), 15*time.Second)
	prev := h.ctrl.ViewSnapshot().Discover
	loading := prev
	loading.SourceID, loading.Section, loading.Busy, loading.Error = sourceID, section, true, ""
	loading.Page = domain.BrowsePage{}
	if appendPage && prev.SourceID == sourceID && prev.Section == section {
		loading.Page = prev.Page.Clone()
	}
	h.ctrl.SetDiscover(loading)

	go func() {
		defer cancel()
		page, err := inst.Browse(ctx, cursor, section)
		h.win.Update(func() {
			if h.closed || !h.browseGate.isCurrent(gen) {
				return
			}
			// A detail page may have opened while the background shelf was loading.
			next := h.ctrl.ViewSnapshot().Discover
			next.SourceID, next.Section, next.Busy, next.Error = sourceID, page.Section, false, ""
			if next.Section == "" {
				next.Section = section
			}
			if err != nil {
				next.Page = loading.Page
				next.Error = err.Error()
			} else if appendPage {
				merged := loading.Page.Clone()
				merged.Tracks = append(merged.Tracks, page.Tracks...)
				merged.Collections = append(merged.Collections, page.Collections...)
				merged.NextCursor = page.NextCursor
				merged.HasMore = page.HasMore
				if len(page.Sections) > 0 {
					merged.Sections = page.Sections
				}
				next.Page = merged
			} else {
				next.Page = page
			}
			h.ctrl.SetDiscover(next)
		})
	}()
}

// Keep the requested identity even if the source resolves an alias on page one.
func collectionDetailMetadata(card, detail domain.CatalogCollection) domain.CatalogCollection {
	if detail.Title != "" {
		card.Title = detail.Title
	}
	if detail.Subtitle != "" {
		card.Subtitle = detail.Subtitle
	}
	if detail.Description != "" {
		card.Description = detail.Description
	}
	if detail.CoverURL != "" {
		card.CoverURL = detail.CoverURL
	}
	if detail.TrackCount > 0 {
		card.TrackCount = detail.TrackCount
	}
	return card
}

func sameCollection(a, b domain.CatalogCollection) bool {
	return a.SourceID == b.SourceID && a.ID == b.ID && a.Kind == b.Kind
}

func canLoadCollectionPage(cur domain.DiscoverState, col domain.CatalogCollection, number int) bool {
	p := cur.Collection
	return !cur.CollectionBusy && p != nil && p.HasMore && sameCollection(p.Collection, col) && number == p.Page+1
}

// Merge on the worker without modifying published slices. Legacy plugins can
// ignore the page argument, so stop when an entire batch repeats old keys.
func mergeCollectionPage(col domain.CatalogCollection, prev *domain.CollectionPage, page domain.CollectionPage) domain.CollectionPage {
	page.Collection = collectionDetailMetadata(col, page.Collection)
	if prev != nil {
		if len(page.Albums) == 0 {
			page.Albums = prev.Albums
		}
		if len(page.HotTracks) == 0 {
			page.HotTracks = prev.HotTracks
		}
		seen := make(map[domain.TrackKey]bool, len(prev.Tracks))
		for _, tr := range prev.Tracks {
			seen[tr.Key] = true
		}
		fresh := make([]domain.Track, 0, len(page.Tracks))
		for _, tr := range page.Tracks {
			if !seen[tr.Key] {
				fresh = append(fresh, tr)
			}
		}
		// Preserve intentional playlist repeats when a batch makes progress.
		if len(fresh) == 0 || col.Kind != domain.CatalogPlaylist {
			page.Tracks = fresh
		}
		if len(page.Tracks) == 0 {
			page.HasMore = false
		}
		page.Tracks = slices.Concat(prev.Tracks, page.Tracks)
	}
	if len(page.Tracks) == 0 || (page.Collection.TrackCount > 0 && len(page.Tracks) >= page.Collection.TrackCount) {
		page.HasMore = false
	}
	return page
}

func (h *pluginHost) loadCollection(col domain.CatalogCollection, number int, position domain.CollectionPosition) {
	cur := h.ctrl.ViewSnapshot().Discover
	var prev *domain.CollectionPage
	if number > 1 {
		if !canLoadCollectionPage(cur, col, number) {
			return
		}
		prev = cur.Collection
		col = prev.Collection
	} else if cur.Collection != nil && sameCollection(cur.Collection.Collection, col) {
		return // A track can link to the artist or album already being viewed.
	}
	inst := h.mgr.Instance(col.SourceID)
	if inst == nil {
		h.ctrl.SetNotice("对应音源插件未启用，无法打开合集详情")
		return
	}
	gen, ctx, cancel := h.colGate.next(context.Background(), 15*time.Second)
	if prev == nil {
		h.ctrl.BeginCollection(col, position)
	} else {
		cur.CollectionBusy = true
		cur.CollectionError = ""
		h.ctrl.SetDiscover(cur)
	}
	go func() {
		defer cancel()
		page, err := inst.GetCollection(ctx, col.Kind, col.ID, number)
		if err == nil {
			page = mergeCollectionPage(col, prev, page)
		}
		h.win.Update(func() {
			if h.closed || !h.colGate.isCurrent(gen) {
				return
			}
			next := h.ctrl.ViewSnapshot().Discover
			if !next.CollectionBusy {
				return
			}
			if prev == nil {
				if next.CollectionReq == nil || !sameCollection(*next.CollectionReq, col) {
					return
				}
			} else if next.Collection == nil || next.Collection.Page != prev.Page || !sameCollection(next.Collection.Collection, col) {
				return
			}
			next.CollectionBusy = false
			if err != nil {
				next.CollectionError = err.Error()
			} else {
				next.Collection = &page
				next.CollectionReq = nil
				next.CollectionError = ""
			}
			h.ctrl.SetDiscover(next)
		})
	}()
}

const (
	// searchOverallTimeout bounds one search generation across all sources.
	searchOverallTimeout = 12 * time.Second
	// searchProviderTimeout keeps one slow online source from holding back the whole page.
	searchProviderTimeout = 10 * time.Second
)

var errSearchProviderTimeout = errors.New("搜索超时")

// searchTask is one independently runnable local or plugin search job.
type searchTask struct {
	name string
	run  func(context.Context) ([]domain.Track, []domain.CatalogCollection, error)
}

// searchBatch is one incremental merge of all tasks that have returned so far.
type searchBatch struct {
	Busy        bool
	Tracks      []domain.Track
	Collections []domain.CatalogCollection
	Error       string
}

// runSearchTasks fans tasks out concurrently and publishes a merged snapshot as soon as each
// one returns, so fast sources render while slow ones are still running. Results are merged
// in task order to keep the list stable across incremental updates. publish is serialized
// and must not block; it is always called once more with Busy=false when the search settles.
func runSearchTasks(ctx context.Context, perTaskTimeout time.Duration, tasks []searchTask, publish func(searchBatch)) {
	if len(tasks) == 0 {
		publish(searchBatch{Busy: false})
		return
	}
	type outcome struct {
		tracks      []domain.Track
		collections []domain.CatalogCollection
		err         string
	}
	outcomes := make([]outcome, len(tasks))
	var (
		mu     sync.Mutex
		closed bool
	)
	snapshot := func(busy bool) searchBatch {
		batch := searchBatch{Busy: busy}
		var errs []string
		for idx := range outcomes {
			batch.Tracks = append(batch.Tracks, outcomes[idx].tracks...)
			batch.Collections = append(batch.Collections, outcomes[idx].collections...)
			if outcomes[idx].err != "" {
				errs = append(errs, tasks[idx].name+"："+outcomes[idx].err)
			}
		}
		batch.Error = strings.Join(errs, "；")
		return batch
	}

	var wg sync.WaitGroup
	for idx := range tasks {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			task := tasks[idx]
			taskCtx, cancel := context.WithTimeout(ctx, perTaskTimeout)
			defer cancel()
			tracks, collections, err := task.run(taskCtx)
			if ctx.Err() != nil {
				return
			}
			msg := ""
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) || errors.Is(taskCtx.Err(), context.DeadlineExceeded) {
					msg = errSearchProviderTimeout.Error()
				} else {
					msg = err.Error()
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if closed {
				return
			}
			outcomes[idx] = outcome{tracks: tracks, collections: collections, err: msg}
			publish(snapshot(true))
		}(idx)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		// A straggler ignoring cancellation must not hold the settled page hostage.
	}
	mu.Lock()
	closed = true
	batch := snapshot(false)
	publish(batch)
	mu.Unlock()
}

func (h *pluginHost) runSearch(rawQuery, sourceID string, kind domain.CatalogKind) {
	q := strings.TrimSpace(rawQuery)
	if !kind.Valid() {
		kind = domain.CatalogTrack
	}
	if q == "" {
		h.searchGate.cancelCurrent()
		h.ctrl.SetSearch(domain.SearchState{SourceID: sourceID, Kind: kind, Page: 1})
		return
	}
	gen, ctx, cancel := h.searchGate.next(context.Background(), searchOverallTimeout)
	h.ctrl.SetSearch(domain.SearchState{
		Query:    q,
		SourceID: sourceID,
		Kind:     kind,
		Page:     1,
		Busy:     true,
	})
	providers := h.mgr.SearchProviders()
	tasks := make([]searchTask, 0, len(providers)+1)
	if (sourceID == "" || sourceID == source.LocalSourceID) && kind == domain.CatalogTrack {
		tasks = append(tasks, searchTask{
			name: "本地曲库",
			run: func(ctx context.Context) ([]domain.Track, []domain.CatalogCollection, error) {
				hits, err := h.st.SearchLibraryTracks(ctx, q, 50)
				return hits, nil, err
			},
		})
	}
	if sourceID != source.LocalSourceID {
		for _, p := range providers {
			if sourceID != "" && p.ID() != sourceID {
				continue
			}
			p := p
			tasks = append(tasks, searchTask{
				name: p.Name(),
				run: func(ctx context.Context) ([]domain.Track, []domain.CatalogCollection, error) {
					page, err := p.Search(ctx, q, kind, 1)
					if err != nil {
						return nil, nil, err
					}
					return page.Tracks, page.Collections, nil
				},
			})
		}
	}
	go func() {
		defer cancel()
		runSearchTasks(ctx, searchProviderTimeout, tasks, func(batch searchBatch) {
			if h.closed || !h.searchGate.isCurrent(gen) {
				return
			}
			h.win.Update(func() {
				if h.closed || !h.searchGate.isCurrent(gen) {
					return
				}
				h.ctrl.SetSearch(domain.SearchState{
					Query:       q,
					SourceID:    sourceID,
					Kind:        kind,
					Page:        1,
					Busy:        batch.Busy,
					Error:       batch.Error,
					Tracks:      batch.Tracks,
					Collections: batch.Collections,
				})
			})
		})
	}()
}

func openSafeExternalURL(raw string, onErr func(string)) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		onErr("已拒绝打开不支持的外部链接")
		return
	}
	go func() {
		if err := mygo.Shell.OpenExternal(u.String()); err != nil {
			onErr("无法打开浏览器链接：" + err.Error())
		}
	}()
}
