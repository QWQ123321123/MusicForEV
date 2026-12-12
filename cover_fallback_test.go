package main

import (
	"context"
	"testing"

	"musicforev/internal/domain"
	"musicforev/internal/source"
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
