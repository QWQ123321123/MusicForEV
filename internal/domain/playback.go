package domain

import "slices"

const (
	// SessionSchemaVersion is the persisted playback session schema version.
	SessionSchemaVersion = 1
	// MaxCacheMaxBytes bounds the user-configurable online audio LRU disk cache cap (32 GiB).
	MaxCacheMaxBytes int64 = 32 * 1024 * 1024 * 1024
	// MinTrackGainDB and MaxTrackGainDB bound per-track and plugin loudness offsets.
	MinTrackGainDB = -24.0
	MaxTrackGainDB = 18.0
)

// RepeatMode configures how the playback queue behaves when reaching the end of a track or list.
type RepeatMode string

const (
	RepeatOff RepeatMode = "off"
	RepeatAll RepeatMode = "all"
	RepeatOne RepeatMode = "one"
)

// Valid reports whether m is a supported repeat mode.
func (m RepeatMode) Valid() bool {
	return m == RepeatOff || m == RepeatAll || m == RepeatOne
}

// Next cycles repeat modes in order: off -> all -> one -> off.
func (m RepeatMode) Next() RepeatMode {
	switch m {
	case RepeatOff:
		return RepeatAll
	case RepeatAll:
		return RepeatOne
	default:
		return RepeatOff
	}
}

// PlaybackStatus reports the player engine's high-level lifecycle state.
type PlaybackStatus string

const (
	PlaybackStopped PlaybackStatus = "stopped"
	PlaybackLoading PlaybackStatus = "loading"
	PlaybackPlaying PlaybackStatus = "playing"
	PlaybackPaused  PlaybackStatus = "paused"
)

// LocalTrackExtra encodes JSON metadata stored in Track.ExtraJSON for source_id "local".
type LocalTrackExtra struct {
	ScanStamp string `json:"scan_stamp,omitempty"`
	Path      string `json:"path"`
	Folder    string `json:"folder,omitempty"`
	Codec     string `json:"codec,omitempty"`
	Decodable bool   `json:"decodable"`
}

// TrackAudioPrefs holds user-owned per-track playback adjustments.
type TrackAudioPrefs struct {
	GainOffsetDB float64
	LoopStartMS  int64
	LoopEndMS    int64
}

// Normalize clamps per-track loudness gain and ensures loop endpoints remain non-negative and ordered.
func (p TrackAudioPrefs) Normalize() TrackAudioPrefs {
	out := p
	out.GainOffsetDB = clampFloat(out.GainOffsetDB, MinTrackGainDB, MaxTrackGainDB)
	if out.LoopStartMS < 0 {
		out.LoopStartMS = 0
	}
	if out.LoopEndMS < 0 {
		out.LoopEndMS = 0
	}
	if out.LoopEndMS > 0 && out.LoopEndMS <= out.LoopStartMS {
		out.LoopEndMS = 0
	}
	return out
}

// PlaybackSession stores restorable queue ordering, playhead position, volume, and modes across launches.
type PlaybackSession struct {
	SchemaVersion int        `json:"schema_version"`
	QueueKeys     []TrackKey `json:"queue_keys,omitempty"`
	CurrentIndex  int        `json:"current_index"`
	PositionMS    int64      `json:"position_ms"`
	Volume        float64    `json:"volume"`
	Muted         bool       `json:"muted"`
	RepeatMode    RepeatMode `json:"repeat_mode"`
	Shuffle       bool       `json:"shuffle"`
}

// DefaultPlaybackSession returns the initial quiet-ready playback session state.
func DefaultPlaybackSession() PlaybackSession {
	return PlaybackSession{
		SchemaVersion: SessionSchemaVersion,
		CurrentIndex:  -1,
		Volume:        0.85,
		RepeatMode:    RepeatOff,
	}
}

// Normalize enforces valid volume, index, and repeat ranges on a decoded PlaybackSession.
func (s PlaybackSession) Normalize() PlaybackSession {
	out := s
	out.SchemaVersion = SessionSchemaVersion
	out.QueueKeys = slices.Clone(s.QueueKeys)
	if len(out.QueueKeys) == 0 {
		out.CurrentIndex = -1
		out.PositionMS = 0
	} else {
		if out.CurrentIndex < 0 {
			out.CurrentIndex = 0
			out.PositionMS = 0
		} else if out.CurrentIndex >= len(out.QueueKeys) {
			out.CurrentIndex = len(out.QueueKeys) - 1
			out.PositionMS = 0
		}
		if out.PositionMS < 0 {
			out.PositionMS = 0
		}
	}
	if out.Volume < 0 || out.Volume > 1 {
		out.Volume = clampFloat(out.Volume, 0, 1)
	}
	if !out.RepeatMode.Valid() {
		out.RepeatMode = RepeatOff
	}
	return out
}

// PlaybackSnapshot is the immutable playback state exposed to internal/ui for each frame.
type PlaybackSnapshot struct {
	LoadError    string
	LoadErrorID  uint64 // Identifies one failed load, including retries with the same message.
	SleepMode    SleepMode
	SleepUntilMS int64
	SleepFade    bool
	UndoClearID  uint64

	Status           PlaybackStatus
	Current          *Track
	NextTrack        *Track // what auto-advance would select next, nil when the queue ends
	CanSkip          bool   // Manual next can advance to another queue slot, ignoring repeat-one.
	Queue            []Track
	QueueIndex       int
	PositionMS       int64
	DurationMS       int64
	BufferedRatio    float64
	Volume           float64
	Muted            bool
	RepeatMode       RepeatMode
	Shuffle          bool
	Speed            float64
	PreservesPitch   bool
	CrossfadeEnabled bool
	CrossfadeSec     float64
	TrackGainDB      float64
	PluginGainDB     float64
	LoopStartMS      int64
	LoopEndMS        int64
	LoopASet         bool // A explicitly marked, so A at 0:00 is distinguishable from "unset"
	LoopActive       bool
	Energy           float32
	AACSupported     bool
}

// Clone detaches slice and pointer references for thread-safe frame sharing.
func (p PlaybackSnapshot) Clone() PlaybackSnapshot {
	out := p
	if p.Current != nil {
		cp := *p.Current
		out.Current = &cp
	}
	if p.NextTrack != nil {
		cp := *p.NextTrack
		out.NextTrack = &cp
	}
	out.Queue = slices.Clone(p.Queue)
	return out
}

// CacheStats reports current disk consumption for the online streamed audio LRU cache.
type CacheStats struct {
	Dir        string
	UsedBytes  int64
	MaxBytes   int64
	EntryCount int
}

// TemporaryStreamError preserves the retry classification across redaction
// without wrapping the original URL, headers or underlying transport error.
type TemporaryStreamError string

func (e TemporaryStreamError) Error() string { return string(e) }

// SleepMode is session-only and never persisted with the user's playhead.
type SleepMode string

const (
	SleepOff     SleepMode = ""
	SleepMinutes SleepMode = "minutes"
	SleepTrack   SleepMode = "track"
	SleepQueue   SleepMode = "queue"
)

// LockedCoverPrefix distinguishes user-owned artwork from replaceable cache entries.
const LockedCoverPrefix = "locked-"
