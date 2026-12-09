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
