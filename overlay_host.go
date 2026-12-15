package main

import (
	"sync/atomic"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/ui"
)

// overlayHost manages the independent frameless transparent always-on-top desktop lyrics window.
// All methods are called on the UI main thread.
type overlayHost struct {
	mainWin  *mainWindow
	ctrl     *app.Controller
	resolver ui.ThemeResolver
	quitting *atomic.Bool

	win    *mygo.Window
	view   *ui.LyricsOverlayView
	locked bool
	shown  bool
	closed bool
}

func newOverlayHost(mainWin *mainWindow, ctrl *app.Controller, resolver ui.ThemeResolver, quitting *atomic.Bool) *overlayHost {
	return &overlayHost{
		mainWin:  mainWin,
		ctrl:     ctrl,
		resolver: resolver,
		quitting: quitting,
	}
}

func (h *overlayHost) ensureWindow(locked bool) {
	if h.closed || h.win != nil {
		return
	}
	h.view = ui.NewLyricsOverlayView(h.ctrl.OverlaySnapshot, func(action domain.Action) {
		h.mainWin.Update(func() {
			h.ctrl.Dispatch(action)
		})
	}, h.resolver)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:             domain.AppName + " 桌面歌词",
		Width:             760,
		Height:            152,
		MinWidth:          520,
		MinHeight:         88,
		StateKey:          "lyrics-overlay",
		Frameless:         true,
		Transparent:       true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		DisableShadow:     true,
		IgnoreMouseEvents: locked,
		Content:           mygoui.View(h.view.View),
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		if h.closed || (h.quitting != nil && h.quitting.Load()) {
			return
		}
		e.PreventDefault()
		w.Hide()
		h.shown = false
		h.mainWin.Update(func() {
			h.ctrl.Dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayVisible, BoolValue: false})
		})
	})
	h.win = w
	h.locked = locked
	h.shown = true
}

// Sync aligns the secondary overlay window's visibility and click-through lock state with Controller settings.
func (h *overlayHost) Sync() {
	if h == nil || h.closed {
		return
	}
	snap := h.ctrl.OverlaySnapshot()
	wantVisible := snap.Settings.LyricOverlayVisible
	wantLocked := snap.Settings.LyricOverlayLocked

	if !wantVisible {
		if h.win != nil && h.shown {
			h.win.Hide()
			h.shown = false
		}
		return
	}

	if h.win == nil {
		h.ensureWindow(wantLocked)
		return
	}

	if h.locked != wantLocked {
		h.win.SetIgnoreMouseEvents(wantLocked)
		h.locked = wantLocked
	}
	if !h.shown {
		h.win.Show()
		h.shown = true
	}
	h.win.Update(h.view.Refresh)
}

// Playback uses the same lightweight projection as Controller.OverlaySnapshot.
func (h *overlayHost) Playback(pb domain.PlaybackSnapshot) {
	if h == nil || h.closed || h.win == nil || !h.shown {
		return
	}
	pb.Queue, pb.NextTrack = nil, nil
	h.win.Update(func() { h.view.PlaybackChanged(pb) })
}

// Invalidate schedules a redraw of the floating lyrics window if it is currently visible.
func (h *overlayHost) Invalidate() {
	if h == nil || h.closed || h.win == nil || !h.shown {
		return
	}
	h.win.Update(h.view.Refresh)
}

// Close destroys the secondary overlay window during app shutdown.
func (h *overlayHost) Close() {
	if h == nil || h.closed {
		return
	}
	h.closed = true
	if h.win != nil {
		h.win.Close()
		h.win = nil
	}
}
