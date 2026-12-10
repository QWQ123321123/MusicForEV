package store

import (
	"context"
	"errors"
	"testing"

	"musicforev/internal/domain"
)

func TestPluginKVIsolationQuotaSettingsAndUninstallPreservesUserMeta(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	if err := s.SetPluginKV(ctx, "alpha", "cursor", "abc", 64); err != nil {
		t.Fatalf("SetPluginKV alpha: %v", err)
	}
	if err := s.SetPluginKV(ctx, "beta", "cursor", "xyz", 64); err != nil {
		t.Fatalf("SetPluginKV beta: %v", err)
	}
	if v, ok, err := s.GetPluginKV(ctx, "alpha", "cursor"); err != nil || !ok || v != "abc" {
		t.Fatalf("alpha kv = (%q, %v, %v), want (abc, true, nil)", v, ok, err)
	}
	if err := s.SetPluginKV(ctx, "alpha", "big", string(make([]byte, 70)), 64); !errors.Is(err, ErrPluginKVQuotaExceeded) {
		t.Fatalf("expected quota error, got %v", err)
	}

	if err := s.SavePluginSettings(ctx, "alpha", map[string]string{"endpoint": "https://api.example.com", "quality": "lossless"}); err != nil {
		t.Fatalf("SavePluginSettings: %v", err)
	}
	gotCfg, err := s.LoadPluginSettings(ctx, "alpha")
	if err != nil || gotCfg["quality"] != "lossless" {
		t.Fatalf("LoadPluginSettings = (%+v, %v)", gotCfg, err)
	}

	// Online audition track cached without adding to personal library.
	tr := domain.Track{Key: "alpha:1", SourceID: "alpha", ItemID: "1", Title: "星影のワルツ", Artist: "Mock", Available: true}
	if err := s.UpsertCachedTracks(ctx, []domain.Track{tr}); err != nil {
		t.Fatalf("UpsertCachedTracks: %v", err)
	}
	lib, err := s.ListLibraryTracks(ctx)
	if err != nil || len(lib) != 0 {
		t.Fatalf("audition upsert must not pollute library: len=%d err=%v", len(lib), err)
	}

	// Simulate user-owned metadata for alpha:1 and ensure uninstalling alpha leaves it untouched.
	if _, err := s.db.Execute(ctx, `INSERT INTO track_user_meta (track_key, in_library, liked, rating, note) VALUES (?, 1, 1, 5, 'keep me')`, string(tr.Key)); err != nil {
		t.Fatalf("seed user meta: %v", err)
	}
	if found, err := s.SearchLibraryTracks(ctx, "星影", 10); err != nil || len(found) != 1 || found[0].Key != tr.Key {
		t.Fatalf("CJK library search = (%+v, %v)", found, err)
	}

	if err := s.DeletePluginState(ctx, "alpha"); err != nil {
		t.Fatalf("DeletePluginState: %v", err)
	}
	if _, ok, err := s.GetPluginKV(ctx, "alpha", "cursor"); err != nil || ok {
		t.Fatalf("expected alpha kv cleared, got ok=%v err=%v", ok, err)
	}
	if v, ok, err := s.GetPluginKV(ctx, "beta", "cursor"); err != nil || !ok || v != "xyz" {
		t.Fatalf("beta kv should stay untouched, got (%q, %v, %v)", v, ok, err)
	}
	rows, err := s.db.Query(ctx, `SELECT liked, rating, note FROM track_user_meta WHERE track_key = ?`, string(tr.Key))
	if err != nil || len(rows.Values) != 1 || asInt64(rows.Values[0][0]) != 1 || asString(rows.Values[0][2]) != "keep me" {
		t.Fatalf("DeletePluginState destroyed personal metadata: rows=%+v err=%v", rows.Values, err)
	}
}

func TestLyricsCacheRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	want := domain.LyricDocument{
		TrackKey:         "mock:7",
		SourceID:         "mock-lyrics",
		Format:           domain.LyricFormatEnhanced,
		SelectedManually: true,
		Lines: []domain.LyricLine{
			{StartMS: 1200, Text: "Hello world", Translation: "你好世界", Words: []domain.LyricWord{{StartMS: 1200, Text: "Hello "}, {StartMS: 1700, Text: "world"}}},
		},
	}
	if err := s.SaveCachedLyrics(ctx, want); err != nil {
		t.Fatalf("SaveCachedLyrics: %v", err)
	}
	got, ok, err := s.GetCachedLyrics(ctx, want.TrackKey)
	if err != nil || !ok || got.SourceID != want.SourceID || !got.SelectedManually || len(got.Lines) != 1 || len(got.Lines[0].Words) != 2 {
		t.Fatalf("GetCachedLyrics = (%+v, %v, %v)", got, ok, err)
	}
	if err := s.DeleteCachedLyrics(ctx, want.TrackKey); err != nil {
		t.Fatalf("DeleteCachedLyrics: %v", err)
	}
	if _, ok, err := s.GetCachedLyrics(ctx, want.TrackKey); err != nil || ok {
		t.Fatalf("expected lyrics deleted, ok=%v err=%v", ok, err)
	}
}
