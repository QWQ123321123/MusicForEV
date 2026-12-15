package player

import (
	"math/rand/v2"
	"slices"
	"time"

	"musicforev/internal/domain"
)

type queueState struct {
	items    []domain.Track
	shared   bool // items backs a read-only snapshot; detach before writing
	index    int
	repeat   domain.RepeatMode
	shuffle  bool
	order    []int
	orderPos int
	rng      *rand.Rand
}

func newQueueState() *queueState {
	seed := uint64(time.Now().UnixNano())
	return &queueState{
		index:  -1,
		repeat: domain.RepeatOff,
		rng:    rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
	}
}

// view publishes the current order under the engine lock. Playhead and cursor
// changes never modify tracks, so all ticks can share the same backing array.
func (q *queueState) view() []domain.Track {
	q.shared = len(q.items) > 0
	return slices.Clip(q.items)
}

func (q *queueState) detach(extra int) {
	if !q.shared {
		return
	}
	items := make([]domain.Track, len(q.items), len(q.items)+extra)
	copy(items, q.items)
	q.items, q.shared = items, false
}

func (q *queueState) Set(tracks []domain.Track, startIdx int) (domain.Track, bool) {
	if len(tracks) == 0 {
		q.Clear()
		return domain.Track{}, false
	}
	if startIdx < 0 {
		startIdx = 0
	} else if startIdx >= len(tracks) {
		startIdx = len(tracks) - 1
	}
	q.items, q.shared = slices.Clone(tracks), false
	q.index = startIdx
	if q.shuffle {
		q.rebuildOrder(startIdx, false)
	} else {
		q.order = nil
		q.orderPos = 0
	}
	return q.items[q.index], true
}

func (q *queueState) PlayIndex(idx int) (domain.Track, bool) {
	if idx < 0 || idx >= len(q.items) {
		return domain.Track{}, false
	}
	q.index = idx
	if q.shuffle {
		if pos := slices.Index(q.order, idx); pos >= 0 {
			q.orderPos = pos
		} else {
			q.rebuildOrder(idx, false)
		}
	}
	return q.items[q.index], true
}

// PlayNext inserts track immediately after the active track (or as the sole track when the queue is empty).
// The returned bool reports whether the queue transitioned from empty to having an active item.
func (q *queueState) PlayNext(track domain.Track) bool {
	if len(q.items) == 0 {
		q.Set([]domain.Track{track}, 0)
		return true
	}
	insertAt := q.index + 1
	if insertAt < 0 {
		insertAt = 0
	}
	if insertAt > len(q.items) {
		insertAt = len(q.items)
	}
	q.detach(1)
	q.items = slices.Insert(q.items, insertAt, track)
	if q.shuffle {
		for i, v := range q.order {
			if v >= insertAt {
				q.order[i] = v + 1
			}
		}
		pos := min(q.orderPos+1, len(q.order))
		q.order = slices.Insert(q.order, pos, insertAt)
	}
	return false
}

// Enqueue appends track to the end of the queue (or sets it active when empty).
// The returned bool reports whether the queue transitioned from empty to having an active item.
func (q *queueState) Enqueue(track domain.Track) bool {
	if len(q.items) == 0 {
		q.Set([]domain.Track{track}, 0)
		return true
	}
	newIdx := len(q.items)
	q.detach(1)
	q.items = append(q.items, track)
	if q.shuffle {
		q.order = append(q.order, newIdx)
	}
	return false
}

// RemoveAt deletes the item at idx while adjusting the active cursor and shuffle permutation.
func (q *queueState) RemoveAt(idx int) (removedCurrent bool, next domain.Track, hasNext bool) {
	if idx < 0 || idx >= len(q.items) {
		return false, domain.Track{}, false
	}
	removedCurrent = idx == q.index
	q.detach(0)
	q.items = slices.Delete(q.items, idx, idx+1)
	if len(q.items) == 0 {
		q.Clear()
		return removedCurrent, domain.Track{}, false
	}
	if q.shuffle {
		newOrder := make([]int, 0, len(q.items))
		removedPos := -1
		for pos, v := range q.order {
			if v == idx {
				removedPos = pos
				continue
			}
			if v > idx {
				v--
			}
			newOrder = append(newOrder, v)
		}
		q.order = newOrder
		if len(q.order) != len(q.items) {
			fallback := min(q.index, len(q.items)-1)
			q.rebuildOrder(fallback, false)
		} else if removedPos >= 0 && removedPos < q.orderPos {
			q.orderPos--
		}
	}
	if !removedCurrent {
		if idx < q.index {
			q.index--
		}
		return false, q.items[q.index], true
	}
	if q.shuffle {
		if q.orderPos >= len(q.order) {
			if q.repeat == domain.RepeatAll {
				q.orderPos = 0
			} else {
				q.orderPos = len(q.order) - 1
				q.index = q.order[q.orderPos]
				return true, domain.Track{}, false
			}
		}
		q.index = q.order[q.orderPos]
		return true, q.items[q.index], true
	}
	if q.index >= len(q.items) {
		if q.repeat == domain.RepeatAll {
			q.index = 0
		} else {
			q.index = len(q.items) - 1
			return true, domain.Track{}, false
		}
	}
	return true, q.items[q.index], true
}

func (q *queueState) Clear() {
	q.items, q.shared = nil, false
	q.index = -1
	q.order = nil
	q.orderPos = 0
}

func (q *queueState) SetRepeat(mode domain.RepeatMode) {
	if mode.Valid() {
		q.repeat = mode
	}
}

func (q *queueState) CycleRepeat() domain.RepeatMode {
	q.repeat = q.repeat.Next()
	return q.repeat
}

func (q *queueState) SetShuffle(on bool) {
	if q.shuffle == on {
		return
	}
	q.shuffle = on
	if on && len(q.items) > 0 {
		anchor := q.index
		if anchor < 0 || anchor >= len(q.items) {
			anchor = 0
		}
		q.rebuildOrder(anchor, false)
	} else {
		q.order = nil
		q.orderPos = 0
	}
}

func (q *queueState) ToggleShuffle() bool {
	q.SetShuffle(!q.shuffle)
	return q.shuffle
}

func (q *queueState) HasNext(manual bool) bool {
	if len(q.items) == 0 || q.index < 0 {
		return false
	}
	if !manual && q.repeat == domain.RepeatOne {
		return true
	}
	if q.repeat == domain.RepeatAll {
		return true
	}
	if q.shuffle {
		return q.orderPos+1 < len(q.order)
	}
	return q.index+1 < len(q.items)
}

func (q *queueState) AdvanceNext(manual bool) (domain.Track, bool) {
	if len(q.items) == 0 || q.index < 0 {
		return domain.Track{}, false
	}
	if !manual && q.repeat == domain.RepeatOne {
		return q.items[q.index], true
	}
	if q.shuffle {
		if q.orderPos+1 < len(q.order) {
			q.orderPos++
			q.index = q.order[q.orderPos]
			return q.items[q.index], true
		}
		if q.repeat == domain.RepeatAll {
			q.rebuildOrder(q.index, true)
			q.index = q.order[0]
			q.orderPos = 0
			return q.items[q.index], true
		}
		return domain.Track{}, false
	}
	if q.index+1 < len(q.items) {
		q.index++
		return q.items[q.index], true
	}
	if q.repeat == domain.RepeatAll {
		q.index = 0
		return q.items[q.index], true
	}
	return domain.Track{}, false
}

// PeekNext reports the track AdvanceNext would select without mutating order or index.
// At the end of a shuffled RepeatAll cycle the next order is only known after rebuilding,
// so it reports false instead of guessing.
func (q *queueState) PeekNext(manual bool) (domain.Track, bool) {
	if len(q.items) == 0 || q.index < 0 {
		return domain.Track{}, false
	}
	if !manual && q.repeat == domain.RepeatOne {
		return q.items[q.index], true
	}
	if q.shuffle {
		if q.orderPos+1 < len(q.order) {
			return q.items[q.order[q.orderPos+1]], true
		}
		return domain.Track{}, false
	}
	if q.index+1 < len(q.items) {
		return q.items[q.index+1], true
	}
	if q.repeat == domain.RepeatAll {
		return q.items[0], true
	}
	return domain.Track{}, false
}

func (q *queueState) AdvancePrev() (domain.Track, bool) {
	if len(q.items) == 0 || q.index < 0 {
		return domain.Track{}, false
	}
	if q.shuffle {
		if q.orderPos > 0 {
			q.orderPos--
			q.index = q.order[q.orderPos]
			return q.items[q.index], true
		}
		if q.repeat == domain.RepeatAll {
			q.orderPos = len(q.order) - 1
			q.index = q.order[q.orderPos]
			return q.items[q.index], true
		}
		return q.items[q.index], true
	}
	if q.index > 0 {
		q.index--
		return q.items[q.index], true
	}
	if q.repeat == domain.RepeatAll {
		q.index = len(q.items) - 1
		return q.items[q.index], true
	}
	return q.items[q.index], true
}

func (q *queueState) Current() (domain.Track, bool) {
	if q.index < 0 || q.index >= len(q.items) {
		return domain.Track{}, false
	}
	return q.items[q.index], true
}

// UpdateTrackCover patches the cached cover reference for every queued copy of key.
func (q *queueState) UpdateTrackCover(key domain.TrackKey, coverRef string) bool {
	if key == "" {
		return false
	}
	changed := false
	for i := range q.items {
		if q.items[i].Key == key && q.items[i].CoverRef != coverRef {
			q.detach(0)
			q.items[i].CoverRef = coverRef
			changed = true
		}
	}
	return changed
}

func (q *queueState) Keys() []domain.TrackKey {
	if len(q.items) == 0 {
		return nil
	}
	keys := make([]domain.TrackKey, len(q.items))
	for i, tr := range q.items {
		keys[i] = tr.Key
	}
	return keys
}

func (q *queueState) rebuildOrder(anchor int, avoidFirst bool) {
	n := len(q.items)
	if n == 0 {
		q.order = nil
		q.orderPos = 0
		return
	}
	order := make([]int, n)
	for i := range n {
		order[i] = i
	}
	if !avoidFirst && anchor >= 0 && anchor < n {
		order[0], order[anchor] = order[anchor], order[0]
		rest := order[1:]
		q.rng.Shuffle(len(rest), func(i, j int) {
			rest[i], rest[j] = rest[j], rest[i]
		})
	} else {
		q.rng.Shuffle(n, func(i, j int) {
			order[i], order[j] = order[j], order[i]
		})
		if avoidFirst && n > 1 && order[0] == anchor {
			swap := 1 + q.rng.IntN(n-1)
			order[0], order[swap] = order[swap], order[0]
		}
	}
	q.order = order
	q.orderPos = 0
}
