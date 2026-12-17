package app

import (
	"context"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// SettingsRepository persists AppSettings asynchronously off the UI thread.
type SettingsRepository interface {
	SaveSettings(ctx context.Context, settings domain.AppSettings) error
}

// Hooks connects Controller side effects to window-thread and host platform handlers.
type Hooks struct {
	PostUpdate          func(fn func())
	OnThemeModeChanged  func(mode domain.ThemeMode)
	OnPickWallpaper     func(slot domain.WallpaperSlot)
	OnDeleteWallpaper   func(id string)
	OnAppearanceSync    func()
	OnAddLocalFolder    func()
	OnRescanLocal       func()
	OnRemoveLocalFolder func(folder string)
	OnPlaybackAction    func(action domain.Action)
	OnPickCacheDir      func()
	OnResetCacheDir     func()
	OnCacheMaxBytes     func(maxBytes int64)
	OnClearAudioCache   func()
	OnDownloadAction    func(action domain.Action)
	OnPluginAction      func(action domain.Action)
	OnMarketAction      func(action domain.Action)
	OnLibraryAction     func(action domain.Action)
	// OnSectionShown runs when a primary section becomes the visible page
	// again, either through navigation or by closing the collection overlay.
	OnSectionShown       func(section domain.NavSection)
	OnFullscreenChanged  func(fullscreen bool)
	OnOverlaySync        func()
	OnLyricOffsetChanged func(key domain.TrackKey, offsetMS int64)
	OnReloadThemes       func()
	OnOpenThemesDir      func()
	OnAutoUpdateChecks   func(bool)
	OnCheckUpdate        func()
	OnInstallUpdate      func()
	OnRelaunchUpdate     func()
}

// Options wires dependencies and host notification hooks into Controller.
type Options struct {
	Settings        domain.AppSettings
	InitialWarnings []string
	Storage         domain.StorageInfo
	Wallpapers      []domain.WallpaperItem
	LibraryTracks   []domain.Track
	LibraryLoading  bool
	Playback        domain.PlaybackSnapshot
	Cache           domain.CacheStats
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
	mu                 sync.RWMutex
	section            domain.NavSection
	settings           domain.AppSettings
	storage            domain.StorageInfo
	wallpapers         []domain.WallpaperItem
	wallpaperBusy      bool
	catalogRevision    uint64
	libraryTracks      []domain.Track
	libraryAllTracks   []domain.Track
	libraryLoading     bool
	libraryBusy        bool
	coverProgress      string
	libraryFiltering   bool
	libraryFilter      domain.LibraryFilter
	trackMeta          map[domain.TrackKey]domain.TrackUserSummary
	inspectedKey       domain.TrackKey
	playlists          domain.PlaylistsState
	tags               domain.TagsState
	smartPlaylists     domain.SmartPlaylistsState
	relink             *domain.RelinkState
	stats              domain.StatsReport
	systemDark         bool
	themes             []domain.ThemeOption
	ambient            domain.AmbientPalette
	nowPlayingOpen     bool
	fullscreen         bool
	queueOpen          bool
	commandPaletteOpen bool
	lyricOffsetMS      int64
	playback           domain.PlaybackSnapshot
	cacheStats         domain.CacheStats
	downloads          []domain.DownloadRecord
	downloadByKey      map[domain.TrackKey]domain.DownloadRecord
	plugins            []domain.PluginInfo
	selectedPluginID   string
	importPreview      *domain.PluginImportPreview
	market             domain.MarketState
	pluginOrigins      map[string]domain.PluginOrigin
	discover           domain.DiscoverState
	collectionHistory  []collectionVisit
	search             domain.SearchState
	currentLyrics      *domain.LyricDocument
	lyricsBusy         bool
	update             domain.UpdateState
	statusNotice       string
	toast              string
	toastID            uint64
	saveSeq            uint64
	repo               SettingsRepository
	hooks              Hooks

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

	pb := opts.Playback.Clone()
	if pb.Status == "" {
		pb.Status = domain.PlaybackStopped
		pb.QueueIndex = -1
		pb.RepeatMode = domain.RepeatOff
		pb.Volume = domain.DefaultPlaybackSession().Volume
		pb.Speed = normalized.PlaybackSpeed
		pb.PreservesPitch = normalized.PreservesPitch
		pb.CrossfadeEnabled = normalized.CrossfadeEnabled
		pb.CrossfadeSec = normalized.CrossfadeSec
	}

	cacheStats := opts.Cache
	if cacheStats.Dir == "" {
		cacheStats.Dir = opts.Storage.CacheDir
	}
	if cacheStats.MaxBytes <= 0 {
		cacheStats.MaxBytes = normalized.CacheMaxBytes
	}

	initialTracks := slices.Clone(opts.LibraryTracks)
	c := &Controller{
		section:          domain.NavHome,
		settings:         normalized,
		storage:          opts.Storage,
		wallpapers:       live,
		catalogRevision:  1,
		libraryTracks:    initialTracks,
		libraryAllTracks: initialTracks,
		libraryLoading:   opts.LibraryLoading,
		trackMeta:        map[domain.TrackKey]domain.TrackUserSummary{},
		stats:            domain.StatsReport{Window: domain.StatsWindow7Days},
		playback:         pb,
		cacheStats:       cacheStats,
		downloadByKey:    map[domain.TrackKey]domain.DownloadRecord{},
		market:           domain.MarketState{Tab: domain.PluginsTabInstalled},
		pluginOrigins:    map[string]domain.PluginOrigin{},
		search:           domain.SearchState{Kind: domain.CatalogTrack, Page: 1},
		systemDark:       opts.SystemDark,
		themes:           theme.BuiltinOptions(),
		statusNotice:     strings.Join(allWarnings, "；"),
		repo:             opts.Repo,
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

// Snapshot returns a detached copy for callers that need to mutate state.
func (c *Controller) Snapshot() domain.Snapshot { return c.snapshot(false) }

// SettingsSnapshot detaches only preferences, including mutable permission maps.
func (c *Controller) SettingsSnapshot() domain.AppSettings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.settings.Clone()
}

// ViewSnapshot is read-only, including all nested pointers, slices and maps.
// Published collections are replaced or copied on write. Use Snapshot to edit.
func (c *Controller) ViewSnapshot() domain.Snapshot { return c.snapshot(true) }

// OverlaySnapshot projects only the fields drawn by the two desktop windows.
// Current and CurrentLyrics are immutable. Don't copy every lyric every frame.
func (c *Controller) OverlaySnapshot() domain.Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := c.settings
	pb := c.playback
	pb.Queue, pb.NextTrack = nil, nil
	return domain.Snapshot{
		Settings: domain.AppSettings{
			ThemeID: s.ThemeID, ThemeMode: s.ThemeMode, ReducedMotion: s.ReducedMotion,
			LyricOverlayVisible: s.LyricOverlayVisible, LyricOverlayLocked: s.LyricOverlayLocked,
			LyricOverlayFontSize: s.LyricOverlayFontSize, LyricOverlaySingleLine: s.LyricOverlaySingleLine,
			MiniPlayerMode: s.MiniPlayerMode,
		},
		SystemDark: c.systemDark, Playback: pb, CurrentLyrics: c.currentLyrics, LyricOffsetMS: c.lyricOffsetMS,
	}
}

func (c *Controller) snapshot(readOnly bool) domain.Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := domain.Snapshot{
		Section:            c.section,
		Settings:           c.settings.Clone(),
		SystemDark:         c.systemDark,
		Themes:             c.themes,
		Ambient:            c.ambient,
		NowPlayingOpen:     c.nowPlayingOpen,
		Fullscreen:         c.fullscreen,
		QueueOpen:          c.queueOpen,
		CommandPaletteOpen: c.commandPaletteOpen,
		LyricOffsetMS:      c.lyricOffsetMS,
		StatusNotice:       c.statusNotice,
		Toast:              c.toast, ToastID: c.toastID,
		Storage:          c.storage,
		Wallpapers:       c.wallpapers,
		WallpaperBusy:    c.wallpaperBusy,
		CatalogRevision:  c.catalogRevision,
		LibraryTracks:    c.libraryTracks,
		LibraryAllTracks: c.libraryAllTracks,
		LibraryLoading:   c.libraryLoading,
		LibraryBusy:      c.libraryBusy,
		CoverProgress:    c.coverProgress,
		LibraryFiltering: c.libraryFiltering,
		LibraryFilter:    c.libraryFilter.Clone(),
		TrackMeta:        c.trackMeta,
		InspectedKey:     c.inspectedKey,
		Playlists:        c.playlists,
		Tags:             c.tags,
		SmartPlaylists:   c.smartPlaylists,
		Relink:           c.relink.Clone(),
		Stats:            c.stats,
		Playback:         c.playback,
		Cache:            c.cacheStats,
		Downloads:        c.downloads,
		DownloadByKey:    c.downloadByKey,
		Plugins:          c.plugins,
		SelectedPluginID: c.selectedPluginID,
		ImportPreview:    c.importPreview.Clone(),
		Market:           c.market,
		Discover:         c.discover,
		Search:           c.search,
		CurrentLyrics:    c.currentLyrics,
		LyricsBusy:       c.lyricsBusy,
		Update:           c.update.Clone(),
	}
	if readOnly {
		return out
	}
	out.Themes, out.Wallpapers = slices.Clone(c.themes), slices.Clone(c.wallpapers)
	out.LibraryTracks, out.LibraryAllTracks = slices.Clone(c.libraryTracks), slices.Clone(c.libraryAllTracks)
	out.TrackMeta = make(map[domain.TrackKey]domain.TrackUserSummary, len(c.trackMeta))
	for k, v := range c.trackMeta {
		out.TrackMeta[k] = v.Clone()
	}
	out.Playlists, out.Tags, out.SmartPlaylists = c.playlists.Clone(), c.tags.Clone(), c.smartPlaylists.Clone()
	out.Stats, out.Playback = c.stats.Clone(), c.playback.Clone()
	out.Downloads, out.DownloadByKey = domain.CloneDownloadRecords(c.downloads), maps.Clone(c.downloadByKey)
	out.Plugins = slices.Clone(c.plugins)
	for i, p := range c.plugins {
		out.Plugins[i] = p.Clone()
	}
	out.Market, out.Discover, out.Search = c.market.Clone(), c.discover.Clone(), c.search.Clone()
	out.CurrentLyrics = c.currentLyrics.Clone()
	return out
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
	overlayHook := c.hooks.OnOverlaySync
	c.mu.Unlock()
	if syncHook != nil {
		syncHook()
	}
	if overlayHook != nil {
		overlayHook()
	}
}

// SetThemes updates the list of built-in and hot-reloaded custom JSON themes shown in UI.
func (c *Controller) SetThemes(list []domain.ThemeOption) {
	c.mu.Lock()
	c.themes = slices.Clone(list)
	overlayHook := c.hooks.OnOverlaySync
	c.mu.Unlock()
	if overlayHook != nil {
		overlayHook()
	}
}

// SetAmbientPalette stores four harmonized cover-extracted fluid backdrop colors for the active track.
func (c *Controller) SetAmbientPalette(pal domain.AmbientPalette) {
	c.mu.Lock()
	c.ambient = pal
	c.mu.Unlock()
}

// SetFullscreen synchronizes observed window fullscreen state into snapshots.
func (c *Controller) SetFullscreen(full bool) {
	c.mu.Lock()
	c.fullscreen = full
	c.mu.Unlock()
}

// SetLyricOffsetMS updates the active track's per-track lyric timing adjustment (milliseconds).
func (c *Controller) SetLyricOffsetMS(offsetMS int64) {
	if offsetMS < domain.MinLyricOffsetMS {
		offsetMS = domain.MinLyricOffsetMS
	} else if offsetMS > domain.MaxLyricOffsetMS {
		offsetMS = domain.MaxLyricOffsetMS
	}
	c.mu.Lock()
	c.lyricOffsetMS = offsetMS
	overlayHook := c.hooks.OnOverlaySync
	c.mu.Unlock()
	if overlayHook != nil {
		overlayHook()
	}
}

// SetWallpaperBusy toggles the non-blocking busy marker while importing or removing a wallpaper.
func (c *Controller) SetWallpaperBusy(busy bool) {
	c.mu.Lock()
	c.wallpaperBusy = busy
	c.mu.Unlock()
}

func (c *Controller) SetCoverProgress(progress string) {
	c.mu.Lock()
	c.coverProgress = progress
	c.mu.Unlock()
}

// FailLibraryLoad ends the initial placeholder without resetting a newer scan or filter.
func (c *Controller) FailLibraryLoad() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.libraryLoading {
		c.libraryLoading = false
		c.statusNotice = "曲库加载未完成，请稍后重试"
	}
}

// SetLibraryBusy toggles the scanning indicator for local folder imports.
func (c *Controller) SetLibraryBusy(busy bool) {
	c.mu.Lock()
	c.libraryBusy = busy
	c.mu.Unlock()
}

// Discard old bulk-action targets as soon as a different query is requested.
func (c *Controller) beginLibraryFilterLocked() {
	c.libraryTracks = nil
	c.libraryFiltering = c.hooks.OnLibraryAction != nil
	if len(c.libraryAllTracks) == 0 {
		c.catalogRevision++
	}
}

// SetLibraryTracks replaces the visible library track list snapshot.
func (c *Controller) SetLibraryTracks(tracks []domain.Track) {
	c.mu.Lock()
	c.libraryFiltering = false
	c.libraryTracks = slices.Clone(tracks)
	c.catalogRevision++
	c.mu.Unlock()
}

// SetLibraryAllTracks stores the unfiltered available in-library catalog used by Home, Albums, Artists, and Favorites.
func (c *Controller) SetLibraryAllTracks(tracks []domain.Track) {
	c.mu.Lock()
	c.libraryAllTracks = slices.Clone(tracks)
	c.catalogRevision++
	c.mu.Unlock()
}

// sameTrackRows checks identity, not equality: two filters may return the
// same number of songs in a different order, or a prefix of the same slice.
func sameTrackRows(a, b []domain.Track) bool {
	return len(a) != 0 && len(a) == len(b) && &a[0] == &b[0]
}

// SetLibraryCatalog publishes a full refresh. The host reuses all for each
// unfiltered projection. Clone that input once; never retain caller-owned rows.
// A newer filter request owns the visible list when updateVisible is false.
func (c *Controller) SetLibraryCatalog(all, visible []domain.Track, updateVisible bool, tags domain.TagsState) {
	catalog := slices.Clone(all)
	projection := func(rows []domain.Track) []domain.Track {
		if sameTrackRows(rows, all) {
			return catalog
		}
		return slices.Clone(rows)
	}
	if updateVisible {
		visible = projection(visible)
	}
	tags.All = slices.Clone(tags.All)
	tags.Filter = tags.Filter.Clone()
	tags.Tracks = projection(tags.Tracks)

	c.mu.Lock()
	defer c.mu.Unlock()
	c.libraryLoading = false
	c.libraryAllTracks = catalog
	if updateVisible {
		c.libraryTracks = visible
		c.libraryFiltering = false
	}
	c.tags = tags
	c.catalogRevision++
}

// PatchLibraryTrackCover publishes a background match to every local projection.
// Library, tags and smart lists share immutable slices with previous ViewSnapshots.
func (c *Controller) PatchLibraryTrackCover(key domain.TrackKey, coverRef string) {
	if key == "" || coverRef == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	changed := false
	// Patch the complete catalog first. Reuse its replacement for aliases,
	// including the no-op case where the key is missing or locked.
	oldCatalog := c.libraryAllTracks
	for _, list := range []*[]domain.Track{&c.libraryAllTracks, &c.libraryTracks, &c.tags.Tracks, &c.smartPlaylists.Tracks, &c.search.Tracks} {
		if list != &c.libraryAllTracks && sameTrackRows(*list, oldCatalog) {
			*list = c.libraryAllTracks
			continue
		}
		var next []domain.Track
		for i := range *list {
			tr := &(*list)[i]
			if tr.Key != key || tr.CoverRef == coverRef || strings.HasPrefix(tr.CoverRef, domain.LockedCoverPrefix) {
				continue
			}
			if next == nil {
				next = slices.Clone(*list)
			}
			next[i].CoverRef = coverRef
		}
		if next != nil {
			*list = next
			changed = true
		}
	}
	// Copy the entry slice once, then only the matching Track pointers.
	// Repeated songs may occupy several positions. Use the entry's playlist ID,
	// since the selection can already have moved while the new list is loading.
	var first *domain.Track
	var playlistID int64
	var patched []domain.PlaylistEntry
	for i, e := range c.playlists.Entries {
		tr := e.Track
		if tr == nil {
			continue
		}
		if tr.Key == key && tr.CoverRef != coverRef && !strings.HasPrefix(tr.CoverRef, domain.LockedCoverPrefix) {
			if patched == nil {
				patched = slices.Clone(c.playlists.Entries)
			}
			patched[i] = e.Clone()
			tr = patched[i].Track
			tr.CoverRef = coverRef
			playlistID = e.Item.PlaylistID
			changed = true
		}
		if first == nil && tr.CoverRef != "" {
			first = tr
		}
	}
	if patched != nil {
		c.playlists.Entries = patched
	}
	if playlistID != 0 && first != nil {
		for i := range c.playlists.Items {
			summary := &c.playlists.Items[i]
			if summary.Playlist.ID == playlistID {
				c.playlists.Items = slices.Clone(c.playlists.Items)
				c.playlists.Items[i].CoverRef, c.playlists.Items[i].CoverSourceID = first.CoverRef, first.SourceID
				break
			}
		}
	}
	if changed {
		c.catalogRevision++
	}
}

// SetTrackMeta replaces the lightweight per-track user metadata summary map.
func (c *Controller) SetTrackMeta(meta map[domain.TrackKey]domain.TrackUserSummary) {
	c.mu.Lock()
	next := make(map[domain.TrackKey]domain.TrackUserSummary, len(meta))
	for k, v := range meta {
		next[k] = v.Clone()
	}
	c.trackMeta = next
	c.catalogRevision++
	c.mu.Unlock()
}

// SetInspectedKey updates which track's inline metadata inspector is expanded in NavLibrary.
func (c *Controller) SetInspectedKey(key domain.TrackKey) {
	c.mu.Lock()
	c.inspectedKey = key
	c.mu.Unlock()
}

// SetPlaylists replaces the active standard playlists snapshot while keeping SelectedID sensible.
func (c *Controller) SetPlaylists(items []domain.PlaylistSummary, selectedID int64, entries []domain.PlaylistEntry) {
	c.mu.Lock()
	c.playlists = domain.PlaylistsState{
		Items:      items,
		SelectedID: selectedID,
		Entries:    entries,
	}.Clone()
	c.mu.Unlock()
}

// SetTagsState replaces the tags catalog and active tag-filtered track projection.
func (c *Controller) SetTagsState(all []domain.TagWithCount, filter domain.LibraryFilter, tracks []domain.Track) {
	c.mu.Lock()
	c.tags = domain.TagsState{
		All:    all,
		Filter: filter,
		Tracks: tracks,
	}.Clone()
	c.mu.Unlock()
}

// SetSmartPlaylists replaces saved smart playlists and the active selection's preview result.
func (c *Controller) SetSmartPlaylists(state domain.SmartPlaylistsState) {
	c.mu.Lock()
	c.smartPlaylists = state.Clone()
	c.mu.Unlock()
}

// SetSmartPreview updates only the live hit-count, validation message, and matching rows of the active smart playlist draft.
func (c *Controller) SetSmartPreview(count int, errMsg string, tracks []domain.Track) {
	c.mu.Lock()
	c.smartPlaylists.PreviewCount = count
	c.smartPlaylists.PreviewError = errMsg
	c.smartPlaylists.Tracks = slices.Clone(tracks)
	c.mu.Unlock()
}

// SetRelink displays or dismisses the cross-source track relink modal snapshot.
func (c *Controller) SetRelink(state *domain.RelinkState) {
	c.mu.Lock()
	c.relink = state.Clone()
	c.mu.Unlock()
}

// SetStats replaces the listening statistics report snapshot.
func (c *Controller) SetStats(report domain.StatsReport) {
	c.mu.Lock()
	c.stats = report.Clone()
	c.mu.Unlock()
}

// AddLocalFolder records a cleaned, deduplicated local library folder and persists updated settings.
func (c *Controller) AddLocalFolder(folder string) bool {
	trimmed := strings.TrimSpace(folder)
	if trimmed == "" {
		return false
	}
	cleaned := filepath.Clean(trimmed)
	c.mu.Lock()
	for _, existing := range c.settings.LocalFolders {
		if strings.EqualFold(filepath.Clean(existing), cleaned) {
			c.mu.Unlock()
			return false
		}
	}
	c.settings.LocalFolders = append(c.settings.LocalFolders, cleaned)
	c.saveSeq++
	seq := c.saveSeq
	snap := c.settings.Clone()
	c.mu.Unlock()

	c.enqueueSave(saveRequest{seq: seq, settings: snap})
	return true
}

// SetPlayback updates the immutable playback snapshot published to the UI layer.
func (c *Controller) SetPlayback(pb domain.PlaybackSnapshot) {
	c.SetPlaybackView(pb.Clone())
}

// SetPlaybackView accepts the engine's immutable OnChange snapshot. Its queue
// is shared across progress ticks; callers with mutable data must use SetPlayback.
func (c *Controller) SetPlaybackView(pb domain.PlaybackSnapshot) {
	c.mu.Lock()
	c.playback = pb
	c.mu.Unlock()
}

// UpdateState reads only the updater projection, without cloning the library.
func (c *Controller) UpdateState() domain.UpdateState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.update.Clone()
}

// SetUpdateState replaces the in-app update flow projection. The update host
// calls it from the window thread after network work completes.
func (c *Controller) SetUpdateState(state domain.UpdateState) {
	c.mu.Lock()
	c.update = state.Clone()
	c.mu.Unlock()
}

// SetCacheStats refreshes reported disk usage for the audio LRU cache.
func (c *Controller) SetCacheStats(stats domain.CacheStats) {
	c.mu.Lock()
	c.cacheStats = stats
	c.mu.Unlock()
}

// StreamQuality returns the current online quality preference without cloning a full snapshot.
func (c *Controller) StreamQuality() domain.StreamQuality {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.settings.StreamQuality.Valid() {
		return domain.DefaultStreamQuality
	}
	return c.settings.StreamQuality
}

// SetDownloads replaces the download projection shown in settings and per-track badges.
func (c *Controller) SetDownloads(records []domain.DownloadRecord) {
	cloned := domain.CloneDownloadRecords(records)
	domain.SortDownloadRecords(cloned)
	index := make(map[domain.TrackKey]domain.DownloadRecord, len(cloned))
	for _, rec := range cloned {
		index[rec.TrackKey] = rec
	}
	c.mu.Lock()
	for _, r := range cloned {
		if r.Status == domain.DownloadCompleted && c.downloadByKey[r.TrackKey].IsActive() {
			c.toast = "下载完成 · " + r.Title
			c.toastID++
			break
		}
	}
	c.downloads = cloned
	c.downloadByKey = index
	c.mu.Unlock()
}

// ApplyDownloadDir persists a verified custom (or empty default) download root.
func (c *Controller) ApplyDownloadDir(customDir string, storage domain.StorageInfo) {
	c.mu.Lock()
	c.settings.DownloadDir = strings.TrimSpace(customDir)
	c.storage = storage
	c.saveSeq++
	seq := c.saveSeq
	snap := c.settings.Clone()
	c.mu.Unlock()

	c.enqueueSave(saveRequest{seq: seq, settings: snap})
}

// ApplyCacheDir persists a newly verified custom (or empty default) cache root alongside refreshed paths and stats.
func (c *Controller) ApplyCacheDir(customDir string, storage domain.StorageInfo, stats domain.CacheStats) {
	c.mu.Lock()
	c.settings.CacheDir = strings.TrimSpace(customDir)
	c.storage = storage
	c.cacheStats = stats
	c.saveSeq++
	seq := c.saveSeq
	snap := c.settings.Clone()
	c.mu.Unlock()

	c.enqueueSave(saveRequest{seq: seq, settings: snap})
}

// SetToast publishes transient success feedback separately from actionable errors.
func (c *Controller) SetToast(msg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.toast = msg
	c.toastID++
}

// SetNotice displays a non-fatal banner message in the main workspace.
func (c *Controller) SetNotice(msg string) {
	c.mu.Lock()
	c.statusNotice = msg
	c.mu.Unlock()
}

// SetPlugins replaces the discovered plugin projection while preserving active auth session displays and selection.
func (c *Controller) SetPlugins(list []domain.PluginInfo) {
	c.mu.Lock()
	prevAuth := make(map[string]domain.PluginAuthSession, len(c.plugins))
	for _, p := range c.plugins {
		if p.Auth.Status != domain.AuthIdle {
			prevAuth[p.Manifest.ID] = p.Auth.Clone()
		}
	}
	next := make([]domain.PluginInfo, len(list))
	hasSelected := false
	for i, p := range list {
		cp := p.Clone()
		if cp.Loaded {
			if a, ok := prevAuth[cp.Manifest.ID]; ok {
				cp.Auth = a
			}
		}
		if orig, ok := c.pluginOrigins[cp.Manifest.ID]; ok {
			ocp := orig
			cp.Origin = &ocp
		}
		if cp.Manifest.ID == c.selectedPluginID {
			hasSelected = true
		}
		next[i] = cp
	}
	c.plugins = next
	if !hasSelected {
		if len(next) > 0 {
			c.selectedPluginID = next[0].Manifest.ID
		} else {
			c.selectedPluginID = ""
		}
	}
	c.mu.Unlock()
}

// SelectPlugin focuses pluginID in the plugin management inspector.
func (c *Controller) SelectPlugin(pluginID string) {
	c.mu.Lock()
	c.selectedPluginID = pluginID
	c.mu.Unlock()
}

// pluginForWriteLocked detaches the slice before replacing a field. Nested
// pointers, maps and slices still belong to earlier views and must be replaced.
func (c *Controller) pluginForWriteLocked(id string) *domain.PluginInfo {
	for i := range c.plugins {
		if c.plugins[i].Manifest.ID == id {
			c.plugins = slices.Clone(c.plugins)
			return &c.plugins[i]
		}
	}
	return nil
}

// SetPluginAuth updates the rendered QR/device-code login session for pluginID.
func (c *Controller) SetPluginAuth(pluginID string, auth domain.PluginAuthSession) {
	c.mu.Lock()
	if p := c.pluginForWriteLocked(pluginID); p != nil {
		p.Auth = auth.Clone()
	}
	c.mu.Unlock()
}

// SetImportPreview stores or clears the pending plugin permission approval card, returning the previous preview if any.
func (c *Controller) SetImportPreview(preview *domain.PluginImportPreview) *domain.PluginImportPreview {
	c.mu.Lock()
	prev := c.importPreview
	c.importPreview = preview.Clone()
	c.mu.Unlock()
	return prev
}

// SetMarketCatalog updates sources, aggregated entries, install provenance, busy/error flags, and selection while keeping UI filters.
func (c *Controller) SetMarketCatalog(sources []domain.MarketSource, entries []domain.MarketEntry, origins map[string]domain.PluginOrigin, busy bool, errMsg string) {
	c.mu.Lock()
	c.market.Sources = slices.Clone(sources)
	nextEntries := make([]domain.MarketEntry, len(entries))
	hasSel := false
	for i, e := range entries {
		nextEntries[i] = e.Clone()
		if e.Key == c.market.SelectedKey {
			hasSel = true
		}
	}
	c.market.Entries = nextEntries
	if !hasSel {
		if len(nextEntries) > 0 {
			c.market.SelectedKey = nextEntries[0].Key
		} else {
			c.market.SelectedKey = ""
		}
	}
	c.market.Busy = busy
	c.market.Error = errMsg
	if origins != nil {
		nextOrig := make(map[string]domain.PluginOrigin, len(origins))
		for k, v := range origins {
			nextOrig[k] = v
		}
		c.pluginOrigins = nextOrig
		c.plugins = slices.Clone(c.plugins)
		for i := range c.plugins {
			if orig, ok := nextOrig[c.plugins[i].Manifest.ID]; ok {
				cp := orig
				c.plugins[i].Origin = &cp
			} else {
				c.plugins[i].Origin = nil
			}
		}
	}
	c.mu.Unlock()
}

// SetMarketBusy toggles the marketplace index synchronization indicator.
func (c *Controller) SetMarketBusy(busy bool, errMsg string) {
	c.mu.Lock()
	c.market.Busy = busy
	c.market.Error = errMsg
	c.mu.Unlock()
}

// SetMarketDownloading marks which plugin ID is currently being downloaded and verified from the market.
func (c *Controller) SetMarketDownloading(pluginID string) {
	c.mu.Lock()
	c.market.DownloadingID = pluginID
	c.mu.Unlock()
}

// SetCommunityCatalog updates the GitHub topic (mygo-music-plugin) community discovery list.
func (c *Controller) SetCommunityCatalog(query string, repos []domain.CommunityPluginRepo, busy bool, errMsg string, loaded bool) {
	c.mu.Lock()
	c.market.Community.Query = query
	if repos != nil {
		cp := make([]domain.CommunityPluginRepo, len(repos))
		for i, r := range repos {
			cp[i] = r.Clone()
		}
		c.market.Community.Repos = cp
	}
	c.market.Community.Busy = busy
	c.market.Community.Error = errMsg
	if loaded {
		c.market.Community.LoadedOnce = true
	}
	c.mu.Unlock()
}

// SetCommunityInstalling marks which GitHub repo is currently being downloaded and staged for preview.
func (c *Controller) SetCommunityInstalling(ref string) {
	c.mu.Lock()
	c.market.Community.InstallingRef = ref
	c.mu.Unlock()
}

// SetPluginsTab switches the active sub-tab inside NavPlugins.
func (c *Controller) SetPluginsTab(tab domain.PluginsTab) {
	if !tab.Valid() {
		return
	}
	c.mu.Lock()
	c.market.Tab = tab
	c.mu.Unlock()
}

// SetPluginEnabledSetting persists enabled state for pluginID in AppSettings.
func (c *Controller) SetPluginEnabledSetting(pluginID string, on bool) {
	c.mu.Lock()
	if c.settings.EnabledPlugins == nil {
		c.settings.EnabledPlugins = map[string]bool{}
	}
	c.settings.EnabledPlugins[pluginID] = on
	c.saveSeq++
	seq := c.saveSeq
	snap := c.settings.Clone()
	c.mu.Unlock()
	c.enqueueSave(saveRequest{seq: seq, settings: snap})
}

// SetPluginLocalGrants persists validated local/LAN network host grants for pluginID.
func (c *Controller) SetPluginLocalGrants(pluginID string, grants []string) {
	c.mu.Lock()
	if c.settings.LocalNetworkGrants == nil {
		c.settings.LocalNetworkGrants = map[string][]string{}
	}
	c.settings.LocalNetworkGrants[pluginID] = slices.Clone(grants)
	if p := c.pluginForWriteLocked(pluginID); p != nil {
		p.LocalHosts = slices.Clone(grants)
	}
	c.saveSeq++
	seq := c.saveSeq
	snap := c.settings.Clone()
	c.mu.Unlock()
	c.enqueueSave(saveRequest{seq: seq, settings: snap})
}

// SetPluginProcessGrants persists explicitly approved external executables for pluginID.
func (c *Controller) SetPluginProcessGrants(pluginID string, grants []string) {
	c.mu.Lock()
	if c.settings.ProcessGrants == nil {
		c.settings.ProcessGrants = map[string][]string{}
	}
	c.settings.ProcessGrants[pluginID] = slices.Clone(grants)
	if p := c.pluginForWriteLocked(pluginID); p != nil {
		p.ProcessGrants = slices.Clone(grants)
	}
	c.saveSeq++
	seq := c.saveSeq
	snap := c.settings.Clone()
	c.mu.Unlock()
	c.enqueueSave(saveRequest{seq: seq, settings: snap})
}

// RemovePluginSettings strips AppSettings entries belonging to an uninstalled plugin (never altering track user metadata).
func (c *Controller) RemovePluginSettings(pluginID string) {
	c.mu.Lock()
	delete(c.settings.EnabledPlugins, pluginID)
	delete(c.settings.PluginGainDB, pluginID)
	delete(c.settings.LocalNetworkGrants, pluginID)
	delete(c.settings.ProcessGrants, pluginID)
	if len(c.settings.LyricsSourcePriority) > 0 {
		filtered := c.settings.LyricsSourcePriority[:0]
		for _, id := range c.settings.LyricsSourcePriority {
			if id != pluginID {
				filtered = append(filtered, id)
			}
		}
		c.settings.LyricsSourcePriority = slices.Clone(filtered)
	}
	c.saveSeq++
	seq := c.saveSeq
	snap := c.settings.Clone()
	c.mu.Unlock()
	c.enqueueSave(saveRequest{seq: seq, settings: snap})
}

// Retain only immutable detail pages, not the surrounding browse/search snapshot.
const collectionHistoryLimit = 8

type collectionVisit struct {
	page      *domain.CollectionPage
	position  domain.CollectionPosition
	pageError string
}

// BeginCollection starts a first-page request. Retries have no loaded page to push.
func (c *Controller) BeginCollection(col domain.CatalogCollection, position domain.CollectionPosition) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := &c.discover
	if d.Collection != nil {
		if len(c.collectionHistory) == collectionHistoryLimit {
			c.collectionHistory = slices.Delete(c.collectionHistory, 0, 1)
		}
		c.collectionHistory = append(c.collectionHistory, collectionVisit{page: d.Collection, position: position, pageError: d.CollectionError})
	}
	d.Collection, d.CollectionReq = nil, &col
	d.CollectionBusy, d.CollectionError = true, ""
	d.CollectionResume = domain.CollectionPosition{}
}

func (c *Controller) clearCollectionsLocked() {
	c.collectionHistory = nil
	c.discover.Collection, c.discover.CollectionReq = nil, nil
	c.discover.CollectionBusy, c.discover.CollectionError = false, ""
	c.discover.CollectionResume = domain.CollectionPosition{}
}

// SetDiscover replaces the Discover view state snapshot.
func (c *Controller) SetDiscover(state domain.DiscoverState) {
	c.mu.Lock()
	if state.Collection == nil && state.CollectionReq == nil {
		c.collectionHistory = nil
		state.CollectionResume = domain.CollectionPosition{}
	}
	// Reuse a previously published page for busy/error changes.
	page := state.Collection
	state.Collection = nil
	if page != c.discover.Collection {
		page = page.Clone()
	}
	c.discover = state.Clone()
	c.discover.Collection = page
	c.mu.Unlock()
}

// SetSearch replaces the Search view state snapshot.
func (c *Controller) SetSearch(state domain.SearchState) {
	next := state.Clone()
	c.mu.Lock()
	defer c.mu.Unlock()
	// Each provider republishes the entire batch, including the local rows as
	// they were at query time. A new search first publishes an empty batch.
	prev := &c.search
	if prev.Busy && prev.Query == next.Query && prev.SourceID == next.SourceID && prev.Kind == next.Kind && prev.Page == next.Page && len(next.Tracks) > 0 {
		resolved := make(map[domain.TrackKey]string)
		for _, tr := range prev.Tracks {
			if tr.SourceID == "local" && tr.Key != "" && tr.CoverRef != "" {
				resolved[tr.Key] = tr.CoverRef
			}
		}
		for i := range next.Tracks {
			tr := &next.Tracks[i]
			if tr.SourceID == "local" && tr.CoverRef == "" {
				tr.CoverRef = resolved[tr.Key]
			}
		}
	}
	c.search = next
}

// SetLyrics publishes the active track's resolved lyric document and loading flag.
func (c *Controller) SetLyrics(doc *domain.LyricDocument, busy bool) {
	c.mu.Lock()
	c.currentLyrics = doc.Clone()
	c.lyricsBusy = busy
	overlayHook := c.hooks.OnOverlaySync
	c.mu.Unlock()
	if overlayHook != nil {
		overlayHook()
	}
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
		shouldSave        bool
		syncMedia         bool
		saveSnapshot      domain.AppSettings
		seq               uint64
		themeHook         func(domain.ThemeMode)
		newThemeMode      domain.ThemeMode
		pickHook          func(domain.WallpaperSlot)
		pickSlot          domain.WallpaperSlot
		deleteHook        func(string)
		deleteID          string
		syncHook          func()
		addFolderHook     func()
		rescanHook        func()
		removeFolderHook  func(string)
		removedFolder     string
		playbackHook      func(domain.Action)
		forwardedPlayback domain.Action
		pickCacheHook     func()
		resetCacheHook    func()
		cacheMaxHook      func(int64)
		cacheMaxVal       int64
		clearCacheHook    func()
		downloadHook      func(domain.Action)
		forwardedDownload domain.Action
		pluginHook        func(domain.Action)
		forwardedPlugin   domain.Action
		marketHook        func(domain.Action)
		forwardedMarket   domain.Action
		libraryHook       func(domain.Action)
		forwardedLibrary  domain.Action
		sectionHook       func(domain.NavSection)
		shownSection      domain.NavSection
		fullscreenHook    func(bool)
		fullscreenVal     bool
		overlaySyncHook   func()
		lyricOffsetHook   func(domain.TrackKey, int64)
		lyricOffsetKey    domain.TrackKey
		lyricOffsetVal    int64
		reloadThemesHook  func()
		openThemesDirHook func()
		autoUpdateHook    func(bool)
		checkUpdateHook   func()
		installUpdateHook func()
		relaunchUpdHook   func()
	)

	c.mu.Lock()
	switch action.Kind {
	case domain.ActionNavigate:
		if action.Section.Valid() {
			wasShowingCollection := c.discover.Collection != nil || c.discover.CollectionReq != nil
			sectionChanged := action.Section != c.section
			c.section = action.Section
			c.nowPlayingOpen = false
			c.commandPaletteOpen = false
			c.clearCollectionsLocked()
			c.discover.Error = ""
			if sectionChanged || wasShowingCollection {
				// Covers of the page now shown may have been evicted while another
				// section was open; let the host re-warm them.
				sectionHook = c.hooks.OnSectionShown
				shownSection = action.Section
			}
			if action.Section == domain.NavStats {
				forwardedLibrary = domain.Action{Kind: domain.ActionRefreshStats}
				libraryHook = c.hooks.OnLibraryAction
			} else if action.Section == domain.NavDiscover && c.discover.SourceID != "" && (c.discover.Error != "" || (!c.discover.Busy && len(c.discover.Page.Tracks) == 0 && len(c.discover.Page.Collections) == 0)) {
				forwardedPlugin = domain.Action{Kind: domain.ActionSelectDiscoverSource, PluginID: c.discover.SourceID}
				pluginHook = c.hooks.OnPluginAction
			}
		}
	case domain.ActionSetThemeID:
		id := strings.TrimSpace(action.StringValue)
		if id != "" {
			nextMode := c.settings.ThemeMode
			for _, opt := range c.themes {
				if opt.ID == id {
					if opt.Variant == string(theme.VariantDark) {
						nextMode = domain.ThemeModeDark
					} else if opt.Variant == string(theme.VariantLight) {
						nextMode = domain.ThemeModeLight
					}
					break
				}
			}
			if c.settings.ThemeID != id || c.settings.ThemeMode != nextMode {
				c.settings.ThemeID = id
				if c.settings.ThemeMode != nextMode {
					c.settings.ThemeMode = nextMode
					themeHook = c.hooks.OnThemeModeChanged
					newThemeMode = nextMode
				}
				shouldSave = true
				syncMedia = true
				overlaySyncHook = c.hooks.OnOverlaySync
			}
		}
	case domain.ActionReloadThemes:
		reloadThemesHook = c.hooks.OnReloadThemes
	case domain.ActionOpenThemesDir:
		openThemesDirHook = c.hooks.OnOpenThemesDir
	case domain.ActionSetThemeMode:
		if action.ThemeMode.Valid() {
			nextThemeID := c.settings.ThemeID
			switch action.ThemeMode {
			case domain.ThemeModeLight:
				if nextThemeID != domain.DefaultThemeID && c.themeVariantLocked(nextThemeID) != string(theme.VariantLight) {
					nextThemeID = domain.DefaultThemeID
				}
			case domain.ThemeModeDark:
				if nextThemeID != domain.DefaultDarkThemeID && c.themeVariantLocked(nextThemeID) != string(theme.VariantDark) {
					nextThemeID = domain.DefaultDarkThemeID
				}
			case domain.ThemeModeSystem:
				nextThemeID = domain.DefaultThemeID
			}
			if c.settings.ThemeMode != action.ThemeMode || c.settings.ThemeID != nextThemeID {
				c.settings.ThemeMode = action.ThemeMode
				c.settings.ThemeID = nextThemeID
				shouldSave = true
				syncMedia = true
				themeHook = c.hooks.OnThemeModeChanged
				newThemeMode = action.ThemeMode
				overlaySyncHook = c.hooks.OnOverlaySync
			}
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
	case domain.ActionSetDynamicCoverColors:
		if c.settings.DynamicCoverColors != action.BoolValue {
			c.settings.DynamicCoverColors = action.BoolValue
			shouldSave = true
		}
	case domain.ActionSetReducedMotion:
		if c.settings.ReducedMotion != action.BoolValue {
			c.settings.ReducedMotion = action.BoolValue
			shouldSave = true
			syncMedia = true
			overlaySyncHook = c.hooks.OnOverlaySync
		}
	case domain.ActionSetNowPlayingSkin:
		skin := strings.TrimSpace(action.StringValue)
		if (skin == domain.NowPlayingSkinVinyl || skin == domain.NowPlayingSkinLyricFocus || skin == domain.NowPlayingSkinMinimal) &&
			c.settings.NowPlayingSkin != skin {
			c.settings.NowPlayingSkin = skin
			shouldSave = true
		}
	case domain.ActionToggleFullscreen:
		c.fullscreen = !c.fullscreen
		fullscreenHook = c.hooks.OnFullscreenChanged
		fullscreenVal = c.fullscreen
	case domain.ActionSetFullscreen:
		if c.fullscreen != action.BoolValue {
			c.fullscreen = action.BoolValue
			fullscreenHook = c.hooks.OnFullscreenChanged
			fullscreenVal = c.fullscreen
		}
	case domain.ActionSetMiniPlayerMode:
		mode := domain.MiniPlayerMode(action.StringValue)
		if mode.Valid() && mode != c.settings.MiniPlayerMode {
			c.settings.MiniPlayerMode = mode
			shouldSave = true
			overlaySyncHook = c.hooks.OnOverlaySync
		}
	case domain.ActionSetLyricOverlayVisible:
		if c.settings.LyricOverlayVisible != action.BoolValue {
			c.settings.LyricOverlayVisible = action.BoolValue
			shouldSave = true
			overlaySyncHook = c.hooks.OnOverlaySync
		}
	case domain.ActionToggleLyricOverlay:
		c.settings.LyricOverlayVisible = !c.settings.LyricOverlayVisible
		shouldSave = true
		overlaySyncHook = c.hooks.OnOverlaySync
	case domain.ActionSetLyricOverlayLocked:
		if c.settings.LyricOverlayLocked != action.BoolValue {
			c.settings.LyricOverlayLocked = action.BoolValue
			shouldSave = true
			overlaySyncHook = c.hooks.OnOverlaySync
		}
	case domain.ActionToggleLyricOverlayLocked:
		c.settings.LyricOverlayLocked = !c.settings.LyricOverlayLocked
		shouldSave = true
		overlaySyncHook = c.hooks.OnOverlaySync
	case domain.ActionSetLyricOverlaySingleLine:
		if c.settings.LyricOverlaySingleLine != action.BoolValue {
			c.settings.LyricOverlaySingleLine = action.BoolValue
			shouldSave = true
			overlaySyncHook = c.hooks.OnOverlaySync
		}
	case domain.ActionSetLyricOverlayFontSize:
		sz := action.Index
		if sz < domain.MinLyricOverlayFontSize {
			sz = domain.MinLyricOverlayFontSize
		} else if sz > domain.MaxLyricOverlayFontSize {
			sz = domain.MaxLyricOverlayFontSize
		}
		if c.settings.LyricOverlayFontSize != sz {
			c.settings.LyricOverlayFontSize = sz
			shouldSave = true
			overlaySyncHook = c.hooks.OnOverlaySync
		}
	case domain.ActionAdjustLyricOffset:
		next := c.lyricOffsetMS + action.Int64Value
		if next < domain.MinLyricOffsetMS {
			next = domain.MinLyricOffsetMS
		} else if next > domain.MaxLyricOffsetMS {
			next = domain.MaxLyricOffsetMS
		}
		if next != c.lyricOffsetMS {
			c.lyricOffsetMS = next
			if c.playback.Current != nil {
				lyricOffsetHook = c.hooks.OnLyricOffsetChanged
				lyricOffsetKey = c.playback.Current.Key
				lyricOffsetVal = next
			}
			overlaySyncHook = c.hooks.OnOverlaySync
		}
	case domain.ActionResetLyricOffset:
		if c.lyricOffsetMS != 0 {
			c.lyricOffsetMS = 0
			if c.playback.Current != nil {
				lyricOffsetHook = c.hooks.OnLyricOffsetChanged
				lyricOffsetKey = c.playback.Current.Key
				lyricOffsetVal = 0
			}
			overlaySyncHook = c.hooks.OnOverlaySync
		}
	case domain.ActionSetCommandPaletteOpen:
		c.commandPaletteOpen = action.BoolValue
	case domain.ActionToggleCommandPalette:
		c.commandPaletteOpen = !c.commandPaletteOpen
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
			syncMedia = true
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
	case domain.ActionToggleQueueDrawer:
		c.queueOpen = !c.queueOpen
	case domain.ActionSetQueueDrawerOpen:
		c.queueOpen = action.BoolValue
	case domain.ActionAddLocalFolder:
		if !c.libraryBusy {
			addFolderHook = c.hooks.OnAddLocalFolder
		}
	case domain.ActionRescanLocal:
		if !c.libraryBusy {
			rescanHook = c.hooks.OnRescanLocal
		}
	case domain.ActionRemoveLocalFolder:
		target := strings.TrimSpace(action.StringValue)
		if !c.libraryBusy && target != "" {
			cleanTarget := filepath.Clean(target)
			filtered := make([]string, 0, len(c.settings.LocalFolders))
			removed := false
			for _, f := range c.settings.LocalFolders {
				if strings.EqualFold(filepath.Clean(f), cleanTarget) {
					removed = true
					continue
				}
				filtered = append(filtered, f)
			}
			if removed {
				c.settings.LocalFolders = filtered
				shouldSave = true
				removeFolderHook = c.hooks.OnRemoveLocalFolder
				removedFolder = cleanTarget
			}
		}
	case domain.ActionSetPlaybackSpeed:
		v := action.FloatValue
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			v = min(max(math.Round(v*100)/100, 0.5), 4.0)
			if c.settings.PlaybackSpeed != v {
				c.settings.PlaybackSpeed = v
				shouldSave = true
			}
			c.playback.Speed = v
			forwardedPlayback = action
			forwardedPlayback.FloatValue = v
			playbackHook = c.hooks.OnPlaybackAction
		}
	case domain.ActionLibraryWidth:
		if action.Index >= 40 && action.Index <= 80 && c.settings.LibraryTitlePercent != action.Index {
			c.settings.LibraryTitlePercent = action.Index
			shouldSave = true
		}
	case domain.ActionLibraryAnchor:
		if c.settings.LibraryAnchor != action.TrackKey {
			c.settings.LibraryAnchor = action.TrackKey
			shouldSave = true
		}
	case domain.ActionSetHomePreferences:
		if c.settings.Home != action.Home {
			if c.settings.Home.HideDiscover && !action.Home.HideDiscover {
				pluginHook, forwardedPlugin = c.hooks.OnPluginAction, action
			}
			c.settings.Home = action.Home
			shouldSave = true
		}
	case domain.ActionSetSound:
		sound := action.Sound.Normalized()
		if c.settings.Sound != sound {
			c.settings.Sound = sound
			shouldSave = true
			forwardedPlayback = domain.Action{Kind: domain.ActionSetSound, Sound: sound}
			playbackHook = c.hooks.OnPlaybackAction
		}
	case domain.ActionTogglePreservesPitch:
		next := !c.settings.PreservesPitch
		c.settings.PreservesPitch = next
		c.playback.PreservesPitch = next
		shouldSave = true
		forwardedPlayback = domain.Action{Kind: domain.ActionTogglePreservesPitch, BoolValue: next}
		playbackHook = c.hooks.OnPlaybackAction
	case domain.ActionSetCrossfadeEnabled:
		if c.settings.CrossfadeEnabled != action.BoolValue {
			c.settings.CrossfadeEnabled = action.BoolValue
			shouldSave = true
		}
		c.playback.CrossfadeEnabled = action.BoolValue
		forwardedPlayback = domain.Action{
			Kind:       domain.ActionSetCrossfadeEnabled,
			BoolValue:  action.BoolValue,
			FloatValue: c.settings.CrossfadeSec,
		}
		playbackHook = c.hooks.OnPlaybackAction
	case domain.ActionSetCrossfadeSec:
		v := action.FloatValue
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			v = min(max(math.Round(v*10)/10, 0), 12)
			if c.settings.CrossfadeSec != v {
				c.settings.CrossfadeSec = v
				shouldSave = true
			}
			c.playback.CrossfadeSec = v
			forwardedPlayback = domain.Action{
				Kind:       domain.ActionSetCrossfadeSec,
				BoolValue:  c.settings.CrossfadeEnabled,
				FloatValue: v,
			}
			playbackHook = c.hooks.OnPlaybackAction
		}
	case domain.ActionSetAutoPauseOnDeviceLost:
		if c.settings.AutoPauseOnDeviceLost != action.BoolValue {
			c.settings.AutoPauseOnDeviceLost = action.BoolValue
			shouldSave = true
		}
	case domain.ActionSetAutoUpdateChecks:
		disabled := !action.BoolValue
		if c.settings.DisableAutoUpdateChecks != disabled {
			c.settings.DisableAutoUpdateChecks = disabled
			shouldSave = true
			autoUpdateHook = c.hooks.OnAutoUpdateChecks
		}
	case domain.ActionCheckUpdate:
		if !c.update.Checking && !c.update.Downloading && !c.update.Installed {
			c.update = domain.UpdateState{
				CurrentVersion: c.update.CurrentVersion,
				Checking:       true,
			}
			checkUpdateHook = c.hooks.OnCheckUpdate
		}
	case domain.ActionInstallUpdate:
		if c.update.Available != nil && !c.update.Checking && !c.update.Downloading && !c.update.Installed {
			c.update.Downloading = true
			c.update.Error = ""
			installUpdateHook = c.hooks.OnInstallUpdate
		}
	case domain.ActionRelaunchUpdate:
		if c.update.Installed {
			relaunchUpdHook = c.hooks.OnRelaunchUpdate
		}
	case domain.ActionPickCacheDir:
		pickCacheHook = c.hooks.OnPickCacheDir
	case domain.ActionResetCacheDir:
		if c.settings.CacheDir != "" {
			resetCacheHook = c.hooks.OnResetCacheDir
		}
	case domain.ActionSetCacheMaxBytes:
		val := min(max(action.Int64Value, domain.MinCacheMaxBytes), domain.MaxCacheMaxBytes)
		if c.settings.CacheMaxBytes != val {
			c.settings.CacheMaxBytes = val
			c.cacheStats.MaxBytes = val
			shouldSave = true
			cacheMaxHook = c.hooks.OnCacheMaxBytes
			cacheMaxVal = val
		}
	case domain.ActionClearAudioCache:
		clearCacheHook = c.hooks.OnClearAudioCache
	case domain.ActionSetStreamQuality:
		q := domain.StreamQuality(strings.TrimSpace(action.StringValue))
		if q.Valid() && c.settings.StreamQuality != q {
			c.settings.StreamQuality = q
			shouldSave = true
		}
	case domain.ActionDownloadTrack,
		domain.ActionDownloadTracks,
		domain.ActionCancelDownload,
		domain.ActionRetryDownload,
		domain.ActionRevealDownload,
		domain.ActionOpenDownloadDir,
		domain.ActionPickDownloadDir,
		domain.ActionResetDownloadDir:
		forwardedDownload = action
		downloadHook = c.hooks.OnDownloadAction
	case domain.ActionFocusLibrary:
		if kind := action.CatalogKind; (kind == domain.CatalogAlbum || kind == domain.CatalogArtist) && strings.TrimSpace(action.StringValue) != "" {
			value := strings.TrimSpace(action.StringValue)
			filter := domain.LibraryFilter{}
			if kind == domain.CatalogAlbum {
				filter.Album = value
			} else {
				filter.Artist = value
			}
			c.libraryFilter = filter
			c.beginLibraryFilterLocked()
			c.tags.Filter = domain.LibraryFilter{}
			c.section = domain.NavLibrary
			c.nowPlayingOpen = false
			c.commandPaletteOpen = false
			c.clearCollectionsLocked()
			sectionHook, shownSection = c.hooks.OnSectionShown, c.section
			cp := filter.Clone()
			forwardedLibrary = domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &cp}
			libraryHook = c.hooks.OnLibraryAction
		}
	case domain.ActionPlayLibraryIndex,
		domain.ActionPlayTrackList,
		domain.ActionPlayQueueIndex,
		domain.ActionPlayNext,
		domain.ActionEnqueueTrack,
		domain.ActionRemoveQueueIndex,
		domain.ActionClearQueue,
		domain.ActionUndoClearQueue,
		domain.ActionDedupeQueue,
		domain.ActionMoveQueue,
		domain.ActionSetSleepTimer,
		domain.ActionPrepareTrack,
		domain.ActionCancelTrackPrepare,
		domain.ActionTogglePlayPause,
		domain.ActionStop,
		domain.ActionNextTrack,
		domain.ActionPrevTrack,
		domain.ActionSeekMS,
		domain.ActionSetVolume,
		domain.ActionToggleMute,
		domain.ActionCycleRepeat,
		domain.ActionToggleShuffle,
		domain.ActionSetTrackGainDB,
		domain.ActionSetLoopPointA,
		domain.ActionSetLoopPointB,
		domain.ActionClearLoopRange:
		forwardedPlayback = action
		playbackHook = c.hooks.OnPlaybackAction
	case domain.ActionSelectPlugin:
		c.selectedPluginID = action.PluginID
	case domain.ActionCancelPluginImport:
		forwardedPlugin = action
		pluginHook = c.hooks.OnPluginAction
	case domain.ActionSetPluginsTab:
		if action.PluginsTab.Valid() {
			c.market.Tab = action.PluginsTab
			// The market tab embeds GitHub community discovery, so opening it
			// loads the community catalog once (same behavior as the old tab).
			if action.PluginsTab == domain.PluginsTabMarket && !c.market.Community.LoadedOnce && !c.market.Community.Busy {
				forwardedMarket = domain.Action{Kind: domain.ActionRefreshCommunityPlugins, StringValue: c.market.Community.Query}
				marketHook = c.hooks.OnMarketAction
			}
		}
	case domain.ActionSelectMarketEntry:
		c.market.SelectedKey = action.StringValue
	case domain.ActionSetMarketQuery:
		c.market.Query = action.StringValue
	case domain.ActionSetMarketCapFilter:
		if action.PluginCap == "" || action.PluginCap.Valid() {
			c.market.CapFilter = action.PluginCap
		}
	case domain.ActionSetMarketTagFilter:
		c.market.TagFilter = strings.ToLower(strings.TrimSpace(action.StringValue))
	case domain.ActionAddMarketSource,
		domain.ActionAddDemoMarketSource,
		domain.ActionToggleMarketSource,
		domain.ActionMoveMarketSource,
		domain.ActionRemoveMarketSource,
		domain.ActionRefreshMarket,
		domain.ActionInstallMarketPlugin,
		domain.ActionRefreshCommunityPlugins,
		domain.ActionInstallGitHubPlugin:
		if action.Kind == domain.ActionInstallGitHubPlugin {
			if c.discover.Collection != nil || c.discover.CollectionReq != nil {
				c.clearCollectionsLocked()
				sectionHook, shownSection = c.hooks.OnSectionShown, domain.NavPlugins
			}
			c.section = domain.NavPlugins
			c.market.Tab = domain.PluginsTabMarket
			c.nowPlayingOpen = false
			c.commandPaletteOpen = false
		}
		forwardedMarket = action
		marketHook = c.hooks.OnMarketAction
	case domain.ActionSetPluginGainDB:
		v := action.FloatValue
		if action.PluginID != "" && !math.IsNaN(v) && !math.IsInf(v, 0) {
			v = min(max(math.Round(v*10)/10, -24), 24)
			if c.settings.PluginGainDB == nil {
				c.settings.PluginGainDB = map[string]float64{}
			}
			c.settings.PluginGainDB[action.PluginID] = v
			if p := c.pluginForWriteLocked(action.PluginID); p != nil {
				p.GainDB = v
			}
			shouldSave = true
			forwardedPlugin = action
			forwardedPlugin.FloatValue = v
			pluginHook = c.hooks.OnPluginAction
		}
	case domain.ActionMoveLyricsSource:
		if action.PluginID != "" && action.Index != 0 {
			order := c.resolvedLyricsOrderLocked()
			idx := slices.Index(order, action.PluginID)
			target := idx + action.Index
			if idx >= 0 && target >= 0 && target < len(order) {
				order[idx], order[target] = order[target], order[idx]
				c.settings.LyricsSourcePriority = order
				shouldSave = true
			}
		}
	case domain.ActionCloseCollection:
		if c.discover.Collection != nil || c.discover.CollectionReq != nil {
			forwardedPlugin = action
			pluginHook = c.hooks.OnPluginAction // Cancel the outgoing request even on nested back.
			if n := len(c.collectionHistory); n > 0 {
				visit := c.collectionHistory[n-1]
				c.collectionHistory = slices.Delete(c.collectionHistory, n-1, n)
				c.discover.Collection, c.discover.CollectionReq = visit.page, nil
				c.discover.CollectionBusy, c.discover.CollectionError = false, visit.pageError
				c.discover.CollectionResume = visit.position
				break
			}
			c.clearCollectionsLocked()
			// The section underneath is visible again; its artwork may have been
			// evicted by the collection's covers.
			sectionHook = c.hooks.OnSectionShown
			shownSection = c.section
		}
	case domain.ActionSetSearchSource:
		if c.search.SourceID != action.PluginID {
			c.search.SourceID = action.PluginID
			if strings.TrimSpace(c.search.Query) != "" {
				forwardedPlugin = domain.Action{Kind: domain.ActionRunSearch, StringValue: c.search.Query, PluginID: c.search.SourceID, CatalogKind: c.search.Kind}
				pluginHook = c.hooks.OnPluginAction
			}
		}
	case domain.ActionSetSearchKind:
		if action.CatalogKind.Valid() && c.search.Kind != action.CatalogKind {
			c.search.Kind = action.CatalogKind
			if strings.TrimSpace(c.search.Query) != "" {
				forwardedPlugin = domain.Action{Kind: domain.ActionRunSearch, StringValue: c.search.Query, PluginID: c.search.SourceID, CatalogKind: c.search.Kind}
				pluginHook = c.hooks.OnPluginAction
			}
		}
	case domain.ActionImportPluginPath:
		if strings.TrimSpace(action.StringValue) != "" {
			if c.discover.Collection != nil || c.discover.CollectionReq != nil {
				c.clearCollectionsLocked()
				sectionHook, shownSection = c.hooks.OnSectionShown, domain.NavPlugins
			}
			c.section = domain.NavPlugins
			c.market.Tab = domain.PluginsTabInstalled
			c.nowPlayingOpen = false
			c.commandPaletteOpen = false
			forwardedPlugin = action
			pluginHook = c.hooks.OnPluginAction
		}
	case domain.ActionImportPluginFolder,
		domain.ActionImportPluginZip,
		domain.ActionConfirmPluginImport,
		domain.ActionSetPluginEnabled,
		domain.ActionReloadPlugin,
		domain.ActionReloadAllPlugins,
		domain.ActionUninstallPlugin,
		domain.ActionOpenPluginsDir,
		domain.ActionSavePluginConfig,
		domain.ActionClearPluginSecret,
		domain.ActionGrantLocalNetwork,
		domain.ActionRevokeLocalNetwork,
		domain.ActionGrantPluginProcess,
		domain.ActionRevokePluginProcess,
		domain.ActionStartPluginAuth,
		domain.ActionCancelPluginAuth,
		domain.ActionLogoutPluginAuth,
		domain.ActionOpenExternalURL,
		domain.ActionSelectDiscoverSource,
		domain.ActionSelectDiscoverTab,
		domain.ActionLoadMoreDiscover,
		domain.ActionOpenCollection,
		domain.ActionLoadMoreCollection,
		domain.ActionRunSearch,
		domain.ActionRefreshLyrics:
		forwardedPlugin = action
		pluginHook = c.hooks.OnPluginAction
	case domain.ActionSetLibraryFilter:
		if action.LibraryFilter != nil {
			c.libraryFilter = action.LibraryFilter.Clone()
			c.beginLibraryFilterLocked()
			forwardedLibrary = action
			cp := c.libraryFilter.Clone()
			forwardedLibrary.LibraryFilter = &cp
			libraryHook = c.hooks.OnLibraryAction
		}
	case domain.ActionInspectTrack:
		if action.TrackKey == "" || c.inspectedKey == action.TrackKey {
			c.inspectedKey = ""
		} else {
			c.inspectedKey = action.TrackKey
		}
	case domain.ActionCycleTagFilter:
		nextMode := c.tags.Filter.ModeFor(action.Int64Value).Next()
		c.tags.Filter = c.tags.Filter.WithTagMode(action.Int64Value, nextMode)
		cp := c.tags.Filter.Clone()
		forwardedLibrary = domain.Action{Kind: domain.ActionCycleTagFilter, Int64Value: action.Int64Value, LibraryFilter: &cp}
		libraryHook = c.hooks.OnLibraryAction
	case domain.ActionClearTagFilter:
		c.tags.Filter = domain.LibraryFilter{}
		forwardedLibrary = action
		libraryHook = c.hooks.OnLibraryAction
	case domain.ActionSelectPlaylist:
		c.playlists.SelectedID = action.Int64Value
		forwardedLibrary = action
		libraryHook = c.hooks.OnLibraryAction
	case domain.ActionSelectSmartPlaylist:
		c.smartPlaylists.SelectedID = action.Int64Value
		c.smartPlaylists.PreviewError = ""
		forwardedLibrary = action
		libraryHook = c.hooks.OnLibraryAction
	case domain.ActionOpenRelink:
		if action.Track != nil {
			tr := *action.Track
			c.relink = &domain.RelinkState{OldTrack: tr, Query: tr.Title}
			forwardedLibrary = domain.Action{Kind: domain.ActionOpenRelink, Track: &tr, StringValue: tr.Title}
			libraryHook = c.hooks.OnLibraryAction
		}
	case domain.ActionCloseRelink:
		c.relink = nil
		forwardedLibrary = action
		libraryHook = c.hooks.OnLibraryAction
	case domain.ActionSearchRelink:
		if c.relink != nil {
			c.relink.Query = action.StringValue
			tr := c.relink.OldTrack
			forwardedLibrary = domain.Action{Kind: domain.ActionSearchRelink, Track: &tr, StringValue: action.StringValue}
			libraryHook = c.hooks.OnLibraryAction
		}
	case domain.ActionSetStatsWindow:
		if action.StatsWindow.Valid() {
			c.stats.Window = action.StatsWindow
			forwardedLibrary = action
			libraryHook = c.hooks.OnLibraryAction
		}
	case domain.ActionCollectTrack,
		domain.ActionRemoveFromLibrary,
		domain.ActionSetTrackLiked,
		domain.ActionSetTrackRating,
		domain.ActionSetTrackNote,
		domain.ActionCreateTag,
		domain.ActionDeleteTag,
		domain.ActionToggleTrackTag,
		domain.ActionBatchApplyTag,
		domain.ActionCreatePlaylist,
		domain.ActionRenamePlaylist,
		domain.ActionDeletePlaylist,
		domain.ActionAddTrackToPlaylist,
		domain.ActionRemovePlaylistItem,
		domain.ActionMovePlaylistItem,
		domain.ActionPreviewSmartPlaylist,
		domain.ActionSaveSmartPlaylist,
		domain.ActionDeleteSmartPlaylist,
		domain.ActionConfirmRelink,
		domain.ActionRefreshStats,
		domain.ActionCoverBatch, domain.ActionReplaceCover, domain.ActionLockCover, domain.ActionUnlockCover, domain.ActionRestoreBackup,
		domain.ActionExportBackup,
		domain.ActionImportBackup:
		forwardedLibrary = action
		libraryHook = c.hooks.OnLibraryAction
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
	if addFolderHook != nil {
		addFolderHook()
	}
	if rescanHook != nil {
		rescanHook()
	}
	if removeFolderHook != nil {
		removeFolderHook(removedFolder)
	}
	if playbackHook != nil {
		playbackHook(forwardedPlayback)
	}
	if pickCacheHook != nil {
		pickCacheHook()
	}
	if resetCacheHook != nil {
		resetCacheHook()
	}
	if cacheMaxHook != nil {
		cacheMaxHook(cacheMaxVal)
	}
	if clearCacheHook != nil {
		clearCacheHook()
	}
	if downloadHook != nil {
		downloadHook(forwardedDownload)
	}
	if pluginHook != nil {
		pluginHook(forwardedPlugin)
	}
	if marketHook != nil {
		marketHook(forwardedMarket)
	}
	if libraryHook != nil {
		libraryHook(forwardedLibrary)
	}
	if sectionHook != nil {
		sectionHook(shownSection)
	}
	if fullscreenHook != nil {
		fullscreenHook(fullscreenVal)
	}
	if overlaySyncHook != nil {
		overlaySyncHook()
	}
	if lyricOffsetHook != nil {
		lyricOffsetHook(lyricOffsetKey, lyricOffsetVal)
	}
	if reloadThemesHook != nil {
		reloadThemesHook()
	}
	if openThemesDirHook != nil {
		openThemesDirHook()
	}
	if autoUpdateHook != nil {
		autoUpdateHook(action.BoolValue)
	}
	if checkUpdateHook != nil {
		checkUpdateHook()
	}
	if installUpdateHook != nil {
		installUpdateHook()
	}
	if relaunchUpdHook != nil {
		relaunchUpdHook()
	}
}

func (c *Controller) themeVariantLocked(themeID string) string {
	for _, opt := range c.themes {
		if opt.ID == themeID {
			return opt.Variant
		}
	}
	if themeID == domain.DefaultDarkThemeID || themeID == domain.WarmVinylThemeID {
		return string(theme.VariantDark)
	}
	return string(theme.VariantLight)
}

func (c *Controller) resolvedLyricsOrderLocked() []string {
	var available []string
	for _, p := range c.plugins {
		if p.Loaded && p.Manifest.HasCapability(domain.CapLyrics) {
			available = append(available, p.Manifest.ID)
		}
	}
	seen := make(map[string]bool, len(available))
	out := make([]string, 0, len(available))
	for _, id := range c.settings.LyricsSourcePriority {
		if slices.Contains(available, id) && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range available {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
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
