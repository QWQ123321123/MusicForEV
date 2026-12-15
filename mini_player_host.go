package main

import (
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/ui"
)

const miniPlayerTimeout = 5 * time.Second

type miniWindow interface {
	ShowInactive()
	Hide()
	Invalidate()
	Update(func())
	Close()
}

// Only fields visible in the compact view participate in redraw decisions.
// In particular, a new audio energy sample is not a reason to paint a window.
type miniFrame struct {
	key                                 domain.TrackKey
	title, artist, album, cover, source string
	status                              domain.PlaybackStatus
	elapsed, duration                   int64
	failed, canSkip                     bool
}

func projectedMiniFrame(pb domain.PlaybackSnapshot) miniFrame {
	f := miniFrame{status: pb.Status, elapsed: pb.PositionMS / 1000, duration: pb.DurationMS / 1000, failed: pb.LoadError != "", canSkip: pb.CanSkip}
	if t := pb.Current; t != nil {
		f.key, f.title, f.artist, f.album, f.cover, f.source = t.Key, t.Title, t.Artist, t.Album, t.CoverRef, t.SourceID
	}
	return f
}

// All state belongs to the UI thread. The timer only posts a generation back
// to that thread; stopping it alone cannot retract an already queued callback.
type miniPlayerHost struct {
	mainWin       miniWindow
	ctrl          *app.Controller
	media         ui.WallpaperMediaProvider
	quitting      *atomic.Bool
	win           miniWindow
	shell         *ui.Shell
	mode          domain.MiniPlayerMode
	lastPlayed    domain.TrackKey
	frame         miniFrame
	shown, closed bool
	timer         *time.Timer
	generation    uint64
}

func (h *miniPlayerHost) ensureWindow() {
	if h.win != nil {
		return
	}
	shell := ui.NewShell(h.ctrl.OverlaySnapshot, func(a domain.Action) {
		if h.mode == domain.MiniPlayerAuto && h.shown {
			h.restartTimer()
		}
		h.mainWin.Update(func() {
			if h.closed || h.quitting.Load() {
				return
			}
			h.ctrl.Dispatch(a)
		})
	}, h.media)
	h.shell = shell
	work := mygo.Screen.PrimaryDisplay().WorkArea
	opts := mygo.WindowOptions{
		Title: domain.AppName + " 切歌小窗", StateKey: "mini-player",
		Width: ui.MiniPlayerWidth, Height: ui.MiniPlayerHeight,
		Frameless: true, Transparent: true, Hidden: true, AlwaysOnTop: true, SkipTaskbar: true,
		DisableResize: true, DisableMaximize: true, DisableMinimize: true, DisableShadow: true,
		Content: mygoui.View(func() { shell.MiniPlayerView(h.dismiss) }),
	}
	if work.Width > 0 && work.Height > 0 {
		opts.X = work.X + max(0, work.Width-opts.Width-20)
		opts.Y = work.Y + max(0, work.Height-opts.Height-20)
	}
	w := mygo.NewWindow(opts)
	w.OnClose(func(e *mygo.CloseEvent) {
		if h.closed || h.quitting.Load() {
			return
		}
		e.PreventDefault()
		h.dismiss()
	})
	h.win = w
}

func (h *miniPlayerHost) Sync() {
	if h.closed || h.quitting.Load() {
		return
	}
	snap := h.ctrl.OverlaySnapshot()
	mode := snap.Settings.MiniPlayerMode
	if h.mode == mode {

		h.Invalidate() // theme or reduced motion changed
		return
	}
	h.mode, h.lastPlayed = mode, ""
	if mode == domain.MiniPlayerPinned {
		h.cancelTimer()
	}
	if mode == domain.MiniPlayerOff || mode == domain.MiniPlayerAuto && snap.Playback.Status != domain.PlaybackPlaying {
		h.hide()
		return
	}
	h.Playback(snap.Playback)
}

func (h *miniPlayerHost) Playback(pb domain.PlaybackSnapshot) {
	if h.closed || h.mode == domain.MiniPlayerOff || h.quitting.Load() {
		return
	}
	frame := projectedMiniFrame(pb)
	if h.mode == domain.MiniPlayerAuto {
		if frame.key == "" {
			h.lastPlayed = ""
			h.hide()
			return
		}
		// Restoring a paused session, seeking and retrying the same song should
		// not pop up a notification. Count only a successfully started track.
		if frame.status == domain.PlaybackPlaying && frame.key != h.lastPlayed {
			h.lastPlayed = frame.key
			h.ensureWindow()
			h.restartTimer()
		} else if !h.shown {
			return
		}
	}
	if !h.shown {
		h.ensureWindow()
		h.shown = true
		h.win.ShowInactive()
	} else if h.frame == frame {
		return
	}
	h.frame = frame

	h.Invalidate()
}

func (h *miniPlayerHost) Invalidate() {
	if h.shown && !h.closed {
		if h.shell != nil {
			h.win.Update(h.shell.Refresh)
		} else {
			h.win.Invalidate()
		}
	}
}

func (h *miniPlayerHost) restartTimer() {
	h.cancelTimer()
	gen, w := h.generation, h.win
	h.timer = time.AfterFunc(miniPlayerTimeout, func() {
		w.Update(func() { h.expire(gen) })
	})
}

func (h *miniPlayerHost) cancelTimer() {
	h.generation++
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
}

func (h *miniPlayerHost) expire(gen uint64) {
	if !h.closed && h.generation == gen && h.mode == domain.MiniPlayerAuto {
		h.hide()
	}
}

func (h *miniPlayerHost) hide() {
	h.cancelTimer()
	if h.shown {
		h.shown = false
		h.win.Hide()
	}
}

func (h *miniPlayerHost) dismiss() {
	if h.closed || !h.shown || h.quitting.Load() {
		return
	}
	if h.mode == domain.MiniPlayerPinned {
		h.ctrl.Dispatch(domain.Action{Kind: domain.ActionSetMiniPlayerMode, StringValue: string(domain.MiniPlayerOff)})

		h.mainWin.Invalidate()
		return
	}
	h.hide()
}

func (h *miniPlayerHost) Close() {
	if h.closed {
		return
	}
	h.closed = true
	h.shown = false
	h.cancelTimer()
	if h.win != nil {
		h.win.Close()
		h.win = nil
		h.shell = nil
	}
}
