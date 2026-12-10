package stats

import (
	"sync"
	"time"

	"musicforev/internal/domain"
)

const (
	maxTickDelta       = 5 * time.Second
	minRecordedMS      = 2000
	shortTrackMS       = 15000
	completeCapMS      = 30000
	skipThresholdMS    = 15000
)

type activeSession struct {
	key         domain.TrackKey
	sourceID    string
	durationMS  int64
	contextType string
	startedAt   time.Time
	listenedMS  int64
	playing     bool
	lastTick    time.Time
}

// Tracker measures actual elapsed listening time incrementally across playback snapshots
// (immune to playhead seeks and laptop sleep jumps) and emits PlayEvents for both library tracks and auditions.
type Tracker struct {
	mu          sync.Mutex
	onEvent     func(domain.PlayEvent)
	contextType string
	cur         *activeSession
}

// NewTracker constructs a Tracker delivering completed/skipped/partial ledger events to onEvent.
func NewTracker(onEvent func(domain.PlayEvent)) *Tracker {
	return &Tracker{onEvent: onEvent}
}

// SetContext labels subsequent playback starts (e.g., "library", "playlist", "smart", "discover", "search").
func (t *Tracker) SetContext(ctxType string) {
	t.mu.Lock()
	t.contextType = ctxType
	t.mu.Unlock()
}

// OnSnapshot updates the tracked active playback delta and returns any finalized PlayEvent (also forwarded to onEvent).
func (t *Tracker) OnSnapshot(pb domain.PlaybackSnapshot, now time.Time) *domain.PlayEvent {
	t.mu.Lock()
	var emitted *domain.PlayEvent
	isPlaying := pb.Status == domain.PlaybackPlaying && pb.Current != nil && pb.Current.Key != ""

	var key domain.TrackKey
	if pb.Current != nil {
		key = pb.Current.Key
	}

	if t.cur != nil {
		if t.cur.playing {
			t.accumulateLocked(now)
		}
		switch {
		case pb.Current == nil || key != t.cur.key:
			// Track changed or queue cleared: finalize previous session.
			manual := pb.Status != domain.PlaybackStopped || pb.Current != nil
			emitted = t.finishLocked(now, manual)
		case pb.Status == domain.PlaybackStopped:
			naturalEnd := pb.DurationMS > 0 && pb.PositionMS >= pb.DurationMS-500
			emitted = t.finishLocked(now, !naturalEnd)
		default:
			if pb.DurationMS > 0 {
				t.cur.durationMS = pb.DurationMS
			}
			t.cur.playing = isPlaying
			if isPlaying {
				t.cur.lastTick = now
			}
		}
	}

	if t.cur == nil && isPlaying {
		dur := pb.DurationMS
		if dur <= 0 {
			dur = pb.Current.DurationMS
		}
		t.cur = &activeSession{
			key:         pb.Current.Key,
			sourceID:    pb.Current.SourceID,
			durationMS:  max(dur, 0),
			contextType: t.contextType,
			startedAt:   now,
			playing:     true,
			lastTick:    now,
		}
	}
	cb := t.onEvent
	t.mu.Unlock()

	if emitted != nil && cb != nil {
		cb(*emitted)
	}
	return emitted
}

// Flush finalizes any active session (e.g., during application quit).
func (t *Tracker) Flush(now time.Time) *domain.PlayEvent {
	t.mu.Lock()
	var emitted *domain.PlayEvent
	if t.cur != nil {
		if t.cur.playing {
			t.accumulateLocked(now)
		}
		emitted = t.finishLocked(now, false)
	}
	cb := t.onEvent
	t.mu.Unlock()

	if emitted != nil && cb != nil {
		cb(*emitted)
	}
	return emitted
}

func (t *Tracker) accumulateLocked(now time.Time) {
	if t.cur == nil || !now.After(t.cur.lastTick) {
		return
	}
	delta := now.Sub(t.cur.lastTick)
	if delta > maxTickDelta {
		delta = maxTickDelta
	}
	t.cur.listenedMS += delta.Milliseconds()
	t.cur.lastTick = now
}

func (t *Tracker) finishLocked(endedAt time.Time, switchedAway bool) *domain.PlayEvent {
	s := t.cur
	t.cur = nil
	if s == nil || s.listenedMS <= 0 {
		return nil
	}
	outcome := ClassifyOutcome(s.listenedMS, s.durationMS, switchedAway)
	if s.listenedMS < minRecordedMS && outcome != domain.PlayOutcomeCompleted {
		return nil
	}
	return &domain.PlayEvent{
		TrackKey:        s.key,
		SourceID:        s.sourceID,
		StartedAt:       s.startedAt,
		EndedAt:         endedAt,
		ListenedMS:      s.listenedMS,
		TrackDurationMS: s.durationMS,
		Outcome:         outcome,
		ContextType:     s.contextType,
	}
}

// ClassifyOutcome implements MusicForEV's effective playback completion heuristic:
// completed at >= min(duration*0.5, 30s) (or >= 80% for tracks shorter than 15s);
// skipped when switched away before 15s; partial otherwise.
func ClassifyOutcome(listenedMS, durationMS int64, switchedAway bool) domain.PlayOutcome {
	if durationMS > 0 {
		var threshold int64
		if durationMS < shortTrackMS {
			threshold = (durationMS * 80) / 100
		} else {
			threshold = min(durationMS/2, completeCapMS)
		}
		if threshold > 0 && listenedMS >= threshold {
			return domain.PlayOutcomeCompleted
		}
	} else if listenedMS >= completeCapMS {
		return domain.PlayOutcomeCompleted
	}
	if switchedAway && listenedMS < skipThresholdMS {
		return domain.PlayOutcomeSkipped
	}
	return domain.PlayOutcomePartial
}
