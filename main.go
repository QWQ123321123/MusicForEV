package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/app"
	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/player"
	"musicforev/internal/store"
	"musicforev/internal/ui"
)

//go:embed resources/icon.png
var appIconPNG []byte

//go:embed plugins-example/mock-catalog/plugin.json plugins-example/mock-catalog/index.js
var embeddedMockCatalog embed.FS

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
	return store.ResolvePaths(store.PathOptions{
		UserDataDir:    userData,
		SystemCacheDir: sysCache,
		ExecutablePath: exePath,
	})
}

func main() {
	var (
		st          *store.Store
		ctrl        *app.Controller
		wpHost      *wallpaperHost
		audHost     *audioHost
		plgHost     *pluginHost
		mktHost     *marketHost
		libHost     *libraryHost
		tray        *mygo.Tray
		offThemeSub func()
		quitting    atomic.Bool
	)

	mygo.App.SetName(domain.AppName)

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		quitting.Store(true)
		if libHost != nil {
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
		if tray != nil {
			tray.Destroy()
		}
		if audHost != nil {
			audHost.Close()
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
		wallpapers, wpErr := st.ListWallpapers(initCtx, paths)
		if wpErr != nil {
			log.Printf("list wallpapers: %v", wpErr)
		}
		libraryTracks, libErr := st.ListLibraryTracks(initCtx)
		if libErr != nil {
			log.Printf("list library tracks: %v", libErr)
		}
		session, sessErr := st.LoadPlaybackSession(initCtx)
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
			LibraryTracks:   libraryTracks,
			Playback:        initialPlayback,
			Cache:           cacheMgr.Stats(),
			SystemDark:      mygo.Theme.IsDark(),
			Repo:            st,
		})
		mediaProvider := lazyMediaProvider{
			wallpaper: func() *wallpaperHost { return wpHost },
			audio:     func() *audioHost { return audHost },
		}
		shell := ui.NewShell(ctrl.Snapshot, ctrl.Dispatch, mediaProvider)

		win := mygo.NewWindow(mygo.WindowOptions{
			Title:         domain.AppName,
			Width:         1160,
			Height:        760,
			MinWidth:      860,
			MinHeight:     560,
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHidden,
			Vibrancy:      mygo.VibrancyMica,
			Content:       mygoui.View(shell.View),
		})
		wpHost = newWallpaperHost(win, st, ctrl, paths)
		audHost = newAudioHost(win, st, ctrl, paths, settings, cacheMgr)
		plgHost = newPluginHost(win, st, ctrl, audHost, cacheMgr, paths, settings)
		demoFS, demoErr := fs.Sub(embeddedMockCatalog, "plugins-example/mock-catalog")
		if demoErr != nil {
			log.Printf("load embedded demo catalog fs: %v", demoErr)
		}
		mktHost = newMarketHost(win, st, ctrl, plgHost, paths, demoFS)
		libHost = newLibraryHost(win, st, ctrl, audHost)
		plgHost.onPluginsChanged = func() {
			mktHost.ReloadCached()
			libHost.RefreshAll()
		}
		audHost.onTrackChanged = func(tr *domain.Track) {
			plgHost.LoadLyrics(tr, false)
		}
		audHost.onPlaybackSnapshot = libHost.OnPlaybackSnapshot
		audHost.onPlaybackContext = libHost.SetPlaybackContext
		audHost.onLibraryScanned = libHost.RefreshAll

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
			OnPluginAction: func(action domain.Action) {
				plgHost.HandleAction(action)
			},
			OnMarketAction: func(action domain.Action) {
				mktHost.HandleAction(action)
			},
			OnLibraryAction: func(action domain.Action) {
				libHost.HandleAction(action)
			},
		})
		wpHost.Sync()
		audHost.RestoreInitialState(libraryTracks, sessionTracks, session)
		plgHost.Start()
		mktHost.Start()
		libHost.Start()

		win.OnHide(func() {
			wpHost.SetWindowHidden(true)
		})
		win.OnShow(func() {
			wpHost.SetWindowHidden(false)
		})

		offThemeSub = mygo.Theme.OnUpdated(func() {
			dark := mygo.Theme.IsDark()
			win.Update(func() {
				ctrl.SetSystemDark(dark)
			})
		})

		win.OnClose(func(e *mygo.CloseEvent) {
			if !quitting.Load() && ctrl.CloseShouldHide() {
				e.PreventDefault()
				win.Hide()
			}
		})

		showWindow := func() {
			win.Restore()
			win.Show()
			win.Focus()
		}

		trayMenu := mygo.NewMenu([]*mygo.MenuItem{
			{
				Label: "显示 MusicForEV",
				Click: func(*mygo.MenuItem, *mygo.Window) { showWindow() },
			},
			mygo.Separator(),
			{
				Label: "和纸浅色",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						ctrl.Dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeLight})
					})
				},
			},
			{
				Label: "墨韵深色",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					win.Update(func() {
						ctrl.Dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeDark})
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
				Label: "退出 MusicForEV",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					quitting.Store(true)
					mygo.App.Quit()
				},
			},
		})

		tray, err = mygo.NewTray(mygo.TrayOptions{
			ID:      domain.AppIdentifier + ".tray",
			Icon:    appIconPNG,
			ToolTip: domain.AppName,
			Menu:    trayMenu,
		})
		if err != nil {
			log.Printf("create tray: %v", err)
		} else {
			tray.OnClick(showWindow)
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

type lazyMediaProvider struct {
	wallpaper func() *wallpaperHost
	audio     func() *audioHost
}

func (p lazyMediaProvider) Active(id string) ui.WallpaperMedia {
	if h := p.wallpaper(); h != nil {
		return h.Active(id)
	}
	return ui.WallpaperMedia{}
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

var _ ui.WallpaperMediaProvider = lazyMediaProvider{}
