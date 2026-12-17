package domain

// NavSection identifies a primary destination in the main window sidebar.
type NavSection string

const (
	NavHome           NavSection = "home"
	NavDiscover       NavSection = "discover"
	NavSearch         NavSection = "search"
	NavLibrary        NavSection = "library"
	NavAlbums         NavSection = "albums"
	NavArtists        NavSection = "artists"
	NavFavorites      NavSection = "favorites"
	NavPlaylists      NavSection = "playlists"
	NavSmartPlaylists NavSection = "smart_playlists"
	NavTags           NavSection = "tags"
	NavStats          NavSection = "stats"
	NavPlugins        NavSection = "plugins"
	NavSettings       NavSection = "settings"
)

// Valid reports whether n is a registered primary navigation section.
func (n NavSection) Valid() bool {
	switch n {
	case NavHome, NavDiscover, NavSearch, NavLibrary, NavAlbums, NavArtists, NavFavorites, NavPlaylists, NavSmartPlaylists, NavTags, NavStats, NavPlugins, NavSettings:
		return true
	default:
		return false
	}
}

// StorageInfo is a read-only projection of active filesystem locations shown in settings.
type StorageInfo struct {
	Portable      bool
	DataDir       string
	DBPath        string
	PluginsDir    string
	ThemesDir     string
	WallpapersDir string
	CacheDir      string
	DownloadDir   string
}

// ThemeOption describes an available built-in or user-provided JSON theme.
type ThemeOption struct {
	ID      string
	Name    string
	Variant string // "light" or "dark"
	Custom  bool
	Path    string
}

// AmbientRGB holds a UI-agnostic 8-bit sRGB triple for cover-extracted fluid atmosphere.
type AmbientRGB struct {
	R uint8
	G uint8
	B uint8
}

// AmbientPalette holds four harmonized desaturated ambient colors for both light and dark surfaces.
type AmbientPalette struct {
	Valid bool
	Light [4]AmbientRGB
	Dark  [4]AmbientRGB
}

// Snapshot is an immutable frame model consumed by internal/ui.
type Snapshot struct {
	Section            NavSection
	Settings           AppSettings
	SystemDark         bool
	Themes             []ThemeOption
	Ambient            AmbientPalette
	NowPlayingOpen     bool
	Fullscreen         bool
	QueueOpen          bool
	CommandPaletteOpen bool
	LyricOffsetMS      int64
	StatusNotice       string
	Toast              string
	ToastID            uint64
	Storage            StorageInfo
	Wallpapers         []WallpaperItem
	WallpaperBusy      bool
	CatalogRevision    uint64
	LibraryTracks      []Track
	LibraryAllTracks   []Track
	LibraryLoading     bool // The initial catalog query is pending, independent of folder scans.
	LibraryBusy        bool
	CoverProgress      string
	LibraryFiltering   bool
	LibraryFilter      LibraryFilter
	TrackMeta          map[TrackKey]TrackUserSummary
	InspectedKey       TrackKey
	Playlists          PlaylistsState
	Tags               TagsState
	SmartPlaylists     SmartPlaylistsState
	Relink             *RelinkState
	Stats              StatsReport
	Playback           PlaybackSnapshot
	Cache              CacheStats
	Downloads          []DownloadRecord
	DownloadByKey      map[TrackKey]DownloadRecord
	Plugins            []PluginInfo
	SelectedPluginID   string
	ImportPreview      *PluginImportPreview
	Market             MarketState
	Discover           DiscoverState
	Search             SearchState
	CurrentLyrics      *LyricDocument
	LyricsBusy         bool
	Update             UpdateState
}

// ActionKind enumerates discrete UI-to-controller commands.
type ActionKind string

const (
	ActionNavigate                  ActionKind = "navigate"
	ActionSetThemeID                ActionKind = "set_theme_id"
	ActionReloadThemes              ActionKind = "reload_themes"
	ActionOpenThemesDir             ActionKind = "open_themes_dir"
	ActionSetThemeMode              ActionKind = "set_theme_mode"
	ActionSetCloseAction            ActionKind = "set_close_action"
	ActionSetFluidInMain            ActionKind = "set_fluid_in_main"
	ActionSetDynamicCoverColors     ActionKind = "set_dynamic_cover_colors"
	ActionSetReducedMotion          ActionKind = "set_reduced_motion"
	ActionSetNowPlayingSkin         ActionKind = "set_now_playing_skin"
	ActionToggleFullscreen          ActionKind = "toggle_fullscreen"
	ActionSetFullscreen             ActionKind = "set_fullscreen"
	ActionSetMiniPlayerMode         ActionKind = "set_mini_player_mode"
	ActionSetLyricOverlayVisible    ActionKind = "set_lyric_overlay_visible"
	ActionToggleLyricOverlay        ActionKind = "toggle_lyric_overlay"
	ActionSetLyricOverlayLocked     ActionKind = "set_lyric_overlay_locked"
	ActionToggleLyricOverlayLocked  ActionKind = "toggle_lyric_overlay_locked"
	ActionSetLyricOverlaySingleLine ActionKind = "set_lyric_overlay_single_line"
	ActionSetLyricOverlayFontSize   ActionKind = "set_lyric_overlay_font_size"
	ActionAdjustLyricOffset         ActionKind = "adjust_lyric_offset"
	ActionResetLyricOffset          ActionKind = "reset_lyric_offset"
	ActionSetCommandPaletteOpen     ActionKind = "set_command_palette_open"
	ActionToggleCommandPalette      ActionKind = "toggle_command_palette"
	ActionPickWallpaper             ActionKind = "pick_wallpaper"
	ActionSelectWallpaper           ActionKind = "select_wallpaper"
	ActionApplyWallpaperBoth        ActionKind = "apply_wallpaper_both"
	ActionDeleteWallpaper           ActionKind = "delete_wallpaper"
	ActionSetWallpaperFit           ActionKind = "set_wallpaper_fit"
	ActionSetWallpaperAnchor        ActionKind = "set_wallpaper_anchor"
	ActionSetWallpaperScrim         ActionKind = "set_wallpaper_scrim"
	ActionSetWallpaperBlur          ActionKind = "set_wallpaper_blur"
	ActionSetWallpaperOverlay       ActionKind = "set_wallpaper_overlay"
	ActionSetNowPlayingOpen         ActionKind = "set_now_playing_open"
	ActionToggleNowPlaying          ActionKind = "toggle_now_playing"
	ActionToggleQueueDrawer         ActionKind = "toggle_queue_drawer"
	ActionSetQueueDrawerOpen        ActionKind = "set_queue_drawer_open"
	ActionAddLocalFolder            ActionKind = "add_local_folder"
	ActionRemoveLocalFolder         ActionKind = "remove_local_folder"
	ActionRescanLocal               ActionKind = "rescan_local"
	ActionPlayLibraryIndex          ActionKind = "play_library_index"
	ActionPlayQueueIndex            ActionKind = "play_queue_index"
	ActionPlayNext                  ActionKind = "play_next"
	ActionEnqueueTrack              ActionKind = "enqueue_track"
	ActionRemoveQueueIndex          ActionKind = "remove_queue_index"
	ActionUndoClearQueue            ActionKind = "undo_clear_queue"
	ActionDedupeQueue               ActionKind = "dedupe_queue"
	ActionMoveQueue                 ActionKind = "move_queue"
	ActionSetSleepTimer             ActionKind = "set_sleep_timer"
	ActionClearQueue                ActionKind = "clear_queue"
	ActionPrepareTrack              ActionKind = "prepare_track"
	ActionCancelTrackPrepare        ActionKind = "cancel_track_prepare"
	ActionTogglePlayPause           ActionKind = "toggle_play_pause"
	ActionStop                      ActionKind = "stop"
	ActionNextTrack                 ActionKind = "next_track"
	ActionPrevTrack                 ActionKind = "prev_track"
	ActionSeekMS                    ActionKind = "seek_ms"
	ActionSetVolume                 ActionKind = "set_volume"
	ActionToggleMute                ActionKind = "toggle_mute"
	ActionCycleRepeat               ActionKind = "cycle_repeat"
	ActionToggleShuffle             ActionKind = "toggle_shuffle"
	ActionSetPlaybackSpeed          ActionKind = "set_playback_speed"
	ActionSetSound                  ActionKind = "set_sound"
	ActionSetHomePreferences        ActionKind = "set_home_preferences"
	ActionTogglePreservesPitch      ActionKind = "toggle_preserves_pitch"
	ActionSetCrossfadeEnabled       ActionKind = "set_crossfade_enabled"
	ActionSetCrossfadeSec           ActionKind = "set_crossfade_sec"
	ActionSetAutoPauseOnDeviceLost  ActionKind = "set_auto_pause_on_device_lost"
	ActionSetAutoUpdateChecks       ActionKind = "set_auto_update_checks"
	ActionCheckUpdate               ActionKind = "check_update"
	ActionInstallUpdate             ActionKind = "install_update"
	ActionRelaunchUpdate            ActionKind = "relaunch_update"
	ActionSetTrackGainDB            ActionKind = "set_track_gain_db"
	ActionSetLoopPointA             ActionKind = "set_loop_point_a"
	ActionSetLoopPointB             ActionKind = "set_loop_point_b"
	ActionClearLoopRange            ActionKind = "clear_loop_range"
	ActionPickCacheDir              ActionKind = "pick_cache_dir"
	ActionResetCacheDir             ActionKind = "reset_cache_dir"
	ActionSetCacheMaxBytes          ActionKind = "set_cache_max_bytes"
	ActionClearAudioCache           ActionKind = "clear_audio_cache"
	ActionSetStreamQuality          ActionKind = "set_stream_quality"
	ActionDownloadTrack             ActionKind = "download_track"
	ActionDownloadTracks            ActionKind = "download_tracks"
	ActionCancelDownload            ActionKind = "cancel_download"
	ActionRetryDownload             ActionKind = "retry_download"
	ActionRevealDownload            ActionKind = "reveal_download"
	ActionOpenDownloadDir           ActionKind = "open_download_dir"
	ActionPickDownloadDir           ActionKind = "pick_download_dir"
	ActionResetDownloadDir          ActionKind = "reset_download_dir"
	ActionFocusLibrary              ActionKind = "focus_library"
	ActionSelectPlugin              ActionKind = "select_plugin"
	ActionImportPluginFolder        ActionKind = "import_plugin_folder"
	ActionImportPluginZip           ActionKind = "import_plugin_zip"
	ActionImportPluginPath          ActionKind = "import_plugin_path"
	ActionConfirmPluginImport       ActionKind = "confirm_plugin_import"
	ActionCancelPluginImport        ActionKind = "cancel_plugin_import"
	ActionSetPluginsTab             ActionKind = "set_plugins_tab"
	ActionAddMarketSource           ActionKind = "add_market_source"
	ActionAddDemoMarketSource       ActionKind = "add_demo_market_source"
	ActionToggleMarketSource        ActionKind = "toggle_market_source"
	ActionMoveMarketSource          ActionKind = "move_market_source"
	ActionRemoveMarketSource        ActionKind = "remove_market_source"
	ActionRefreshMarket             ActionKind = "refresh_market"
	ActionSelectMarketEntry         ActionKind = "select_market_entry"
	ActionSetMarketQuery            ActionKind = "set_market_query"
	ActionSetMarketCapFilter        ActionKind = "set_market_cap_filter"
	ActionSetMarketTagFilter        ActionKind = "set_market_tag_filter"
	ActionInstallMarketPlugin       ActionKind = "install_market_plugin"
	ActionRefreshCommunityPlugins   ActionKind = "refresh_community_plugins"
	ActionInstallGitHubPlugin       ActionKind = "install_github_plugin"
	ActionSetPluginEnabled          ActionKind = "set_plugin_enabled"
	ActionReloadPlugin              ActionKind = "reload_plugin"
	ActionReloadAllPlugins          ActionKind = "reload_all_plugins"
	ActionUninstallPlugin           ActionKind = "uninstall_plugin"
	ActionOpenPluginsDir            ActionKind = "open_plugins_dir"
	ActionSavePluginConfig          ActionKind = "save_plugin_config"
	ActionClearPluginSecret         ActionKind = "clear_plugin_secret"
	ActionSetPluginGainDB           ActionKind = "set_plugin_gain_db"
	ActionGrantLocalNetwork         ActionKind = "grant_local_network"
	ActionRevokeLocalNetwork        ActionKind = "revoke_local_network"
	ActionGrantPluginProcess        ActionKind = "grant_plugin_process"
	ActionRevokePluginProcess       ActionKind = "revoke_plugin_process"
	ActionStartPluginAuth           ActionKind = "start_plugin_auth"
	ActionCancelPluginAuth          ActionKind = "cancel_plugin_auth"
	ActionLogoutPluginAuth          ActionKind = "logout_plugin_auth"
	ActionOpenExternalURL           ActionKind = "open_external_url"
	ActionMoveLyricsSource          ActionKind = "move_lyrics_source"
	ActionSelectDiscoverSource      ActionKind = "select_discover_source"
	ActionSelectDiscoverTab         ActionKind = "select_discover_tab"
	ActionLoadMoreDiscover          ActionKind = "load_more_discover"
	ActionOpenCollection            ActionKind = "open_collection"
	ActionLoadMoreCollection        ActionKind = "load_more_collection"
	ActionCloseCollection           ActionKind = "close_collection"
	ActionPlayTrackList             ActionKind = "play_track_list"
	ActionRunSearch                 ActionKind = "run_search"
	ActionSetSearchSource           ActionKind = "set_search_source"
	ActionSetSearchKind             ActionKind = "set_search_kind"
	ActionRefreshLyrics             ActionKind = "refresh_lyrics"
	ActionSetLibraryFilter          ActionKind = "set_library_filter"
	ActionInspectTrack              ActionKind = "inspect_track"
	ActionCollectTrack              ActionKind = "collect_track"
	ActionRemoveFromLibrary         ActionKind = "remove_from_library"
	ActionSetTrackLiked             ActionKind = "set_track_liked"
	ActionSetTrackRating            ActionKind = "set_track_rating"
	ActionSetTrackNote              ActionKind = "set_track_note"
	ActionCreateTag                 ActionKind = "create_tag"
	ActionDeleteTag                 ActionKind = "delete_tag"
	ActionToggleTrackTag            ActionKind = "toggle_track_tag"
	ActionBatchApplyTag             ActionKind = "batch_apply_tag"
	ActionCycleTagFilter            ActionKind = "cycle_tag_filter"
	ActionClearTagFilter            ActionKind = "clear_tag_filter"
	ActionCreatePlaylist            ActionKind = "create_playlist"
	ActionRenamePlaylist            ActionKind = "rename_playlist"
	ActionDeletePlaylist            ActionKind = "delete_playlist"
	ActionSelectPlaylist            ActionKind = "select_playlist"
	ActionAddTrackToPlaylist        ActionKind = "add_track_to_playlist"
	ActionRemovePlaylistItem        ActionKind = "remove_playlist_item"
	ActionMovePlaylistItem          ActionKind = "move_playlist_item"
	ActionSelectSmartPlaylist       ActionKind = "select_smart_playlist"
	ActionPreviewSmartPlaylist      ActionKind = "preview_smart_playlist"
	ActionSaveSmartPlaylist         ActionKind = "save_smart_playlist"
	ActionDeleteSmartPlaylist       ActionKind = "delete_smart_playlist"
	ActionOpenRelink                ActionKind = "open_relink"
	ActionCloseRelink               ActionKind = "close_relink"
	ActionSearchRelink              ActionKind = "search_relink"
	ActionConfirmRelink             ActionKind = "confirm_relink"
	ActionSetStatsWindow            ActionKind = "set_stats_window"
	ActionRefreshStats              ActionKind = "refresh_stats"
	ActionCoverBatch                ActionKind = "cover_batch"
	ActionReplaceCover              ActionKind = "replace_cover"
	ActionLockCover                 ActionKind = "lock_cover"
	ActionUnlockCover               ActionKind = "unlock_cover"
	ActionLibraryWidth              ActionKind = "library_width"
	ActionLibraryAnchor             ActionKind = "library_anchor"
	ActionRestoreBackup             ActionKind = "restore_backup"
	ActionExportBackup              ActionKind = "export_backup"
	ActionImportBackup              ActionKind = "import_backup"
	ActionDismissNotice             ActionKind = "dismiss_notice"
)

// Action represents a single user intent dispatched from internal/ui to internal/app.
type Action struct {
	Sound         SoundSettings
	Home          HomePreferences
	Kind          ActionKind
	Section       NavSection
	ThemeMode     ThemeMode
	CloseAction   CloseAction
	WallpaperSlot WallpaperSlot
	WallpaperFit  WallpaperFit
	TrackKey      TrackKey
	Track         *Track
	Tracks        []Track
	CatalogKind   CatalogKind
	Collection    *CatalogCollection
	PageNumber    int                // Requested page number for ActionLoadMoreCollection.
	ReturnTo      CollectionPosition // Reading position before ActionOpenCollection.
	PluginID      string
	PluginsTab    PluginsTab
	PluginCap     PluginCapability
	SecondaryText string
	SettingsMap   map[string]string
	SecretMap     map[string]string
	Index         int
	Int64Value    int64
	SecondaryID   int64
	LibraryFilter *LibraryFilter
	SmartPlaylist *SmartPlaylist
	StatsWindow   StatsWindow
	StringValue   string
	FloatValue    float64
	FloatX        float64
	FloatY        float64
	BoolValue     bool
}
