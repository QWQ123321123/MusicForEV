package domain

import (
	"slices"
	"sort"
)

// StreamQuality identifies the preferred bitrate tier for online playback and downloads.
type StreamQuality string

const (
	StreamQualityStandard StreamQuality = "standard"
	StreamQualityHigh     StreamQuality = "high"
	StreamQualityLossless StreamQuality = "lossless"
)

// DefaultStreamQuality matches the long-standing plugin runtime fallback.
const DefaultStreamQuality = StreamQualityHigh

// Valid reports whether q is a supported online quality tier.
func (q StreamQuality) Valid() bool {
	switch q {
	case StreamQualityStandard, StreamQualityHigh, StreamQualityLossless:
		return true
	default:
		return false
	}
}

// DownloadStatus tracks one offline download job through its lifecycle.
type DownloadStatus string

const (
	DownloadQueued      DownloadStatus = "queued"
	DownloadDownloading DownloadStatus = "downloading"
	DownloadCompleted   DownloadStatus = "completed"
	DownloadFailed      DownloadStatus = "failed"
)

// Valid reports whether s is a recognized download status.
func (s DownloadStatus) Valid() bool {
	switch s {
	case DownloadQueued, DownloadDownloading, DownloadCompleted, DownloadFailed:
		return true
	default:
		return false
	}
}

// DownloadRecord is the persisted state of one downloaded or in-flight track.
type DownloadRecord struct {
	TrackKey      TrackKey
	SourceID      string
	ItemID        string
	Title         string
	Artist        string
	Album         string
	DurationMS    int64
	Quality       StreamQuality
	ActualQuality string
	Format        string
	Bitrate       int
	FilePath      string
	FileSize      int64
	Downloaded    int64
	Total         int64
	Status        DownloadStatus
	Error         string
	CreatedAt     int64
	UpdatedAt     int64
}

// Clone returns a deep copy usable in immutable UI snapshots.
func (r DownloadRecord) Clone() DownloadRecord { return r }

// IsActive reports whether the record still consumes the download queue.
func (r DownloadRecord) IsActive() bool {
	return r.Status == DownloadQueued || r.Status == DownloadDownloading
}

// SortDownloadRecords orders active jobs first, then newest updates first.
func SortDownloadRecords(records []DownloadRecord) {
	sort.SliceStable(records, func(i, j int) bool {
		ai, aj := records[i].IsActive(), records[j].IsActive()
		if ai != aj {
			return ai
		}
		if records[i].UpdatedAt != records[j].UpdatedAt {
			return records[i].UpdatedAt > records[j].UpdatedAt
		}
		return records[i].TrackKey < records[j].TrackKey
	})
}

// CloneDownloadRecords returns a detached slice for snapshots and callbacks.
func CloneDownloadRecords(records []DownloadRecord) []DownloadRecord {
	return slices.Clone(records)
}
