package main

import (
	"sync/atomic"
	"testing"

	"musicforev/internal/app"
	"musicforev/internal/domain"
)

type fakeMiniWindow struct{ shows, hides, draws, closes int }

func (w *fakeMiniWindow) ShowInactive() { w.shows++ }
func (w *fakeMiniWindow) Hide()         { w.hides++ }
func (w *fakeMiniWindow) Invalidate()   { w.draws++ }
func (w *fakeMiniWindow) Close()        { w.closes++ }

// Tests deliver timer callbacks through expire to control their order.
func (w *fakeMiniWindow) Update(func()) {}

func TestMiniPlayerLifecycle(t *testing.T) {
	ctrl := app.New(app.Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	w := &fakeMiniWindow{}
	h := &miniPlayerHost{ctrl: ctrl, mainWin: &fakeMiniWindow{}, win: w, quitting: &atomic.Bool{}}
	defer h.Close()
	ctrl.SetHooks(app.Hooks{OnOverlaySync: h.Sync})
	selectMode := func(m domain.MiniPlayerMode) {
		ctrl.Dispatch(domain.Action{Kind: domain.ActionSetMiniPlayerMode, StringValue: string(m)})
	}
	pb := domain.PlaybackSnapshot{Current: &domain.Track{Key: "test:one"}, Status: domain.PlaybackPlaying}
	tick := func() { ctrl.SetPlayback(pb); h.Playback(pb) }
	tick()
	pb.Status = domain.PlaybackPaused
	tick()
	selectMode(domain.MiniPlayerAuto)
	pb.Status = domain.PlaybackLoading
	tick()
	if w.shows != 0 || w.draws != 0 {
		t.Fatal("off, restored and loading tracks must stay hidden")
	}
	pb.Status = domain.PlaybackPlaying
	tick()
	old := h.generation
	if w.shows != 1 || w.draws != 1 || h.timer == nil {
		t.Fatal("first playback must show temporarily")
	}
	pb.PositionMS, pb.Energy = 900, 0.9
	tick()
	if w.draws != 1 || h.generation != old {
		t.Fatal("audio samples caused unnecessary redraw/reset")
	}
	pb.PositionMS = 1000
	tick()
	if w.draws != 2 || h.generation != old {
		t.Fatal("clock not updated on whole second")
	}
	pb.Current = &domain.Track{Key: "test:two"}
	tick()
	h.expire(old)
	if !h.shown || w.shows != 1 || w.hides != 0 {
		t.Fatal("stale timeout hid/flickered the new track")
	}
	h.expire(h.generation)
	if h.shown || h.timer != nil || w.hides != 1 {
		t.Fatal("current timeout must hide the window")
	}
	draws := w.draws
	pb.Status = domain.PlaybackPaused
	tick()
	pb.Status = domain.PlaybackPlaying
	tick()
	h.Invalidate()
	h.Sync()
	if h.shown || w.draws != draws {
		t.Fatal("resume, artwork or theme change reopened hidden window")
	}
	pb.Current = &domain.Track{Key: "test:three"}
	tick()
	h.dismiss()
	tick()
	if h.shown || h.mode != domain.MiniPlayerAuto {
		t.Fatal("dismiss must affect only the current song")
	}
	pb.Current = &domain.Track{Key: "test:four"}
	tick()
	old = h.generation
	selectMode(domain.MiniPlayerPinned)
	h.expire(old)
	pb = domain.PlaybackSnapshot{}
	tick()
	if !h.shown || h.timer != nil {
		t.Fatal("pinned window should survive timeout and empty queue")
	}
	h.dismiss()
	if h.shown || ctrl.OverlaySnapshot().Settings.MiniPlayerMode != domain.MiniPlayerOff {
		t.Fatal("closing pinned window did not turn it off")
	}
	selectMode(domain.MiniPlayerAuto)
	pb = domain.PlaybackSnapshot{Current: &domain.Track{Key: "test:five"}, Status: domain.PlaybackPlaying}
	tick()
	old = h.generation
	h.Close()
	h.expire(old)
	h.Sync()
	tick()
	h.Close()
	if h.shown || w.closes != 1 || h.timer != nil {
		t.Fatal("shutdown must cancel timers and release window exactly once")
	}
}
