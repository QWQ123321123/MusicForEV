package ui

import (
	"reflect"
	"slices"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func windowSize() (float32, float32) {
	wh := mygoui.Current().Size().Peek()
	return wh.Width, wh.Height
}

// Register the write-back first. Later OnChange handlers (search, rule
// previews) must see the new text in the same input event, before effects run.
func (s *Shell) draftInput(dst *string, makeInput func(*mygoui.Signal[string]) *mygoui.TextInputElement) *mygoui.TextInputElement {
	value := mygoui.NewSignal(*dst)
	return makeInput(value).OnChange(func() { *dst = value.Peek(); s.Refresh() })
}

func (s *Shell) draftSelect(dst *string, options []string) mygoui.Element {
	value := mygoui.NewSignal(*dst)
	return mygoui.Select(value, options).OnChange(func() { *dst = value.Peek(); s.Refresh() })
}

// viewState bridges immutable host snapshots to one mounted native window.
// Refresh must be called on the UI thread, after publishing a snapshot.
type viewState struct {
	revision    *mygoui.Signal[uint64]
	playhead    smoothPlayhead
	playback    domain.PlaybackSnapshot
	position    *mygoui.Signal[int64]
	buffered    *mygoui.Signal[float64]
	interpolate bool
	controlHeld bool
	hidden      bool
}

// Position, buffering and energy change much more often than the controls.
// Compare the immutable queue separately, without reflecting over every song.
func samePlaybackControls(a, b domain.PlaybackSnapshot) bool {
	if a.LoopASet && (a.PositionMS > a.LoopStartMS) != (b.PositionMS > b.LoopStartMS) {
		return false
	}
	a.PositionMS, a.BufferedRatio, a.Energy = b.PositionMS, b.BufferedRatio, b.Energy
	aq, bq := a.Queue, b.Queue
	a.Queue, b.Queue = nil, nil
	sameQueue := len(aq) == len(bq) && (len(aq) == 0 || &aq[0] == &bq[0])
	return reflect.DeepEqual(a, b) && (sameQueue || slices.Equal(aq, bq))
}

// PlaybackChanged runs on the window thread after the controller's update.
func (v *viewState) PlaybackChanged(pb domain.PlaybackSnapshot) {
	if v.hidden || v.revision == nil || v.position == nil {
		return
	}
	if !samePlaybackControls(v.playback, pb) {
		v.Refresh()
		return
	}
	v.playback = pb
	v.buffered.Set(pb.BufferedRatio)
	if !v.interpolate {
		v.position.Set(pb.PositionMS)
	}
}

func (v *viewState) bindPlayback(snap domain.Snapshot, visible, reduced bool) {
	pb := snap.Playback
	v.playback = pb
	v.buffered = mygoui.NewSignal(pb.BufferedRatio)
	c := mygoui.Current()
	v.interpolate = visible && !reduced && pb.Current != nil && pb.Status == domain.PlaybackPlaying && !c.WindowHidden().Peek()
	position := mygoui.NewSignal(v.playhead.Sample(c.Now(), pb, !v.interpolate))
	v.position = position
	if v.interpolate {
		mygoui.OnFrame(func(f mygoui.Frame) bool {
			position.Set(v.playhead.Sample(f.Now, v.playback, false))
			return true
		})
	}
	// Spans follow the clock directly. Rebuild the surrounding lyrics and
	// translation only when the active line changes.
	if doc := snap.CurrentLyrics; visible && doc != nil && len(doc.Lines) > 0 {
		index := func(ms int64) int { return doc.ActiveLineIndex(effectiveLyricPosMSFrom(ms, snap.LyricOffsetMS)) }
		initial := index(position.Peek())
		mygoui.Watch(func() int { return index(position.Get()) }, func(next, _ int) {
			if next != initial {
				v.Refresh()
			}
		})
	}
}

// Remounting between press and release drops clicks as well as slider drags.
// Keep the control alive and read the latest snapshot on release or cancel.
func (v *viewState) controlPress(down bool) {
	v.controlHeld = down
	if !down {
		v.refreshAfterInput()
	}
}

// MyGo releases the pressed state before delivering OnClick. A synchronous
// refresh here would remove the click target. Skip the posted refresh if
// the action already updated the view or the window has since been closed.
func (v *viewState) refreshAfterInput() {
	revision := v.revision
	if revision == nil {
		return
	}
	rev := revision.Peek()
	mygoui.Current().Post(func() {
		if v.revision == revision && revision.Peek() == rev {
			v.Refresh()
		}
	})
}

func (v *viewState) Refresh() {
	if v.controlHeld || v.hidden {
		return
	}
	if r := v.revision; r != nil {
		r.Set(r.Peek() + 1)
	}
}

func (v *viewState) mount(render func()) {
	rev := mygoui.NewSignal(uint64(0))
	v.revision = rev
	mygoui.OnCleanup(func() {
		if v.revision == rev {
			*v = viewState{}
		}
	})
	type windowKey struct {
		revision                 uint64
		size                     mygoui.Size
		title                    mygoui.TitleBar
		hidden, vibrant, reduced bool
	}
	c := mygoui.Current()
	mygoui.DynamicOn(func() windowKey {
		// Nothing but visibility should wake a background window. Showing it
		// always changes the key and reads the newest snapshot, even if the
		// host sent only clock updates while it was hidden.
		if c.WindowHidden().Get() {
			return windowKey{hidden: true}
		}
		return windowKey{rev.Get(), c.Size().Get(), c.TitleBar().Get(), false, c.Vibrancy().Get(), c.Preferences().ReduceMotion}
	}, func(key windowKey) {
		v.controlHeld = false // a window resize can replace the pressed control
		v.hidden = key.hidden
		// Keep the keyed controls mounted on hide to preserve focus and drafts.
		// This last render also detaches the visible-only animation callbacks.
		render()
	})
}

func (s *Shell) scrollView(key string) mygoui.Element {
	if s.scrolls == nil {
		s.scrolls = make(map[string]*mygoui.ScrollState)
	}
	if s.scrolls[key] == nil {
		s.scrolls[key] = mygoui.NewScrollState()
	}
	return mygoui.ScrollView().Key(key).TrackScroll(s.scrolls[key])
}
