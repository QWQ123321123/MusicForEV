package ui

import (
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func newTestShell(initial domain.Snapshot) (*domain.Snapshot, *Shell, *mygoui.Tester) {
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
			case domain.ActionSetNowPlayingOpen:
				state.NowPlayingOpen = action.BoolValue
			case domain.ActionToggleNowPlaying:
				state.NowPlayingOpen = !state.NowPlayingOpen
			case domain.ActionDismissNotice:
				state.StatusNotice = ""
			}
		},
	)
	return &state, shell, mygoui.NewTester(shell.View, 1120, 720)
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

	// Ctrl+, jumps straight to settings.
	tt.Key(mygoui.Ctrl, mygoui.KeyComma)
	settleTransitions(tt)
	if state.Section != domain.NavSettings {
		t.Fatalf("expected Ctrl+, to navigate to settings, got %q", state.Section)
	}
}
