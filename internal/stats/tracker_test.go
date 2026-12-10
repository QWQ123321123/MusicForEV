package stats

import (
	"testing"
	"time"

	"musicforev/internal/domain"
)

func TestTrackerCountsIncrementalDeltaIgnoringSeeksAndSleep(t *testing.T) {
	t1 := domain.Track{Key: "mock:1", SourceID: "mock", ItemID: "1", Title: "Song A", DurationMS: 200000}
	t2 := domain.Track{Key: "mock:2", SourceID: "mock", ItemID: "2", Title: "Song B", DurationMS: 10000}
	var events []domain.PlayEvent
	tr := NewTracker(func(ev domain.PlayEvent) {
		events = append(events, ev)
	})
	tr.SetContext("discover")
	base := time.Unix(1_700_000_000, 0)

	// Start playing t1 at 0s, advance 4s, seek straight to 190s (must NOT credit 190s!).
	tr.OnSnapshot(domain.PlaybackSnapshot{Status: domain.PlaybackPlaying, Current: &t1, PositionMS: 0, DurationMS: 200000}, base)
	tr.OnSnapshot(domain.PlaybackSnapshot{Status: domain.PlaybackPlaying, Current: &t1, PositionMS: 190000, DurationMS: 200000}, base.Add(4*time.Second))
	// Pause for 30s (must NOT credit paused time).
	tr.OnSnapshot(domain.PlaybackSnapshot{Status: domain.PlaybackPaused, Current: &t1, PositionMS: 190000, DurationMS: 200000}, base.Add(4*time.Second))
	// Switch to t2 before 15s -> skipped.
	tr.OnSnapshot(domain.PlaybackSnapshot{Status: domain.PlaybackPlaying, Current: &t2, PositionMS: 0, DurationMS: 10000}, base.Add(34*time.Second))
	if len(events) != 1 || events[0].Outcome != domain.PlayOutcomeSkipped || events[0].ListenedMS != 4000 || events[0].ContextType != "discover" {
		t.Fatalf("unexpected first event: %+v", events)
	}

	// Short 10s track: sleep gap of 1 minute clamps to 5s, plus 3.5s = 8.5s >= 80% -> completed.
	tr.OnSnapshot(domain.PlaybackSnapshot{Status: domain.PlaybackPlaying, Current: &t2, PositionMS: 5000, DurationMS: 10000}, base.Add(94*time.Second))
	tr.Flush(base.Add(97500 * time.Millisecond))
	if len(events) != 2 || events[1].Outcome != domain.PlayOutcomeCompleted || events[1].ListenedMS != 8500 {
		t.Fatalf("unexpected second event: %+v", events)
	}
}

func TestClassifyOutcomeBoundaries(t *testing.T) {
	if got := ClassifyOutcome(30000, 240000, true); got != domain.PlayOutcomeCompleted {
		t.Fatalf("30s of 4m track = %q, want completed", got)
	}
	if got := ClassifyOutcome(20000, 240000, true); got != domain.PlayOutcomePartial {
		t.Fatalf("20s of 4m track = %q, want partial", got)
	}
	if got := ClassifyOutcome(10000, 240000, true); got != domain.PlayOutcomeSkipped {
		t.Fatalf("10s switched = %q, want skipped", got)
	}
	if got := ClassifyOutcome(7000, 10000, true); got != domain.PlayOutcomeSkipped {
		t.Fatalf("7s of 10s short track (<80%%) = %q, want skipped", got)
	}
	if got := ClassifyOutcome(8000, 10000, false); got != domain.PlayOutcomeCompleted {
		t.Fatalf("8s of 10s short track (>=80%%) = %q, want completed", got)
	}
}
