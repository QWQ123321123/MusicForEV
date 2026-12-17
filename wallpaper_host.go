package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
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
	win   *mainWindow
	st    *store.Store
	ctrl  *app.Controller
	paths store.Paths

	activeID         string
	activeLoadID     string
	activeLoadGen    uint64
	activeKind       domain.WallpaperKind
	activeBitmap     *mygoui.Bitmap
	activeSource     wallpaperSource
	activeSide       int
	loadTarget       wallpaperTarget
	resizeTimer      *time.Timer
	resizeGen        uint64
	decodeSlot       chan struct{}
	activeVideo      *mygoui.VideoPlayer
	activeVideoErred bool
	retired          []*retiredVideo

	thumbs          map[string]*mygoui.Bitmap
	thumbItems      []domain.WallpaperItem
	thumbGen        uint64
	cancelThumbs    context.CancelFunc
	windowHidden    bool
	closed          bool
	cancelActiveCtx context.CancelFunc
}

func newWallpaperHost(win *mainWindow, st *store.Store, ctrl *app.Controller, paths store.Paths) *wallpaperHost {
	return &wallpaperHost{
		win:        win,
		st:         st,
		ctrl:       ctrl,
		paths:      paths,
		thumbs:     map[string]*mygoui.Bitmap{},
		decodeSlot: make(chan struct{}, 1),
	}
}

// Active returns the currently ready wallpaper bitmap/video for id on the main thread.
func (h *wallpaperHost) Active(id string) ui.WallpaperMedia {
	if h.closed || id == "" || id != h.activeID {
		return ui.WallpaperMedia{}
	}
	if h.activeBitmap != nil {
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

// Thumb returns a cached thumbnail bitmap on the main thread (populated for visible history cards).
func (h *wallpaperHost) Thumb(id string) mygoui.ImageSource {
	if h.closed || id == "" {
		return nil
	}
	bmp := h.thumbs[id]
	if bmp == nil {
		return nil
	}
	return bmp
}

// wallpaperTarget describes the physical viewport. Round the required long
// edge up to a bucket so a small resize need not decode another image.
type wallpaperTarget struct {
	pixels image.Point
	fit    domain.WallpaperFit
}

func (t wallpaperTarget) side(src image.Point) int {
	longest := max(src.X, src.Y)
	if src.X <= 0 || src.Y <= 0 || t.pixels.X <= 0 || t.pixels.Y <= 0 {
		return longest
	}
	x, y := float64(t.pixels.X)/float64(src.X), float64(t.pixels.Y)/float64(src.Y)
	scale := max(x, y)
	if t.fit == domain.WallpaperFitContain {
		scale = min(x, y)
	}
	const step = 256
	return min(longest, step*int(math.Ceil(float64(longest)*scale/step)))
}

func (h *wallpaperHost) target(fit domain.WallpaperFit) wallpaperTarget {
	w, height := h.win.ContentSize()
	scale := mygo.Screen.DisplayMatching(h.win.Bounds()).ScaleFactor
	if scale <= 0 {
		scale = 1
	}
	return wallpaperTarget{image.Pt(int(math.Ceil(float64(w)*scale)), int(math.Ceil(float64(height)*scale))), fit}
}

// Keep the current image during live resizing and monitor changes.
func (h *wallpaperHost) viewportChanged() {
	if h.closed || h.windowHidden || (h.activeBitmap == nil && h.activeLoadID == "") {
		return
	}
	if h.resizeTimer != nil {
		h.resizeTimer.Stop()
	}
	h.resizeGen++
	gen := h.resizeGen
	h.resizeTimer = time.AfterFunc(250*time.Millisecond, func() {
		h.win.Window.Update(func() {
			if !h.closed && !h.windowHidden && gen == h.resizeGen {
				h.resizeTimer = nil
				h.Sync()
			}
		})
	})
}

func (h *wallpaperHost) SetWindowHidden(hidden bool) {
	if h.closed || h.windowHidden == hidden {
		return
	}
	h.windowHidden = hidden
	if hidden {
		h.cancelPendingLoad()
		h.syncPlaybackState(true)
		h.cancelThumbBatch()
		clear(h.thumbs)
		return
	}
	h.Sync()
	h.loadThumbs()
}

// Sync reconciles active media on the UI thread. Returning to the displayed
// image must also invalidate an outstanding request for a different one.
func (h *wallpaperHost) Sync() {
	if h.closed || h.windowHidden {
		return
	}
	snap := h.ctrl.ViewSnapshot()
	tok := theme.Resolve(snap.Settings.ThemeID, snap.Settings.ThemeMode, snap.SystemDark)
	wp := snap.Settings.Wallpaper
	wantID := wp.IDFor(tok.IsDark())
	item, ok := findWallpaperItem(snap.Wallpapers, wantID)
	if wantID == "" || !ok {
		h.cancelPendingLoad()
		h.retireActive(false)
		h.activeID = ""
		return
	}
	var target wallpaperTarget
	if item.Kind == domain.WallpaperKindImage {
		target = h.target(wp.Fit)
	}
	if wantID == h.activeID && (h.activeBitmap == nil || h.activeSource.side(target) == h.activeSide) {
		h.cancelPendingLoad()
		h.syncPlaybackState(snap.Settings.ReducedMotion)
		return
	}
	if wantID == h.activeLoadID && target == h.loadTarget {
		return
	}
	h.startLoad(item, snap.Settings.ReducedMotion, target)
}

func (h *wallpaperHost) startLoad(item domain.WallpaperItem, reducedMotion bool, target wallpaperTarget) {
	h.cancelPendingLoad()
	fullPath, err := store.ResolveWallpaperFile(h.paths.WallpapersDir, item.ID)
	if err != nil {
		h.ctrl.SetNotice("无效的壁纸路径，已跳过加载")
		return
	}

	h.loadTarget = target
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

	pending, cancel := context.WithCancel(context.Background())
	h.cancelActiveCtx = cancel

	go func() {
		defer cancel()
		select {
		case h.decodeSlot <- struct{}{}:
			defer func() { <-h.decodeSlot }()
		case <-pending.Done():
			return
		}
		if pending.Err() != nil {
			return
		}
		ctx, stop := context.WithTimeout(pending, 15*time.Second)
		defer stop()
		raw, err := os.ReadFile(fullPath)
		var bmp *mygoui.Bitmap
		var dec mygoui.VideoDecoder
		var source wallpaperSource
		var side int
		if err == nil && ctx.Err() == nil {
			if item.Kind == domain.WallpaperKindAnimated {
				ext := strings.ToLower(filepath.Ext(fullPath))
				if ext == ".gif" {
					dec, err = mygoui.NewGIFDecoder(raw)
				} else {
					dec, err = mygoui.NewAPNGDecoder(raw)
				}
			} else {
				bmp, source, side, err = decodeWallpaper(raw, target)
			}
		}
		if ctx.Err() == context.Canceled {
			return
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		h.win.Window.Update(func() {
			if h.closed || gen != h.activeLoadGen {
				return
			}
			defer h.win.shell.Refresh()
			h.cancelActiveCtx = nil
			h.activeLoadID = ""
			if err != nil {
				h.ctrl.SetNotice("加载壁纸失败：" + err.Error())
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
				h.syncPlaybackState(h.ctrl.OverlaySnapshot().Settings.ReducedMotion)
				return
			}
			h.retireActive(false)
			h.activeID = item.ID
			h.activeKind = domain.WallpaperKindImage
			h.activeBitmap = bmp
			h.activeSource, h.activeSide = source, side
		})
	}()
}

type wallpaperSource struct {
	size      image.Point
	mayRotate bool
}

func (src wallpaperSource) side(target wallpaperTarget) int {
	// MyGo turns EXIF JPEGs upright. Reconsider both orientations on resize.
	side := target.side(src.size)
	if src.mayRotate {
		side = max(side, target.side(image.Pt(src.size.Y, src.size.X)))
	}
	return side
}

func decodeWallpaper(raw []byte, target wallpaperTarget) (*mygoui.Bitmap, wallpaperSource, int, error) {
	cfg, format, err := store.WallpaperImageConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, wallpaperSource{}, 0, err
	}
	src := wallpaperSource{image.Pt(cfg.Width, cfg.Height), format == "jpeg" && bytes.Contains(raw, []byte("Exif\x00\x00"))}
	side := src.side(target)
	bmp, err := decodeScaledBitmap(raw, side)
	return bmp, src, side, err
}

func (h *wallpaperHost) cancelThumbBatch() {
	h.thumbGen++
	if h.cancelThumbs != nil {
		h.cancelThumbs()
		h.cancelThumbs = nil
	}
}

// Owned by the UI thread; items is an immutable viewport, not the full history.
func (h *wallpaperHost) setThumbViewport(items []domain.WallpaperItem) {
	if h.closed || slices.Equal(items, h.thumbItems) {
		return
	}
	h.cancelThumbBatch()
	h.thumbItems = items
	for id := range h.thumbs {
		if _, ok := findWallpaperItem(items, id); !ok {
			delete(h.thumbs, id)
		}
	}
	h.loadThumbs()
}

// Read visible thumbnails serially, then publish them in one refresh.
func (h *wallpaperHost) loadThumbs() {
	if h.closed || h.windowHidden {
		return
	}
	var pending []domain.WallpaperItem
	for _, it := range h.thumbItems {
		if it.ThumbFile != "" && h.thumbs[it.ID] == nil {
			pending = append(pending, it)
		}
	}
	if len(pending) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancelThumbs = cancel
	gen := h.thumbGen
	go func() {
		defer cancel()
		ready := make(map[string]*mygoui.Bitmap, len(pending))
		for _, it := range pending {
			if ctx.Err() != nil {
				return
			}
			path, err := store.ResolveWallpaperFile(h.paths.WallpaperThumbsDir, it.ThumbFile)
			if err != nil {
				continue
			}
			raw, err := readCoverFile(path)
			if err != nil || ctx.Err() != nil {
				continue
			}
			if bmp, err := mygoui.DecodeBitmapScaled(raw, 320); err == nil {
				ready[it.ID] = bmp
			}
		}
		if ctx.Err() != nil || len(ready) == 0 {
			return
		}
		h.win.Window.Update(func() {
			if h.closed || gen != h.thumbGen {
				return
			}
			for id, bmp := range ready {
				h.thumbs[id] = bmp
			}
			h.win.shell.Refresh()
		})
	}()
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
			Parent: h.win.Window,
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
	// Keep the current viewport until the store confirms deletion. Otherwise
	// a failed delete can leave unrelated cards waiting for a lost batch.
	delete(h.thumbs, id)
}

func (h *wallpaperHost) retireActive(immediate bool) {
	h.activeBitmap = nil
	h.activeSource = wallpaperSource{}
	h.activeSide = 0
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
	h.activeLoadGen++
	h.activeLoadID = ""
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
	h.cancelThumbBatch()
	h.thumbItems = nil
	if h.resizeTimer != nil {
		h.resizeTimer.Stop()
	}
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
