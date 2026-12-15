package domain

import (
	"maps"
	"math"
	"slices"
	"strings"
)

// ThemeMode controls whether appearance follows the operating system or locks to light/dark.
type ThemeMode string

const (
	ThemeModeLight  ThemeMode = "light"
	ThemeModeDark   ThemeMode = "dark"
	ThemeModeSystem ThemeMode = "system"
)

// Valid reports whether m is a supported theme mode.
func (m ThemeMode) Valid() bool {
	return m == ThemeModeLight || m == ThemeModeDark || m == ThemeModeSystem
}

// CloseAction controls what happens when the user closes the main window.
type CloseAction string

const (
	CloseActionTray CloseAction = "tray"
	CloseActionQuit CloseAction = "quit"
)

// Valid reports whether a is a supported window close action.
func (a CloseAction) Valid() bool {
	return a == CloseActionTray || a == CloseActionQuit
}

// MiniPlayerMode is opt-in so upgrading never opens an extra desktop window.
type MiniPlayerMode string

const (
	MiniPlayerOff    MiniPlayerMode = ""
	MiniPlayerAuto   MiniPlayerMode = "auto"
	MiniPlayerPinned MiniPlayerMode = "pinned"
)

func (m MiniPlayerMode) Valid() bool {
	return m == MiniPlayerOff || m == MiniPlayerAuto || m == MiniPlayerPinned
}

// SoundSettings uses signed dB, except for Balance (-100 left to +100 right).
// Zero values preserve the legacy audio path for older settings files.
type SoundSettings struct {
	Enabled bool   `json:"enabled"`
	Bands   [5]int `json:"bands_db"`
	Preamp  int    `json:"preamp_db"`
	Balance int    `json:"balance"`
	Mono    bool   `json:"mono"`
}

func (s SoundSettings) Normalized() SoundSettings {
	for i, v := range s.Bands {
		s.Bands[i] = max(-12, min(12, v))
	}
	s.Preamp = max(-12, min(12, s.Preamp))
	s.Balance = max(-100, min(100, s.Balance))
	return s
}

// HomePreferences uses opt-out flags so absent fields keep existing sections visible.
type HomePreferences struct {
	HideDaily    bool `json:"hide_daily"`
	HideRecent   bool `json:"hide_recent"`
	HideLiked    bool `json:"hide_liked"`
	HideAlbums   bool `json:"hide_albums"`
	HideDigest   bool `json:"hide_digest"`
	HideDiscover bool `json:"hide_discover"`
}

// AppSettings holds versioned user preferences persisted outside secret storage.
type AppSettings struct {
	LibraryTitlePercent    int               `json:"library_title_percent,omitempty"`
	LibraryAnchor          TrackKey          `json:"library_anchor,omitempty"`
	Sound                  SoundSettings     `json:"sound"`
	Home                   HomePreferences   `json:"home"`
	SchemaVersion          int               `json:"schema_version"`
	ThemeID                string            `json:"theme_id"`
	ThemeMode              ThemeMode         `json:"theme_mode"`
	CloseAction            CloseAction       `json:"close_action"`
	CacheDir               string            `json:"cache_dir"`
	CacheMaxBytes          int64             `json:"cache_max_bytes"`
	StreamQuality          StreamQuality     `json:"stream_quality"`
	DownloadDir            string            `json:"download_dir,omitempty"`
	LocalFolders           []string          `json:"local_folders,omitempty"`
	FluidInMainWindow      bool              `json:"fluid_in_main_window"`
	ReducedMotion          bool              `json:"reduced_motion"`
	Wallpaper              WallpaperSettings `json:"wallpaper"`
	NowPlayingSkin         string            `json:"now_playing_skin"`
	DynamicCoverColors     bool              `json:"dynamic_cover_colors"`
	MiniPlayerMode         MiniPlayerMode    `json:"mini_player_mode,omitempty"`
	LyricOverlayVisible    bool              `json:"lyric_overlay_visible"`
	LyricOverlayLocked     bool              `json:"lyric_overlay_locked"`
	LyricOverlaySingleLine bool              `json:"lyric_overlay_single_line"`
	LyricOverlayFontSize   int               `json:"lyric_overlay_font_size"`
	CrossfadeEnabled       bool              `json:"crossfade_enabled"`
	CrossfadeSec           float64           `json:"crossfade_sec"`
	PlaybackSpeed          float64           `json:"playback_speed"`
	PreservesPitch         bool              `json:"preserves_pitch"`
	// AutoPauseOnDeviceLost pauses playback when the active output device disappears,
	// as when Bluetooth headphones disconnect or wired headphones are unplugged.
	AutoPauseOnDeviceLost bool `json:"auto_pause_on_device_lost"`
	// Missing in older settings: automatic release checks are enabled by default.
	DisableAutoUpdateChecks bool                `json:"disable_auto_update_checks,omitempty"`
	EnabledPlugins          map[string]bool     `json:"enabled_plugins,omitempty"`
	PluginGainDB            map[string]float64  `json:"plugin_gain_db,omitempty"`
	LyricsSourcePriority    []string            `json:"lyrics_source_priority,omitempty"`
	LocalNetworkGrants      map[string][]string `json:"local_network_grants,omitempty"`
	ProcessGrants           map[string][]string `json:"process_grants,omitempty"`
}

// DefaultSettings returns safe baseline settings matching the agreed product defaults.
func DefaultSettings() AppSettings {
	return AppSettings{
		SchemaVersion:          SettingsSchemaVersion,
		ThemeID:                DefaultThemeID,
		ThemeMode:              ThemeModeLight,
		CloseAction:            CloseActionTray,
		CacheMaxBytes:          DefaultCacheMaxBytes,
		StreamQuality:          DefaultStreamQuality,
		FluidInMainWindow:      false,
		ReducedMotion:          false,
		Wallpaper:              DefaultWallpaperSettings(),
		NowPlayingSkin:         NowPlayingSkinVinyl,
		DynamicCoverColors:     true,
		LyricOverlayVisible:    false,
		LyricOverlayLocked:     false,
		LyricOverlaySingleLine: false,
		LyricOverlayFontSize:   DefaultLyricOverlayFontSize,
		CrossfadeEnabled:       false,
		CrossfadeSec:           2.5,
		PlaybackSpeed:          1.0,
		PreservesPitch:         true,
		AutoPauseOnDeviceLost:  true,
		EnabledPlugins:         map[string]bool{},
		PluginGainDB:           map[string]float64{},
		LyricsSourcePriority:   nil,
		LocalNetworkGrants:     map[string][]string{},
		ProcessGrants:          map[string][]string{},
	}
}

// Clone returns a deep copy so UI snapshots cannot alias mutable map/slice state.
func (s AppSettings) Clone() AppSettings {
	out := s
	if s.EnabledPlugins != nil {
		out.EnabledPlugins = maps.Clone(s.EnabledPlugins)
	}
	if s.PluginGainDB != nil {
		out.PluginGainDB = maps.Clone(s.PluginGainDB)
	}
	if s.LocalFolders != nil {
		out.LocalFolders = slices.Clone(s.LocalFolders)
	}
	if s.LyricsSourcePriority != nil {
		out.LyricsSourcePriority = slices.Clone(s.LyricsSourcePriority)
	}
	if s.LocalNetworkGrants != nil {
		out.LocalNetworkGrants = make(map[string][]string, len(s.LocalNetworkGrants))
		for k, v := range s.LocalNetworkGrants {
			out.LocalNetworkGrants[k] = slices.Clone(v)
		}
	}
	if s.ProcessGrants != nil {
		out.ProcessGrants = make(map[string][]string, len(s.ProcessGrants))
		for k, v := range s.ProcessGrants {
			out.ProcessGrants[k] = slices.Clone(v)
		}
	}
	return out
}

// Normalize coerces missing or invalid values back to safe defaults and reports user-facing notes.
func (s AppSettings) Normalize() (AppSettings, []string) {
	def := DefaultSettings()
	out := s.Clone()
	var warnings []string
	if n := out.LibraryTitlePercent; n != 0 && (n < 40 || n > 80) {
		out.LibraryTitlePercent = 0
		warnings = append(warnings, "曲库列宽无效，已恢复默认比例")
	}
	if out.LibraryAnchor != "" {
		if _, _, err := out.LibraryAnchor.Parse(); err != nil {
			out.LibraryAnchor = ""
			warnings = append(warnings, "曲库位置无效，已返回顶部")
		}
	}
	legacySchema := out.SchemaVersion < SettingsSchemaVersion

	if out.SchemaVersion <= 0 {
		out.SchemaVersion = def.SchemaVersion
		warnings = append(warnings, "配置缺少 schema_version，已回退到当前版本默认值")
	} else if out.SchemaVersion > SettingsSchemaVersion {
		out.SchemaVersion = def.SchemaVersion
		warnings = append(warnings, "检测到更高版本配置，未识别字段已忽略并按当前版本读取")
	}
	if legacySchema {
		// Schema 2 added AutoPauseOnDeviceLost. Settings written before it have
		// no value to honor, so migration enables the new default rather than
		// silently turning the safety behavior off.
		out.AutoPauseOnDeviceLost = def.AutoPauseOnDeviceLost
		out.SchemaVersion = SettingsSchemaVersion
	}
	if strings.TrimSpace(out.ThemeID) == "" {
		out.ThemeID = def.ThemeID
	}
	if !out.ThemeMode.Valid() {
		out.ThemeMode = def.ThemeMode
		warnings = append(warnings, "外观模式无效，已回退为和纸浅色")
	}
	if !out.CloseAction.Valid() {
		out.CloseAction = def.CloseAction
		warnings = append(warnings, "关闭窗口行为无效，已回退为最小化到托盘")
	}
	out.CacheDir = strings.TrimSpace(out.CacheDir)
	if out.CacheMaxBytes < MinCacheMaxBytes {
		if out.CacheMaxBytes != 0 {
			warnings = append(warnings, "音频缓存上限过小，已回退为默认 2 GB")
		}
		out.CacheMaxBytes = def.CacheMaxBytes
	} else if out.CacheMaxBytes > MaxCacheMaxBytes {
		out.CacheMaxBytes = MaxCacheMaxBytes
	}
	if !out.StreamQuality.Valid() {
		if out.StreamQuality != "" {
			warnings = append(warnings, "在线音质设置无效，已回退为较高音质")
		}
		out.StreamQuality = def.StreamQuality
	}
	out.DownloadDir = strings.TrimSpace(out.DownloadDir)
	if len(out.LocalFolders) > 0 {
		seen := make(map[string]bool, len(out.LocalFolders))
		dedup := make([]string, 0, len(out.LocalFolders))
		for _, folder := range out.LocalFolders {
			trimmed := strings.TrimSpace(folder)
			if trimmed == "" {
				continue
			}
			key := strings.ToLower(trimmed)
			if seen[key] {
				continue
			}
			seen[key] = true
			dedup = append(dedup, trimmed)
		}
		out.LocalFolders = dedup
	}
	out.Wallpaper = out.Wallpaper.Normalize()
	switch strings.TrimSpace(out.NowPlayingSkin) {
	case NowPlayingSkinVinyl, NowPlayingSkinLyricFocus, NowPlayingSkinMinimal:
		out.NowPlayingSkin = strings.TrimSpace(out.NowPlayingSkin)
	default:
		out.NowPlayingSkin = def.NowPlayingSkin
	}
	if !out.MiniPlayerMode.Valid() {
		out.MiniPlayerMode = MiniPlayerOff
		warnings = append(warnings, "切歌小窗模式无效，已关闭小窗")
	}
	if out.LyricOverlayFontSize == 0 {
		out.LyricOverlayFontSize = def.LyricOverlayFontSize
	} else if out.LyricOverlayFontSize < MinLyricOverlayFontSize {
		out.LyricOverlayFontSize = MinLyricOverlayFontSize
	} else if out.LyricOverlayFontSize > MaxLyricOverlayFontSize {
		out.LyricOverlayFontSize = MaxLyricOverlayFontSize
	}
	if math.IsNaN(out.CrossfadeSec) || math.IsInf(out.CrossfadeSec, 0) || out.CrossfadeSec < 0 || out.CrossfadeSec > 12 {
		out.CrossfadeSec = def.CrossfadeSec
		warnings = append(warnings, "切歌淡变时长超出范围，已回退为 2.5 秒")
	}
	if sound := out.Sound.Normalized(); sound != out.Sound {
		out.Sound = sound
		warnings = append(warnings, "均衡器增益或声道平衡超出范围，已限制到有效值")
	}
	if math.IsNaN(out.PlaybackSpeed) || math.IsInf(out.PlaybackSpeed, 0) || out.PlaybackSpeed < 0.5 || out.PlaybackSpeed > 4.0 {
		out.PlaybackSpeed = def.PlaybackSpeed
		warnings = append(warnings, "播放倍速超出范围，已回退为 1.0x")
	}
	if out.EnabledPlugins == nil {
		out.EnabledPlugins = map[string]bool{}
	}
	if out.PluginGainDB == nil {
		out.PluginGainDB = map[string]float64{}
	} else {
		for k, v := range out.PluginGainDB {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				out.PluginGainDB[k] = 0
			} else if v < -24 {
				out.PluginGainDB[k] = -24
			} else if v > 24 {
				out.PluginGainDB[k] = 24
			}
		}
	}
	if len(out.LyricsSourcePriority) > 0 {
		seen := make(map[string]bool, len(out.LyricsSourcePriority))
		clean := make([]string, 0, len(out.LyricsSourcePriority))
		for _, id := range out.LyricsSourcePriority {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			clean = append(clean, id)
		}
		out.LyricsSourcePriority = clean
	}
	if out.LocalNetworkGrants == nil {
		out.LocalNetworkGrants = map[string][]string{}
	} else {
		for pid, hosts := range out.LocalNetworkGrants {
			seen := make(map[string]bool, len(hosts))
			clean := make([]string, 0, len(hosts))
			for _, h := range hosts {
				norm := strings.ToLower(strings.TrimSpace(h))
				if norm == "" || seen[norm] {
					continue
				}
				seen[norm] = true
				clean = append(clean, norm)
			}
			out.LocalNetworkGrants[pid] = clean
		}
	}
	if out.ProcessGrants == nil {
		out.ProcessGrants = map[string][]string{}
	} else {
		for pid, cmds := range out.ProcessGrants {
			seen := make(map[string]bool, len(cmds))
			clean := make([]string, 0, len(cmds))
			for _, cmd := range cmds {
				trimmed := strings.TrimSpace(cmd)
				if trimmed == "" || seen[trimmed] {
					continue
				}
				seen[trimmed] = true
				clean = append(clean, trimmed)
			}
			out.ProcessGrants[pid] = clean
		}
	}
	return out, warnings
}
