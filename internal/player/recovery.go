package player

import (
	"context"
	"time"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

// Only retry opening the stream, never decoding, permissions or user actions.
// The caller's load deadline and cancellation cover all three attempts.
func openWithRetry(ctx context.Context, opener StreamOpener, track domain.Track) (*source.StreamHandle, error) {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h, err := opener.OpenStream(ctx, track)
		if err == nil {
			return h, nil
		}
		_ = h.Close()
		if attempt >= 2 || !source.TemporaryStreamFailure(err) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After((350 * time.Millisecond) << attempt):
		}
	}
}

type sleepState struct {
	mode     domain.SleepMode
	deadline time.Time
	fade     bool
	timer    *time.Timer
}

func (e *Engine) cancelSleepLocked() {
	if e.sleep.timer != nil && e.sleep.timer.Stop() {
		e.wg.Done()
	}
	e.sleep = sleepState{}
}

// SetSleepTimer replaces the previous timer. Boundary modes temporarily
// suppress A-B and repeat without rewriting any saved listening preferences.
func (e *Engine) SetSleepTimer(mode domain.SleepMode, minutes int, fade bool) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	switch mode {
	case domain.SleepMinutes:
		if minutes < 1 || minutes > 1440 {
			e.mu.Unlock()
			return
		}
	case domain.SleepTrack, domain.SleepQueue:
		if len(e.queue.items) == 0 {
			e.mu.Unlock()
			return
		}
	case domain.SleepOff:
	default:
		e.mu.Unlock()
		return
	}
	e.cancelSleepLocked()
	e.sleep.mode = mode
	if mode == domain.SleepMinutes {
		d := time.Duration(minutes) * time.Minute
		e.sleep.deadline = time.Now().Add(d)
		e.sleep.fade = fade
		e.wg.Add(1)
		var timer *time.Timer
		timer = time.AfterFunc(d, func() {
			defer e.wg.Done()
			e.mu.Lock()
			if e.closed || e.sleep.timer != timer {
				e.mu.Unlock()
				return
			}
			e.pauseLocked()
			e.sleep = sleepState{}
			e.applyVolumeLocked()
			snap := e.snapshotLocked()
			e.mu.Unlock()
			e.emitChange(snap)
		})
		e.sleep.timer = timer
	}
	e.applyVolumeLocked()
	e.applyLoopLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()
	e.emitChange(snap)
}

func (e *Engine) sleepAtBoundaryLocked() bool {
	return e.sleep.mode == domain.SleepTrack || e.sleep.mode == domain.SleepQueue
}

func (e *Engine) sleepAtEndLocked() bool {
	if e.sleep.mode != domain.SleepQueue {
		return e.sleep.mode == domain.SleepTrack
	}
	q := e.queue
	if q.shuffle {
		return q.orderPos+1 >= len(q.order)
	}
	return q.index+1 >= len(q.items)
}

// RelinkFailedTrack applies a confirmed library relink only when playback
// is still waiting on that failure. A late result must not interrupt a skip.
func (e *Engine) RelinkFailedTrack(old domain.TrackKey, replacement domain.Track) {
	e.mu.Lock()
	tr, ok := e.queue.Current()
	if e.closed || !ok || e.loadError == "" || tr.Key != old || replacement.Key == "" {
		e.mu.Unlock()
		return
	}
	e.queue.detach(0)
	for i, t := range e.queue.items {
		if t.Key == old {
			e.queue.items[i] = replacement
		}
	}
	backend, snap := e.startTrackLocked(replacement, e.positionMS, 0, 0)
	e.mu.Unlock()
	closeBackendSafe(backend)
	e.emitChange(snap)
}
