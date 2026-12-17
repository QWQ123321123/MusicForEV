package main

import (
	"testing"
	"testing/synctest"
	"time"

	"musicforev/internal/domain"
)

func TestTrayReclaimerCancelsStaleWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posted := make(chan func(), 3)
		r := newIdleReclaimer(func(fn func()) { posted <- fn }, func() domain.Snapshot { return domain.Snapshot{LibraryBusy: true} })
		calls := 0
		hidden := func() bool { calls++; return true }
		r.onHide(hidden)
		time.Sleep(4 * time.Second)
		r.tray.cancel()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if len(posted) != 0 || r.tray.timer != nil {
			t.Fatal("short hide scheduled work")
		}
		r.onHide(hidden)
		stale := <-posted
		r.tray.cancel()
		r.onHide(hidden)
		stale()
		if calls != 0 || r.tray.timer == nil {
			t.Fatal("stale callback affected the new hide")
		}
		(<-posted)()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if calls != 1 || len(posted) != 0 || r.tray.timer != nil || !r.last.IsZero() {
			t.Fatal("busy callback repeated or collected")
		}
	})
}

func TestStopReclaimsOnceAfterPlayback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posted := make(chan func(), 4)
		var snap domain.Snapshot
		snapshots, releases := 0, 0
		r := newIdleReclaimer(func(fn func()) { posted <- fn }, func() domain.Snapshot { snapshots++; return snap })
		r.pressure = func() bool { return true }
		r.release = func() { releases++ }
		notify := func(status domain.PlaybackStatus) {
			snap.Playback.Status = status
			r.onPlayback(status)
		}
		notify(domain.PlaybackPaused)
		notify(domain.PlaybackStopped)
		notify(domain.PlaybackLoading)
		notify(domain.PlaybackStopped)
		if r.stop.timer != nil {
			t.Fatal("restoration or failed load armed a timer")
		}
		notify(domain.PlaybackPlaying)
		notify(domain.PlaybackPlaying)
		notify(domain.PlaybackPaused)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if len(posted) != 0 || snapshots != 0 {
			t.Fatal("progress or pause triggered work")
		}
		notify(domain.PlaybackStopped)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if len(posted) != 0 {
			t.Fatal("reclaimed before audio device drain")
		}
		notify(domain.PlaybackStopped)
		time.Sleep(time.Second)
		synctest.Wait()
		if len(posted) != 1 {
			t.Fatal("duplicate stop postponed or repeated work")
		}
		(<-posted)()
		notify(domain.PlaybackStopped)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if snapshots != 1 || releases != 1 || len(posted) != 0 || r.stop.timer != nil {
			t.Fatalf("snapshots=%d releases=%d", snapshots, releases)
		}
	})
}

func TestStopRechecksStateAndCancelsPostedWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posted := make(chan func(), 2)
		snap := domain.Snapshot{Playback: domain.PlaybackSnapshot{Status: domain.PlaybackStopped}}
		snapshots := 0
		r := newIdleReclaimer(func(fn func()) { posted <- fn }, func() domain.Snapshot { snapshots++; return snap })
		r.pressure = func() bool { return true }
		r.release = func() { t.Error("unexpected collection") }
		stop := func() { r.onPlayback(domain.PlaybackPlaying); r.onPlayback(domain.PlaybackStopped) }
		stop()
		stale := <-posted
		r.onPlayback(domain.PlaybackLoading)
		stop()
		stale()
		if snapshots != 0 || r.stop.timer == nil {
			t.Fatal("stale callback touched a later stop")
		}
		r.onPlayback(domain.PlaybackPlaying)
		time.Sleep(7 * time.Second)
		synctest.Wait()
		if len(posted) != 0 {
			t.Fatal("resume did not cancel stop timer")
		}
		stop()
		snap.Playback.Status = domain.PlaybackPaused
		(<-posted)()
		stop()
		snap.Playback.Status = domain.PlaybackStopped
		snap.LibraryBusy = true
		(<-posted)()
		stop()
		snap.LibraryBusy = false
		r.pressure = func() bool { return false }
		(<-posted)()
		stop()
		stale = <-posted
		r.cancel()
		stale()
		if snapshots != 3 || !r.last.IsZero() {
			t.Fatalf("unexpected work: snapshots=%d last=%v", snapshots, r.last)
		}
	})
}

func TestTrayAndStopShareCooldownNotTimers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posted := make(chan func(), 2)
		snap := domain.Snapshot{Playback: domain.PlaybackSnapshot{Status: domain.PlaybackStopped}}
		r := newIdleReclaimer(func(fn func()) { posted <- fn }, func() domain.Snapshot { return snap })
		releases, catalogs := 0, 0
		r.pressure = func() bool { return true }
		r.release = func() { releases++ }
		hidden := func() bool { catalogs++; return true }
		r.onPlayback(domain.PlaybackPlaying)
		r.onPlayback(domain.PlaybackStopped)
		r.onHide(hidden)
		r.tray.cancel()
		(<-posted)()
		synctest.Wait()
		if releases != 1 || catalogs != 0 {
			t.Fatal("show cancelled the stop or released the visible catalog")
		}
		r.onHide(hidden)
		(<-posted)()
		synctest.Wait()
		if releases != 1 || catalogs != 1 {
			t.Fatal("tray did not respect the shared cooldown or skipped catalog release")
		}
		time.Sleep(time.Minute)
		r.onHide(hidden)
		r.onPlayback(domain.PlaybackPlaying)
		snap.Playback.Status = domain.PlaybackPlaying
		(<-posted)()
		synctest.Wait()
		if releases != 1 || catalogs != 2 {
			t.Fatal("playing should only release the hidden catalog")
		}
		snap.Playback.Status = domain.PlaybackStopped
		r.onHide(hidden)
		(<-posted)()
		synctest.Wait()
		if releases != 2 || catalogs != 3 {
			t.Fatal("tray did not recover after cooldown")
		}
	})
}

func TestTrayDoesNotShortenStopDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posted := make(chan func(), 2)
		r := newIdleReclaimer(func(fn func()) { posted <- fn }, func() domain.Snapshot {
			return domain.Snapshot{Playback: domain.PlaybackSnapshot{Status: domain.PlaybackStopped}}
		})
		r.pressure = func() bool { return true }
		r.release = func() {}
		r.onPlayback(domain.PlaybackPlaying)
		hidden := false
		r.onHide(func() bool { hidden = true; return true })
		time.Sleep(4 * time.Second)
		r.onPlayback(domain.PlaybackStopped)
		(<-posted)()
		if !hidden || !r.last.IsZero() {
			t.Fatal("tray must release catalog but wait for the device check")
		}
		(<-posted)()
		if r.last.IsZero() {
			t.Fatal("pending stop was lost")
		}
	})
}

func TestReclaimIdle(t *testing.T) {
	for _, status := range []domain.PlaybackStatus{domain.PlaybackStopped, domain.PlaybackPaused} {
		if !reclaimIdle(domain.Snapshot{Playback: domain.PlaybackSnapshot{Status: status}, Downloads: []domain.DownloadRecord{{Status: domain.DownloadCompleted}}}) {
			t.Fatalf("idle: %s", status)
		}
	}
	for i, snap := range []domain.Snapshot{
		{Playback: domain.PlaybackSnapshot{Status: domain.PlaybackPlaying}},
		{Playback: domain.PlaybackSnapshot{Status: domain.PlaybackLoading}},
		{LibraryLoading: true}, {LibraryBusy: true}, {LibraryFiltering: true}, {WallpaperBusy: true},
		{CoverProgress: "running"}, {LyricsBusy: true}, {Search: domain.SearchState{Busy: true}},
		{Discover: domain.DiscoverState{Busy: true}}, {Discover: domain.DiscoverState{CollectionBusy: true}},
		{Market: domain.MarketState{Busy: true}}, {Market: domain.MarketState{Community: domain.CommunityState{Busy: true}}},
		{Market: domain.MarketState{DownloadingID: "test"}}, {Market: domain.MarketState{Community: domain.CommunityState{InstallingRef: "test"}}},
		{Update: domain.UpdateState{Checking: true}}, {Update: domain.UpdateState{Downloading: true}},
		{Downloads: []domain.DownloadRecord{{Status: domain.DownloadCompleted}, {Status: domain.DownloadQueued}}},
		{Downloads: []domain.DownloadRecord{{Status: domain.DownloadDownloading}}},
	} {
		if reclaimIdle(snap) {
			t.Errorf("busy case %d considered idle", i)
		}
	}
}
