package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"sync"
	"syscall"

	"musicforev/internal/domain"
)

// TemporaryStreamFailure excludes cancellation, permission and codec errors.
func TemporaryStreamFailure(err error) bool {
	var ne net.Error
	var temporary domain.TemporaryStreamError
	return errors.As(err, &temporary) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ETIMEDOUT) ||
		(errors.As(err, &ne) && (ne.Timeout() || ne.Temporary()))
}

// StreamHandle binds an open seekable audio stream to its owner-managed Closer and optional buffering metric.
type StreamHandle struct {
	Reader        io.ReadSeeker
	Closer        io.Closer
	BufferedRatio func() float64
	FormatHint    string
	ContentSize   int64
	Notice        string
}

// Close releases the underlying audio file or cache stream handle.
func (h *StreamHandle) Close() error {
	if h == nil || h.Closer == nil {
		return nil
	}
	return h.Closer.Close()
}

// StreamProvider resolves a domain.Track belonging to its ID into a playable seekable stream.
type StreamProvider interface {
	ID() string
	OpenStream(ctx context.Context, track domain.Track) (*StreamHandle, error)
}

// SearchPage holds paginated catalog hits returned by a SearchProvider.
type SearchPage struct {
	Tracks      []domain.Track
	Collections []domain.CatalogCollection
	HasMore     bool
}

// BrowseProvider supplies editorial feeds, recommendations, or charts for the Discover page.
type BrowseProvider interface {
	ID() string
	Name() string
	Browse(ctx context.Context, cursor, section string) (domain.BrowsePage, error)
}

// SearchProvider searches tracks, albums, playlists, or artists from a source.
type SearchProvider interface {
	ID() string
	Name() string
	Search(ctx context.Context, query string, kind domain.CatalogKind, page int) (SearchPage, error)
}

// CollectionProvider retrieves the full item listing of an online album, playlist, or artist shelf.
type CollectionProvider interface {
	ID() string
	GetCollection(ctx context.Context, kind domain.CatalogKind, id string, page int) (domain.CollectionPage, error)
}

// LyricPayload conveys raw LRC/enhanced-LRC text or pre-structured lyric lines returned by a LyricsProvider.
type LyricPayload struct {
	SourceID       string
	SourceName     string
	Title          string
	Artist         string
	Format         domain.LyricFormat
	RawLRC         string
	TranslationLRC string
	Lines          []domain.LyricLine
}

// LyricsProvider fetches track-matched or query-searched lyrics.
type LyricsProvider interface {
	ID() string
	Name() string
	ResolveLyrics(ctx context.Context, track domain.Track) (*LyricPayload, error)
	SearchLyrics(ctx context.Context, query string) ([]domain.LyricSearchResult, error)
}

// CodecSupported checks whether format/codec hints can be decoded by MusicForEV's built-in pure-Go decoders.
// When unsupported, it returns false alongside a short readable reason for candidate fallback reporting.
func CodecSupported(format, codec string, aacSupported bool) (bool, string) {
	f := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(format, ".")))
	c := strings.ToLower(strings.TrimSpace(codec))
	combined := f + " " + c

	switch {
	case strings.Contains(combined, "he-aac"),
		strings.Contains(combined, "heaac"),
		strings.Contains(combined, "aac+"),
		strings.Contains(combined, "eaacp"),
		strings.Contains(combined, "sbr"),
		strings.Contains(c, "mp4a.40.5"),
		strings.Contains(c, "mp4a.40.29"):
		return false, "HE-AAC"
	case strings.Contains(combined, "opus"), f == "webm":
		return false, "Opus"
	case strings.Contains(combined, "alac"):
		return false, "ALAC"
	case strings.Contains(combined, "ec-3"), strings.Contains(combined, "eac3"), strings.Contains(combined, "ac-3"), strings.Contains(combined, "ac3"):
		return false, "Dolby AC-3"
	case strings.Contains(combined, "dts"):
		return false, "DTS"
	case strings.Contains(combined, "wma"):
		return false, "WMA"
	case f == "ape" || c == "ape":
		return false, "APE"
	case f == "dsd" || f == "dsf" || f == "dff":
		return false, "DSD"
	}

	isAAC := f == "aac" || f == "adts" || strings.Contains(c, "aac") || strings.HasPrefix(c, "mp4a.40")
	if isAAC && !aacSupported {
		return false, "AAC（noaac 构建未启用）"
	}
	return true, ""
}

// Registry maps source identifiers to their registered StreamProvider implementations.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]StreamProvider
}

// NewRegistry returns an empty provider registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: map[string]StreamProvider{},
	}
}

// Register binds provider under its stable ID, replacing any prior registration with the same ID.
func (r *Registry) Register(provider StreamProvider) {
	if provider == nil || provider.ID() == "" {
		return
	}
	r.mu.Lock()
	r.providers[provider.ID()] = provider
	r.mu.Unlock()
}

// Unregister removes the provider registered under id if present.
func (r *Registry) Unregister(id string) {
	if id == "" {
		return
	}
	r.mu.Lock()
	delete(r.providers, id)
	r.mu.Unlock()
}

// Get returns the raw StreamProvider registered under id, if any.
func (r *Registry) Get(id string) StreamProvider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.providers[id]
}

// ReplaceNonLocal swaps out every registered provider other than LocalSourceID with the supplied set.
func (r *Registry) ReplaceNonLocal(next []StreamProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id := range r.providers {
		if id != LocalSourceID {
			delete(r.providers, id)
		}
	}
	for _, p := range next {
		if p != nil && p.ID() != "" && p.ID() != LocalSourceID {
			r.providers[p.ID()] = p
		}
	}
}

// IDs returns all registered provider identifiers in deterministic lexical order.
func (r *Registry) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.providers))
	for id := range r.providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// OpenStream locates the provider for track.SourceID and opens a playable stream.
func (r *Registry) OpenStream(ctx context.Context, track domain.Track) (*StreamHandle, error) {
	r.mu.RLock()
	provider := r.providers[track.SourceID]
	r.mu.RUnlock()
	if provider == nil {
		return nil, fmt.Errorf("未找到或未启用音源插件 %q", track.SourceID)
	}
	return provider.OpenStream(ctx, track)
}
