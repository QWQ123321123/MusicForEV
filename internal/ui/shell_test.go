package ui

import (
	"image"
	"image/color"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

type stubWallpaperMedia struct {
	bitmaps map[string]*mygoui.Bitmap
}

func (m stubWallpaperMedia) Active(id string) WallpaperMedia {
	if bmp := m.bitmaps[id]; bmp != nil {
		return WallpaperMedia{Kind: domain.WallpaperKindImage, Image: bmp}
	}
	return WallpaperMedia{}
}

func (m stubWallpaperMedia) Thumb(id string) mygoui.ImageSource {
	return m.bitmaps[id]
}

func solidBitmap(c color.RGBA) *mygoui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetRGBA(x, y, c)
		}
	}
	return mygoui.NewBitmap(img)
}

func newTestShellWithMedia(initial domain.Snapshot, media WallpaperMediaProvider, onExtra func(domain.Action)) (*domain.Snapshot, *Shell, *mygoui.Tester) {
	state := initial
	shell := NewShell(
		func() domain.Snapshot {
			return state
		},
		func(action domain.Action) {
			switch action.Kind {
			case domain.ActionNavigate:
				state.Section = action.Section
				state.NowPlayingOpen = false
			case domain.ActionSetThemeMode:
				state.Settings.ThemeMode = action.ThemeMode
			case domain.ActionSetCloseAction:
				state.Settings.CloseAction = action.CloseAction
			case domain.ActionSetFluidInMain:
				state.Settings.FluidInMainWindow = action.BoolValue
			case domain.ActionSetReducedMotion:
				state.Settings.ReducedMotion = action.BoolValue
			case domain.ActionSelectWallpaper:
				if action.WallpaperSlot == domain.WallpaperSlotDark {
					state.Settings.Wallpaper.DarkID = action.StringValue
				} else {
					state.Settings.Wallpaper.LightID = action.StringValue
				}
			case domain.ActionApplyWallpaperBoth:
				state.Settings.Wallpaper.LightID = action.StringValue
				state.Settings.Wallpaper.DarkID = action.StringValue
			case domain.ActionSetWallpaperFit:
				state.Settings.Wallpaper.Fit = action.WallpaperFit
			case domain.ActionSetWallpaperAnchor:
				state.Settings.Wallpaper.AnchorX = action.FloatX
				state.Settings.Wallpaper.AnchorY = action.FloatY
			case domain.ActionSetWallpaperScrim:
				state.Settings.Wallpaper.ScrimOpacity = action.FloatValue
			case domain.ActionSetWallpaperBlur:
				state.Settings.Wallpaper.Blur = action.FloatValue
			case domain.ActionSetWallpaperOverlay:
				state.Settings.Wallpaper.ApplyToNowPlaying = action.BoolValue
			case domain.ActionSetNowPlayingOpen:
				state.NowPlayingOpen = action.BoolValue
			case domain.ActionToggleNowPlaying:
				state.NowPlayingOpen = !state.NowPlayingOpen
			case domain.ActionDismissNotice:
				state.StatusNotice = ""
			}
			if onExtra != nil {
				onExtra(action)
			}
		},
		media,
	)
	return &state, shell, mygoui.NewTester(shell.View, 1120, 1280)
}

func newTestShell(initial domain.Snapshot) (*domain.Snapshot, *Shell, *mygoui.Tester) {
	return newTestShellWithMedia(initial, nil, nil)
}

func settleTransitions(tt *mygoui.Tester) {
	for range 20 {
		tt.Advance(50 * time.Millisecond)
		if !tt.FramePending() {
			return
		}
	}
}

func TestShellNavigationDirectionAndSettingsControls(t *testing.T) {
	state, shell, tt := newTestShell(domain.Snapshot{
		Section:      domain.NavLibrary,
		Settings:     domain.DefaultSettings(),
		StatusNotice: "测试回退提示",
		Storage: domain.StorageInfo{
			Portable: true,
			DataDir:  `D:\MusicForEV\data`,
			CacheDir: `D:\MusicForEV\data\cache`,
		},
	})

	if !tt.HasText("全部曲库") || !tt.HasText("测试回退提示") || !tt.HasText("便携模式") {
		t.Fatalf("missing expected initial text: %q", tt.Texts())
	}

	if err := tt.Click("关闭提示"); err != nil {
		t.Fatalf("dismiss notice click failed: %v", err)
	}
	settleTransitions(tt)
	if state.StatusNotice != "" || tt.HasText("测试回退提示") {
		t.Fatalf("notice should disappear after exit transition: state=%q texts=%q", state.StatusNotice, tt.Texts())
	}

	// Move downward in sidebar order.
	if err := tt.Click("智能歌单"); err != nil {
		t.Fatalf("navigate smart playlists failed: %v", err)
	}
	if state.Section != domain.NavSmartPlaylists || shell.navDir != 1 {
		t.Fatalf("expected forward transition to smart playlists, got section=%q dir=%v", state.Section, shell.navDir)
	}
	// Interrupt mid-transition by jumping upward.
	tt.Advance(60 * time.Millisecond)
	if err := tt.Click("发现"); err != nil {
		t.Fatalf("interrupt navigation upward failed: %v", err)
	}
	if state.Section != domain.NavDiscover || shell.navDir != -1 {
		t.Fatalf("expected reverse transition to discover, got section=%q dir=%v", state.Section, shell.navDir)
	}
	settleTransitions(tt)
	if !tt.HasText("DISCOVER") {
		t.Fatalf("expected discover content after settle, texts=%q", tt.Texts())
	}

	if err := tt.Click("外观与设置"); err != nil {
		t.Fatalf("navigate settings failed: %v", err)
	}
	settleTransitions(tt)
	if !tt.HasText(`D:\MusicForEV\data`) {
		t.Fatalf("expected storage path rendered in settings, texts=%q", tt.Texts())
	}

	if err := tt.Click("墨韵深色"); err != nil {
		t.Fatalf("select dark mode failed: %v", err)
	}
	if err := tt.Click("直接退出"); err != nil {
		t.Fatalf("select quit close action failed: %v", err)
	}
	if err := tt.Click("标准动效"); err != nil {
		t.Fatalf("toggle reduced motion failed: %v", err)
	}
	settleTransitions(tt)
	if state.Settings.ThemeMode != domain.ThemeModeDark || state.Settings.CloseAction != domain.CloseActionQuit || !state.Settings.ReducedMotion {
		t.Fatalf("unexpected updated settings: %+v", state.Settings)
	}
	if tt.FramePending() {
		t.Fatal("expected shell animations to stop scheduling frames once settled")
	}
}

func TestShellNowPlayingOverlayTransitionsInterruptAndShortcuts(t *testing.T) {
	state, _, tt := newTestShell(domain.Snapshot{
		Section:  domain.NavDiscover,
		Settings: domain.DefaultSettings(),
	})

	// Open overlay by clicking the bottom track area and step partway through spring entry.
	if err := tt.Click("展开正在播放"); err != nil {
		t.Fatalf("open now playing failed: %v", err)
	}
	tt.Advance(50 * time.Millisecond)
	if !state.NowPlayingOpen || !tt.HasText("NOW PLAYING · vinyl") {
		t.Fatalf("expected now playing overlay visible, state=%+v", state)
	}
	settleTransitions(tt)
	if tt.FramePending() {
		t.Fatal("expected idle overlay not to request continuous frames")
	}

	// Dismiss via close button, interrupt mid-exit, and re-open cleanly.
	if err := tt.Click("收起正在播放"); err != nil {
		t.Fatalf("close now playing failed: %v", err)
	}
	tt.Advance(60 * time.Millisecond)
	if state.NowPlayingOpen {
		t.Fatal("expected state.NowPlayingOpen to become false immediately on click")
	}
	if err := tt.Click("打开播放页"); err != nil {
		t.Fatalf("re-open mid-exit failed: %v", err)
	}
	tt.Advance(40 * time.Millisecond)
	if !state.NowPlayingOpen || !tt.HasText("NOW PLAYING · vinyl") {
		t.Fatal("expected overlay to recover cleanly when re-opened mid-exit")
	}
	settleTransitions(tt)

	// Dismiss via Escape shortcut and ensure exit completes without idle redraws.
	tt.Key(0, mygoui.KeyEscape)
	settleTransitions(tt)
	if state.NowPlayingOpen || tt.HasText("NOW PLAYING · vinyl") {
		t.Fatalf("expected Escape to dismiss overlay cleanly, state=%+v", state)
	}

	// Re-open and dismiss via top-center grabber pill.
	if err := tt.Click("打开播放页"); err != nil {
		t.Fatalf("re-open for grabber failed: %v", err)
	}
	settleTransitions(tt)
	if err := tt.Click("下拉收起正在播放"); err != nil {
		t.Fatalf("grabber dismiss failed: %v", err)
	}
	settleTransitions(tt)
	if state.NowPlayingOpen {
		t.Fatal("expected top-center grabber pill to dismiss overlay")
	}

	// Ctrl+, jumps straight to settings.
	tt.Key(mygoui.Ctrl, mygoui.KeyComma)
	settleTransitions(tt)
	if state.Section != domain.NavSettings {
		t.Fatalf("expected Ctrl+, to navigate to settings, got %q", state.Section)
	}
}

func TestShellWallpaperControlsAndSlotSwitching(t *testing.T) {
	media := stubWallpaperMedia{
		bitmaps: map[string]*mygoui.Bitmap{
			"day.png":   solidBitmap(color.RGBA{R: 230, G: 222, B: 205, A: 255}),
			"night.png": solidBitmap(color.RGBA{R: 32, G: 38, B: 46, A: 255}),
		},
	}
	var lastPick domain.WallpaperSlot
	var lastDelete string
	const longName = "f1fadece10bbb17d2ae188bb3716836e"
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavSettings,
		Settings: domain.DefaultSettings(),
		Wallpapers: []domain.WallpaperItem{
			{ID: "day.png", Name: "晨雾", Kind: domain.WallpaperKindImage, Ext: "png"},
			{ID: "night.png", Name: "夜雨", Kind: domain.WallpaperKindImage, Ext: "png"},
			{ID: "loop.mp4", Name: longName, Kind: domain.WallpaperKindVideo, Ext: "mp4"},
		},
	}, media, func(a domain.Action) {
		switch a.Kind {
		case domain.ActionPickWallpaper:
			lastPick = a.WallpaperSlot
		case domain.ActionDeleteWallpaper:
			lastDelete = a.StringValue
		}
	})

	if err := tt.Click("使用壁纸 晨雾"); err != nil {
		t.Fatalf("select light wallpaper: %v", err)
	}
	settleTransitions(tt)
	if state.Settings.Wallpaper.LightID != "day.png" {
		t.Fatalf("expected LightID=day.png, got %q", state.Settings.Wallpaper.LightID)
	}

	// Switch editor slot to dark wallpaper while theme remains light; expect helper hint and independent binding.
	if err := tt.Click("深色壁纸"); err != nil {
		t.Fatalf("switch to dark slot: %v", err)
	}
	if err := tt.Click("使用壁纸 夜雨"); err != nil {
		t.Fatalf("select dark wallpaper: %v", err)
	}
	if state.Settings.Wallpaper.DarkID != "night.png" || state.Settings.Wallpaper.LightID != "day.png" {
		t.Fatalf("unexpected slot bindings: %+v", state.Settings.Wallpaper)
	}

	if err := tt.Click("选择并导入"); err != nil {
		t.Fatalf("pick wallpaper click: %v", err)
	}
	if lastPick != domain.WallpaperSlotDark {
		t.Fatalf("expected pick dispatched for dark slot, got %q", lastPick)
	}

	if err := tt.Click("完整适应"); err != nil {
		t.Fatalf("select contain fit: %v", err)
	}
	if err := tt.Click("焦点 上中"); err != nil {
		t.Fatalf("select top-center anchor: %v", err)
	}
	if err := tt.Click("仅主界面"); err != nil {
		t.Fatalf("toggle wallpaper overlay sync: %v", err)
	}
	state.Settings.Wallpaper.Blur = 12
	// Switch to dark theme to exercise crossfade between day.png and night.png with blur overscan active.
	if err := tt.Click("墨韵深色"); err != nil {
		t.Fatalf("switch to dark theme: %v", err)
	}
	tt.Advance(80 * time.Millisecond)
	settleTransitions(tt)
	if state.Settings.Wallpaper.Fit != domain.WallpaperFitContain || state.Settings.Wallpaper.AnchorY != 0 || !state.Settings.Wallpaper.ApplyToNowPlaying {
		t.Fatalf("unexpected wallpaper controls state: %+v", state.Settings.Wallpaper)
	}

	// Open now playing overlay while synced wallpaper is active and blurred.
	if err := tt.Click("打开播放页"); err != nil {
		t.Fatalf("open now playing with wallpaper: %v", err)
	}
	settleTransitions(tt)
	tt.Key(0, mygoui.KeyEscape)
	settleTransitions(tt)

	// Verify switching back to light mode auto-syncs the wallpaper edit slot back to light.
	if err := tt.Click("和纸浅色"); err != nil {
		t.Fatalf("switch back to light theme: %v", err)
	}
	settleTransitions(tt)
	if shell.editSlot != domain.WallpaperSlotLight {
		t.Fatalf("expected editSlot auto-synced to light, got %q", shell.editSlot)
	}

	if err := tt.Click("将该壁纸同时用于浅色和深色"); err != nil {
		t.Fatalf("apply wallpaper to both slots: %v", err)
	}
	if state.Settings.Wallpaper.LightID != "day.png" || state.Settings.Wallpaper.DarkID != "day.png" {
		t.Fatalf("expected both slots bound to day.png, got %+v", state.Settings.Wallpaper)
	}

	if err := tt.Click("清除当前槽位壁纸"); err != nil {
		t.Fatalf("clear light wallpaper slot: %v", err)
	}
	if state.Settings.Wallpaper.LightID != "" {
		t.Fatalf("expected light slot cleared, got %q", state.Settings.Wallpaper.LightID)
	}

	// Ensure a long unspaced hex filename still keeps the delete button clickable inside the card.
	if err := tt.Click("删除壁纸 " + longName); err != nil {
		t.Fatalf("delete long-name wallpaper click: %v", err)
	}
	if lastDelete != "loop.mp4" {
		t.Fatalf("expected delete loop.mp4, got %q", lastDelete)
	}
}

func TestShellWallpaperBackdropActuallyRenders(t *testing.T) {
	blue := solidBitmap(color.RGBA{R: 0, G: 80, B: 255, A: 255})
	media := stubWallpaperMedia{bitmaps: map[string]*mygoui.Bitmap{"blue.png": blue}}
	for _, blur := range []float64{0, 12} {
		s := domain.DefaultSettings()
		s.ThemeMode = domain.ThemeModeLight
		s.Wallpaper.Blur = blur
		state, _, tt := newTestShellWithMedia(domain.Snapshot{
			Section:    domain.NavLibrary,
			Settings:   s,
			Wallpapers: []domain.WallpaperItem{{ID: "blue.png", Name: "blue", Kind: domain.WallpaperKindImage}},
		}, media, nil)
		// Start without a wallpaper, then dynamically apply one to exercise crossfade entry.
		state.Settings.Wallpaper.LightID = "blue.png"
		tt.Frame()
		settleTransitions(tt)
		img := tt.Image()
		mainBlank := img.RGBAAt(950, 600)
		sidebarPx := img.RGBAAt(100, 600)
		cardPx := img.RGBAAt(500, 220)
		cornerPx := img.RGBAAt(1110, 10)
		t.Logf("blur=%.0f sidebar=%+v mainBlank=%+v card=%+v corner=%+v", blur, sidebarPx, mainBlank, cardPx, cornerPx)
		if int(mainBlank.B)-int(mainBlank.R) < 80 {
			t.Fatalf("blur=%.0f mainBlank pixel %+v shows wallpaper is too faint", blur, mainBlank)
		}
		if int(cardPx.B)-int(cardPx.R) < 20 {
			t.Fatalf("blur=%.0f card pixel %+v shows frosted card lost wallpaper tint", blur, cardPx)
		}
		if int(cornerPx.B)-int(cornerPx.R) < 80 {
			t.Fatalf("blur=%.0f corner pixel %+v shows wallpaper is NOT filling edges", blur, cornerPx)
		}
	}

	// Dark theme with very low scrim (11%) over a pure white wallpaper must keep frosted cards dark and legible.
	white := solidBitmap(color.RGBA{R: 255, G: 255, B: 255, A: 255})
	s := domain.DefaultSettings()
	s.ThemeMode = domain.ThemeModeDark
	s.Wallpaper.DarkID = "white.png"
	s.Wallpaper.ScrimOpacity = 0.11
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:    domain.NavLibrary,
		Settings:   s,
		Wallpapers: []domain.WallpaperItem{{ID: "white.png", Name: "white", Kind: domain.WallpaperKindImage}},
	}, stubWallpaperMedia{bitmaps: map[string]*mygoui.Bitmap{"white.png": white}}, nil)
	settleTransitions(tt)
	darkCard := tt.Image().RGBAAt(500, 220)
	t.Logf("dark card over white wallpaper (11%% scrim) = %+v", darkCard)
	if darkCard.R > 90 || darkCard.G > 90 || darkCard.B > 90 {
		t.Fatalf("dark frosted card washed out over white wallpaper: %+v", darkCard)
	}
}
