package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"musicforev/internal/domain"
)

// SettingsRepository persists AppSettings asynchronously off the UI thread.
type SettingsRepository interface {
	SaveSettings(ctx context.Context, settings domain.AppSettings) error
}

// Options wires dependencies and host notification hooks into Controller.
type Options struct {
	Settings           domain.AppSettings
	InitialWarnings    []string
	Storage            domain.StorageInfo
	SystemDark         bool
	Repo               SettingsRepository
	PostUpdate         func(fn func())
	OnThemeModeChanged func(mode domain.ThemeMode)
}

type saveRequest struct {
	seq      uint64
	settings domain.AppSettings
}

// Controller holds canonical application state and dispatches user actions.
type Controller struct {
	mu                 sync.RWMutex
	section            domain.NavSection
	settings           domain.AppSettings
	storage            domain.StorageInfo
	systemDark         bool
	nowPlayingOpen     bool
	statusNotice       string
	saveSeq            uint64
	repo               SettingsRepository
	postUpdate         func(fn func())
	onThemeModeChanged func(mode domain.ThemeMode)

	saveCh   chan saveRequest
	saveDone chan struct{}
	closeMu  sync.Mutex
	closed   bool
}

// New constructs a Controller from normalized settings and starts the serialized background saver if Repo is set.
func New(opts Options) *Controller {
	normalized, warnings := opts.Settings.Normalize()
	allWarnings := make([]string, 0, len(opts.InitialWarnings)+len(warnings))
	allWarnings = append(allWarnings, opts.InitialWarnings...)
	allWarnings = append(allWarnings, warnings...)

	c := &Controller{
		section:            domain.NavLibrary,
		settings:           normalized,
		storage:            opts.Storage,
		systemDark:         opts.SystemDark,
		statusNotice:       strings.Join(allWarnings, "；"),
		repo:               opts.Repo,
		postUpdate:         opts.PostUpdate,
		onThemeModeChanged: opts.OnThemeModeChanged,
	}
	if c.repo != nil {
		c.saveCh = make(chan saveRequest, 1)
		c.saveDone = make(chan struct{})
		go c.runSaveLoop()
	}
	return c
}

// SetHooks configures window-thread update and theme callbacks after the window is created.
func (c *Controller) SetHooks(postUpdate func(fn func()), onThemeModeChanged func(mode domain.ThemeMode)) {
	c.mu.Lock()
	c.postUpdate = postUpdate
	c.onThemeModeChanged = onThemeModeChanged
	c.mu.Unlock()
}

// Snapshot returns a safe copy of current state for a single UI view pass.
func (c *Controller) Snapshot() domain.Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return domain.Snapshot{
		Section:        c.section,
		Settings:       c.settings.Clone(),
		SystemDark:     c.systemDark,
		NowPlayingOpen: c.nowPlayingOpen,
		StatusNotice:   c.statusNotice,
		Storage:        c.storage,
	}
}

// CloseShouldHide reports whether closing the main window should hide it to the tray instead of quitting.
func (c *Controller) CloseShouldHide() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.settings.CloseAction == domain.CloseActionTray
}

// SetSystemDark updates the observed OS color scheme polarity.
func (c *Controller) SetSystemDark(dark bool) {
	c.mu.Lock()
	c.systemDark = dark
	c.mu.Unlock()
}

// Dispatch applies a discrete user action and enqueues settings persistence when preferences change.
func (c *Controller) Dispatch(action domain.Action) {
	var (
		shouldSave   bool
		saveSnapshot domain.AppSettings
		seq          uint64
		themeHook    func(domain.ThemeMode)
		newThemeMode domain.ThemeMode
	)

	c.mu.Lock()
	switch action.Kind {
	case domain.ActionNavigate:
		if action.Section.Valid() {
			c.section = action.Section
			c.nowPlayingOpen = false
		}
	case domain.ActionSetThemeMode:
		if action.ThemeMode.Valid() && c.settings.ThemeMode != action.ThemeMode {
			c.settings.ThemeMode = action.ThemeMode
			shouldSave = true
			themeHook = c.onThemeModeChanged
			newThemeMode = action.ThemeMode
		}
	case domain.ActionSetCloseAction:
		if action.CloseAction.Valid() && c.settings.CloseAction != action.CloseAction {
			c.settings.CloseAction = action.CloseAction
			shouldSave = true
		}
	case domain.ActionSetFluidInMain:
		if c.settings.FluidInMainWindow != action.BoolValue {
			c.settings.FluidInMainWindow = action.BoolValue
			shouldSave = true
		}
	case domain.ActionSetReducedMotion:
		if c.settings.ReducedMotion != action.BoolValue {
			c.settings.ReducedMotion = action.BoolValue
			shouldSave = true
		}
	case domain.ActionSetNowPlayingOpen:
		c.nowPlayingOpen = action.BoolValue
	case domain.ActionToggleNowPlaying:
		c.nowPlayingOpen = !c.nowPlayingOpen
	case domain.ActionDismissNotice:
		c.statusNotice = ""
	}
	if shouldSave {
		c.saveSeq++
		seq = c.saveSeq
		saveSnapshot = c.settings.Clone()
	}
	c.mu.Unlock()

	if themeHook != nil {
		themeHook(newThemeMode)
	}
	if shouldSave {
		c.enqueueSave(saveRequest{seq: seq, settings: saveSnapshot})
	}
}

func (c *Controller) enqueueSave(req saveRequest) {
	if c.saveCh == nil {
		return
	}
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return
	}
	// Coalesce burst changes so only the latest settings snapshot is flushed.
	select {
	case <-c.saveCh:
	default:
	}
	c.saveCh <- req
}

func (c *Controller) runSaveLoop() {
	defer close(c.saveDone)
	for req := range c.saveCh {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := c.repo.SaveSettings(ctx, req.settings)
		cancel()

		c.mu.RLock()
		latest := req.seq == c.saveSeq
		post := c.postUpdate
		c.mu.RUnlock()
		if !latest {
			continue
		}
		apply := func() {
			c.mu.Lock()
			if req.seq == c.saveSeq {
				if err != nil {
					c.statusNotice = "保存设置失败：" + err.Error()
				} else if strings.HasPrefix(c.statusNotice, "保存设置失败：") {
					c.statusNotice = ""
				}
			}
			c.mu.Unlock()
		}
		if post != nil {
			post(apply)
		} else {
			apply()
		}
	}
}

// Close flushes any queued settings write before application shutdown completes.
func (c *Controller) Close() {
	if c.saveCh == nil {
		return
	}
	c.closeMu.Lock()
	if !c.closed {
		c.closed = true
		close(c.saveCh)
	}
	c.closeMu.Unlock()
	<-c.saveDone
}
