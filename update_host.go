package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/updater"
)

// updateHost owns the in-app update check and signed in-place install. All
// network and disk work runs off the UI thread; state reaches the UI through
// win.Update and the controller projection.
type updateHost struct {
	win  *mygo.Window
	ctrl *app.Controller

	mu       sync.Mutex
	checking bool
	pending  *mygo.Update
	cancel   context.CancelFunc
	closed   bool
}

func newUpdateHost(win *mygo.Window, ctrl *app.Controller) *updateHost {
	mygo.Updater.SetSource(updater.NewSource(updater.Options{}))
	h := &updateHost{win: win, ctrl: ctrl}
	ctrl.SetUpdateState(domain.UpdateState{CurrentVersion: mygo.App.Version()})
	return h
}

// Check asks the feed for a newer signed release. Failures stay in the update
// card instead of a modal so the user can retry without losing context.
func (h *updateHost) Check() {
	h.mu.Lock()
	if h.closed || h.checking {
		h.mu.Unlock()
		return
	}
	h.checking = true
	h.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		up, err := mygo.Updater.Check(ctx)

		h.win.Update(func() {
			h.mu.Lock()
			h.checking = false
			closed := h.closed
			if err == nil {
				h.pending = up
			}
			h.mu.Unlock()
			if closed {
				return
			}
			state := domain.UpdateState{
				CurrentVersion: h.currentVersion(),
				Checked:        true,
			}
			switch {
			case errors.Is(err, mygo.ErrUpdatesDisabled):
				if mygo.IsDev() {
					state.Error = "开发版不检查更新。"
				} else {
					state.Error = "当前安装目录不可写，无法自动安装更新，请下载安装包手动更新。"
				}
			case err != nil:
				state.Error = "检查更新失败：" + friendlyUpdateError(err)
			case up != nil:
				info := &domain.UpdateInfo{Version: up.Version, Notes: up.Notes}
				if !up.Date.IsZero() {
					info.Date = up.Date.Local().Format("2006-01-02")
				}
				state.Available = info
			}
			h.ctrl.SetUpdateState(state)
		})
	}()
}

// Install downloads the pending release, verifies its signature and stages it
// next to the running executable. The new version starts after Relaunch.
func (h *updateHost) Install() {
	h.mu.Lock()
	if h.closed || h.pending == nil {
		h.mu.Unlock()
		return
	}
	up := h.pending
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.mu.Unlock()

	go func() {
		var lastEmit atomic.Int64
		err := up.Install(ctx, func(downloaded, total int64) {
			if total > 0 && downloaded < total {
				now := time.Now().UnixMilli()
				if now-lastEmit.Load() < 160 {
					return
				}
				lastEmit.Store(now)
			}
			h.win.Update(func() {
				h.mu.Lock()
				closed := h.closed
				h.mu.Unlock()
				if closed {
					return
				}
				state := h.ctrl.Snapshot().Update
				state.Downloading = true
				state.Downloaded = downloaded
				state.Total = total
				h.ctrl.SetUpdateState(state)
			})
		})

		h.win.Update(func() {
			h.mu.Lock()
			h.cancel = nil
			closed := h.closed
			if err == nil {
				h.pending = nil
			}
			h.mu.Unlock()
			if closed {
				return
			}
			state := h.ctrl.Snapshot().Update
			state.Downloading = false
			if err != nil {
				state.Error = "下载或安装更新失败：" + friendlyUpdateError(err)
			} else {
				state.Error = ""
				state.Installed = true
				state.Downloaded = state.Total
			}
			h.ctrl.SetUpdateState(state)
		})
	}()
}

// Relaunch starts the staged version and exits the running one.
func (h *updateHost) Relaunch() {
	mygo.App.Relaunch()
}

// Close cancels an install in progress during application shutdown.
func (h *updateHost) Close() {
	h.mu.Lock()
	h.closed = true
	cancel := h.cancel
	h.cancel = nil
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (h *updateHost) currentVersion() string {
	v := h.ctrl.Snapshot().Update.CurrentVersion
	if v == "" {
		v = mygo.App.Version()
	}
	return v
}

func friendlyUpdateError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "连接更新服务器超时，请检查网络后重试。"
	case errors.Is(err, updater.ErrManifestTooLarge):
		return "更新信息异常，请稍后重试。"
	}
	msg := err.Error()
	if strings.Contains(msg, "redirect") {
		return "更新服务器地址异常，请稍后重试。"
	}
	if strings.Contains(msg, "updater:") || strings.Contains(msg, "manifest") {
		return "更新失败，请稍后重试。"
	}
	runes := []rune(msg)
	if len(runes) > 280 {
		msg = string(runes[:280]) + "…"
	}
	return msg
}
