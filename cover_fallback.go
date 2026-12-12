package main

import (
	"bytes"
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

const (
	localCoverLookupTimeout = 15 * time.Second
	localCoverSaveTimeout   = 3 * time.Second
	localCoverMaxDurationMS = 8_000
	// maxMissingCoverResolve bounds automatic startup artwork lookups so a
	// library with many art-less local files does not flood plugin searches.
	// Failed lookups are remembered, so later refreshes continue with the rest.
	maxMissingCoverResolve = 32
)

// ensureLocalCover starts a background plugin lookup when a local track has neither
// embedded nor folder artwork. Must be called on the UI main thread: the in-flight and
// negative-result maps are owned by it, and every result is committed through win.Update.
func (h *audioHost) ensureLocalCover(track domain.Track) {
	if h == nil || h.closed || h.st == nil || h.engine == nil {
		return
	}
	if track.SourceID != source.LocalSourceID || track.Key == "" || track.CoverRef != "" {
		return
	}
	if h.coverProviders == nil || h.remoteCoverFetcher == nil {
		return
	}
	if h.coverResolveInFlight[track.Key] || h.coverResolveMisses[track.Key] {
		return
	}
	providers := h.coverProviders()
	if len(providers) == 0 {
		return
	}
	h.coverResolveInFlight[track.Key] = true
	go func() {
		if h.coverResolveSem != nil {
			h.coverResolveSem <- struct{}{}
			defer func() { <-h.coverResolveSem }()
		}
		h.resolveLocalCover(track, providers)
	}()
}

// RequestMissingLocalCovers starts fallback artwork lookups for a bounded
// batch of in-library local tracks that have no embedded or folder cover. It
// must be called on the UI main thread. Repeat calls are cheap: in-flight and
// negative results are remembered until plugins are reloaded.
func (h *audioHost) RequestMissingLocalCovers(tracks []domain.Track, limit int) {
	if h == nil || h.closed || limit <= 0 {
		return
	}
	started := 0
	for _, tr := range tracks {
		if started >= limit {
			return
		}
		if tr.SourceID != source.LocalSourceID || tr.Key == "" || tr.CoverRef != "" {
			continue
		}
		if h.coverResolveInFlight[tr.Key] || h.coverResolveMisses[tr.Key] {
			continue
		}
		h.ensureLocalCover(tr)
		started++
	}
}

// clearCoverMisses allows retries after plugins are enabled, disabled, or reloaded.
func (h *audioHost) clearCoverMisses() {
	if h == nil {
		return
	}
	clear(h.coverResolveMisses)
}

// resolveLocalCover searches enabled plugins for an exact metadata match, downloads the
// matched cover through that plugin's NetGuard, persists it in the covers cache, and patches
// the live queue so the Now Playing artwork refreshes without waiting for the next track.
func (h *audioHost) resolveLocalCover(track domain.Track, providers []source.SearchProvider) {
	ctx, cancel := context.WithTimeout(context.Background(), localCoverLookupTimeout)
	defer cancel()

	coverName := ""
	for _, p := range providers {
		if p == nil || ctx.Err() != nil {
			continue
		}
		pluginID, coverURL := findProviderCover(ctx, track, p)
		if coverURL == "" {
			continue
		}
		raw, err := h.remoteCoverFetcher(ctx, pluginID, coverURL)
		if err != nil || !looksLikeCoverImage(raw) {
			continue
		}
		if name := source.PersistCoverBytes(h.currentPaths().CoversCacheDir, raw, ""); name != "" {
			coverName = name
			break
		}
	}

	if coverName != "" {
		saveCtx, saveCancel := context.WithTimeout(context.Background(), localCoverSaveTimeout)
		err := h.st.UpdateTrackCoverRef(saveCtx, track.Key, coverName)
		saveCancel()
		if err != nil {
			coverName = ""
		}
	}

	h.win.Update(func() {
		if h.closed {
			return
		}
		delete(h.coverResolveInFlight, track.Key)
		if coverName == "" {
			if h.coverResolveMisses == nil {
				h.coverResolveMisses = map[domain.TrackKey]bool{}
			}
			h.coverResolveMisses[track.Key] = true
			return
		}
		// Patch the queue even when the user has already skipped away: the persisted
		// ref covers restarts, and the queue copy needs it if the track is replayed.
		h.engine.UpdateTrackCover(track.Key, coverName)
		// The library row reads an immutable snapshot; update it and decode the
		// freshly cached cover so the artwork appears without a full reload.
		h.ctrl.PatchLibraryTrackCover(track.Key, coverName)
		h.prefetchCoverRefs([]string{coverName})
	})
}

// findProviderCover searches one plugin and returns its ID plus the best exact-match cover URL.
func findProviderCover(ctx context.Context, track domain.Track, p source.SearchProvider) (string, string) {
	query := strings.TrimSpace(track.Title)
	artist := strings.TrimSpace(track.Artist)
	if artist != "" && artist != "未知艺人" {
		query = strings.TrimSpace(query + " " + artist)
	}
	if query == "" {
		return "", ""
	}
	page, err := p.Search(ctx, query, domain.CatalogTrack, 1)
	if err != nil {
		return "", ""
	}
	best := domain.Track{}
	bestScore := 0
	for _, cand := range page.Tracks {
		score, ok := coverMatchScore(track, cand)
		if !ok || score <= bestScore {
			continue
		}
		best, bestScore = cand, score
	}
	if bestScore == 0 || strings.TrimSpace(best.CoverRef) == "" {
		return "", ""
	}
	return p.ID(), best.CoverRef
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
