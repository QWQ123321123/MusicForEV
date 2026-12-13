package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

const (
	localCoverLookupTimeout = 15 * time.Second
	localCoverSaveTimeout   = 3 * time.Second
	localCoverRetryDelay    = 5 * time.Minute
	localCoverMaxDurationMS = 8_000
	// maxMissingCoverResolve bounds automatic startup artwork lookups so a
	// library with many art-less local files does not flood plugin searches.
	// Failed lookups are remembered, so later refreshes continue with the rest.
	maxMissingCoverResolve = 32
)

// ensureLocalCover is called by the window thread. Only the bounded workers
// read files, query SQLite or invoke a provider.
func (h *audioHost) ensureLocalCover(track domain.Track) bool {
	if h == nil || h.closed || h.st == nil || h.engine == nil || track.SourceID != source.LocalSourceID || track.Key == "" || track.CoverRef != "" || !track.Available {
		return false
	}
	if h.coverResolveInFlight[track.Key] || time.Now().Before(h.coverResolveMisses[track.Key]) {
		return false
	}
	var providers []source.SearchProvider
	if h.coverProviders != nil && h.remoteCoverFetcher != nil {
		providers = h.coverProviders()
	}
	if h.coverResolveCtx == nil {
		h.coverResolveCtx, h.coverResolveCancel = context.WithCancel(context.Background())
	}
	parent, gen := h.coverResolveCtx, h.coverResolveGen
	h.coverResolveInFlight[track.Key] = true
	go func() {
		select {
		case h.coverResolveSem <- struct{}{}:
			defer func() { <-h.coverResolveSem }()
		case <-parent.Done():
			return
		}
		if parent.Err() != nil {
			return
		}
		name := h.resolveLocalCover(parent, track, providers)
		if parent.Err() != nil {
			return
		}
		h.win.Update(func() {
			if h.closed || gen != h.coverResolveGen {
				return
			}
			delete(h.coverResolveInFlight, track.Key)
			defer h.pumpMissingViewport()
			if name == "" {
				h.coverResolveMisses[track.Key] = time.Now().Add(localCoverRetryDelay)
				return
			}
			delete(h.coverResolveMisses, track.Key)
			h.engine.UpdateTrackCover(track.Key, name)
			h.ctrl.PatchLibraryTrackCover(track.Key, name)
			h.prefetchCoverRefs([]string{name})
		})
	}()
	return true
}

// RequestMissingLocalCovers bounds both the batch and queued work across refreshes.
func (h *audioHost) RequestMissingLocalCovers(tracks []domain.Track, limit int) {
	if h == nil || h.closed {
		return
	}
	limit = min(limit, maxMissingCoverResolve-len(h.coverResolveInFlight))
	for _, tr := range tracks {
		if limit <= 0 {
			return
		}
		if h.ensureLocalCover(tr) {
			limit--
		}
	}
}

// A rescan or change of plugins invalidates both misses and queued lookups.
func (h *audioHost) clearCoverMisses() {
	if h == nil {
		return
	}
	if h.coverResolveCancel != nil {
		h.coverResolveCancel()
	}
	h.coverResolveCtx, h.coverResolveCancel = nil, nil
	h.coverResolveGen++
	h.viewportMissing = nil
	clear(h.coverResolveMisses)
	clear(h.coverResolveInFlight)
}

func (h *audioHost) resolveLocalCover(parent context.Context, track domain.Track, providers []source.SearchProvider) string {
	ctx, cancel := context.WithTimeout(parent, localCoverLookupTimeout)
	defer cancel()
	dir := h.currentPaths().CoversCacheDir
	// A refresh may have read the track just before a previous lookup committed.
	existing, err := h.st.GetTracksByKeys(ctx, []domain.TrackKey{track.Key})
	current, ok := existing[track.Key]
	if err != nil || !ok || current.Title != track.Title || current.Artist != track.Artist || current.Album != track.Album || current.DurationMS != track.DurationMS {
		return ""
	}
	if current.CoverRef != "" {
		return current.CoverRef
	}
	name := h.downloadArtwork(ctx, dir, current)
	deadline, _ := ctx.Deadline()
	for i, p := range providers {
		if name != "" || ctx.Err() != nil {
			break
		}
		if p == nil {
			continue
		}
		// Do not let one slow source consume the budget for all remaining sources.
		attempt, stop := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(providers)-i))
		pid, ref := findProviderCover(attempt, track, p)
		if ref != "" && attempt.Err() == nil {
			name = h.cacheLocalArtwork(attempt, dir, pid, ref)
		}
		stop()
	}
	if name == "" || parent.Err() != nil {
		return ""
	}
	saveCtx, saveCancel := context.WithTimeout(parent, localCoverSaveTimeout)
	defer saveCancel()
	saved, err := h.st.FillLocalCover(saveCtx, track, name)
	if err != nil || !saved {
		return ""
	}
	return name
}

func (h *audioHost) downloadArtwork(ctx context.Context, dir string, track domain.Track) string {
	var extra domain.LocalTrackExtra
	if json.Unmarshal([]byte(track.ExtraJSON), &extra) != nil || extra.Path == "" {
		return ""
	}
	info, err := os.Stat(extra.Path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	pid, ref, err := h.st.DownloadCover(ctx, extra.Path, info.Size())
	if err != nil || pid == "" || !isRemoteCoverURL(ref) {
		return ""
	}
	attempt, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return h.cacheLocalArtwork(attempt, dir, pid, ref)
}

// Copy valid cached artwork to a content-addressed local name, even offline.
// An uncached URL must still go through the original plugin's guarded fetcher.
func (h *audioHost) cacheLocalArtwork(ctx context.Context, dir, pid, ref string) string {
	persist := func(data []byte) string {
		if ctx.Err() != nil || !looksLikeCoverImage(data) || len(data) > 4<<20 || !validCoverSize(data) {
			return ""
		}
		if _, err := mygoui.DecodeBitmapScaled(data, coverDecodeMaxSide); err != nil {
			return ""
		}
		return source.PersistCoverBytes(dir, data, "")
	}
	if path, err := store.ResolveWallpaperFile(dir, remoteCoverDiskFilename(pid, ref)); err == nil {
		if f, err := os.Open(path); err == nil {
			raw, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
			_ = f.Close()
			if err == nil {
				if name := persist(raw); name != "" {
					return name
				}
			}
		}
	}
	if ctx.Err() != nil || h.remoteCoverFetcher == nil {
		return ""
	}
	raw, err := h.remoteCoverFetcher(ctx, pid, ref)
	if err != nil {
		return ""
	}
	return persist(raw)
}

// findProviderCover searches one plugin and returns its ID plus the best exact-match cover URL.
func findProviderCover(ctx context.Context, track domain.Track, p source.SearchProvider) (string, string) {
	title := strings.TrimSpace(track.Title)
	if title == "" {
		return "", ""
	}
	artist := strings.TrimSpace(track.Artist)
	if artist != "" && artist != "未知艺人" {
		ref, err := searchCover(ctx, track, p, title+" "+artist)
		if err != nil {
			return "", ""
		}
		if ref != "" {
			return p.ID(), ref
		}
	}
	// Some providers do not accept combined queries. Only relax the query,
	// never the artist, title and duration checks on returned candidates.
	if ctx.Err() != nil {
		return "", ""
	}
	ref, _ := searchCover(ctx, track, p, title)
	if ref == "" {
		return "", ""
	}
	return p.ID(), ref
}

func searchCover(ctx context.Context, track domain.Track, p source.SearchProvider, query string) (string, error) {
	page, err := p.Search(ctx, query, domain.CatalogTrack, 1)
	if err != nil {
		return "", err
	}
	best, bestScore := "", 0
	for _, cand := range page.Tracks {
		if score, ok := coverMatchScore(track, cand); ok && score > bestScore {
			best, bestScore = strings.TrimSpace(cand.CoverRef), score
		}
	}
	return best, nil
}

// coverMatchScore accepts only candidates whose normalized titles are identical, then
// scores artist agreement and duration closeness so a same-name cover is not picked.
func coverMatchScore(local, cand domain.Track) (int, bool) {
	if strings.TrimSpace(cand.CoverRef) == "" {
		return 0, false
	}
	title := normalizeCoverText(local.Title)
	if title == "" || title != normalizeCoverText(cand.Title) {
		return 0, false
	}
	score := 10
	artist := normalizeCoverText(local.Artist)
	candArtist := normalizeCoverText(cand.Artist)
	if artist == "" || local.Artist == "未知艺人" {
		score++
	} else {
		switch {
		case artist == candArtist:
			score += 6
		case artistMatches(artist, candArtist):
			score += 3
		default:
			return 0, false
		}
	}
	if local.DurationMS > 0 && cand.DurationMS > 0 {
		diff := local.DurationMS - cand.DurationMS
		if diff < 0 {
			diff = -diff
		}
		if diff > localCoverMaxDurationMS {
			return 0, false
		}
		if diff <= 2_000 {
			score += 3
		} else {
			score++
		}
	}
	return score, true
}

// artistMatches tolerates "Aimer" vs "Aimer feat. …" while refusing very short fragments.
func artistMatches(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	short, long := a, b
	if utf8.RuneCountInString(short) > utf8.RuneCountInString(long) {
		short, long = long, short
	}
	if utf8.RuneCountInString(short) < 2 {
		return false
	}
	return strings.Contains(long, short)
}

// normalizeCoverText lowercases and drops spaces/punctuation so metadata variants compare equal.
func normalizeCoverText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// looksLikeCoverImage rejects HTML error pages and other non-image bodies before caching.
func looksLikeCoverImage(raw []byte) bool {
	if len(raw) < 12 {
		return false
	}
	switch {
	case bytes.HasPrefix(raw, []byte{0xFF, 0xD8, 0xFF}):
		return true
	case bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")):
		return true
	case bytes.HasPrefix(raw, []byte("GIF87a")), bytes.HasPrefix(raw, []byte("GIF89a")):
		return true
	case bytes.HasPrefix(raw, []byte("BM")):
		return true
	case bytes.HasPrefix(raw, []byte("RIFF")) && string(raw[8:12]) == "WEBP":
		return true
	}
	return false
}
