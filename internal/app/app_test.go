package app

import (
	"context"
	"errors"
	"sync"
	"testing"

	"musicforev/internal/domain"
)

type stubRepo struct {
	mu    sync.Mutex
	saved []domain.AppSettings
	err   error
}

func (r *stubRepo) SaveSettings(_ context.Context, s domain.AppSettings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	r.saved = append(r.saved, s)
	return nil
}

func TestControllerDispatchAndAsyncSave(t *testing.T) {
	repo := &stubRepo{}
	var hookedMode domain.ThemeMode
	ctrl := New(Options{
		Settings:        domain.DefaultSettings(),
		InitialWarnings: []string{"已自动补全默认配置"},
		Repo:            repo,
		OnThemeModeChanged: func(mode domain.ThemeMode) {
			hookedMode = mode
		},
	})

	if snap := ctrl.Snapshot(); snap.StatusNotice == "" || !ctrl.CloseShouldHide() {
		t.Fatalf("unexpected initial snapshot: %+v", snap)
	}
	ctrl.Dispatch(domain.Action{Kind: domain.ActionDismissNotice})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionToggleNowPlaying})
	if !ctrl.Snapshot().NowPlayingOpen {
		t.Fatal("expected now playing overlay to open")
	}
	ctrl.Dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSettings})
	snap := ctrl.Snapshot()
	if snap.Section != domain.NavSettings || snap.NowPlayingOpen {
		t.Fatalf("navigation should switch section and dismiss overlay: %+v", snap)
	}
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeDark})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetCloseAction, CloseAction: domain.CloseActionQuit})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetFluidInMain, BoolValue: true})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetReducedMotion, BoolValue: true})
	ctrl.Close()

	if hookedMode != domain.ThemeModeDark {
		t.Fatalf("theme hook got %q, want dark", hookedMode)
	}
	if ctrl.CloseShouldHide() {
		t.Fatal("expected CloseShouldHide=false after setting quit")
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if len(repo.saved) == 0 {
		t.Fatal("expected at least one persisted snapshot")
	}
	last := repo.saved[len(repo.saved)-1]
	if last.ThemeMode != domain.ThemeModeDark || last.CloseAction != domain.CloseActionQuit || !last.FluidInMainWindow || !last.ReducedMotion {
		t.Fatalf("unexpected final saved settings: %+v", last)
	}
}

func TestControllerReportsSaveFailure(t *testing.T) {
	repo := &stubRepo{err: errors.New("disk full")}
	ctrl := New(Options{
		Settings: domain.DefaultSettings(),
		Repo:     repo,
	})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeSystem})
	ctrl.Close()

	if notice := ctrl.Snapshot().StatusNotice; notice == "" {
		t.Fatal("expected non-empty status notice when save fails")
	}
}

func TestControllerWallpaperBindingsAndCleanup(t *testing.T) {
	repo := &stubRepo{}
	initial := domain.DefaultSettings()
	initial.Wallpaper.LightID = "missing.png"

	var pickedSlot domain.WallpaperSlot
	var deletedID string
	syncCalls := 0
	ctrl := New(Options{
		Settings: initial,
		Repo:     repo,
	})
	if ctrl.Snapshot().Settings.Wallpaper.LightID != "" {
		t.Fatal("expected missing wallpaper binding to be pruned at startup")
	}
	ctrl.SetHooks(Hooks{
		OnPickWallpaper:   func(slot domain.WallpaperSlot) { pickedSlot = slot },
		OnDeleteWallpaper: func(id string) { deletedID = id },
		OnAppearanceSync:  func() { syncCalls++ },
	})

	ctrl.Dispatch(domain.Action{Kind: domain.ActionPickWallpaper, WallpaperSlot: domain.WallpaperSlotDark})
	if pickedSlot != domain.WallpaperSlotDark {
		t.Fatalf("pickedSlot = %q, want dark", pickedSlot)
	}

	lightItem := domain.WallpaperItem{ID: "light1.png", Name: "paper", Kind: domain.WallpaperKindImage}
	darkItem := domain.WallpaperItem{ID: "dark1.mp4", Name: "night", Kind: domain.WallpaperKindVideo}
	ctrl.ApplyWallpaperImported(domain.WallpaperSlotLight, lightItem, []domain.WallpaperItem{lightItem, darkItem})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSelectWallpaper, WallpaperSlot: domain.WallpaperSlotDark, StringValue: darkItem.ID})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetWallpaperFit, WallpaperFit: domain.WallpaperFitContain})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetWallpaperAnchor, FloatX: 0.5, FloatY: 0})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetWallpaperScrim, FloatValue: 0.42})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetWallpaperBlur, FloatValue: 14})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetWallpaperOverlay, BoolValue: true})

	wp := ctrl.Snapshot().Settings.Wallpaper
	if wp.LightID != "light1.png" || wp.DarkID != "dark1.mp4" || wp.Fit != domain.WallpaperFitContain || wp.AnchorY != 0 || wp.ScrimOpacity != 0.42 || wp.Blur != 14 || !wp.ApplyToNowPlaying {
		t.Fatalf("unexpected wallpaper settings: %+v", wp)
	}
	if syncCalls < 2 {
		t.Fatalf("expected appearance sync hook calls, got %d", syncCalls)
	}

	ctrl.Dispatch(domain.Action{Kind: domain.ActionDeleteWallpaper, StringValue: darkItem.ID})
	if deletedID != darkItem.ID {
		t.Fatalf("deletedID = %q, want %q", deletedID, darkItem.ID)
	}
	ctrl.ClearWallpaperBindings(darkItem.ID)
	ctrl.ApplyWallpaperDeleted([]domain.WallpaperItem{lightItem})
	if ctrl.Snapshot().Settings.Wallpaper.DarkID != "" || len(ctrl.Snapshot().Wallpapers) != 1 {
		t.Fatalf("unexpected state after delete: %+v", ctrl.Snapshot())
	}
	ctrl.Close()
}

func TestControllerAutoUpdatePreference(t *testing.T) {
	repo := &stubRepo{}
	ctrl := New(Options{Settings: domain.DefaultSettings(), Repo: repo})
	var changes []bool
	ctrl.SetHooks(Hooks{OnAutoUpdateChecks: func(enabled bool) { changes = append(changes, enabled) }})
	for _, enabled := range []bool{true, false, false, true, false} {
		ctrl.Dispatch(domain.Action{Kind: domain.ActionSetAutoUpdateChecks, BoolValue: enabled})
	}
	ctrl.Close()
	if len(changes) != 3 || changes[0] || !changes[1] || changes[2] {
		t.Fatalf("unexpected scheduler transitions: %v", changes)
	}
	if len(repo.saved) == 0 || !repo.saved[len(repo.saved)-1].DisableAutoUpdateChecks {
		t.Fatal("automatic check opt-out not persisted")
	}
}

func TestControllerUpdateFlowGuards(t *testing.T) {
	repo := &stubRepo{}
	var checks, installs, relaunches int
	ctrl := New(Options{
		Settings: domain.DefaultSettings(),
		Repo:     repo,
	})
	ctrl.SetHooks(Hooks{
		OnCheckUpdate:    func() { checks++ },
		OnInstallUpdate:  func() { installs++ },
		OnRelaunchUpdate: func() { relaunches++ },
	})
	ctrl.SetUpdateState(domain.UpdateState{CurrentVersion: "0.1.0"})

	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetAutoPauseOnDeviceLost, BoolValue: false})
	if ctrl.Snapshot().Settings.AutoPauseOnDeviceLost {
		t.Fatal("expected auto pause disabled after dispatch")
	}

	ctrl.Dispatch(domain.Action{Kind: domain.ActionCheckUpdate})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionCheckUpdate})
	if checks != 1 {
		t.Fatalf("expected one check while another is in flight, got %d", checks)
	}
	if upd := ctrl.Snapshot().Update; !upd.Checking || upd.Checked || upd.CurrentVersion != "0.1.0" {
		t.Fatalf("unexpected checking state: %+v", upd)
	}

	ctrl.SetUpdateState(domain.UpdateState{
		CurrentVersion: "0.1.0",
		Checked:        true,
		Available:      &domain.UpdateInfo{Version: "0.2.0"},
	})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionInstallUpdate})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionInstallUpdate})
	if installs != 1 {
		t.Fatalf("expected one install while downloading, got %d", installs)
	}
	if !ctrl.Snapshot().Update.Downloading {
		t.Fatal("expected downloading state after install dispatch")
	}

	ctrl.Dispatch(domain.Action{Kind: domain.ActionRelaunchUpdate})
	if relaunches != 0 {
		t.Fatal("relaunch must wait until the update is staged")
	}
	ctrl.SetUpdateState(domain.UpdateState{CurrentVersion: "0.1.0", Installed: true})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionCheckUpdate})
	if checks != 1 || !ctrl.UpdateState().Installed {
		t.Fatal("checking must not discard a staged update")
	}
	ctrl.Dispatch(domain.Action{Kind: domain.ActionRelaunchUpdate})
	if relaunches != 1 {
		t.Fatalf("expected relaunch dispatch once installed, got %d", relaunches)
	}
	ctrl.Close()
}

func TestControllerPlaybackLibraryAndCacheActions(t *testing.T) {
	repo := &stubRepo{}
	var (
		forwarded []domain.Action
		removed   string
		rescanCnt int
		cacheCap  int64
		cleared   bool
	)
	ctrl := New(Options{
		Settings: domain.DefaultSettings(),
		Repo:     repo,
	})
	ctrl.SetHooks(Hooks{
		OnRescanLocal:       func() { rescanCnt++ },
		OnRemoveLocalFolder: func(f string) { removed = f },
		OnPlaybackAction:    func(a domain.Action) { forwarded = append(forwarded, a) },
		OnCacheMaxBytes:     func(v int64) { cacheCap = v },
		OnClearAudioCache:   func() { cleared = true },
	})

	if !ctrl.AddLocalFolder(`D:\Music`) {
		t.Fatal("expected folder addition to succeed")
	}
	if ctrl.AddLocalFolder(`d:\music\`) {
		t.Fatal("expected case-insensitive duplicate folder to be ignored")
	}
	ctrl.Dispatch(domain.Action{Kind: domain.ActionToggleQueueDrawer})
	if !ctrl.Snapshot().QueueOpen {
		t.Fatal("expected queue drawer open")
	}
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetPlaybackSpeed, FloatValue: 1.5})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionTogglePreservesPitch})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetCrossfadeEnabled, BoolValue: true})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetCrossfadeSec, FloatValue: 4.0})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionTogglePlayPause})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionSetCacheMaxBytes, Int64Value: 4 * 1024 * 1024 * 1024})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionClearAudioCache})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionRescanLocal})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionRemoveLocalFolder, StringValue: `D:\Music`})
	ctrl.Close()

	snap := ctrl.Snapshot()
	if snap.Settings.PlaybackSpeed != 1.5 || snap.Settings.PreservesPitch || !snap.Settings.CrossfadeEnabled || snap.Settings.CrossfadeSec != 4.0 {
		t.Fatalf("unexpected persisted playback prefs: %+v", snap.Settings)
	}
	if len(snap.Settings.LocalFolders) != 0 || removed != `D:\Music` || rescanCnt != 1 {
		t.Fatalf("unexpected local folder handling: folders=%v removed=%q rescans=%d", snap.Settings.LocalFolders, removed, rescanCnt)
	}
	if cacheCap != 4*1024*1024*1024 || !cleared {
		t.Fatalf("unexpected cache hooks: cap=%d cleared=%v", cacheCap, cleared)
	}
	if len(forwarded) != 5 {
		t.Fatalf("expected 5 forwarded playback actions, got %d (%+v)", len(forwarded), forwarded)
	}
}

func TestPatchLibraryTrackCoverUpdatesBothSnapshots(t *testing.T) {
	ctrl := New(Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	ctrl.SetLibraryTracks([]domain.Track{
		{Key: "local:a", Title: "A"},
		{Key: "local:b", Title: "B"},
	})
	ctrl.SetLibraryAllTracks([]domain.Track{
		{Key: "local:a", Title: "A"},
		{Key: "local:b", Title: "B"},
	})

	ctrl.PatchLibraryTrackCover("local:a", "resolved.jpg")

	snap := ctrl.Snapshot()
	for _, tracks := range [][]domain.Track{snap.LibraryTracks, snap.LibraryAllTracks} {
		if len(tracks) != 2 {
			t.Fatalf("unexpected track count: %+v", tracks)
		}
		if tracks[0].CoverRef != "resolved.jpg" || tracks[1].CoverRef != "" {
			t.Fatalf("cover patch hit wrong rows: %+v", tracks)
		}
	}
}

func TestControllerSectionShownHookFiresWhenPageBecomesVisible(t *testing.T) {
	ctrl := New(Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	var shown []domain.NavSection
	ctrl.SetHooks(Hooks{OnSectionShown: func(section domain.NavSection) {
		shown = append(shown, section)
	}})

	ctrl.Dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavLibrary})
	if len(shown) != 1 || shown[0] != domain.NavLibrary {
		t.Fatalf("first navigation should re-warm the library, got %v", shown)
	}

	// Clicking the already-active section must not queue another prefetch pass.
	ctrl.Dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavLibrary})
	if len(shown) != 1 {
		t.Fatalf("same-section navigation should not re-warm, got %v", shown)
	}

	ctrl.Dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavDiscover})
	if len(shown) != 2 || shown[1] != domain.NavDiscover {
		t.Fatalf("section change should re-warm the destination, got %v", shown)
	}

	// Closing a collection overlay shows the section underneath again.
	ctrl.SetDiscover(domain.DiscoverState{Collection: &domain.CollectionPage{}})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionCloseCollection})
	if len(shown) != 3 || shown[2] != domain.NavDiscover {
		t.Fatalf("closing a collection should re-warm the visible section, got %v", shown)
	}

	// Navigating to the same section while the overlay is open also reveals it.
	ctrl.SetDiscover(domain.DiscoverState{Collection: &domain.CollectionPage{}})
	ctrl.Dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavDiscover})
	if len(shown) != 4 || shown[3] != domain.NavDiscover {
		t.Fatalf("navigation closing the overlay should re-warm, got %v", shown)
	}
}

func TestDiscoverSnapshotSharesOnlyReadOnlyPages(t *testing.T) {
	ctrl := New(Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	page := &domain.CollectionPage{Tracks: []domain.Track{{Title: "A"}}, HotTracks: []domain.Track{{Title: "B"}}, Albums: []domain.CatalogCollection{{Title: "C"}}}
	ctrl.SetDiscover(domain.DiscoverState{Collection: page})
	page.Tracks[0].Title = "mutated"
	view := ctrl.ViewSnapshot().Discover
	detached := ctrl.Snapshot().Discover.Collection
	detached.Albums[0].Title = "x"
	detached.HotTracks[0].Title = "y"
	view.CollectionBusy = true
	ctrl.SetDiscover(view)
	got := ctrl.ViewSnapshot().Discover.Collection
	if got != view.Collection || got.Tracks[0].Title != "A" || got.Albums[0].Title != "C" || got.HotTracks[0].Title != "B" {
		t.Fatal(got)
	}
}

func TestCollectionBackRestoresPageWithoutRollingBackBrowse(t *testing.T) {
	ctrl := New(Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	var canceled, shown int
	ctrl.SetHooks(Hooks{OnPluginAction: func(a domain.Action) {
		if a.Kind == domain.ActionCloseCollection {
			canceled++
		}
	}, OnSectionShown: func(domain.NavSection) { shown++ }})
	artist := domain.CatalogCollection{ID: "artist", SourceID: "src", Kind: domain.CatalogArtist}
	album := domain.CatalogCollection{ID: "album", SourceID: "src", Kind: domain.CatalogAlbum}
	ctrl.SetDiscover(domain.DiscoverState{Collection: &domain.CollectionPage{Collection: artist, Page: 4, HasMore: true, Tracks: []domain.Track{{Title: "original"}}}, CollectionError: "timeout"})
	parent := ctrl.ViewSnapshot().Discover.Collection
	pos := domain.CollectionPosition{Tab: "tracks", Query: "Song", Order: "title", OffsetY: 650}
	ctrl.BeginCollection(album, pos)
	failed := ctrl.ViewSnapshot().Discover
	failed.CollectionBusy, failed.CollectionError = false, "offline"
	ctrl.SetDiscover(failed)
	ctrl.BeginCollection(album, domain.CollectionPosition{}) // Retry is not another history entry.
	d := ctrl.ViewSnapshot().Discover
	d.Page.Title = "refreshed in background"
	d.Collection, d.CollectionBusy, d.CollectionReq = &domain.CollectionPage{Collection: album, Page: 1}, true, nil
	ctrl.SetDiscover(d)
	child := ctrl.ViewSnapshot().Discover.Collection
	ctrl.BeginCollection(artist, domain.CollectionPosition{OffsetY: 42})
	back := func() domain.DiscoverState {
		ctrl.Dispatch(domain.Action{Kind: domain.ActionCloseCollection})
		return ctrl.ViewSnapshot().Discover
	}
	if got := back(); got.Collection != child || got.CollectionBusy || got.CollectionReq != nil || got.CollectionResume.OffsetY != 42 {
		t.Fatalf("did not cancel pending child or left canceled pagination busy: %+v", got)
	}
	if got := back(); got.Collection != parent || got.CollectionResume != pos || got.CollectionError != "timeout" || got.Page.Title != "refreshed in background" || shown != 0 || canceled != 2 {
		t.Fatalf("incorrect parent: %+v, shown=%d canceled=%d", got, shown, canceled)
	}
	if got := back(); got.Collection != nil || got.CollectionResume != (domain.CollectionPosition{}) || shown != 1 {
		t.Fatalf("did not return to underlying section: %+v", got)
	}
}

func TestCollectionHistoryBoundedAndCleared(t *testing.T) {
	ctrl := New(Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	for i := 0; i < collectionHistoryLimit+3; i++ {
		ctrl.SetDiscover(domain.DiscoverState{Collection: &domain.CollectionPage{Page: i + 1}})
		ctrl.BeginCollection(domain.CatalogCollection{ID: "child"}, domain.CollectionPosition{})
	}
	if len(ctrl.collectionHistory) != collectionHistoryLimit || ctrl.collectionHistory[0].page.Page != 4 {
		t.Fatal("expected only recent pages to be retained")
	}
	ctrl.Dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSearch})
	if len(ctrl.collectionHistory) != 0 || ctrl.ViewSnapshot().Discover.CollectionReq != nil {
		t.Fatal("navigation retained history")
	}
	ctrl.SetDiscover(domain.DiscoverState{Collection: &domain.CollectionPage{Page: 1}})
	ctrl.BeginCollection(domain.CatalogCollection{ID: "child"}, domain.CollectionPosition{})
	ctrl.SetDiscover(domain.DiscoverState{})
	if len(ctrl.collectionHistory) != 0 {
		t.Fatal("source reset retained history")
	}
}
