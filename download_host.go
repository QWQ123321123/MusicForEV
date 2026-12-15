package main

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/download"
	"musicforev/internal/store"
)

// downloadHost bridges download actions and the UI. All manager callbacks are
// marshalled back to the window's UI thread; no disk or network work happens
// inside a view build.
type downloadHost struct {
	win  *mainWindow
	ctrl *app.Controller
	mgr  *download.Manager

	pathsMu sync.RWMutex
	paths   store.Paths

	closed atomic.Bool
}

func newDownloadHost(win *mainWindow, st *store.Store, ctrl *app.Controller, opener download.StreamOpener, paths store.Paths) *downloadHost {
	h := &downloadHost{
		win:   win,
		ctrl:  ctrl,
		paths: paths,
	}
	h.mgr = download.New(download.Options{
		Store:     st,
		Opener:    opener,
		Dir:       h.Dir,
		Quality:   ctrl.StreamQuality,
		OnRecords: h.postRecords,
	})
	return h
}

// Load restores the persisted queue projection after the window exists.
func (h *downloadHost) Load(ctx context.Context) error {
	if h == nil || h.mgr == nil {
		return nil
	}
	return h.mgr.Load(ctx)
}

// LocalFile reports the completed download path for track-key playback fallback.
func (h *downloadHost) LocalFile(key domain.TrackKey) (string, bool) {
	if h == nil || h.mgr == nil {
		return "", false
	}
	return h.mgr.LocalFile(key)
}

// Dir returns the active download root (custom or default).
func (h *downloadHost) Dir() string {
	if h == nil {
		return ""
	}
	h.pathsMu.RLock()
	defer h.pathsMu.RUnlock()
	return h.paths.DownloadDir
}

func (h *downloadHost) postRecords(records []domain.DownloadRecord) {
	if h == nil || h.win == nil || h.ctrl == nil {
		return
	}
	h.win.Update(func() {
		if h.closed.Load() {
			return
		}
		h.ctrl.SetDownloads(records)
	})
}

// HandleAction processes download requests forwarded by the controller.
func (h *downloadHost) HandleAction(action domain.Action) {
	if h == nil || h.mgr == nil {
		return
	}
	switch action.Kind {
	case domain.ActionDownloadTrack:
		if action.Track == nil {
			return
		}
		h.enqueue([]domain.Track{*action.Track})
	case domain.ActionDownloadTracks:
		h.enqueue(action.Tracks)
	case domain.ActionCancelDownload:
		h.mgr.Cancel(action.TrackKey)
	case domain.ActionRetryDownload:
		h.mgr.Retry(action.TrackKey)
	case domain.ActionRevealDownload:
		h.reveal(action.TrackKey)
	case domain.ActionOpenDownloadDir:
		h.openDir()
	case domain.ActionPickDownloadDir:
		h.pickDir()
	case domain.ActionResetDownloadDir:
		go h.applyDir("")
	}
}

func (h *downloadHost) enqueue(tracks []domain.Track) {
	if len(tracks) == 0 {
		return
	}
	added := h.mgr.Enqueue(context.Background(), tracks)
	if added == 0 {
		h.ctrl.SetNotice("所选歌曲已在下载队列或已下载")
		return
	}
	if added == 1 {
		h.ctrl.SetToast("已加入下载队列")
		return
	}
	h.ctrl.SetToast("已加入下载队列，共 " + strconv.Itoa(added) + " 首")
}

func (h *downloadHost) reveal(key domain.TrackKey) {
	if path, ok := h.mgr.LocalFile(key); ok {
		mygo.Shell.ShowItemInFolder(path)
		return
	}
	h.ctrl.SetNotice("下载文件不存在，可重新下载")
}

func (h *downloadHost) openDir() {
	dir := strings.TrimSpace(h.Dir())
	if dir == "" {
		h.ctrl.SetNotice("下载目录不可用")
		return
	}
	if err := mygo.Shell.OpenPath(dir); err != nil {
		log.Printf("open download dir: %v", err)
		h.ctrl.SetNotice("无法打开下载目录：" + err.Error())
	}
}

func (h *downloadHost) pickDir() {
	go func() {
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    h.win.Window,
			Title:     "选择下载目录",
			Directory: true,
		})
		if err != nil {
			h.win.Update(func() {
				if !h.closed.Load() {
					h.ctrl.SetNotice("打开下载目录选择器失败：" + err.Error())
				}
			})
			return
		}
		if len(selected) == 0 {
			return
		}
		h.applyDir(selected[0])
	}()
}

// applyDir validates and creates the requested root before persisting it.
func (h *downloadHost) applyDir(custom string) {
	next := h.currentPaths().WithDownloadDir(custom)
	if err := os.MkdirAll(next.DownloadDir, 0o755); err != nil {
		h.win.Update(func() {
			if !h.closed.Load() {
				h.ctrl.SetNotice("无法创建下载目录：" + err.Error())
			}
		})
		return
	}
	h.pathsMu.Lock()
	h.paths = next
	h.pathsMu.Unlock()
	h.win.Update(func() {
		if h.closed.Load() {
			return
		}
		h.ctrl.ApplyDownloadDir(custom, next.StorageInfo())
	})
}

func (h *downloadHost) currentPaths() store.Paths {
	h.pathsMu.RLock()
	defer h.pathsMu.RUnlock()
	return h.paths
}

// Close stops the worker before the plugin registry it depends on goes away.
func (h *downloadHost) Close() {
	if h == nil {
		return
	}
	h.closed.Store(true)
	if h.mgr != nil {
		h.mgr.Close()
	}
}
