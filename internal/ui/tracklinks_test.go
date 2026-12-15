package ui

import (
	"testing"

	"musicforev/internal/domain"
)

func linkedOnlineTrack() domain.Track {
	return domain.Track{
		Key:        "plug:1",
		SourceID:   "plug",
		ItemID:     "1",
		Title:      "Night Rain",
		Artist:     "Aoi",
		Album:      "Quiet",
		DurationMS: 205_000,
		Available:  true,
		ExtraJSON:  `{"albumId":"al-1","artists":[{"id":"ar-a","name":"Aoi"}]}`,
	}
}

func assertCollectionClicks(t *testing.T, actions []domain.Action, wantArtist, wantAlbum int) {
	t.Helper()
	artist, album := 0, 0
	for _, a := range actions {
		switch a.Kind {
		case domain.ActionPlayTrackList, domain.ActionPlayLibraryIndex, domain.ActionPlayQueueIndex:
			t.Fatalf("artist/album link click must not start playback: %+v", actions)
		case domain.ActionOpenCollection:
			if a.Collection == nil {
				t.Fatalf("collection action without payload: %+v", a)
			}
			switch a.Collection.Kind {
			case domain.CatalogArtist:
				artist++
				if a.Collection.ID != "ar-a" || a.Collection.Title != "Aoi" || a.Collection.SourceID != "plug" {
					t.Fatalf("artist collection action = %+v", a.Collection)
				}
			case domain.CatalogAlbum:
				album++
				if a.Collection.ID != "al-1" || a.Collection.Title != "Quiet" {
					t.Fatalf("album collection action = %+v", a.Collection)
				}
			default:
				t.Fatalf("unexpected collection kind: %+v", a.Collection)
			}
		}
	}
	if artist != wantArtist || album != wantAlbum {
		t.Fatalf("artist/album collection clicks = %d/%d, want %d/%d (actions=%+v)", artist, album, wantArtist, wantAlbum, actions)
	}
}

func TestShellLibraryAndAlbumDetailTrackLinksOpenCollections(t *testing.T) {
	tr := linkedOnlineTrack()
	var actions []domain.Action
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{tr},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 900)
	settleTransitions(tt)

	if !tt.HasText("Aoi") || !tt.HasText("Quiet") {
		t.Fatalf("library row missing artist/album: %q", tt.Texts())
	}
	if err := tt.Click("打开艺人 Aoi"); err != nil {
		t.Fatalf("click library artist link: %v", err)
	}
	if err := tt.Click("打开专辑 Quiet"); err != nil {
		t.Fatalf("click library album link: %v", err)
	}
	assertCollectionClicks(t, actions, 1, 1)

	// The album detail page reuses the compact collection row renderer; its
	// artist and album cells must stay clickable too.
	actions = nil
	state.Section = domain.NavAlbums
	shell.selectedAlbumKey = groupLibraryAlbums([]domain.Track{tr})[0].key
	shell.Refresh()
	tt.Frame()
	settleTransitions(tt)
	if err := tt.Click("打开艺人 Aoi"); err != nil {
		t.Fatalf("click album-detail artist link: %v", err)
	}
	if err := tt.Click("打开专辑 Quiet"); err != nil {
		t.Fatalf("click album-detail album link: %v", err)
	}
	assertCollectionClicks(t, actions, 1, 1)
}

func TestShellLocalLibraryTrackMetaLinksFilterLibrary(t *testing.T) {
	tr := domain.Track{
		Key:        "local:9",
		SourceID:   "local",
		ItemID:     "9",
		Title:      "夜曲",
		Artist:     "本地歌手",
		Album:      "本地专辑",
		DurationMS: 180_000,
		Available:  true,
	}
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{tr},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 900)
	settleTransitions(tt)

	if err := tt.Click("筛选艺人 本地歌手"); err != nil {
		t.Fatalf("click local artist link: %v", err)
	}
	if err := tt.Click("筛选专辑 本地专辑"); err != nil {
		t.Fatalf("click local album link: %v", err)
	}

	focusArtist, focusAlbum := 0, 0
	for _, a := range actions {
		switch a.Kind {
		case domain.ActionPlayLibraryIndex:
			t.Fatalf("local meta link click must not start playback: %+v", actions)
		case domain.ActionFocusLibrary:
			switch a.CatalogKind {
			case domain.CatalogArtist:
				focusArtist++
				if a.StringValue != "本地歌手" {
					t.Fatalf("artist filter value = %q", a.StringValue)
				}
			case domain.CatalogAlbum:
				focusAlbum++
				if a.StringValue != "本地专辑" {
					t.Fatalf("album filter value = %q", a.StringValue)
				}
			}
		}
	}
	if focusArtist != 1 || focusAlbum != 1 {
		t.Fatalf("local meta links dispatched %d/%d filters, actions=%+v", focusArtist, focusAlbum, actions)
	}
}

func TestShellPlaylistTrackLinksOpenCollections(t *testing.T) {
	tr := linkedOnlineTrack()
	entry := domain.PlaylistEntry{
		Item: domain.PlaylistItem{
			ID:             7,
			PlaylistID:     1,
			TrackKey:       tr.Key,
			SnapTitle:      tr.Title,
			SnapArtist:     tr.Artist,
			SnapAlbum:      tr.Album,
			SnapDurationMS: tr.DurationMS,
		},
		Track:     &tr,
		Available: true,
	}
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavPlaylists,
		Settings: domain.DefaultSettings(),
		Playlists: domain.PlaylistsState{
			Items:      []domain.PlaylistSummary{{Playlist: domain.Playlist{ID: 1, Name: "Late Night"}, TrackCount: 1, TotalDurationMS: tr.DurationMS}},
			SelectedID: 1,
			Entries:    []domain.PlaylistEntry{entry},
		},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 900)
	settleTransitions(tt)

	if err := tt.Click("打开艺人 Aoi"); err != nil {
		t.Fatalf("click playlist artist link: %v", err)
	}
	if err := tt.Click("打开专辑 Quiet"); err != nil {
		t.Fatalf("click playlist album link: %v", err)
	}
	assertCollectionClicks(t, actions, 1, 1)
}

func TestShellQueueDrawerTrackLinksOpenCollections(t *testing.T) {
	tr := linkedOnlineTrack()
	var actions []domain.Action
	state, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavDiscover,
		Settings: domain.DefaultSettings(),
		Playback: domain.PlaybackSnapshot{
			Status:  domain.PlaybackPaused,
			Current: &tr,
			Queue:   []domain.Track{tr},
		},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1180, 900)
	state.QueueOpen = true
	tt.Frame()
	settleTransitions(tt)

	if err := tt.Click("打开艺人 Aoi"); err != nil {
		t.Fatalf("click queue artist link: %v", err)
	}
	if err := tt.Click("打开专辑 Quiet"); err != nil {
		t.Fatalf("click queue album link: %v", err)
	}
	assertCollectionClicks(t, actions, 1, 1)
}

func TestShellNowPlayingQueueTrackLinksOpenCollections(t *testing.T) {
	tr := linkedOnlineTrack()
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:        domain.NavHome,
		Settings:       domain.DefaultSettings(),
		NowPlayingOpen: true,
		Playback: domain.PlaybackSnapshot{
			Status:     domain.PlaybackPaused,
			Current:    &tr,
			Queue:      []domain.Track{tr},
			QueueIndex: 0,
			DurationMS: tr.DurationMS,
			Volume:     0.8,
		},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Resize(1160, 760)
	settleTransitions(tt)
	if err := tt.Click("待播清单"); err != nil {
		t.Fatalf("switch to now playing queue tab: %v", err)
	}
	settleTransitions(tt)

	if err := tt.Click("打开艺人 Aoi"); err != nil {
		t.Fatalf("click now-playing queue artist link: %v", err)
	}
	if err := tt.Click("打开专辑 Quiet"); err != nil {
		t.Fatalf("click now-playing queue album link: %v", err)
	}
	assertCollectionClicks(t, actions, 1, 1)
}
