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

func TestInitialLibraryLoadIndependentOfFilterAndScan(t *testing.T) {
	for _, success := range []bool{true, false} {
		c := New(Options{Settings: domain.DefaultSettings(), LibraryLoading: true})
		defer c.Close()
		c.SetHooks(Hooks{OnLibraryAction: func(domain.Action) {}})
		c.SetLibraryBusy(true)
		c.Dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &domain.LibraryFilter{Issue: domain.IssueDuplicate}})
		if !c.ViewSnapshot().LibraryLoading {
			t.Fatal("filter ended catalog loading")
		}
		if success {
			c.SetLibraryCatalog([]domain.Track{{Key: "local:a"}}, nil, false, domain.TagsState{})
			c.SetNotice("ready")
		}
		c.FailLibraryLoad() // A stale failure must not override a published catalog.
		v := c.ViewSnapshot()
		if v.LibraryLoading || !v.LibraryBusy || !v.LibraryFiltering || v.LibraryFilter.Issue != domain.IssueDuplicate || len(v.LibraryTracks) != 0 {
			t.Fatalf("success=%t: loading, scan or filter state lost", success)
		}
		if v.StatusNotice == "" || success && (v.StatusNotice != "ready" || len(v.LibraryAllTracks) != 1) {
			t.Fatalf("success=%t: notice=%q", success, v.StatusNotice)
		}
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

func TestSharedViewHistoryAndDetachedEdits(t *testing.T) {
	c := New(Options{Settings: domain.DefaultSettings()})
	defer c.Close()
	const id = "demo"
	c.SetPlugins([]domain.PluginInfo{{Manifest: domain.PluginManifest{ID: id}, Settings: map[string]string{"key": "original"}}})
	c.SetMarketCatalog(nil, []domain.MarketEntry{{ID: id, Tags: []string{"old"}}}, nil, false, "")
	c.SetLyrics(&domain.LyricDocument{Lines: []domain.LyricLine{{Text: "first"}}}, false)
	const key domain.TrackKey = "local:a"
	c.SetDownloads([]domain.DownloadRecord{{TrackKey: key, Title: "first"}})
	old, again := c.ViewSnapshot(), c.ViewSnapshot()
	if old.CurrentLyrics != again.CurrentLyrics || &old.Plugins[0] != &again.Plugins[0] || &old.Downloads[0] != &again.Downloads[0] || &old.Market.Entries[0] != &again.Market.Entries[0] {
		t.Fatal("copies on read")
	}
	edit := c.Snapshot()
	edit.CurrentLyrics.Lines[0].Text = "edited"
	edit.Plugins[0].Settings["key"] = "edited"
	edit.Market.Entries[0].Tags[0] = "edited"
	edit.Downloads[0].Title = "edited"
	delete(edit.DownloadByKey, key)
	c.SetPluginAuth(id, domain.PluginAuthSession{QRMatrix: [][]bool{{true}}})
	c.SetPluginProcessGrants(id, []string{"example"})
	c.SetPluginLocalGrants(id, []string{"example.local"})
	c.Dispatch(domain.Action{Kind: domain.ActionSetPluginGainDB, PluginID: id, FloatValue: 3})
	c.SetMarketCatalog(nil, nil, map[string]domain.PluginOrigin{id: {PluginID: id}}, false, "")
	c.SetDownloads(nil)
	c.SetLyrics(nil, false)
	p := old.Plugins[0]
	if p.Settings["key"] != "original" || p.Origin != nil || len(p.Auth.QRMatrix) != 0 || len(p.ProcessGrants) != 0 || len(p.LocalHosts) != 0 || p.GainDB != 0 || old.Market.Entries[0].Tags[0] != "old" || old.Downloads[0].Title != "first" || old.DownloadByKey[key].Title != "first" || old.CurrentLyrics.Lines[0].Text != "first" {
		t.Fatal("an older view changed")
	}
	settings := c.SettingsSnapshot()
	settings.ProcessGrants[id][0] = "edited"
	next := c.ViewSnapshot()
	if next.Plugins[0].GainDB != 3 || next.Plugins[0].Origin == nil || next.Settings.ProcessGrants[id][0] != "example" || next.CurrentLyrics != nil {
		t.Fatal("missing or aliased update")
	}
}

func BenchmarkCatalogPublish10K(b *testing.B) {
	tracks := make([]domain.Track, 10000)
	for i := range tracks {
		tracks[i] = domain.Track{Key: domain.TrackKey(fmt.Sprintf("local:%d", i)), Available: true}
	}
	c := New(Options{Settings: domain.DefaultSettings()})
	defer c.Close()
	publish := func() {
		c.SetLibraryCatalog(tracks, tracks, true, domain.TagsState{Tracks: tracks})
	}
	b.Run("Full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			publish()
		}
	})
	b.Run("Cover", func(b *testing.B) {
		publish()
		ref := "a"
		b.ReportAllocs()
		for b.Loop() {
			c.PatchLibraryTrackCover(tracks[5000].Key, ref)
			if ref == "a" {
				ref = "b"
			} else {
				ref = "a"
			}
		}
	})
}

func TestCatalogProjectionSharing(t *testing.T) {
	tracks := []domain.Track{{Key: "local:a"}, {Key: "local:b"}}
	c := New(Options{Settings: domain.DefaultSettings(), LibraryTracks: tracks})
	defer c.Close()
	initial := c.ViewSnapshot()
	if !sameTrackRows(initial.LibraryAllTracks, initial.LibraryTracks) || sameTrackRows(initial.LibraryTracks, tracks) {
		t.Fatal("startup must own a single detached catalog")
	}
	tags := domain.TagsState{Tracks: tracks}
	c.SetLibraryCatalog(tracks, tracks, true, tags)
	before := c.ViewSnapshot()
	c.PatchLibraryTrackCover("local:a", "new.jpg")
	after := c.ViewSnapshot()
	for _, snap := range []domain.Snapshot{before, after} {
		if !sameTrackRows(snap.LibraryAllTracks, snap.LibraryTracks) || !sameTrackRows(snap.LibraryAllTracks, snap.Tags.Tracks) || sameTrackRows(snap.LibraryAllTracks, tracks) {
			t.Fatal("unfiltered projections must share one owned copy")
		}
	}
	if before.LibraryTracks[0].CoverRef != "" || after.Tags.Tracks[0].CoverRef != "new.jpg" || after.CatalogRevision <= before.CatalogRevision {
		t.Fatal("cover update modified history or missed a projection")
	}
	reordered := []domain.Track{tracks[1], tracks[0]}
	tags = domain.TagsState{Filter: domain.LibraryFilter{AllTagIDs: []int64{7}}, Tracks: tracks[:1]}
	c.SetLibraryCatalog(tracks, reordered, true, tags)
	tags.Filter.AllTagIDs[0] = 8
	reordered[0].Key = "changed"
	c.PatchLibraryTrackCover("local:a", "filtered.jpg")
	snap := c.ViewSnapshot()
	if snap.LibraryTracks[0].Key != "local:b" || snap.LibraryTracks[1].CoverRef != "filtered.jpg" || snap.LibraryAllTracks[0].Key != "local:a" || len(snap.Tags.Tracks) != 1 || snap.Tags.Tracks[0].CoverRef != "filtered.jpg" || snap.Tags.Filter.AllTagIDs[0] != 7 {
		t.Fatal("sorted, shortened or caller-owned projections leaked")
	}
	c.SetLibraryCatalog(tracks, nil, false, domain.TagsState{Tracks: tracks})
	if !sameTrackRows(snap.LibraryTracks, c.ViewSnapshot().LibraryTracks) {
		t.Fatal("late refresh replaced newer visible results")
	}
}
