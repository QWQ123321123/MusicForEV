package ui

import (
	"image"
	"image/color"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/lyrics"
	"musicforev/internal/source"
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

func (m stubWallpaperMedia) Cover(ref string) mygoui.ImageSource {
	return m.bitmaps[ref]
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

// isCoverRed matches the solid crimson artwork bitmap used by cover tests.
func isCoverRed(c color.RGBA) bool {
	return c.R > 170 && c.G < 130 && c.B < 120
}

// countPixelsIn counts matching pixels inside a rectangle of the frame.
func countPixelsIn(img *image.RGBA, x, y, w, h int, match func(color.RGBA) bool) int {
	bounds := img.Bounds()
	count := 0
	for py := y; py < y+h; py++ {
		for px := x; px < x+w; px++ {
			if px < bounds.Min.X || px >= bounds.Max.X || py < bounds.Min.Y || py >= bounds.Max.Y {
				continue
			}
			if match(img.RGBAAt(px, py)) {
				count++
			}
		}
	}
	return count
}

type snapshotTester struct {
	*mygoui.Tester
	publish func()
	refresh func()
}

func (t *snapshotTester) Frame()                  { t.publish(); t.Tester.Frame() }
func (t *snapshotTester) Advance(d time.Duration) { t.publish(); t.Tester.Advance(d) }
func newTestShellWithMedia(initial domain.Snapshot, media WallpaperMediaProvider, onExtra func(domain.Action)) (*domain.Snapshot, *Shell, *snapshotTester) {
	state := initial
	var last domain.Snapshot
	shell := NewShell(
		func() domain.Snapshot {
			last = state
			return state
		},
		func(action domain.Action) {
			switch action.Kind {
			case domain.ActionSetSound:
				state.Settings.Sound = action.Sound
			case domain.ActionSetHomePreferences:
				state.Settings.Home = action.Home
			case domain.ActionNavigate:
				state.Section = action.Section
				state.NowPlayingOpen = false
			case domain.ActionSetThemeMode:
				state.Settings.ThemeMode = action.ThemeMode
				switch action.ThemeMode {
				case domain.ThemeModeLight, domain.ThemeModeSystem:
					state.Settings.ThemeID = domain.DefaultThemeID
				case domain.ThemeModeDark:
					state.Settings.ThemeID = domain.DefaultDarkThemeID
				}
			case domain.ActionSetThemeID:
				state.Settings.ThemeID = action.StringValue
				if action.StringValue == domain.WarmVinylThemeID || action.StringValue == domain.DefaultDarkThemeID {
					state.Settings.ThemeMode = domain.ThemeModeDark
				} else if action.StringValue == domain.DefaultThemeID {
					state.Settings.ThemeMode = domain.ThemeModeLight
				}
			case domain.ActionSetDynamicCoverColors:
				state.Settings.DynamicCoverColors = action.BoolValue
			case domain.ActionSetNowPlayingSkin:
				state.Settings.NowPlayingSkin = action.StringValue
			case domain.ActionToggleFullscreen:
				state.Fullscreen = !state.Fullscreen
			case domain.ActionSetFullscreen:
				state.Fullscreen = action.BoolValue
			case domain.ActionSetLyricOverlayVisible:
				state.Settings.LyricOverlayVisible = action.BoolValue
			case domain.ActionToggleLyricOverlay:
				state.Settings.LyricOverlayVisible = !state.Settings.LyricOverlayVisible
			case domain.ActionSetLyricOverlayLocked:
				state.Settings.LyricOverlayLocked = action.BoolValue
			case domain.ActionToggleLyricOverlayLocked:
				state.Settings.LyricOverlayLocked = !state.Settings.LyricOverlayLocked
			case domain.ActionSetLyricOverlaySingleLine:
				state.Settings.LyricOverlaySingleLine = action.BoolValue
			case domain.ActionSetLyricOverlayFontSize:
				state.Settings.LyricOverlayFontSize = action.Index
			case domain.ActionAdjustLyricOffset:
				state.LyricOffsetMS += action.Int64Value
			case domain.ActionResetLyricOffset:
				state.LyricOffsetMS = 0
			case domain.ActionSetCommandPaletteOpen:
				state.CommandPaletteOpen = action.BoolValue
			case domain.ActionToggleCommandPalette:
				state.CommandPaletteOpen = !state.CommandPaletteOpen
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
			case domain.ActionToggleQueueDrawer:
				state.QueueOpen = !state.QueueOpen
			case domain.ActionSetQueueDrawerOpen:
				state.QueueOpen = action.BoolValue
			case domain.ActionSetPlaybackSpeed:
				state.Settings.PlaybackSpeed = action.FloatValue
				state.Playback.Speed = action.FloatValue
			case domain.ActionTogglePreservesPitch:
				state.Settings.PreservesPitch = !state.Settings.PreservesPitch
				state.Playback.PreservesPitch = state.Settings.PreservesPitch
			case domain.ActionSetCrossfadeEnabled:
				state.Settings.CrossfadeEnabled = action.BoolValue
				state.Playback.CrossfadeEnabled = action.BoolValue
			case domain.ActionSetAutoPauseOnDeviceLost:
				state.Settings.AutoPauseOnDeviceLost = action.BoolValue
			case domain.ActionSetAutoUpdateChecks:
				state.Settings.DisableAutoUpdateChecks = !action.BoolValue
			case domain.ActionCheckUpdate:
				state.Update.Checked = true
				state.Update.Checking = true
			case domain.ActionInstallUpdate:
				state.Update.Downloading = true
			case domain.ActionRelaunchUpdate:
				state.Update.Installed = true
			case domain.ActionSetTrackGainDB:
				state.Playback.TrackGainDB = action.FloatValue
			case domain.ActionTogglePlayPause:
				if state.Playback.Status == domain.PlaybackPlaying {
					state.Playback.Status = domain.PlaybackPaused
				} else {
					state.Playback.Status = domain.PlaybackPlaying
				}
			case domain.ActionCycleRepeat:
				state.Playback.RepeatMode = state.Playback.RepeatMode.Next()
			case domain.ActionToggleShuffle:
				state.Playback.Shuffle = !state.Playback.Shuffle
			case domain.ActionToggleMute:
				state.Playback.Muted = !state.Playback.Muted
			case domain.ActionSetPluginsTab:
				state.Market.Tab = action.PluginsTab
			case domain.ActionSetMarketCapFilter:
				state.Market.CapFilter = action.PluginCap
			case domain.ActionSetMarketTagFilter:
				state.Market.TagFilter = action.StringValue
			case domain.ActionSetMarketQuery:
				state.Market.Query = action.StringValue
			case domain.ActionSelectMarketEntry:
				state.Market.SelectedKey = action.StringValue
			case domain.ActionDismissNotice:
				state.StatusNotice = ""
			}
			if onExtra != nil {
				onExtra(action)
			}
		},
		media,
	)
	return &state, shell, &snapshotTester{mygoui.NewTester(shell.View, 1120, 1280), func() {
		if !reflect.DeepEqual(last, state) {
			shell.Refresh()
		}
	}, shell.Refresh}
}

func newTestShell(initial domain.Snapshot) (*domain.Snapshot, *Shell, *snapshotTester) {
	return newTestShellWithMedia(initial, nil, nil)
}

func settleTransitions(tt *snapshotTester) {
	for range 20 {
		tt.Advance(50 * time.Millisecond)
		if !tt.FrameRequested() {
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

	if err := ensureDisplayFonts(); err != nil {
		t.Fatalf("register embedded display font failed: %v", err)
	}
	if !tt.HasText("歌曲") || !tt.HasText("Library") || !tt.HasText("测试回退提示") || !tt.HasText("便携模式") {
		t.Fatalf("missing expected initial text: %q", tt.Texts())
	}
	if tt.HasText("和纸浅色") || tt.HasText("标准模式") {
		t.Fatalf("sidebar footer should hide theme name and standard mode label: %q", tt.Texts())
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

	if err := tt.Click("设置"); err != nil {
		t.Fatalf("navigate settings failed: %v", err)
	}
	tt.Resize(1120, 2600)
	settleTransitions(tt)
	selectSettingsTab(t, tt, "数据管理")
	if !tt.HasText(`D:\MusicForEV\data`) {
		t.Fatalf("expected storage path rendered in settings, texts=%q", tt.Texts())
	}

	selectSettingsTab(t, tt, "外观")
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
	if tt.FrameRequested() {
		t.Fatal("expected shell animations to stop scheduling frames once settled")
	}
}

func TestShellThemePresetChipsSwitchBetweenWarmVinylAndInkDark(t *testing.T) {
	settings := domain.DefaultSettings()
	settings.ThemeID = domain.WarmVinylThemeID
	settings.ThemeMode = domain.ThemeModeDark
	state, _, tt := newTestShell(domain.Snapshot{
		Section:  domain.NavSettings,
		Settings: settings,
	})
	tt.Resize(1120, 2600)
	settleTransitions(tt)

	// 暖调黑胶 → 墨韵深色 must select the ink preset, not keep the same-variant
	// warm vinyl theme (the mode-only action used to dead-end here).
	if err := tt.Click("墨韵深色"); err != nil {
		t.Fatalf("click 墨韵深色: %v", err)
	}
	settleTransitions(tt)
	if state.Settings.ThemeID != domain.DefaultDarkThemeID || state.Settings.ThemeMode != domain.ThemeModeDark {
		t.Fatalf("warm vinyl → ink dark: got id=%q mode=%q", state.Settings.ThemeID, state.Settings.ThemeMode)
	}

	// And back: 墨韵深色 → 暖调黑胶.
	if err := tt.Click("暖调黑胶"); err != nil {
		t.Fatalf("click 暖调黑胶: %v", err)
	}
	settleTransitions(tt)
	if state.Settings.ThemeID != domain.WarmVinylThemeID || state.Settings.ThemeMode != domain.ThemeModeDark {
		t.Fatalf("ink dark → warm vinyl: got id=%q mode=%q", state.Settings.ThemeID, state.Settings.ThemeMode)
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
	if !state.NowPlayingOpen || !tt.HasText("Now Playing") {
		t.Fatalf("expected now playing overlay visible, state=%+v", state)
	}
	settleTransitions(tt)
	if tt.FrameRequested() {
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
	if !state.NowPlayingOpen || !tt.HasText("Now Playing") {
		t.Fatal("expected overlay to recover cleanly when re-opened mid-exit")
	}
	settleTransitions(tt)

	// Dismiss via Escape shortcut and ensure exit completes without idle redraws.
	tt.Key(0, mygoui.KeyEscape)
	settleTransitions(tt)
	if state.NowPlayingOpen || tt.HasText("Now Playing") {
		t.Fatalf("expected Escape to dismiss overlay cleanly, state=%+v", state)
	}

	// Re-open and dismiss via top-center collapse chevron button.
	if err := tt.Click("打开播放页"); err != nil {
		t.Fatalf("re-open for collapse chevron failed: %v", err)
	}
	settleTransitions(tt)
	if err := tt.Click("收起正在播放"); err != nil {
		t.Fatalf("collapse chevron dismiss failed: %v", err)
	}
	settleTransitions(tt)
	if state.NowPlayingOpen {
		t.Fatal("expected top-center collapse chevron to dismiss overlay")
	}

	// Ctrl+, jumps straight to settings.
	tt.Key(mygoui.Ctrl, mygoui.KeyComma)
	settleTransitions(tt)
	if state.Section != domain.NavSettings {
		t.Fatalf("expected Ctrl+, to navigate to settings, got %q", state.Section)
	}
}

func TestShellNowPlayingHasSingleCollapseControl(t *testing.T) {
	_, _, tt := newTestShell(domain.Snapshot{
		Section:  domain.NavDiscover,
		Settings: domain.DefaultSettings(),
	})
	if err := tt.Click("展开正在播放"); err != nil {
		t.Fatalf("open now playing failed: %v", err)
	}
	settleTransitions(tt)

	collapseButtons := 0
	for _, a := range tt.AccessAll() {
		if a.Role != mygoui.RoleButton {
			continue
		}
		switch a.Name {
		case "收起正在播放":
			collapseButtons++
		case "下拉收起正在播放":
			t.Fatalf("duplicate collapse control still present: %q", a.Name)
		}
	}
	if collapseButtons != 1 {
		t.Fatalf("expected exactly one collapse button, got %d", collapseButtons)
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

	tt.Resize(1120, 1800)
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
		t.Fatalf("arm delete long-name wallpaper click: %v", err)
	}
	if err := tt.Click("再次点击确认删除壁纸 " + longName); err != nil {
		t.Fatalf("confirm delete long-name wallpaper click: %v", err)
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
		Section:    domain.NavFavorites,
		Settings:   s,
		Wallpapers: []domain.WallpaperItem{{ID: "white.png", Name: "white", Kind: domain.WallpaperKindImage}},
	}, stubWallpaperMedia{bitmaps: map[string]*mygoui.Bitmap{"white.png": white}}, nil)
	settleTransitions(tt)
	favRect, ok := tt.Find("还没有红心曲目。点击任意本地或在线曲目旁的 ♡ 即可自动收藏并加入曲库，不会因插件更新或卸载丢失。")
	if !ok {
		t.Fatalf("expected favorites empty card text: %q", tt.Texts())
	}
	darkCard := tt.Image().RGBAAt(int(favRect.X+20), int(favRect.Y+favRect.H+14))
	t.Logf("dark card rect=%+v sample=%+v", favRect, darkCard)
	t.Logf("dark card over white wallpaper (11%% scrim) = %+v", darkCard)
	if darkCard.R > 90 || darkCard.G > 90 || darkCard.B > 90 {
		t.Fatalf("dark frosted card washed out over white wallpaper: %+v", darkCard)
	}
}

func TestShellLibraryQueueAndPlaybackControls(t *testing.T) {
	t1 := domain.Track{Key: "local:1", SourceID: "local", ItemID: "1", Title: "青空", Artist: "Haru", Album: "Morning", DurationMS: 185000, CoverRef: "c1.png", Available: true}
	t2 := domain.Track{Key: "local:2", SourceID: "local", ItemID: "2", Title: "夜风", Artist: "Sora", Album: "Quiet", DurationMS: 210000, Available: true}
	settings := domain.DefaultSettings()
	settings.LocalFolders = []string{`D:\MusicLibrary`}
	settings.CacheDir = `D:\CustomCache`

	var actions []domain.Action
	media := stubWallpaperMedia{bitmaps: map[string]*mygoui.Bitmap{"c1.png": solidBitmap(color.RGBA{R: 120, G: 150, B: 170, A: 255})}}
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      settings,
		LibraryTracks: []domain.Track{t1, t2},
		Playback: domain.PlaybackSnapshot{
			Status:         domain.PlaybackPaused,
			Current:        &t1,
			Queue:          []domain.Track{t1, t2},
			QueueIndex:     0,
			PositionMS:     45000,
			DurationMS:     185000,
			BufferedRatio:  0.8,
			Volume:         0.8,
			RepeatMode:     domain.RepeatOff,
			Speed:          1.0,
			PreservesPitch: true,
			AACSupported:   true,
		},
		Cache: domain.CacheStats{UsedBytes: 12 * 1024 * 1024, MaxBytes: settings.CacheMaxBytes, EntryCount: 3},
	}, media, func(a domain.Action) {
		actions = append(actions, a)
	})

	if tt.HasText("和纸浅色") || tt.HasText("便携模式") || tt.HasText("标准模式") {
		t.Fatalf("standard mode sidebar footer must stay blank: %q", tt.Texts())
	}
	if !tt.HasText("MusicLibrary") || !tt.HasText("青空") || !tt.HasText("夜风") {
		t.Fatalf("expected folder chip and library tracks rendered: %q", tt.Texts())
	}

	// Row click selects and plays the track; verify light-mode selected row keeps a soft bright highlight (not dark opaque Accent).
	if err := tt.Click("夜风"); err != nil {
		t.Fatalf("library row click failed: %v", err)
	}
	settleTransitions(tt)
	if rowRect, ok := tt.Find("夜风"); ok {
		px := tt.Image().RGBAAt(int(rowRect.X+rowRect.W/2), int(rowRect.Y+2))
		if px.R < 190 || px.G < 190 || px.B < 190 {
			t.Fatalf("selected library row background in light theme is too dark: %+v", px)
		}
	}
	if err := tt.Click("下一首播放 夜风"); err != nil {
		t.Fatalf("play next click failed: %v", err)
	}
	if err := tt.Click("更多操作 夜风"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("加入队列"); err != nil {
		t.Fatalf("enqueue click failed: %v", err)
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatalf("play toggle click failed: %v", err)
	}
	if err := tt.Click("循环模式"); err != nil {
		t.Fatalf("repeat cycle click failed: %v", err)
	}
	if err := tt.Click("随机播放"); err != nil {
		t.Fatalf("shuffle toggle click failed: %v", err)
	}

	// Open queue drawer, then open Now Playing above it; first Esc closes Now Playing, second Esc closes queue.
	if err := tt.Click("切换播放队列"); err != nil {
		t.Fatalf("open queue drawer failed: %v", err)
	}
	settleTransitions(tt)
	if !state.QueueOpen || !tt.HasText("播放队列") {
		t.Fatalf("expected queue drawer visible, state=%+v", state)
	}
	if err := tt.Click("从队列移除 夜风"); err != nil {
		t.Fatalf("arm remove queue item failed: %v", err)
	}
	if err := tt.Click("再次点击确认从队列移除 夜风"); err != nil {
		t.Fatalf("confirm remove queue item failed: %v", err)
	}

	if err := tt.Click("打开播放页"); err != nil {
		t.Fatalf("open now playing failed: %v", err)
	}
	settleTransitions(tt)
	if err := tt.Click("音效与复读"); err != nil {
		t.Fatalf("switch to tuning tab failed: %v", err)
	}
	settleTransitions(tt)
	if err := tt.Click("1.5×"); err != nil {
		t.Fatalf("select speed 1.5x failed: %v", err)
	}
	if err := tt.Click("不变调"); err != nil {
		t.Fatalf("toggle preserves pitch failed: %v", err)
	}
	if err := tt.Click("设 A"); err != nil {
		t.Fatalf("set loop A failed: %v", err)
	}
	if err := tt.Click("+"); err != nil {
		t.Fatalf("increment track gain failed: %v", err)
	}
	if state.Settings.PlaybackSpeed != 1.5 || state.Settings.PreservesPitch || state.Playback.TrackGainDB != 0.5 {
		t.Fatalf("unexpected now playing tuning state: speed=%v pitch=%v gain=%v", state.Settings.PlaybackSpeed, state.Settings.PreservesPitch, state.Playback.TrackGainDB)
	}

	tt.Key(0, mygoui.KeyEscape)
	settleTransitions(tt)
	if state.NowPlayingOpen || !state.QueueOpen {
		t.Fatalf("first Escape should close NowPlaying only: np=%v queue=%v", state.NowPlayingOpen, state.QueueOpen)
	}
	tt.Key(0, mygoui.KeyEscape)
	settleTransitions(tt)
	if state.QueueOpen {
		t.Fatal("second Escape should close queue drawer")
	}

	// Verify playback & cache card controls inside settings.
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("navigate settings failed: %v", err)
	}
	tt.Resize(1120, 2600)
	settleTransitions(tt)
	selectSettingsTab(t, tt, "播放")
	if !tt.HasText("播放选项") || !tt.HasText("AAC-LC") {
		t.Fatalf("expected playback & cache card and AAC status in settings, texts=%q", tt.Texts())
	}
	if err := tt.Click("已关闭"); err != nil {
		t.Fatalf("toggle crossfade failed: %v", err)
	}
	selectSettingsTab(t, tt, "下载与缓存")
	if err := tt.Click("清空在线音频缓存"); err != nil {
		t.Fatalf("clear cache arm click failed: %v", err)
	}
	if err := tt.Click("确认清空？"); err != nil {
		t.Fatalf("clear cache confirm click failed: %v", err)
	}
	if !state.Settings.CrossfadeEnabled {
		t.Fatal("expected crossfade enabled after toggle")
	}

	seen := map[domain.ActionKind]bool{}
	for _, a := range actions {
		seen[a.Kind] = true
	}
	for _, want := range []domain.ActionKind{
		domain.ActionPlayLibraryIndex,
		domain.ActionPlayNext,
		domain.ActionEnqueueTrack,
		domain.ActionTogglePlayPause,
		domain.ActionCycleRepeat,
		domain.ActionToggleShuffle,
		domain.ActionRemoveQueueIndex,
		domain.ActionSetLoopPointA,
		domain.ActionClearAudioCache,
	} {
		if !seen[want] {
			t.Fatalf("expected dispatched action %q, got %v", want, actions)
		}
	}
}

func TestShellHoverArmsAndCancelsTrackPrepare(t *testing.T) {
	tr := domain.Track{
		Key: "hover:1", SourceID: "hover", ItemID: "1", Title: "悬停测试曲目",
		Artist: "Aoi", Album: "Quiet", DurationMS: 200000, Available: true,
	}
	var prepared []domain.TrackKey
	cancels := 0
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{tr},
	}, nil, func(action domain.Action) {
		switch action.Kind {
		case domain.ActionPrepareTrack:
			if action.Track != nil {
				prepared = append(prepared, action.Track.Key)
			}
		case domain.ActionCancelTrackPrepare:
			cancels++
		}
	})

	rect, ok := tt.Find("悬停测试曲目")
	if !ok {
		t.Fatalf("hover track row not found: %q", tt.Texts())
	}
	tt.MoveTo(mygoui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
	tt.Frame()
	if len(prepared) != 1 || prepared[0] != tr.Key {
		t.Fatalf("hover prepare = %v, want exactly [%q]", prepared, tr.Key)
	}

	// Resting on the row across repaints must not arm a second prepare.
	tt.Frame()
	tt.Frame()
	if len(prepared) != 1 {
		t.Fatalf("hover prepare repeated on rebuild: %v", prepared)
	}

	// Moving off every track row cancels the pending prepare exactly once.
	tt.MoveTo(mygoui.Point{X: 600, Y: 1240})
	tt.Frame()
	if cancels == 0 {
		t.Fatal("leaving the track row must cancel the prepared stream")
	}
	armed := cancels
	tt.Frame()
	if cancels != armed {
		t.Fatalf("cancel repeated on later frames: %d -> %d", armed, cancels)
	}
}

func TestShellTransportButtonAnimationsSettleCleanly(t *testing.T) {
	track := domain.Track{Key: "local:1", SourceID: "local", ItemID: "1", Title: "风铃", DurationMS: 180000, Available: true}
	for _, reduced := range []bool{false, true} {
		settings := domain.DefaultSettings()
		settings.ReducedMotion = reduced
		state, _, tt := newTestShell(domain.Snapshot{
			Section:  domain.NavLibrary,
			Settings: settings,
			Playback: domain.PlaybackSnapshot{
				Status:     domain.PlaybackPaused,
				Current:    &track,
				Queue:      []domain.Track{track},
				QueueIndex: 0,
				PositionMS: 30000,
				DurationMS: 180000,
				Volume:     0.8,
				RepeatMode: domain.RepeatOff,
			},
		})
		for _, label := range []string{"播放", "暂停", "循环模式", "循环模式", "静音", "取消静音", "上一首", "下一首", "随机播放"} {
			if err := tt.Click(label); err != nil {
				t.Fatalf("reduced=%v click %q failed: %v", reduced, label, err)
			}
			tt.Advance(40 * time.Millisecond)
		}
		if state.Playback.Status != domain.PlaybackPaused || state.Playback.RepeatMode != domain.RepeatOne || state.Playback.Muted || !state.Playback.Shuffle {
			t.Fatalf("reduced=%v unexpected state after transport clicks: %+v", reduced, state.Playback)
		}
		settleTransitions(tt)
		if tt.FrameRequested() {
			t.Fatalf("reduced=%v expected transport animations to stop scheduling frames once settled", reduced)
		}
	}
}

func TestShellPluginsDiscoverAndSearchFlow(t *testing.T) {
	mockManifest := domain.PluginManifest{
		SchemaVersion: 1,
		ID:            "mock-catalog",
		Name:          "Mock Catalog",
		Version:       "1.0.0",
		Main:          "index.js",
		Capabilities:  []domain.PluginCapability{domain.CapBrowse, domain.CapSearch, domain.CapStream, domain.CapLyrics, domain.CapAuth},
		Permissions:   domain.PluginPermissions{Network: []string{"api.example.com"}, LocalNetwork: true, Secrets: true},
		Settings: []domain.PluginSettingField{
			{Key: "endpoint", Label: "接口地址", Type: domain.SettingText, Default: "http://127.0.0.1:8787"},
			{Key: "apiKey", Label: "访问密钥", Type: domain.SettingSecret},
			{Key: "quality", Label: "偏好音质", Type: domain.SettingSelect, Default: "high", Options: []string{"lossless", "high"}},
		},
	}
	sample := domain.Track{Key: "mock-catalog:1", SourceID: "mock-catalog", ItemID: "1", Title: "Washi Morning", Artist: "Paper Atelier", DurationMS: 184000, Available: true}
	var actions []domain.Action
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:          domain.NavPlugins,
		Settings:         domain.DefaultSettings(),
		SelectedPluginID: "mock-catalog",
		ImportPreview: &domain.PluginImportPreview{
			SourcePath: `D:\mock.zip`,
			IsZip:      true,
			FileCount:  2,
			TotalBytes: 2048,
			Manifest:   mockManifest,
		},
		Plugins: []domain.PluginInfo{
			{
				Manifest:   mockManifest,
				Enabled:    true,
				Loaded:     true,
				Settings:   map[string]string{"endpoint": "http://127.0.0.1:8787", "quality": "high"},
				SecretSet:  map[string]bool{"apiKey": true},
				LocalHosts: []string{"127.0.0.1:8787"},
				Auth: domain.PluginAuthSession{
					PluginID: "mock-catalog",
					Status:   domain.AuthPending,
					UserCode: "EV-2048",
					QRMatrix: [][]bool{{true, false, true}, {false, true, false}, {true, false, true}},
				},
			},
		},
		Discover: domain.DiscoverState{
			SourceID: "mock-catalog",
			Section:  "featured",
			Page: domain.BrowsePage{
				SourceID:    "mock-catalog",
				Section:     "featured",
				Sections:    []domain.CatalogSection{{ID: "featured", Title: "编辑精选"}},
				Tracks:      []domain.Track{sample},
				Collections: []domain.CatalogCollection{{SourceID: "mock-catalog", ID: "alb1", Kind: domain.CatalogAlbum, Title: "Quiet Rooms"}},
			},
		},
		Search: domain.SearchState{
			Query:  "Washi",
			Kind:   domain.CatalogTrack,
			Tracks: []domain.Track{sample},
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	tt.Resize(1120, 2600)
	settleTransitions(tt)

	if !tt.HasText("权限预览 · 待确认安装") || !tt.HasText("EV-2048") || !tt.HasText("127.0.0.1:8787") {
		t.Fatalf("missing expected plugin preview/auth/grant content: %q", tt.Texts())
	}
	if err := tt.Click("确认安装并启用"); err != nil {
		t.Fatalf("confirm import failed: %v", err)
	}
	state.ImportPreview = nil
	shell.pluginDraftSecs[1] = "new-secret"
	shell.localHostDraft = "192.168.1.9:4533"
	shell.Refresh()
	tt.Frame()
	if err := tt.Click("保存配置"); err != nil {
		t.Fatalf("save plugin config failed: %v", err)
	}
	if shell.pluginDraftSecs[1] != "" {
		t.Fatal("expected secret input draft to be cleared right after dispatch")
	}
	if err := tt.Click("授权访问"); err != nil {
		t.Fatalf("grant local network failed: %v", err)
	}

	if err := tt.Click("发现"); err != nil {
		t.Fatalf("navigate discover failed: %v", err)
	}
	settleTransitions(tt)
	if err := tt.Click("试听 Washi Morning"); err != nil {
		t.Fatalf("discover play click failed: %v", err)
	}
	if err := tt.Click("打开合集 Quiet Rooms"); err != nil {
		t.Fatalf("open collection click failed: %v", err)
	}

	if err := tt.Click("搜索曲库与插件"); err != nil {
		t.Fatalf("focus discover search field failed: %v", err)
	}
	tt.Key(0, mygoui.KeyEnter)
	settleTransitions(tt)
	if !tt.HasText("Washi Morning") {
		t.Fatalf("expected search result rendered: %q", tt.Texts())
	}

	var savedAction *domain.Action
	seen := map[domain.ActionKind]bool{}
	for i := range actions {
		seen[actions[i].Kind] = true
		if actions[i].Kind == domain.ActionSavePluginConfig {
			savedAction = &actions[i]
		}
	}
	if savedAction == nil || savedAction.SecretMap["apiKey"] != "new-secret" || savedAction.SettingsMap["apiKey"] != "" {
		t.Fatalf("secret must be isolated in SecretMap: %+v", savedAction)
	}
	for _, want := range []domain.ActionKind{
		domain.ActionConfirmPluginImport,
		domain.ActionSavePluginConfig,
		domain.ActionGrantLocalNetwork,
		domain.ActionPlayTrackList,
		domain.ActionOpenCollection,
	} {
		if !seen[want] {
			t.Fatalf("missing dispatched action %q in %+v", want, actions)
		}
	}
}

func TestShellPluginListMarksMyGoCompatibility(t *testing.T) {
	mf := domain.PluginManifest{
		SchemaVersion: 1,
		ID:            "mygo-source",
		Name:          "MyGo Source",
		Version:       "0.3.0",
		Main:          "index.js",
		Runtime:       domain.PluginRuntimeMyGoMusic,
		Capabilities:  []domain.PluginCapability{domain.CapBrowse},
	}
	_, _, tt := newTestShell(domain.Snapshot{
		Section:          domain.NavPlugins,
		Settings:         domain.DefaultSettings(),
		SelectedPluginID: "mygo-source",
		Plugins: []domain.PluginInfo{{
			Manifest: mf,
			Enabled:  true,
			Loaded:   true,
		}},
	})
	tt.Resize(1120, 900)
	settleTransitions(tt)
	if !tt.HasText("v0.3.0 · 运行中") {
		t.Fatalf("expected plugin runtime status in plugin list: %q", tt.Texts())
	}
}

func TestShellMarketplaceTabsPreviewAndEscalation(t *testing.T) {
	entry := domain.MarketEntry{
		Key:              "feed:mock-catalog",
		SourceID:         "feed",
		SourceName:       "Community Feed",
		ID:               "mock-catalog",
		Name:             "Mock Catalog",
		Version:          "2.0.0",
		Author:           "MusicForEV",
		License:          "MIT",
		Description:      "Demo plugin entry",
		Tags:             []string{"lyrics"},
		Capabilities:     []domain.PluginCapability{domain.CapSearch, domain.CapLyrics},
		Download:         domain.MarketDownload{URL: "https://example.org/mock.zip", SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Size: 4096},
		Signature:        "sig",
		HasPublisherKeys: true,
		Installed:        true,
		InstalledVersion: "1.0.0",
		UpdateAvailable:  true,
	}
	var actions []domain.Action
	_, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavPlugins,
		Settings: domain.DefaultSettings(),
		ImportPreview: &domain.PluginImportPreview{
			SourcePath:            "tmp.zip",
			TempFile:              true,
			FromMarket:            true,
			MarketSourceID:        "feed",
			MarketSourceName:      "Community Feed",
			SHA256:                entry.Download.SHA256,
			Signed:                true,
			Replacing:             true,
			ExistingVersion:       "1.0.0",
			Manifest:              domain.PluginManifest{SchemaVersion: 1, ID: "mock-catalog", Name: "Mock Catalog", Version: "2.0.0", Main: "index.js", Capabilities: entry.Capabilities},
			PermissionEscalations: []string{"新增系统密钥环机密存储权限（secrets）"},
		},
		Market: domain.MarketState{
			Tab:         domain.PluginsTabMarket,
			Sources:     []domain.MarketSource{{ID: "feed", URL: "https://example.org/index.json", Name: "Community Feed", Enabled: true, PluginCount: 1}},
			Entries:     []domain.MarketEntry{entry},
			SelectedKey: entry.Key,
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	tt.Resize(1120, 2600)
	settleTransitions(tt)

	if !tt.HasText("权限变更警示 · 请仔细确认后再更新") || !tt.HasText("发布者已验证") {
		t.Fatalf("expected escalation warning and verified signature in preview: %q", tt.Texts())
	}
	if err := tt.Click("更新至 v2.0.0"); err != nil {
		t.Fatalf("click market update failed: %v", err)
	}
	if err := tt.Click("订阅源（1）"); err != nil {
		t.Fatalf("switch to sources tab failed: %v", err)
	}
	settleTransitions(tt)
	shell.marketURLDraft = "https://another.example.org/market.json"
	shell.Refresh()
	tt.Frame()
	if err := tt.Click("添加订阅源"); err != nil {
		t.Fatalf("add market source click failed: %v", err)
	}
	if err := tt.Click("载入内置示例"); err != nil {
		t.Fatalf("load demo source click failed: %v", err)
	}

	seen := map[domain.ActionKind]bool{}
	for _, a := range actions {
		seen[a.Kind] = true
	}
	for _, want := range []domain.ActionKind{
		domain.ActionInstallMarketPlugin,
		domain.ActionAddMarketSource,
		domain.ActionAddDemoMarketSource,
	} {
		if !seen[want] {
			t.Fatalf("missing market action %q in %+v", want, actions)
		}
	}
}

func TestShellPlaylistsTagsSmartAndStatsFlow(t *testing.T) {
	liveTrack := domain.Track{
		Key:        "local:1",
		SourceID:   "local",
		ItemID:     "1",
		Title:      "Night Rain",
		Artist:     "Aoi",
		Album:      "Quiet",
		DurationMS: 205_000,
		Available:  true,
	}
	missingEntry := domain.PlaylistEntry{
		Item: domain.PlaylistItem{
			ID:             7,
			PlaylistID:     1,
			Position:       0,
			TrackKey:       "oldplug:9",
			SnapTitle:      "Lost Echo",
			SnapArtist:     "Sora",
			SnapDurationMS: 180_000,
		},
		Available: false,
	}
	var actions []domain.Action
	var state *domain.Snapshot
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{liveTrack},
		TrackMeta: map[domain.TrackKey]domain.TrackUserSummary{
			liveTrack.Key: {InLibrary: true, Liked: true, Rating: 4, PlayCount: 3},
		},
		Playlists: domain.PlaylistsState{
			Items:      []domain.PlaylistSummary{{Playlist: domain.Playlist{ID: 1, Name: "Late Night"}, TrackCount: 1, TotalDurationMS: 180_000}},
			SelectedID: 1,
			Entries:    []domain.PlaylistEntry{missingEntry},
		},
		Tags: domain.TagsState{
			All: []domain.TagWithCount{
				{Tag: domain.Tag{ID: 11, Name: "mood/night"}, Namespace: "mood", ShortName: "night", TrackCount: 2},
			},
			Tracks: []domain.Track{liveTrack},
		},
		SmartPlaylists: domain.SmartPlaylistsState{
			Items: []domain.SmartPlaylist{
				{ID: 1, Name: "红心收藏", RuleJSON: `{"schema_version":1,"logic":"all","conditions":[{"field":"liked","op":"is_true"}]}`, SortBy: "added_at", SortDir: "desc"},
			},
			SelectedID:   1,
			PreviewCount: 1,
			Tracks:       []domain.Track{liveTrack},
		},
		Stats: domain.StatsReport{
			Window:         domain.StatsWindow7Days,
			TotalListenMS:  3_900_000,
			TotalEvents:    12,
			CompletedCount: 10,
			SkippedCount:   2,
			UniqueTracks:   6,
			HourlyMS:       [24]int64{22: 1_800_000, 23: 2_100_000},
			TopTracks:      []domain.StatsRankItem{{Key: "local:1", Title: "Night Rain", Subtitle: "Aoi", PlayCount: 5, ListenMS: 1_200_000}},
			Recent: []domain.StatsRecentEvent{
				{Event: domain.PlayEvent{ID: 1, TrackKey: "local:1", SourceID: "local", StartedAt: time.Unix(1_700_000_000, 0), ListenedMS: 120_000, Outcome: domain.PlayOutcomeCompleted}, Title: "Night Rain", Artist: "Aoi"},
			},
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
		switch a.Kind {
		case domain.ActionInspectTrack:
			if state.InspectedKey == a.TrackKey {
				state.InspectedKey = ""
			} else {
				state.InspectedKey = a.TrackKey
			}
		case domain.ActionOpenRelink:
			if a.Track != nil {
				state.Relink = &domain.RelinkState{OldTrack: *a.Track, Query: a.Track.Title, Candidates: []domain.Track{liveTrack}}
			}
		case domain.ActionCloseRelink:
			state.Relink = nil
		case domain.ActionSetStatsWindow:
			state.Stats.Window = a.StatsWindow
		}
	})
	tt.Resize(1180, 1400)
	settleTransitions(tt)

	// Library inspector open/close toggle (disappear/reappear verification).
	if err := tt.RightClick("Night Rain"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("曲目详情"); err != nil {
		t.Fatalf("open track inspector failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("保存备注") {
		t.Fatalf("expected inline track inspector after click: %q", tt.Texts())
	}
	if err := tt.Click("收起曲目详情"); err != nil {
		t.Fatalf("close track inspector failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("保存备注") {
		t.Fatalf("expected inline track inspector hidden after close")
	}

	// Playlists page showing unavailable snapshot badge + Relink modal flow.
	if err := tt.Click("我的歌单"); err != nil {
		t.Fatalf("navigate to playlists failed: %v", err)
	}
	settleTransitions(tt)
	if !tt.HasText("缺源") || !tt.HasText("Lost Echo") {
		t.Fatalf("expected unavailable playlist snapshot placeholder: %q", tt.Texts())
	}
	if err := tt.Click("换源"); err != nil {
		t.Fatalf("open relink overlay failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("手动跨源换源") {
		t.Fatalf("expected relink overlay dialog: %q", tt.Texts())
	}
	if err := tt.Click("确认换源"); err != nil {
		t.Fatalf("confirm relink click failed: %v", err)
	}
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if state.Relink != nil {
		t.Fatalf("expected Escape key to close relink overlay")
	}

	// Tags page: namespace heading, create tag, cycle tag filter.
	if err := tt.Click("标签"); err != nil {
		t.Fatalf("navigate to tags failed: %v", err)
	}
	settleTransitions(tt)
	if !tt.HasText("mood") {
		t.Fatalf("expected namespace group heading 'mood': %q", tt.Texts())
	}
	shell.tagNewName = "lang/jp"
	shell.Refresh()
	tt.Frame()
	if err := tt.Click("新建标签"); err != nil {
		t.Fatalf("create tag click failed: %v", err)
	}
	if err := tt.Click("筛选标签 mood/night"); err != nil {
		t.Fatalf("cycle tag filter click failed: %v", err)
	}

	// Smart playlists page: playlist-first view -> open rule editor -> apply template / add nested group -> save & collapse.
	if err := tt.Click("智能歌单"); err != nil {
		t.Fatalf("navigate to smart playlists failed: %v", err)
	}
	settleTransitions(tt)
	if !tt.HasText("编辑规则") || !tt.HasText("Night Rain") {
		t.Fatalf("expected direct smart playlist tracks and edit button: %q", tt.Texts())
	}
	if err := tt.Click("编辑规则"); err != nil {
		t.Fatalf("open smart rule editor failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("实时命中 1 首") {
		t.Fatalf("expected live hit count inside expanded rule editor: %q", tt.Texts())
	}
	if err := tt.Click("添加嵌套条件分组"); err != nil {
		t.Fatalf("add nested rule group failed: %v", err)
	}
	if err := tt.Click("保存规则"); err != nil {
		t.Fatalf("save smart playlist failed: %v", err)
	}
	tt.Frame()
	if shell.smartDraft.open {
		t.Fatalf("expected rule editor to collapse after saving")
	}

	// Stats page: KPI overview, 24h chart heading, window switch.
	if err := tt.Click("听歌统计"); err != nil {
		t.Fatalf("navigate to stats failed: %v", err)
	}
	settleTransitions(tt)
	if !tt.HasText("24 小时时段分布") || !tt.HasText("1 小时 5 分") {
		t.Fatalf("expected stats chart and duration KPI: %q", tt.Texts())
	}
	if err := tt.Click("近 30 天"); err != nil {
		t.Fatalf("switch stats window failed: %v", err)
	}

	// Settings page: sanitized backup export/import actions.
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("navigate to settings failed: %v", err)
	}
	tt.Resize(1180, 3500)
	settleTransitions(tt)
	selectSettingsTab(t, tt, "数据管理")
	if err := tt.Click("导出备份"); err != nil {
		t.Fatalf("click export backup failed: %v", err)
	}
	if err := tt.Click("导入备份"); err != nil {
		t.Fatalf("click import backup failed: %v", err)
	}

	seen := map[domain.ActionKind]bool{}
	for _, a := range actions {
		seen[a.Kind] = true
	}
	for _, want := range []domain.ActionKind{
		domain.ActionInspectTrack,
		domain.ActionOpenRelink,
		domain.ActionConfirmRelink,
		domain.ActionCloseRelink,
		domain.ActionCreateTag,
		domain.ActionCycleTagFilter,
		domain.ActionPreviewSmartPlaylist,
		domain.ActionSaveSmartPlaylist,
		domain.ActionSetStatsWindow,
		domain.ActionExportBackup,
		domain.ActionImportBackup,
	} {
		if !seen[want] {
			t.Fatalf("missing Phase 3 action %q in %+v", want, actions)
		}
	}
}

func TestTrackRowLongAlbumDoesNotOverlapDuration(t *testing.T) {
	longAlbum := `假面骑士龙骑-完整的CD盒"Last Message"（仮面ライダー龍騎 コンプリートCD-BOX）`
	tr := domain.Track{
		Key:        "local:ryuki",
		SourceID:   "local",
		ItemID:     "ryuki",
		Title:      "Alive A life(TVサイズ)（一个活着的生命）",
		Artist:     "松本梨香",
		Album:      longAlbum,
		DurationMS: 74_000,
		Available:  true,
	}
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavSmartPlaylists,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{tr},
		Playlists: domain.PlaylistsState{
			Items:      []domain.PlaylistSummary{{Playlist: domain.Playlist{ID: 1, Name: "OST"}, TrackCount: 1, TotalDurationMS: tr.DurationMS}},
			SelectedID: 1,
			Entries:    []domain.PlaylistEntry{{Item: domain.PlaylistItem{ID: 1, PlaylistID: 1, TrackKey: tr.Key}, Track: &tr, Available: true}},
		},
		SmartPlaylists: domain.SmartPlaylistsState{
			Items: []domain.SmartPlaylist{
				{ID: 1, Name: "尚未打标", RuleJSON: `{"schema_version":1,"logic":"all","conditions":[{"field":"tag","op":"has_no_tag"}]}`, SortBy: "added_at", SortDir: "desc"},
			},
			SelectedID:   1,
			PreviewCount: 1,
			Tracks:       []domain.Track{tr},
		},
	}, nil, nil)
	tt.Resize(980, 1200)
	settleTransitions(tt)

	for _, sectionLabel := range []string{"智能歌单", "我的歌单", "歌曲"} {
		if err := tt.Click(sectionLabel); err != nil {
			t.Fatalf("navigate to %s failed: %v", sectionLabel, err)
		}
		settleTransitions(tt)
		albumRect, ok := tt.Find(longAlbum)
		if !ok {
			t.Fatalf("[%s] long album element not found", sectionLabel)
		}
		durRect, ok := tt.Find("01:14")
		if !ok {
			t.Fatalf("[%s] duration element not found", sectionLabel)
		}
		if albumRect.X+albumRect.W > durRect.X+0.5 {
			t.Fatalf("[%s] album rect (%.1f..%.1f) overlaps duration rect (%.1f..%.1f)",
				sectionLabel, albumRect.X, albumRect.X+albumRect.W, durRect.X, durRect.X+durRect.W)
		}
	}
}

func TestShellMyGoMusicLayoutAndIcons(t *testing.T) {
	for i, ico := range allUIIcons() {
		if ico == nil {
			t.Fatalf("icon %d is nil", i)
		}
		if unsup := ico.Unsupported(); len(unsup) > 0 {
			t.Fatalf("icon %d contains unsupported SVG features: %v", i, unsup)
		}
	}

	// Empty Home displays centered folder hero CTA inside the right stage while PlayerBar stays right of the sidebar.
	var actions []domain.Action
	_, _, emptyTT := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavHome,
		Settings: domain.DefaultSettings(),
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	emptyTT.Resize(1160, 760)
	settleTransitions(emptyTT)
	if !emptyTT.HasText("添加本地音乐") || !emptyTT.HasText("未在播放") {
		t.Fatalf("expected centered empty home prompt and idle player bar: %q", emptyTT.Texts())
	}
	settingsRect, okS := emptyTT.Find("设置")
	npTriggerRect, okP := emptyTT.Find("展开正在播放")
	if !okS || !okP {
		t.Fatalf("expected bottom sidebar settings (%v) and player bar trigger (%v)", okS, okP)
	}
	if npTriggerRect.X < settingsRect.X+settingsRect.W-1 {
		t.Fatalf("player bar trigger (x=%.1f) should sit strictly right of full-height sidebar (right=%.1f)", npTriggerRect.X, settingsRect.X+settingsRect.W)
	}
	if err := emptyTT.Click("添加本地音乐文件夹"); err != nil {
		t.Fatalf("click hero add folder button failed: %v", err)
	}
	if len(actions) == 0 || actions[0].Kind != domain.ActionAddLocalFolder {
		t.Fatalf("expected ActionAddLocalFolder, got %+v", actions)
	}

	// Populated Home renders borderless album grid, listening digest, album/artist detail drill-downs, Favorites, and collapsible sidebar playlists.
	tr := domain.Track{
		Key:        "local:air",
		SourceID:   "local",
		ItemID:     "air",
		Title:      "Tori no Uta",
		Artist:     "Lia",
		Album:      "AIR Original SoundTrack",
		DurationMS: 368_000,
		Available:  true,
	}
	_, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:          domain.NavHome,
		Settings:         domain.DefaultSettings(),
		LibraryTracks:    []domain.Track{tr},
		LibraryAllTracks: []domain.Track{tr},
		TrackMeta:        map[domain.TrackKey]domain.TrackUserSummary{tr.Key: {InLibrary: true, Liked: true}},
		Playlists: domain.PlaylistsState{
			Items:      []domain.PlaylistSummary{{Playlist: domain.Playlist{ID: 1, Name: "Summer Nights"}, TrackCount: 1}},
			SelectedID: 1,
		},
		Tags: domain.TagsState{
			All: []domain.TagWithCount{{Tag: domain.Tag{ID: 5, Name: "mood/nostalgia"}, Namespace: "mood", ShortName: "nostalgia", TrackCount: 1}},
		},
		Stats: domain.StatsReport{Window: domain.StatsWindow7Days, TotalListenMS: 1_800_000},
	}, nil, nil)
	tt.Resize(1160, 900)
	settleTransitions(tt)

	if !tt.HasText("AIR Original SoundTrack") || !tt.HasText("听歌小记") || !tt.HasText("Summer Nights") {
		t.Fatalf("expected home album wall, digest strip, and sidebar playlist: %q", tt.Texts())
	}
	// Collapse sidebar playlists and verify inline entry disappears, then re-expand.
	if err := tt.Click("折叠或展开我的歌单"); err != nil {
		t.Fatalf("collapse sidebar playlists failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("Summer Nights") {
		t.Fatalf("expected sidebar playlist hidden when collapsed")
	}
	if err := tt.Click("新建歌单"); err != nil {
		t.Fatalf("open quick playlist creator failed: %v", err)
	}
	tt.Frame()
	if !shell.sidebarQuickPlaylistOpen || shell.sidebarPlaylistsCollapsed {
		t.Fatalf("expected quick playlist creator open and section expanded")
	}
	// Drill into Album detail from Home card.
	if err := tt.Click("打开专辑 AIR Original SoundTrack"); err != nil {
		t.Fatalf("open album detail failed: %v", err)
	}
	settleTransitions(tt)
	if !tt.HasText("← 返回专辑") || !tt.HasText("Tori no Uta") {
		t.Fatalf("expected album detail view with track row: %q", tt.Texts())
	}
	// Navigate to Artists and open artist detail.
	if err := tt.Click("歌手"); err != nil {
		t.Fatalf("navigate artists failed: %v", err)
	}
	settleTransitions(tt)
	if err := tt.Click("打开歌手 Lia"); err != nil {
		t.Fatalf("open artist detail failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("← 返回歌手") {
		t.Fatalf("expected artist detail view: %q", tt.Texts())
	}
	// Navigate to Favorites.
	if err := tt.Click("我喜欢的音乐"); err != nil {
		t.Fatalf("navigate favorites failed: %v", err)
	}
	settleTransitions(tt)
	if !tt.HasText("Tori no Uta") {
		t.Fatalf("expected liked track on Favorites page: %q", tt.Texts())
	}
}

func TestShellVinylRotationAndSyncedLyrics(t *testing.T) {
	tr := domain.Track{
		Key:        "local:autumn",
		SourceID:   "local",
		ItemID:     "autumn",
		Title:      "一念秋风起",
		Artist:     "桃籽",
		Album:      "秋风",
		DurationMS: 184_000,
		Available:  true,
	}
	lyr := &domain.LyricDocument{
		TrackKey:   tr.Key,
		SourceID:   "local",
		SourceName: "内嵌歌词",
		Format:     domain.LyricFormatLRC,
		Lines: []domain.LyricLine{
			{StartMS: 2000, Text: "又一念秋风起"},
			{StartMS: 8000, Text: "思念的季节我独自悲伤"},
			{StartMS: 14500, Text: "可一夜秋风凉"},
		},
	}
	var actions []domain.Action
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:        domain.NavHome,
		Settings:       domain.DefaultSettings(),
		NowPlayingOpen: true,
		CurrentLyrics:  lyr,
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPlaying,
			Current:    &tr,
			Queue:      []domain.Track{tr},
			QueueIndex: 0,
			PositionMS: 9500,
			DurationMS: tr.DurationMS,
			Volume:     0.8,
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	tt.Resize(1160, 760)
	tt.Frame()
	if !tt.HasText("一念秋风起") || !tt.HasText("可一夜秋风凉") {
		t.Fatalf("expected split now playing vinyl and synced lyrics: %q", tt.Texts())
	}
	if !tt.FrameRequested() {
		t.Fatalf("expected spinning vinyl to request animation frames while playing")
	}
	time.Sleep(25 * time.Millisecond)
	tt.Advance(25 * time.Millisecond)
	anglePlaying := shell.vinylAngleDeg
	if anglePlaying <= 0 {
		t.Fatalf("expected vinylAngleDeg to advance while playing, got %v", anglePlaying)
	}

	// Clicking a timed lyric line must seek to that line's StartMS.
	if err := tt.Click("跳转到歌词 可一夜秋风凉"); err != nil {
		t.Fatalf("click synced lyric line failed: %v", err)
	}
	foundSeek := false
	for _, a := range actions {
		if a.Kind == domain.ActionSeekMS && a.Int64Value == 14500 {
			foundSeek = true
		}
	}
	if !foundSeek {
		t.Fatalf("expected ActionSeekMS(14500), got %+v", actions)
	}

	// Pausing must freeze the vinyl angle in place and stop scheduling continuous redraws once tonearm settles.
	state.Playback.Status = domain.PlaybackPaused
	settleTransitions(tt)
	if shell.vinylAngleDeg < anglePlaying-0.01 {
		t.Fatalf("expected vinyl angle preserved on pause (was %.2f, now %.2f)", anglePlaying, shell.vinylAngleDeg)
	}
	if tt.FrameRequested() {
		t.Fatalf("expected paused vinyl to stop scheduling animation frames once tonearm settles")
	}

	// Switch to queue tab inside Now Playing and then dismiss overlay.
	if err := tt.Click("待播清单"); err != nil {
		t.Fatalf("switch to queue tab failed: %v", err)
	}
	settleTransitions(tt)
	if !tt.HasText("待播清单（1 首）") {
		t.Fatalf("expected embedded queue panel: %q", tt.Texts())
	}
	if err := tt.Click("收起正在播放"); err != nil {
		t.Fatalf("dismiss now playing failed: %v", err)
	}
	settleTransitions(tt)
	if state.NowPlayingOpen {
		t.Fatalf("expected NowPlayingOpen=false after dismiss")
	}
}

func TestShellPhase4SkinsFullscreenAndCommandPalette(t *testing.T) {
	tr := domain.Track{
		Key:        domain.TrackKey("local:p4-1"),
		SourceID:   "local",
		ItemID:     "p4-1",
		Title:      "雨后和纸",
		Artist:     "Koto",
		Album:      "Quiet Rooms",
		DurationMS: 220_000,
		Available:  true,
	}
	lyr := &domain.LyricDocument{
		TrackKey:   tr.Key,
		SourceName: "内嵌歌词",
		Format:     domain.LyricFormatLRC,
		Lines: []domain.LyricLine{
			{StartMS: 0, Text: "窗外细雨落下", Translation: "Soft rain outside the window"},
			{StartMS: 5000, Text: "纸灯微微发亮", Translation: "The paper lantern glows"},
		},
	}
	settings := domain.DefaultSettings()
	settings.FluidInMainWindow = true

	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:          domain.NavHome,
		Settings:         settings,
		Themes:           []domain.ThemeOption{{ID: domain.DefaultThemeID, Name: "和纸浅色", Variant: "light"}, {ID: domain.DefaultDarkThemeID, Name: "墨韵深色", Variant: "dark"}, {ID: domain.WarmVinylThemeID, Name: "暖调黑胶", Variant: "dark"}},
		LibraryAllTracks: []domain.Track{tr},
		LibraryTracks:    []domain.Track{tr},
		NowPlayingOpen:   true,
		CurrentLyrics:    lyr,
		Ambient: domain.AmbientPalette{
			Valid: true,
			Light: [4]domain.AmbientRGB{
				{R: 238, G: 232, B: 224},
				{R: 225, G: 232, B: 236},
				{R: 234, G: 226, B: 218},
				{R: 242, G: 238, B: 231},
			},
			Dark: [4]domain.AmbientRGB{
				{R: 28, G: 26, B: 32},
				{R: 38, G: 44, B: 52},
				{R: 46, G: 36, B: 32},
				{R: 22, G: 24, B: 28},
			},
		},
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPaused,
			Current:    &tr,
			Queue:      []domain.Track{tr},
			QueueIndex: 0,
			PositionMS: 5400,
			DurationMS: tr.DurationMS,
			Volume:     0.8,
		},
	}, nil, nil)

	tt.Resize(1160, 760)
	settleTransitions(tt)
	if tt.FrameRequested() {
		t.Fatal("paused fluid shader + vinyl skin should not keep scheduling animation frames")
	}

	// Switch to lyric-focus skin and adjust per-track lyric offset.
	if err := tt.Click("沉浸歌词"); err != nil {
		t.Fatalf("switch to lyric-focus skin failed: %v", err)
	}
	settleTransitions(tt)
	if state.Settings.NowPlayingSkin != domain.NowPlayingSkinLyricFocus {
		t.Fatalf("expected lyric-focus skin, got %q", state.Settings.NowPlayingSkin)
	}
	if err := tt.Click("歌词提前 0.25 秒"); err != nil {
		t.Fatalf("adjust lyric offset failed: %v", err)
	}
	if state.LyricOffsetMS != 250 {
		t.Fatalf("expected LyricOffsetMS=250, got %d", state.LyricOffsetMS)
	}

	// Switch to minimal editorial skin and verify active lyric snippet is shown.
	if err := tt.Click("极简"); err != nil {
		t.Fatalf("switch to minimal skin failed: %v", err)
	}
	settleTransitions(tt)
	if state.Settings.NowPlayingSkin != domain.NowPlayingSkinMinimal {
		t.Fatalf("expected minimal skin, got %q", state.Settings.NowPlayingSkin)
	}
	if !tt.HasText("纸灯微微发亮") {
		t.Fatalf("expected active lyric preview in minimal skin: %q", tt.Texts())
	}

	// F11 toggles fullscreen cleanly.
	tt.Key(0, mygoui.KeyF11)
	tt.Frame()
	if !state.Fullscreen {
		t.Fatal("expected F11 to toggle Fullscreen=true")
	}

	// Ctrl+K opens Command Palette, filters, executes warm-vinyl theme switch, and closes.
	tt.Key(mygoui.Ctrl, mygoui.KeyK)
	tt.Frame()
	if !state.CommandPaletteOpen || !tt.HasText("↑↓ 选择 · Enter 执行 · Esc 关闭") {
		t.Fatalf("expected Command Palette visible after Ctrl+K, open=%v texts=%q", state.CommandPaletteOpen, tt.Texts())
	}
	shell.cmdQuery = "暖调"
	shell.Refresh()
	tt.Frame()
	if err := tt.Click("切换主题：暖调黑胶"); err != nil {
		t.Fatalf("click filtered theme command failed: %v", err)
	}
	settleTransitions(tt)
	if state.CommandPaletteOpen {
		t.Fatal("expected Command Palette to close after executing a command")
	}
	if state.Settings.ThemeID != domain.WarmVinylThemeID {
		t.Fatalf("expected ThemeID=%q after palette command, got %q", domain.WarmVinylThemeID, state.Settings.ThemeID)
	}

	// Re-open Command Palette and verify Esc dismisses it before Now Playing overlay.
	tt.Key(mygoui.Ctrl, mygoui.KeyK)
	tt.Frame()
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if state.CommandPaletteOpen || !state.NowPlayingOpen {
		t.Fatalf("expected Esc to close Command Palette first while keeping Now Playing open: cmd=%v np=%v", state.CommandPaletteOpen, state.NowPlayingOpen)
	}
}

func TestLyricsOverlayViewTwoLineSingleLineAndLockedMode(t *testing.T) {
	tr := domain.Track{
		Key:        domain.TrackKey("local:ov-1"),
		Title:      "夜航船",
		Artist:     "Sora",
		DurationMS: 180_000,
	}
	lyr := &domain.LyricDocument{
		TrackKey: tr.Key,
		Format:   domain.LyricFormatLRC,
		Lines: []domain.LyricLine{
			{StartMS: 0, Text: "月光落进静水", Translation: "Moonlight settles on still water"},
			{StartMS: 6000, Text: "远岸灯火微明"},
			{StartMS: 12000, Text: "风过芦苇轻响"},
		},
	}

	state := domain.Snapshot{
		Settings:      domain.DefaultSettings(),
		CurrentLyrics: lyr,
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPlaying,
			Current:    &tr,
			PositionMS: 1200,
			DurationMS: tr.DurationMS,
		},
	}
	state.Settings.LyricOverlayVisible = true

	var view *LyricsOverlayView
	view = NewLyricsOverlayView(func() domain.Snapshot { return state }, func(a domain.Action) {
		switch a.Kind {
		case domain.ActionSetLyricOverlayFontSize:
			state.Settings.LyricOverlayFontSize = a.Index
		case domain.ActionSetLyricOverlaySingleLine:
			state.Settings.LyricOverlaySingleLine = a.BoolValue
		case domain.ActionSetLyricOverlayLocked:
			state.Settings.LyricOverlayLocked = a.BoolValue
		case domain.ActionSetLyricOverlayVisible:
			state.Settings.LyricOverlayVisible = a.BoolValue
		case domain.ActionAdjustLyricOffset:
			state.LyricOffsetMS += a.Int64Value
		case domain.ActionResetLyricOffset:
			state.LyricOffsetMS = 0
		}
	}, nil)

	tt := &snapshotTester{mygoui.NewTester(view.View, 760, 152), view.Refresh, view.Refresh}
	tt.Frame()

	// Default unlocked two-line mode shows primary line + translation + control toolbar.
	if !tt.HasText("月光落进静水") || !tt.HasText("Moonlight settles on still water") {
		t.Fatalf("expected primary + translation in two-line mode: %q", tt.Texts())
	}
	if err := tt.Click("增大悬浮歌词字号"); err != nil {
		t.Fatalf("click font size inc failed: %v", err)
	}
	if state.Settings.LyricOverlayFontSize != domain.DefaultLyricOverlayFontSize+2 {
		t.Fatalf("expected font size %d, got %d", domain.DefaultLyricOverlayFontSize+2, state.Settings.LyricOverlayFontSize)
	}
	if err := tt.Click("歌词延后 0.25 秒"); err != nil {
		t.Fatalf("click lyric offset dec failed: %v", err)
	}
	if state.LyricOffsetMS != -250 {
		t.Fatalf("expected LyricOffsetMS=-250, got %d", state.LyricOffsetMS)
	}

	// Advance to untranslated line: second row should fall back to next-line preview.
	state.Playback.PositionMS = 7000
	tt.Frame()
	if !tt.HasText("远岸灯火微明") || !tt.HasText("风过芦苇轻响") {
		t.Fatalf("expected active line + next line preview when translation absent: %q", tt.Texts())
	}

	// Switch to single-line mode: next-line preview must disappear.
	if err := tt.Click("切换单行或双行显示（当前双行）"); err != nil {
		t.Fatalf("toggle single line failed: %v", err)
	}
	tt.Frame()
	if !state.Settings.LyricOverlaySingleLine || tt.HasText("风过芦苇轻响") {
		t.Fatalf("expected single-line mode to hide secondary line: single=%v texts=%q", state.Settings.LyricOverlaySingleLine, tt.Texts())
	}

	// Lock click-through: toolbar controls disappear completely while pure lyrics stay visible.
	if err := tt.Click("锁定穿透"); err != nil {
		t.Fatalf("click lock failed: %v", err)
	}
	tt.Frame()
	if !state.Settings.LyricOverlayLocked {
		t.Fatal("expected LyricOverlayLocked=true")
	}
	if tt.HasText("拖动") || tt.HasText("A+") || !tt.HasText("远岸灯火微明") {
		t.Fatalf("expected locked overlay to hide toolbar chrome and keep lyrics: %q", tt.Texts())
	}
}

func TestShellPluginAutoHostSuggestionPreviewHintsAndFileDrop(t *testing.T) {
	plg := domain.PluginInfo{
		Manifest: domain.PluginManifest{
			SchemaVersion: 1,
			Runtime:       domain.PluginRuntimeMyGoMusic,
			ID:            "mygo-navidrome",
			Name:          "Navidrome 兼容插件",
			Version:       "1.0.0",
			Main:          "index.js",
			Capabilities:  []domain.PluginCapability{domain.CapSearch, domain.CapStream},
			Permissions:   domain.PluginPermissions{LocalNetwork: true},
			Settings: []domain.PluginSettingField{
				{Key: "serverUrl", Label: "服务器地址", Type: domain.SettingText, Default: "http://192.168.1.20:4533"},
			},
		},
		Enabled:  true,
		Loaded:   true,
		Settings: map[string]string{"serverUrl": "http://192.168.1.20:4533/rest"},
	}

	var actions []domain.Action
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:          domain.NavPlugins,
		Settings:         domain.DefaultSettings(),
		Plugins:          []domain.PluginInfo{plg},
		SelectedPluginID: plg.Manifest.ID,
		ImportPreview: &domain.PluginImportPreview{
			SourcePath:      `C:\downloads\navidrome.zip`,
			IsZip:           true,
			FileCount:       2,
			TotalBytes:      4096,
			Manifest:        plg.Manifest,
			PendingHostAuth: true,
			HostAuthHints:   []string{"默认配置涉及未授权主机：192.168.1.20:4533；安装后可在插件详情页点击「一键授权」放行。"},
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	tt.Resize(1160, 1400)
	tt.Frame()

	// Import preview must display explicit missing host authorization guidance.
	if !tt.HasText("安装后需授权网络访问") || !tt.HasText("默认配置涉及未授权主机：192.168.1.20:4533") {
		t.Fatalf("expected explicit host auth hint in import preview: %q", tt.Texts())
	}
	state.ImportPreview = nil
	tt.Frame()

	// Detail panel must auto-suggest unauthorized host from plugin config URL with one-click grant.
	if !tt.HasText("检测到插件配置中的未授权地址") {
		t.Fatalf("expected auto-suggested host banner in plugin detail: %q", tt.Texts())
	}
	if err := tt.Click("一键授权 192.168.1.20:4533"); err != nil {
		t.Fatalf("click one-click host grant failed: %v", err)
	}
	foundGrant := false
	for _, a := range actions {
		if a.Kind == domain.ActionGrantLocalNetwork && a.PluginID == plg.Manifest.ID && a.StringValue == "192.168.1.20:4533" {
			foundGrant = true
		}
	}
	if !foundGrant {
		t.Fatalf("expected ActionGrantLocalNetwork for 192.168.1.20:4533, got %+v", actions)
	}

	// Once host is granted, auto-suggestion strip must disappear cleanly.
	state.Plugins[0].LocalHosts = []string{"192.168.1.20:4533"}
	tt.refresh()
	tt.Frame()
	if tt.HasText("检测到插件配置中的未授权主机") {
		t.Fatalf("expected host suggestion banner to hide once granted: %q", tt.Texts())
	}

	// Dragging a plugin archive over the window renders the drop cue; dropping dispatches ActionImportPluginPath.
	if !tt.DragFiles(mygoui.Point{X: 480, Y: 360}) {
		t.Fatal("expected shell-root to accept dragged files")
	}
	tt.Frame()
	if !tt.HasText("松开以预览并导入插件") {
		t.Fatalf("expected file drop overlay while dragging over window: %q", tt.Texts())
	}
	const droppedZip = `C:\downloads\demo-plugin.zip`
	if !tt.DropFiles(mygoui.Point{X: 480, Y: 360}, droppedZip) {
		t.Fatal("expected shell-root to consume dropped files")
	}
	tt.Frame()
	foundDrop := false
	for _, a := range actions {
		if a.Kind == domain.ActionImportPluginPath && a.StringValue == droppedZip {
			foundDrop = true
		}
	}
	if !foundDrop {
		t.Fatalf("expected ActionImportPluginPath(%q), got %+v", droppedZip, actions)
	}
	if tt.HasText("松开以预览并导入插件") {
		t.Fatal("expected file drop overlay to hide after drop")
	}
}

func TestShellCommunityDiscoverAndGitHubInstall(t *testing.T) {
	var actions []domain.Action
	_, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavPlugins,
		Settings: domain.DefaultSettings(),
		Market: domain.MarketState{
			Tab: domain.PluginsTabMarket,
			Community: domain.CommunityState{
				LoadedOnce: true,
				Repos: []domain.CommunityPluginRepo{
					{
						FullName:    "alice/navidrome-plugin",
						Name:        "navidrome-plugin",
						Owner:       "alice",
						Description: "Community Navidrome plugin",
						HTMLURL:     "https://github.com/alice/navidrome-plugin",
						Stars:       128,
						Topics:      []string{"mygo-music-plugin", "navidrome"},
						License:     "MIT",
						UpdatedAt:   "2026-12-01",
					},
				},
			},
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	// The merged market tab stacks the marketplace catalog above GitHub
	// community discovery, so the community install buttons need a taller
	// viewport to stay clickable in the headless tester.
	tt.Resize(1160, 1500)
	tt.Frame()

	if !tt.HasText("navidrome-plugin") || !tt.HasText("alice/navidrome-plugin · ★ 128 · MIT · 更新 2026-12-01") {
		t.Fatalf("expected GitHub community repo card rendered: %q", tt.Texts())
	}

	// Click one-click install on a discovered repo.
	if err := tt.Click("预览并安装"); err != nil {
		t.Fatalf("click community repo install failed: %v", err)
	}
	// Paste a deep-link URL into the direct installer and click "下载并预览".
	const deepLink = "mygo-music://install-plugin?repo=egoist/mygo-music-youtube-music"
	shell.githubRepoDraft = deepLink
	shell.Refresh()
	tt.Frame()
	if err := tt.Click("下载并预览"); err != nil {
		t.Fatalf("click direct GitHub install failed: %v", err)
	}

	var gotRepo, gotDeepLink bool
	for _, a := range actions {
		if a.Kind == domain.ActionInstallGitHubPlugin && a.StringValue == "alice/navidrome-plugin" {
			gotRepo = true
		}
		if a.Kind == domain.ActionInstallGitHubPlugin && a.StringValue == deepLink {
			gotDeepLink = true
		}
	}
	if !gotRepo || !gotDeepLink {
		t.Fatalf("expected both repo and deep-link install actions, got %+v", actions)
	}
}

func TestShellMarketTabEmbedsCommunityDiscovery(t *testing.T) {
	entry := domain.MarketEntry{
		Key:          "feed:community-feed",
		SourceID:     "feed",
		SourceName:   "Community Feed",
		ID:           "community-feed",
		Name:         "Navidrome Feed",
		Version:      "1.2.0",
		Author:       "alice",
		License:      "MIT",
		Description:  "Subscribed market entry",
		Capabilities: []domain.PluginCapability{domain.CapBrowse, domain.CapStream},
		Download:     domain.MarketDownload{URL: "https://example.org/feed.zip", SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Size: 2048},
	}
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavPlugins,
		Settings: domain.DefaultSettings(),
		Market: domain.MarketState{
			Tab:     domain.PluginsTabMarket,
			Sources: []domain.MarketSource{{ID: "feed", URL: "https://example.org/index.json", Name: "Community Feed", Enabled: true, PluginCount: 1}},
			Entries: []domain.MarketEntry{entry},
			Community: domain.CommunityState{
				LoadedOnce: true,
				Repos: []domain.CommunityPluginRepo{{
					FullName:    "alice/navidrome-plugin",
					Name:        "navidrome-plugin",
					Owner:       "alice",
					Description: "Community Navidrome plugin",
					HTMLURL:     "https://github.com/alice/navidrome-plugin",
					Stars:       128,
					Topics:      []string{"mygo-music-plugin"},
					License:     "MIT",
				}},
			},
		},
	}, nil, nil)
	// Tall enough for the marketplace list and the embedded community section.
	tt.Resize(1160, 1800)
	settleTransitions(tt)

	if !tt.HasText("Navidrome Feed") {
		t.Fatalf("expected subscribed market entry rendered in merged tab: %q", tt.Texts())
	}
	if !tt.HasText("社区插件") || !tt.HasText("navidrome-plugin") {
		t.Fatalf("expected GitHub community discovery embedded below the marketplace: %q", tt.Texts())
	}
	if tt.HasText("社区发现（") {
		t.Fatalf("standalone community tab chip must be removed after the merge: %q", tt.Texts())
	}
}

func TestShellPersonalCollectionsRenderCoverArtwork(t *testing.T) {
	media := stubWallpaperMedia{
		bitmaps: map[string]*mygoui.Bitmap{
			"cover-red": solidBitmap(color.RGBA{R: 224, G: 66, B: 56, A: 255}),
		},
	}
	favTrack := domain.Track{
		Key:        "local:fav-cover",
		SourceID:   "local",
		ItemID:     "fav-cover",
		Title:      "红心封面曲",
		Artist:     "测试艺人",
		Album:      "封面专辑",
		DurationMS: 180_000,
		CoverRef:   "cover-red",
		Available:  true,
	}
	plTrack := domain.Track{
		Key:        "local:pl-cover",
		SourceID:   "local",
		ItemID:     "pl-cover",
		Title:      "歌单封面曲",
		Artist:     "测试艺人",
		Album:      "封面专辑",
		DurationMS: 200_000,
		CoverRef:   "cover-red",
		Available:  true,
	}
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:          domain.NavFavorites,
		Settings:         domain.DefaultSettings(),
		LibraryAllTracks: []domain.Track{favTrack},
		TrackMeta: map[domain.TrackKey]domain.TrackUserSummary{
			favTrack.Key: {InLibrary: true, Liked: true},
		},
	}, media, nil)
	tt.Resize(1160, 900)
	tt.Frame()

	// Favorites rows render a 34px artwork tile in the play button, left of the
	// title column with a 12px gap.
	titleRect, ok := tt.Find("红心封面曲")
	if !ok {
		t.Fatalf("expected favorite track title rendered: %q", tt.Texts())
	}
	coverX := int(titleRect.X) - 12 - 34
	coverY := int(titleRect.Y) - 4
	if got := countPixelsIn(tt.Image(), coverX, coverY, 34, 42, isCoverRed); got < 300 {
		t.Fatalf("expected favorite row cover artwork to render, matched only %d red pixels", got)
	}

	// Playlist cards and playlist entry rows use the same artwork pipeline.
	state.Section = domain.NavPlaylists
	state.Playlists = domain.PlaylistsState{
		Items: []domain.PlaylistSummary{{
			Playlist:        domain.Playlist{ID: 7, Name: "夜间封面歌单"},
			TrackCount:      1,
			TotalDurationMS: plTrack.DurationMS,
			CoverRef:        "cover-red",
			CoverSourceID:   "local",
		}},
		SelectedID: 7,
		Entries: []domain.PlaylistEntry{{
			Item: domain.PlaylistItem{
				ID:             11,
				PlaylistID:     7,
				Position:       0,
				TrackKey:       plTrack.Key,
				SnapTitle:      plTrack.Title,
				SnapArtist:     plTrack.Artist,
				SnapAlbum:      plTrack.Album,
				SnapDurationMS: plTrack.DurationMS,
			},
			Track:     &plTrack,
			Available: true,
		}},
	}
	tt.Frame()
	settleTransitions(tt)

	// Global sidebar playlist entry: 20px artwork tile before the title.
	navRect, ok := tt.Find("夜间封面歌单")
	if !ok {
		t.Fatalf("expected playlist card title rendered: %q", tt.Texts())
	}
	navCoverX := int(navRect.X) - 9 - 20
	navCoverY := int(navRect.Y) - 8
	if got := countPixelsIn(tt.Image(), navCoverX, navCoverY, 20, 34, isCoverRed); got < 120 {
		t.Fatalf("expected sidebar playlist cover artwork to render, matched only %d red pixels", got)
	}

	// Playlists page sidebar card: 38px artwork before the 10px-gap meta column.
	metaRect, ok := tt.Find("1 首 · 3 分钟")
	if !ok {
		t.Fatalf("expected playlist card metadata rendered: %q", tt.Texts())
	}
	cardCoverX := int(metaRect.X) - 10 - 38
	cardCoverY := int(metaRect.Y) - 26
	if got := countPixelsIn(tt.Image(), cardCoverX, cardCoverY, 38, 50, isCoverRed); got < 300 {
		t.Fatalf("expected playlist card cover artwork to render, matched only %d red pixels", got)
	}

	// Playlist entry rows: 38px cover right after the index column.
	entryRect, ok := tt.Find("歌单封面曲")
	if !ok {
		t.Fatalf("expected playlist entry title rendered: %q", tt.Texts())
	}
	entryCoverX := int(entryRect.X) - 10 - 38
	entryCoverY := int(entryRect.Y) - 5
	if got := countPixelsIn(tt.Image(), entryCoverX, entryCoverY, 38, 46, isCoverRed); got < 300 {
		t.Fatalf("expected playlist entry cover artwork to render, matched only %d red pixels", got)
	}
}

func TestShellProcessPermissionPreviewAndGrants(t *testing.T) {
	var actions []domain.Action
	plg := domain.PluginInfo{
		Manifest: domain.PluginManifest{
			SchemaVersion: domain.PluginSchemaVersion,
			Runtime:       domain.PluginRuntimeMyGoMusic,
			ID:            "bilibili-demo",
			Name:          "Bilibili Demo",
			Version:       "0.5.0",
			Main:          "index.js",
			Capabilities:  []domain.PluginCapability{domain.CapBrowse, domain.CapSearch, domain.CapStream, domain.CapAuth},
			Permissions: domain.PluginPermissions{
				Network: []string{"api.bilibili.com"},
				Process: []string{"ffmpeg", "/opt/homebrew/bin/ffmpeg"},
			},
		},
		Enabled:          true,
		Loaded:           true,
		ProcessTargets:   []string{"ffmpeg"},
		ProcessAvailable: map[string]bool{"ffmpeg": true},
	}
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:          domain.NavPlugins,
		Settings:         domain.DefaultSettings(),
		Plugins:          []domain.PluginInfo{plg},
		SelectedPluginID: plg.Manifest.ID,
		ImportPreview: &domain.PluginImportPreview{
			SourcePath: "demo.zip",
			IsZip:      true,
			FileCount:  2,
			TotalBytes: 4096,
			Manifest:   plg.Manifest,
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	tt.Resize(1160, 920)
	tt.Frame()

	if !tt.HasText("可运行以下程序：ffmpeg，/opt/homebrew/bin/ffmpeg（默认关闭，需要手动授权）") {
		t.Fatalf("expected import preview to disclose process allowlist: %q", tt.Texts())
	}
	if err := tt.Click("确认安装并授权外部程序"); err != nil {
		t.Fatalf("click one-click install+grant failed: %v", err)
	}
	gotConfirmGrant := false
	for _, a := range actions {
		if a.Kind == domain.ActionConfirmPluginImport && a.BoolValue {
			gotConfirmGrant = true
		}
	}
	if !gotConfirmGrant {
		t.Fatalf("expected ActionConfirmPluginImport{BoolValue:true}, got %+v", actions)
	}

	// Dismiss preview and test process grant/revoke UI controls.
	state.ImportPreview = nil
	tt.Frame()
	if !tt.HasText("外部程序授权") || !tt.HasText("未授权 · 本机已检测到") {
		t.Fatalf("expected controlled subprocess grant section in plugin detail: %q", tt.Texts())
	}
	if err := tt.Click("允许运行"); err != nil {
		t.Fatalf("click process grant failed: %v", err)
	}
	gotGrant := false
	for _, a := range actions {
		if a.Kind == domain.ActionGrantPluginProcess && a.PluginID == plg.Manifest.ID && a.StringValue == "ffmpeg" {
			gotGrant = true
		}
	}
	if !gotGrant {
		t.Fatalf("expected ActionGrantPluginProcess(ffmpeg), got %+v", actions)
	}

	// Once granted, button switches to 撤销 and dispatches ActionRevokePluginProcess.
	state.Plugins[0].ProcessGrants = []string{"ffmpeg"}
	tt.refresh()
	tt.Frame()
	if !tt.HasText("已授权 · 本机已检测到") {
		t.Fatalf("expected granted status text: %q", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click process revoke failed: %v", err)
	}
	gotRevoke := false
	for _, a := range actions {
		if a.Kind == domain.ActionRevokePluginProcess && a.PluginID == plg.Manifest.ID && a.StringValue == "ffmpeg" {
			gotRevoke = true
		}
	}
	if !gotRevoke {
		t.Fatalf("expected ActionRevokePluginProcess(ffmpeg), got %+v", actions)
	}
}

func TestShellNowPlayingCollectAndPlaylistPicker(t *testing.T) {
	var actions []domain.Action
	track := domain.Track{
		Key:        "bilibili:BV123",
		SourceID:   "bilibili",
		ItemID:     "BV123",
		Title:      "Call your name",
		Artist:     "SawanoHiroyuki",
		DurationMS: 268000,
	}
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:        domain.NavDiscover,
		Settings:       domain.DefaultSettings(),
		NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPlaying,
			Current:    &track,
			PositionMS: 75000,
			DurationMS: 268000,
		},
		Playlists: domain.PlaylistsState{
			Items: []domain.PlaylistSummary{{Playlist: domain.Playlist{ID: 7, Name: "深夜循环"}}},
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	tt.Resize(1160, 860)
	tt.Frame()

	if !tt.HasText("+ 收藏到曲库") || !tt.HasText("加入歌单") {
		t.Fatalf("expected collect and playlist buttons in Now Playing: %q", tt.Texts())
	}
	if err := tt.Click("+ 收藏到曲库"); err != nil {
		t.Fatalf("click collect in Now Playing failed: %v", err)
	}
	if err := tt.Click("加入歌单"); err != nil {
		t.Fatalf("click playlist picker failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("+ 深夜循环"); err != nil {
		t.Fatalf("click add to playlist failed: %v", err)
	}

	var gotCollect, gotAddPl bool
	for _, a := range actions {
		if a.Kind == domain.ActionCollectTrack && a.Track != nil && a.Track.Key == track.Key {
			gotCollect = true
		}
		if a.Kind == domain.ActionAddTrackToPlaylist && a.Int64Value == 7 && a.Track != nil && a.Track.Key == track.Key {
			gotAddPl = true
		}
	}
	if !gotCollect || !gotAddPl {
		t.Fatalf("expected both collect and add-to-playlist actions, got %+v", actions)
	}

	// Mark track collected and verify badge flips cleanly.
	state.TrackMeta = map[domain.TrackKey]domain.TrackUserSummary{track.Key: {InLibrary: true}}
	tt.Frame()
	if !tt.HasText("已收藏到曲库") {
		t.Fatalf("expected collected badge after collecting track: %q", tt.Texts())
	}
}

func TestShellVinylPlatterRendersDiscAndCoverAboveMat(t *testing.T) {
	coverBmp := solidBitmap(color.RGBA{R: 230, G: 68, B: 56, A: 255})
	media := stubWallpaperMedia{
		bitmaps: map[string]*mygoui.Bitmap{
			"cover-red": coverBmp,
		},
	}
	tr := domain.Track{
		Key:        "local:vinyl-cover",
		SourceID:   "local",
		ItemID:     "vinyl-cover",
		Title:      "WHITE ALBUM",
		Artist:     "平野綾",
		CoverRef:   "cover-red",
		DurationMS: 279_000,
		Available:  true,
	}
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:        domain.NavHome,
		Settings:       domain.DefaultSettings(),
		NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPlaying,
			Current:    &tr,
			Queue:      []domain.Track{tr},
			QueueIndex: 0,
			PositionMS: 60_000,
			DurationMS: tr.DurationMS,
			Speed:      1.0,
			Volume:     0.8,
		},
	}, media, nil)
	tt.Resize(1160, 760)
	tt.Frame()

	// Locate vinyl center in the left column (stage is centered horizontally inside 388px left col + 48px left pad).
	// Sample pixels across the cover label ring (radius 30..50px from center, avoiding the 13px spindle pin).
	img := tt.Image()
	var redCoverPixels int
	for y := 80; y < 500; y += 2 {
		for x := 60; x < 420; x += 2 {
			px := img.RGBAAt(x, y)
			if px.R > 180 && px.G < 110 && px.B < 100 {
				redCoverPixels++
			}
		}
	}
	if redCoverPixels < 150 {
		t.Fatalf("expected rotating circular album cover to render visibly above turntable platter mat, found only %d crimson cover pixels", redCoverPixels)
	}

	// Verify smooth motor inertia: velocity ramps up across frames and angle advances smoothly.
	tt.Advance(50 * time.Millisecond)
	vel1 := shell.vinylVelDeg
	tt.Advance(50 * time.Millisecond)
	vel2 := shell.vinylVelDeg
	anglePlaying := shell.vinylAngleDeg
	if vel1 <= 0 || vel2 <= vel1 || anglePlaying <= 0 {
		t.Fatalf("expected direct-drive vinyl spin-up inertia, got vel1=%v vel2=%v angle=%v", vel1, vel2, anglePlaying)
	}

	// Pausing must coast down smoothly and eventually stop requesting animation frames.
	state.Playback.Status = domain.PlaybackPaused
	tt.Advance(50 * time.Millisecond)
	if shell.vinylVelDeg >= vel2 {
		t.Fatalf("expected vinyl angular velocity to decelerate on pause: before=%v after=%v", vel2, shell.vinylVelDeg)
	}
	settleTransitions(tt)
	if shell.vinylVelDeg != 0 {
		t.Fatalf("expected vinyl velocity to settle to 0 after pause coast-down, got %v", shell.vinylVelDeg)
	}
	if tt.FrameRequested() {
		t.Fatal("expected paused vinyl platter to stop scheduling animation frames once settled")
	}

	// Without cover art, warm cream paper record label must render above the dark rubber platter mat.
	trNoCover := tr
	trNoCover.Key = "local:vinyl-nocover"
	trNoCover.CoverRef = ""
	state.Playback.Current = &trNoCover
	tt.Frame()
	img2 := tt.Image()
	var creamLabelPixels int
	// Look specifically inside the center circle area of the disc (avoiding the warm background outside the disc).
	// Find the dark vinyl disc bounding box first, then sample near its center.
	minX, maxX, minY, maxY := 9999, 0, 9999, 0
	for y := 60; y < 520; y += 2 {
		for x := 40; x < 440; x += 2 {
			px := img2.RGBAAt(x, y)
			if px.R < 45 && px.G < 45 && px.B < 45 {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX <= minX || maxY <= minY {
		t.Fatalf("failed to locate dark vinyl disc bounds in rendered frame")
	}
	cx, cy := (minX+maxX)/2, (minY+maxY)/2
	for dy := -45; dy <= 45; dy += 3 {
		for dx := -45; dx <= 45; dx += 3 {
			if dx*dx+dy*dy < 20*20 || dx*dx+dy*dy > 45*45 {
				continue
			}
			px := img2.RGBAAt(cx+dx, cy+dy)
			if px.R > 190 && px.G > 185 && px.B > 175 {
				creamLabelPixels++
			}
		}
	}
	if creamLabelPixels < 40 {
		t.Fatalf("expected warm cream record label visible above platter mat when cover is absent (center=%d,%d), got %d cream pixels", cx, cy, creamLabelPixels)
	}
}

func TestSmoothPlayheadMonotonicInterpolation(t *testing.T) {
	tr := domain.Track{Key: "test:1", Title: "Song", DurationMS: 200_000}
	pb := domain.PlaybackSnapshot{
		Status:     domain.PlaybackPlaying,
		Current:    &tr,
		PositionMS: 10_000,
		DurationMS: 200_000,
		Speed:      1.0,
	}
	var ph smoothPlayhead
	t0 := time.Unix(1_700_000_000, 0)

	// Initial anchor matches backend position.
	if got := ph.Sample(t0, pb, false); got != 10_000 {
		t.Fatalf("initial sample = %d, want 10000", got)
	}
	// Advance at 60fps (~16ms steps) before next backend tick arrives; must advance smoothly and monotonically.
	prev := int64(10_000)
	for step := 1; step <= 5; step++ {
		got := ph.Sample(t0.Add(time.Duration(step*16)*time.Millisecond), pb, false)
		if got <= prev {
			t.Fatalf("step %d: expected monotonic advance, prev=%d got=%d", step, prev, got)
		}
		prev = got
	}
	// Backend tick arrives slightly behind local interpolation (e.g. 10_060 while display is ~10_080): must NOT snap backwards.
	pb.PositionMS = 10_060
	afterJitter := ph.Sample(t0.Add(96*time.Millisecond), pb, false)
	if afterJitter < prev {
		t.Fatalf("minor tick lag caused backward snap: prev=%d after=%d", prev, afterJitter)
	}
	// If backend stalls for 2 seconds, extrapolation must clamp cleanly near +320ms past last reported anchor.
	stalled := ph.Sample(t0.Add(2100*time.Millisecond), pb, false)
	if stalled > pb.PositionMS+380 {
		t.Fatalf("stalled extrapolation ran away: reported=%d got=%d", pb.PositionMS, stalled)
	}
	// Explicit seek backward snaps immediately.
	pb.PositionMS = 4_000
	if got := ph.Sample(t0.Add(2116*time.Millisecond), pb, false); got != 4_000 {
		t.Fatalf("backward seek should snap immediately: got=%d want=4000", got)
	}
	// Pause snaps immediately and freezes.
	pb.Status = domain.PlaybackPaused
	pb.PositionMS = 4_250
	if got := ph.Sample(t0.Add(2200*time.Millisecond), pb, false); got != 4_250 {
		t.Fatalf("paused sample = %d, want 4250", got)
	}
}

func TestBuildActiveLyricSpansSmoothTransition(t *testing.T) {
	bright := style.RGBA(30, 28, 26, 1.0)
	dim := style.RGBA(30, 28, 26, 0.40)

	// Word-timed YRC-style Japanese line.
	wordDoc := &domain.LyricDocument{
		Format: domain.LyricFormatWords,
		Lines: []domain.LyricLine{
			{
				StartMS: 10_000,
				EndMS:   12_000,
				Text:    "強がり言う",
				Words: []domain.LyricWord{
					{StartMS: 10_000, EndMS: 10_400, Text: "強"},
					{StartMS: 10_400, EndMS: 10_800, Text: "が"},
					{StartMS: 10_800, EndMS: 11_200, Text: "り"},
					{StartMS: 11_200, EndMS: 12_000, Text: "言う"},
				},
			},
		},
	}

	sStart := buildActiveLyricSpans(wordDoc, 0, 10_000, 180_000, bright, dim, false)
	sMid := buildActiveLyricSpans(wordDoc, 0, 10_200, 180_000, bright, dim, false)
	sWord4Mid := buildActiveLyricSpans(wordDoc, 0, 11_600, 180_000, bright, dim, false)
	sEnd := buildActiveLyricSpans(wordDoc, 0, 12_100, 180_000, bright, dim, false)

	// Stable per-rune span count across frames ensures mygo spanCache never re-shapes DirectWrite layout.
	if len(sStart) != 5 || len(sMid) != 5 || len(sWord4Mid) != 5 || len(sEnd) != 5 {
		t.Fatalf("expected fixed 5 per-rune spans across all frames, got %d/%d/%d/%d", len(sStart), len(sMid), len(sWord4Mid), len(sEnd))
	}
	// Mid-syllable alpha must be strictly between dim and bright (smooth glide, no hard binary snap).
	if style.Resolve(sMid[0].Style).TextColor().A <= dim.A || style.Resolve(sMid[0].Style).TextColor().A >= bright.A {
		t.Fatalf("expected smooth intermediate alpha mid-syllable for rune 0, got A=%d (dim=%d bright=%d)", style.Resolve(sMid[0].Style).TextColor().A, dim.A, bright.A)
	}
	// Multi-rune word "言う" at midpoint: first rune brighter than second rune, and both in smooth transition.
	if style.Resolve(sWord4Mid[3].Style).TextColor().A <= style.Resolve(sWord4Mid[4].Style).TextColor().A {
		t.Fatalf("expected multi-rune word feathered gradient (rune 3 A=%d > rune 4 A=%d)", style.Resolve(sWord4Mid[3].Style).TextColor().A, style.Resolve(sWord4Mid[4].Style).TextColor().A)
	}
	// Completed line reaches full bright alpha.
	if style.Resolve(sEnd[4].Style).TextColor().A != bright.A {
		t.Fatalf("expected final rune at line end to reach full bright alpha %d, got %d", bright.A, style.Resolve(sEnd[4].Style).TextColor().A)
	}

	// Standard line-timed LRC must also emit feathered per-rune transition.
	lrcDoc := &domain.LyricDocument{
		Format: domain.LyricFormatLRC,
		Lines: []domain.LyricLine{
			{StartMS: 5_000, EndMS: 9_000, Text: "白い雪が街に優しく積もる"},
		},
	}
	lrcSpans := buildActiveLyricSpans(lrcDoc, 0, 7_000, 180_000, bright, dim, false)
	if len(lrcSpans) != len([]rune(lrcDoc.Lines[0].Text)) {
		t.Fatalf("expected fixed per-rune LRC spans, got %d", len(lrcSpans))
	}
	hasIntermediate := false
	for _, sp := range lrcSpans {
		if style.Resolve(sp.Style).TextColor().A > dim.A && style.Resolve(sp.Style).TextColor().A < bright.A {
			hasIntermediate = true
			break
		}
	}
	if !hasIntermediate {
		t.Fatalf("expected feathered intermediate rune alpha in standard LRC sweep, spans=%+v", lrcSpans)
	}

	// Reduced motion returns single non-animated bright span.
	reducedSpans := buildActiveLyricSpans(wordDoc, 0, 10_200, 180_000, bright, dim, true)
	if len(reducedSpans) != 1 || style.Resolve(reducedSpans[0].Style).TextColor() != bright {
		t.Fatalf("reduced motion should return single bright span, got %+v", reducedSpans)
	}
}

func TestShellPlaylistDeleteNeedsSecondClick(t *testing.T) {
	var actions []domain.Action
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavPlaylists,
		Settings: domain.DefaultSettings(),
		Playlists: domain.PlaylistsState{
			Items: []domain.PlaylistSummary{
				{Playlist: domain.Playlist{ID: 7, Name: "夜行"}},
				{Playlist: domain.Playlist{ID: 8, Name: "清晨"}},
			},
			SelectedID: 7,
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	tt.Resize(1180, 1000)
	settleTransitions(tt)

	deletes := func() int {
		n := 0
		for _, a := range actions {
			if a.Kind == domain.ActionDeletePlaylist {
				n++
			}
		}
		return n
	}

	// First click only arms the button; it must not delete the playlist.
	if err := tt.Click("删除歌单"); err != nil {
		t.Fatalf("arm playlist delete failed: %v", err)
	}
	if !tt.HasText("确认删除歌单？") {
		t.Fatalf("expected armed confirm label after first click, texts=%q", tt.Texts())
	}
	if deletes() != 0 {
		t.Fatalf("first click must not delete, actions=%+v", actions)
	}

	// An arm that expired renders stale confirm text; clicking it must re-arm,
	// not execute, even though no frame was rendered since the deadline.
	shell.confirmActionUntil = time.Now().Add(-time.Second)
	if err := tt.Click("确认删除歌单？"); err != nil {
		t.Fatalf("click expired confirm failed: %v", err)
	}
	if deletes() != 0 {
		t.Fatalf("expired confirmation must not delete, actions=%+v", actions)
	}
	if shell.confirmActionKey != "btn-pl-delete-7" {
		t.Fatalf("expired confirm should re-arm the same button, got key=%q", shell.confirmActionKey)
	}

	// The re-armed second click finally deletes.
	if err := tt.Click("确认删除歌单？"); err != nil {
		t.Fatalf("confirm playlist delete failed: %v", err)
	}
	if deletes() != 1 {
		t.Fatalf("second click should delete exactly once, actions=%+v", actions)
	}

	// Switching selection must not inherit the arm of the previous playlist.
	state.Playlists.SelectedID = 8
	tt.Frame()
	if !tt.HasText("删除歌单") || tt.HasText("确认删除歌单？") {
		t.Fatalf("expected neutral delete label after switching playlist, texts=%q", tt.Texts())
	}
	if err := tt.Click("删除歌单"); err != nil {
		t.Fatalf("arm delete for second playlist failed: %v", err)
	}
	if deletes() != 1 {
		t.Fatalf("first click on another playlist must only arm, actions=%+v", actions)
	}
	if shell.confirmActionKey != "btn-pl-delete-8" {
		t.Fatalf("second playlist should arm its own key, got %q", shell.confirmActionKey)
	}
}

func TestShellSmartPlaylistCollapseStaysClosedForNewDraft(t *testing.T) {
	_, shell, tt := newTestShell(domain.Snapshot{
		Section:        domain.NavSmartPlaylists,
		Settings:       domain.DefaultSettings(),
		SmartPlaylists: domain.SmartPlaylistsState{SelectedID: -1},
	})
	settleTransitions(tt)
	if !shell.smartDraft.open || !tt.HasText("收起规则") {
		t.Fatalf("new draft should open the editor once, open=%v texts=%q", shell.smartDraft.open, tt.Texts())
	}
	if err := tt.Click("收起规则"); err != nil {
		t.Fatalf("collapse smart rule editor failed: %v", err)
	}
	tt.Frame()
	if shell.smartDraft.open {
		t.Fatal("collapsed editor must stay closed for a new draft (SelectedID=-1)")
	}
	if tt.HasText("实时命中") || !tt.HasText("编辑规则") {
		t.Fatalf("expected collapsed editor with edit affordance, texts=%q", tt.Texts())
	}
}

func TestShellLoopPointBDisabledUntilValid(t *testing.T) {
	track := domain.Track{Key: "local:1", SourceID: "local", ItemID: "1", Title: "风铃", DurationMS: 180000, Available: true}
	var actions []domain.Action
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavDiscover,
		Settings: domain.DefaultSettings(),
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPaused,
			Current:    &track,
			Queue:      []domain.Track{track},
			QueueIndex: 0,
			PositionMS: 30_000,
			DurationMS: 180_000,
			Volume:     0.8,
			RepeatMode: domain.RepeatOff,
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
	})
	if err := tt.Click("打开播放页"); err != nil {
		t.Fatalf("open now playing failed: %v", err)
	}
	settleTransitions(tt)
	if err := tt.Click("音效与复读"); err != nil {
		t.Fatalf("open tuning tab failed: %v", err)
	}
	settleTransitions(tt)

	hasLoopB := func() bool {
		for _, a := range actions {
			if a.Kind == domain.ActionSetLoopPointB {
				return true
			}
		}
		return false
	}

	if !tt.HasText("请先设置 A 点，B 需晚于 A") {
		t.Fatalf("expected hint when A is unset, texts=%q", tt.Texts())
	}
	_ = tt.Click("设 B") // disabled chip: no dispatch even if the hit lands.
	if hasLoopB() {
		t.Fatal("set B must not dispatch without an A point")
	}

	state.Playback.LoopASet = true
	state.Playback.LoopStartMS = 40_000 // A is set, but the playhead is still before it.
	tt.Frame()
	if !tt.HasText("B 需晚于 A，请先播放到 A 之后") {
		t.Fatalf("expected hint when playhead is before A, texts=%q", tt.Texts())
	}
	_ = tt.Click("设 B")
	if hasLoopB() {
		t.Fatal("set B must not dispatch while playhead is before A")
	}

	state.Playback.PositionMS = 60_000
	tt.Frame()
	if tt.HasText("请先设置 A 点") || tt.HasText("B 需晚于 A") {
		t.Fatalf("expected hint to disappear once B is valid, texts=%q", tt.Texts())
	}
	if err := tt.Click("设 B"); err != nil {
		t.Fatalf("set B click failed: %v", err)
	}
	if !hasLoopB() {
		t.Fatal("set B should dispatch once the playhead is after A")
	}
}

func TestShellHomeDigestFollowsStatsWindow(t *testing.T) {
	state, _, tt := newTestShell(domain.Snapshot{
		Section:       domain.NavHome,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{{Key: "local:1", SourceID: "local", ItemID: "1", Title: "风铃", Artist: "Haru", DurationMS: 180000, Available: true}},
		Stats:         domain.StatsReport{Window: domain.StatsWindow7Days, TotalListenMS: 3_600_000},
	})
	tt.Resize(1180, 1000)
	settleTransitions(tt)

	cases := []struct {
		window domain.StatsWindow
		label  string
	}{
		{domain.StatsWindow7Days, "近 7 天收听"},
		{domain.StatsWindow30Days, "近 30 天收听"},
		{domain.StatsWindowYear, "今年收听"},
		{domain.StatsWindowAll, "全部时间收听"},
	}
	for _, tc := range cases {
		state.Stats.Window = tc.window
		tt.Frame()
		if !tt.HasText(tc.label) {
			t.Fatalf("window %q should show digest label %q, texts=%q", tc.window, tc.label, tt.Texts())
		}
	}
}

func TestShellNowPlayingPlaylistPickerEscapeDismissesPickerFirst(t *testing.T) {
	track := domain.Track{
		Key:        "local:np-esc",
		SourceID:   "local",
		ItemID:     "np-esc",
		Title:      "夜色",
		Artist:     "Nomad",
		DurationMS: 180_000,
	}
	state, _, tt := newTestShell(domain.Snapshot{
		Section:        domain.NavDiscover,
		Settings:       domain.DefaultSettings(),
		NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPlaying,
			Current:    &track,
			PositionMS: 30_000,
			DurationMS: 180_000,
		},
	})
	tt.Resize(1160, 860)
	settleTransitions(tt)

	if err := tt.Click("加入歌单"); err != nil {
		t.Fatalf("open playlist picker failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("添加到歌单（加入后自动收藏入库）") {
		t.Fatalf("expected playlist picker to open: %q", tt.Texts())
	}

	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if !state.NowPlayingOpen {
		t.Fatal("first Escape should only dismiss the playlist picker, not the whole Now Playing page")
	}
	if tt.HasText("添加到歌单（加入后自动收藏入库）") || !tt.HasText("加入歌单") {
		t.Fatalf("expected picker collapsed after Escape: %q", tt.Texts())
	}

	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if state.NowPlayingOpen {
		t.Fatal("second Escape should close Now Playing")
	}
}

func TestShellNowPlayingPlaylistPickerClosesWhenTrackChanges(t *testing.T) {
	first := domain.Track{
		Key: "local:np-a", SourceID: "local", ItemID: "np-a",
		Title: "第一首", Artist: "A", DurationMS: 180_000,
	}
	second := domain.Track{
		Key: "local:np-b", SourceID: "local", ItemID: "np-b",
		Title: "第二首", Artist: "B", DurationMS: 180_000,
	}
	state, shell, tt := newTestShell(domain.Snapshot{
		Section:        domain.NavDiscover,
		Settings:       domain.DefaultSettings(),
		NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPlaying,
			Current:    &first,
			PositionMS: 30_000,
			DurationMS: 180_000,
		},
	})
	tt.Resize(1160, 860)
	settleTransitions(tt)

	if err := tt.Click("加入歌单"); err != nil {
		t.Fatalf("open playlist picker failed: %v", err)
	}
	shell.npNewPlaylistName = "草稿"
	shell.Refresh()
	tt.Frame()

	state.Playback.Current = &second
	tt.Frame()
	if shell.npPlaylistPickerOpen || shell.npNewPlaylistName != "" {
		t.Fatalf("picker should close and drop its draft on track change, open=%v name=%q", shell.npPlaylistPickerOpen, shell.npNewPlaylistName)
	}
	if tt.HasText("添加到歌单（加入后自动收藏入库）") || !tt.HasText("加入歌单") {
		t.Fatalf("expected picker collapsed after track change: %q", tt.Texts())
	}
}

func TestShellNowPlayingCollectedViewOpensTrackInspector(t *testing.T) {
	track := domain.Track{
		Key: "local:np-view", SourceID: "local", ItemID: "np-view",
		Title: "已入库的夜曲", Artist: "A", DurationMS: 180_000, Available: true,
	}
	var inspected domain.TrackKey
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:        domain.NavHome,
		Settings:       domain.DefaultSettings(),
		NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPlaying,
			Current:    &track,
			PositionMS: 30_000,
			DurationMS: 180_000,
		},
		TrackMeta: map[domain.TrackKey]domain.TrackUserSummary{track.Key: {InLibrary: true}},
	}, nil, func(a domain.Action) {
		if a.Kind == domain.ActionInspectTrack {
			inspected = a.TrackKey
		}
	})
	tt.Resize(1160, 900)
	settleTransitions(tt)

	if err := tt.Click("已收藏到曲库 · 查看"); err != nil {
		t.Fatalf("click collected view failed: %v", err)
	}
	tt.Frame()
	if state.Section != domain.NavLibrary {
		t.Fatalf("expected collect view to navigate to library, got %q", state.Section)
	}
	if inspected != track.Key {
		t.Fatalf("expected collect view to reveal the track inspector, got %q", inspected)
	}
}

func TestShellCommandPaletteQueryResetsOnExternalClose(t *testing.T) {
	state, shell, tt := newTestShell(domain.Snapshot{
		Section:  domain.NavHome,
		Settings: domain.DefaultSettings(),
	})
	tt.Resize(1180, 820)
	settleTransitions(tt)

	tt.Key(mygoui.Ctrl, mygoui.KeyK)
	tt.Frame()
	if !state.CommandPaletteOpen {
		t.Fatal("expected Ctrl+K to open the command palette")
	}
	shell.cmdQuery = "统计"
	shell.Refresh()
	tt.Frame()
	if !tt.HasText("前往：听歌统计") {
		t.Fatalf("expected query to filter palette items: %q", tt.Texts())
	}

	// Ctrl+K toggles the palette closed, which is not the Esc/dismiss path.
	tt.Key(mygoui.Ctrl, mygoui.KeyK)
	tt.Frame()
	if state.CommandPaletteOpen {
		t.Fatal("expected second Ctrl+K to close the palette")
	}
	if shell.cmdQuery != "" {
		t.Fatalf("closing the palette outside Esc must clear the query, got %q", shell.cmdQuery)
	}

	tt.Key(mygoui.Ctrl, mygoui.KeyK)
	tt.Frame()
	if shell.cmdQuery != "" || !tt.HasText("前往：听歌统计") {
		t.Fatalf("reopened palette should start from an empty query: %q", tt.Texts())
	}
}

func TestShellRelinkSearchFocusAndDraftReset(t *testing.T) {
	oldTrack := domain.Track{
		Key: "local:relink-old", SourceID: "local", ItemID: "relink-old",
		Title: "旧曲", Artist: "A", DurationMS: 120_000,
	}
	candidate := domain.Track{
		Key: "local:relink-new", SourceID: "local", ItemID: "relink-new",
		Title: "新曲", Artist: "B", DurationMS: 120_000,
	}
	relink := func() *domain.RelinkState {
		return &domain.RelinkState{
			OldTrack:   oldTrack,
			Query:      "旧曲",
			Candidates: []domain.Track{candidate},
		}
	}
	state, shell, tt := newTestShell(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{oldTrack},
		Relink:        relink(),
	})
	tt.Resize(1180, 900)
	settleTransitions(tt)

	if !shell.relinkFocus {
		t.Fatal("relink search field should receive focus when the dialog opens")
	}
	if shell.relinkQueryDraft != "旧曲" {
		t.Fatalf("expected host query in draft, got %q", shell.relinkQueryDraft)
	}

	shell.relinkQueryDraft = "残留草稿"

	shell.Refresh()
	state.Relink = nil
	tt.Frame()
	if shell.relinkQueryKey != "" || shell.relinkFocus {
		t.Fatalf("closing relink should reset key/focus, key=%q focus=%v", shell.relinkQueryKey, shell.relinkFocus)
	}

	state.Relink = relink()
	tt.Frame()
	if shell.relinkQueryDraft != "旧曲" {
		t.Fatalf("reopening the same track should not reuse a stale draft, got %q", shell.relinkQueryDraft)
	}
}

func TestShellSmartDraftResetsWhenLastPlaylistDeleted(t *testing.T) {
	state, shell, tt := newTestShell(domain.Snapshot{
		Section:  domain.NavSmartPlaylists,
		Settings: domain.DefaultSettings(),
		SmartPlaylists: domain.SmartPlaylistsState{
			Items: []domain.SmartPlaylist{{
				ID:       7,
				Name:     "夜听",
				RuleJSON: `{"schema_version":1,"logic":"all","conditions":[{"field":"liked","op":"is_true"}]}`,
				SortBy:   "added_at",
				SortDir:  "desc",
			}},
			SelectedID: 7,
		},
	})
	tt.Resize(1180, 900)
	settleTransitions(tt)
	if shell.smartDraft.id != 7 || shell.smartDraft.loadedID != 7 {
		t.Fatalf("expected saved playlist loaded into draft, id=%d loaded=%d", shell.smartDraft.id, shell.smartDraft.loadedID)
	}

	// Deleting the last saved playlist makes the host publish no items and SelectedID 0.
	state.SmartPlaylists = domain.SmartPlaylistsState{}
	tt.Frame()
	if shell.smartDraft.id != 0 || shell.smartDraft.loadedID != -1 {
		t.Fatalf("deleted playlist must reset the draft, id=%d loaded=%d", shell.smartDraft.id, shell.smartDraft.loadedID)
	}
	if shell.smartDraft.open {
		t.Fatal("deleting a playlist should not pop the rule editor open")
	}
	if shell.smartDraft.name != "新建智能歌单" {
		t.Fatalf("expected a fresh draft name, got %q", shell.smartDraft.name)
	}
}

func TestShellTagCreateRequiresName(t *testing.T) {
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavTags,
		Settings: domain.DefaultSettings(),
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 900)
	settleTransitions(tt)

	_ = tt.Click("新建标签")
	if len(actions) != 0 {
		t.Fatalf("empty name must leave create disabled, actions=%+v", actions)
	}
	if err := tt.Click("新标签名称"); err != nil {
		t.Fatalf("focus tag name input: %v", err)
	}
	tt.Type("mood/night")
	tt.Frame()
	if err := tt.Click("新建标签"); err != nil {
		t.Fatalf("create tag after typing failed: %v", err)
	}
	if len(actions) != 1 || actions[0].Kind != domain.ActionCreateTag || actions[0].StringValue != "mood/night" {
		t.Fatalf("unexpected create actions: %+v", actions)
	}
}

func TestShellTransportDisabledWithoutCurrentTrack(t *testing.T) {
	track := domain.Track{Key: "local:quiet", SourceID: "local", ItemID: "quiet", Title: "静默", DurationMS: 90_000}
	var actions []domain.Action
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavLibrary,
		Settings: domain.DefaultSettings(),
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 900)
	settleTransitions(tt)

	if !tt.HasText("暂无曲目可播放") {
		t.Fatalf("expected empty-queue transport label, texts=%q", tt.Texts())
	}
	_ = tt.Click("暂无曲目可播放")
	if len(actions) != 0 {
		t.Fatalf("transport must not dispatch without a current track, actions=%+v", actions)
	}

	state.Playback.Current = &track
	state.Playback.Status = domain.PlaybackPaused
	tt.Frame()
	if tt.HasText("暂无曲目可播放") {
		t.Fatalf("transport should re-enable once a track exists, texts=%q", tt.Texts())
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatalf("click enabled play: %v", err)
	}
	if len(actions) != 1 || actions[0].Kind != domain.ActionTogglePlayPause {
		t.Fatalf("expected play dispatch, actions=%+v", actions)
	}
}

func TestShellQueueDrawerBlocksBackgroundControls(t *testing.T) {
	track := domain.Track{Key: "local:q", SourceID: "local", ItemID: "q", Title: "队列曲", DurationMS: 60_000}
	var actions []domain.Action
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavDiscover,
		Settings: domain.DefaultSettings(),
		Playback: domain.PlaybackSnapshot{
			Status:  domain.PlaybackPaused,
			Current: &track,
			Queue:   []domain.Track{track},
		},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 900)
	settleTransitions(tt)

	state.QueueOpen = true
	tt.Frame()
	if err := tt.Click("搜索曲库与插件"); err == nil {
		t.Fatal("discover search must be unreachable behind the queue scrim")
	}
	if err := tt.Click("歌曲"); err == nil {
		t.Fatal("sidebar navigation must be unreachable behind the queue scrim")
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatalf("player bar should stay clickable beside the drawer: %v", err)
	}
	found := false
	for _, a := range actions {
		if a.Kind == domain.ActionTogglePlayPause {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected player bar play dispatch while queue open, actions=%+v", actions)
	}
}

func TestShellEmptyDiscoverSearchClearsStaleResults(t *testing.T) {
	old := domain.Track{Key: "local:old", SourceID: "local", ItemID: "old", Title: "旧查询结果", DurationMS: 60_000}
	var actions []domain.Action
	var state *domain.Snapshot
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavDiscover,
		Settings: domain.DefaultSettings(),
		Search: domain.SearchState{
			Query:  "旧查询",
			Kind:   domain.CatalogTrack,
			Tracks: []domain.Track{old},
		},
	}, nil, func(a domain.Action) {
		actions = append(actions, a)
		if a.Kind == domain.ActionRunSearch {
			state.Search = domain.SearchState{Query: a.StringValue, SourceID: a.PluginID, Kind: a.CatalogKind}
		}
	})
	tt.Resize(1180, 900)
	settleTransitions(tt)
	if err := tt.Click("搜索曲库与插件"); err != nil {
		t.Fatalf("focus discover search: %v", err)
	}
	tt.Key(0, mygoui.KeyEnter)
	tt.Frame()
	if len(actions) < 2 || actions[0].Kind != domain.ActionNavigate || actions[1].Kind != domain.ActionRunSearch {
		t.Fatalf("empty submit must navigate and clear search, actions=%+v", actions)
	}
	if q := actions[1].StringValue; q != "" {
		t.Fatalf("empty discover query must dispatch an empty search, got %q", q)
	}
	if state.Search.Query != "" || len(state.Search.Tracks) != 0 {
		t.Fatalf("stale search state survived empty submit: %+v", state.Search)
	}
	if tt.HasText("旧查询结果") {
		t.Fatalf("stale result still rendered: %q", tt.Texts())
	}
}

func TestShellSearchFieldLivesInDiscover(t *testing.T) {
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavLibrary,
		Settings: domain.DefaultSettings(),
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 900)
	tt.Frame()

	if err := tt.Click("搜索曲库与插件"); err == nil {
		t.Fatal("search field must not live in the sidebar anymore")
	}

	if err := tt.Click("发现"); err != nil {
		t.Fatalf("navigate discover failed: %v", err)
	}
	settleTransitions(tt)
	if err := tt.Click("搜索曲库与插件"); err != nil {
		t.Fatalf("focus discover search field failed: %v", err)
	}
	tt.Type("夜雨")
	tt.Key(0, mygoui.KeyEnter)
	settleTransitions(tt)

	navIdx := -1
	for i := range actions {
		if actions[i].Kind == domain.ActionNavigate && actions[i].Section == domain.NavSearch {
			navIdx = i
			break
		}
	}
	if navIdx < 0 || navIdx+1 >= len(actions) || actions[navIdx+1].Kind != domain.ActionRunSearch {
		t.Fatalf("discover search submit actions = %+v", actions)
	}
	if actions[navIdx+1].StringValue != "夜雨" {
		t.Fatalf("search query = %q", actions[navIdx+1].StringValue)
	}
}

func TestShellDiscoverTrackArtistAlbumLinksOpenCollections(t *testing.T) {
	manifest := domain.PluginManifest{
		SchemaVersion: 1,
		ID:            "plug",
		Name:          "Plug",
		Version:       "1.0.0",
		Main:          "index.js",
		Capabilities:  []domain.PluginCapability{domain.CapBrowse},
	}
	tr := domain.Track{
		Key:        "plug:1",
		SourceID:   "plug",
		ItemID:     "1",
		Title:      "Night Rain",
		Artist:     "Aoi",
		Album:      "Quiet",
		DurationMS: 205_000,
		Available:  true,
		ExtraJSON:  `{"albumId":"al-1","artists":[{"id":"ar-a","name":"Aoi"}]}`,
	}
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavDiscover,
		Settings: domain.DefaultSettings(),
		Plugins:  []domain.PluginInfo{{Manifest: manifest, Enabled: true, Loaded: true}},
		Discover: domain.DiscoverState{
			SourceID: "plug",
			Page:     domain.BrowsePage{SourceID: "plug", Title: "发现", Tracks: []domain.Track{tr}},
		},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 1200)
	tt.Frame()

	if !tt.HasText("Aoi") || !tt.HasText("Quiet") {
		t.Fatalf("discover track row missing metadata: %q", tt.Texts())
	}
	if err := tt.Click("打开艺人 Aoi"); err != nil {
		t.Fatalf("click artist link failed: %v", err)
	}
	if err := tt.Click("打开专辑 Quiet"); err != nil {
		t.Fatalf("click album link failed: %v", err)
	}

	var artist, album *domain.Action
	for i := range actions {
		a := actions[i]
		if a.Kind == domain.ActionPlayTrackList {
			t.Fatalf("artist/album link click must not start playback: %+v", actions)
		}
		if a.Kind != domain.ActionOpenCollection || a.Collection == nil {
			continue
		}
		switch a.Collection.Kind {
		case domain.CatalogArtist:
			artist = &a
		case domain.CatalogAlbum:
			album = &a
		}
	}
	if artist == nil || artist.Collection.ID != "ar-a" || artist.Collection.Title != "Aoi" {
		t.Fatalf("artist collection action = %+v", artist)
	}
	if album == nil || album.Collection.ID != "al-1" || album.Collection.Title != "Quiet" {
		t.Fatalf("album collection action = %+v", album)
	}
}

func TestShellTagFilterEmptyStateAvoidsFolderHero(t *testing.T) {
	_, _, tt := newTestShell(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryFilter: domain.LibraryFilter{AllTagIDs: []int64{42}},
	})
	tt.Resize(1180, 900)
	settleTransitions(tt)
	if tt.HasText("添加本地音乐") {
		t.Fatalf("tag-filtered empty library must not prompt for a folder: %q", tt.Texts())
	}
}

func TestShellLoopAAtZeroCountsAsSet(t *testing.T) {
	track := domain.Track{Key: "local:a0", SourceID: "local", ItemID: "a0", Title: "起点", DurationMS: 120_000, Available: true}
	_, _, tt := newTestShell(domain.Snapshot{
		Section:        domain.NavDiscover,
		Settings:       domain.DefaultSettings(),
		NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{
			Status:      domain.PlaybackPaused,
			Current:     &track,
			Queue:       []domain.Track{track},
			PositionMS:  0,
			DurationMS:  120_000,
			LoopASet:    true,
			LoopStartMS: 0,
		},
	})
	tt.Resize(1180, 900)
	settleTransitions(tt)
	if err := tt.Click("音效与复读"); err != nil {
		t.Fatalf("open tuning tab: %v", err)
	}
	settleTransitions(tt)

	if !tt.HasText("B 需晚于 A，请先播放到 A 之后") {
		t.Fatalf("A at 0:00 must count as set, texts=%q", tt.Texts())
	}
	if tt.HasText("请先设置 A 点，B 需晚于 A") {
		t.Fatal("A at 0:00 must not be reported as unset")
	}
	if !tt.HasText("A 0:00") {
		t.Fatalf("expected A readout at 0:00, texts=%q", tt.Texts())
	}
	if !tt.HasText("清除 AB") {
		t.Fatalf("expected clear-loop action for A at 0:00, texts=%q", tt.Texts())
	}
}

func selectSettingsTab(t *testing.T, tt *snapshotTester, tab string) {
	t.Helper()
	if err := tt.Click("设置分类：" + tab); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestLibraryCoverAppearsAfterLookupAndReentry(t *testing.T) {
	tr := domain.Track{Key: "local:art", SourceID: "local", Title: "封面回填测试", Artist: "测试艺人", Available: true}
	media := stubWallpaperMedia{bitmaps: map[string]*mygoui.Bitmap{"resolved.png": solidBitmap(color.RGBA{R: 224, G: 66, B: 56, A: 255})}}
	state, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavLibrary, Settings: domain.DefaultSettings(), LibraryTracks: []domain.Track{tr}}, media, nil)
	tt.Resize(860, 660)
	check := func(want bool) {
		t.Helper()
		tt.Frame()
		settleTransitions(tt)
		r, ok := tt.Find(tr.Title)
		if !ok {
			t.Fatal("missing row")
		}
		n := countPixelsIn(tt.Image(), int(r.X), int(r.Y), 64, int(r.H), isCoverRed)
		if (n > 300) != want {
			t.Fatalf("cover=%t red pixels=%d rect=%+v", want, n, r)
		}
	}
	check(false)
	tr.CoverRef = "resolved.png"
	state.LibraryTracks = []domain.Track{tr}
	check(true)
	state.Section = domain.NavSettings
	tt.Frame()
	tt.Frame()
	state.Section = domain.NavLibrary
	check(true)
}

func TestLibraryCoverStaysVisibleOnHoverAndSelection(t *testing.T) {
	tracks := []domain.Track{
		{Key: "local:first", Title: "第一首", Available: true, CoverRef: "red.png"},
		{Key: "local:second", Title: "第二首", Available: true, CoverRef: "red.png"},
	}
	media := stubWallpaperMedia{bitmaps: map[string]*mygoui.Bitmap{"red.png": solidBitmap(color.RGBA{R: 224, G: 66, B: 56, A: 255})}}
	played := -1
	_, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section: domain.NavLibrary, Settings: domain.DefaultSettings(), LibraryTracks: tracks,
	}, media, func(a domain.Action) {
		if a.Kind == domain.ActionPlayLibraryIndex {
			played = a.Index
		}
	})
	tt.Resize(1160, 800)
	settleTransitions(tt)
	check := func(stage string, index int) {
		t.Helper()
		tt.Frame()
		r, ok := tt.Find(tracks[index].Title)
		if !ok || countPixelsIn(tt.Image(), int(r.X), int(r.Y), 64, int(r.H), isCoverRed) < 300 {
			t.Fatalf("%s: missing artwork on row %d", stage, index)
		}
	}
	check("initial", 0)
	r, _ := tt.Find(tracks[0].Title)
	tt.MoveTo(mygoui.Point{X: r.X + 100, Y: r.Y + r.H/2})
	check("hover", 0)
	if !tt.HasText("更多操作 " + tracks[0].Title) {
		t.Fatal("hover must still reveal row actions")
	}
	tt.ClickAt(mygoui.Point{X: r.X + 32, Y: r.Y + r.H/2})
	if played != 0 {
		t.Fatalf("cover click played index %d", played)
	}
	tt.MoveTo(mygoui.Point{X: 0, Y: 0})
	check("selected", 0)
	tt.Key(0, mygoui.KeyDown)
	if shell.librarySelected != 1 {
		t.Fatalf("keyboard selected index %d", shell.librarySelected)
	}
	check("keyboard selection", 1)
}

func TestShellLyricCreditsOnPlaybackAndDesktop(t *testing.T) {
	tr := domain.Track{Key: "mock:1", Title: "Instrumental"}
	state, _, tt := newTestShell(domain.Snapshot{
		Settings: domain.DefaultSettings(), NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{Current: &tr, Status: domain.PlaybackPaused},
	})
	view := NewLyricsOverlayView(func() domain.Snapshot { return *state }, nil, nil)
	desktop := &snapshotTester{mygoui.NewTester(view.View, 760, 152), view.Refresh, view.Refresh}
	credit := lyrics.Parse(source.LyricPayload{RawLRC: `{"t":-1,"c":[{"tx":"作曲: "},{"tx":"Test Artist"}]}`}, tr.Key)
	if credit == nil {
		t.Fatal("missing parsed credit")
	}
	for _, doc := range []*domain.LyricDocument{credit, nil, credit} {
		state.CurrentLyrics = doc
		tt.Frame()
		desktop.Frame()
		for _, screen := range []*snapshotTester{tt, desktop} {
			if screen.HasText(`"tx"`) || screen.HasText("作曲: Test Artist") != (doc != nil) {
				t.Fatalf("unexpected lyric credit: %q", screen.Texts())
			}
		}
	}
}
