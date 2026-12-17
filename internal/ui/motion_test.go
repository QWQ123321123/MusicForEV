package ui

import (
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func TestVinylStylusMotionAcrossRefresh(t *testing.T) {
	tok := resolveTokens(nil, domain.DefaultSettings(), false)
	s := &Shell{}
	playing, reduced := false, false
	const duration = 180000
	var pos int64
	tt := mygoui.NewTester(func() {
		s.mount(func() {
			s.position = mygoui.NewSignal(pos)
			spin := s.advanceVinylRotation(mygoui.Current().Now(), "local:vinyl", playing, reduced)
			s.renderSpinningVinylPlatter(tok, resolvePalette(tok, false, false), newMotionProfile(reduced), nil, playing, spin, duration, 352)
		})
	}, 352, 352)
	defer tt.Close()
	defer checkViewBindings(t, tt)
	// Measure the red tip in rendered pixels, not the configured target angle.
	tip := func() int {
		t.Helper()
		img := tt.Image()
		for y := 175; y < 240; y++ {
			for x := 210; x < 352; x++ {
				c := img.RGBAAt(x, y)
				if int(c.R) > int(c.G)+55 && int(c.R) > int(c.B)+55 {
					return x
				}
			}
		}
		t.Fatal("stylus is missing or clipped")
		return 0
	}
	refresh := func() { s.Refresh(); tt.Frame() }
	parked := tip()
	playing = true
	refresh()
	if tip() != parked {
		t.Fatal("play snapped directly to the disc")
	}
	tt.Advance(180 * time.Millisecond)
	mid := tip()
	refresh()
	if x := tip(); x > mid || x < mid-5 {
		t.Fatalf("refresh interrupted swing: %d -> %d", mid, x)
	}
	tt.Advance(tonearmSwing)
	outer := tip()
	if !(parked > mid && mid > outer) {
		t.Fatalf("landing: %d -> %d -> %d", parked, mid, outer)
	}
	pos = duration
	s.position.Set(pos)
	tt.Frame()
	tt.Advance(180 * time.Millisecond)
	seek := tip()
	tt.Advance(tonearmSwing)
	inner := tip()
	if !(outer > seek && seek > inner) {
		t.Fatalf("seek: %d -> %d -> %d", outer, seek, inner)
	}
	playing = false
	refresh()
	tt.Advance(180 * time.Millisecond)
	returning := tip()
	playing = true
	refresh()
	if x := tip(); !(inner < returning && returning < parked && x >= returning && x < parked) {
		t.Fatalf("interrupted return: %d -> %d -> %d", inner, returning, x)
	}
	tt.Advance(tonearmSwing)
	if tip() != inner {
		t.Fatal("resume missed the groove")
	}
	playing = false
	refresh()
	for range 20 {
		tt.Advance(50 * time.Millisecond)
	}
	if tip() != parked || tt.FrameRequested() {
		t.Fatal("paused platter did not settle")
	}
	playing = true
	refresh()
	tt.SetWindowHidden(true)
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("hidden platter kept requesting frames")
	}
	tt.SetWindowHidden(false)
	tt.Advance(time.Second)
	if !tt.FrameRequested() || tip() != inner {
		t.Fatal("visible platter did not resume")
	}
	reduced = true
	refresh()
	tt.Advance(time.Second)
	if tip() != inner || tt.FrameRequested() {
		t.Fatal("reduced motion should place the arm without animating")
	}
	s.position.Set(0)
	tt.Frame()
	if tip() != outer || tt.FrameRequested() {
		t.Fatal("reduced motion should still follow host position")
	}

}

func TestLyricHighlightMovesBetweenLines(t *testing.T) {
	tr := domain.Track{Key: "local:fade", Title: "换行", DurationMS: 180000}
	snap := domain.Snapshot{
		Section: domain.NavHome, Settings: domain.DefaultSettings(), NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{Current: &tr, Status: domain.PlaybackPaused, DurationMS: tr.DurationMS},
		CurrentLyrics: &domain.LyricDocument{
			TrackKey: tr.Key, Format: domain.LyricFormatLRC,
			Lines: []domain.LyricLine{
				{Text: "第一行", Translation: "one"},
				{StartMS: 5000, Text: "第二行", Translation: "two"},
			},
		},
	}
	s := NewShell(func() domain.Snapshot { return snap }, func(domain.Action) {}, nil)
	tt := mygoui.NewTester(s.View, 1160, 760)
	defer tt.Close()
	defer checkViewBindings(t, tt)
	sizes := func() (float32, float32) {
		t.Helper()
		a, okA := tt.Find("跳转到歌词 第一行")
		b, okB := tt.Find("跳转到歌词 第二行")
		if !okA || !okB {
			t.Fatal(tt.Texts())
		}
		return a.W, b.W
	}
	tt.Advance(time.Second)
	a, b := sizes()
	snap.Playback.PositionMS = 5500
	s.PlaybackChanged(snap.Playback)
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	am, bm := sizes()
	s.Refresh()
	tt.Frame()
	tt.Advance(time.Second)
	ae, be := sizes()
	if !(a > am && am > ae && b < bm && bm < be) {
		t.Fatalf("lyric widths: %.2f/%.2f -> %.2f/%.2f -> %.2f/%.2f", a, b, am, bm, ae, be)
	}
	if tt.FrameRequested() {
		t.Fatal("lyric highlight kept requesting frames")
	}
	snap.Settings.ReducedMotion = true
	snap.Playback.PositionMS = 0
	s.Refresh()
	tt.Frame()
	if ar, br := sizes(); ar != a || br != b {
		t.Fatalf("reduced motion widths: %v/%v", ar, br)
	}
}

func TestNoticeAnimatesLayoutAndSettles(t *testing.T) {
	state, _, tt := newTestShell(domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings()})
	defer tt.Close()
	defer checkViewBindings(t, tt.Tester)
	below := func() float32 {
		t.Helper()
		r, ok := tt.Find("从第一首歌开始")
		if !ok {
			t.Fatal(tt.Texts())
		}
		return r.Y
	}
	settleTransitions(tt)
	start := below()
	state.StatusNotice = "曲库已刷新"
	tt.Frame()
	tt.Frame()
	tt.Advance(55 * time.Millisecond)
	opening := below()
	settleTransitions(tt)
	shown := below()
	state.StatusNotice = ""
	tt.Frame()
	tt.Frame()
	tt.Advance(85 * time.Millisecond)
	closing := below()
	settleTransitions(tt)
	if !(start < opening && opening < shown && shown > closing && closing > start && below() == start) {
		t.Fatalf("notice layout: %v -> %v -> %v -> %v -> %v", start, opening, shown, closing, below())
	}
	if tt.HasText("曲库已刷新") || tt.FrameRequested() {
		t.Fatal("dismissed notice did not settle")
	}
	state.Settings.ReducedMotion = true
	state.StatusNotice = "曲库已刷新"
	tt.Frame()
	if below() != shown {
		t.Fatal("reduced-motion notice should appear immediately")
	}
}

func TestSectionAndPlayerEntrances(t *testing.T) {
	state, _, tt := newTestShell(domain.Snapshot{Section: domain.NavDiscover, Settings: domain.DefaultSettings()})
	defer tt.Close()
	defer checkViewBindings(t, tt.Tester)
	check := func(label string, horizontal bool) {
		t.Helper()
		coordinate := func() float32 {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("missing %q in %v", label, tt.Texts())
			}
			if horizontal {
				return r.X
			}
			return r.Y
		}
		tt.Frame()
		start := coordinate()
		tt.Frame()
		tt.Advance(45 * time.Millisecond)
		mid := coordinate()
		settleTransitions(tt)
		end := coordinate()
		if !(start > mid && mid > end || start < mid && mid < end) {
			t.Fatalf("%s did not glide into place: %.2f -> %.2f -> %.2f", label, start, mid, end)
		}
		if tt.FrameRequested() {
			t.Fatalf("%s did not settle", label)
		}
	}
	state.Section = domain.NavHome
	check("从第一首歌开始", false)
	state.QueueOpen = true
	check("0 首曲目", true)
	state.QueueOpen = false
	state.NowPlayingOpen = true
	check("暂未播放曲目", false)
}
