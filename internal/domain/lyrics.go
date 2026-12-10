package domain

import "slices"

// LyricFormat identifies how a parsed lyric document is timed.
type LyricFormat string

const (
	LyricFormatPlain    LyricFormat = "plain"
	LyricFormatLRC      LyricFormat = "lrc"
	LyricFormatEnhanced LyricFormat = "enhanced_lrc"
	LyricFormatWords    LyricFormat = "words"
)

// LyricWord stores one syllable or word timing span inside a LyricLine.
type LyricWord struct {
	StartMS int64  `json:"startMs"`
	EndMS   int64  `json:"endMs,omitempty"`
	Text    string `json:"text"`
}

// LyricLine represents a single normalized lyric line with optional translation and word timings.
type LyricLine struct {
	StartMS     int64       `json:"startMs"`
	EndMS       int64       `json:"endMs,omitempty"`
	Text        string      `json:"text"`
	Translation string      `json:"translation,omitempty"`
	Words       []LyricWord `json:"words,omitempty"`
}

// Clone detaches word timings.
func (l LyricLine) Clone() LyricLine {
	out := l
	out.Words = slices.Clone(l.Words)
	return out
}

// LyricDocument is the normalized parsed lyric payload cached in SQLite and projected to UI views.
type LyricDocument struct {
	TrackKey         TrackKey    `json:"trackKey,omitempty"`
	SourceID         string      `json:"sourceId"`
	SourceName       string      `json:"sourceName,omitempty"`
	Title            string      `json:"title,omitempty"`
	Artist           string      `json:"artist,omitempty"`
	Format           LyricFormat `json:"format"`
	Lines            []LyricLine `json:"lines"`
	SelectedManually bool        `json:"selectedManually,omitempty"`
}

// Clone returns a deep copy safe for cross-goroutine sharing.
func (d *LyricDocument) Clone() *LyricDocument {
	if d == nil {
		return nil
	}
	cp := *d
	if len(d.Lines) > 0 {
		cp.Lines = make([]LyricLine, len(d.Lines))
		for i, line := range d.Lines {
			cp.Lines[i] = line.Clone()
		}
	}
	return &cp
}

// ActiveLineIndex returns the index of the latest timed lyric line at posMS, or -1 if none has started.
func (d *LyricDocument) ActiveLineIndex(posMS int64) int {
	if d == nil || len(d.Lines) == 0 {
		return -1
	}
	if d.Format == LyricFormatPlain {
		return 0
	}
	idx := -1
	for i, line := range d.Lines {
		if line.StartMS <= posMS {
			idx = i
		} else {
			break
		}
	}
	return idx
}

// LyricSearchResult describes one selectable lyric candidate returned by searchLyrics(query).
type LyricSearchResult struct {
	ID             string      `json:"id"`
	SourceID       string      `json:"sourceId"`
	Title          string      `json:"title"`
	Artist         string      `json:"artist,omitempty"`
	DurationMS     int64       `json:"durationMs,omitempty"`
	Format         LyricFormat `json:"format,omitempty"`
	RawLRC         string      `json:"lrc,omitempty"`
	TranslationLRC string      `json:"tlyric,omitempty"`
	Lines          []LyricLine `json:"lines,omitempty"`
}
