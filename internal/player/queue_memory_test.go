package player

import (
	"slices"
	"testing"

	"musicforev/internal/domain"
)

func BenchmarkPlaybackTick10K(b *testing.B) {
	e := &Engine{queue: newQueueState()}
	e.queue.Set(make([]domain.Track, 10000), 0)
	b.ReportAllocs()
	for b.Loop() {
		snap := e.snapshotLocked()
		if len(snap.Queue) != 10000 {
			b.Fatal("missing tracks")
		}
	}
}

func TestQueuePublicationAndEdits(t *testing.T) {
	a, b, c := domain.Track{Key: "local:a"}, domain.Track{Key: "local:b"}, domain.Track{Key: "local:c"}
	for name, edit := range map[string]func(*Engine){
		"insert":  func(e *Engine) { e.queue.PlayNext(c) },
		"append":  func(e *Engine) { e.queue.Enqueue(c) },
		"remove":  func(e *Engine) { e.queue.RemoveAt(0) },
		"move":    func(e *Engine) { e.MoveQueue(0, 1, a.Key) },
		"cover":   func(e *Engine) { e.ReplaceTrackCover(a.Key, "new") },
		"refresh": func(e *Engine) { e.RefreshQueueCovers(map[domain.TrackKey]string{a.Key: "new", b.Key: "other"}) },
		"dedupe":  func(e *Engine) { e.DedupeQueue() },
		"replace": func(e *Engine) { e.queue.Set([]domain.Track{c}, 0) },
		"clear":   func(e *Engine) { e.queue.Clear() },
	} {
		t.Run(name, func(t *testing.T) {
			tracks := []domain.Track{a, b, a}
			e := &Engine{queue: newQueueState()}
			e.queue.Set(tracks, 0)
			prev := e.snapshotLocked()
			next := e.snapshotLocked()
			if &prev.Queue[0] != &next.Queue[0] || cap(prev.Queue) != len(prev.Queue) {
				t.Fatal("progress ticks should share a capacity-limited queue")
			}
			detached := e.Snapshot()
			detached.Queue[0].Title = "modified"
			detached.Current.Title = "modified"
			if !slices.Equal(e.queue.items, tracks) || prev.Current.Title != "" {
				t.Fatal("public snapshot aliases playback state")
			}
			edit(e)
			if !slices.Equal(prev.Queue, tracks) || slices.Equal(e.queue.items, tracks) {
				t.Fatal("queue edit missing or modified a published snapshot")
			}
		})
	}
}
