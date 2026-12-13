package lyrics

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

const maxLocalLRCBytes = 1024 * 1024

// CacheStore persists resolved normalized lyric documents keyed by TrackKey.
type CacheStore interface {
	GetCachedLyrics(ctx context.Context, key domain.TrackKey) (*domain.LyricDocument, bool, error)
	SaveCachedLyrics(ctx context.Context, doc domain.LyricDocument) error
	DeleteCachedLyrics(ctx context.Context, key domain.TrackKey) error
}

// Coordinator resolves lyrics in deterministic order: SQLite cache (unless refreshed),
// local sibling .lrc for local tracks, same-source plugin, then remaining enabled lyrics
// plugins following the user's configured LyricsSourcePriority list.
type Coordinator struct {
	providers func() []source.LyricsProvider
	priority  func() []string
	cache     CacheStore
}

// NewCoordinator wires provider lookup, priority slice lookup, and an optional persistent cache.
func NewCoordinator(providers func() []source.LyricsProvider, priority func() []string, cache CacheStore) *Coordinator {
	return &Coordinator{
		providers: providers,
		priority:  priority,
		cache:     cache,
	}
}

// Resolve fetches lyrics for track, caching the first non-empty match.
func (c *Coordinator) Resolve(ctx context.Context, track domain.Track, forceRefresh bool) (*domain.LyricDocument, error) {
	if track.Key == "" {
		return nil, nil
	}
	if !forceRefresh && c.cache != nil {
		if cached, ok, err := c.cache.GetCachedLyrics(ctx, track.Key); err == nil && ok && cached != nil {
			if isValidLyricDoc(cached) {
				normalizeCredits(cached.Lines)
				return cached, nil
			}
			// Self-heal poisoned cache entries (e.g. legacy "[object Object]" plain text).
			_ = c.cache.DeleteCachedLyrics(ctx, track.Key)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if track.SourceID == source.LocalSourceID {
		if doc := loadLocalSiblingLRC(track); doc != nil {
			if c.cache != nil {
				_ = c.cache.SaveCachedLyrics(ctx, *doc)
			}
			return doc, nil
		}
	}

	ordered := c.orderedProviders(track.SourceID)
	for _, p := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		payload, err := p.ResolveLyrics(ctx, track)
		if err != nil || payload == nil {
			continue
		}
		if payload.SourceID == "" {
			payload.SourceID = p.ID()
		}
		if payload.SourceName == "" {
			payload.SourceName = p.Name()
		}
		doc := Parse(*payload, track.Key)
		if doc == nil || len(doc.Lines) == 0 {
			continue
		}
		if c.cache != nil {
			_ = c.cache.SaveCachedLyrics(ctx, *doc)
		}
		return doc, nil
	}
	return nil, nil
}

// Search aggregates lyric search results from enabled providers in configured priority order.
func (c *Coordinator) Search(ctx context.Context, query string) ([]domain.LyricSearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	var results []domain.LyricSearchResult
	for _, p := range c.orderedProviders("") {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		items, err := p.SearchLyrics(ctx, q)
		if err != nil {
			continue
		}
		for _, it := range items {
			if it.SourceID == "" {
				it.SourceID = p.ID()
			}
			results = append(results, it)
		}
	}
	return results, nil
}

// SelectManual normalizes a user-chosen lyric result and persists it with SelectedManually=true.
func (c *Coordinator) SelectManual(ctx context.Context, trackKey domain.TrackKey, choice domain.LyricSearchResult) (*domain.LyricDocument, error) {
	doc := Parse(source.LyricPayload{
		SourceID:       choice.SourceID,
		Title:          choice.Title,
		Artist:         choice.Artist,
		Format:         choice.Format,
		RawLRC:         choice.RawLRC,
		TranslationLRC: choice.TranslationLRC,
		Lines:          choice.Lines,
	}, trackKey)
	if doc == nil {
		return nil, nil
	}
	doc.SelectedManually = true
	if c.cache != nil {
		if err := c.cache.SaveCachedLyrics(ctx, *doc); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

func (c *Coordinator) orderedProviders(sameSourceID string) []source.LyricsProvider {
	if c.providers == nil {
		return nil
	}
	all := c.providers()
	if len(all) == 0 {
		return nil
	}
	byID := make(map[string]source.LyricsProvider, len(all))
	for _, p := range all {
		if p != nil && p.ID() != "" {
			byID[p.ID()] = p
		}
	}
	out := make([]source.LyricsProvider, 0, len(byID))
	added := make(map[string]bool, len(byID))
	appendID := func(id string) {
		if id == "" || added[id] {
			return
		}
		if p, ok := byID[id]; ok {
			out = append(out, p)
			added[id] = true
		}
	}
	appendID(sameSourceID)
	if c.priority != nil {
		for _, id := range c.priority() {
			appendID(id)
		}
	}
	rest := make([]string, 0, len(byID)-len(added))
	for id := range byID {
		if !added[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	for _, id := range rest {
		appendID(id)
	}
	return out
}

func loadLocalSiblingLRC(track domain.Track) *domain.LyricDocument {
	var extra domain.LocalTrackExtra
	if err := json.Unmarshal([]byte(track.ExtraJSON), &extra); err != nil || strings.TrimSpace(extra.Path) == "" {
		return nil
	}
	audioPath := filepath.Clean(extra.Path)
	ext := filepath.Ext(audioPath)
	stem := strings.TrimSuffix(audioPath, ext)
	raw, ok := readBoundedTextFile(stem + ".lrc")
	if ok {
		trans, ok := readBoundedTextFile(stem + ".zh.lrc")
		if !ok {
			trans, _ = readBoundedTextFile(stem + ".tr.lrc")
		}
		return Parse(source.LyricPayload{
			SourceID:       source.LocalSourceID,
			SourceName:     "本地 .lrc",
			Title:          track.Title,
			Artist:         track.Artist,
			RawLRC:         raw,
			TranslationLRC: trans,
		}, track.Key)
	}
	embedded := source.ExtractEmbeddedLyrics(audioPath)
	if embedded == "" {
		return nil
	}
	return Parse(source.LyricPayload{
		SourceID:   source.LocalSourceID,
		SourceName: "内嵌歌词",
		Title:      track.Title,
		Artist:     track.Artist,
		RawLRC:     embedded,
	}, track.Key)
}

func readBoundedTextFile(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxLocalLRCBytes {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(data), true
}
