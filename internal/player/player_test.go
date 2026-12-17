package player

import (
	"bytes"
	"context"
	"io"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/audio"
	"musicforev/internal/domain"
	"musicforev/internal/source"
)

type fakeDecoder struct {
	samples []float32
	pos     int
	closed  atomic.Bool
}

func (d *fakeDecoder) SampleRate() int { return 48000 }
func (d *fakeDecoder) Channels() int   { return 2 }
func (d *fakeDecoder) Len() int64      { return int64(len(d.samples) / 2) }
func (d *fakeDecoder) SetPosition(frame int64) error {
	d.pos = int(frame) * 2
	return nil
}
func (d *fakeDecoder) Read(buf []float32) (int, error) {
	if d.pos >= len(d.samples) {
		return 0, io.EOF
	}
	n := copy(buf, d.samples[d.pos:])
	d.pos += n
	return n, nil
}
func (d *fakeDecoder) Close() error {
	d.closed.Store(true)
	return nil
}

type trackingCloser struct {
	closed atomic.Int32
}

func (c *trackingCloser) Close() error {
	c.closed.Add(1)
	return nil
}

type fakeBackend struct {
	mu             sync.Mutex
	dec            audio.Decoder
	playing        bool
	closed         bool
	pos            time.Duration
	dur            time.Duration
	vol            float64
	volHistory     []float64
	speed          float64
	preservesPitch bool
	loop           bool
	loopStart      time.Duration
	loopEnd        time.Duration
	onEnd          func()
}

func (b *fakeBackend) Play()  { b.mu.Lock(); b.playing = true; b.mu.Unlock() }
func (b *fakeBackend) Pause() { b.mu.Lock(); b.playing = false; b.mu.Unlock() }
func (b *fakeBackend) Stop()  { b.mu.Lock(); b.playing = false; b.pos = 0; b.mu.Unlock() }
func (b *fakeBackend) Close() {
	b.mu.Lock()
	already := b.closed
	b.closed = true
	b.playing = false
	dec := b.dec
	b.mu.Unlock()
	if !already {
		if c, ok := dec.(io.Closer); ok {
			_ = c.Close()
		}
	}
}
func (b *fakeBackend) Seek(t time.Duration) { b.mu.Lock(); b.pos = t; b.mu.Unlock() }
func (b *fakeBackend) Position() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pos
}
func (b *fakeBackend) Duration() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dur
}
func (b *fakeBackend) Playing() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.playing
}
func (b *fakeBackend) SetVolume(v float64) {
	b.mu.Lock()
	b.vol = v
	b.volHistory = append(b.volHistory, v)
	b.mu.Unlock()
}
func (b *fakeBackend) SetSpeed(s float64)        { b.mu.Lock(); b.speed = s; b.mu.Unlock() }
func (b *fakeBackend) SetPreservesPitch(on bool) { b.mu.Lock(); b.preservesPitch = on; b.mu.Unlock() }
func (b *fakeBackend) SetLoop(loop bool)         { b.mu.Lock(); b.loop = loop; b.mu.Unlock() }
func (b *fakeBackend) SetLoopRange(start, end time.Duration) {
	b.mu.Lock()
	b.loopStart = start
	b.loopEnd = end
	if end > start {
		b.loop = true
	}
	b.mu.Unlock()
}
func (b *fakeBackend) OnEnd(fn func()) func() {
	b.mu.Lock()
	b.onEnd = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		b.onEnd = nil
		b.mu.Unlock()
	}
}
func (b *fakeBackend) fireEnd() {
	b.mu.Lock()
	fn := b.onEnd
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

type funcOpener func(ctx context.Context, track domain.Track) (*source.StreamHandle, error)

func (f funcOpener) OpenStream(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
	return f(ctx, track)
}

func sampleTrack(id string, durMS int64) domain.Track {
	return domain.Track{
		Key:        domain.TrackKey("local:" + id),
		SourceID:   "local",
		ItemID:     id,
		Title:      "Track " + id,
		Artist:     "Artist",
		DurationMS: durMS,
		Available:  true,
	}
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestDSPDecoderGainSoftClipEnergyAndClose(t *testing.T) {
	inner := &fakeDecoder{samples: []float32{0.5, -0.5, 0.9, -0.9}}
	closer := &trackingCloser{}
	stageCalled := false
	dsp := newDSPDecoder(inner, closer, 6.0, func(buf []float32, sr, ch int) {
		stageCalled = sr == 48000 && ch == 2 && len(buf) == 4
	})

	dsp.control = new(soundControl)
	dsp.control.Store(&domain.SoundSettings{})
	buf := make([]float32, 4)
	n, err := dsp.Read(buf)
	if err != nil || n != 4 {
		t.Fatalf("Read got n=%d err=%v", n, err)
	}
	if !stageCalled {
		t.Fatal("expected reserved DSP stage to run")
	}
	for i, v := range buf {
		if math.Abs(float64(v)) > 1.0 {
			t.Fatalf("sample %d exceeded [-1, 1] after soft clipping: %v", i, v)
		}
	}
	if buf[2] <= softClipKnee || buf[3] >= -softClipKnee {
		t.Fatalf("expected loud samples to enter soft-clip knee cleanly, got %v", buf)
	}
	if dsp.Energy() <= 0 {
		t.Fatalf("expected positive RMS energy readout, got %v", dsp.Energy())
	}
	if err := dsp.Close(); err != nil {
		t.Fatalf("first close failed: %v", err)
	}
	_ = dsp.Close()
	if !inner.closed.Load() || closer.closed.Load() != 1 {
		t.Fatalf("expected inner decoder and closer closed once, inner=%v closer=%d", inner.closed.Load(), closer.closed.Load())
	}
	if dsp.inner != nil || dsp.closer != nil || dsp.stages != nil || dsp.control != nil || dsp.tone.config != nil {
		t.Fatal("closed DSP still holds resources from the old track")
	}
	if dsp.SampleRate() != 48000 || dsp.Channels() != 2 || dsp.Len() != 2 || dsp.Energy() != 0 {
		t.Fatal("closed DSP lost format information or retained energy")
	}
	if n, err := dsp.Read(buf); n != 0 || err != io.ErrClosedPipe {
		t.Fatalf("read after close: n=%d err=%v", n, err)
	}
	if err := dsp.SetPosition(0); err != io.ErrClosedPipe {
		t.Fatalf("seek after close: %v", err)
	}
}

func TestQueueOrderRepeatShufflePlayNextAndRemove(t *testing.T) {
	q := newQueueState()
	t1, t2, t3, t4 := sampleTrack("1", 1000), sampleTrack("2", 1000), sampleTrack("3", 1000), sampleTrack("4", 1000)
	cur, ok := q.Set([]domain.Track{t1, t2}, 0)
	if !ok || cur.Key != t1.Key {
		t.Fatalf("unexpected initial current: %+v %v", cur, ok)
	}
	if q.PlayNext(t3) {
		t.Fatal("PlayNext on non-empty queue should not signal becameActive")
	}
	q.Enqueue(t4)
	if got := q.Keys(); len(got) != 4 || got[1] != t3.Key || got[3] != t4.Key {
		t.Fatalf("unexpected queue order: %v", got)
	}

	q.SetShuffle(true)
	if q.order[0] != 0 || q.index != 0 {
		t.Fatalf("shuffle must anchor active item at order[0], order=%v idx=%d", q.order, q.index)
	}
	q.SetShuffle(false)

	q.SetRepeat(domain.RepeatOne)
	if nxt, ok := q.AdvanceNext(false); !ok || nxt.Key != t1.Key {
		t.Fatalf("repeat-one auto advance should replay current, got %+v %v", nxt, ok)
	}
	if nxt, ok := q.AdvanceNext(true); !ok || nxt.Key != t3.Key {
		t.Fatalf("repeat-one manual advance should skip forward, got %+v %v", nxt, ok)
	}

	q.SetRepeat(domain.RepeatAll)
	removedCur, next, hasNext := q.RemoveAt(1)
	if !removedCur || !hasNext || next.Key != t2.Key {
		t.Fatalf("unexpected remove result: removed=%v hasNext=%v next=%+v", removedCur, hasNext, next)
	}
}

func TestQueuePeekNextMatchesAdvanceWithoutMutation(t *testing.T) {
	q := newQueueState()
	t1, t2, t3 := sampleTrack("1", 1000), sampleTrack("2", 1000), sampleTrack("3", 1000)
	if cur, ok := q.Set([]domain.Track{t1, t2, t3}, 0); !ok || cur.Key != t1.Key {
		t.Fatalf("unexpected initial current: %+v %v", cur, ok)
	}

	peek, ok := q.PeekNext(false)
	if !ok || peek.Key != t2.Key {
		t.Fatalf("PeekNext = %+v %v, want track 2", peek, ok)
	}
	if q.index != 0 {
		t.Fatalf("PeekNext mutated queue index: %d", q.index)
	}
	if next, advanced := q.AdvanceNext(false); !advanced || next.Key != peek.Key {
		t.Fatalf("AdvanceNext = %+v %v, want peeked %+v", next, advanced, peek)
	}

	q.SetShuffle(true)
	peek, ok = q.PeekNext(false)
	if !ok {
		t.Fatal("PeekNext should predict the next shuffled track")
	}
	orderBefore := make([]int, len(q.order))
	copy(orderBefore, q.order)
	next, advanced := q.AdvanceNext(false)
	if !advanced || next.Key != peek.Key {
		t.Fatalf("shuffled AdvanceNext = %+v %v, want peeked %+v", next, advanced, peek)
	}
	for idx := range orderBefore {
		if q.order[idx] != orderBefore[idx] {
			t.Fatal("peeking mutated the shuffle order")
		}
	}

	q.SetRepeat(domain.RepeatOne)
	cur, _ := q.Current()
	if peek, ok := q.PeekNext(false); !ok || peek.Key != cur.Key {
		t.Fatalf("repeat-one PeekNext = %+v %v, want current", peek, ok)
	}
}

func TestEngineLoadTimeoutStopsAndAllowsRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var attempts int
		var notices []string
		var stopped atomic.Int32
		var streamCtx context.Context
		eng := New(Options{
			Opener: funcOpener(func(ctx context.Context, _ domain.Track) (*source.StreamHandle, error) {
				attempts++
				if attempts == 1 {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				streamCtx = ctx
				return &source.StreamHandle{Reader: bytes.NewReader(nil)}, nil
			}),
			decodeFunc: func(io.ReadSeeker) (audio.Decoder, string, error) {
				return &fakeDecoder{}, "fake", nil
			},
			buildBackend: func(dec audio.Decoder) playerBackend {
				return &fakeBackend{dec: dec, dur: 4 * time.Minute}
			},
			OnChange: func(s domain.PlaybackSnapshot) {
				if s.Status == domain.PlaybackStopped {
					stopped.Add(1)
				}
			},
			OnError: func(msg string) { notices = append(notices, msg) },
		})
		defer eng.Close()

		track := sampleTrack("slow", 240000)
		eng.PlayTracks([]domain.Track{track}, 0)
		synctest.Wait()
		if got := eng.Snapshot().Status; got != domain.PlaybackLoading {
			t.Fatalf("expected loading before timeout, got %v", got)
		}
		time.Sleep(defaultLoadTimeout)
		synctest.Wait()
		snap := eng.Snapshot()
		if snap.Status != domain.PlaybackStopped || stopped.Load() != 1 || snap.Current == nil || snap.Current.Key != track.Key {
			t.Fatalf("timeout should publish stopped once and keep the track queued: %+v", snap)
		}
		if len(notices) != 1 || !strings.Contains(notices[0], "超时") {
			t.Fatalf("expected one timeout notice, got %v", notices)
		}

		eng.Play()
		synctest.Wait()
		time.Sleep(defaultLoadTimeout + time.Second)
		synctest.Wait()
		if eng.Snapshot().Status != domain.PlaybackPlaying || streamCtx == nil || streamCtx.Err() != nil || len(notices) != 1 {
			t.Fatalf("retry should keep playing past the load deadline: status=%v notices=%v", eng.Snapshot().Status, notices)
		}
	})
}

func TestEngineLoadTimeoutDiscardsLateDecoder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		closer := &trackingCloser{}
		dec := &fakeDecoder{}
		var errors atomic.Int32
		eng := New(Options{
			Opener: funcOpener(func(context.Context, domain.Track) (*source.StreamHandle, error) {
				return &source.StreamHandle{Reader: bytes.NewReader(nil), Closer: closer}, nil
			}),
			decodeFunc: func(io.ReadSeeker) (audio.Decoder, string, error) {
				<-gate // A decoder may not observe cancellation until it returns.
				return dec, "fake", nil
			},
			buildBackend: func(audio.Decoder) playerBackend {
				t.Error("late decoder must not start playback")
				return nil
			},
			OnError: func(string) { errors.Add(1) },
		})
		defer eng.Close()
		eng.PlayTracks([]domain.Track{sampleTrack("slow", 60000)}, 0)
		synctest.Wait()
		time.Sleep(defaultLoadTimeout)
		synctest.Wait()
		if eng.Snapshot().Status != domain.PlaybackStopped || errors.Load() != 1 {
			t.Error("timeout must stop loading even while decode is blocked")
		}
		close(gate)
		synctest.Wait()
		if !dec.closed.Load() || closer.closed.Load() != 1 || errors.Load() != 1 || eng.Snapshot().Status != domain.PlaybackStopped {
			t.Fatal("late result must only release the decoder and stream")
		}
	})
}

func TestEngineCanceledLoadsStaySilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		eng := New(Options{
			Opener: funcOpener(func(ctx context.Context, _ domain.Track) (*source.StreamHandle, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			}),
			OnError: func(msg string) { t.Errorf("unexpected error after cancellation: %s", msg) },
		})
		defer eng.Close()
		eng.PlayTracks([]domain.Track{sampleTrack("a", 60000), sampleTrack("b", 60000)}, 0)
		time.Sleep(defaultLoadTimeout / 2)
		eng.PlayQueueIndex(1)
		time.Sleep(defaultLoadTimeout / 2)
		synctest.Wait()
		if snap := eng.Snapshot(); snap.Status != domain.PlaybackLoading || snap.QueueIndex != 1 {
			t.Fatalf("previous timeout affected the next track: %+v", snap)
		}
		eng.Pause()
		time.Sleep(defaultLoadTimeout)
		synctest.Wait()
		if got := eng.Snapshot().Status; got != domain.PlaybackPaused {
			t.Fatalf("expected paused, got %v", got)
		}
		eng.Play()
		synctest.Wait()
		eng.Stop()
		time.Sleep(defaultLoadTimeout)
		synctest.Wait()
		if got := eng.Snapshot().Status; got != domain.PlaybackStopped {
			t.Fatalf("expected stopped, got %v", got)
		}
	})
}

func TestEngineStaleGenerationDiscardedAndClosed(t *testing.T) {
	firstGate := make(chan struct{})
	started := make(chan struct{})
	firstCloser := &trackingCloser{}
	secondCloser := &trackingCloser{}
	var mu sync.Mutex
	var backends []*fakeBackend

	eng := New(Options{
		Opener: funcOpener(func(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
			if track.ItemID == "slow" {
				close(started)
				<-firstGate
				return &source.StreamHandle{Reader: bytes.NewReader(nil), Closer: firstCloser}, nil
			}
			return &source.StreamHandle{Reader: bytes.NewReader(nil), Closer: secondCloser}, nil
		}),
		decodeFunc: func(io.ReadSeeker) (audio.Decoder, string, error) {
			return &fakeDecoder{samples: make([]float32, 64)}, "fake", nil
		},
		buildBackend: func(dec audio.Decoder) playerBackend {
			fb := &fakeBackend{dec: dec, dur: 10 * time.Second}
			mu.Lock()
			backends = append(backends, fb)
			mu.Unlock()
			return fb
		},
		tickInterval: 20 * time.Millisecond,
	})
	defer eng.Close()

	slow := sampleTrack("slow", 10000)
	fast := sampleTrack("fast", 10000)
	eng.PlayTracks([]domain.Track{slow, fast}, 0)
	<-started // Exercise an in-flight open, not a canceled, unstarted job.
	eng.PlayQueueIndex(1)

	waitFor(t, time.Second, func() bool {
		snap := eng.Snapshot()
		return snap.Status == domain.PlaybackPlaying && snap.Current != nil && snap.Current.Key == fast.Key
	}, "expected fast track to become active")

	close(firstGate)
	waitFor(t, time.Second, func() bool {
		return firstCloser.closed.Load() == 1
	}, "expected stale slow stream handle to be closed immediately")

	mu.Lock()
	if len(backends) != 1 {
		mu.Unlock()
		t.Fatalf("expected exactly 1 backend created, got %d", len(backends))
	}
	firstActive := backends[0]
	mu.Unlock()

	eng.Close()
	if secondCloser.closed.Load() != 1 || !firstActive.closed {
		t.Fatalf("expected active backend and stream closed on engine.Close()")
	}
}

func TestEngineSpeedLoopPrefsAndSessionRestore(t *testing.T) {
	var mu sync.Mutex
	var backends []*fakeBackend
	var savedKey domain.TrackKey
	var savedPrefs domain.TrackAudioPrefs
	openCalls := atomic.Int32{}

	t1 := sampleTrack("a", 60000)
	t2 := sampleTrack("b", 90000)
	eng := New(Options{
		Opener: funcOpener(func(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
			openCalls.Add(1)
			return &source.StreamHandle{
				Reader:        bytes.NewReader(nil),
				Closer:        &trackingCloser{},
				BufferedRatio: func() float64 { return 0.75 },
			}, nil
		}),
		decodeFunc: func(io.ReadSeeker) (audio.Decoder, string, error) {
			return &fakeDecoder{}, "fake", nil
		},
		buildBackend: func(dec audio.Decoder) playerBackend {
			fb := &fakeBackend{dec: dec, dur: 90 * time.Second}
			mu.Lock()
			backends = append(backends, fb)
			mu.Unlock()
			return fb
		},
		OnPrefsChanged: func(k domain.TrackKey, p domain.TrackAudioPrefs) {
			mu.Lock()
			savedKey = k
			savedPrefs = p
			mu.Unlock()
		},
		InitialSpeed:   1.25,
		PreservesPitch: true,
		tickInterval:   20 * time.Millisecond,
	})
	defer eng.Close()

	eng.RestoreSession(
		map[domain.TrackKey]domain.Track{t1.Key: t1, t2.Key: t2},
		domain.PlaybackSession{
			QueueKeys:    []domain.TrackKey{t1.Key, t2.Key},
			CurrentIndex: 1,
			PositionMS:   15000,
			Volume:       0.6,
			RepeatMode:   domain.RepeatAll,
		},
	)
	if openCalls.Load() != 0 {
		t.Fatal("RestoreSession must stay lazy and not open streams until Play")
	}
	eng.Play()
	waitFor(t, time.Second, func() bool {
		return eng.Snapshot().Status == domain.PlaybackPlaying
	}, "expected restored session to start playing")

	mu.Lock()
	fb := backends[0]
	mu.Unlock()
	if fb.Position() != 15*time.Second || fb.speed != 1.25 || !fb.preservesPitch {
		t.Fatalf("unexpected backend init: pos=%v speed=%v pitch=%v", fb.Position(), fb.speed, fb.preservesPitch)
	}

	eng.SeekMS(20000)
	eng.SetLoopPointA()
	eng.SeekMS(40000)
	eng.SetLoopPointB()
	eng.SetTrackGainDB(2.5)
	if !fb.loop || fb.loopStart != 20*time.Second || fb.loopEnd != 40*time.Second {
		t.Fatalf("expected A-B loop applied to backend, got loop=%v [%v, %v]", fb.loop, fb.loopStart, fb.loopEnd)
	}
	mu.Lock()
	if savedKey != t2.Key || savedPrefs.GainOffsetDB != 2.5 || savedPrefs.LoopStartMS != 20000 || savedPrefs.LoopEndMS != 40000 {
		mu.Unlock()
		t.Fatalf("unexpected saved track prefs: key=%q prefs=%+v", savedKey, savedPrefs)
	}
	mu.Unlock()

	eng.ClearLoopRange()
	if fb.loop || eng.Snapshot().LoopActive {
		t.Fatal("expected ClearLoopRange to disable backend loop")
	}

	// Simulate EOF advancing to t1 under RepeatAll and ensure stale fireEnd does nothing.
	fb.fireEnd()
	waitFor(t, time.Second, func() bool {
		snap := eng.Snapshot()
		return snap.Status == domain.PlaybackPlaying && snap.Current != nil && snap.Current.Key == t1.Key
	}, "expected RepeatAll end callback to wrap to t1")
	fb.fireEnd()
	time.Sleep(25 * time.Millisecond)
	if snap := eng.Snapshot(); snap.Current == nil || snap.Current.Key != t1.Key {
		t.Fatalf("stale OnEnd callback must be ignored, got %+v", snap.Current)
	}
}

func TestEngineCrossfadeFadesOutAndClosesPrevious(t *testing.T) {
	var mu sync.Mutex
	var backends []*fakeBackend

	eng := New(Options{
		Opener: funcOpener(func(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
			return &source.StreamHandle{Reader: bytes.NewReader(nil), Closer: &trackingCloser{}}, nil
		}),
		decodeFunc: func(io.ReadSeeker) (audio.Decoder, string, error) {
			return &fakeDecoder{}, "fake", nil
		},
		buildBackend: func(dec audio.Decoder) playerBackend {
			fb := &fakeBackend{dec: dec, dur: 10 * time.Second}
			mu.Lock()
			backends = append(backends, fb)
			mu.Unlock()
			return fb
		},
		CrossfadeOn:  true,
		CrossfadeSec: 0.12,
		tickInterval: 15 * time.Millisecond,
		fadeStep:     10 * time.Millisecond,
	})
	defer eng.Close()

	t1 := sampleTrack("1", 10000)
	t2 := sampleTrack("2", 10000)
	eng.PlayTracks([]domain.Track{t1, t2}, 0)
	waitFor(t, time.Second, func() bool {
		return eng.Snapshot().Status == domain.PlaybackPlaying
	}, "expected first track playing")

	mu.Lock()
	first := backends[0]
	mu.Unlock()
	first.Seek(9920 * time.Millisecond)

	waitFor(t, time.Second, func() bool {
		snap := eng.Snapshot()
		first.mu.Lock()
		closed := first.closed
		first.mu.Unlock()
		return closed && snap.Status == domain.PlaybackPlaying && snap.Current != nil && snap.Current.Key == t2.Key
	}, "expected crossfade to start track 2 and close faded-out track 1")
}

func TestEngineStreamContextOutlivesLoadAndCancelsOnStop(t *testing.T) {
	var mu sync.Mutex
	var streamCtx context.Context

	eng := New(Options{
		Opener: funcOpener(func(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
			mu.Lock()
			streamCtx = ctx
			mu.Unlock()
			return &source.StreamHandle{Reader: bytes.NewReader(nil), Closer: &trackingCloser{}}, nil
		}),
		decodeFunc: func(io.ReadSeeker) (audio.Decoder, string, error) {
			return &fakeDecoder{}, "fake", nil
		},
		buildBackend: func(dec audio.Decoder) playerBackend {
			return &fakeBackend{dec: dec, dur: 4 * time.Minute}
		},
		tickInterval: 20 * time.Millisecond,
	})
	defer eng.Close()

	eng.PlayTracks([]domain.Track{sampleTrack("long", 240000)}, 0)
	waitFor(t, time.Second, func() bool {
		return eng.Snapshot().Status == domain.PlaybackPlaying
	}, "expected track playing")

	mu.Lock()
	gotCtx := streamCtx
	mu.Unlock()
	if gotCtx == nil {
		t.Fatal("expected stream context captured")
	}
	if _, hasDeadline := gotCtx.Deadline(); hasDeadline {
		t.Fatal("stream context must NOT carry the short load timeout deadline after playback starts")
	}
	if gotCtx.Err() != nil {
		t.Fatalf("stream context should stay active during playback, got %v", gotCtx.Err())
	}

	eng.Stop()
	waitFor(t, time.Second, func() bool {
		return gotCtx.Err() != nil
	}, "expected Stop() to cancel active stream context")
}

func TestEngineMarksLoopAPointAtZero(t *testing.T) {
	track := sampleTrack("loop-a-zero", 60_000)
	eng := New(Options{})
	defer eng.Close()
	eng.RestoreSession(
		map[domain.TrackKey]domain.Track{track.Key: track},
		domain.PlaybackSession{QueueKeys: []domain.TrackKey{track.Key}, CurrentIndex: 0},
	)

	eng.SetLoopPointA()
	snap := eng.Snapshot()
	if !snap.LoopASet || snap.LoopStartMS != 0 || snap.LoopActive {
		t.Fatalf("A at 0:00 must be marked as set but not yet active, got %+v", snap)
	}

	eng.SetLoopPointB() // same playhead: B must be rejected
	if snap := eng.Snapshot(); snap.LoopActive || snap.LoopEndMS != 0 {
		t.Fatalf("B must not activate at the same position as A, got %+v", snap)
	}

	eng.ClearLoopRange()
	if snap := eng.Snapshot(); snap.LoopASet || snap.LoopStartMS != 0 {
		t.Fatalf("clearing the loop must unset A, got %+v", snap)
	}
}

func TestEngineUpdateTrackCoverPatchesQueueAndSnapshot(t *testing.T) {
	track := sampleTrack("cover", 60_000)
	eng := New(Options{})
	defer eng.Close()
	eng.RestoreSession(
		map[domain.TrackKey]domain.Track{track.Key: track},
		domain.PlaybackSession{QueueKeys: []domain.TrackKey{track.Key}, CurrentIndex: 0},
	)

	eng.UpdateTrackCover(track.Key, "resolved-cover.jpg")
	if snap := eng.Snapshot(); snap.Current == nil || snap.Current.CoverRef != "resolved-cover.jpg" {
		t.Fatalf("expected queue and snapshot cover patched, got %+v", snap.Current)
	}
	// Empty refs must never clear a resolved cover.
	eng.UpdateTrackCover(track.Key, "")
	if snap := eng.Snapshot(); snap.Current == nil || snap.Current.CoverRef != "resolved-cover.jpg" {
		t.Fatalf("empty cover ref must be ignored, got %+v", snap.Current)
	}
	eng.UpdateTrackCover("local:missing", "other.jpg")
	if snap := eng.Snapshot(); snap.Current.CoverRef != "resolved-cover.jpg" {
		t.Fatalf("unknown key must not touch current cover, got %+v", snap.Current)
	}
}

func TestQueueRefreshAndUnlockArtwork(t *testing.T) {
	tr := sampleTrack("art", 1000)
	tr.SourceID = "local"
	tr.Key = "local:art"
	tr.CoverRef = "locked-0123456789abcdef.jpg"
	e := New(Options{})
	defer e.Close()
	e.RestoreSession(map[domain.TrackKey]domain.Track{tr.Key: tr}, domain.PlaybackSession{QueueKeys: []domain.TrackKey{tr.Key, tr.Key}, CurrentIndex: 1})
	e.RefreshQueueCovers(map[domain.TrackKey]string{tr.Key: "new.jpg"})
	pb := e.Snapshot()
	if len(pb.Queue) != 2 || pb.Queue[0].CoverRef != "new.jpg" || pb.Queue[1].CoverRef != "new.jpg" || pb.Current.CoverRef != "new.jpg" {
		t.Fatal(pb.Queue)
	}
	e.ReplaceTrackCover(tr.Key, "")
	if e.Snapshot().Current.CoverRef != "" {
		t.Fatal("explicit unlock retained obsolete picture")
	}
}
