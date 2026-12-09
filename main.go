package main

import (
	"context"
	_ "embed"
	"log"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/store"
	"musicforev/internal/ui"
)

//go:embed resources/icon.png
var appIconPNG []byte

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
		tray        *mygo.Tray
		offThemeSub func()
		quitting    atomic.Bool
	)

	mygo.App.SetName(domain.AppName)

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		quitting.Store(true)
	})

	mygo.App.OnQuit(func() {
		if offThemeSub != nil {
			offThemeSub()
		}
		if tray != nil {
			tray.Destroy()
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
		cancel()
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

		mygo.App.SetWindowStateStore(st)
		mygo.Theme.SetSource(toMyGoThemeSource(settings.ThemeMode))

		ctrl = app.New(app.Options{
			Settings:        settings,
			InitialWarnings: warnings,
			Storage:         paths.StorageInfo(),
			SystemDark:      mygo.Theme.IsDark(),
			Repo:            st,
		})
		shell := ui.NewShell(ctrl.Snapshot, ctrl.Dispatch)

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

		ctrl.SetHooks(
			func(fn func()) {
				win.Update(fn)
			},
			func(mode domain.ThemeMode) {
				mygo.Theme.SetSource(toMyGoThemeSource(mode))
			},
		)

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
