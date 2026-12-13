package domain

import (
	"slices"
	"strings"
)

// BackupSchemaVersion is the JSON version marker for sanitized full-library backups.
const BackupSchemaVersion = 1

// TagWithCount pairs a user-defined Tag with its count of active in-library tracks and optional namespace prefix.
type TagWithCount struct {
	Tag        Tag
	Namespace  string
	ShortName  string
	TrackCount int
}

// SplitTagNamespace extracts an optional "namespace/label" split (e.g. "mood/night" -> "mood", "night").
func SplitTagNamespace(name string) (ns, short string) {
	trimmed := strings.TrimSpace(name)
	if idx := strings.IndexByte(trimmed, '/'); idx > 0 && idx < len(trimmed)-1 {
		return trimmed[:idx], trimmed[idx+1:]
	}
	return "", trimmed
}

// TagFilterMode cycles a tag chip across inactive, AND (all), OR (any), and NOT (exclude).
type TagFilterMode string

const (
	TagFilterOff     TagFilterMode = ""
	TagFilterAll     TagFilterMode = "all"
	TagFilterAny     TagFilterMode = "any"
	TagFilterExclude TagFilterMode = "exclude"
)

// Next cycles tag filter modes: off -> all -> any -> exclude -> off.
func (m TagFilterMode) Next() TagFilterMode {
	switch m {
	case TagFilterOff:
		return TagFilterAll
	case TagFilterAll:
		return TagFilterAny
	case TagFilterAny:
		return TagFilterExclude
	default:
		return TagFilterOff
	}
}

type LibraryIssue string

const (
	IssueMissing    LibraryIssue = "missing"
	IssueIncomplete LibraryIssue = "incomplete"
	IssueDuplicate  LibraryIssue = "duplicate"
	IssueUntagged   LibraryIssue = "untagged"
)

type LibrarySort string

const (
	SortTitle    LibrarySort = "title"
	SortRating   LibrarySort = "rating"
	SortDuration LibrarySort = "duration"
)

// LibraryFilter selects personal library tracks using strictly parameterized AND / OR / NOT tag predicates.
type LibraryFilter struct {
	Issue              LibraryIssue
	Sort               LibrarySort
	AllTagIDs          []int64
	AnyTagIDs          []int64
	ExcludeTagIDs      []int64
	LikedOnly          bool
	MinRating          int
	IncludeUnavailable bool
	Query              string
	// Album and Artist narrow the library to exact metadata matches when set
	// from a clicked track credit (local albums/artists).
	Album  string
	Artist string
}

// Active also covers sorting: a sorted result must not replace the home catalog.
func (f LibraryFilter) Active() bool {
	return f.Issue != "" || f.Sort != "" || f.LikedOnly || f.IncludeUnavailable || f.MinRating > 0 ||
		strings.TrimSpace(f.Query) != "" || f.Album != "" || f.Artist != "" ||
		len(f.AllTagIDs)+len(f.AnyTagIDs)+len(f.ExcludeTagIDs) > 0
}

// Clone detaches tag ID slices.
func (f LibraryFilter) Clone() LibraryFilter {
	out := f
	out.AllTagIDs = slices.Clone(f.AllTagIDs)
	out.AnyTagIDs = slices.Clone(f.AnyTagIDs)
	out.ExcludeTagIDs = slices.Clone(f.ExcludeTagIDs)
	return out
}

// ModeFor reports which filter bucket tagID currently occupies.
func (f LibraryFilter) ModeFor(tagID int64) TagFilterMode {
	switch {
	case slices.Contains(f.AllTagIDs, tagID):
		return TagFilterAll
	case slices.Contains(f.AnyTagIDs, tagID):
		return TagFilterAny
	case slices.Contains(f.ExcludeTagIDs, tagID):
		return TagFilterExclude
	default:
		return TagFilterOff
	}
}

// WithTagMode returns a copy placing tagID exclusively in mode's slice (or clearing it).
func (f LibraryFilter) WithTagMode(tagID int64, mode TagFilterMode) LibraryFilter {
	out := f.Clone()
	out.AllTagIDs = removeInt64(out.AllTagIDs, tagID)
	out.AnyTagIDs = removeInt64(out.AnyTagIDs, tagID)
	out.ExcludeTagIDs = removeInt64(out.ExcludeTagIDs, tagID)
	switch mode {
	case TagFilterAll:
		out.AllTagIDs = append(out.AllTagIDs, tagID)
	case TagFilterAny:
		out.AnyTagIDs = append(out.AnyTagIDs, tagID)
	case TagFilterExclude:
		out.ExcludeTagIDs = append(out.ExcludeTagIDs, tagID)
	}
	return out
}

func removeInt64(list []int64, target int64) []int64 {
	if len(list) == 0 {
		return nil
	}
	out := make([]int64, 0, len(list))
	for _, v := range list {
		if v != target {
			out = append(out, v)
		}
	}
	return out
}

// TrackUserSummary projects lightweight user-owned annotations for table rows and inspectors.
type TrackUserSummary struct {
	InLibrary bool
	Liked     bool
	Rating    int
	Note      string
	PlayCount int64
	TagIDs    []int64
}

// Clone detaches TagIDs.
func (s TrackUserSummary) Clone() TrackUserSummary {
	out := s
	out.TagIDs = slices.Clone(s.TagIDs)
	return out
}

// PlaylistSummary extends Playlist with item counts, aggregate playback duration,
// and the artwork of the first item that has a cached cover.
type PlaylistSummary struct {
	Playlist        Playlist
	TrackCount      int
	TotalDurationMS int64
	// CoverRef is the cached cover filename or public URL of the first playlist
	// item with artwork; empty when no item has a cached cover yet.
	CoverRef string
	// CoverSourceID identifies the plugin that owns CoverRef so remote artwork
	// can be fetched through that plugin's network whitelist.
	CoverSourceID string
}

// PlaylistEntry joins a saved PlaylistItem placeholder snapshot with live tracks cache status.
type PlaylistEntry struct {
	Item      PlaylistItem
	Track     *Track
	Available bool
}

// DisplayTrack returns the live track when available, otherwise synthesizes a placeholder Track from saved snapshots.
func (e PlaylistEntry) DisplayTrack() Track {
	if e.Track != nil {
		cp := *e.Track
		cp.Available = e.Available
		return cp
	}
	srcID, itemID, _ := e.Item.TrackKey.Parse()
	return Track{
		Key:        e.Item.TrackKey,
		SourceID:   srcID,
		ItemID:     itemID,
		Title:      e.Item.SnapTitle,
		Artist:     e.Item.SnapArtist,
		Album:      e.Item.SnapAlbum,
		DurationMS: e.Item.SnapDurationMS,
		Available:  false,
	}
}

// Clone detaches the live Track pointer.
func (e PlaylistEntry) Clone() PlaylistEntry {
	out := e
	if e.Track != nil {
		cp := *e.Track
		out.Track = &cp
	}
	return out
}

// PlaylistsState captures the active NavPlaylists view snapshot.
type PlaylistsState struct {
	Items      []PlaylistSummary
	SelectedID int64
	Entries    []PlaylistEntry
}

// Clone detaches slices.
func (s PlaylistsState) Clone() PlaylistsState {
	out := s
	out.Items = slices.Clone(s.Items)
	if len(s.Entries) > 0 {
		out.Entries = make([]PlaylistEntry, len(s.Entries))
		for i, e := range s.Entries {
			out.Entries[i] = e.Clone()
		}
	}
	return out
}

// TagsState captures the active NavTags multi-tag filter view snapshot.
type TagsState struct {
	All    []TagWithCount
	Filter LibraryFilter
	Tracks []Track
}

// Clone detaches slices.
func (s TagsState) Clone() TagsState {
	out := s
	out.All = slices.Clone(s.All)
	out.Filter = s.Filter.Clone()
	out.Tracks = slices.Clone(s.Tracks)
	return out
}

// SmartPlaylistsState captures the saved smart playlists, active selection, and live rule evaluation preview.
type SmartPlaylistsState struct {
	Items        []SmartPlaylist
	SelectedID   int64
	PreviewCount int
	PreviewError string
	Tracks       []Track
}

// Clone detaches slices.
func (s SmartPlaylistsState) Clone() SmartPlaylistsState {
	out := s
	out.Items = slices.Clone(s.Items)
	out.Tracks = slices.Clone(s.Tracks)
	return out
}

// RelinkState tracks an open manual cross-source track replacement prompt.
type RelinkState struct {
	OldTrack   Track
	Query      string
	Candidates []Track
}

// Clone detaches Candidates.
func (r *RelinkState) Clone() *RelinkState {
	if r == nil {
		return nil
	}
	cp := *r
	cp.Candidates = slices.Clone(r.Candidates)
	return &cp
}

// StatsWindow selects the aggregation horizon displayed on the listening statistics page.
type StatsWindow string

const (
	StatsWindow7Days  StatsWindow = "7d"
	StatsWindow30Days StatsWindow = "30d"
	StatsWindowYear   StatsWindow = "year"
	StatsWindowAll    StatsWindow = "all"
)

// Valid reports whether w is a supported statistics timeframe.
func (w StatsWindow) Valid() bool {
	return w == StatsWindow7Days || w == StatsWindow30Days || w == StatsWindowYear || w == StatsWindowAll
}

// StatsRankItem stores one ranked entity (track, artist, or tag) in a StatsReport.
type StatsRankItem struct {
	Key       string
	Title     string
	Subtitle  string
	PlayCount int64
	ListenMS  int64
}

// StatsRecentEvent pairs a persisted PlayEvent with its human-readable track caption.
type StatsRecentEvent struct {
	Event  PlayEvent
	Title  string
	Artist string
}

// StatsReport holds aggregated listening metrics computed over a StatsWindow (including uncollected auditions).
type StatsReport struct {
	Window         StatsWindow
	TotalListenMS  int64
	TotalEvents    int64
	CompletedCount int64
	SkippedCount   int64
	UniqueTracks   int64
	HourlyMS       [24]int64
	TopTracks      []StatsRankItem
	TopArtists     []StatsRankItem
	TopTags        []StatsRankItem
	Recent         []StatsRecentEvent
}

// Clone detaches ranked slices.
func (r StatsReport) Clone() StatsReport {
	out := r
	out.TopTracks = slices.Clone(r.TopTracks)
	out.TopArtists = slices.Clone(r.TopArtists)
	out.TopTags = slices.Clone(r.TopTags)
	out.Recent = slices.Clone(r.Recent)
	return out
}

// BackupSummary reports row counts written or merged during a sanitized JSON library backup operation.
type BackupSummary struct {
	Tracks         int
	UserMeta       int
	Tags           int
	TrackTags      int
	Playlists      int
	PlaylistItems  int
	SmartPlaylists int
	ManualLyrics   int
	PlayEvents     int
}
