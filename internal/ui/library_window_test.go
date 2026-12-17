package ui

import (
	"fmt"
	"image/color"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

type viewportProbe struct {
	stubWallpaperMedia
	rows    []domain.Track
	anchor  domain.TrackKey
	calls   int
	section domain.NavSection
}

func (v *viewportProbe) ArtworkViewport(section domain.NavSection, rows []domain.Track, key domain.TrackKey) {
	v.section = section
	v.calls++
	v.rows = rows
	v.anchor = key
}

func TestLibraryViewport10KRestoreScrollAndReentry(t *testing.T) {
	tracks := make([]domain.Track, 10000)
	for i := range tracks {
		tracks[i] = domain.Track{Key: domain.TrackKey(fmt.Sprintf("local:%d", i)), Title: fmt.Sprintf("Song%05d", i), SourceID: "local", Available: true}
	}
	settings := domain.DefaultSettings()
	settings.LibraryAnchor = tracks[5000].Key
	media := &viewportProbe{}
	st, s, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavLibrary, Settings: settings, LibraryTracks: tracks}, media, nil)
	tt.Resize(1120, 800)
	settleTransitions(tt)
	check := func(i int) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		first, last := s.libraryList.Visible()
		if first < 0 || i < first || i > last || len(media.rows) == 0 || media.rows[0].Key != tracks[first].Key || len(media.rows) > last-first+1+24 || len(media.rows) > 60 {
			t.Fatalf("target=%d actual=%d..%d anchor=%s rows=%d", i, first, last, media.anchor, len(media.rows))
		}
		for _, j := range []int{first - 1, first, last, last + 1} {
			if j >= 0 && j < len(tracks) && !slices.ContainsFunc(media.rows, func(tr domain.Track) bool { return tr.Key == tracks[j].Key }) {
				t.Fatalf("missing row %d", j)
			}
		}
	}
	check(5000)
	before := media.calls
	tt.Frame()
	tt.Frame()
	if before != media.calls {
		t.Fatal("reissued unchanged viewport")
	}
	for _, i := range []int{8800, 200, 7500} {
		s.libraryList.ScrollTo(i, style.Start)
		check(i)
	}
	if media.anchor != tracks[7500].Key {
		t.Fatal(media.anchor)
	}
	before = media.calls
	tt.SetWindowHidden(true)
	tt.Frame()
	s.Refresh()
	tt.Frame()
	if media.calls != before {
		t.Fatal("hidden window requested a new artwork viewport")
	}
	tt.SetWindowHidden(false)
	settleTransitions(tt)
	check(7500)
	if media.anchor != tracks[7500].Key || media.calls != before {
		t.Fatalf("restored viewport lost its anchor or reloaded artwork: %s, %d -> %d", media.anchor, before, media.calls)
	}
	st.Section = domain.NavSettings
	tt.Frame()
	tt.Frame()
	before = media.calls
	st.Section = domain.NavLibrary
	settleTransitions(tt)
	check(7500)
	if media.calls <= before {
		t.Fatal("missing viewport after reentry")
	}
	st.LibraryFilter.Issue = domain.IssueUntagged
	tt.Frame()
	if media.anchor != "" {
		t.Fatal("filter replaced saved anchor")
	}
}

func TestLibraryArtworkActionsAndWidth(t *testing.T) {
	tr := domain.Track{Key: "local:a", Title: "Test Song", SourceID: "local", Available: true, CoverRef: "art.jpg"}
	var last domain.Action
	st, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavLibrary, Settings: domain.DefaultSettings(), LibraryTracks: []domain.Track{tr}}, nil, func(a domain.Action) {
		if a.Kind != domain.ActionPrepareTrack && a.Kind != domain.ActionCancelTrackPrepare {
			last = a
		}
	})
	tt.Resize(1120, 820)
	settleTransitions(tt)
	menu := func(label string, kind domain.ActionKind) {
		t.Helper()
		if err := tt.RightClick(tr.Title); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if last.Kind != kind || last.Track == nil || last.Track.Key != tr.Key {
			t.Fatal(last.Kind)
		}
	}
	menu("锁定当前封面", domain.ActionLockCover)
	menu("更换封面并锁定…", domain.ActionReplaceCover)
	st.LibraryTracks[0].CoverRef = "locked-0123456789abcdef.jpg"
	tt.refresh()
	tt.Frame()
	menu("解除锁定，恢复自动封面", domain.ActionUnlockCover)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("曲库整理")
	click("加宽")
	if last.Kind != domain.ActionLibraryWidth || last.Index != 65 {
		t.Fatal(last.Kind, last.Index)
	}
	click("补全缺失封面")
	if last.Kind != domain.ActionCoverBatch || !last.BoolValue {
		t.Fatal(last.Kind)
	}
	st.CoverProgress = "2/3"
	tt.Frame()
	click("停止补图 2/3")
	if last.Kind != domain.ActionCoverBatch || last.BoolValue {
		t.Fatal(last.Kind)
	}
}

func TestAlbumCoverLoadsBeforePlayback(t *testing.T) {
	// Album order differs from library order; the target is outside startup prefetch.
	tracks := make([]domain.Track, 52)
	for i := range tracks {
		tracks[i] = domain.Track{Key: domain.TrackKey(fmt.Sprintf("local:%d", i)), SourceID: "local", Title: fmt.Sprintf("Song %02d", i), Artist: "Artist", Album: fmt.Sprintf("Z%02d", i), CoverRef: fmt.Sprintf("art%d.png", i), Available: true}
	}
	target := domain.Track{Key: "demo:late", SourceID: "demo", Title: "届かない恋", Artist: "上原玲奈", Album: "A Late Album", CoverRef: "https://example.invalid/late.png", Available: true}
	tracks = append(tracks, target)
	media := &viewportProbe{stubWallpaperMedia: stubWallpaperMedia{bitmaps: make(map[string]*mygoui.Bitmap)}}
	state, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavAlbums, Settings: domain.DefaultSettings(), LibraryAllTracks: tracks, CatalogRevision: 1}, media, func(a domain.Action) {
		if a.Kind == domain.ActionPlayTrackList {
			t.Fatal("opening album started playback")
		}
	})
	tt.Resize(1140, 820)
	tt.Frame()
	settleTransitions(tt)
	if media.section != domain.NavAlbums || len(media.rows) == 0 || media.rows[0].Key != target.Key || len(media.rows) >= len(tracks) {
		t.Fatalf("grid did not request visible albums: %d (%s)", len(media.rows), media.section)
	}
	firstBatch := media.rows
	before := media.calls
	tt.Scroll(mygoui.Point{X: 640, Y: 390}, 0, 820)
	tt.Frame()
	settleTransitions(tt)
	if media.calls == before || len(media.rows) == 0 || media.rows[0].Key == target.Key || firstBatch[0].Key != target.Key {
		t.Fatal("scroll did not replace the visible batch immutably")
	}
	tt.Scroll(mygoui.Point{X: 640, Y: 390}, 0, -820)
	tt.Frame()
	settleTransitions(tt)
	before = media.calls
	if err := tt.Click("打开专辑 " + target.Album); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	settleTransitions(tt)
	if media.calls == before || len(media.rows) != 1 || media.rows[0].CoverRef != target.CoverRef || media.rows[0].SourceID != "demo" || media.anchor != "" {
		t.Fatalf("wrong album detail request: %+v", media.rows)
	}
	// Only now complete the requested image. No hover, row click or playback action.
	media.bitmaps[media.rows[0].CoverRef] = solidBitmap(color.RGBA{R: 224, G: 66, B: 56, A: 255})
	tt.refresh()
	check := func() {
		t.Helper()
		tt.Frame()
		settleTransitions(tt)
		r, ok := tt.Find(target.Title)
		if !ok || countPixelsIn(tt.Image(), int(r.X)-46, int(r.Y)-5, 34, 44, isCoverRed) < 300 {
			t.Fatal("missing album row artwork")
		}
		if countPixelsIn(tt.Image(), 0, 0, 1140, int(r.Y)-26, isCoverRed) < 20000 {
			t.Fatal("missing album hero artwork")
		}
	}
	before = media.calls
	check()
	if media.calls != before {
		t.Fatal("unchanged frames restarted requests")
	}
	state.Section = domain.NavSettings
	tt.Frame()
	tt.Frame()
	state.Section = domain.NavAlbums
	check()
	if media.calls <= before || media.section != domain.NavAlbums {
		t.Fatal("no artwork request on reentry")
	}
}

func TestAlbumCoverFromLaterTrackAndMissingLocalRow(t *testing.T) {
	tracks := []domain.Track{
		{Key: "local:a", SourceID: "local", Available: true, Title: "Missing", Artist: "ART", Album: "ALB"},
		{Key: "demo:b", SourceID: "demo", Available: true, Title: "With art", Artist: "ART", Album: "ALB", CoverRef: "https://example.invalid/b.png"},
	}
	media := &viewportProbe{}
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavAlbums, Settings: domain.DefaultSettings(), LibraryAllTracks: tracks}, media, nil)
	tt.Resize(1120, 800)
	for _, section := range []domain.NavSection{domain.NavAlbums, domain.NavArtists} {
		state.Section = section
		shell.selectedAlbumKey = groupLibraryAlbums(tracks)[0].key
		shell.Refresh()
		shell.selectedArtistKey = groupLibraryArtists(tracks)[0].key
		shell.Refresh()
		tt.Frame()
		settleTransitions(tt)
		if media.section != section || len(media.rows) != 2 || media.rows[0].Key != tracks[1].Key || media.rows[1].Key != tracks[0].Key {
			t.Fatalf("%s: need exact cover owner and visible local fallback: %+v", section, media.rows)
		}
	}
}

func TestFavoritesCoverFollowsScroll(t *testing.T) {
	tracks := make([]domain.Track, 70)
	meta := make(map[domain.TrackKey]domain.TrackUserSummary)
	for i := range tracks {
		key := domain.TrackKey(fmt.Sprintf("local:%d", i))
		tracks[i] = domain.Track{Key: key, SourceID: "local", Available: true, Title: fmt.Sprintf("Song %02d", i), CoverRef: fmt.Sprintf("cover%d.png", i)}
		meta[key] = domain.TrackUserSummary{Liked: true, InLibrary: true}
	}
	media := &viewportProbe{}
	_, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavFavorites, Settings: domain.DefaultSettings(), LibraryAllTracks: tracks, TrackMeta: meta}, media, nil)
	tt.Resize(1140, 820)
	tt.Frame()
	settleTransitions(tt)
	if media.section != domain.NavFavorites || len(media.rows) == 0 || media.rows[0].Key != tracks[0].Key {
		t.Fatal("missing first visible favorite")
	}
	tt.Scroll(mygoui.Point{X: 640, Y: 390}, 0, 2000)
	tt.Frame()
	settleTransitions(tt)
	if len(media.rows) == 0 || len(media.rows) >= 24 || media.anchor != "" || !slices.ContainsFunc(tracks[24:], func(tr domain.Track) bool { return tr.Key == media.rows[0].Key }) {
		t.Fatalf("favorites did not load visible art beyond the initial batch: %+v", media.rows)
	}
}

func TestArtworkViewportLongCollections(t *testing.T) {
	tracks := make([]domain.Track, 80)
	entries := make([]domain.PlaylistEntry, len(tracks))
	for i := range tracks {
		tracks[i] = domain.Track{Key: domain.TrackKey(fmt.Sprintf("local:%d", i)), SourceID: "local", Title: fmt.Sprintf("Song %02d", i), Available: true, CoverRef: fmt.Sprintf("cover%d.png", i)}
		entries[i] = domain.PlaylistEntry{Item: domain.PlaylistItem{ID: int64(i + 1), PlaylistID: 1, TrackKey: tracks[i].Key}, Track: &tracks[i], Available: true}
	}
	for _, section := range []domain.NavSection{domain.NavPlaylists, domain.NavSmartPlaylists, domain.NavTags, domain.NavSearch, domain.NavDiscover} {
		t.Run(string(section), func(t *testing.T) {
			snap := domain.Snapshot{Section: section, Settings: domain.DefaultSettings()}
			switch section {
			case domain.NavPlaylists:
				snap.Playlists = domain.PlaylistsState{Items: []domain.PlaylistSummary{{Playlist: domain.Playlist{ID: 1, Name: "Mix"}, CoverRef: tracks[0].CoverRef, CoverSourceID: "local"}}, SelectedID: 1, Entries: entries}
			case domain.NavSmartPlaylists:
				snap.SmartPlaylists = domain.SmartPlaylistsState{Tracks: tracks, PreviewCount: len(tracks)}
			case domain.NavTags:
				snap.Tags = domain.TagsState{All: []domain.TagWithCount{{Tag: domain.Tag{ID: 1, Name: "Test"}, ShortName: "Test"}}, Tracks: tracks}
			case domain.NavSearch:
				snap.Search = domain.SearchState{Query: "Song", Kind: domain.CatalogTrack, Tracks: tracks}
			case domain.NavDiscover:
				snap.Plugins = []domain.PluginInfo{{Loaded: true, Enabled: true, Manifest: domain.PluginManifest{ID: "demo", Name: "Demo", Capabilities: []domain.PluginCapability{domain.CapBrowse}}}}
				snap.Discover = domain.DiscoverState{SourceID: "demo", Page: domain.BrowsePage{Tracks: tracks}}
			}
			media := &viewportProbe{}
			_, _, tt := newTestShellWithMedia(snap, media, nil)
			tt.Resize(1240, 900)
			tt.Frame()
			settleTransitions(tt)
			if media.section != section || !slices.ContainsFunc(media.rows, func(tr domain.Track) bool { return tr.CoverRef == tracks[0].CoverRef }) {
				t.Fatalf("first image not requested: %v", tt.Texts())
			}
			before := media.calls
			tt.Scroll(mygoui.Point{X: 680, Y: 430}, 0, 2300)
			tt.Frame()
			settleTransitions(tt)
			if media.calls == before || media.anchor != "" || len(media.rows) >= 24 || !slices.ContainsFunc(media.rows, func(tr domain.Track) bool { return slices.Contains(tracks[24:], tr) }) {
				t.Fatalf("expected visible tracks beyond startup batch, got %d rows: %v", len(media.rows), tt.Texts())
			}
			if slices.ContainsFunc(media.rows, func(tr domain.Track) bool { return tr.CoverRef == tracks[0].CoverRef }) != (section == domain.NavPlaylists) {
				t.Fatal("only the playlist header should retain the first cover")
			}
		})
	}
}

func TestArtworkViewportOverlayAndSidebar(t *testing.T) {
	library := domain.Track{Key: "local:a", SourceID: "local", Title: "Library song", Available: true, CoverRef: "art.jpg"}
	playlist := domain.PlaylistSummary{Playlist: domain.Playlist{ID: 1, Name: "Mix"}, CoverSourceID: "demo", CoverRef: "https://example.invalid/mix.png"}
	media := &viewportProbe{}
	state, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavLibrary, Settings: domain.DefaultSettings(), LibraryTracks: []domain.Track{library}, Playlists: domain.PlaylistsState{Items: []domain.PlaylistSummary{playlist}}}, media, nil)
	tt.Resize(1240, 1000)
	checkLibrary := func() {
		t.Helper()
		tt.Frame()
		settleTransitions(tt)
		if media.anchor != library.Key || len(media.rows) != 2 || media.rows[0].Key != library.Key || media.rows[1].SourceID != playlist.CoverSourceID || media.rows[1].CoverRef != playlist.CoverRef {
			t.Fatalf("library and sidebar not scheduled together: %v", media.rows)
		}
	}
	checkLibrary()
	album := domain.CatalogCollection{ID: "album", Title: "Album", SourceID: "demo", CoverURL: "https://example.invalid/album.png"}
	track := domain.Track{Key: "demo:b", Title: "Album song", Available: true, CoverRef: "https://example.invalid/b.png"}
	state.Discover.Collection = &domain.CollectionPage{Collection: album, Tracks: []domain.Track{track}}
	tt.Frame()
	settleTransitions(tt)
	if media.anchor != "" || len(media.rows) != 3 || media.rows[0].CoverRef != album.CoverURL || media.rows[1].Key != track.Key || media.rows[1].SourceID != album.SourceID || media.rows[2].CoverRef != playlist.CoverRef {
		t.Fatalf("unexpected overlay batch: %v", media.rows)
	}
	state.Discover.Collection = nil
	checkLibrary()
	before := media.calls
	checkLibrary()
	if media.calls != before {
		t.Fatal("stable frames restarted the artwork request")
	}
}

func TestArtworkViewportSearchResults(t *testing.T) {
	media := &viewportProbe{stubWallpaperMedia: stubWallpaperMedia{bitmaps: make(map[string]*mygoui.Bitmap)}}
	var query string
	st, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavSearch, Settings: domain.DefaultSettings()}, media, func(a domain.Action) {
		switch a.Kind {
		case domain.ActionRunSearch:
			query = a.StringValue
		case domain.ActionPlayTrackList:
			t.Fatal("search started playback")
		}
	})
	tt.Resize(1240, 900)
	settleTransitions(tt)
	if err := tt.Click("搜索关键词"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Song")
	tt.Key(0, mygoui.KeyEnter)
	if query != "Song" {
		t.Fatalf("unexpected query %q", query)
	}
	local := domain.Track{Key: "local:song", SourceID: "local", Title: "Local Song", Available: true}
	album := domain.CatalogCollection{ID: "abc", Title: "Album", CoverURL: "https://example.invalid/abc.png"}
	st.Search = domain.SearchState{Query: query, Kind: domain.CatalogTrack, Tracks: []domain.Track{local}, Collections: []domain.CatalogCollection{album}, SourceID: "demo"}
	tt.Frame()
	settleTransitions(tt)
	if len(media.rows) != 2 || media.rows[0].SourceID != "demo" || media.rows[0].CoverRef != album.CoverURL || media.rows[1] != local {
		t.Fatalf("expected album and local fallback: %+v", media.rows)
	}
	st.Search.Tracks[0].CoverRef = "song.jpg"
	tt.refresh()
	tt.Frame()
	if len(media.rows) != 2 || media.rows[1].CoverRef != "song.jpg" {
		t.Fatal("new artwork not requested")
	}
	media.bitmaps["song.jpg"] = solidBitmap(color.RGBA{R: 224, G: 66, B: 56, A: 255})
	tt.refresh()
	tt.Frame()
	settleTransitions(tt)
	if r, ok := tt.Find(local.Title); !ok || countPixelsIn(tt.Image(), int(r.X)-48, int(r.Y)-5, 36, 42, isCoverRed) < 300 {
		t.Fatal("new artwork not drawn without playback")
	}
	st.Search.SourceID = "second"
	tt.Frame()
	if len(media.rows) != 2 || media.rows[0].SourceID != "second" {
		t.Fatal("same album URL kept the wrong provider")
	}
	st.Search = domain.SearchState{}
	tt.Frame()
	settleTransitions(tt)
	if len(media.rows) != 0 {
		t.Fatal("cleared search kept stale requests")
	}
}

func TestArtworkViewportSidebarScroll(t *testing.T) {
	items := make([]domain.PlaylistSummary, 70)
	for i := range items {
		items[i] = domain.PlaylistSummary{Playlist: domain.Playlist{ID: int64(i + 1), Name: fmt.Sprintf("Mix %d", i)}, CoverRef: fmt.Sprintf("mix%d.jpg", i), CoverSourceID: "local"}
	}
	media := &viewportProbe{}
	_, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavLibrary, Settings: domain.DefaultSettings(), LibraryTracks: []domain.Track{{Key: "local:a", SourceID: "local", Title: "Song", Available: true}}, Playlists: domain.PlaylistsState{Items: items}}, media, nil)
	tt.Resize(1240, 900)
	tt.Frame()
	settleTransitions(tt)
	if len(media.rows) < 2 || media.rows[1].CoverRef != items[0].CoverRef {
		t.Fatal("missing first sidebar cover")
	}
	tt.Scroll(mygoui.Point{X: 110, Y: 600}, 0, 1750)
	tt.Frame()
	settleTransitions(tt)
	if media.anchor != "local:a" || len(media.rows) < 2 || len(media.rows) >= len(items) || !slices.ContainsFunc(items[24:], func(pl domain.PlaylistSummary) bool { return pl.CoverRef == media.rows[1].CoverRef }) {
		t.Fatalf("sidebar scroll lost anchor or failed to request later covers: %v", media.rows)
	}
}

func TestShellNowPlayingWallpaperIsolatesWorkspace(t *testing.T) {
	settings := domain.DefaultSettings()
	settings.ThemeMode = domain.ThemeModeDark
	settings.Wallpaper.DarkID = "blue.png"
	settings.Wallpaper.ApplyToNowPlaying = true
	settings.Wallpaper.ScrimOpacity = 0.11
	tracks := make([]domain.Track, 80)
	for i := range tracks {
		tracks[i] = domain.Track{Key: domain.TrackKey(fmt.Sprintf("local:%d", i)), Title: fmt.Sprintf("Song %d", i), Available: true}
	}
	media := &viewportProbe{stubWallpaperMedia: stubWallpaperMedia{bitmaps: map[string]*mygoui.Bitmap{
		"blue.png": solidBitmap(color.RGBA{G: 80, B: 255, A: 255}),
	}}}
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section: domain.NavLibrary, Settings: settings, LibraryTracks: tracks,
		Playback: domain.PlaybackSnapshot{Status: domain.PlaybackPaused, Current: &tracks[0], Queue: tracks[:2]},
	}, media, nil)
	tt.Resize(1240, 900)
	settleTransitions(tt)
	shell.libraryList.ScrollTo(40, style.Start)
	tt.Frame()
	tt.Frame()
	if media.anchor != tracks[40].Key {
		t.Fatalf("initial anchor = %q", media.anchor)
	}
	state.QueueOpen = true
	tt.Frame()
	settleTransitions(tt)
	if err := tt.Click("打开播放页"); err != nil {
		t.Fatal(err)
	}
	settleTransitions(tt)
	if !state.NowPlayingOpen || !tt.HasText("Now Playing") {
		t.Fatal("missing Now Playing foreground")
	}
	// The margins should show the same tinted wallpaper, even over the
	// sidebar, queue drawer and mini player, without their directional veils.
	img := tt.Image()
	left, right, bottom := img.RGBAAt(10, 320), img.RGBAAt(1230, 320), img.RGBAAt(1230, 890)
	if int(left.B)-int(left.R) < 80 || left != right || left != bottom {
		t.Fatalf("wallpaper obscured: sidebar=%+v queue=%+v player=%+v", left, right, bottom)
	}
	if media.anchor != tracks[40].Key {
		t.Fatalf("hidden library changed anchor to %q", media.anchor)
	}
	state.Settings.Wallpaper.ApplyToNowPlaying = false
	tt.Frame()
	settleTransitions(tt)
	if tt.Image().RGBAAt(10, 320) == left {
		t.Fatal("turning off wallpaper sync did not restore the independent background")
	}
	tt.Key(0, mygoui.KeyEscape)
	settleTransitions(tt)
	if state.NowPlayingOpen || !state.QueueOpen || !tt.HasText("播放队列") {
		t.Fatal("closing Now Playing did not restore the queue")
	}
	tt.Key(0, mygoui.KeyEscape)
	settleTransitions(tt)
	tt.Frame()
	if first, _ := shell.libraryList.Visible(); first != 40 || media.anchor != tracks[40].Key {
		t.Fatalf("lost library position: first=%d anchor=%q", first, media.anchor)
	}
}
