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
