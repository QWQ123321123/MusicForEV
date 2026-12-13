package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

func validCoverSize(raw []byte) bool {
	if len(raw) == 0 || len(raw) > 16<<20 {
		return false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	return err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 24_000_000/cfg.Height
}
func readCoverFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, errors.New("封面须为不超过 16 MiB 的图片")
	}
	raw, err := io.ReadAll(io.LimitReader(f, (16<<20)+1))
	if err != nil {
		return nil, err
	}
	if !validCoverSize(raw) {
		return nil, errors.New("图片无法读取或超过 2400 万像素")
	}
	return raw, nil
}
func readArtwork(paths store.Paths, ref string) ([]byte, error) {
	dir := paths.CoversCacheDir
	if name, ok := strings.CutPrefix(ref, domain.LockedCoverPrefix); ok {
		dir = store.ArtworkDir(paths.DataDir)
		ref = name
	}
	path, err := store.ResolveWallpaperFile(dir, ref)
	if err != nil {
		return nil, err
	}
	return readCoverFile(path)
}
func (h *audioHost) loadMediaArt(tr domain.Track) {
	paths := h.currentPaths()
	ref := tr.CoverRef
	if isRemoteCoverURL(ref) {
		ref = remoteCoverDiskFilename(tr.SourceID, ref)
	}
	go func() {
		raw, err := readArtwork(paths, ref)
		if err != nil || h.coverJobs.Err() != nil {
			return
		}
		h.win.Update(func() {
			if h.closed || h.playbackPin != tr.CoverRef {
				return
			}
			if e := h.covers[tr.CoverRef]; e != nil {
				e.rawBytes = raw
				h.syncNowPlaying(h.ctrl.ViewSnapshot().Playback)
			}
		})
	}()
}

func (h *audioHost) resetViewport() {
	h.viewportGen++
	h.viewportQueue = nil
	h.viewportMissing = nil
	if h.viewportTimer != nil {
		h.viewportTimer.Stop()
		h.viewportTimer = nil
	}
}
func (p lazyMediaProvider) ArtworkViewport(section domain.NavSection, rows []domain.Track, anchor domain.TrackKey) {
	h := p.audio()
	if h == nil || h.closed {
		return
	}
	h.resetViewport()
	gen := h.viewportGen
	h.viewportTimer = time.AfterFunc(55*time.Millisecond, func() {
		h.win.Update(func() {
			if h.closed || gen != h.viewportGen || h.ctrl.ViewSnapshot().Section != section {
				return
			}
			h.setPinnedCovers(h.trackCoverRefs(rows, maxPinnedCovers))
			h.viewportQueue = rows
			h.pumpViewport()
			h.viewportMissing = rows
			h.pumpMissingViewport()
			if section == domain.NavLibrary && anchor != "" {
				h.ctrl.Dispatch(domain.Action{Kind: domain.ActionLibraryAnchor, TrackKey: anchor})
			}
		})
	})
}

// Only the latest window waits for capacity; rapid scrolling never queues an entire library.
func (h *audioHost) pumpViewport() {
	for !h.closed && len(h.viewportQueue) > 0 && len(h.coverInFlight) < 12 {
		tr := h.viewportQueue[0]
		h.viewportQueue = h.viewportQueue[1:]
		h.prefetchTrackCoverRef(tr.SourceID, tr.CoverRef)
	}
}

// Startup lookups may already occupy all slots. Keep only the latest visible
// batch and resume as lookups finish, rather than losing those rows until play.
func (h *audioHost) pumpMissingViewport() {
	for !h.closed && len(h.viewportMissing) > 0 && len(h.coverResolveInFlight) < maxMissingCoverResolve {
		tr := h.viewportMissing[0]
		h.viewportMissing = h.viewportMissing[1:]
		h.ensureLocalCover(tr)
	}
}

func (h *libraryHost) editArtwork(tr domain.Track, kind domain.ActionKind) {
	if h.artGates == nil {
		h.artGates = map[domain.TrackKey]*genGate{}
	}
	gate := h.artGates[tr.Key]
	if gate == nil {
		gate = &genGate{}
		h.artGates[tr.Key] = gate
	}
	gen, ctx, cancel := gate.next(context.Background(), 0)
	a := h.audHost
	paths := a.currentPaths()
	go func() {
		defer cancel()
		defer func() {
			h.win.Update(func() {
				if gate.isCurrent(gen) && h.artGates[tr.Key] == gate {
					delete(h.artGates, tr.Key)
				}
			})
		}()
		fail := func(err error) {
			if ctx.Err() == nil && gate.isCurrent(gen) {
				h.postNotice("封面未更改：" + err.Error())
			}
		}
		var ref string
		if kind != domain.ActionUnlockCover {
			var raw []byte
			var err error
			if kind == domain.ActionReplaceCover {
				files, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: h.win, Title: "更换并锁定封面", Filters: []mygo.FileFilter{{Name: "封面图片", Extensions: []string{"jpg", "jpeg", "png"}}}})
				if e != nil {
					fail(e)
					return
				}
				if len(files) == 0 || ctx.Err() != nil {
					return
				}
				raw, err = readCoverFile(files[0])
			} else {
				name := tr.CoverRef
				if isRemoteCoverURL(name) {
					name = remoteCoverDiskFilename(tr.SourceID, name)
				}
				raw, err = readArtwork(paths, name)
				if err != nil && isRemoteCoverURL(tr.CoverRef) && a.remoteCoverFetcher != nil {
					fetch, stop := context.WithTimeout(ctx, 10*time.Second)
					raw, err = a.remoteCoverFetcher(fetch, tr.SourceID, tr.CoverRef)
					stop()
				}
			}
			if err != nil {
				fail(err)
				return
			}
			if !validCoverSize(raw) {
				fail(errors.New("图片过大或格式不支持"))
				return
			}
			if _, err = mygoui.DecodeBitmapScaled(raw, coverDecodeMaxSide); err != nil {
				fail(err)
				return
			}
			if ctx.Err() != nil {
				return
			}
			name := source.PersistCoverBytes(store.ArtworkDir(paths.DataDir), raw, "")
			if name == "" {
				fail(errors.New("无法保存图片"))
				return
			}
			ref = domain.LockedCoverPrefix + name
		}
		if err := h.st.SetArtwork(ctx, tr.Key, ref); err != nil {
			fail(err)
			return
		}
		updated, err := h.st.GetTracksByKeys(ctx, []domain.TrackKey{tr.Key})
		if err != nil {
			fail(err)
			return
		}
		h.win.Update(func() {
			if h.isClosed() || !gate.isCurrent(gen) {
				return
			}
			a.clearCoverMisses()
			if current, ok := updated[tr.Key]; ok {
				a.engine.ReplaceTrackCover(tr.Key, current.CoverRef)
				a.prefetchTrackCoverRef(current.SourceID, current.CoverRef)
			}
			if ref == "" {
				h.ctrl.SetToast("已恢复自动封面")
			} else {
				h.ctrl.SetToast("封面已锁定")
			}
			h.RefreshAll()
		})
	}()
}

func (h *libraryHost) coverBatch(start bool) {
	h.batchGate.cancelCurrent()
	h.ctrl.SetCoverProgress("")
	if !start {
		h.ctrl.SetToast("已停止补图，保留已补全的封面")
		h.RefreshAll()
		return
	}
	a := h.audHost
	tracks := h.ctrl.ViewSnapshot().LibraryTracks
	var providers []source.SearchProvider
	if a.coverProviders != nil && a.remoteCoverFetcher != nil {
		providers = a.coverProviders()
	}
	gen, ctx, cancel := h.batchGate.next(context.Background(), 0)
	h.ctrl.SetCoverProgress("准备中")
	go func() {
		defer cancel()
		var missing []domain.Track
		for _, tr := range tracks {
			if tr.SourceID == source.LocalSourceID && tr.Available && tr.CoverRef == "" {
				missing = append(missing, tr)
			}
		}
		count := 0
		last := time.Time{}
		for i, tr := range missing {
			if ctx.Err() != nil {
				return
			}
			if time.Since(last) > 500*time.Millisecond {
				last = time.Now()
				progress := fmt.Sprintf("%d/%d", i+1, len(missing))
				h.win.Update(func() {
					if !h.isClosed() && h.batchGate.isCurrent(gen) {
						h.ctrl.SetCoverProgress(progress)
					}
				})
			}
			select {
			case a.coverResolveSem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			name := a.resolveLocalCover(ctx, tr, providers)
			<-a.coverResolveSem
			if name != "" {
				count++
			}
		}
		h.win.Update(func() {
			if h.isClosed() || !h.batchGate.isCurrent(gen) {
				return
			}
			h.ctrl.SetCoverProgress("")
			h.ctrl.SetToast(fmt.Sprintf("检查 %d 首缺图本地歌曲，已匹配 %d 首", len(missing), count))
			if count > 0 {
				h.RefreshAll()
			}
		})
	}()
}
