package ui

import (
	"strings"
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func TestMiniPlayerControlsAndReappearance(t *testing.T) {
	snap := domain.Snapshot{Settings: domain.DefaultSettings()}
	snap.Settings.ReducedMotion = true
	var last domain.Action
	closed := 0
	visible := mygoui.NewSignal(true)
	shell := NewShell(func() domain.Snapshot { return snap }, func(a domain.Action) { last = a }, nil)
	tt := mygoui.NewTester(func() {
		mygoui.Show(visible, func() {
			shell.MiniPlayerView(func() { closed++ })
		})
	}, MiniPlayerWidth, MiniPlayerHeight)
	defer checkViewBindings(t, tt)
	if !tt.HasText("未在播放") {
		t.Fatal(tt.Texts())
	}
	_ = tt.Click("小窗下一首")
	if last.Kind != "" {
		t.Fatal("empty queue must disable controls")
	}
	snap.Playback = domain.PlaybackSnapshot{Current: &domain.Track{Key: "local:a", Title: strings.Repeat("长歌名", 40), Artist: strings.Repeat("乐队", 50)}, Status: domain.PlaybackPlaying, CanSkip: true, PositionMS: 61000, DurationMS: 210000}
	shell.Refresh()
	tt.Frame()
	if !tt.HasText("1:01 / 3:30") {
		t.Fatal(tt.Texts())
	}
	for _, tc := range []struct {
		label string
		kind  domain.ActionKind
	}{
		{"小窗上一首", domain.ActionPrevTrack}, {"小窗暂停", domain.ActionTogglePlayPause}, {"小窗下一首", domain.ActionNextTrack},
	} {
		r, ok := tt.Find(tc.label)
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > MiniPlayerWidth || r.Y+r.H > MiniPlayerHeight {
			t.Fatalf("%s outside window: %+v", tc.label, r)
		}
		if err := tt.Click(tc.label); err != nil || last.Kind != tc.kind {
			t.Fatalf("%s: %v, got %s", tc.label, err, last.Kind)
		}
	}
	if err := tt.Click("关闭切歌小窗"); err != nil || closed != 1 {
		t.Fatalf("dismiss: %v %d", err, closed)
	}
	visible.Set(false)
	tt.Frame()
	tt.Frame()
	tt.Key(0, mygoui.KeyEscape)
	if closed != 1 {
		t.Fatal("hidden shortcut still active")
	}
	snap.Playback.Status = domain.PlaybackPaused
	snap.Playback.Current = &domain.Track{Key: "local:b", Title: "第二首", Artist: "另一位歌手"}
	snap.Settings.ThemeMode = domain.ThemeModeDark
	visible.Set(true)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("第二首") || !tt.HasText("另一位歌手") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("小窗播放"); err != nil || last.Kind != domain.ActionTogglePlayPause {
		t.Fatalf("resume: %v %+v", err, last)
	}
	tt.Key(0, mygoui.KeyEscape)
	if closed != 2 {
		t.Fatalf("escape after reappearance: %d", closed)
	}
	snap.Playback.CanSkip = false
	shell.Refresh()
	tt.Frame()
	last = domain.Action{}
	_ = tt.Click("小窗下一首")
	if last.Kind != "" {
		t.Fatal("end of queue still dispatched next")
	}
	snap.Playback.LoadError = "unavailable"
	shell.Refresh()
	tt.Frame()
	if !tt.HasText("播放失败") {
		t.Fatal(tt.Texts())
	}
}

func TestMiniPlayerSettingsAndPalette(t *testing.T) {
	snap := domain.Snapshot{Settings: domain.DefaultSettings()}
	s := NewShell(func() domain.Snapshot { return snap }, func(a domain.Action) {
		if a.Kind == domain.ActionSetMiniPlayerMode {
			snap.Settings.MiniPlayerMode = domain.MiniPlayerMode(a.StringValue)
		}
	}, nil)
	tt := mygoui.NewTester(func() {
		tok := resolveTokens(nil, snap.Settings, false)
		applyUITheme(tok)
		s.renderPlaybackSettingsCard(tok, resolvePalette(tok, false, false), newMotionProfile(true), snap)
	}, 680, 800)
	for _, tc := range []struct {
		label string
		mode  domain.MiniPlayerMode
	}{
		{"切歌时显示", domain.MiniPlayerAuto}, {"常驻", domain.MiniPlayerPinned}, {"关闭", domain.MiniPlayerOff},
	} {
		if err := tt.Click(tc.label); err != nil || snap.Settings.MiniPlayerMode != tc.mode {
			t.Fatalf("%s: %v, mode=%q", tc.label, err, snap.Settings.MiniPlayerMode)
		}
	}
	for _, mode := range []domain.MiniPlayerMode{domain.MiniPlayerPinned, domain.MiniPlayerOff} {
		for _, cmd := range s.buildCommandPaletteItems(snap) {
			if cmd.id == "cmd-mini-player" {
				cmd.run()
				break
			}
		}
		if snap.Settings.MiniPlayerMode != mode {
			t.Fatalf("palette mode=%q", snap.Settings.MiniPlayerMode)
		}
	}
}
