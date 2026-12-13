package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/app"
	"musicforev/internal/domain"
)

func testUpdateHost(check func(context.Context) (*mygo.Update, error)) *updateHost {
	ctrl := app.New(app.Options{Settings: domain.DefaultSettings()})
	ctrl.SetUpdateState(domain.UpdateState{CurrentVersion: "0.3.3"})
	h := &updateHost{ctrl: ctrl, post: func(fn func()) { fn() }, checkFeed: check}
	ctrl.SetHooks(app.Hooks{OnCheckUpdate: h.Check, OnAutoUpdateChecks: h.SetAutoChecks})
	return h
}

func TestAutomaticUpdateSchedule(t *testing.T) {
	t.Setenv("MYGO_ENV", "production")
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		h := testUpdateHost(func(context.Context) (*mygo.Update, error) {
			switch calls.Add(1) {
			case 1:
				return nil, nil
			case 2:
				return &mygo.Update{Version: "0.4.0", Notes: "新功能"}, nil
			case 3:
				return nil, errors.New("offline")
			default:
				return &mygo.Update{Version: "0.4.1"}, nil
			}
		})
		defer h.Close()
		h.SetAutoChecks(true)
		h.SetAutoChecks(true)
		advance := func(d time.Duration) domain.UpdateState {
			time.Sleep(d)
			synctest.Wait()
			return h.ctrl.UpdateState()
		}
		if u := advance(firstUpdateCheck - time.Second); calls.Load() != 0 || u.Checking || u.Checked {
			t.Fatal("unexpected startup check before delay")
		}
		if u := advance(time.Second); calls.Load() != 1 || !u.Checked || u.Available != nil {
			t.Fatalf("unexpected first result: %+v, calls %d", u, calls.Load())
		}
		for wantCalls := int32(2); wantCalls <= 3; wantCalls++ {
			u := advance(updateCheckInterval)
			if calls.Load() != wantCalls || u.Available == nil || u.Available.Version != "0.4.0" || u.Available.Notes != "新功能" || u.Error != "" || u.Downloading || u.Checking {
				t.Fatalf("expected a stable, silent reminder after check %d: %+v", wantCalls, u)
			}
		}
		if u := advance(updateCheckInterval); u.Available == nil || u.Available.Version != "0.4.1" {
			t.Fatal("newer release did not replace reminder")
		}
		h.ctrl.SetUpdateState(domain.UpdateState{Downloading: true})
		advance(updateCheckInterval)
		h.ctrl.SetUpdateState(domain.UpdateState{Installed: true})
		advance(updateCheckInterval)
		h.ctrl.SetUpdateState(domain.UpdateState{})
		h.ctrl.Dispatch(domain.Action{Kind: domain.ActionSetAutoUpdateChecks, BoolValue: false})
		advance(2 * updateCheckInterval)
		if calls.Load() != 4 {
			t.Fatalf("checks continued during installation or after opt-out: %d", calls.Load())
		}
	})
}

func TestUpdateCheckCancellationDropsLateResult(t *testing.T) {
	t.Setenv("MYGO_ENV", "production")
	synctest.Test(t, func(t *testing.T) {
		var canceled int
		h := testUpdateHost(func(ctx context.Context) (*mygo.Update, error) {
			<-ctx.Done()
			canceled++
			return &mygo.Update{Version: "0.4.0"}, nil
		})
		defer h.Close()
		for _, stop := range []func(){func() { h.SetAutoChecks(false) }, h.Close} {
			h.SetAutoChecks(true)
			time.Sleep(firstUpdateCheck)
			synctest.Wait()
			stop()
			synctest.Wait()
			if h.ctrl.UpdateState().Available != nil || h.pending != nil {
				t.Fatal("canceled update was published")
			}
		}
		if canceled != 2 {
			t.Fatalf("expected immediate cancellation on disable and close, got %d", canceled)
		}
	})
}

func TestManualUpdateJoinsBackgroundCheck(t *testing.T) {
	t.Setenv("MYGO_ENV", "production")
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		finish := make(chan struct{})
		h := testUpdateHost(func(ctx context.Context) (*mygo.Update, error) {
			calls.Add(1)
			select {
			case <-finish:
				return nil, errors.New("offline")
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		defer h.Close()
		h.SetAutoChecks(true)
		time.Sleep(firstUpdateCheck)
		synctest.Wait()
		if calls.Load() != 1 || h.ctrl.UpdateState().Checking {
			t.Fatal("automatic check must be silent")
		}
		h.ctrl.Dispatch(domain.Action{Kind: domain.ActionCheckUpdate})
		h.SetAutoChecks(false)
		synctest.Wait()
		if !h.ctrl.UpdateState().Checking {
			t.Fatal("opting out canceled a user-initiated check")
		}
		close(finish)
		synctest.Wait()
		if u := h.ctrl.UpdateState(); calls.Load() != 1 || u.Error == "" || u.Checking || !u.Checked {
			t.Fatalf("expected one shared request with a visible manual error: %+v, calls %d", u, calls.Load())
		}
	})
}

func TestUpdateBackupFailureKeepsPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := testUpdateHost(nil)
		defer h.Close()
		up := &mygo.Update{Version: "0.4.0"}
		h.pending = up
		h.beforeInstall = func(context.Context) error { return errors.New("disk full") }
		h.Install()
		synctest.Wait()
		state := h.ctrl.UpdateState()
		if state.Downloading || state.Installed || state.Error == "" || h.pending != up || h.installCancel != nil {
			t.Fatal(state)
		}
	})
}
