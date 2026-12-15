package ui

import (
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func TestPlaybackTicksPreserveSearchAndUpdateTime(t *testing.T) {
	tr := domain.Track{Key: "local:one", Title: "第一首", DurationMS: 180000}
	snap := domain.Snapshot{Section: domain.NavDiscover, Settings: domain.DefaultSettings(), Playback: domain.PlaybackSnapshot{Current: &tr, Queue: []domain.Track{tr}, Status: domain.PlaybackPlaying, DurationMS: tr.DurationMS}}
	reads := 0
	shell := NewShell(func() domain.Snapshot { reads++; return snap }, func(domain.Action) {}, nil)
	tt := mygoui.NewTester(shell.View, 1120, 800)
	defer checkViewBindings(t, tt)
	if err := tt.Click("搜索曲库与插件"); err != nil {
		t.Fatal(err)
	}
	tt.Type("夜")
	tt.Frame()
	before := reads
	for i := 1; i <= 3; i++ {
		pb := snap.Playback.Clone()
		pb.PositionMS = int64(i) * 1000
		pb.Energy = float32(i) / 10
		pb.BufferedRatio = float64(i) / 10
		snap.Playback = pb
		shell.PlaybackChanged(pb)
		tt.Frame()
	}
	if reads != before || !tt.Focused("搜索曲库与插件") || !tt.HasText("0:03") {
		t.Fatalf("clock tick rebuilt the view or lost focus/time: reads %d -> %d, focus=%v, %v", before, reads, tt.Focused("搜索曲库与插件"), tt.Texts())
	}
	tt.Type("雨")
	if shell.searchQuery != "夜雨" {
		t.Fatalf("lost search edit: %q", shell.searchQuery)
	}
	next := domain.Track{Key: "local:two", Title: "第二首"}
	snap.Playback.Current = &next
	snap.Playback.PositionMS = 0
	shell.PlaybackChanged(snap.Playback)
	tt.Frame()
	if !tt.HasText("第二首") {
		t.Fatal("track change did not update the player bar")
	}
}

func TestDesktopLyricsClockAndPause(t *testing.T) {
	tr := domain.Track{Key: "local:lyrics", Title: "夜航"}
	snap := domain.Snapshot{Settings: domain.DefaultSettings(), Playback: domain.PlaybackSnapshot{Current: &tr, Status: domain.PlaybackPlaying, DurationMS: 90000}, CurrentLyrics: &domain.LyricDocument{TrackKey: tr.Key, Format: domain.LyricFormatLRC, Lines: []domain.LyricLine{{StartMS: 0, Text: "第一行"}, {StartMS: 2000, Text: "第二行"}}}}
	snap.Settings.LyricOverlaySingleLine = true
	snap.Settings.LyricOverlayLocked = true
	view := NewLyricsOverlayView(func() domain.Snapshot { return snap }, func(domain.Action) {}, nil)
	tt := mygoui.NewTester(view.View, 760, 152)
	defer checkViewBindings(t, tt)
	if !tt.HasText("第一行") {
		t.Fatal(tt.Texts())
	}
	snap.Playback.PositionMS = 2300
	view.PlaybackChanged(snap.Playback)
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("第二行") || tt.HasText("第一行") {
		t.Fatalf("line did not advance: %v", tt.Texts())
	}
	snap.Playback.Status = domain.PlaybackPaused
	view.PlaybackChanged(snap.Playback)
	for range 12 {
		tt.Advance(100 * time.Millisecond)
	}
	if tt.FrameRequested() {
		t.Fatal("paused lyrics still requested animation frames")
	}
}

func TestVolumeSliderSurvivesPlaybackUpdates(t *testing.T) {
	snap := domain.Snapshot{Section: domain.NavDiscover, Settings: domain.DefaultSettings(), Playback: domain.PlaybackSnapshot{Volume: 0.5}}
	var changes []float64
	shell := NewShell(func() domain.Snapshot { return snap }, func(a domain.Action) {
		if a.Kind == domain.ActionSetVolume {
			changes = append(changes, a.FloatValue)
			snap.Playback.Volume = a.FloatValue
		}
	}, nil)
	tt := mygoui.NewTester(shell.View, 1120, 800)
	defer checkViewBindings(t, tt)
	r, ok := tt.Find("音量")
	if !ok {
		t.Fatal("volume slider not found")
	}
	at := func(f float32) mygoui.Point { return mygoui.Point{X: r.X + r.W*f, Y: r.Y + r.H/2} }
	tt.Press(at(0.2), 0)
	tt.Frame()
	shell.PlaybackChanged(snap.Playback)
	tt.Frame()
	tt.MoveTo(at(0.8))
	tt.Frame()
	tt.Release(at(0.8))
	tt.Frame()
	if len(changes) < 2 || changes[0] > 0.35 || changes[len(changes)-1] < 0.65 {
		t.Fatalf("drag lost during volume update: %v", changes)
	}
	if shell.sliderHeld || shell.playback.Volume != snap.Playback.Volume {
		t.Fatal("release did not restore snapshot updates")
	}
}

func checkViewBindings(t *testing.T, tt *mygoui.Tester) {
	t.Helper()
	if reads := tt.Untracked(); len(reads) != 0 {
		t.Errorf("untracked signal reads: %v", reads)
	}
	if effects := tt.StaticEffects(); len(effects) != 0 {
		t.Errorf("effects without subscriptions: %v", effects)
	}
}
