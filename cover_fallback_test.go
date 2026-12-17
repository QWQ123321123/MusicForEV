package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"musicforev/internal/domain"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

type fakeSearchProvider struct {
	id    string
	page  source.SearchPage
	query string
}

func (f *fakeSearchProvider) ID() string   { return f.id }
func (f *fakeSearchProvider) Name() string { return f.id }
func (f *fakeSearchProvider) Search(_ context.Context, query string, _ domain.CatalogKind, _ int) (source.SearchPage, error) {
	f.query = query
	return f.page, nil
}

func matchTrack(title, artist, cover string, durMS int64) domain.Track {
	return domain.Track{Title: title, Artist: artist, CoverRef: cover, DurationMS: durMS}
}

func TestCoverMatchRequiresExactTitleAndCompatibleArtistDuration(t *testing.T) {
	local := matchTrack("Last regrets", "Lia", "", 301_000)

	cases := []struct {
		name  string
		cand  domain.Track
		score int
		ok    bool
	}{
		{"exact match", matchTrack("Last regrets", "Lia", "https://cdn/a.jpg", 300_000), 19, true},
		{"punctuation and case variants", matchTrack("LAST REGRETS!", "LIA", "https://cdn/a.jpg", 300_000), 19, true},
		{"artist feat suffix", matchTrack("Last regrets", "Lia feat. Aimer", "https://cdn/a.jpg", 300_000), 16, true},
		{"title mismatch", matchTrack("Last Regrets (Live)", "Lia", "https://cdn/a.jpg", 300_000), 0, false},
		{"artist mismatch", matchTrack("Last regrets", "Aimer", "https://cdn/a.jpg", 300_000), 0, false},
		{"duration far off", matchTrack("Last regrets", "Lia", "https://cdn/a.jpg", 330_000), 0, false},
		{"missing cover", matchTrack("Last regrets", "Lia", "", 300_000), 0, false},
	}
	for _, tc := range cases {
		score, ok := coverMatchScore(local, tc.cand)
		if ok != tc.ok || score != tc.score {
			t.Errorf("%s: got score=%d ok=%v, want score=%d ok=%v", tc.name, score, ok, tc.score, tc.ok)
		}
	}
}

func TestCoverMatchAllowsUnknownLocalArtist(t *testing.T) {
	local := matchTrack("Snowfall", "未知艺人", "", 0)
	cand := matchTrack("Snowfall", "Some Artist", "https://cdn/a.jpg", 0)
	if _, ok := coverMatchScore(local, cand); !ok {
		t.Fatal("unknown local artist should still match on an exact title")
	}
}

func TestFindProviderCoverSearchesTitleAndArtistAndPicksBest(t *testing.T) {
	local := matchTrack("Last regrets", "Lia", "", 301_000)
	fake := &fakeSearchProvider{
		id: "plugA",
		page: source.SearchPage{Tracks: []domain.Track{
			matchTrack("Wrong Song", "Lia", "https://cdn/wrong.jpg", 300_000),
			matchTrack("Last regrets", "Lia", "https://cdn/far.jpg", 400_000),
			matchTrack("Last regrets", "Lia", "https://cdn/best.jpg", 300_000),
		}},
	}
	pluginID, coverURL := findProviderCover(context.Background(), local, fake)
	if pluginID != "plugA" || coverURL != "https://cdn/best.jpg" {
		t.Fatalf("unexpected match: plugin=%q cover=%q", pluginID, coverURL)
	}
	if fake.query != "Last regrets Lia" {
		t.Fatalf("expected title+artist query, got %q", fake.query)
	}
}

func TestLooksLikeCoverImageRejectsMarkup(t *testing.T) {
	if !looksLikeCoverImage([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0, 0, 0, 0, 0, 0, 0}) {
		t.Fatal("JPEG magic should be accepted")
	}
	if looksLikeCoverImage([]byte("<html><body>error</body></html>")) {
		t.Fatal("HTML must be rejected")
	}
	if looksLikeCoverImage([]byte("short")) {
		t.Fatal("short bodies must be rejected")
	}
}

type titleSearch struct {
	fakeSearchProvider
	calls int
}

func (p *titleSearch) Search(ctx context.Context, q string, k domain.CatalogKind, page int) (source.SearchPage, error) {
	p.calls++
	if q == "Night Rain" {
		return p.fakeSearchProvider.Search(ctx, q, k, page)
	}
	return source.SearchPage{}, nil
}

func TestLocalCoverSearchRetriesTitleAndChecksArtist(t *testing.T) {
	p := &titleSearch{fakeSearchProvider: fakeSearchProvider{id: "demo", page: source.SearchPage{Tracks: []domain.Track{
		matchTrack("Night Rain", "Wrong", "https://cdn/wrong", 205000),
		matchTrack("Night Rain", "Aoi", "https://cdn/right", 205000),
	}}}}
	_, ref := findProviderCover(t.Context(), matchTrack("Night Rain", "Aoi", "", 205000), p)
	if ref != "https://cdn/right" || p.calls != 2 {
		t.Fatalf("ref=%q calls=%d", ref, p.calls)
	}
}

func TestLocalCoverFromCompletedDownloadOffline(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "track.ogg")
	if err := os.WriteFile(file, []byte("music"), 0600); err != nil {
		t.Fatal(err)
	}
	extra, _ := json.Marshal(domain.LocalTrackExtra{Path: file})
	local := domain.Track{Key: "local:copy", ItemID: "copy", SourceID: "local", Available: true, Title: "Rain", ExtraJSON: string(extra)}
	original := domain.Track{Key: "demo:original", SourceID: "demo", ItemID: "original", Title: "Rain", CoverRef: "https://cdn.example/cover.png", Available: true}
	if err := db.SyncLocalTracksWithCovers(ctx, []domain.Track{local}, dir); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertCachedTracks(ctx, []domain.Track{original}); err != nil {
		t.Fatal(err)
	}
	rec := domain.DownloadRecord{TrackKey: original.Key, SourceID: original.SourceID, FilePath: file, FileSize: 5, Status: domain.DownloadCompleted}
	if err := db.UpsertDownload(ctx, rec); err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, remoteCoverDiskFilename(original.SourceID, original.CoverRef))
	if err := os.WriteFile(path, raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	h := &audioHost{st: db, paths: store.Paths{CoversCacheDir: dir}}
	if _, ref, err := db.DownloadCover(ctx, file, 99); err != nil || ref != "" {
		t.Fatalf("wrong size matched: %q %v", ref, err)
	}
	name := h.resolveLocalCover(ctx, local, nil)
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || name == filepath.Base(path) || !bytes.Equal(got, raw.Bytes()) {
		t.Fatalf("offline cover=%q err=%v", name, err)
	}
	if err := db.SyncLocalTracksWithCovers(ctx, []domain.Track{local}, dir); err != nil {
		t.Fatal(err)
	}
	if next := h.resolveLocalCover(ctx, local, nil); next != name {
		t.Fatalf("late refresh got %q want %q", next, name)
	}
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	if err := db.SyncLocalTracksWithCovers(ctx, []domain.Track{local}, dir); err != nil {
		t.Fatal(err)
	}
	tracks, err := db.ListLibraryTracks(ctx)
	if err != nil || len(tracks) != 1 || tracks[0].CoverRef != "" {
		t.Fatalf("rescan did not clear missing file: %+v %v", tracks, err)
	}
	if next := h.resolveLocalCover(ctx, tracks[0], nil); next != name {
		t.Fatalf("recovered %q want %q", next, name)
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

func TestLocalCoverRescanCancelsStaleJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := &audioHost{coverResolveCtx: ctx, coverResolveCancel: cancel, coverResolveGen: 7, coverResolveMisses: map[domain.TrackKey]time.Time{"local:a": time.Now().Add(time.Hour)}, coverResolveInFlight: map[domain.TrackKey]bool{"local:b": true}}
	h.clearCoverMisses()
	if ctx.Err() == nil || h.coverResolveGen == 7 || len(h.coverResolveMisses)+len(h.coverResolveInFlight) != 0 {
		t.Fatal("stale cover work was not invalidated")
	}
}

func TestViewportWaitsForCoverCapacityAndDropsOldPage(t *testing.T) {
	h := &audioHost{coverResolveInFlight: map[domain.TrackKey]bool{}, coverInFlight: map[string]bool{}}
	for i := 0; i < maxMissingCoverResolve; i++ {
		h.coverResolveInFlight[domain.TrackKey(coverRefForTest(i))] = true
	}
	for i := 0; i < 12; i++ {
		h.coverInFlight[coverRefForTest(i)] = true
	}
	h.viewportMissing = []domain.Track{{Key: "local:missing", SourceID: "local", Available: true}}
	h.viewportQueue = []domain.Track{{Key: "local:art", CoverRef: "visible.png"}}
	h.pumpViewport()
	h.pumpMissingViewport()
	if len(h.viewportQueue) != 1 || len(h.viewportMissing) != 1 {
		t.Fatal("dropped visible rows while startup jobs occupied all slots")
	}
	gen := h.viewportGen
	h.resetViewport()
	if h.viewportGen == gen || len(h.viewportQueue) != 0 || len(h.viewportMissing) != 0 {
		t.Fatal("stale artwork requests survived navigation")
	}
}

func TestBackgroundViewportPausesAndResumesLatestBatch(t *testing.T) {
	h := newCoverCacheForTest()
	h.setCoverCacheHidden(true)
	// A delayed viewport can arrive after hiding. Empty refs and absent
	// storage make consuming these test rows independent of disk/network.
	for _, key := range []domain.TrackKey{"local:old", "local:new"} {
		h.resetViewport()
		h.viewportQueue = []domain.Track{{Key: key}}
		h.viewportMissing = h.viewportQueue
		h.pumpViewport()
		h.pumpMissingViewport()
		if len(h.viewportQueue) != 1 || len(h.viewportMissing) != 1 || h.viewportQueue[0].Key != key {
			t.Fatal("hidden host consumed artwork work")
		}
	}
	h.setCoverCacheHidden(false)
	if len(h.viewportQueue) != 0 || len(h.viewportMissing) != 0 {
		t.Fatal("restore did not resume pending artwork")
	}
}
