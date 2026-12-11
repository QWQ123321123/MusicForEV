package main

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/store"
	"musicforev/internal/theme"
)

// themeHost owns the hot-reloading user JSON theme registry and debounced directory watcher.
type themeHost struct {
	win   *mygo.Window
	ctrl  *app.Controller
	paths store.Paths
	reg   *theme.Registry

	onThemesReloaded func()

	mu      sync.Mutex
	cancel  context.CancelFunc
	watcher *mygo.FileWatcher
	closed  bool
}

func newThemeHost(win *mygo.Window, ctrl *app.Controller, paths store.Paths) *themeHost {
	return &themeHost{
		win:   win,
		ctrl:  ctrl,
		paths: paths,
		reg:   theme.NewRegistry(),
	}
}

// ResolveTheme satisfies ui.ThemeResolver safely from any frame.
func (h *themeHost) ResolveTheme(themeID string, mode domain.ThemeMode, systemDark bool) theme.Tokens {
	if h == nil || h.reg == nil {
		return theme.Resolve(themeID, mode, systemDark)
	}
	return h.reg.Resolve(themeID, mode, systemDark)
}

// Start performs the initial themes directory load and starts a debounced mygo.WatchFiles loop.
func (h *themeHost) Start() {
	if h == nil {
		return
	}
	h.reloadInternal(false)

	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		cancel()
		return
	}
	h.cancel = cancel
	h.mu.Unlock()

	go func() {
		w, err := mygo.WatchFiles(ctx, h.paths.ThemesDir, mygo.FileWatchOptions{
			Debounce: 250 * time.Millisecond,
			MaxDelay: 800 * time.Millisecond,
		})
		if err != nil {
			log.Printf("watch themes dir: %v", err)
			return
		}
		h.mu.Lock()
		if h.closed {
			h.mu.Unlock()
			_ = w.Close()
			return
		}
		h.watcher = w
		h.mu.Unlock()

		for {
			events, err := w.Next(ctx)
			if err != nil {
				return
			}
			if len(events) == 0 {
				continue
			}
			h.reloadInternal(true)
		}
	}()
}

// Reload rescans <themesDir>/*.json immediately on user request.
func (h *themeHost) Reload() {
	if h == nil {
		return
	}
	go h.reloadInternal(true)
}

// OpenDir opens <themesDir> in the system file manager.
func (h *themeHost) OpenDir() {
	if h == nil || strings.TrimSpace(h.paths.ThemesDir) == "" {
		return
	}
	if err := mygo.Shell.OpenPath(h.paths.ThemesDir); err != nil {
		log.Printf("open themes dir: %v", err)
		h.win.Update(func() {
			h.ctrl.SetNotice("无法打开主题目录：" + err.Error())
		})
	}
}

func (h *themeHost) reloadInternal(announce bool) {
	warnings := h.reg.LoadDir(h.paths.ThemesDir)
	options := h.reg.Options()
	h.win.Update(func() {
		h.mu.Lock()
		closed := h.closed
		h.mu.Unlock()
		if closed {
			return
		}
		h.ctrl.SetThemes(options)
		if len(warnings) > 0 {
			h.ctrl.SetNotice(strings.Join(warnings, "；"))
		} else if announce {
			customCount := max(len(options)-len(theme.BuiltinOptions()), 0)
			if customCount > 0 {
				h.ctrl.SetNotice("已热重载主题目录")
			}
		}
		if h.onThemesReloaded != nil {
			h.onThemesReloaded()
		}
	})
}

// Close stops the themes directory watcher cleanly.
func (h *themeHost) Close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.closed = true
	cancel := h.cancel
	w := h.watcher
	h.cancel = nil
	h.watcher = nil
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if w != nil {
		_ = w.Close()
	}
}
