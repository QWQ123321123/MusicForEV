package ui

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func TestSharedButtonFeedbackIsLocal(t *testing.T) {
	for _, mode := range []domain.ThemeMode{domain.ThemeModeLight, domain.ThemeModeDark} {
		t.Run(string(mode), func(t *testing.T) {
			settings := domain.DefaultSettings()
			settings.ThemeMode = mode
			tok := resolveTokens(nil, settings, false)
			pal := resolvePalette(tok, false, false)
			mp := newMotionProfile(mode == domain.ThemeModeDark)
			shell := &Shell{}
			tt := mygoui.NewTester(func() {
				mygoui.Row().Style(style.Background(toColor(pal.playerBarBg))).Children(func() {
					for _, key := range []string{"first", "second"} {
						shell.renderSVGIconButton(tok, pal, mp, key, iconQueue, key, 48, 16, false, func() {})
					}
				})
			}, 140, 64)
			defer tt.Close()
			defer checkViewBindings(t, tt)
			tt.Advance(time.Second)
			a, okA := tt.Find("first")
			b, okB := tt.Find("second")
			if !okA || !okB {
				t.Fatal("buttons not mounted")
			}
			// Sample the background clear of the glyph and rounded corners.
			sample := func() (color.RGBA, color.RGBA) {
				tt.Advance(time.Second)
				img := tt.Image()
				return img.RGBAAt(int(a.Center().X)-15, int(a.Center().Y)), img.RGBAAt(int(b.Center().X)-15, int(b.Center().Y))
			}
			tt.MoveTo(mygoui.Point{X: 120, Y: 55})
			idle, other := sample()
			tt.MoveTo(a.Center())
			tt.Advance(32 * time.Millisecond)
			between := tt.Image().RGBAAt(int(a.Center().X)-15, int(a.Center().Y))
			hover, untouched := sample()
			if between == idle || between == hover {
				t.Fatalf("hover skipped intermediate color: %v -> %v -> %v", idle, between, hover)
			}
			tt.Press(a.Center(), 0)
			pressed, stillIdle := sample()
			tt.Release(a.Center())
			tt.MoveTo(b.Center())
			restored, secondHover := sample()
			if hover == idle || pressed == hover || untouched != other || stillIdle != other || restored != idle || secondHover != hover {
				t.Fatalf("button backgrounds: idle %v/%v, hover %v/%v, pressed %v/%v, moved %v/%v", idle, other, hover, untouched, pressed, stillIdle, restored, secondHover)
			}
		})
	}
}

func TestHomeInitialLibraryLoad(t *testing.T) {
	added := 0
	state, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings(), LibraryLoading: true}, nil, func(a domain.Action) {
		if a.Kind == domain.ActionAddLocalFolder {
			added++
		}
	})
	defer tt.Close()
	defer checkViewBindings(t, tt.Tester)
	check := func(want string) {
		t.Helper()
		tt.Frame()
		settleTransitions(tt)
		for _, key := range []string{"正在加载曲库…", "添加本地音乐文件夹", "Test Album"} {
			if _, found := tt.Find(key); found != (key == want) {
				t.Fatalf("want only %s, %s present = %v", want, key, found)
			}
		}
	}
	check("正在加载曲库…")
	state.LibraryLoading = false
	check("添加本地音乐文件夹")
	if err := tt.Click("添加本地音乐文件夹"); err != nil || added != 1 {
		t.Fatalf("add folder: calls=%d err=%v", added, err)
	}
	state.LibraryLoading = true
	check("正在加载曲库…")
	state.LibraryAllTracks = []domain.Track{{Key: "local:a", Title: "A", Album: "Test Album", Available: true}}
	state.CatalogRevision++
	state.LibraryLoading = false
	check("Test Album")
}

func TestHomeResumeDuringArtworkRefresh(t *testing.T) {
	tracks := make([]domain.Track, 8)
	for i := range tracks {
		tracks[i] = domain.Track{Key: domain.TrackKey(fmt.Sprintf("local:%d", i)), SourceID: "local", Title: "Song", Album: fmt.Sprintf("Album %d", i), CoverRef: fmt.Sprintf("%d.jpg", i), Available: true, DurationMS: 411000}
	}
	snap := domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings(), LibraryAllTracks: tracks,
		Playback: domain.PlaybackSnapshot{Current: &tracks[0], Queue: tracks, Status: domain.PlaybackPaused, PositionMS: 289000, DurationMS: 411000}}
	snap.Settings.Wallpaper.LightID, snap.Settings.Wallpaper.DarkID = "wall.png", "wall.png"
	media := &viewportProbe{stubWallpaperMedia: stubWallpaperMedia{bitmaps: map[string]*mygoui.Bitmap{
		"wall.png": solidBitmap(color.RGBA{R: 24, G: 90, B: 160, A: 255}),
	}}}
	var actions []domain.ActionKind
	shell := NewShell(func() domain.Snapshot { return snap }, func(a domain.Action) { actions = append(actions, a.Kind) }, media)
	tt := mygoui.NewTester(shell.View, 1366, 806)
	defer checkViewBindings(t, tt)
	tt.Advance(time.Second)
	if len(media.rows) == 0 {
		t.Fatal("expected visible album artwork")
	}
	before := media.calls
	// An ordinary snapshot refresh must neither blank the wallpaper nor
	// report a transient empty grid and fetch the same covers again.
	wall := tt.Image().RGBAAt(450, 20)
	shell.Refresh()
	tt.Frame()
	if got := tt.Image().RGBAAt(450, 20); got != wall {
		t.Errorf("wallpaper flashed during refresh: %v -> %v", wall, got)
	}
	tt.Advance(time.Second)
	if media.calls != before {
		t.Errorf("unchanged artwork viewport reissued %d times after refresh", media.calls-before)
	}
	r, ok := tt.Find("继续播放")
	if !ok {
		t.Fatal(tt.Texts())
	}
	p := r.Center()
	tt.Press(p, 0)
	// A thumbnail can finish between pointer down and up.
	media.bitmaps[media.rows[0].CoverRef] = solidBitmap(color.RGBA{R: 160, A: 255})
	shell.Refresh()
	tt.Advance(80 * time.Millisecond)
	tt.Release(p)
	tt.Advance(time.Second)
	if media.calls != before {
		t.Errorf("unchanged artwork viewport reissued %d times", media.calls-before)
	}
	if len(actions) != 1 || actions[0] != domain.ActionTogglePlayPause {
		t.Fatalf("resume actions: %v", actions)
	}
	for _, status := range []domain.PlaybackStatus{domain.PlaybackLoading, domain.PlaybackPlaying, domain.PlaybackPaused} {
		snap.Playback.Status = status
		shell.PlaybackChanged(snap.Playback)
		tt.Advance(time.Second)
		if tt.HasText("继续播放") != (status == domain.PlaybackPaused) || !tt.HasText("04:49 / 06:51") {
			t.Fatalf("unexpected home state for %v: %v", status, tt.Texts())
		}
	}
	// Even without a click, a canceled press must flush the deferred update.
	tt.Press(p, 0)
	snap.Playback.Status = domain.PlaybackPlaying
	shell.PlaybackChanged(snap.Playback)
	tt.CancelPress()
	tt.Advance(time.Second)
	if len(actions) != 1 || tt.HasText("继续播放") || !tt.HasText("正在播放") {
		t.Fatalf("canceled press dispatched or blocked updates: %v %v", actions, tt.Texts())
	}
}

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

func TestHiddenWindowCoalescesUpdatesAndRestoresSearch(t *testing.T) {
	first := domain.Track{Key: "local:one", Title: "第一首", DurationMS: 180000}
	next := domain.Track{Key: "local:two", Title: "第二首", DurationMS: 180000}
	snap := domain.Snapshot{Section: domain.NavDiscover, Settings: domain.DefaultSettings(), Playback: domain.PlaybackSnapshot{Current: &first, Status: domain.PlaybackPlaying, DurationMS: first.DurationMS}}
	reads, shortcuts := 0, 0
	shell := NewShell(func() domain.Snapshot { reads++; return snap }, func(a domain.Action) {
		if a.Kind == domain.ActionToggleFullscreen {
			shortcuts++
		}
	}, nil)
	tt := mygoui.NewTester(shell.View, 1120, 800)
	defer tt.Close()
	defer checkViewBindings(t, tt)
	if err := tt.Click("搜索曲库与插件"); err != nil {
		t.Fatal(err)
	}
	tt.Type("夜")
	tt.Frame()
	mini := NewShell(func() domain.Snapshot { return snap }, func(domain.Action) {}, nil)
	small := mygoui.NewTester(func() { mini.MiniPlayerView(func() {}) }, MiniPlayerWidth, MiniPlayerHeight)
	defer small.Close()
	defer checkViewBindings(t, small)
	for cycle := 1; cycle <= 2; cycle++ {
		tt.SetWindowHidden(true)
		tt.Frame()
		shell.ReleaseHiddenCatalog()
		before := reads
		snap.Playback.Current = &next
		for i := 1; i <= 3; i++ {
			snap.Playback.PositionMS = int64(cycle*i) * 1000
			shell.PlaybackChanged(snap.Playback)
			if cycle == 1 {
				shell.Refresh()
			}
			tt.Frame()
		}
		mini.Refresh()
		small.Frame()
		if reads != before || !small.HasText(next.Title) || !small.HasText(fmt.Sprintf("0:0%d / 3:00", cycle*3)) {
			t.Fatalf("hidden reads %d -> %d, visible mini player: %v", before, reads, small.Texts())
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		if reads != before+1 || !tt.HasText(next.Title) || !tt.HasText(fmt.Sprintf("0:0%d", cycle*3)) || !tt.Focused("搜索曲库与插件") {
			t.Fatalf("read %d snapshots on restore, focus=%v, texts=%v", reads-before, tt.Focused("搜索曲库与插件"), tt.Texts())
		}
		tt.Key(0, mygoui.KeyF11)
	}
	tt.Type("雨")
	if shell.searchQuery != "夜雨" || shortcuts != 2 {
		t.Fatalf("draft=%q, shortcuts=%d", shell.searchQuery, shortcuts)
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
	if shell.controlHeld || shell.playback.Volume != snap.Playback.Volume {
		t.Fatal("release did not restore snapshot updates")
	}
}

func TestSeekCommitsOnceAfterDrag(t *testing.T) {
	tr := domain.Track{Key: "plug:one", Title: "第一首", DurationMS: 120000}
	snap := domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings(), Playback: domain.PlaybackSnapshot{Current: &tr, Status: domain.PlaybackPlaying, DurationMS: tr.DurationMS}}
	var seeks []int64
	shell := NewShell(func() domain.Snapshot { return snap }, func(a domain.Action) {
		if a.Kind == domain.ActionSeekMS {
			seeks = append(seeks, a.Int64Value)
		}
	}, nil)
	tt := mygoui.NewTester(shell.View, 1120, 800)
	defer checkViewBindings(t, tt)
	tt.Advance(time.Second)
	for _, mode := range []string{"release", "cancel", "track change"} {
		r, ok := tt.Find("播放进度")
		if !ok {
			t.Fatal(tt.Texts())
		}
		p := r.Center()
		seeks = nil
		tt.Press(p, 0)
		for _, ratio := range []float32{.1, .8, .3, .75} {
			p.X = r.X + r.W*ratio
			tt.MoveTo(p)
			shell.Refresh() // e.g. an artwork update during the drag
			tt.Advance(40 * time.Millisecond)
		}
		if len(seeks) != 0 {
			t.Fatalf("seek during drag: %v", seeks)
		}
		if mode == "track change" {
			snap.Playback.Current = &domain.Track{Key: "plug:two", Title: "第二首"}
			shell.PlaybackChanged(snap.Playback)
		}
		if mode == "cancel" {
			tt.CancelPress()
		} else {
			tt.Release(p)
		}
		tt.Advance(100 * time.Millisecond)
		if shell.controlHeld || (mode == "track change" && !tt.HasText("第二首")) {
			t.Fatalf("playback view did not resume after %s", mode)
		}
		if mode == "release" {
			if len(seeks) != 1 || seeks[0] != 90000 {
				t.Fatalf("seek on release: %v", seeks)
			}
		} else if len(seeks) != 0 {
			t.Fatalf("stale seek after %s: %v", mode, seeks)
		}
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

type wallpaperProbe struct {
	stubWallpaperMedia
	cards   []domain.WallpaperItem
	changes int
}

func (p *wallpaperProbe) WallpaperViewport(items []domain.WallpaperItem) {
	p.cards = items
	p.changes++
}
func TestWallpaperHistoryViewport(t *testing.T) {
	snap := domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings()}
	for i := range 60 {
		id := fmt.Sprintf("wall-%02d.jpg", i)
		snap.Wallpapers = append(snap.Wallpapers, domain.WallpaperItem{ID: id, Name: id, Kind: domain.WallpaperKindImage, ThumbFile: id})
	}
	media := &wallpaperProbe{}
	var shell *Shell
	shell = NewShell(func() domain.Snapshot { return snap }, func(a domain.Action) {
		if a.Kind == domain.ActionNavigate {
			snap.Section = a.Section
			shell.Refresh()
		}
	}, media)
	tt := mygoui.NewTester(shell.View, 1160, 760)
	defer checkViewBindings(t, tt)
	tt.Advance(time.Second)
	if media.changes != 0 {
		t.Fatal("home requested wallpaper history")
	}
	tt.Key(mygoui.Ctrl, mygoui.KeyComma)
	tt.Advance(time.Second)
	if snap.Section != domain.NavSettings {
		t.Fatal("settings shortcut failed")
	}
	tt.Scroll(mygoui.Point{X: 630, Y: 480}, 0, 1500)
	tt.Advance(time.Second)
	if len(media.cards) == 0 || len(media.cards) >= len(snap.Wallpapers) {
		t.Fatalf("expected a bounded viewport, got %d", len(media.cards))
	}
	changes := media.changes
	shell.Refresh()
	tt.Advance(time.Second)
	if media.changes != changes {
		t.Fatalf("same viewport reissued: %d -> %d", changes, media.changes)
	}
	snap.Section = domain.NavHome
	shell.Refresh()
	tt.Advance(time.Second)
	if len(media.cards) != 0 {
		t.Fatal("leaving settings retained thumbnails")
	}
	snap.Section = domain.NavSettings
	shell.Refresh()
	tt.Advance(time.Second)
	if len(media.cards) == 0 {
		t.Fatal("reopening settings did not restore visible thumbnails")
	}
}

// BenchmarkHomeRefresh measures the full frame after a host snapshot change,
// not the clock-only playback path or the native process working set.
func BenchmarkHomeRefresh(b *testing.B) {
	snap := domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings()}
	shell := NewShell(func() domain.Snapshot { return snap }, func(domain.Action) {}, nil)
	tt := mygoui.NewTester(shell.View, 1160, 760)
	defer tt.Close()
	tt.Advance(time.Second)
	b.ReportAllocs()
	for b.Loop() {
		shell.Refresh()
		tt.Frame()
	}
}

// BenchmarkHiddenHomeRefresh measures host notifications while minimized, not
// the one-time cost of hiding or restoring the native window.
func BenchmarkHiddenHomeRefresh(b *testing.B) {
	snap := domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings()}
	reads := 0
	shell := NewShell(func() domain.Snapshot { reads++; return snap }, func(domain.Action) {}, nil)
	tt := mygoui.NewTester(shell.View, 1160, 760)
	defer tt.Close()
	tt.Advance(time.Second)
	tt.SetWindowHidden(true)
	tt.Advance(time.Second)
	reads = 0
	b.ReportAllocs()
	for b.Loop() {
		shell.Refresh()
		tt.Frame()
	}
	b.ReportMetric(float64(reads)/float64(b.N), "reads/op")
}

func TestTrayRebuildsCatalogAndReleasesDetachedLists(t *testing.T) {
	tracks := []domain.Track{{Key: "local:one", Available: true, Album: "First", Title: "Song"}}
	snap := domain.Snapshot{Section: domain.NavLibrary, Settings: domain.DefaultSettings(), CatalogRevision: 1,
		LibraryTracks: tracks, LibraryAllTracks: tracks, QueueOpen: true, Playback: domain.PlaybackSnapshot{Queue: tracks, Current: &tracks[0]}}
	shell := NewShell(func() domain.Snapshot { return snap }, func(domain.Action) {}, nil)
	tt := mygoui.NewTester(shell.View, 1160, 760)
	defer tt.Close()
	defer checkViewBindings(t, tt)
	tt.Advance(time.Second)
	if shell.libraryList == nil || shell.queueList == nil {
		t.Fatal("lists not mounted")
	}
	snap.Section, snap.QueueOpen = domain.NavHome, false
	shell.Refresh()
	tt.Advance(time.Second)
	shell.ReleaseHiddenCatalog()
	if shell.libraryList != nil || shell.queueList != nil || shell.catalogCache.byKey == nil || len(shell.catalogCache.albums) != 1 {
		t.Fatal("retained a detached list or discarded visible catalog")
	}
	for i := 0; i < 2; i++ {
		tt.SetWindowHidden(true)
		tt.Frame()
		shell.ReleaseHiddenCatalog()
		if shell.catalogCache.byKey != nil || shell.catalogCache.albums != nil {
			t.Fatal("hidden catalog retained")
		}
		if i == 1 {
			snap.CatalogRevision++
			snap.LibraryAllTracks = []domain.Track{{Key: "local:two", Available: true, Album: "Second", Title: "Next"}}
		}
		tt.SetWindowHidden(false)
		tt.Advance(time.Second)
		if _, ok := shell.catalogCache.byKey[snap.LibraryAllTracks[0].Key]; !ok || len(shell.catalogCache.albums) != 1 || !tt.HasText(snap.LibraryAllTracks[0].Album) {
			t.Fatalf("restore %d: %v", i, tt.Texts())
		}
	}
}
