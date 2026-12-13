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

const (
	firstUpdateCheck    = 8 * time.Second
	updateCheckInterval = 6 * time.Hour
)

type updateRequest struct {
	automatic bool
	cancel    context.CancelFunc
}

// updateHost owns the in-app update check and signed in-place install. All
// network and disk work runs off the UI thread; state reaches the UI through
// win.Update and the controller projection.
type updateHost struct {
	post          func(func())
	checkFeed     func(context.Context) (*mygo.Update, error)
	beforeInstall func(context.Context) error
	ctrl          *app.Controller

	mu            sync.Mutex
	request       *updateRequest
	autoCancel    context.CancelFunc
	pending       *mygo.Update
	installCancel context.CancelFunc
	closed        bool
}

func newUpdateHost(win *mygo.Window, ctrl *app.Controller) *updateHost {
	mygo.Updater.SetSource(updater.NewSource(updater.Options{}))
	h := &updateHost{post: win.Update, ctrl: ctrl, checkFeed: mygo.Updater.Check}
	ctrl.SetUpdateState(domain.UpdateState{CurrentVersion: mygo.App.Version()})
	return h
}

// SetAutoChecks starts one low-frequency schedule. Manual checks remain
// available even if the user opts out of background network requests.
func (h *updateHost) SetAutoChecks(enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !enabled {
		h.stopAutoChecksLocked()
		return
	}
	if h.closed || h.autoCancel != nil || mygo.IsDev() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.autoCancel = cancel
	go func() {
		timer := time.NewTimer(firstUpdateCheck)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				h.post(func() {
					if ctx.Err() == nil {
						h.check(true)
					}
				})
				timer.Reset(updateCheckInterval)
			}
		}
	}()
}

func (h *updateHost) stopAutoChecksLocked() {
	if h.autoCancel != nil {
		h.autoCancel()
		h.autoCancel = nil
	}
	if h.request != nil && h.request.automatic {
		h.cancelCheckLocked()
	}
}

func (h *updateHost) cancelCheckLocked() {
	if h.request != nil {
		h.request.cancel()
		h.request = nil
	}
}

// Check joins an in-flight automatic request rather than hitting the feed twice.
func (h *updateHost) Check() { h.check(false) }

func (h *updateHost) check(automatic bool) {
	before := h.ctrl.UpdateState()
	h.mu.Lock()
	if h.closed || h.installCancel != nil || before.Downloading || before.Installed || (automatic && h.autoCancel == nil) {
		h.mu.Unlock()
		return
	}
	if h.request != nil {
		if !automatic {
			h.request.automatic = false
		}
		h.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	req := &updateRequest{automatic: automatic, cancel: cancel}
	h.request = req
	h.mu.Unlock()

	go func() {
		defer cancel()
		up, err := h.checkFeed(ctx)
		h.post(func() {
			h.mu.Lock()
			// A disabled schedule, installation or shutdown invalidates late results.
			if h.closed || h.request != req {
				h.mu.Unlock()
				return
			}
			h.request = nil
			if req.automatic && (err != nil || (before.Available != nil && up != nil && before.Available.Version == up.Version)) {
				h.mu.Unlock()
				return
			}
			if err != nil {
				h.pending = nil
			} else {
				h.pending = up
			}
			h.mu.Unlock()
			state := domain.UpdateState{
				CurrentVersion: before.CurrentVersion,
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
	if h.closed || h.pending == nil || h.installCancel != nil {
		h.mu.Unlock()
		return
	}
	h.cancelCheckLocked()
	up := h.pending
	ctx, cancel := context.WithCancel(context.Background())
	h.installCancel = cancel
	h.mu.Unlock()

	go func() {
		defer cancel()
		var lastEmit atomic.Int64
		progress := func(downloaded, total int64) {
			if total > 0 && downloaded < total {
				now := time.Now().UnixMilli()
				if now-lastEmit.Load() < 160 {
					return
				}
				lastEmit.Store(now)
			}
			h.post(func() {
				h.mu.Lock()
				closed := h.closed
				h.mu.Unlock()
				if closed {
					return
				}
				state := h.ctrl.UpdateState()
				state.Downloading = true
				state.Downloaded = downloaded
				state.Total = total
				h.ctrl.SetUpdateState(state)
			})
		}
		var err error
		if h.beforeInstall != nil {
			backupCtx, stop := context.WithTimeout(ctx, 45*time.Second)
			err = h.beforeInstall(backupCtx)
			stop()
		}
		backupFailed := err != nil
		if !backupFailed {
			err = up.Install(ctx, progress)
		}
		h.post(func() {
			h.mu.Lock()
			h.installCancel = nil
			closed := h.closed
			if err == nil {
				h.pending = nil
			}
			h.mu.Unlock()
			if closed {
				return
			}
			state := h.ctrl.UpdateState()
			state.Downloading = false
			if backupFailed {
				state.Error = "无法创建更新前备份，已取消安装：" + err.Error()
			} else if err != nil {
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

// Close stops the schedule, checks and any install during shutdown.
func (h *updateHost) Close() {
	h.mu.Lock()
	h.closed = true
	h.stopAutoChecksLocked()
	h.cancelCheckLocked()
	cancel := h.installCancel
	h.installCancel = nil
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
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
