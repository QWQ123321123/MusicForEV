package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// AppName is the canonical display name of the application.
	AppName = "MusicForEV"
	// AppIdentifier is the reverse-DNS bundle identifier declared in mygo.json.
	AppIdentifier = "com.musicforev.app"
	// PortableFlagFile switches storage paths to ./data beside the executable when present.
	PortableFlagFile = "portable.flag"
	// SettingsSchemaVersion is the current persisted AppSettings schema version.
	SettingsSchemaVersion = 2
	// ThemeSchemaVersion is the current theme token document schema version.
	ThemeSchemaVersion = 1
	// DefaultThemeID is the out-of-the-box Japanese warm-paper light theme preset.
	DefaultThemeID = "washi-light"
	// DefaultDarkThemeID is the paired muted ink dark theme preset.
	DefaultDarkThemeID = "sumi-dark"
	// WarmVinylThemeID is the built-in warm vintage vinyl dark preset.
	WarmVinylThemeID = "warm-vinyl"
	// NowPlayingSkinVinyl renders the classic spinning vinyl platter with synced lyrics.
	NowPlayingSkinVinyl = "vinyl"
	// NowPlayingSkinLyricFocus renders centered large-type lyrics over the misty fluid backdrop.
	NowPlayingSkinLyricFocus = "lyric-focus"
	// NowPlayingSkinMinimal renders a high-whitespace editorial cover layout.
	NowPlayingSkinMinimal = "minimal"
	// DefaultLyricOverlayFontSize is the default font size (DIPs) for desktop floating lyrics.
	DefaultLyricOverlayFontSize = 24
	// MinLyricOverlayFontSize and MaxLyricOverlayFontSize bound floating lyrics typography.
	MinLyricOverlayFontSize = 16
	MaxLyricOverlayFontSize = 44
	// MinLyricOffsetMS and MaxLyricOffsetMS bound per-track lyric timing adjustments (±15s).
	MinLyricOffsetMS int64 = -15000
	MaxLyricOffsetMS int64 = 15000
	// DefaultCacheMaxBytes is the default 2 GiB LRU cap for streamed online audio.
	DefaultCacheMaxBytes int64 = 2 * 1024 * 1024 * 1024
	// MinCacheMaxBytes prevents degenerate zero-capacity cache configurations.
	MinCacheMaxBytes int64 = 64 * 1024 * 1024
)

var (
	// ErrInvalidTrackKey indicates a track key that does not follow "<source_id>:<item_id>".
	ErrInvalidTrackKey = errors.New("invalid track key")
	// ErrNotFound indicates a requested record does not exist.
	ErrNotFound = errors.New("record not found")
)

// TrackKey uniquely identifies a track without merging entries across sources: "<source_id>:<item_id>".
type TrackKey string

// FormatTrackKey constructs a validated canonical track key.
func FormatTrackKey(sourceID, itemID string) (TrackKey, error) {
	sourceID = strings.TrimSpace(sourceID)
	itemID = strings.TrimSpace(itemID)
	if sourceID == "" || itemID == "" || strings.ContainsRune(sourceID, ':') {
		return "", fmt.Errorf("%w: source=%q item=%q", ErrInvalidTrackKey, sourceID, itemID)
	}
	return TrackKey(sourceID + ":" + itemID), nil
}

// Parse splits a TrackKey into its source identifier and source-local item identifier.
func (k TrackKey) Parse() (sourceID, itemID string, err error) {
	raw := string(k)
	idx := strings.IndexByte(raw, ':')
	if idx <= 0 || idx >= len(raw)-1 {
		return "", "", fmt.Errorf("%w: %q", ErrInvalidTrackKey, raw)
	}
	sourceID = raw[:idx]
	itemID = raw[idx+1:]
	if strings.TrimSpace(sourceID) == "" || strings.TrimSpace(itemID) == "" {
		return "", "", fmt.Errorf("%w: %q", ErrInvalidTrackKey, raw)
	}
	return sourceID, itemID, nil
}

// Track stores source-provided cached metadata, decoupled from user-owned records.
type Track struct {
	Key          TrackKey
	SourceID     string
	ItemID       string
	Title        string
	Artist       string
	Album        string
	AlbumArtist  string
	DurationMS   int64
	CoverRef     string
	ReplayGainDB float64
	ExtraJSON    string
	// Optional, transient online ranking data; not part of the library or backups.
	Popularity  float64 `json:"-"`
	ReleaseDate string  `json:"-"`
	Available   bool
	UpdatedAt   time.Time
}

// TrackUserMeta stores user-owned annotations and aggregated playback counters per TrackKey.
type TrackUserMeta struct {
	Key           TrackKey
	InLibrary     bool
	Liked         bool
	Rating        int
	Note          string
	GainOffsetDB  float64
	LyricOffsetMS int64
	LoopStartMS   int64
	LoopEndMS     int64
	PlayCount     int64
	SkipCount     int64
	TotalListenMS int64
	FirstPlayedAt *time.Time
	LastPlayedAt  *time.Time
	AddedAt       *time.Time
}

// Tag represents a user-defined label (optionally namespaced like "mood/night").
type Tag struct {
	ID        int64
	Name      string
	Color     string
	SortOrder int
	CreatedAt time.Time
}

// Playlist represents a user-curated playlist that can mix tracks across sources.
type Playlist struct {
	ID        int64
	Name      string
	Note      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// PlaylistItem links a Playlist slot to a TrackKey while keeping a metadata snapshot for unavailable tracks.
type PlaylistItem struct {
	ID             int64
	PlaylistID     int64
	Position       int
	TrackKey       TrackKey
	SnapTitle      string
	SnapArtist     string
	SnapAlbum      string
	SnapDurationMS int64
	AddedAt        time.Time
}

// SmartPlaylist stores a persisted allow-listed AST query compiled to parameterized SQL.
type SmartPlaylist struct {
	ID         int64
	Name       string
	Icon       string
	RuleJSON   string
	SortBy     string
	SortDir    string
	LimitCount int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// PlayOutcome classifies how a playback listening session concluded.
type PlayOutcome string

const (
	PlayOutcomeCompleted PlayOutcome = "completed"
	PlayOutcomeSkipped   PlayOutcome = "skipped"
	PlayOutcomePartial   PlayOutcome = "partial"
)

// PlayEvent records an immutable playback ledger entry, including uncollected auditions.
type PlayEvent struct {
	ID              int64
	TrackKey        TrackKey
	SourceID        string
	StartedAt       time.Time
	EndedAt         time.Time
	ListenedMS      int64
	TrackDurationMS int64
	Outcome         PlayOutcome
	ContextType     string
}

// LyricCacheEntry persists the chosen or fallback lyric payload bound to a TrackKey.
type LyricCacheEntry struct {
	TrackKey         TrackKey
	LyricSourceID    string
	Format           string
	ContentJSON      string
	SelectedManually bool
	UpdatedAt        time.Time
}
