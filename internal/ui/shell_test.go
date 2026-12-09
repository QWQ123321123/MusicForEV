package ui

import (
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func newTestShell(initial domain.Snapshot) (*domain.Snapshot, *mygoui.Tester) {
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
			case domain.ActionSetNowPlayingOpen:
				state.NowPlayingOpen = action.BoolValue
			case domain.ActionToggleNowPlaying:
				state.NowPlayingOpen = !state.NowPlayingOpen
			case domain.ActionDismissNotice:
				state.StatusNotice = ""
			}
		},
	)
	return &state, mygoui.NewTester(shell.View, 1120, 720)
}

func TestShellNavigationAndSettingsControls(t *testing.T) {
	state, tt := newTestShell(domain.Snapshot{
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
	tt.Frame()
	if state.StatusNotice != "" || tt.HasText("测试回退提示") {
		t.Fatalf("notice should disappear after dismiss: state=%q", state.StatusNotice)
	}

	if err := tt.Click("智能歌单"); err != nil {
		t.Fatalf("navigate smart playlists failed: %v", err)
	}
	if state.Section != domain.NavSmartPlaylists || !tt.HasText("SMART PLAYLISTS") {
		t.Fatalf("expected smart playlists view, got section=%q", state.Section)
	}

	if err := tt.Click("外观与设置"); err != nil {
		t.Fatalf("navigate settings failed: %v", err)
	}
	if !tt.HasText(`D:\MusicForEV\data`) {
		t.Fatalf("expected storage path rendered in settings, texts=%q", tt.Texts())
	}

	if err := tt.Click("墨韵深色"); err != nil {
		t.Fatalf("select dark mode failed: %v", err)
	}
	if state.Settings.ThemeMode != domain.ThemeModeDark || !tt.HasText("墨韵深色") {
		t.Fatalf("expected dark theme mode, got %q", state.Settings.ThemeMode)
	}

	if err := tt.Click("直接退出"); err != nil {
		t.Fatalf("select quit close action failed: %v", err)
	}
	if state.Settings.CloseAction != domain.CloseActionQuit {
		t.Fatalf("expected quit close action, got %q", state.Settings.CloseAction)
	}
}

func TestShellNowPlayingOverlayDisappearAndReturnAndShortcuts(t *testing.T) {
	state, tt := newTestShell(domain.Snapshot{
		Section:  domain.NavDiscover,
		Settings: domain.DefaultSettings(),
	})

	// Open overlay by clicking the bottom track area.
	if err := tt.Click("展开正在播放"); err != nil {
		t.Fatalf("open now playing failed: %v", err)
	}
	tt.Frame()
	if !state.NowPlayingOpen || !tt.HasText("NOW PLAYING · vinyl") {
		t.Fatalf("expected now playing overlay visible, state=%+v", state)
	}

	// Dismiss via close button and verify removal across an extra frame.
	if err := tt.Click("收起正在播放"); err != nil {
		t.Fatalf("close now playing failed: %v", err)
	}
	tt.Frame()
	if state.NowPlayingOpen || tt.HasText("NOW PLAYING · vinyl") {
		t.Fatal("expected now playing overlay removed after clicking close")
	}

	// Re-open via trailing button and dismiss via Escape shortcut.
	if err := tt.Click("打开播放页"); err != nil {
		t.Fatalf("re-open now playing failed: %v", err)
	}
	tt.Frame()
	if !state.NowPlayingOpen {
		t.Fatal("expected now playing overlay to reappear")
	}
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if state.NowPlayingOpen {
		t.Fatal("expected Escape to dismiss now playing overlay")
	}

	// Ctrl+, jumps straight to settings.
	tt.Key(mygoui.Ctrl, mygoui.KeyComma)
	tt.Frame()
	if state.Section != domain.NavSettings {
		t.Fatalf("expected Ctrl+, to navigate to settings, got %q", state.Section)
	}
}
