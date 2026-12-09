package domain

// NavSection identifies a primary destination in the main window sidebar.
type NavSection string

const (
	NavDiscover       NavSection = "discover"
	NavSearch         NavSection = "search"
	NavLibrary        NavSection = "library"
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
	case NavDiscover, NavSearch, NavLibrary, NavPlaylists, NavSmartPlaylists, NavTags, NavStats, NavPlugins, NavSettings:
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
}

// Snapshot is an immutable frame model consumed by internal/ui.
type Snapshot struct {
	Section        NavSection
	Settings       AppSettings
	SystemDark     bool
	NowPlayingOpen bool
	StatusNotice   string
	Storage        StorageInfo
	Wallpapers     []WallpaperItem
	WallpaperBusy  bool
}

// ActionKind enumerates discrete UI-to-controller commands.
type ActionKind string

const (
	ActionNavigate            ActionKind = "navigate"
	ActionSetThemeMode        ActionKind = "set_theme_mode"
	ActionSetCloseAction      ActionKind = "set_close_action"
	ActionSetFluidInMain      ActionKind = "set_fluid_in_main"
	ActionSetReducedMotion    ActionKind = "set_reduced_motion"
	ActionPickWallpaper       ActionKind = "pick_wallpaper"
	ActionSelectWallpaper     ActionKind = "select_wallpaper"
	ActionApplyWallpaperBoth  ActionKind = "apply_wallpaper_both"
	ActionDeleteWallpaper     ActionKind = "delete_wallpaper"
	ActionSetWallpaperFit     ActionKind = "set_wallpaper_fit"
	ActionSetWallpaperAnchor  ActionKind = "set_wallpaper_anchor"
	ActionSetWallpaperScrim   ActionKind = "set_wallpaper_scrim"
	ActionSetWallpaperBlur    ActionKind = "set_wallpaper_blur"
	ActionSetWallpaperOverlay ActionKind = "set_wallpaper_overlay"
	ActionSetNowPlayingOpen   ActionKind = "set_now_playing_open"
	ActionToggleNowPlaying    ActionKind = "toggle_now_playing"
	ActionDismissNotice       ActionKind = "dismiss_notice"
)

// Action represents a single user intent dispatched from internal/ui to internal/app.
type Action struct {
	Kind          ActionKind
	Section       NavSection
	ThemeMode     ThemeMode
	CloseAction   CloseAction
	WallpaperSlot WallpaperSlot
	WallpaperFit  WallpaperFit
	StringValue   string
	FloatValue    float64
	FloatX        float64
	FloatY        float64
	BoolValue     bool
}
