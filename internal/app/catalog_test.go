package app

import (
	"fmt"
	"musicforev/internal/domain"
	"sync"
	"testing"
)

func TestViewSnapshotIsolation(t *testing.T) {
	tr := domain.Track{Key: "local:a", Title: "A", Available: true}
	tracks := []domain.Track{tr}
	c := New(Options{Settings: domain.DefaultSettings(), LibraryTracks: tracks})
	defer c.Close()
	meta := map[domain.TrackKey]domain.TrackUserSummary{tr.Key: {Liked: true, TagIDs: []int64{7}}}
	c.SetTrackMeta(meta)
	c.SetTagsState(nil, domain.LibraryFilter{}, tracks)
	c.SetSmartPreview(1, "", tracks)
	c.SetPlayback(domain.PlaybackSnapshot{Queue: tracks})
	prev := c.ViewSnapshot()
	detached := c.Snapshot()
	for _, list := range [][]domain.Track{tracks, detached.LibraryTracks, detached.LibraryAllTracks, detached.Tags.Tracks, detached.SmartPlaylists.Tracks, detached.Playback.Queue} {
		list[0].Title = "changed"
	}
	detached.TrackMeta[tr.Key].TagIDs[0] = 8
	meta[tr.Key].TagIDs[0] = 9
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 100 {
			c.PatchLibraryTrackCover(tr.Key, fmt.Sprint(i))
			c.SetTrackMeta(nil)
			c.SetPlayback(domain.PlaybackSnapshot{})
			c.SetSmartPreview(0, "", nil)
			c.SetTagsState(nil, domain.LibraryFilter{}, nil)
		}
	})
	for range 100 {
		for _, list := range [][]domain.Track{prev.LibraryTracks, prev.LibraryAllTracks, prev.Tags.Tracks, prev.SmartPlaylists.Tracks, prev.Playback.Queue} {
			if list[0] != tr {
				t.Fatalf("view mutated: %+v", list[0])
			}
		}
		if prev.TrackMeta[tr.Key].TagIDs[0] != 7 {
			t.Fatal("metadata aliased")
		}
		_ = c.ViewSnapshot()
	}
	wg.Wait()
	next := c.ViewSnapshot()
	if next.CatalogRevision <= prev.CatalogRevision || next.LibraryAllTracks[0].CoverRef != "99" {
		t.Fatal("missed invalidation")
	}
	c.Dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &domain.LibraryFilter{Issue: domain.IssueDuplicate}})
	if v := c.ViewSnapshot(); len(v.LibraryTracks) != 0 || len(v.LibraryAllTracks) != 1 {
		t.Fatal("stale bulk targets or lost catalog")
	}
}

func TestPersonalActions(t *testing.T) {
	c := New(Options{Settings: domain.DefaultSettings()})
	defer c.Close()
	var calls int
	c.SetHooks(Hooks{OnPlaybackAction: func(a domain.Action) {
		calls++
		if a.Kind != domain.ActionSetSound || a.Sound.Preamp != 12 {
			t.Fatal(a)
		}
	}})
	for range 2 {
		c.Dispatch(domain.Action{Kind: domain.ActionSetSound, Sound: domain.SoundSettings{Enabled: true, Preamp: 33}})
	}
	c.Dispatch(domain.Action{Kind: domain.ActionSetHomePreferences, Home: domain.HomePreferences{HideDaily: true}})
	if cfg := c.Snapshot().Settings; !cfg.Home.HideDaily || !cfg.Sound.Enabled || calls != 1 {
		t.Fatal(cfg, calls)
	}
}

func BenchmarkCatalogSnapshot10K(b *testing.B) {
	tracks := make([]domain.Track, 10000)
	meta := make(map[domain.TrackKey]domain.TrackUserSummary, len(tracks))
	for i := range tracks {
		k := domain.TrackKey(fmt.Sprintf("local:%d", i))
		tracks[i] = domain.Track{Key: k, Title: "title", Available: true}
		meta[k] = domain.TrackUserSummary{InLibrary: true, Liked: i%5 == 0, TagIDs: []int64{1, 2}}
	}
	c := New(Options{Settings: domain.DefaultSettings(), LibraryTracks: tracks})
	defer c.Close()
	c.SetTrackMeta(meta)
	c.SetTagsState(nil, domain.LibraryFilter{}, tracks)
	for _, tc := range []struct {
		name string
		get  func() domain.Snapshot
	}{{"Detached", c.Snapshot}, {"ReadOnly", c.ViewSnapshot}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(tc.get().LibraryAllTracks) != 10000 {
					b.Fatal("wrong library")
				}
			}
		})
	}
}

func TestLibraryFilterPending(t *testing.T) {
	c := New(Options{Settings: domain.DefaultSettings()})
	defer c.Close()
	c.SetHooks(Hooks{OnLibraryAction: func(domain.Action) {}})
	c.SetLibraryTracks([]domain.Track{{Key: "local:a", Available: true}})
	before := c.ViewSnapshot()
	c.Dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &domain.LibraryFilter{Issue: domain.IssueMissing}})
	if v := c.ViewSnapshot(); !v.LibraryFiltering || len(v.LibraryTracks) != 0 || v.CatalogRevision <= before.CatalogRevision {
		t.Fatal("old result retained while filtering")
	}
	c.SetLibraryTracks(nil)
	if c.ViewSnapshot().LibraryFiltering {
		t.Fatal("empty result still pending")
	}
}

func TestPatchLibraryTrackCoverProjectsToOpenLists(t *testing.T) {
	tr := domain.Track{Key: "local:a", SourceID: "local", Title: "A", Available: true}
	tracks := []domain.Track{tr}
	c := New(Options{Settings: domain.DefaultSettings(), LibraryTracks: tracks})
	defer c.Close()
	c.SetTagsState(nil, domain.LibraryFilter{}, tracks)
	c.SetSmartPreview(1, "", tracks)
	c.SetSearch(domain.SearchState{Tracks: tracks})
	locked := tr
	locked.CoverRef = domain.LockedCoverPrefix + "original.jpg"
	items := []domain.PlaylistSummary{{Playlist: domain.Playlist{ID: 1}}, {Playlist: domain.Playlist{ID: 2}, CoverRef: "other.jpg"}}
	entry := domain.PlaylistEntry{Item: domain.PlaylistItem{PlaylistID: 1, TrackKey: tr.Key}, Track: &tr, Available: true}
	// Selection moved, but the previous playlist's entries are still displayed.
	c.SetPlaylists(items, 2, []domain.PlaylistEntry{entry, entry, {Item: entry.Item, Track: &locked}})
	prev := c.ViewSnapshot()
	c.PatchLibraryTrackCover(tr.Key, "new.jpg")
	next := c.ViewSnapshot()
	for _, s := range []domain.Snapshot{prev, next} {
		want := ""
		if s.CatalogRevision != prev.CatalogRevision {
			want = "new.jpg"
		}
		for _, list := range [][]domain.Track{s.LibraryTracks, s.LibraryAllTracks, s.Tags.Tracks, s.SmartPlaylists.Tracks, s.Search.Tracks} {
			if len(list) != 1 || list[0].CoverRef != want {
				t.Fatalf("expected %q, got %+v", want, list)
			}
		}
		p := s.Playlists
		if p.Entries[0].Track.CoverRef != want || p.Entries[1].Track.CoverRef != want || p.Entries[2].Track.CoverRef != locked.CoverRef || p.Items[0].CoverRef != want || p.Items[1].CoverRef != "other.jpg" {
			t.Fatal("playlist artwork not isolated", p)
		}
	}
	c.PatchLibraryTrackCover(tr.Key, "new.jpg")
	if next.Playlists.Items[0].CoverSourceID != "local" || next.CatalogRevision != prev.CatalogRevision+1 || c.ViewSnapshot().CatalogRevision != next.CatalogRevision {
		t.Fatal("wrong source or repeated invalidation")
	}
}

func TestSearchBatchKeepsResolvedLocalCover(t *testing.T) {
	c := New(Options{Settings: domain.DefaultSettings()})
	defer c.Close()
	local := domain.Track{Key: "local:a", SourceID: "local", Title: "Song", Available: true}
	batch := domain.SearchState{Query: "Song", Kind: domain.CatalogTrack, Busy: true, Tracks: []domain.Track{local}}
	c.SetSearch(batch)
	c.PatchLibraryTrackCover(local.Key, "resolved.jpg")
	// A slower plugin publishes the same, pre-match local result again.
	batch.Tracks = []domain.Track{{Key: "demo:a", SourceID: "demo"}, local}
	c.SetSearch(batch)
	batch.Busy = false
	c.SetSearch(batch)
	got := c.ViewSnapshot().Search.Tracks
	if got[1].CoverRef != "resolved.jpg" || got[0].CoverRef != "" || batch.Tracks[1].CoverRef != "" {
		t.Fatalf("late batch lost or leaked artwork: %+v", got)
	}
	c.SetSearch(domain.SearchState{Query: "Song", Kind: domain.CatalogTrack, Busy: true})
	c.SetSearch(batch)
	if c.ViewSnapshot().Search.Tracks[1].CoverRef != "" {
		t.Fatal("new search reused the last generation's artwork")
	}
}
