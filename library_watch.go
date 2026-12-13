package main

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

func (h *audioHost) finishScan() {
	h.scanRunning = false
	if h.scanQueued {
		h.RescanLocal()
		return
	}
	h.ctrl.SetLibraryBusy(false)
}

func libraryWatchOptions(root string, paths store.Paths) mygo.FileWatchOptions {
	return mygo.FileWatchOptions{Recursive: true, MaxEntries: 200000, Debounce: 900 * time.Millisecond, MaxDelay: 5 * time.Second,
		Ignore: func(path string, isDir bool) bool {
			if !isDir {
				return !source.IsLibraryFile(path)
			}
			full := filepath.Join(root, filepath.FromSlash(path))
			return full == paths.CoversCacheDir || full == paths.WallpaperThumbsDir || full == store.ArtworkDir(paths.DataDir)
		}}
}

func (h *audioHost) watchFolders(folders []string) {
	if slices.Equal(h.watched, folders) {
		return
	}
	if h.watchCancel != nil {
		h.watchCancel()
	}
	h.watched = slices.Clone(folders)
	h.watchGen++
	gen := h.watchGen
	ctx, cancel := context.WithCancel(context.Background())
	h.watchCancel = cancel
	paths := h.currentPaths()
	for _, root := range folders {
		go func() {
			notify := func() {
				h.win.Update(func() {
					if h.closed || gen != h.watchGen {
						return
					}
					if h.scanRunning {
						h.scanQueued = true
						return
					}
					h.RescanLocal()
				})
			}
			retry := false
			for ctx.Err() == nil {
				w, err := mygo.WatchFiles(ctx, root, libraryWatchOptions(root, paths))
				if err == nil {
					if retry {
						notify()
					}
					for {
						if _, err = w.Next(ctx); err != nil {
							break
						}
						notify()
					}
					_ = w.Close()
				}
				if !retry && ctx.Err() == nil {
					h.win.Update(func() {
						if !h.closed && gen == h.watchGen {
							h.ctrl.SetToast("曲库监视暂时不可用，将自动重试")
						}
					})
				}
				retry = true
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Minute):
				}
			}
		}()
	}
}
