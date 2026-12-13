package lyrics

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

type stubLyricsProvider struct {
	id      string
	payload *source.LyricPayload
	calls   int
}

func (p *stubLyricsProvider) ID() string   { return p.id }
func (p *stubLyricsProvider) Name() string { return p.id }
func (p *stubLyricsProvider) ResolveLyrics(context.Context, domain.Track) (*source.LyricPayload, error) {
	p.calls++
	return p.payload, nil
}
func (p *stubLyricsProvider) SearchLyrics(context.Context, string) ([]domain.LyricSearchResult, error) {
	return nil, nil
}

type memLyricsCache struct {
	items map[domain.TrackKey]domain.LyricDocument
}

func (m *memLyricsCache) GetCachedLyrics(_ context.Context, key domain.TrackKey) (*domain.LyricDocument, bool, error) {
	doc, ok := m.items[key]
	if !ok {
		return nil, false, nil
	}
	return doc.Clone(), true, nil
}
func (m *memLyricsCache) SaveCachedLyrics(_ context.Context, doc domain.LyricDocument) error {
	m.items[doc.TrackKey] = *doc.Clone()
	return nil
}
func (m *memLyricsCache) DeleteCachedLyrics(_ context.Context, key domain.TrackKey) error {
	delete(m.items, key)
	return nil
}

func TestParseEnhancedLRCAndTranslations(t *testing.T) {
	doc := Parse(source.LyricPayload{
		SourceID: "mock",
		RawLRC: "[ti:Snow]\n[offset:100]\n" +
			"[00:01.50]<00:01.50>White <00:02.10>album<00:02.80>\n" +
			"[00:05.00][00:15.00]Silent night\n",
		TranslationLRC: "[00:01.60]白色相簿\n[00:05.10]静谧之夜\n",
	}, "mock:1")
	if doc == nil || doc.Format != domain.LyricFormatEnhanced {
		t.Fatalf("expected enhanced LRC doc, got %+v", doc)
	}
	if len(doc.Lines) != 3 {
		t.Fatalf("expected 3 expanded lines, got %d (%+v)", len(doc.Lines), doc.Lines)
	}
	first := doc.Lines[0]
	if first.StartMS != 1400 || first.Text != "White album" || first.Translation != "白色相簿" {
		t.Fatalf("unexpected first line: %+v", first)
	}
	if len(first.Words) != 2 || first.Words[0].StartMS != 1400 || first.Words[0].EndMS != 2000 || first.Words[1].EndMS != 2700 {
		t.Fatalf("unexpected word timings: %+v", first.Words)
	}
	if doc.ActiveLineIndex(6000) != 1 {
		t.Fatalf("ActiveLineIndex(6000) = %d, want 1", doc.ActiveLineIndex(6000))
	}
}

func TestCoordinatorSiblingLRCAndPriorityFallback(t *testing.T) {
	dir := t.TempDir()
	audioPath := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(audioPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "song.lrc"), []byte("[00:02.00]Local lyric"), 0o644); err != nil {
		t.Fatal(err)
	}
	extra, _ := json.Marshal(domain.LocalTrackExtra{Path: audioPath, Decodable: true})
	localTrack := domain.Track{Key: "local:song", SourceID: "local", ItemID: "song", Title: "song", ExtraJSON: string(extra)}

	pA := &stubLyricsProvider{id: "src-a", payload: nil}
	pB := &stubLyricsProvider{id: "src-b", payload: &source.LyricPayload{RawLRC: "[00:03.00]From B"}}
	pC := &stubLyricsProvider{id: "src-c", payload: &source.LyricPayload{RawLRC: "[00:04.00]From C"}}
	cache := &memLyricsCache{items: map[domain.TrackKey]domain.LyricDocument{}}
	coord := NewCoordinator(
		func() []source.LyricsProvider { return []source.LyricsProvider{pA, pB, pC} },
		func() []string { return []string{"src-c", "src-b"} },
		cache,
	)

	// Sibling .lrc wins for local track without invoking remote plugins.
	doc, err := coord.Resolve(context.Background(), localTrack, false)
	if err != nil || doc == nil || doc.SourceID != "local" || doc.Lines[0].Text != "Local lyric" {
		t.Fatalf("expected sibling lrc, got (%+v, %v)", doc, err)
	}
	if pA.calls != 0 || pB.calls != 0 || pC.calls != 0 {
		t.Fatalf("remote providers should not run when sibling lrc exists")
	}

	// Online track tries same-source (src-a, empty) first, then priority order (src-c before src-b), then caches.
	onlineTrack := domain.Track{Key: "src-a:9", SourceID: "src-a", ItemID: "9", Title: "Moon"}
	doc2, err := coord.Resolve(context.Background(), onlineTrack, false)
	if err != nil || doc2 == nil || doc2.SourceID != "src-c" || doc2.Lines[0].Text != "From C" {
		t.Fatalf("expected fallback to src-c, got (%+v, %v)", doc2, err)
	}
	if pA.calls != 1 || pC.calls != 1 || pB.calls != 0 {
		t.Fatalf("unexpected call counts: a=%d b=%d c=%d", pA.calls, pB.calls, pC.calls)
	}
	// Second read hits SQLite cache directly.
	if _, err := coord.Resolve(context.Background(), onlineTrack, false); err != nil {
		t.Fatal(err)
	}
	if pC.calls != 1 {
		t.Fatalf("expected cached read without extra provider call, c=%d", pC.calls)
	}
}

func TestParseAndCoordinatorRejectPoisonedObjectLyrics(t *testing.T) {
	if doc := Parse(source.LyricPayload{RawLRC: "[object Object]"}, "bilibili:1"); doc != nil {
		t.Fatalf("expected [object Object] raw lyrics rejected, got %+v", doc)
	}
	if doc := Parse(source.LyricPayload{Lines: []domain.LyricLine{{Text: "[object Object]"}}}, "bilibili:1"); doc != nil {
		t.Fatalf("expected [object Object] structured lines rejected, got %+v", doc)
	}

	// Coordinator must self-heal a poisoned cached "[object Object]" entry and fall back to a valid provider.
	cache := &memLyricsCache{items: map[domain.TrackKey]domain.LyricDocument{
		"bilibili:1": {
			TrackKey: "bilibili:1",
			SourceID: "subsonic",
			Format:   domain.LyricFormatPlain,
			Lines:    []domain.LyricLine{{Text: "[object Object]"}},
		},
	}}
	pBad := &stubLyricsProvider{id: "subsonic", payload: &source.LyricPayload{RawLRC: "[object Object]"}}
	pGood := &stubLyricsProvider{id: "netease", payload: &source.LyricPayload{RawLRC: "[00:05.00]Call your name"}}
	coord := NewCoordinator(
		func() []source.LyricsProvider { return []source.LyricsProvider{pBad, pGood} },
		func() []string { return []string{"subsonic", "netease"} },
		cache,
	)
	doc, err := coord.Resolve(context.Background(), domain.Track{Key: "bilibili:1", SourceID: "bilibili", ItemID: "1", Title: "Call your name"}, false)
	if err != nil || doc == nil || doc.SourceID != "netease" || len(doc.Lines) != 1 || doc.Lines[0].Text != "Call your name" {
		t.Fatalf("expected self-healed fallback to netease lyrics, got (%+v, %v)", doc, err)
	}
}

func TestParseJSONCredits(t *testing.T) {
	const raw = `{"t":-1,"c":[{"tx":"作曲: "},{"tx":"Falcom Sound Team J.D.K.","id":42}]}`
	const credit = "作曲: Falcom Sound Team J.D.K."
	doc := Parse(source.LyricPayload{RawLRC: "\uFEFF" + raw + "\r\n"}, "mock:1")
	if doc == nil || doc.Format != domain.LyricFormatPlain || len(doc.Lines) != 1 || doc.Lines[0].Text != credit {
		t.Fatalf("unexpected credit: %+v", doc)
	}
	doc = Parse(source.LyricPayload{RawLRC: raw + "\n[00:02.00]正文\n[00:05.00]" + raw, TranslationLRC: "[00:02.00]" + raw}, "mock:1")
	if doc == nil || len(doc.Lines) != 2 || doc.Lines[0].Text != "正文" || doc.Lines[0].Translation != credit || doc.Lines[1].Text != credit || doc.Lines[1].StartMS != 5000 {
		t.Fatalf("unexpected timed lyrics: %+v", doc)
	}
	line := domain.LyricLine{StartMS: 500, Text: raw, Words: []domain.LyricWord{{Text: raw}}}
	doc = Parse(source.LyricPayload{Lines: []domain.LyricLine{line}}, "mock:1")
	if doc == nil || doc.Format != domain.LyricFormatLRC || len(doc.Lines) != 1 || doc.Lines[0].Text != credit || len(doc.Lines[0].Words) != 0 || doc.Lines[0].StartMS != 500 {
		t.Fatalf("structured credit still has raw karaoke spans: %+v", doc)
	}
	for _, text := range []string{`{副歌}`, `{"title":"hello"}`, `{"c":[{"tx":"not a credit"}]}`, `{"t":0,"c":[{"text":"other"}]}`, `{"t":0,broken}`} {
		doc := Parse(source.LyricPayload{RawLRC: text}, "mock:1")
		if doc == nil || len(doc.Lines) != 1 || doc.Lines[0].Text != text {
			t.Fatalf("unrelated text %q was altered: %+v", text, doc)
		}
	}
}

func TestResolveLegacyJSONCreditsOffline(t *testing.T) {
	const raw = `{"c":[{"tx":"编曲："},{"tx":"A & B"}],"t":0}`
	cache := &memLyricsCache{items: map[domain.TrackKey]domain.LyricDocument{
		"mock:1": {TrackKey: "mock:1", SourceID: "mock", Format: domain.LyricFormatPlain, SelectedManually: true,
			Lines: []domain.LyricLine{{Text: raw}, {Text: "正文", Translation: raw}}},
	}}
	coord := NewCoordinator(nil, nil, cache)
	doc, err := coord.Resolve(context.Background(), domain.Track{Key: "mock:1"}, false)
	if err != nil || doc == nil || !doc.SelectedManually || len(doc.Lines) != 2 || doc.Lines[0].Text != "编曲：A & B" || doc.Lines[1].Translation != "编曲：A & B" || doc.Lines[1].Text != "正文" {
		t.Fatalf("unexpected cached credit: %+v err=%v", doc, err)
	}
}
