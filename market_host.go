package main

import (
	"context"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/market"
	"musicforev/internal/store"
)

// marketHost orchestrates manual marketplace index syncing, offline snapshot loading,
// subscription CRUD, and verified temporary ZIP staging off the UI main thread.
type marketHost struct {
	win     *mygo.Window
	st      *store.Store
	ctrl    *app.Controller
	plgHost *pluginHost
	svc     *market.Service

	refreshGate   genGate
	downloadGate  genGate
	communityGate genGate
	closed        bool
}

func newMarketHost(win *mygo.Window, st *store.Store, ctrl *app.Controller, plgHost *pluginHost, paths store.Paths, demoFS fs.FS) *marketHost {
	svc := market.NewService(market.Options{
		Store:       st,
		CacheDir:    paths.MarketCacheDir,
		PluginsDir:  paths.PluginsDir,
		DemoFilesFS: demoFS,
	})
	return &marketHost{
		win:     win,
		st:      st,
		ctrl:    ctrl,
		plgHost: plgHost,
		svc:     svc,
	}
}

// Start cleans stale temp ZIPs and loads previously cached snapshots offline (zero startup network traffic).
func (h *marketHost) Start() {
	go func() {
		h.svc.CleanupTempDir()
		h.loadCachedAsync()
	}()
}

// ReloadCached re-aggregates cached index snapshots against the latest installed plugin list without hitting the network.
func (h *marketHost) ReloadCached() {
	if h == nil || h.closed {
		return
	}
	go h.loadCachedAsync()
}

// HandleAction dispatches user intents for marketplace subscription sources, refresh, and installation.
func (h *marketHost) HandleAction(action domain.Action) {
	if h == nil || h.closed {
		return
	}
	switch action.Kind {
	case domain.ActionAddMarketSource:
		h.addSource(action.StringValue, action.SecondaryText)
	case domain.ActionAddDemoMarketSource:
		h.addDemoSource()
	case domain.ActionToggleMarketSource:
		h.toggleSource(action.StringValue, action.BoolValue)
	case domain.ActionMoveMarketSource:
		h.moveSource(action.StringValue, action.Index)
	case domain.ActionRemoveMarketSource:
		h.removeSource(action.StringValue)
	case domain.ActionRefreshMarket:
		h.refresh(action.StringValue)
	case domain.ActionInstallMarketPlugin:
		h.prepareInstall(action.PluginID)
	case domain.ActionRefreshCommunityPlugins:
		h.refreshCommunity(action.StringValue)
	case domain.ActionInstallGitHubPlugin:
		h.prepareGitHubInstall(action.StringValue)
	}
}

// Close cancels pending refreshes/downloads and deletes any staged preview archive.
func (h *marketHost) Close() {
	if h == nil || h.closed {
		return
	}
	h.closed = true
	h.refreshGate.cancelCurrent()
	h.downloadGate.cancelCurrent()
	h.communityGate.cancelCurrent()
	cleanupPreviewTemp(h.ctrl.SetImportPreview(nil))
	if h.svc != nil {
		h.svc.Close()
		h.svc.CleanupTempDir()
	}
}

func (h *marketHost) loadCachedAsync() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	installed := h.plgHost.mgr.List()
	sources, entries, origins, err := h.svc.LoadCached(ctx, installed)
	cancel()
	h.win.Update(func() {
		if h.closed {
			return
		}
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		h.ctrl.SetMarketCatalog(sources, entries, origins, false, errMsg)
	})
}

func (h *marketHost) addSource(rawURL, customName string) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		h.ctrl.SetNotice("请输入以 https:// 开头的市场订阅源 URL")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		src, err := h.svc.AddSource(ctx, u, customName)
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			if err != nil {
				h.ctrl.SetNotice(err.Error())
				return
			}
			h.ctrl.SetNotice(fmt.Sprintf("已添加订阅源“%s”，正在拉取索引…", src.Name))
			h.refresh(src.ID)
		})
	}()
}

func (h *marketHost) addDemoSource() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, added, err := h.svc.AddBuiltinDemoSource(ctx)
		installed := h.plgHost.mgr.List()
		var (
			sources []domain.MarketSource
			entries []domain.MarketEntry
			origins map[string]domain.PluginOrigin
		)
		if err == nil {
			sources, entries, origins, err = h.svc.LoadCached(ctx, installed)
		}
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			if err != nil {
				h.ctrl.SetNotice("载入本地示例源失败：" + err.Error())
				return
			}
			h.ctrl.SetMarketCatalog(sources, entries, origins, false, "")
			h.ctrl.SetPluginsTab(domain.PluginsTabMarket)
			if added {
				h.ctrl.SetNotice("已载入离线本地示例源（Mock Catalog，未发起任何网络请求）")
			} else {
				h.ctrl.SetNotice("本地示例源已启用")
			}
		})
	}()
}

func (h *marketHost) toggleSource(sourceID string, enabled bool) {
	if sourceID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		sources, err := h.st.ListMarketSources(ctx)
		if err == nil {
			for _, s := range sources {
				if s.ID == sourceID {
					s.Enabled = enabled
					err = h.st.UpsertMarketSource(ctx, s)
					break
				}
			}
		}
		cancel()
		if err != nil {
			h.postNotice("更新订阅源状态失败：" + err.Error())
			return
		}
		h.loadCachedAsync()
	}()
}

func (h *marketHost) moveSource(sourceID string, delta int) {
	if sourceID == "" || delta == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		sources, err := h.st.ListMarketSources(ctx)
		if err == nil {
			ids := make([]string, len(sources))
			for i, s := range sources {
				ids[i] = s.ID
			}
			idx := slices.Index(ids, sourceID)
			target := idx + delta
			if idx >= 0 && target >= 0 && target < len(ids) {
				ids[idx], ids[target] = ids[target], ids[idx]
				err = h.st.ReorderMarketSources(ctx, ids)
			}
		}
		cancel()
		if err != nil {
			h.postNotice("调整订阅源顺序失败：" + err.Error())
			return
		}
		h.loadCachedAsync()
	}()
}

func (h *marketHost) removeSource(sourceID string) {
	if sourceID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := h.st.DeleteMarketSource(ctx, sourceID)
		cancel()
		if err != nil {
			h.postNotice("删除订阅源失败：" + err.Error())
			return
		}
		h.svc.RemoveSourceCache(sourceID)
		h.loadCachedAsync()
		h.postNotice("已移除订阅源（已安装的插件与个人曲库数据不受影响）")
	}()
}

func (h *marketHost) refresh(targetSourceID string) {
	gen, ctx, cancel := h.refreshGate.next(context.Background(), 45*time.Second)
	h.ctrl.SetMarketBusy(true, "")
	go func() {
		defer cancel()
		installed := h.plgHost.mgr.List()
		sources, entries, origins, err := h.svc.Refresh(ctx, targetSourceID, installed)
		h.win.Update(func() {
			if h.closed || !h.refreshGate.isCurrent(gen) {
				return
			}
			errMsg := ""
			if err != nil {
				errMsg = err.Error()
			}
			h.ctrl.SetMarketCatalog(sources, entries, origins, false, errMsg)
			if err == nil {
				updates := 0
				for _, e := range entries {
					if e.UpdateAvailable {
						updates++
					}
				}
				if updates > 0 {
					h.ctrl.SetNotice(fmt.Sprintf("市场索引已同步，共 %d 个插件（%d 个可更新）", len(entries), updates))
				}
			}
		})
	}()
}

func (h *marketHost) prepareInstall(pluginID string) {
	entries := h.ctrl.Snapshot().Market.Entries
	var target *domain.MarketEntry
	for i := range entries {
		if entries[i].ID == pluginID {
			cp := entries[i].Clone()
			target = &cp
			break
		}
	}
	if target == nil {
		h.ctrl.SetNotice("未在当前市场索引中找到该插件，请先刷新订阅源")
		return
	}
	gen, ctx, cancel := h.downloadGate.next(context.Background(), 70*time.Second)
	h.ctrl.SetMarketDownloading(target.ID)
	go func() {
		defer cancel()
		preview, err := h.svc.PrepareInstall(ctx, *target)
		h.win.Update(func() {
			if h.closed || !h.downloadGate.isCurrent(gen) {
				cleanupPreviewTemp(&preview)
				return
			}
			h.ctrl.SetMarketDownloading("")
			if err != nil {
				h.ctrl.SetNotice("获取插件包失败：" + err.Error())
				return
			}
			cleanupPreviewTemp(h.ctrl.SetImportPreview(&preview))
		})
	}()
}

func (h *marketHost) refreshCommunity(query string) {
	q := strings.TrimSpace(query)
	gen, ctx, cancel := h.communityGate.next(context.Background(), 20*time.Second)
	h.ctrl.SetCommunityCatalog(q, nil, true, "", false)
	go func() {
		defer cancel()
		repos, err := h.svc.SearchCommunityRepos(ctx, q)
		h.win.Update(func() {
			if h.closed || !h.communityGate.isCurrent(gen) {
				return
			}
			errMsg := ""
			if err != nil {
				errMsg = err.Error()
			}
			h.ctrl.SetCommunityCatalog(q, repos, false, errMsg, true)
		})
	}()
}

func (h *marketHost) prepareGitHubInstall(rawRef string) {
	trimmed := strings.TrimSpace(rawRef)
	if trimmed == "" {
		h.ctrl.SetNotice("请输入 GitHub 仓库地址（owner/repo）、仓库 URL 或协议链接")
		return
	}
	parsed, perr := market.ParseGitHubRepoRef(trimmed)
	if perr != nil {
		h.ctrl.SetNotice(perr.Error())
		return
	}
	gen, ctx, cancel := h.downloadGate.next(context.Background(), 70*time.Second)
	h.ctrl.SetCommunityInstalling(parsed.FullName())
	h.ctrl.SetNotice(fmt.Sprintf("正在从 GitHub 下载并校验 %s…", parsed.FullName()))
	go func() {
		defer cancel()
		preview, err := h.svc.PrepareGitHubInstall(ctx, trimmed)
		h.win.Update(func() {
			if h.closed || !h.downloadGate.isCurrent(gen) {
				cleanupPreviewTemp(&preview)
				return
			}
			h.ctrl.SetCommunityInstalling("")
			if err != nil {
				h.ctrl.SetNotice(err.Error())
				return
			}
			h.ctrl.SetNotice("")
			cleanupPreviewTemp(h.ctrl.SetImportPreview(&preview))
		})
	}()
}

func (h *marketHost) postNotice(msg string) {
	h.win.Update(func() {
		if !h.closed {
			h.ctrl.SetNotice(msg)
		}
	})
}
