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
	sliderHeld  bool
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
	if v.revision == nil || v.position == nil {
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

// Replacing the mounted controls mid-drag would discard pointer capture.
// Slider signals and dispatch still run; read the latest snapshot on release.
func (v *viewState) sliderPress(down bool) {
	v.sliderHeld = down
	if !down {
		v.Refresh()
	}
}

func (v *viewState) Refresh() {
	if v.sliderHeld {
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
		return windowKey{rev.Get(), c.Size().Get(), c.TitleBar().Get(), c.WindowHidden().Get(), c.Vibrancy().Get(), c.Preferences().ReduceMotion}
	}, func(windowKey) {
		v.sliderHeld = false // a window resize can replace the pressed control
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
