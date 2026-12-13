package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"musicforev/internal/domain"
)

func TestSyncLocalTracksPreservesUserMetadata(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	t1 := domain.Track{
		Key:          "local:aaa",
		SourceID:     "local",
		ItemID:       "aaa",
		Title:        "Haruhikage",
		Artist:       "CRYCHIC",
		Album:        "Single",
		DurationMS:   245000,
		ReplayGainDB: -3.5,
		ExtraJSON:    `{"path":"D:\\music\\a.flac","decodable":true}`,
		Available:    true,
		UpdatedAt:    time.Unix(100, 0),
	}
	t2 := domain.Track{
		Key:       "local:bbb",
		SourceID:  "local",
		ItemID:    "bbb",
		Title:     "Mayoiuta",
		Artist:    "MyGO",
		Available: true,
		UpdatedAt: time.Unix(100, 0),
	}
	if err := s.SyncLocalTracks(ctx, []domain.Track{t1, t2}); err != nil {
		t.Fatalf("SyncLocalTracks initial: %v", err)
	}

	wantPrefs := domain.TrackAudioPrefs{GainOffsetDB: 2.5, LoopStartMS: 10000, LoopEndMS: 45000}
	if err := s.UpdateTrackAudioPrefs(ctx, t1.Key, wantPrefs); err != nil {
		t.Fatalf("UpdateTrackAudioPrefs: %v", err)
	}

	// Rescan where t1 is temporarily missing; t1 becomes unavailable while user prefs stay intact.
	if err := s.SyncLocalTracks(ctx, []domain.Track{t2}); err != nil {
		t.Fatalf("SyncLocalTracks missing t1: %v", err)
	}
	list, err := s.ListLibraryTracks(ctx)
	if err != nil || len(list) != 1 || list[0].Key != t2.Key {
		t.Fatalf("expected only t2 available, got %+v err=%v", list, err)
	}
	gotPrefs, err := s.GetTrackAudioPrefs(ctx, t1.Key)
	if err != nil || gotPrefs != wantPrefs {
		t.Fatalf("prefs lost when local file vanished: got=%+v want=%+v err=%v", gotPrefs, wantPrefs, err)
	}

	// Restoring t1 brings it back with preserved prefs.
	if err := s.SyncLocalTracks(ctx, []domain.Track{t1, t2}); err != nil {
		t.Fatalf("SyncLocalTracks restore t1: %v", err)
	}
	byKey, err := s.GetTracksByKeys(ctx, []domain.TrackKey{t1.Key, t2.Key, "local:missing"})
	if err != nil || len(byKey) != 2 || byKey[t1.Key].ReplayGainDB != -3.5 {
		t.Fatalf("GetTracksByKeys mismatch: got=%+v err=%v", byKey, err)
	}
}

func TestPlaybackSessionRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	want := domain.PlaybackSession{
		SchemaVersion: domain.SessionSchemaVersion,
		QueueKeys:     []domain.TrackKey{"local:1", "local:2"},
		CurrentIndex:  1,
		PositionMS:    63200,
		Volume:        0.62,
		Muted:         true,
		RepeatMode:    domain.RepeatAll,
		Shuffle:       true,
	}
	if err := s.SavePlaybackSession(ctx, want); err != nil {
		t.Fatalf("SavePlaybackSession: %v", err)
	}
	got, err := s.LoadPlaybackSession(ctx)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadPlaybackSession = (%+v, %v), want %+v", got, err, want)
	}
}

func TestRescanRetainsFallbackWithoutOverwritingReplacement(t *testing.T) {
	st := openMemoryStore(t)
	ctx := t.Context()
	tr := domain.Track{Key: "local:same-path", SourceID: "local", ItemID: "same-path", Title: "Original", Artist: "Artist", Available: true}
	scan := func(song domain.Track, want string) {
		t.Helper()
		if err := st.SyncLocalTracks(ctx, []domain.Track{song}); err != nil {
			t.Fatal(err)
		}
		tracks, err := st.ListLibraryTracks(ctx)
		if err != nil || len(tracks) != 1 || tracks[0].CoverRef != want {
			t.Fatalf("want %q, got %+v err=%v", want, tracks, err)
		}
	}
	scan(tr, "")
	if ok, err := st.FillLocalCover(ctx, tr, "fallback.jpg"); !ok || err != nil {
		t.Fatalf("fill: %v %v", ok, err)
	}
	scan(tr, "fallback.jpg")
	embedded := tr
	embedded.CoverRef = "embedded.png"
	scan(embedded, "embedded.png")
	if ok, err := st.FillLocalCover(ctx, tr, "late.jpg"); ok || err != nil {
		t.Fatalf("overwrite embedded: %v %v", ok, err)
	}
	different := tr
	different.Title = "Replacement"
	scan(different, "")
	if ok, err := st.FillLocalCover(ctx, tr, "late.jpg"); ok || err != nil {
		t.Fatalf("overwrite replacement: %v %v", ok, err)
	}
}
