package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/store"
	"musicforev/internal/theme"
	"musicforev/internal/ui"
)

type retiredVideo struct {
	id     string
	player *mygoui.VideoPlayer
	timer  *time.Timer
}

// wallpaperHost owns decoded wallpaper bitmaps and VideoPlayers exclusively on the UI main thread
// while keeping file dialogs, disk reads, and thumbnail reads off the main thread.
type wallpaperHost struct {
	win   *mygo.Window
	st    *store.Store
	ctrl  *app.Controller
	paths store.Paths

	activeID          string
	activeLoadID      string
	activeLoadGen     uint64
	activeKind        domain.WallpaperKind
	activeBitmap         *mygoui.Bitmap
	activeBitmapShown    bool
	activeBitmapReleased bool
	activeVideo          *mygoui.VideoPlayer
	activeVideoErred     bool
	retired              []*retiredVideo

	thumbs        map[string]*mygoui.Bitmap
	thumbShown    map[string]bool
	thumbReleased map[string]bool
	thumbInFlight map[string]bool
	windowHidden    bool
	closed          bool
	cancelActiveCtx context.CancelFunc
}

func newWallpaperHost(win *mygo.Window, st *store.Store, ctrl *app.Controller, paths store.Paths) *wallpaperHost {
	return &wallpaperHost{
		win:           win,
		st:            st,
		ctrl:          ctrl,
		paths:         paths,
		thumbs:        map[string]*mygoui.Bitmap{},
		thumbShown:    map[string]bool{},
		thumbReleased: map[string]bool{},
		thumbInFlight: map[string]bool{},
	}
}

// Active returns the currently ready wallpaper bitmap/video for id on the main thread.
func (h *wallpaperHost) Active(id string) ui.WallpaperMedia {
	if h.closed || id == "" || id != h.activeID {
		return ui.WallpaperMedia{}
	}
	if h.activeBitmap != nil {
		if h.activeBitmapShown && !h.activeBitmapReleased {
			h.activeBitmapReleased = true
			h.activeBitmap.ReleasePixels()
		} else {
			h.activeBitmapShown = true
		}
		return ui.WallpaperMedia{Kind: domain.WallpaperKindImage, Image: h.activeBitmap}
	}
	if h.activeVideo != nil {
		if err := h.activeVideo.Err(); err != nil && !h.activeVideoErred {
			h.activeVideoErred = true
			msg := formatVideoError(err)
			h.win.Update(func() {
				h.ctrl.SetNotice(msg)
			})
			return ui.WallpaperMedia{}
		}
		return ui.WallpaperMedia{Kind: h.activeKind, Video: h.activeVideo}
	}
	return ui.WallpaperMedia{}
}

// Thumb returns a cached thumbnail bitmap on the main thread (populated asynchronously by Sync).
func (h *wallpaperHost) Thumb(id string) mygoui.ImageSource {
	if h.closed || id == "" {
		return nil
	}
	bmp := h.thumbs[id]
	if bmp == nil {
		return nil
	}
	if h.thumbShown[id] && !h.thumbReleased[id] {
		h.thumbReleased[id] = true
		bmp.ReleasePixels()
	} else {
		h.thumbShown[id] = true
	}
	return bmp
}

// SetWindowHidden pauses animated/video wallpapers while hidden to the tray and resumes when shown.
func (h *wallpaperHost) SetWindowHidden(hidden bool) {
	if h.closed {
		return
	}
	h.windowHidden = hidden
	h.syncPlaybackState(h.ctrl.Snapshot().Settings.ReducedMotion)
}

// Sync reconciles active media, playback pause state, and history thumbnails with the latest snapshot.
// Must be called on the UI main thread.
func (h *wallpaperHost) Sync() {
	if h.closed {
		return
	}
	snap := h.ctrl.Snapshot()
	tok := theme.Resolve(snap.Settings.ThemeID, snap.Settings.ThemeMode, snap.SystemDark)
	wantID := snap.Settings.Wallpaper.IDFor(tok.IsDark())

	h.prefetchThumbs(snap.Wallpapers)

	if wantID == "" {
		h.cancelPendingLoad()
		h.retireActive(false)
		h.activeID = ""
		h.activeLoadID = ""
		return
	}

	if wantID == h.activeID || wantID == h.activeLoadID {
		h.syncPlaybackState(snap.Settings.ReducedMotion)
		return
	}

	item, ok := findWallpaperItem(snap.Wallpapers, wantID)
	if !ok {
		h.cancelPendingLoad()
		h.retireActive(false)
		h.activeID = ""
		h.activeLoadID = ""
		return
	}
	h.startLoad(item, snap.Settings.ReducedMotion)
}

func (h *wallpaperHost) startLoad(item domain.WallpaperItem, reducedMotion bool) {
	fullPath, err := store.ResolveWallpaperFile(h.paths.WallpapersDir, item.ID)
	if err != nil {
		h.ctrl.SetNotice("无效的壁纸路径，已跳过加载")
		return
	}

	h.cancelPendingLoad()
	h.activeLoadGen++
	gen := h.activeLoadGen
	h.activeLoadID = item.ID

	if item.Kind == domain.WallpaperKindVideo {
		player, err := video.Open(fullPath)
		if err != nil {
			h.activeLoadID = ""
			h.ctrl.SetNotice(formatVideoError(err))
			return
		}
		player.SetLoop(true).SetMuted(true).SetVolume(0)
		h.retireActive(false)
		h.activeID = item.ID
		h.activeLoadID = ""
		h.activeKind = domain.WallpaperKindVideo
		h.activeVideo = player
		h.activeVideoErred = false
		h.syncPlaybackState(reducedMotion)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	h.cancelActiveCtx = cancel

	go func() {
		raw, err := os.ReadFile(fullPath)
		if err != nil || ctx.Err() != nil {
			if err != nil && ctx.Err() == nil {
				h.win.Update(func() {
					if h.closed || gen != h.activeLoadGen {
						return
					}
					h.activeLoadID = ""
					h.ctrl.SetNotice("读取壁纸失败：" + err.Error())
				})
			}
			return
		}

		var (
			bmp *mygoui.Bitmap
			dec mygoui.VideoDecoder
		)
		if item.Kind == domain.WallpaperKindAnimated {
			ext := strings.ToLower(filepath.Ext(fullPath))
			if ext == ".gif" {
				dec, err = mygoui.NewGIFDecoder(raw)
			} else {
				dec, err = mygoui.NewAPNGDecoder(raw)
			}
		} else {
			bmp, err = mygoui.DecodeBitmap(raw)
		}

		h.win.Update(func() {
			if h.closed || gen != h.activeLoadGen {
				return
			}
			h.activeLoadID = ""
			if err != nil {
				h.ctrl.SetNotice("解码壁纸失败：" + err.Error())
				return
			}
			if dec != nil {
				player, perr := mygoui.NewVideoPlayer(dec)
				if perr != nil {
					h.ctrl.SetNotice("初始化动图壁纸失败：" + perr.Error())
					return
				}
				player.SetLoop(true).SetMuted(true).SetVolume(0)
				h.retireActive(false)
				h.activeID = item.ID
				h.activeKind = domain.WallpaperKindAnimated
				h.activeVideo = player
				h.activeVideoErred = false
				h.syncPlaybackState(h.ctrl.Snapshot().Settings.ReducedMotion)
				return
			}
			h.retireActive(false)
			h.activeID = item.ID
			h.activeKind = domain.WallpaperKindImage
			h.activeBitmap = bmp
			h.activeBitmapShown = false
			h.activeBitmapReleased = false
		})
	}()
}

func (h *wallpaperHost) prefetchThumbs(items []domain.WallpaperItem) {
	live := make(map[string]bool, len(items))
	for _, it := range items {
		live[it.ID] = true
		if it.ThumbFile == "" || h.thumbs[it.ID] != nil || h.thumbInFlight[it.ID] {
			continue
		}
		thumbPath, err := store.ResolveWallpaperFile(h.paths.WallpaperThumbsDir, it.ThumbFile)
		if err != nil {
			continue
		}
		id := it.ID
		h.thumbInFlight[id] = true
		go func() {
			raw, err := os.ReadFile(thumbPath)
			var bmp *mygoui.Bitmap
			if err == nil {
				bmp, err = mygoui.DecodeBitmap(raw)
			}
			h.win.Update(func() {
				delete(h.thumbInFlight, id)
				if h.closed || err != nil || bmp == nil {
					return
				}
				h.thumbs[id] = bmp
				h.thumbShown[id] = false
				h.thumbReleased[id] = false
			})
		}()
	}
	for id := range h.thumbs {
		if !live[id] {
			delete(h.thumbs, id)
			delete(h.thumbShown, id)
			delete(h.thumbReleased, id)
		}
	}
}

func (h *wallpaperHost) syncPlaybackState(reducedMotion bool) {
	if h.activeVideo == nil {
		return
	}
	if h.windowHidden || reducedMotion {
		if h.activeVideo.Playing() {
			h.activeVideo.Pause()
		}
		return
	}
	if !h.activeVideo.Playing() {
		h.activeVideo.Play()
	}
}

// Pick launches the blocking OS file dialog off the UI thread and copies the chosen file into managed storage.
func (h *wallpaperHost) Pick(slot domain.WallpaperSlot) {
	all, images, animated, videos := store.WallpaperDialogExtensions()
	go func() {
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: h.win,
			Title:  "选择自定义壁纸",
			Filters: []mygo.FileFilter{
				{Name: "所有支持的壁纸", Extensions: all},
				{Name: "静态图片", Extensions: images},
				{Name: "动态图片", Extensions: animated},
				{Name: "本地视频", Extensions: videos},
			},
		})
		if err != nil {
			log.Printf("open wallpaper dialog: %v", err)
			h.win.Update(func() {
				if !h.closed {
					h.ctrl.SetNotice("打开文件选择器失败：" + err.Error())
				}
			})
			return
		}
		if len(selected) == 0 {
			return
		}
		h.win.Update(func() {
			if !h.closed {
				h.ctrl.SetWallpaperBusy(true)
			}
		})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		item, allItems, importErr := h.st.ImportWallpaper(ctx, h.paths, selected[0])
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			if importErr != nil {
				h.ctrl.SetWallpaperBusy(false)
				h.ctrl.SetNotice(importErr.Error())
				return
			}
			h.ctrl.ApplyWallpaperImported(slot, item, allItems)
		})
	}()
}

// Delete detaches and immediately closes any open handles for id before unlinking it off the UI thread.
func (h *wallpaperHost) Delete(id string) {
	if h.closed || id == "" {
		return
	}
	h.ctrl.SetWallpaperBusy(true)
	h.ctrl.ClearWallpaperBindings(id)
	h.releaseImmediate(id)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		kept, err := h.st.DeleteWallpaper(ctx, h.paths, id)
		cancel()
		h.win.Update(func() {
			if h.closed {
				return
			}
			if err != nil {
				h.ctrl.SetWallpaperBusy(false)
				h.ctrl.SetNotice(err.Error())
				return
			}
			h.ctrl.ApplyWallpaperDeleted(kept)
		})
	}()
}

func (h *wallpaperHost) releaseImmediate(id string) {
	if h.activeLoadID == id {
		h.cancelPendingLoad()
		h.activeLoadID = ""
	}
	if h.activeID == id {
		h.retireActive(true)
		h.activeID = ""
	}
	remaining := h.retired[:0]
	for _, rv := range h.retired {
		if rv.id == id {
			rv.timer.Stop()
			rv.player.Close()
			continue
		}
		remaining = append(remaining, rv)
	}
	h.retired = remaining
	delete(h.thumbs, id)
	delete(h.thumbShown, id)
	delete(h.thumbReleased, id)
}

func (h *wallpaperHost) retireActive(immediate bool) {
	h.activeBitmap = nil
	h.activeBitmapShown = false
	h.activeBitmapReleased = false
	h.activeVideoErred = false
	if h.activeVideo == nil {
		return
	}
	player := h.activeVideo
	id := h.activeID
	h.activeVideo = nil
	if immediate || h.closed {
		player.Close()
		return
	}
	player.Pause()
	rv := &retiredVideo{id: id, player: player}
	// Hold the paused video briefly so the 380 ms crossfade exit copy finishes cleanly without flashing black.
	rv.timer = time.AfterFunc(480*time.Millisecond, func() {
		h.win.Update(func() {
			h.closeRetired(rv)
		})
	})
	h.retired = append(h.retired, rv)
}

func (h *wallpaperHost) closeRetired(target *retiredVideo) {
	for i, rv := range h.retired {
		if rv == target {
			h.retired = append(h.retired[:i], h.retired[i+1:]...)
			rv.player.Close()
			return
		}
	}
}

func (h *wallpaperHost) cancelPendingLoad() {
	if h.cancelActiveCtx != nil {
		h.cancelActiveCtx()
		h.cancelActiveCtx = nil
	}
}

// Close immediately terminates pending loads and releases every VideoPlayer on exit.
func (h *wallpaperHost) Close() {
	if h == nil || h.closed {
		return
	}
	h.closed = true
	h.cancelPendingLoad()
	h.retireActive(true)
	for _, rv := range h.retired {
		rv.timer.Stop()
		rv.player.Close()
	}
	h.retired = nil
	h.thumbs = nil
	h.thumbShown = nil
	h.thumbReleased = nil
	h.thumbInFlight = nil
}

func findWallpaperItem(items []domain.WallpaperItem, id string) (domain.WallpaperItem, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	return domain.WallpaperItem{}, false
}

func formatVideoError(err error) string {
	if errors.Is(err, video.ErrUnsupported) {
		return "当前系统缺少可用的视频播放框架，请改用静态图片或 GIF / APNG 壁纸"
	}
	return fmt.Sprintf("无法播放该视频壁纸（Windows 播放 WebM / HEVC 需安装对应 Microsoft Store 扩展，建议使用 H.264 MP4）：%v", err)
}

var _ ui.WallpaperMediaProvider = (*wallpaperHost)(nil)
