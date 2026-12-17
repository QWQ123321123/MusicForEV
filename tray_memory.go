package main

import (
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"time"

	"github.com/egoist/mygo/audio"
	"musicforev/internal/domain"
)

// Both one-shot timers belong to the window thread. Showing the window
// cancels only the tray job; resuming playback cancels only the stop job.
type idleReclaimer struct {
	tray, stop reclaimTimer
	played     bool
	last       time.Time
	post       func(func())
	snapshot   func() domain.Snapshot
	pressure   func() bool
	release    func()
}

func newIdleReclaimer(post func(func()), snapshot func() domain.Snapshot) idleReclaimer {
	return idleReclaimer{post: post, snapshot: snapshot, pressure: heapPressure, release: debug.FreeOSMemory}
}

func (r *idleReclaimer) cancel() {
	r.tray.cancel()
	r.stop.cancel()
	r.played = false
}

func (r *idleReclaimer) onHide(releaseCatalog func() bool) {
	r.tray.schedule(5*time.Second, r.post, func() {
		// The hidden catalog can be released even while playing or on cooldown.
		// If a stop is pending, leave collection to its later device check.
		if releaseCatalog() && r.stop.timer == nil {
			r.reclaim(r.snapshot())
		}
	})
}

func (r *idleReclaimer) onPlayback(status domain.PlaybackStatus) {
	if status != domain.PlaybackStopped {
		if r.stop.timer != nil {
			r.stop.cancel()
		}
		if status == domain.PlaybackPlaying {
			r.played = true
		}
		return
	}
	// Ignore startup, restored sessions and repeated stopped notifications.
	if !r.played {
		return
	}
	r.played = false
	// MyGo keeps the idle device open for five seconds. Give it time to
	// drain, then check the published state again without copying the queue.
	r.stop.schedule(6*time.Second, r.post, func() {
		s := r.snapshot()
		if s.Playback.Status == domain.PlaybackStopped && audio.OutputRate() == 0 {
			r.reclaim(s)
		}
	})
}

func (r *idleReclaimer) reclaim(s domain.Snapshot) {
	if time.Since(r.last) < time.Minute || !reclaimIdle(s) || !r.pressure() {
		return
	}
	r.last = time.Now()
	go r.release()
}

type reclaimTimer struct {
	timer      *time.Timer
	generation uint64
}

func (r *reclaimTimer) cancel() {
	r.generation++
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func (r *reclaimTimer) schedule(delay time.Duration, post func(func()), run func()) {
	r.cancel()
	gen := r.generation
	r.timer = time.AfterFunc(delay, func() {
		post(func() {
			if gen != r.generation {
				return
			}
			r.timer = nil
			run()
		})
	})
}

func reclaimIdle(s domain.Snapshot) bool {
	return s.Playback.Status != domain.PlaybackPlaying && s.Playback.Status != domain.PlaybackLoading &&
		!s.LibraryLoading && !s.LibraryBusy && !s.LibraryFiltering && !s.WallpaperBusy &&
		s.CoverProgress == "" && !s.LyricsBusy && !s.Search.Busy && !s.Discover.Busy && !s.Discover.CollectionBusy &&
		!s.Market.Busy && s.Market.DownloadingID == "" && !s.Market.Community.Busy && s.Market.Community.InstallingRef == "" &&
		!s.Update.Checking && !s.Update.Downloading &&
		!slices.ContainsFunc(s.Downloads, domain.DownloadRecord.IsActive)
}

// Unreleased free spans and growth since the last mark are a pressure
// heuristic, not a count of reclaimable bytes. Skip quiet, small heaps.
func heapPressure() bool {
	samples := []metrics.Sample{
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/gc/heap/live:bytes"},
	}
	metrics.Read(samples)
	free, objects, live := samples[0].Value.Uint64(), samples[1].Value.Uint64(), samples[2].Value.Uint64()
	return free+(objects-min(objects, live)) >= 4<<20
}
