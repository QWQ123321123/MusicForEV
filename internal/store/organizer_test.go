package store

import (
	"slices"
	"testing"

	"musicforev/internal/domain"
)

func TestLibraryOrganizer(t *testing.T) {
	ctx := t.Context()
	st := openMemoryStore(t)
	a := makeTrack("local", "a", "Song", "Band", 100000)
	b := makeTrack("demo", "b", " SONG ", "band", 102000)
	c := makeTrack("local", "c", "Song", "Band", 104001)
	d := makeTrack("local", "d", "Another", "", 0)
	d.Album = ""
	missing := makeTrack("local", "e", "Song", "Band", 101000)
	missing.Available = false
	for i, tr := range []domain.Track{a, b, c, d, missing} {
		if err := st.SetTrackRating(ctx, tr, i+1); err != nil {
			t.Fatal(err)
		}
	}
	tag, err := st.CreateTag(ctx, "收藏", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ToggleTrackTag(ctx, b, tag.ID); err != nil {
		t.Fatal(err)
	}
	check := func(f domain.LibraryFilter, want ...domain.TrackKey) {
		t.Helper()
		got, err := st.FilterLibraryTracks(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var keys []domain.TrackKey
		for _, tr := range got {
			keys = append(keys, tr.Key)
		}
		if !slices.Equal(keys, want) {
			t.Fatalf("%+v got %v want %v", f, keys, want)
		}
	}
	check(domain.LibraryFilter{Issue: domain.IssueDuplicate}, a.Key, b.Key)
	check(domain.LibraryFilter{Issue: domain.IssueDuplicate, Sort: domain.SortRating, IncludeUnavailable: true}, missing.Key, b.Key, a.Key)
	check(domain.LibraryFilter{Issue: domain.IssueDuplicate, MinRating: 2})
	check(domain.LibraryFilter{Issue: domain.IssueIncomplete}, d.Key)
	check(domain.LibraryFilter{Issue: domain.IssueMissing}, missing.Key)
	check(domain.LibraryFilter{Issue: domain.IssueUntagged, Sort: domain.SortDuration}, c.Key, a.Key, d.Key)
	check(domain.LibraryFilter{Sort: domain.SortRating}, d.Key, c.Key, b.Key, a.Key)
	check(domain.LibraryFilter{Sort: domain.SortTitle, Query: "Song"}, b.Key, a.Key, c.Key)
	check(domain.LibraryFilter{Issue: domain.IssueDuplicate, AllTagIDs: []int64{tag.ID}})
	check(domain.LibraryFilter{Sort: "unknown"}, d.Key, a.Key, b.Key, c.Key)
}

func TestPersonalSettingsCompatibility(t *testing.T) {
	ctx := t.Context()
	st := openMemoryStore(t)
	if err := st.setKV(ctx, kvKeyAppSettings, `{"schema_version":2,"playback_speed":1.5}`); err != nil {
		t.Fatal(err)
	}
	cfg, w, err := st.LoadSettings(ctx)
	if err != nil || len(w) > 0 || cfg.Sound.Enabled || cfg.Home != (domain.HomePreferences{}) || cfg.PlaybackSpeed != 1.5 {
		t.Fatal(cfg, w, err)
	}
	cfg.Sound = domain.SoundSettings{Enabled: true, Bands: [5]int{50, -20, 3}, Preamp: 200, Balance: -500, Mono: true}
	cfg.Home.HideAlbums = true
	if _, warnings := cfg.Normalize(); len(warnings) == 0 {
		t.Fatal("missing warning")
	}
	if err := st.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, w, err := st.LoadSettings(ctx)
	if err != nil || len(w) > 0 || got.Home != cfg.Home || got.Sound != (domain.SoundSettings{Enabled: true, Bands: [5]int{12, -12, 3}, Preamp: 12, Balance: -100, Mono: true}) {
		t.Fatal(got, w, err)
	}
}
