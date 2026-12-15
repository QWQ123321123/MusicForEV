package player

import (
	"time"

	"musicforev/internal/domain"
)

type clearedQueue struct {
	queue              queueState
	position, duration int64
	id                 uint64
	timer              *time.Timer
}

func (e *Engine) dropUndoLocked() {
	if e.undo != nil && e.undo.timer.Stop() {
		e.wg.Done()
	}
	e.undo = nil
}

func (e *Engine) rememberClearLocked() {
	if len(e.queue.items) == 0 {
		return
	}
	e.dropUndoLocked()
	// Clear drops both slices without mutating them, so ownership can move here.
	u := &clearedQueue{queue: *e.queue, position: e.positionMS, duration: e.durationMS, id: e.generation}
	e.undo = u
	e.wg.Add(1)
	u.timer = time.AfterFunc(5*time.Second, func() {
		defer e.wg.Done()
		e.mu.Lock()
		if e.closed || e.undo != u {
			e.mu.Unlock()
			return
		}
		e.undo = nil
		snap := e.snapshotLocked()
		e.mu.Unlock()
		e.emitChange(snap)
	})
}

func (e *Engine) UndoClear(id uint64) {
	e.mu.Lock()
	u := e.undo
	if e.closed || u == nil || id != u.id || len(e.queue.items) > 0 {
		e.mu.Unlock()
		return
	}
	e.dropUndoLocked()
	u.queue.SetRepeat(e.queue.repeat)
	u.queue.SetShuffle(e.queue.shuffle)
	*e.queue = u.queue
	e.positionMS = u.position
	e.durationMS = u.duration
	e.status = domain.PlaybackPaused
	snap := e.snapshotLocked()
	e.mu.Unlock()
	e.emitChange(snap)
}

// remap preserves the playing occurrence, shuffled history and next order.
func (q *queueState) remap(items []domain.Track, indices []int) {
	q.index = indices[q.index]
	q.items, q.shared = items, false
	if q.shuffle {
		order := q.order[:0]
		for _, old := range q.order {
			if i := indices[old]; i >= 0 {
				if i == q.index {
					q.orderPos = len(order)
				}
				order = append(order, i)
			}
		}
		q.order = order
	}
}

func (e *Engine) DedupeQueue() int {
	e.mu.Lock()
	q := e.queue
	cur, ok := q.Current()
	if e.closed || !ok {
		e.mu.Unlock()
		return 0
	}
	items := make([]domain.Track, 0, len(q.items))
	indices := make([]int, len(q.items))
	seen := make(map[domain.TrackKey]bool)
	for i, tr := range q.items {
		if tr.Key != "" && (seen[tr.Key] || (tr.Key == cur.Key && i != q.index)) {
			indices[i] = -1
			continue
		}
		seen[tr.Key] = true
		indices[i] = len(items)
		items = append(items, tr)
	}
	removed := len(q.items) - len(items)
	if removed == 0 {
		e.mu.Unlock()
		return 0
	}
	q.remap(items, indices)
	snap := e.snapshotLocked()
	e.mu.Unlock()
	e.emitChange(snap)
	return removed
}

// MoveQueue swaps adjacent rows without reopening the decoder.
func (e *Engine) MoveQueue(from, to int, key domain.TrackKey) {
	e.mu.Lock()
	q := e.queue
	if e.closed || q.index < 0 || from < 0 || to < 0 || from >= len(q.items) || to >= len(q.items) || (to != from+1 && from != to+1) || q.items[from].Key != key {
		e.mu.Unlock()
		return
	}
	indices := make([]int, len(q.items))
	for i := range indices {
		indices[i] = i
	}
	indices[from], indices[to] = to, from
	q.detach(0)
	q.items[from], q.items[to] = q.items[to], q.items[from]
	q.remap(q.items, indices)
	snap := e.snapshotLocked()
	e.mu.Unlock()
	e.emitChange(snap)
}
