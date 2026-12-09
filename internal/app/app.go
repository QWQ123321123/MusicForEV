package app

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"musicforev/internal/domain"
)

// SettingsRepository persists AppSettings asynchronously off the UI thread.
type SettingsRepository interface {
	SaveSettings(ctx context.Context, settings domain.AppSettings) error
}

// Hooks connects Controller side effects to window-thread and host platform handlers.
type Hooks struct {
	PostUpdate         func(fn func())
	OnThemeModeChanged func(mode domain.ThemeMode)
	OnPickWallpaper    func(slot domain.WallpaperSlot)
	OnDeleteWallpaper  func(id string)
	OnAppearanceSync   func()
}

// Options wires dependencies and host notification hooks into Controller.
type Options struct {
	Settings        domain.AppSettings
	InitialWarnings []string
	Storage         domain.StorageInfo
	Wallpapers      []domain.WallpaperItem
	SystemDark      bool
	Repo            SettingsRepository
	// Legacy convenience callbacks kept for focused unit tests.
	PostUpdate         func(fn func())
	OnThemeModeChanged func(mode domain.ThemeMode)
}

type saveRequest struct {
	seq      uint64
	settings domain.AppSettings
}

// Controller holds canonical application state and dispatches user actions.
type Controller struct {
	mu             sync.RWMutex
	section        domain.NavSection
	settings       domain.AppSettings
	storage        domain.StorageInfo
	wallpapers     []domain.WallpaperItem
	wallpaperBusy  bool
	systemDark     bool
	nowPlayingOpen bool
	statusNotice   string
	saveSeq        uint64
	repo           SettingsRepository
	hooks          Hooks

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

	live := slices.Clone(opts.Wallpapers)
	pruned := pruneMissingWallpaperBindings(&normalized, live)

	c := &Controller{
		section:      domain.NavLibrary,
		settings:     normalized,
		storage:      opts.Storage,
		wallpapers:   live,
		systemDark:   opts.SystemDark,
		statusNotice: strings.Join(allWarnings, "；"),
		repo:         opts.Repo,
		hooks: Hooks{
			PostUpdate:         opts.PostUpdate,
			OnThemeModeChanged: opts.OnThemeModeChanged,
		},
	}
	if c.repo != nil {
		c.saveCh = make(chan saveRequest, 1)
		c.saveDone = make(chan struct{})
		go c.runSaveLoop()
		if pruned {
			c.saveSeq++
			c.enqueueSave(saveRequest{seq: c.saveSeq, settings: c.settings.Clone()})
		}
	}
	return c
}

func pruneMissingWallpaperBindings(s *domain.AppSettings, items []domain.WallpaperItem) bool {
	if s.Wallpaper.LightID == "" && s.Wallpaper.DarkID == "" {
		return false
	}
	has := func(id string) bool {
		if id == "" {
			return true
		}
		for _, it := range items {
			if it.ID == id {
				return true
			}
		}
		return false
	}
	changed := false
	if !has(s.Wallpaper.LightID) {
		s.Wallpaper.LightID = ""
		changed = true
	}
	if !has(s.Wallpaper.DarkID) {
		s.Wallpaper.DarkID = ""
		changed = true
	}
	return changed
}

// SetHooks configures window-thread update and platform callbacks after the window is created.
func (c *Controller) SetHooks(hooks Hooks) {
	c.mu.Lock()
	c.hooks = hooks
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
		Wallpapers:     slices.Clone(c.wallpapers),
		WallpaperBusy:  c.wallpaperBusy,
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
	syncHook := c.hooks.OnAppearanceSync
	c.mu.Unlock()
	if syncHook != nil {
		syncHook()
	}
}

// SetWallpaperBusy toggles the non-blocking busy marker while importing or removing a wallpaper.
func (c *Controller) SetWallpaperBusy(busy bool) {
	c.mu.Lock()
	c.wallpaperBusy = busy
	c.mu.Unlock()
}

// SetNotice displays a non-fatal banner message in the main workspace.
func (c *Controller) SetNotice(msg string) {
	c.mu.Lock()
	c.statusNotice = msg
	c.mu.Unlock()
}

// ApplyWallpaperImported updates the managed list, binds item.ID to slot, clears busy state, and persists settings.
func (c *Controller) ApplyWallpaperImported(slot domain.WallpaperSlot, item domain.WallpaperItem, all []domain.WallpaperItem) {
	c.mu.Lock()
	c.wallpapers = slices.Clone(all)
	c.wallpaperBusy = false
	if slot == domain.WallpaperSlotDark {
		c.settings.Wallpaper.DarkID = item.ID
	} else {
		c.settings.Wallpaper.LightID = item.ID
	}
	c.saveSeq++
	seq := c.saveSeq
	snap := c.settings.Clone()
	syncHook := c.hooks.OnAppearanceSync
	c.mu.Unlock()

	c.enqueueSave(saveRequest{seq: seq, settings: snap})
	if syncHook != nil {
		syncHook()
	}
}

// ApplyWallpaperDeleted refreshes the history list after disk deletion completes.
func (c *Controller) ApplyWallpaperDeleted(all []domain.WallpaperItem) {
	c.mu.Lock()
	c.wallpapers = slices.Clone(all)
	c.wallpaperBusy = false
	pruned := pruneMissingWallpaperBindings(&c.settings, c.wallpapers)
	var (
		seq  uint64
		snap domain.AppSettings
	)
	if pruned {
		c.saveSeq++
		seq = c.saveSeq
		snap = c.settings.Clone()
	}
	syncHook := c.hooks.OnAppearanceSync
	c.mu.Unlock()

	if pruned {
		c.enqueueSave(saveRequest{seq: seq, settings: snap})
	}
	if syncHook != nil {
		syncHook()
	}
}

// ClearWallpaperBindings detaches id from both light and dark slots immediately (before closing & unlinking on disk).
func (c *Controller) ClearWallpaperBindings(id string) {
	if id == "" {
		return
	}
	c.mu.Lock()
	changed := false
	if c.settings.Wallpaper.LightID == id {
		c.settings.Wallpaper.LightID = ""
		changed = true
	}
	if c.settings.Wallpaper.DarkID == id {
		c.settings.Wallpaper.DarkID = ""
		changed = true
	}
	var (
		seq  uint64
		snap domain.AppSettings
	)
	if changed {
		c.saveSeq++
		seq = c.saveSeq
		snap = c.settings.Clone()
	}
	c.mu.Unlock()

	if changed {
		c.enqueueSave(saveRequest{seq: seq, settings: snap})
	}
}

// Dispatch applies a discrete user action and triggers persistence or host callbacks when needed.
func (c *Controller) Dispatch(action domain.Action) {
	var (
		shouldSave   bool
		syncMedia    bool
		saveSnapshot domain.AppSettings
		seq          uint64
		themeHook    func(domain.ThemeMode)
		newThemeMode domain.ThemeMode
		pickHook     func(domain.WallpaperSlot)
		pickSlot     domain.WallpaperSlot
		deleteHook   func(string)
		deleteID     string
		syncHook     func()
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
			syncMedia = true
			themeHook = c.hooks.OnThemeModeChanged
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
			syncMedia = true
		}
	case domain.ActionPickWallpaper:
		if action.WallpaperSlot.Valid() && !c.wallpaperBusy {
			pickHook = c.hooks.OnPickWallpaper
			pickSlot = action.WallpaperSlot
		}
	case domain.ActionSelectWallpaper:
		if action.WallpaperSlot.Valid() && c.wallpaperExistsOrEmpty(action.StringValue) {
			if action.WallpaperSlot == domain.WallpaperSlotDark {
				if c.settings.Wallpaper.DarkID != action.StringValue {
					c.settings.Wallpaper.DarkID = action.StringValue
					shouldSave = true
					syncMedia = true
				}
			} else if c.settings.Wallpaper.LightID != action.StringValue {
				c.settings.Wallpaper.LightID = action.StringValue
				shouldSave = true
				syncMedia = true
			}
		}
	case domain.ActionApplyWallpaperBoth:
		if c.wallpaperExistsOrEmpty(action.StringValue) &&
			(c.settings.Wallpaper.LightID != action.StringValue || c.settings.Wallpaper.DarkID != action.StringValue) {
			c.settings.Wallpaper.LightID = action.StringValue
			c.settings.Wallpaper.DarkID = action.StringValue
			shouldSave = true
			syncMedia = true
		}
	case domain.ActionDeleteWallpaper:
		if action.StringValue != "" && !c.wallpaperBusy {
			deleteHook = c.hooks.OnDeleteWallpaper
			deleteID = action.StringValue
		}
	case domain.ActionSetWallpaperFit:
		if action.WallpaperFit.Valid() && c.settings.Wallpaper.Fit != action.WallpaperFit {
			c.settings.Wallpaper.Fit = action.WallpaperFit
			shouldSave = true
		}
	case domain.ActionSetWallpaperAnchor:
		next := c.settings.Wallpaper
		next.AnchorX = action.FloatX
		next.AnchorY = action.FloatY
		next = next.Normalize()
		if next.AnchorX != c.settings.Wallpaper.AnchorX || next.AnchorY != c.settings.Wallpaper.AnchorY {
			c.settings.Wallpaper = next
			shouldSave = true
		}
	case domain.ActionSetWallpaperScrim:
		next := c.settings.Wallpaper
		next.ScrimOpacity = action.FloatValue
		next = next.Normalize()
		if next.ScrimOpacity != c.settings.Wallpaper.ScrimOpacity {
			c.settings.Wallpaper = next
			shouldSave = true
		}
	case domain.ActionSetWallpaperBlur:
		next := c.settings.Wallpaper
		next.Blur = action.FloatValue
		next = next.Normalize()
		if next.Blur != c.settings.Wallpaper.Blur {
			c.settings.Wallpaper = next
			shouldSave = true
		}
	case domain.ActionSetWallpaperOverlay:
		if c.settings.Wallpaper.ApplyToNowPlaying != action.BoolValue {
			c.settings.Wallpaper.ApplyToNowPlaying = action.BoolValue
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
	if syncMedia {
		syncHook = c.hooks.OnAppearanceSync
	}
	c.mu.Unlock()

	if themeHook != nil {
		themeHook(newThemeMode)
	}
	if shouldSave {
		c.enqueueSave(saveRequest{seq: seq, settings: saveSnapshot})
	}
	if syncHook != nil {
		syncHook()
	}
	if pickHook != nil {
		pickHook(pickSlot)
	}
	if deleteHook != nil {
		deleteHook(deleteID)
	}
}

func (c *Controller) wallpaperExistsOrEmpty(id string) bool {
	if id == "" {
		return true
	}
	for _, it := range c.wallpapers {
		if it.ID == id {
			return true
		}
	}
	return false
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
	// Coalesce burst slider/toggle updates so only the latest settings snapshot is flushed.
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
		post := c.hooks.PostUpdate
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
