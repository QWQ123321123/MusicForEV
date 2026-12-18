package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/app"
	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/player"
	"musicforev/internal/store"
	"musicforev/internal/theme"
	"musicforev/internal/ui"
)

//go:generate go run ./icon/tray.go
//go:embed icon/tray.png
var trayIconPNG []byte

//go:embed plugins-example/mock-catalog plugins-example/subsonic plugins-example/internet-archive
var embeddedExamplePlugins embed.FS

func toMyGoThemeSource(mode domain.ThemeMode) mygo.ThemeSource {
	switch mode {
	case domain.ThemeModeDark:
		return mygo.ThemeDark
	case domain.ThemeModeLight:
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

func resolveAppPaths() (store.Paths, error) {
	userData, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return store.Paths{}, err
	}
	sysCache, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		return store.Paths{}, err
	}
	exePath, _ := mygo.App.Path(mygo.PathExe)
	downloadRoot, dlErr := mygo.App.Path(mygo.PathMusic)
	if dlErr != nil || strings.TrimSpace(downloadRoot) == "" {
		downloadRoot, _ = mygo.App.Path(mygo.PathDownloads)
	}
	defaultDownloadDir := ""
	if strings.TrimSpace(downloadRoot) != "" {
		defaultDownloadDir = filepath.Join(downloadRoot, domain.AppName)
	}
	return store.ResolvePaths(store.PathOptions{
		UserDataDir:        userData,
		SystemCacheDir:     sysCache,
		ExecutablePath:     exePath,
		DefaultDownloadDir: defaultDownloadDir,
	})
}

func main() {
	var (
		st          *store.Store
		ctrl        *app.Controller
		wpHost      *wallpaperHost
		audHost     *audioHost
		plgHost     *pluginHost
		dlHost      *downloadHost
		mktHost     *marketHost
		libHost     *libraryHost
		thmHost     *themeHost
		ovHost      *overlayHost
		miniHost    *miniPlayerHost
		updHost     *updateHost
		tray        *mygo.Tray
		offThemeSub func()
		offOpenURL  func()
		offActivate func()
		quitting    atomic.Bool
		memory      idleReclaimer
	)

	mygo.App.SetName(domain.AppName)

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		quitting.Store(true)
		memory.cancel()
		if libHost != nil {
			libHost.stopPeriodicJobs()
			libHost.FlushStats()
		}
		if audHost != nil {
			audHost.SaveSession()
		}
	})

	mygo.App.OnQuit(func() {
		if offThemeSub != nil {
			offThemeSub()
		}
		if offActivate != nil {
			offActivate()
		}
		if offOpenURL != nil {
			offOpenURL()
		}
		mygo.GlobalShortcut.UnregisterAll()
		if updHost != nil {
			updHost.Close()
		}
		if miniHost != nil {
			miniHost.Close()
		}
		if ovHost != nil {
			ovHost.Close()
		}
		if thmHost != nil {
			thmHost.Close()
		}
		if tray != nil {
			tray.Destroy()
		}
		if audHost != nil {
			audHost.Close()
		}
		if dlHost != nil {
			dlHost.Close()
		}
		if libHost != nil {
			libHost.Close()
		}
		if mktHost != nil {
			mktHost.Close()
		}
		if plgHost != nil {
			plgHost.Close()
		}
		if wpHost != nil {
			wpHost.Close()
		}
		if ctrl != nil {
			ctrl.Close()
		}
		if st != nil {
			if err := st.Close(); err != nil {
				log.Printf("close store: %v", err)
			}
		}
	})

	mygo.App.WhenReady(func() {
		paths, err := resolveAppPaths()
		if err != nil {
			log.Fatalf("resolve paths: %v", err)
		}
		if err := paths.EnsureDirs(); err != nil {
			log.Fatalf("ensure directories: %v", err)
		}

		initCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		st, err = store.Open(initCtx, paths.DBPath)
		if err != nil {
			cancel()
			log.Fatalf("open database: %v", err)
		}
		settings, warnings, err := st.LoadSettings(initCtx)
		if err != nil {
			log.Printf("load settings fallback: %v", err)
			settings = domain.DefaultSettings()
			warnings = append(warnings, "读取设置失败，已临时使用默认配置")
		}
		paths = paths.WithCacheDir(settings.CacheDir)
		if err := paths.EnsureDirs(); err != nil {
			log.Printf("ensure custom cache dir: %v", err)
			paths = paths.WithCacheDir("")
			warnings = append(warnings, "自定义缓存目录不可用，已回退默认缓存路径")
		}
		paths = paths.WithDownloadDir(settings.DownloadDir)
		if err := paths.EnsureDirs(); err != nil {
			log.Printf("ensure custom download dir: %v", err)
			paths = paths.WithDownloadDir("")
			settings.DownloadDir = ""
			warnings = append(warnings, "自定义下载目录不可用，已回退默认下载路径")
			if fallbackErr := paths.EnsureDirs(); fallbackErr != nil {
				log.Printf("ensure default download dir: %v", fallbackErr)
			}
		}
		wallpapers, wpErr := st.ListWallpapers(initCtx, paths)
		if wpErr != nil {
			log.Printf("list wallpapers: %v", wpErr)
		}
		session, recovered, sessErr := st.LoadRecoverableSession(initCtx)
		if recovered {
			warnings = append(warnings, "上次未正常退出，已尝试恢复最近的播放队列和进度，不会自动播放")
		}
		if sessErr != nil {
			log.Printf("load playback session: %v", sessErr)
			session = domain.DefaultPlaybackSession()
		}
		sessionTracks, sessTrackErr := st.GetTracksByKeys(initCtx, session.QueueKeys)
		if sessTrackErr != nil {
			log.Printf("load playback session tracks: %v", sessTrackErr)
		}
		cancel()

		cacheMgr, cacheErr := cache.NewManager(paths.AudioCacheDir, settings.CacheMaxBytes)
		if cacheErr != nil {
			log.Fatalf("init audio cache: %v", cacheErr)
		}

		mygo.App.SetWindowStateStore(st)
		mygo.Theme.SetSource(toMyGoThemeSource(settings.ThemeMode))

		initialPlayback := domain.PlaybackSnapshot{
			Status:           domain.PlaybackStopped,
			QueueIndex:       -1,
			RepeatMode:       domain.RepeatOff,
			Volume:           session.Volume,
			Muted:            session.Muted,
			Speed:            settings.PlaybackSpeed,
			PreservesPitch:   settings.PreservesPitch,
			CrossfadeEnabled: settings.CrossfadeEnabled,
			CrossfadeSec:     settings.CrossfadeSec,
			AACSupported:     player.AACSupported(),
		}

		ctrl = app.New(app.Options{
			Settings:        settings,
			InitialWarnings: warnings,
			Storage:         paths.StorageInfo(),
			Wallpapers:      wallpapers,
			LibraryLoading:  true,
			Playback:        initialPlayback,
			Cache:           cacheMgr.Stats(),
			SystemDark:      mygo.Theme.IsDark(),
			Repo:            st,
		})
		mediaProvider := lazyMediaProvider{
			wallpaper: func() *wallpaperHost { return wpHost },
			audio:     func() *audioHost { return audHost },
			themes:    func() *themeHost { return thmHost },
		}
		shell := ui.NewShell(ctrl.ViewSnapshot, ctrl.Dispatch, mediaProvider)

		win := &mainWindow{shell: shell, Window: mygo.NewWindow(mygo.WindowOptions{
			Title:         domain.AppName,
			Width:         1160,
			Height:        760,
			MinWidth:      860,
			MinHeight:     560,
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHidden,
			Vibrancy:      mygo.VibrancyMica,
			Content:       mygoui.View(shell.View),
		})}
		wpHost = newWallpaperHost(win, st, ctrl, paths)
		win.OnResize(wpHost.viewportChanged)
		win.OnMove(wpHost.viewportChanged)
		audHost = newAudioHost(win, st, ctrl, paths, settings, cacheMgr)
		plgHost = newPluginHost(win, st, ctrl, audHost, cacheMgr, paths, settings)
		audHost.remoteCoverFetcher = plgHost.mgr.FetchCover
		audHost.coverProviders = plgHost.mgr.SearchProviders
		dlHost = newDownloadHost(win, st, ctrl, audHost.registry, paths)
		audHost.SetDownloadResolver(dlHost.LocalFile)
		loadCtx, loadCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := dlHost.Load(loadCtx); err != nil {
			log.Printf("load downloads: %v", err)
		}
		loadCancel()
		demoFS, demoErr := fs.Sub(embeddedExamplePlugins, "plugins-example")
		if demoErr != nil {
			log.Printf("load embedded demo catalog fs: %v", demoErr)
		}
		mktHost = newMarketHost(win, st, ctrl, plgHost, paths, demoFS)
		libHost = newLibraryHost(win, st, ctrl, audHost)
		thmHost = newThemeHost(win, ctrl, paths)
		ovHost = newOverlayHost(win, ctrl, mediaProvider, &quitting)
		miniHost = &miniPlayerHost{mainWin: win, ctrl: ctrl, media: mediaProvider, quitting: &quitting}
		updHost = newUpdateHost(win, ctrl)
		updHost.beforeInstall = st.BackupBeforeUpdate
		thmHost.onThemesReloaded = func() {
			miniHost.Invalidate()
			ovHost.Invalidate()
		}
		libHost.onCatalogReady = plgHost.loadDeferredBrowse
		plgHost.onPluginsChanged = func(initial bool) {
			libHost.batchGate.cancelCurrent()
			ctrl.SetCoverProgress("")
			dlHost.mgr.ResumePending()
			if initial {
				// Only aggregate the market once, with the installed sources already known.
				mktHost.Start()
			} else {
				mktHost.ReloadCached()
				libHost.RefreshAll()
			}
			if initial && len(plgHost.mgr.SearchProviders()) == 0 {
				return
			}
			audHost.clearCoverMisses()
			snap := ctrl.ViewSnapshot()
			if initial {
				// If SQLite won the startup race, retry artwork with the new providers.
				libHost.requestStartupCovers(snap)
			}
			if pb := snap.Playback; pb.Current != nil && pb.Current.CoverRef == "" {
				audHost.ensureLocalCover(*pb.Current)
			}
		}
		audHost.onTrackChanged = func(tr *domain.Track) {
			plgHost.LoadLyrics(tr, false)
		}
		audHost.onPlaybackSnapshot = libHost.OnPlaybackSnapshot
		audHost.onPlaybackContext = libHost.SetPlaybackContext
		audHost.onLibraryScanned = func() { libHost.batchGate.cancelCurrent(); ctrl.SetCoverProgress(""); libHost.RefreshAll() }
		memory = newIdleReclaimer(win.Window.Update, ctrl.ViewSnapshot)
		audHost.onWindowPlayback = func(pb domain.PlaybackSnapshot) {
			if !quitting.Load() {
				memory.onPlayback(pb.Status)
			}
			ovHost.Playback(pb)
			miniHost.Playback(pb)
		}
		audHost.onPlaybackCoverReady = miniHost.Invalidate

		ctrl.SetHooks(app.Hooks{
			PostUpdate: func(fn func()) {
				win.Update(fn)
			},
			OnThemeModeChanged: func(mode domain.ThemeMode) {
				mygo.Theme.SetSource(toMyGoThemeSource(mode))
			},
			OnPickWallpaper: func(slot domain.WallpaperSlot) {
				wpHost.Pick(slot)
			},
			OnDeleteWallpaper: func(id string) {
				wpHost.Delete(id)
			},
			OnAppearanceSync: func() {
				wpHost.Sync()
			},
			OnAddLocalFolder: func() {
				audHost.PickLocalFolder()
			},
			OnRescanLocal: func() {
				audHost.RescanLocal()
			},
			OnRemoveLocalFolder: func(string) {
				audHost.RescanLocal()
			},
			OnPlaybackAction: func(action domain.Action) {
				audHost.HandlePlaybackAction(action)
			},
			OnPickCacheDir: func() {
				audHost.PickCacheDir()
			},
			OnResetCacheDir: func() {
				audHost.ResetCacheDir()
			},
			OnCacheMaxBytes: func(maxBytes int64) {
				audHost.SetCacheMaxBytes(maxBytes)
			},
			OnClearAudioCache: func() {
				audHost.ClearAudioCache()
			},
			OnDownloadAction: func(action domain.Action) {
				dlHost.HandleAction(action)
			},
			OnPluginAction: func(action domain.Action) {
				plgHost.HandleAction(action)
			},
			OnMarketAction: func(action domain.Action) {
				mktHost.HandleAction(action)
			},
			OnLibraryAction: func(action domain.Action) {
				libHost.HandleAction(action)
			},
			OnSectionShown: func(section domain.NavSection) {
				if section == domain.NavHome {
					plgHost.loadDeferredBrowse()
				}
				plgHost.colGate.cancelCurrent()
				// The next committed viewport replaces the old page and sidebar pins.
				audHost.resetViewport()
			},
			OnFullscreenChanged: func(full bool) {
				win.SetFullScreen(full)
			},
			OnOverlaySync: func() {
				miniHost.Sync()
				ovHost.Sync()
			},
			OnLyricOffsetChanged: func(key domain.TrackKey, offsetMS int64) {
				audHost.SaveLyricOffsetAsync(key, offsetMS)
			},
			OnReloadThemes: func() {
				thmHost.Reload()
			},
			OnOpenThemesDir: func() {
				thmHost.OpenDir()
			},
			OnAutoUpdateChecks: updHost.SetAutoChecks,
			OnCheckUpdate: func() {
				updHost.Check()
			},
			OnInstallUpdate: func() {
				updHost.Install()
			},
			OnRelaunchUpdate: func() {
				updHost.Relaunch()
			},
		})
		wpHost.Sync()
		thmHost.Start()
		audHost.RestoreInitialState(sessionTracks, session)
		audHost.StartDeviceWatch()
		plgHost.Start()
		libHost.Start()
		if len(settings.LocalFolders) > 0 {
			audHost.RescanLocal()
		}
		updHost.SetAutoChecks(!settings.DisableAutoUpdateChecks)
		ovHost.Sync()
		miniHost.Sync()

		// Register system-wide global shortcuts for desktop floating lyrics toggle and click-through unlock.
		if err := mygo.GlobalShortcut.Register("CmdOrCtrl+Alt+L", func() {
			win.Update(func() {
				ctrl.Dispatch(domain.Action{Kind: domain.ActionToggleLyricOverlay})
			})
		}); err != nil {
			log.Printf("register global shortcut CmdOrCtrl+Alt+L: %v", err)
		}
		if err := mygo.GlobalShortcut.Register("CmdOrCtrl+Alt+Shift+L", func() {
			win.Update(func() {
				ctrl.Dispatch(domain.Action{Kind: domain.ActionToggleLyricOverlayLocked})
			})
		}); err != nil {
			log.Printf("register global shortcut CmdOrCtrl+Alt+Shift+L: %v", err)
		}

		// A minimized window may still be visible to the OS. Restoring it
		// while it is in the tray must not resume background media either.
		setBackground := func(hidden bool) {
			audHost.setCoverCacheHidden(hidden)
			wpHost.SetWindowHidden(hidden)
		}
		win.OnHide(func() {
			setBackground(true)
			memory.onHide(func() bool {
				if quitting.Load() || win.IsVisible() {
					return false
				}
				shell.ReleaseHiddenCatalog()
				return true
			})
		})
		win.OnMinimize(func() { setBackground(true) })
		win.OnShow(func() {
			memory.tray.cancel()
			setBackground(win.IsMinimized())
		})
		win.OnRestore(func() { setBackground(!win.IsVisible()) })

		offThemeSub = mygo.Theme.OnUpdated(func() {
			dark := mygo.Theme.IsDark()
			win.Update(func() {
				ctrl.SetSystemDark(dark)
			})
		})

		win.OnClose(func(e *mygo.CloseEvent) {
			if quitting.Load() {
				return
			}
			e.PreventDefault()
			if ctrl.CloseShouldHide() {
				win.Hide()
			} else {
				// Hidden secondary windows must not keep a headless app alive.
				mygo.App.Quit()
			}
		})

		showWindow := func() {
			win.Restore()
			win.Show()
			win.Focus()
		}

		// Activate synchronously while MyGo holds the launcher's foreground grant.
		// Forwarded URLs are delivered separately to OnOpenURL.
		offActivate = mygo.App.OnSecondInstance(func([]string, string) {
			if !quitting.Load() {
				showWindow()
			}
		})

		handleDeepLink := func(rawURL string) {
			trimmed := strings.TrimSpace(rawURL)
			lower := strings.ToLower(trimmed)
			if !strings.HasPrefix(lower, "musicforev://") && !strings.HasPrefix(lower, "mygo-music://") {
				return
			}
			win.Update(func() {
				showWindow()
				ctrl.Dispatch(domain.Action{Kind: domain.ActionInstallGitHubPlugin, StringValue: trimmed})
			})
		}
		offOpenURL = mygo.App.OnOpenURL(handleDeepLink)
		for _, arg := range os.Args[1:] {
			lower := strings.ToLower(strings.TrimSpace(arg))
			if strings.HasPrefix(lower, "musicforev://") || strings.HasPrefix(lower, "mygo-music://") {
				handleDeepLink(arg)
				break
			}
		}

		trayMenu := mygo.NewMenu([]*mygo.MenuItem{
			{
				Label: "显示 MusicForEV",
				Click: func(*mygo.MenuItem, *mygo.Window) { showWindow() },
			},
			mygo.Separator(),
			{
				Label: "显示 / 关闭常驻切歌小窗",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						mode := domain.MiniPlayerPinned
						if ctrl.OverlaySnapshot().Settings.MiniPlayerMode == mode {
							mode = domain.MiniPlayerOff
						}
						ctrl.Dispatch(domain.Action{Kind: domain.ActionSetMiniPlayerMode, StringValue: string(mode)})
					})
				},
			},
			{
				Label: "显示 / 隐藏悬浮歌词 (Ctrl+Alt+L)",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						ctrl.Dispatch(domain.Action{Kind: domain.ActionToggleLyricOverlay})
					})
				},
			},
			{
				Label: "锁定 / 解锁悬浮歌词穿透 (Ctrl+Alt+Shift+L)",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						ctrl.Dispatch(domain.Action{Kind: domain.ActionToggleLyricOverlayLocked})
					})
				},
			},
			mygo.Separator(),
			{
				Label: "和纸浅色",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						ctrl.Dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.DefaultThemeID})
					})
				},
			},
			{
				Label: "墨韵深色",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						ctrl.Dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.DefaultDarkThemeID})
					})
				},
			},
			{
				Label: "暖调黑胶",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						ctrl.Dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.WarmVinylThemeID})
					})
				},
			},
			{
				Label: "跟随系统",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						ctrl.Dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeSystem})
					})
				},
			},
			mygo.Separator(),
			{
				Label: "检查更新…",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						showWindow()
						shell.OpenUpdateSettings()
						ctrl.Dispatch(domain.Action{Kind: domain.ActionCheckUpdate})
					})
				},
			},
			mygo.Separator(),
			{
				Label: "退出 MusicForEV",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					quitting.Store(true)
					mygo.App.Quit()
				},
			},
		})

		tray, err = mygo.NewTray(mygo.TrayOptions{
			ID:      domain.AppIdentifier + ".tray",
			Icon:    trayIconPNG,
			ToolTip: domain.AppName,
			Menu:    trayMenu,
		})
		if err != nil {
			log.Printf("create tray: %v", err)
		} else {
			tray.OnClick(showWindow)
		}
	})

	// Queue window setup before accepting launches, but only let the lock
	// owner enter Run and open the database and audio device.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

type lazyMediaProvider struct {
	wallpaper func() *wallpaperHost
	audio     func() *audioHost
	themes    func() *themeHost
}

func (p lazyMediaProvider) Active(id string) ui.WallpaperMedia {
	if h := p.wallpaper(); h != nil {
		return h.Active(id)
	}
	return ui.WallpaperMedia{}
}

func (p lazyMediaProvider) WallpaperViewport(items []domain.WallpaperItem) {
	if h := p.wallpaper(); h != nil {
		h.setThumbViewport(items)
	}
}

func (p lazyMediaProvider) Thumb(id string) mygoui.ImageSource {
	if h := p.wallpaper(); h != nil {
		return h.Thumb(id)
	}
	return nil
}

func (p lazyMediaProvider) Cover(ref string) mygoui.ImageSource {
	if h := p.audio(); h != nil {
		return h.Cover(ref)
	}
	return nil
}

func (p lazyMediaProvider) ResolveTheme(themeID string, mode domain.ThemeMode, systemDark bool) theme.Tokens {
	if h := p.themes(); h != nil {
		return h.ResolveTheme(themeID, mode, systemDark)
	}
	return theme.Resolve(themeID, mode, systemDark)
}

var (
	_ ui.WallpaperMediaProvider = lazyMediaProvider{}
	_ ui.ThemeResolver          = lazyMediaProvider{}
)

// mainWindow publishes completed host mutations to the mounted native view.
// Invalidate alone schedules paint; it doesn't re-read controller snapshots.
type mainWindow struct {
	*mygo.Window
	shell *ui.Shell
}

func (w *mainWindow) Update(fn func()) { w.Window.Update(func() { fn(); w.shell.Refresh() }) }
func (w *mainWindow) Invalidate()      { w.Window.Update(w.shell.Refresh) }
