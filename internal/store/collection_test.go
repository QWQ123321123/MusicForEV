package store

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"musicforev/internal/domain"
	"musicforev/internal/smartplaylist"
)

func openMemoryStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func makeTrack(sourceID, itemID, title, artist string, durMS int64) domain.Track {
	return domain.Track{
		Key:        domain.TrackKey(sourceID + ":" + itemID),
		SourceID:   sourceID,
		ItemID:     itemID,
		Title:      title,
		Artist:     artist,
		Album:      "Album " + itemID,
		DurationMS: durMS,
		Available:  true,
		UpdatedAt:  time.Unix(1_700_000_000, 0),
	}
}

func TestAuditionIsolationAndActionAutoCollect(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)

	online := makeTrack("demo", "s1", "Night Rain", "Aoi", 210_000)
	if err := st.UpsertCachedTracks(ctx, []domain.Track{online}); err != nil {
		t.Fatalf("UpsertCachedTracks: %v", err)
	}
	now := time.Unix(1_700_100_000, 0)
	if err := st.RecordPlayEvent(ctx, domain.PlayEvent{
		TrackKey:        online.Key,
		SourceID:        online.SourceID,
		StartedAt:       now,
		EndedAt:         now.Add(45 * time.Second),
		ListenedMS:      45_000,
		TrackDurationMS: online.DurationMS,
		Outcome:         domain.PlayOutcomeCompleted,
		ContextType:     "discover",
	}); err != nil {
		t.Fatalf("RecordPlayEvent: %v", err)
	}

	// Auditioned online track must NOT pollute personal library, yet must appear in listening stats.
	lib, err := st.FilterLibraryTracks(ctx, domain.LibraryFilter{})
	if err != nil {
		t.Fatalf("FilterLibraryTracks: %v", err)
	}
	if len(lib) != 0 {
		t.Fatalf("expected 0 in-library tracks after audition, got %d", len(lib))
	}
	report, err := st.QueryStatsReport(ctx, domain.StatsWindowAll, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("QueryStatsReport: %v", err)
	}
	if report.CompletedCount != 1 || report.TotalListenMS != 45_000 {
		t.Fatalf("expected audition in stats, got %+v", report)
	}

	// Liking enrolls the track into the user's personal library.
	if err := st.SetTrackLiked(ctx, online, true); err != nil {
		t.Fatalf("SetTrackLiked: %v", err)
	}
	if err := st.SetTrackRating(ctx, online, 5); err != nil {
		t.Fatalf("SetTrackRating: %v", err)
	}
	if err := st.SetTrackNote(ctx, online, "late night fav"); err != nil {
		t.Fatalf("SetTrackNote: %v", err)
	}
	lib, err = st.FilterLibraryTracks(ctx, domain.LibraryFilter{LikedOnly: true, MinRating: 4})
	if err != nil {
		t.Fatalf("FilterLibraryTracks liked: %v", err)
	}
	if len(lib) != 1 || lib[0].Key != online.Key {
		t.Fatalf("expected online track collected, got %+v", lib)
	}

	// Removing from library clears in_library without discarding play_events.
	if err := st.RemoveFromLibrary(ctx, online.Key); err != nil {
		t.Fatalf("RemoveFromLibrary: %v", err)
	}
	lib, _ = st.FilterLibraryTracks(ctx, domain.LibraryFilter{IncludeUnavailable: true})
	if len(lib) != 0 {
		t.Fatalf("expected empty library after removal, got %d", len(lib))
	}
	report, _ = st.QueryStatsReport(ctx, domain.StatsWindowAll, now.Add(time.Minute))
	if report.CompletedCount != 1 {
		t.Fatalf("play_events must survive RemoveFromLibrary, got %+v", report)
	}
}

func TestTagsMultiFilterAndBatchApply(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)

	t1 := makeTrack("local", "1", "Midnight Walk", "Haru", 200_000)
	t2 := makeTrack("local", "2", "Morning Tea", "Haru", 180_000)
	t3 := makeTrack("local", "3", "Neon City", "Sora", 240_000)
	for _, tr := range []domain.Track{t1, t2, t3} {
		if err := st.CollectTrack(ctx, tr); err != nil {
			t.Fatalf("CollectTrack: %v", err)
		}
	}
	night, err := st.CreateTag(ctx, "mood/night", "")
	if err != nil {
		t.Fatalf("CreateTag night: %v", err)
	}
	// Case-insensitive dedupe returns existing ID.
	dup, err := st.CreateTag(ctx, "MOOD/NIGHT", "")
	if err != nil || dup.ID != night.ID {
		t.Fatalf("expected case-insensitive dedupe, got %+v err=%v", dup, err)
	}
	jp, _ := st.CreateTag(ctx, "lang/jp", "")
	live, _ := st.CreateTag(ctx, "ver/live", "")

	if err := st.BatchApplyTag(ctx, []domain.Track{t1, t3}, night.ID, true); err != nil {
		t.Fatalf("BatchApplyTag night: %v", err)
	}
	if err := st.BatchApplyTag(ctx, []domain.Track{t1, t2}, jp.ID, true); err != nil {
		t.Fatalf("BatchApplyTag jp: %v", err)
	}
	if _, err := st.ToggleTrackTag(ctx, t3, live.ID); err != nil {
		t.Fatalf("ToggleTrackTag live: %v", err)
	}

	// AND: mood/night AND lang/jp -> only t1.
	got, err := st.FilterLibraryTracks(ctx, domain.LibraryFilter{AllTagIDs: []int64{night.ID, jp.ID}})
	if err != nil || len(got) != 1 || got[0].Key != t1.Key {
		t.Fatalf("AND filter expected [t1], got %+v err=%v", got, err)
	}
	// OR + NOT: (mood/night OR lang/jp) AND NOT ver/live -> t1, t2.
	got, err = st.FilterLibraryTracks(ctx, domain.LibraryFilter{
		AnyTagIDs:     []int64{night.ID, jp.ID},
		ExcludeTagIDs: []int64{live.ID},
	})
	if err != nil || len(got) != 2 {
		t.Fatalf("OR+NOT filter expected 2 tracks, got %+v err=%v", got, err)
	}
	tags, err := st.ListTags(ctx)
	if err != nil || len(tags) != 3 {
		t.Fatalf("ListTags expected 3, got %+v err=%v", tags, err)
	}
	if tags[1].Namespace != "mood" || tags[1].ShortName != "night" || tags[1].TrackCount != 2 {
		t.Fatalf("unexpected namespace tag metadata: %+v", tags[1])
	}
}

func TestPlaylistSnapshotSurvivesPluginUninstallAndRelinkMigratesAtomically(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)

	oldTr := makeTrack("plugA", "old-1", "Snowfall", "Yuki", 230_000)
	newTr := makeTrack("plugB", "new-9", "Snowfall (Remaster)", "Yuki", 232_000)
	if err := st.UpsertCachedTracks(ctx, []domain.Track{oldTr, newTr}); err != nil {
		t.Fatalf("UpsertCachedTracks: %v", err)
	}
	_ = st.SetTrackLiked(ctx, oldTr, true)
	_ = st.SetTrackRating(ctx, oldTr, 5)
	_ = st.SetTrackNote(ctx, oldTr, "original pressing")
	// Pre-populate destination metadata to verify merging counters and notes.
	_ = st.SetTrackNote(ctx, newTr, "hi-res transfer")
	now := time.Unix(1_700_200_000, 0)
	_ = st.RecordPlayEvent(ctx, domain.PlayEvent{
		TrackKey: oldTr.Key, SourceID: "plugA", StartedAt: now.Add(-time.Hour), EndedAt: now.Add(-58 * time.Minute),
		ListenedMS: 120_000, TrackDurationMS: oldTr.DurationMS, Outcome: domain.PlayOutcomeCompleted,
	})
	_ = st.RecordPlayEvent(ctx, domain.PlayEvent{
		TrackKey: newTr.Key, SourceID: "plugB", StartedAt: now, EndedAt: now.Add(time.Minute),
		ListenedMS: 60_000, TrackDurationMS: newTr.DurationMS, Outcome: domain.PlayOutcomeCompleted,
	})
	tag, _ := st.CreateTag(ctx, "season/winter", "")
	_, _ = st.ToggleTrackTag(ctx, oldTr, tag.ID)
	_ = st.SaveCachedLyrics(ctx, domain.LyricDocument{
		TrackKey: oldTr.Key, SourceID: "lrc-src", Format: domain.LyricFormatLRC, SelectedManually: true,
		Lines: []domain.LyricLine{{StartMS: 0, Text: "falling snow"}},
	})
	pl, err := st.CreatePlaylist(ctx, "Winter Mix", "")
	if err != nil {
		t.Fatalf("CreatePlaylist: %v", err)
	}
	other := makeTrack("local", "keep", "Fireplace", "Ken", 150_000)
	if added, err := st.AddTracksToPlaylist(ctx, pl.ID, []domain.Track{oldTr, other}); err != nil || added != 2 {
		t.Fatalf("AddTracksToPlaylist: added=%d err=%v", added, err)
	}

	// Uninstall plugA -> personal metadata and playlist snapshot survive, row marked unavailable.
	if err := st.DeletePluginState(ctx, "plugA"); err != nil {
		t.Fatalf("DeletePluginState: %v", err)
	}
	entries, err := st.ListPlaylistItems(ctx, pl.ID)
	if err != nil || len(entries) != 2 {
		t.Fatalf("ListPlaylistItems: %+v err=%v", entries, err)
	}
	if entries[0].Available || entries[0].Item.SnapTitle != "Snowfall" {
		t.Fatalf("expected unavailable snapshot placeholder, got %+v", entries[0])
	}
	// Reorder items down and verify swap.
	if err := st.MovePlaylistItem(ctx, pl.ID, entries[0].Item.ID, 1); err != nil {
		t.Fatalf("MovePlaylistItem: %v", err)
	}
	entries, _ = st.ListPlaylistItems(ctx, pl.ID)
	if entries[1].Item.TrackKey != oldTr.Key {
		t.Fatalf("expected oldTr moved to index 1, got %+v", entries)
	}

	// Relink oldTr -> newTr atomically.
	if err := st.RelinkTrack(ctx, oldTr.Key, newTr); err != nil {
		t.Fatalf("RelinkTrack: %v", err)
	}
	meta, err := st.LoadTrackUserSummaries(ctx)
	if err != nil {
		t.Fatalf("LoadTrackUserSummaries: %v", err)
	}
	if _, exists := meta[oldTr.Key]; exists {
		t.Fatalf("old track_user_meta should have been removed after relink")
	}
	merged := meta[newTr.Key]
	if !merged.InLibrary || !merged.Liked || merged.Rating != 5 || merged.PlayCount != 2 || len(merged.TagIDs) != 1 || merged.TagIDs[0] != tag.ID {
		t.Fatalf("unexpected merged metadata after relink: %+v", merged)
	}
	if !strings.Contains(merged.Note, "hi-res transfer") || !strings.Contains(merged.Note, "original pressing") {
		t.Fatalf("expected merged notes, got %q", merged.Note)
	}
	entries, _ = st.ListPlaylistItems(ctx, pl.ID)
	if !entries[1].Available || entries[1].Item.TrackKey != newTr.Key || entries[1].Item.SnapTitle != "Snowfall (Remaster)" {
		t.Fatalf("expected playlist entry relinked and refreshed, got %+v", entries[1])
	}
	lyr, ok, err := st.GetCachedLyrics(ctx, newTr.Key)
	if err != nil || !ok || !lyr.SelectedManually {
		t.Fatalf("expected manual lyrics migrated, got ok=%v lyr=%+v err=%v", ok, lyr, err)
	}
	// Play events should point to newTr.Key while preserving historical source_id "plugA".
	rows, err := st.db.Query(ctx, `SELECT source_id FROM play_events WHERE track_key = ? ORDER BY started_at ASC`, string(newTr.Key))
	if err != nil || len(rows.Values) != 2 || asString(rows.Values[0][0]) != "plugA" || asString(rows.Values[1][0]) != "plugB" {
		t.Fatalf("unexpected migrated play_events source_ids: %+v err=%v", rows.Values, err)
	}
}

func TestPlaylistAddSkipsDuplicateTracks(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)
	pl, err := st.CreatePlaylist(ctx, "No Repeats", "")
	if err != nil {
		t.Fatalf("CreatePlaylist: %v", err)
	}
	tr := makeTrack("local", "dup", "Only Once", "Mio", 180_000)
	other := makeTrack("local", "other", "Second", "Mio", 190_000)

	if added, err := st.AddTracksToPlaylist(ctx, pl.ID, []domain.Track{tr}); err != nil || added != 1 {
		t.Fatalf("first add: added=%d err=%v", added, err)
	}
	if added, err := st.AddTracksToPlaylist(ctx, pl.ID, []domain.Track{tr}); err != nil || added != 0 {
		t.Fatalf("duplicate add must be a no-op: added=%d err=%v", added, err)
	}
	// A batch mixing a duplicate and a new track inserts only the new one.
	if added, err := st.AddTracksToPlaylist(ctx, pl.ID, []domain.Track{tr, other}); err != nil || added != 1 {
		t.Fatalf("mixed batch: added=%d err=%v", added, err)
	}
	entries, err := st.ListPlaylistItems(ctx, pl.ID)
	if err != nil {
		t.Fatalf("ListPlaylistItems: %v", err)
	}
	if len(entries) != 2 || entries[0].Item.TrackKey != tr.Key || entries[1].Item.TrackKey != other.Key {
		t.Fatalf("expected exactly two unique playlist entries, got %+v", entries)
	}
	// Duplicate adds still keep the track enrolled in the personal library.
	rows, err := st.db.Query(ctx, `SELECT in_library FROM track_user_meta WHERE track_key = ?`, string(tr.Key))
	if err != nil || len(rows.Values) != 1 || len(rows.Values[0]) != 1 || asInt64(rows.Values[0][0]) != 1 {
		t.Fatalf("expected duplicate add to keep in_library, rows=%+v err=%v", rows.Values, err)
	}
}

func TestListPlaylistsPicksFirstItemArtwork(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)

	noCover := makeTrack("local", "artless", "No Art", "Mio", 100_000)
	covered := makeTrack("demo", "art-1", "With Art", "Aoi", 120_000)
	laterCover := makeTrack("demo", "art-2", "Later Art", "Aoi", 130_000)
	for _, tr := range []domain.Track{noCover, covered, laterCover} {
		if err := st.CollectTrack(ctx, tr); err != nil {
			t.Fatalf("CollectTrack(%s): %v", tr.Key, err)
		}
	}
	if err := st.UpdateTrackCoverRef(ctx, covered.Key, "cover-demo-art-1.jpg"); err != nil {
		t.Fatalf("UpdateTrackCoverRef(covered): %v", err)
	}
	if err := st.UpdateTrackCoverRef(ctx, laterCover.Key, "cover-demo-art-2.jpg"); err != nil {
		t.Fatalf("UpdateTrackCoverRef(later): %v", err)
	}

	mixed, err := st.CreatePlaylist(ctx, "Mixed", "")
	if err != nil {
		t.Fatalf("CreatePlaylist(Mixed): %v", err)
	}
	if _, err := st.AddTracksToPlaylist(ctx, mixed.ID, []domain.Track{noCover, covered, laterCover}); err != nil {
		t.Fatalf("AddTracksToPlaylist(Mixed): %v", err)
	}
	artless, err := st.CreatePlaylist(ctx, "Artless", "")
	if err != nil {
		t.Fatalf("CreatePlaylist(Artless): %v", err)
	}
	if _, err := st.AddTracksToPlaylist(ctx, artless.ID, []domain.Track{noCover}); err != nil {
		t.Fatalf("AddTracksToPlaylist(Artless): %v", err)
	}

	summaries, err := st.ListPlaylists(ctx)
	if err != nil {
		t.Fatalf("ListPlaylists: %v", err)
	}
	byName := make(map[string]domain.PlaylistSummary, len(summaries))
	for _, summary := range summaries {
		byName[summary.Playlist.Name] = summary
	}
	got, ok := byName["Mixed"]
	if !ok {
		t.Fatalf("expected Mixed playlist summary, got %+v", summaries)
	}
	// The first item with artwork wins, and its owning source travels with it so
	// remote artwork can be fetched through the right plugin whitelist.
	if got.CoverRef != "cover-demo-art-1.jpg" || got.CoverSourceID != "demo" {
		t.Fatalf("expected first covered item artwork, got ref=%q source=%q", got.CoverRef, got.CoverSourceID)
	}
	if got.TrackCount != 3 {
		t.Fatalf("expected 3 counted tracks, got %d", got.TrackCount)
	}
	if summary, ok := byName["Artless"]; !ok {
		t.Fatalf("expected Artless playlist summary, got %+v", summaries)
	} else if summary.CoverRef != "" || summary.CoverSourceID != "" {
		t.Fatalf("expected no artwork for artless playlist, got ref=%q source=%q", summary.CoverRef, summary.CoverSourceID)
	}
}

func TestPlaylistDedupeMigrationCollapsesLegacyDuplicates(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy-playlists.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	pl, err := st.CreatePlaylist(ctx, "Legacy Mix", "")
	if err != nil {
		t.Fatalf("CreatePlaylist: %v", err)
	}
	// Roll the database back to the pre-v4 shape: no unique backstop, no v4 marker,
	// and duplicate rows that the old append-only insert could produce.
	if _, err := st.db.Execute(ctx, `DROP INDEX IF EXISTS idx_playlist_items_unique_track`); err != nil {
		t.Fatalf("drop unique index: %v", err)
	}
	if _, err := st.db.Execute(ctx, `DELETE FROM schema_migrations WHERE version = 4`); err != nil {
		t.Fatalf("forget migration v4: %v", err)
	}
	for pos := 0; pos < 2; pos++ {
		_, err := st.db.Execute(ctx, `INSERT INTO playlist_items (
			playlist_id, position, track_key, snap_title, snap_artist, snap_album, snap_duration_ms, added_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			pl.ID, int64(pos), "local:dup", "Duplicate", "Mio", "Album", int64(120_000), int64(1_700_000_000))
		if err != nil {
			t.Fatalf("plant legacy duplicate %d: %v", pos, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	s2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	defer s2.Close()
	entries, err := s2.ListPlaylistItems(ctx, pl.ID)
	if err != nil || len(entries) != 1 || entries[0].Item.TrackKey != "local:dup" {
		t.Fatalf("expected legacy duplicates collapsed to one entry, entries=%+v err=%v", entries, err)
	}
	if ver, err := s2.SchemaVersion(ctx); err != nil || ver != 6 {
		t.Fatalf("SchemaVersion = (%d, %v), want (6, nil)", ver, err)
	}
	if _, err := s2.db.Execute(ctx, `INSERT INTO playlist_items (
		playlist_id, position, track_key, snap_title, snap_artist, snap_album, snap_duration_ms, added_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		pl.ID, int64(9), "local:dup", "Duplicate", "Mio", "Album", int64(120_000), int64(1_700_000_001)); err == nil {
		t.Fatal("unique index must reject duplicate (playlist_id, track_key) rows")
	}
}

func TestSmartPlaylistSQLiteEvaluationAndSQLiSafety(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)

	if err := st.EnsureDefaultSmartPlaylists(ctx); err != nil {
		t.Fatalf("EnsureDefaultSmartPlaylists: %v", err)
	}
	if err := st.EnsureDefaultSmartPlaylists(ctx); err != nil {
		t.Fatalf("EnsureDefaultSmartPlaylists second call: %v", err)
	}
	list, err := st.ListSmartPlaylists(ctx)
	if err != nil || len(list) != 4 {
		t.Fatalf("expected 4 seeded presets, got %d err=%v", len(list), err)
	}

	now := time.Unix(200*86400, 0).UTC()
	fav := makeTrack("local", "a", "Quiet Lake", "Rei", 250_000)
	other := makeTrack("local", "b", "Loud Street", "Taro", 190_000)
	_ = st.SetTrackLiked(ctx, fav, true)
	_ = st.SetTrackRating(ctx, fav, 5)
	_ = st.CollectTrack(ctx, other)
	chill, _ := st.CreateTag(ctx, "mood/chill", "")
	_, _ = st.ToggleTrackTag(ctx, fav, chill.ID)

	// Literal SQL injection string in a tag value must be bound strictly as a literal and match 0 rows.
	sqliRule, err := smartplaylist.EncodeRule(smartplaylist.RuleGroup{
		Logic: smartplaylist.LogicAll,
		Conditions: []smartplaylist.Condition{
			{Field: smartplaylist.FieldTag, Operator: smartplaylist.OpHasTag, Value: `' OR 1=1 --`},
		},
	})
	if err != nil {
		t.Fatalf("EncodeRule sqli literal: %v", err)
	}
	hits, count, err := st.EvaluateSmartPlaylist(ctx, domain.SmartPlaylist{Name: "probe", RuleJSON: sqliRule}, now)
	if err != nil {
		t.Fatalf("EvaluateSmartPlaylist sqli literal: %v", err)
	}
	if count != 0 || len(hits) != 0 {
		t.Fatalf("expected 0 hits for SQLi literal value, got count=%d len=%d", count, len(hits))
	}

	// "高分但 30 天未听" matches never-played 5-star track fav.
	hits, count, err = st.EvaluateSmartPlaylist(ctx, list[2], now)
	if err != nil || count != 1 || hits[0].Key != fav.Key {
		t.Fatalf("expected preset[2] to match fav, got count=%d hits=%+v err=%v", count, hits, err)
	}
	// "尚未打标" matches untagged track other.
	hits, count, err = st.EvaluateSmartPlaylist(ctx, list[3], now)
	if err != nil || count != 1 || hits[0].Key != other.Key {
		t.Fatalf("expected preset[3] to match other, got count=%d hits=%+v err=%v", count, hits, err)
	}
}

func TestSanitizedBackupRoundTripExcludesSecretsAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	src := openMemoryStore(t)

	tr := makeTrack("local", "bk1", "Paper Boat", "Mio", 195_000)
	_ = src.SetTrackLiked(ctx, tr, true)
	_ = src.SetTrackRating(ctx, tr, 4)
	tg, _ := src.CreateTag(ctx, "mood/warm", "")
	_, _ = src.ToggleTrackTag(ctx, tr, tg.ID)
	pl, _ := src.CreatePlaylist(ctx, "Desk", "calm work")
	_, _ = src.AddTracksToPlaylist(ctx, pl.ID, []domain.Track{tr})
	_ = src.EnsureDefaultSmartPlaylists(ctx)
	_ = src.SaveCachedLyrics(ctx, domain.LyricDocument{
		TrackKey: tr.Key, SourceID: "manual", Format: domain.LyricFormatPlain, SelectedManually: true,
		Lines: []domain.LyricLine{{Text: "hello paper boat"}},
	})
	now := time.Unix(1_700_300_000, 0).UTC()
	_ = src.RecordPlayEvent(ctx, domain.PlayEvent{
		TrackKey: tr.Key, SourceID: "local", StartedAt: now, EndedAt: now.Add(time.Minute),
		ListenedMS: 60_000, TrackDurationMS: tr.DurationMS, Outcome: domain.PlayOutcomeCompleted,
	})
	// Plant sensitive plugin state and kv values that MUST NOT leave the database in backups.
	_ = src.SetPluginKV(ctx, "demo", "session_cookie", "SUPER_SECRET_COOKIE_XYZ", 4096)
	_ = src.SavePluginSettings(ctx, "demo", map[string]string{"token_hint": "TOP_SECRET_SETTING_999"})

	var buf bytes.Buffer
	exported, err := src.ExportBackupJSON(ctx, &buf)
	if err != nil {
		t.Fatalf("ExportBackupJSON: %v", err)
	}
	payload := buf.String()
	if strings.Contains(payload, "SUPER_SECRET_COOKIE_XYZ") || strings.Contains(payload, "TOP_SECRET_SETTING_999") {
		t.Fatalf("backup JSON leaked plugin_kv or plugin_settings data")
	}
	if exported.Tracks != 1 || exported.Tags != 1 || exported.Playlists != 1 || exported.SmartPlaylists != 4 || exported.ManualLyrics != 1 || exported.PlayEvents != 1 {
		t.Fatalf("unexpected export summary: %+v", exported)
	}

	dst := openMemoryStore(t)
	if _, err := dst.ImportBackupJSON(ctx, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("ImportBackupJSON first pass: %v", err)
	}
	// Second import of identical payload must stay idempotent without duplicating rows or counters.
	if _, err := dst.ImportBackupJSON(ctx, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("ImportBackupJSON second pass: %v", err)
	}
	pls, _ := dst.ListPlaylists(ctx)
	if len(pls) != 1 || pls[0].TrackCount != 1 {
		t.Fatalf("expected 1 playlist with 1 track after idempotent import, got %+v", pls)
	}
	sps, _ := dst.ListSmartPlaylists(ctx)
	if len(sps) != 4 {
		t.Fatalf("expected 4 smart playlists after idempotent import, got %d", len(sps))
	}
	report, _ := dst.QueryStatsReport(ctx, domain.StatsWindowAll, now.Add(time.Hour))
	if report.TotalEvents != 1 || report.TotalListenMS != 60_000 {
		t.Fatalf("expected 1 deduplicated play event after idempotent import, got %+v", report)
	}
}

func TestStoreTrackLyricOffsetPersistence(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)

	tr := makeTrack("local", "lyr1", "Morning Fog", "Aoi", 200_000)
	if err := st.SetTrackLiked(ctx, tr, true); err != nil {
		t.Fatalf("SetTrackLiked: %v", err)
	}
	if off, err := st.GetTrackLyricOffsetMS(ctx, tr.Key); err != nil || off != 0 {
		t.Fatalf("expected default lyric offset 0, got %d err=%v", off, err)
	}
	if err := st.UpdateTrackLyricOffsetMS(ctx, tr.Key, -750); err != nil {
		t.Fatalf("UpdateTrackLyricOffsetMS: %v", err)
	}
	if off, err := st.GetTrackLyricOffsetMS(ctx, tr.Key); err != nil || off != -750 {
		t.Fatalf("expected lyric offset -750, got %d err=%v", off, err)
	}
	// Out-of-bounds offsets must clamp safely without corrupting existing user metadata.
	if err := st.UpdateTrackLyricOffsetMS(ctx, tr.Key, 999_999); err != nil {
		t.Fatalf("UpdateTrackLyricOffsetMS clamp: %v", err)
	}
	if off, err := st.GetTrackLyricOffsetMS(ctx, tr.Key); err != nil || off != domain.MaxLyricOffsetMS {
		t.Fatalf("expected clamped lyric offset %d, got %d err=%v", domain.MaxLyricOffsetMS, off, err)
	}
	meta, err := st.LoadTrackUserSummaries(ctx)
	if err != nil || !meta[tr.Key].Liked || !meta[tr.Key].InLibrary {
		t.Fatalf("updating lyric offset should preserve liked/in_library flags: %+v err=%v", meta[tr.Key], err)
	}
}

func TestUpdateTrackCoverRefPersistsResolvedCacheName(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)
	tr := makeTrack("local", "auto-cover", "No Art", "Mio", 180_000)
	if err := st.UpsertCachedTracks(ctx, []domain.Track{tr}); err != nil {
		t.Fatalf("UpsertCachedTracks: %v", err)
	}
	if err := st.UpdateTrackCoverRef(ctx, tr.Key, "abc123.jpg"); err != nil {
		t.Fatalf("UpdateTrackCoverRef: %v", err)
	}
	got, err := st.GetTracksByKeys(ctx, []domain.TrackKey{tr.Key})
	if err != nil || got[tr.Key].CoverRef != "abc123.jpg" {
		t.Fatalf("expected resolved cover persisted, got %+v err=%v", got[tr.Key], err)
	}
	// A failed later lookup must never erase the resolved reference.
	if err := st.UpdateTrackCoverRef(ctx, tr.Key, "  "); err != nil {
		t.Fatalf("empty UpdateTrackCoverRef: %v", err)
	}
	got, _ = st.GetTracksByKeys(ctx, []domain.TrackKey{tr.Key})
	if got[tr.Key].CoverRef != "abc123.jpg" {
		t.Fatalf("empty ref cleared persisted cover: %+v", got[tr.Key])
	}
}

func TestStoreSanitizesAuthBearingCoverRef(t *testing.T) {
	ctx := context.Background()
	st := openMemoryStore(t)

	signedTr := makeTrack("subsonic", "s1", "Signed Cover", "Artist", 120_000)
	signedTr.CoverRef = "https://demo.navidrome.org/rest/getCoverArt?id=al-1&u=demo&t=secretmd5&s=salt"
	publicTr := makeTrack("internet-archive", "ia1", "Public Cover", "Artist", 120_000)
	publicTr.CoverRef = "https://archive.org/services/img/ird059"

	if err := st.UpsertCachedTracks(ctx, []domain.Track{signedTr, publicTr}); err != nil {
		t.Fatalf("UpsertCachedTracks: %v", err)
	}
	got, err := st.GetTracksByKeys(ctx, []domain.TrackKey{signedTr.Key, publicTr.Key})
	if err != nil {
		t.Fatalf("GetTracksByKeys: %v", err)
	}
	if got[signedTr.Key].CoverRef != "" {
		t.Fatalf("expected auth-bearing cover URL stripped before SQLite persistence, got %q", got[signedTr.Key].CoverRef)
	}
	if got[publicTr.Key].CoverRef != publicTr.CoverRef {
		t.Fatalf("expected public cover URL preserved, got %q", got[publicTr.Key].CoverRef)
	}
}
