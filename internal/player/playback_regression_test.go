package player

import (
	"bytes"
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/audio"
	"musicforev/internal/domain"
	"musicforev/internal/source"
)

func (b *fakeBackend) volume() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.vol
}

func currentOutput(t *testing.T, eng *Engine) *fakeBackend {
	t.Helper()
	eng.mu.Lock()
	defer eng.mu.Unlock()
	if eng.active == nil {
		t.Fatal("no active backend")
	}
	return eng.active.backend.(*fakeBackend)
}

func newTransitionEngine(blocked domain.TrackKey, release <-chan struct{}) *Engine {
	return New(Options{
		Opener: funcOpener(func(ctx context.Context, tr domain.Track) (*source.StreamHandle, error) {
			if tr.Key == blocked {
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return &source.StreamHandle{Reader: bytes.NewReader(nil), Closer: &trackingCloser{}}, nil
		}),
		decodeFunc: func(io.ReadSeeker) (audio.Decoder, string, error) { return &fakeDecoder{}, "fake", nil },
		buildBackend: func(dec audio.Decoder) playerBackend {
			return &fakeBackend{dec: dec, dur: 10 * time.Second}
		},
		CrossfadeOn: true, CrossfadeSec: 2, tickInterval: time.Hour, fadeStep: 10 * time.Millisecond,
	})
}

type pendingReadDecoder struct {
	fakeDecoder
	resume chan struct{}
}

func (d *pendingReadDecoder) Read(buf []float32) (int, error) {
	<-d.resume
	return d.fakeDecoder.Read(buf)
}

func TestPlayerCloseWaitsForFinalReadBeforeReleasingDSP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dec := &pendingReadDecoder{resume: make(chan struct{})}
		dec.samples = []float32{0.25, -0.25}
		handle := &trackingCloser{}
		var processed bool
		dsp := newDSPDecoder(dec, handle, 0, func([]float32, int, int) { processed = true })
		// Use the real MyGo decode worker, but keep the player paused so
		// the test neither opens a device nor depends on wall-clock timing.
		p := audio.NewPlayer(dsp)
		synctest.Wait()
		p.Close()
		synctest.Wait()
		if dec.closed.Load() || handle.closed.Load() != 0 || dsp.inner == nil {
			t.Fatal("resources released while the final read was blocked")
		}
		close(dec.resume)
		synctest.Wait()
		if !processed || !dec.closed.Load() || handle.closed.Load() != 1 || dsp.inner != nil || dsp.stages != nil {
			t.Fatal("expected the last DSP pass followed by a single release")
		}
	})
}

func TestPitchCorrectionOnlyForVariableSpeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		eng := newTransitionEngine("", nil)
		defer eng.Close()
		check := func(speed float64, preference bool) {
			t.Helper()
			synctest.Wait()
			pb := eng.Snapshot()
			if pb.Speed != speed || pb.PreservesPitch != preference {
				t.Fatalf("published speed=%v pitch=%v", pb.Speed, pb.PreservesPitch)
			}
			out := currentOutput(t, eng)
			out.mu.Lock()
			defer out.mu.Unlock()
			if out.speed != speed || out.preservesPitch != (preference && speed != 1) {
				t.Fatalf("at %vx with preference %v: mixer speed=%v pitch=%v", speed, preference, out.speed, out.preservesPitch)
			}
		}
		eng.SetPreservesPitch(true)
		eng.PlayTracks([]domain.Track{sampleTrack("a", 10000), sampleTrack("b", 10000), sampleTrack("c", 10000)}, 0)
		check(1, true)
		eng.SetPreservesPitch(false)
		eng.SetPreservesPitch(true)
		check(1, true)
		eng.SetSpeed(1.5)
		check(1.5, true)
		eng.SetPreservesPitch(false)
		check(1.5, false)
		eng.SetSpeed(0.75)
		check(0.75, false)
		eng.SetPreservesPitch(true)
		check(0.75, true)
		eng.Next()
		check(0.75, true)
		eng.SetSpeed(1)
		check(1, true)
		eng.Next()
		check(1, true)
	})
}

func TestCrossfadeControls(t *testing.T) {
	for _, action := range []string{"pause", "stop", "mute", "volume", "clear", "skip", "pause-loading", "fail-loading"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tracks := []domain.Track{sampleTrack("a", 10000), sampleTrack("b", 10000), sampleTrack("c", 10000)}
				var blocked domain.TrackKey
				if action == "pause-loading" || action == "fail-loading" {
					blocked = tracks[1].Key
				}
				eng := newTransitionEngine(blocked, nil)
				defer eng.Close()
				eng.PlayTracks(tracks, 0)
				synctest.Wait()
				old := currentOutput(t, eng)
				old.Seek(9 * time.Second)
				eng.onTick(context.Background())
				synctest.Wait()
				time.Sleep(100 * time.Millisecond)
				synctest.Wait()
				if !old.Playing() || old.volume() <= 0 {
					t.Fatal("expected audible outgoing track")
				}
				var current *fakeBackend
				if blocked == "" {
					current = currentOutput(t, eng)
					if current == old || !current.Playing() || current.volume() <= 0 {
						t.Fatal("expected audible incoming track")
					}
				} else if eng.Snapshot().Status != domain.PlaybackLoading {
					t.Fatal("expected blocked incoming track")
				}
				switch action {
				case "pause", "pause-loading":
					eng.Pause()
				case "stop":
					eng.Stop()
				case "clear":
					eng.ClearQueue()
				case "skip":
					eng.Next()
				case "fail-loading":
					eng.failLoad(eng.generation, io.ErrUnexpectedEOF)
				case "mute", "volume":
					if action == "mute" {
						eng.ToggleMute()
					} else {
						eng.SetVolume(0)
					}
					if old.volume() != 0 || current.volume() != 0 {
						t.Fatalf("immediate volumes = %v, %v", old.volume(), current.volume())
					}
					time.Sleep(100 * time.Millisecond)
					synctest.Wait()
					if old.volume() != 0 || current.volume() != 0 {
						t.Fatal("fade tick undid silence")
					}
					if action == "mute" {
						eng.ToggleMute()
					} else {
						eng.SetVolume(0.5)
					}
					if out, in := old.volume(), current.volume(); in <= 0 || out <= in {
						t.Fatalf("fade did not resume at its current gains: %v, %v", out, in)
					}
					return
				}
				if old.Playing() {
					t.Fatal("outgoing track still playing")
				}
				synctest.Wait()
				if !old.closed {
					t.Fatal("outgoing track was not released")
				}
				if action == "pause" {
					if current.Playing() {
						t.Fatal("incoming track still playing")
					}
					eng.Play()
					if !current.Playing() || old.Playing() {
						t.Fatal("resume should only play the current track")
					}
				}
				if (action == "stop" || action == "clear") && !current.closed {
					t.Fatal("incoming track was not released")
				}
			})
		})
	}
}

func TestLoadingSeekUsesLastPosition(t *testing.T) {
	for _, tc := range []struct {
		name                string
		initial, last, want int64
	}{
		{"latest", 0, 7000, 7000},
		{"reset-restored", 4500, 0, 0},
		{"actual-duration", 0, 12000, 10000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tr := sampleTrack("a", 15000)
				release := make(chan struct{})
				eng := newTransitionEngine(tr.Key, release)
				defer eng.Close()
				eng.RestoreSession(map[domain.TrackKey]domain.Track{tr.Key: tr}, domain.PlaybackSession{QueueKeys: []domain.TrackKey{tr.Key}, PositionMS: tc.initial})
				eng.Play()
				synctest.Wait()
				if eng.Snapshot().Status != domain.PlaybackLoading {
					t.Fatal("expected blocked open")
				}
				eng.SeekMS(3000)
				eng.SeekMS(tc.last)
				close(release)
				synctest.Wait()
				if got := currentOutput(t, eng).Position().Milliseconds(); got != tc.want || eng.Snapshot().PositionMS != tc.want {
					t.Fatalf("position = %d, want %d", got, tc.want)
				}
			})
		})
	}
}

func TestRestoreSessionMapsPlayheadToOriginalTrack(t *testing.T) {
	a, b, c := sampleTrack("a", 10000), sampleTrack("b", 10000), sampleTrack("c", 10000)
	available := map[domain.TrackKey]domain.Track{a.Key: a, b.Key: b, c.Key: c}
	for _, tc := range []struct {
		name             string
		keys             []domain.TrackKey
		index, wantIndex int
		wantPos          int64
	}{
		{"missing-before", []domain.TrackKey{"gone", a.Key, b.Key}, 2, 1, 4000},
		{"missing-current", []domain.TrackKey{"gone", a.Key, "missing", b.Key, c.Key}, 2, 1, 0},
		{"missing-last", []domain.TrackKey{a.Key, b.Key, "gone"}, 2, 1, 0},
		{"duplicate", []domain.TrackKey{a.Key, "gone", a.Key}, 2, 1, 4000},
		{"invalid-index", []domain.TrackKey{a.Key, b.Key}, 3, 1, 0},
		{"empty", []domain.TrackKey{"gone"}, 0, -1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eng := New(Options{})
			defer eng.Close()
			eng.RestoreSession(available, domain.PlaybackSession{QueueKeys: tc.keys, CurrentIndex: tc.index, PositionMS: 4000})
			got := eng.Snapshot()
			if got.QueueIndex != tc.wantIndex || got.PositionMS != tc.wantPos {
				t.Fatalf("index/position = %d/%d, want %d/%d", got.QueueIndex, got.PositionMS, tc.wantIndex, tc.wantPos)
			}
		})
	}
}

func TestStreamRetryAndCancel(t *testing.T) {
	for _, mode := range []string{"temporary", "permanent", "switch", "exhausted"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newTransitionEngine("", nil)
				defer e.Close()
				calls := 0
				open := e.opener
				a, b := sampleTrack("first", 10000), sampleTrack("second", 10000)
				e.opener = funcOpener(func(ctx context.Context, tr domain.Track) (*source.StreamHandle, error) {
					if tr.Key == a.Key {
						calls++
						if mode == "permanent" {
							return nil, io.ErrClosedPipe
						}
						if mode != "temporary" || calls < 3 {
							return nil, io.ErrUnexpectedEOF
						}
					}
					return open.OpenStream(ctx, tr)
				})
				e.PlayTracks([]domain.Track{a, b}, 0)
				synctest.Wait()
				if mode == "switch" {
					e.Next()
				} else {
					e.SeekMS(2500)
				}
				time.Sleep(2 * time.Second)
				synctest.Wait()
				p := e.Snapshot()
				switch mode {
				case "temporary":
					if calls != 3 || p.Status != domain.PlaybackPlaying || p.PositionMS != 2500 {
						t.Fatal(calls, p)
					}
				case "switch":
					if calls != 1 || p.Current.Key != b.Key || p.LoadError != "" {
						t.Fatal(calls, p)
					}
				case "permanent":
					if calls != 1 || p.LoadError == "" {
						t.Fatal(calls, p)
					}
				case "exhausted":
					if calls != 3 || p.LoadError == "" {
						t.Fatal(calls, p)
					}
					e.opener = open
					e.Play()
					synctest.Wait()
					if got := e.Snapshot(); got.LoadError != "" || got.PositionMS != 2500 {
						t.Fatal(got)
					}
				}
			})
		})
	}
}

func TestSleepAndQueueEditing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newTransitionEngine("", nil)
		defer e.Close()
		a, b := sampleTrack("first", 10000), sampleTrack("second", 10000)
		e.PlayTracks([]domain.Track{a, b, a, b}, 2)
		synctest.Wait()
		out := currentOutput(t, e)
		e.SeekMS(1820)
		e.ToggleShuffle()
		if e.DedupeQueue() != 2 || e.Snapshot().QueueIndex != 1 {
			t.Fatal(e.Snapshot())
		}
		e.MoveQueue(1, 0, a.Key)
		p := e.Snapshot()
		if p.QueueIndex != 0 || p.Current.Key != a.Key || currentOutput(t, e) != out || e.queue.order[e.queue.orderPos] != 0 {
			t.Fatal(p)
		}
		e.ClearQueue()
		id := e.Snapshot().UndoClearID
		e.UndoClear(id)
		p = e.Snapshot()
		if p.Status != domain.PlaybackPaused || p.PositionMS != 1820 || len(p.Queue) != 2 || !p.Shuffle {
			t.Fatal(p)
		}
		e.ClearQueue()
		id = e.Snapshot().UndoClearID
		time.Sleep(6 * time.Second)
		synctest.Wait()
		e.UndoClear(id)
		if len(e.Snapshot().Queue) != 0 {
			t.Fatal("expired undo")
		}
		e.PlayTracks([]domain.Track{a, b}, 0)
		synctest.Wait()
		e.SetVolume(.8)
		out = currentOutput(t, e)
		e.SetSleepTimer(domain.SleepMinutes, 1, true)
		time.Sleep(45 * time.Second)
		e.onTick(context.Background())
		if v := out.volume(); v < .39 || v > .41 {
			t.Fatal(v)
		}
		e.SetSleepTimer(domain.SleepOff, 0, false)
		time.Sleep(16 * time.Second)
		synctest.Wait()
		if !out.Playing() || out.volume() != .8 {
			t.Fatal("timer not canceled")
		}
		e.SetSleepTimer(domain.SleepMinutes, 1, true)
		time.Sleep(time.Minute)
		synctest.Wait()
		if p := e.Snapshot(); p.Status != domain.PlaybackPaused || p.Volume != .8 || p.SleepMode != domain.SleepOff {
			t.Fatal(p)
		}
	})
}

func TestSleepAtBoundary(t *testing.T) {
	for _, mode := range []domain.SleepMode{domain.SleepTrack, domain.SleepQueue} {
		synctest.Test(t, func(t *testing.T) {
			e := newTransitionEngine("", nil)
			defer e.Close()
			e.PlayTracks([]domain.Track{sampleTrack("a", 10000), sampleTrack("b", 10000)}, 0)
			synctest.Wait()
			e.SetRepeat(domain.RepeatOne)
			e.SetSleepTimer(mode, 0, false)
			if mode == domain.SleepQueue {
				e.handleTrackEnd(e.generation)
				synctest.Wait()
				if e.Snapshot().QueueIndex != 1 {
					t.Fatal(e.Snapshot())
				}
			}
			e.SetRepeat(domain.RepeatAll)
			currentOutput(t, e).Seek(9 * time.Second)
			e.onTick(context.Background())
			synctest.Wait()
			if e.Snapshot().NextTrack != nil {
				t.Fatal("should not crossfade")
			}
			e.handleTrackEnd(e.generation)
			synctest.Wait()
			if p := e.Snapshot(); p.Status != domain.PlaybackStopped || p.SleepMode != domain.SleepOff || p.RepeatMode != domain.RepeatAll {
				t.Fatal(p)
			}
		})
	}
}

func TestRelinkOnlyRestartsCurrentFailedTrack(t *testing.T) {
	for _, action := range []string{"relink", "skip"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, b, replacement := sampleTrack("a", 10000), sampleTrack("b", 10000), sampleTrack("replacement", 10000)
				e := newTransitionEngine(a.Key, nil)
				defer e.Close()
				e.PlayTracks([]domain.Track{a, b, a}, 0)
				e.SeekMS(2800)
				time.Sleep(defaultLoadTimeout + time.Millisecond)
				synctest.Wait()
				if p := e.Snapshot(); p.LoadError == "" || p.LoadErrorID == 0 {
					t.Fatal(p)
				}
				if action == "skip" {
					e.Next()
					synctest.Wait()
				}
				e.mu.Lock()
				before := e.snapshotLocked()
				e.mu.Unlock()
				e.RelinkFailedTrack(a.Key, replacement)
				synctest.Wait()
				p := e.Snapshot()
				if before.Queue[0].Key != a.Key || before.Queue[2].Key != a.Key {
					t.Fatal("relink changed published tracks")
				}
				if p.LoadError != "" || p.Status != domain.PlaybackPlaying {
					t.Fatal(p)
				}
				if action == "skip" {
					if p.Current.Key != b.Key || p.PositionMS != 0 {
						t.Fatal("late relink interrupted playback", p)
					}
				} else if p.Current.Key != replacement.Key || p.Queue[2].Key != replacement.Key || p.PositionMS != 2800 {
					t.Fatal(p)
				}
			})
		})
	}
}

func TestFailedTrackManualSkip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := sampleTrack("bad", 10000), sampleTrack("good", 10000)
		eng := newTransitionEngine(a.Key, nil)
		defer eng.Close()
		eng.SetRepeat(domain.RepeatOne)
		eng.PlayTracks([]domain.Track{a, b}, 0)
		synctest.Wait()
		eng.failLoad(eng.generation, io.ErrUnexpectedEOF)
		synctest.Wait()
		failed := eng.Snapshot()
		if failed.LoadError == "" || !failed.CanSkip || failed.NextTrack == nil || failed.NextTrack.Key != a.Key {
			t.Fatalf("manual skip must be independent of repeat-one: %+v", failed)
		}
		eng.Next()
		synctest.Wait()
		if got := eng.Snapshot(); got.Status != domain.PlaybackPlaying || got.Current.Key != b.Key || got.LoadError != "" || got.CanSkip || len(got.Queue) != 2 {
			t.Fatalf("failed to advance without editing queue: %+v", got)
		}
		eng.SetRepeat(domain.RepeatAll)
		if !eng.Snapshot().CanSkip {
			t.Fatal("repeat-all should allow wraparound")
		}
		eng.PlayTracks([]domain.Track{b}, 0)
		synctest.Wait()
		if eng.Snapshot().CanSkip {
			t.Fatal("single-item queue should not offer skip")
		}
	})
}
