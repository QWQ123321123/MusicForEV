package player

import (
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	"musicforev/internal/domain"
	"musicforev/internal/source"
)

const (
	defaultTickInterval  = 100 * time.Millisecond
	defaultFadeStep      = 25 * time.Millisecond
	manualSwitchFadeOut  = 120 * time.Millisecond
	prevRestartThreshold = 3000 // ms
	defaultLoadTimeout   = 30 * time.Second
)

var audioLatencyOnce sync.Once

// AACSupported reports whether the build includes mygo/audio/aac decoding (disabled with -tags noaac).
func AACSupported() bool {
	return aacSupported
}

// StreamOpener opens a seekable stream handle for a queued track.
type StreamOpener interface {
	OpenStream(ctx context.Context, track domain.Track) (*source.StreamHandle, error)
}

// PrefsLookup fetches persisted per-track loudness offset and A-B loop bookmarks off the UI thread.
type PrefsLookup func(ctx context.Context, key domain.TrackKey) (domain.TrackAudioPrefs, error)

// Options configures a player Engine instance.
type Options struct {
	Opener      StreamOpener
	PrefsLookup PrefsLookup
	// OnChange receives an immutable snapshot. Clone it before editing any tracks.
	OnChange       func(domain.PlaybackSnapshot)
	OnError        func(string)
	OnPrefsChanged func(domain.TrackKey, domain.TrackAudioPrefs)
	InitialSpeed   float64
	PreservesPitch bool
	CrossfadeOn    bool
	CrossfadeSec   float64
	PluginGains    map[string]float64
	Sound          domain.SoundSettings
	DSPStages      []DSPStage

	// Test seams (left nil in production).
	decodeFunc   func(io.ReadSeeker) (audio.Decoder, string, error)
	buildBackend func(audio.Decoder) playerBackend
	tickInterval time.Duration
	fadeStep     time.Duration
	manualFade   time.Duration
}

type playerBackend interface {
	Play()
	Pause()
	Stop()
	Close()
	Seek(time.Duration)
	Position() time.Duration
	Duration() time.Duration
	Playing() bool
	SetVolume(float64)
	SetSpeed(float64)
	SetPreservesPitch(bool)
	SetLoop(bool)
	SetLoopRange(start, end time.Duration)
	OnEnd(func()) func()
}

type realBackend struct {
	p *audio.Player
}

func (b realBackend) Play()                                 { b.p.Play() }
func (b realBackend) Pause()                                { b.p.Pause() }
func (b realBackend) Stop()                                 { b.p.Stop() }
func (b realBackend) Close()                                { b.p.Close() }
func (b realBackend) Seek(t time.Duration)                  { b.p.Seek(t) }
func (b realBackend) Position() time.Duration               { return b.p.Position() }
func (b realBackend) Duration() time.Duration               { return b.p.Duration() }
func (b realBackend) Playing() bool                         { return b.p.Playing() }
func (b realBackend) SetVolume(v float64)                   { b.p.SetVolume(v) }
func (b realBackend) SetSpeed(s float64)                    { b.p.SetSpeed(s) }
func (b realBackend) SetPreservesPitch(on bool)             { b.p.SetPreservesPitch(on) }
func (b realBackend) SetLoop(loop bool)                     { b.p.SetLoop(loop) }
func (b realBackend) SetLoopRange(start, end time.Duration) { b.p.SetLoopRange(start, end) }
func (b realBackend) OnEnd(fn func()) func()                { return b.p.OnEnd(fn) }

func defaultBuildBackend(dec audio.Decoder) playerBackend {
	audioLatencyOnce.Do(func() {
		audio.SetLatency(audio.LatencyPlayback)
	})
	return realBackend{p: audio.NewPlayer(dec)}
}

type activeStream struct {
	gen           uint64
	backend       playerBackend
	dsp           *dspDecoder
	bufferedRatio func() float64
	offEnd        func()
	fadeInCancel  context.CancelFunc
	fadeGain      float64
}

func (a *activeStream) cancelFadeIn() {
	if a != nil && a.fadeInCancel != nil {
		a.fadeInCancel()
		a.fadeInCancel = nil
	}
}

// Engine coordinates queue sequencing, single-generation async track loading, DSP gain/energy processing,
// dual-player crossfading, pitch-preserving playback speed, and A-B loop points.
type Engine struct {
	opener         StreamOpener
	prefsLookup    PrefsLookup
	onChange       func(domain.PlaybackSnapshot)
	onError        func(string)
	onPrefsChanged func(domain.TrackKey, domain.TrackAudioPrefs)
	decodeFunc     func(io.ReadSeeker) (audio.Decoder, string, error)
	buildBackend   func(audio.Decoder) playerBackend
	sound          soundControl
	stages         []DSPStage
	tickInterval   time.Duration
	fadeStep       time.Duration
	manualFade     time.Duration

	mu         sync.Mutex
	closed     bool
	generation uint64
	loadCancel context.CancelFunc
	queue      *queueState
	loadError  string
	sleep      sleepState
	undo       *clearedQueue

	status             domain.PlaybackStatus
	positionMS         int64
	durationMS         int64
	bufferedRatio      float64
	volume             float64
	muted              bool
	speed              float64
	preservesPitch     bool
	crossfadeEnabled   bool
	crossfadeSec       float64
	crossfadeTriggered bool
	pluginGains        map[string]float64
	trackGainDB        float64
	loopStartMS        int64
	loopEndMS          int64
	loopASet           bool
	loopActive         bool
	active             *activeStream
	tickerCancel       context.CancelFunc
	fading             *faderHandle

	wg sync.WaitGroup
}

type faderHandle struct {
	backend playerBackend
	gain    float64
	cancel  context.CancelFunc
}

type cancelCloser struct {
	inner  io.Closer
	cancel context.CancelFunc
}

func (c cancelCloser) Close() error {
	if c.cancel != nil {
		c.cancel()
	}
	if c.inner != nil {
		return c.inner.Close()
	}
	return nil
}

// New constructs a stopped Engine ready to restore a saved session or play tracks.
func New(opts Options) *Engine {
	speed := opts.InitialSpeed
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0.5 || speed > 4.0 {
		speed = 1.0
	}
	cfSec := opts.CrossfadeSec
	if math.IsNaN(cfSec) || math.IsInf(cfSec, 0) || cfSec < 0 || cfSec > 12 {
		cfSec = 2.5
	}
	decodeFn := opts.decodeFunc
	if decodeFn == nil {
		decodeFn = decodeMediaStream
	}
	backendFn := opts.buildBackend
	if backendFn == nil {
		backendFn = defaultBuildBackend
	}
	tick := opts.tickInterval
	if tick <= 0 {
		tick = defaultTickInterval
	}
	fadeStep := opts.fadeStep
	if fadeStep <= 0 {
		fadeStep = defaultFadeStep
	}
	manualFade := opts.manualFade
	if manualFade < 0 {
		manualFade = 0
	} else if opts.buildBackend == nil && manualFade == 0 {
		manualFade = manualSwitchFadeOut
	}
	gains := make(map[string]float64, len(opts.PluginGains))
	for k, v := range opts.PluginGains {
		gains[k] = clampGainDB(v)
	}
	e := &Engine{
		opener:           opts.Opener,
		prefsLookup:      opts.PrefsLookup,
		onChange:         opts.OnChange,
		onError:          opts.OnError,
		onPrefsChanged:   opts.OnPrefsChanged,
		decodeFunc:       decodeFn,
		buildBackend:     backendFn,
		stages:           slices.Clone(opts.DSPStages),
		tickInterval:     tick,
		fadeStep:         fadeStep,
		manualFade:       manualFade,
		queue:            newQueueState(),
		status:           domain.PlaybackStopped,
		volume:           domain.DefaultPlaybackSession().Volume,
		speed:            speed,
		preservesPitch:   opts.PreservesPitch,
		crossfadeEnabled: opts.CrossfadeOn,
		crossfadeSec:     cfSec,
		pluginGains:      gains,
	}
	e.SetSound(opts.Sound)
	return e
}

// SetSound publishes one immutable configuration to both sides of a crossfade.
func (e *Engine) SetSound(settings domain.SoundSettings) {
	next := settings.Normalized()
	e.sound.Store(&next)
}

// RestoreSession reloads saved queue items, volume, mode flags, and a lazy paused playhead without opening audio output.
func (e *Engine) RestoreSession(tracksByKey map[domain.TrackKey]domain.Track, raw domain.PlaybackSession) {
	session := raw.Normalize()
	tracks := make([]domain.Track, 0, len(session.QueueKeys))
	// Count survivors before the saved slot. If it is gone, use the next
	// surviving track (or the last one), but never borrow the old playhead.
	mappedIndex := 0
	var pos int64
	for i, key := range session.QueueKeys {
		tr, ok := tracksByKey[key]
		if !ok {
			continue
		}
		if i < session.CurrentIndex {
			mappedIndex++
		} else if i == session.CurrentIndex && tr.Key == key {
			pos = session.PositionMS
		}
		tracks = append(tracks, tr)
	}

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.generation++
	e.cancelLoadLocked()
	toClose := e.detachActiveLocked(0)
	e.stopTickerLocked()

	e.loadError = ""
	e.dropUndoLocked()
	e.volume = clampUnit(session.Volume)
	e.muted = session.Muted
	e.queue.SetRepeat(session.RepeatMode)
	e.queue.SetShuffle(session.Shuffle)
	if len(tracks) == 0 {
		e.queue.Clear()
		e.status = domain.PlaybackStopped
		e.positionMS = 0
		e.durationMS = 0
	} else {
		cur, _ := e.queue.Set(tracks, mappedIndex)
		e.status = domain.PlaybackPaused
		e.durationMS = max(cur.DurationMS, 0)
		if e.durationMS > 0 && pos > e.durationMS {
			pos = e.durationMS
		}
		e.positionMS = pos
	}
	e.bufferedRatio = 0
	e.trackGainDB = 0
	e.loopStartMS = 0
	e.loopEndMS = 0
	e.loopASet = false
	e.loopActive = false
	e.crossfadeTriggered = false
	snap := e.snapshotLocked()
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// Snapshot returns a detached playback state copy suitable for rendering a single UI frame.
func (e *Engine) Snapshot() domain.PlaybackSnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.refreshActiveMetricsLocked()
	snap := e.snapshotLocked()
	snap.Queue = slices.Clone(snap.Queue)
	return snap
}

// Session exports the current restorable queue and playhead state for SQLite persistence.
func (e *Engine) Session() domain.PlaybackSession {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.refreshActiveMetricsLocked()
	return domain.PlaybackSession{
		SchemaVersion: domain.SessionSchemaVersion,
		QueueKeys:     e.queue.Keys(),
		CurrentIndex:  e.queue.index,
		PositionMS:    e.positionMS,
		Volume:        e.volume,
		Muted:         e.muted,
		RepeatMode:    e.queue.repeat,
		Shuffle:       e.queue.shuffle,
	}.Normalize()
}

// PlayTracks replaces the queue with tracks and starts playing startIdx immediately.
func (e *Engine) PlayTracks(tracks []domain.Track, startIdx int) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	tr, ok := e.queue.Set(tracks, startIdx)
	if !ok {
		e.mu.Unlock()
		e.Stop()
		return
	}
	fadeOut := e.manualFadeIfPlayingLocked()
	toClose, snap := e.startTrackLocked(tr, 0, fadeOut, 0)
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// PlayQueueIndex switches playback to item idx within the current queue.
func (e *Engine) PlayQueueIndex(idx int) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	tr, ok := e.queue.PlayIndex(idx)
	if !ok {
		e.mu.Unlock()
		return
	}
	fadeOut := e.manualFadeIfPlayingLocked()
	toClose, snap := e.startTrackLocked(tr, 0, fadeOut, 0)
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// PlayNext queues track right after the active item, starting immediately if the queue was empty.
func (e *Engine) PlayNext(track domain.Track) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	becameActive := e.queue.PlayNext(track)
	var toClose playerBackend
	var snap domain.PlaybackSnapshot
	if becameActive {
		toClose, snap = e.startTrackLocked(track, 0, 0, 0)
	} else {
		snap = e.snapshotLocked()
	}
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// Enqueue appends track to the end of the queue, starting immediately if the queue was empty.
func (e *Engine) Enqueue(track domain.Track) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	becameActive := e.queue.Enqueue(track)
	var toClose playerBackend
	var snap domain.PlaybackSnapshot
	if becameActive {
		toClose, snap = e.startTrackLocked(track, 0, 0, 0)
	} else {
		snap = e.snapshotLocked()
	}
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// RemoveQueueIndex removes item idx from the queue, advancing or stopping if it was active.
func (e *Engine) RemoveQueueIndex(idx int) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	wasPlaying := e.status == domain.PlaybackPlaying || e.status == domain.PlaybackLoading
	removedCurrent, next, hasNext := e.queue.RemoveAt(idx)
	var toClose playerBackend
	var snap domain.PlaybackSnapshot
	if removedCurrent {
		if len(e.queue.items) == 0 && e.sleepAtBoundaryLocked() {
			e.cancelSleepLocked()
		}
		e.loadError = ""
		if hasNext && wasPlaying {
			toClose, snap = e.startTrackLocked(next, 0, e.manualFadeIfPlayingLocked(), 0)
		} else {
			e.generation++
			e.cancelLoadLocked()
			toClose = e.detachActiveLocked(0)
			e.stopTickerLocked()
			e.positionMS = 0
			e.bufferedRatio = 0
			e.crossfadeTriggered = false
			if hasNext {
				e.status = domain.PlaybackPaused
				e.durationMS = max(next.DurationMS, 0)
			} else {
				e.status = domain.PlaybackStopped
				e.durationMS = 0
			}
			snap = e.snapshotLocked()
		}
	} else {
		snap = e.snapshotLocked()
	}
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// ClearQueue empties the queue and halts active playback.
func (e *Engine) ClearQueue() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.generation++
	e.cancelLoadLocked()
	toClose := e.detachActiveLocked(0)
	e.stopTickerLocked()
	e.rememberClearLocked()
	e.loadError = ""
	e.cancelSleepLocked()
	e.queue.Clear()
	e.status = domain.PlaybackStopped
	e.positionMS = 0
	e.durationMS = 0
	e.bufferedRatio = 0
	e.trackGainDB = 0
	e.loopStartMS = 0
	e.loopEndMS = 0
	e.loopASet = false
	e.loopActive = false
	e.crossfadeTriggered = false
	snap := e.snapshotLocked()
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// Play resumes the active track or lazily opens the queued track at its stored playhead position.
func (e *Engine) Play() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	if e.active != nil {
		if e.status != domain.PlaybackPlaying {
			e.active.cancelFadeIn()
			e.active.fadeGain = 1
			e.active.backend.SetVolume(e.effectiveVolumeLocked())
			e.active.backend.Play()
			e.status = domain.PlaybackPlaying
			e.ensureTickerLocked()
		}
		snap := e.snapshotLocked()
		e.mu.Unlock()
		e.emitChange(snap)
		return
	}
	if e.status == domain.PlaybackLoading {
		e.mu.Unlock()
		return
	}
	tr, ok := e.queue.Current()
	if !ok {
		e.mu.Unlock()
		return
	}
	startMS := int64(0)
	if (e.status == domain.PlaybackPaused || e.loadError != "") && e.positionMS > 0 {
		startMS = e.positionMS
	}
	toClose, snap := e.startTrackLocked(tr, startMS, 0, 0)
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// Pause halts playback while keeping the active decoder and playhead intact.
func (e *Engine) Pause() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.pauseLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()
	e.emitChange(snap)
}

func (e *Engine) pauseLocked() {
	e.retireFadeLocked()
	if e.status == domain.PlaybackLoading {
		e.generation++
		e.cancelLoadLocked()
		e.status = domain.PlaybackPaused
		return
	}
	if e.active == nil || e.status != domain.PlaybackPlaying {
		return
	}
	e.refreshActiveMetricsLocked()
	e.active.cancelFadeIn()
	e.active.backend.Pause()
	e.status = domain.PlaybackPaused
	e.stopTickerLocked()
}

// TogglePlayPause flips between playing and paused states.
func (e *Engine) TogglePlayPause() {
	e.mu.Lock()
	status := e.status
	e.mu.Unlock()
	if status == domain.PlaybackPlaying || status == domain.PlaybackLoading {
		e.Pause()
		return
	}
	e.Play()
}

// Stop releases the active backend and resets playhead position to zero without clearing the queue.
func (e *Engine) Stop() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.generation++
	e.cancelLoadLocked()
	toClose := e.detachActiveLocked(0)
	e.stopTickerLocked()
	e.loadError = ""
	e.status = domain.PlaybackStopped
	e.positionMS = 0
	e.bufferedRatio = 0
	e.crossfadeTriggered = false
	snap := e.snapshotLocked()
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// Next manually skips to the next queued item according to shuffle and repeat-all settings.
func (e *Engine) Next() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	tr, ok := e.queue.AdvanceNext(true)
	if !ok {
		e.mu.Unlock()
		return
	}
	fadeOut := e.manualFadeIfPlayingLocked()
	toClose, snap := e.startTrackLocked(tr, 0, fadeOut, 0)
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// Prev restarts the current track when past 3 seconds, otherwise switches to the previous item.
func (e *Engine) Prev() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.refreshActiveMetricsLocked()
	cur, hasCur := e.queue.Current()
	if !hasCur {
		e.mu.Unlock()
		return
	}
	if e.positionMS > prevRestartThreshold {
		if e.active != nil {
			e.active.backend.Seek(0)
			e.positionMS = 0
			e.crossfadeTriggered = false
			if e.status != domain.PlaybackPlaying {
				e.active.fadeGain = 1
				e.active.backend.SetVolume(e.effectiveVolumeLocked())
				e.active.backend.Play()
				e.status = domain.PlaybackPlaying
				e.ensureTickerLocked()
			}
			snap := e.snapshotLocked()
			e.mu.Unlock()
			e.emitChange(snap)
			return
		}
		toClose, snap := e.startTrackLocked(cur, 0, 0, 0)
		e.mu.Unlock()
		closeBackendSafe(toClose)
		e.emitChange(snap)
		return
	}
	tr, ok := e.queue.AdvancePrev()
	if !ok {
		e.mu.Unlock()
		return
	}
	fadeOut := e.manualFadeIfPlayingLocked()
	toClose, snap := e.startTrackLocked(tr, 0, fadeOut, 0)
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

// SeekMS moves the playhead to posMS (clamped within [0, DurationMS] when duration is known).
func (e *Engine) SeekMS(posMS int64) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	if posMS < 0 {
		posMS = 0
	}
	if e.durationMS > 0 && posMS > e.durationMS {
		posMS = e.durationMS
	}
	e.positionMS = posMS
	e.crossfadeTriggered = false
	if e.active != nil {
		e.active.backend.Seek(time.Duration(posMS) * time.Millisecond)
	}
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// SetVolume updates output gain in [0, 1] and automatically unmutes when raised above zero while muted.
func (e *Engine) SetVolume(v float64) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.volume = clampUnit(v)
	if e.volume > 0 && e.muted {
		e.muted = false
	}
	e.applyVolumeLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// ToggleMute toggles muted audio output without discarding the configured volume level.
func (e *Engine) ToggleMute() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.muted = !e.muted
	e.applyVolumeLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// Keep the two fade envelopes independent of changes to the master volume.
func (e *Engine) applyVolumeLocked() {
	volume := e.effectiveVolumeLocked()
	if e.active != nil {
		e.active.backend.SetVolume(volume * e.active.fadeGain)
	}
	if e.fading != nil {
		e.fading.backend.SetVolume(volume * e.fading.gain)
	}
}

// SetRepeat assigns the queue repeat mode.
func (e *Engine) SetRepeat(mode domain.RepeatMode) {
	if !mode.Valid() {
		return
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.queue.SetRepeat(mode)
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// CycleRepeat cycles repeat mode off -> all -> one -> off.
func (e *Engine) CycleRepeat() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.queue.CycleRepeat()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// ToggleShuffle enables or disables shuffled queue traversal while keeping the current track anchored.
func (e *Engine) ToggleShuffle() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.queue.ToggleShuffle()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// MyGo allocates a stretcher on the first SetPreservesPitch(true) and keeps it
// for this player. At 1x keep the preference in the engine, not in the mixer.
func (e *Engine) applySpeedLocked(b playerBackend) {
	if e.speed == 1 {
		b.SetSpeed(1)
		b.SetPreservesPitch(false)
		return
	}
	// Enable pitch correction before leaving 1x, not a mixer block later.
	b.SetPreservesPitch(e.preservesPitch)
	b.SetSpeed(e.speed)
}

// SetSpeed changes playback speed within [0.5, 4.0].
func (e *Engine) SetSpeed(speed float64) {
	if math.IsNaN(speed) || math.IsInf(speed, 0) {
		return
	}
	if speed < 0.5 {
		speed = 0.5
	} else if speed > 4.0 {
		speed = 4.0
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.speed = speed
	if e.active != nil {
		e.applySpeedLocked(e.active.backend)
	}
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// SetPreservesPitch controls time-stretching pitch preservation on speed changes.
func (e *Engine) SetPreservesPitch(on bool) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.preservesPitch = on
	if e.active != nil {
		e.applySpeedLocked(e.active.backend)
	}
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// SetCrossfade updates automatic end-of-track crossfade state and overlap duration in seconds.
func (e *Engine) SetCrossfade(enabled bool, sec float64) {
	if math.IsNaN(sec) || math.IsInf(sec, 0) {
		sec = 2.5
	}
	if sec < 0 {
		sec = 0
	} else if sec > 12 {
		sec = 12
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.crossfadeEnabled = enabled
	e.crossfadeSec = sec
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// SetPluginGains refreshes per-source loudness offset adjustments and updates any live decoder immediately.
func (e *Engine) SetPluginGains(gains map[string]float64) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	next := make(map[string]float64, len(gains))
	for k, v := range gains {
		next[k] = clampGainDB(v)
	}
	e.pluginGains = next
	if cur, ok := e.queue.Current(); ok && e.active != nil {
		e.active.dsp.SetGainDB(e.totalGainDBLocked(cur))
	}
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// SetTrackGainDB adjusts the current track's user gain offset in decibels and fires OnPrefsChanged.
func (e *Engine) SetTrackGainDB(db float64) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	cur, ok := e.queue.Current()
	if !ok {
		e.mu.Unlock()
		return
	}
	e.trackGainDB = clampGainDB(db)
	if e.active != nil {
		e.active.dsp.SetGainDB(e.totalGainDBLocked(cur))
	}
	prefs := e.currentPrefsLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitPrefsChanged(cur.Key, prefs)
	e.emitChange(snap)
}

// UpdateTrackCover patches the cached cover reference for a queued track and republishes the snapshot.
func (e *Engine) UpdateTrackCover(key domain.TrackKey, coverRef string) {
	if coverRef != "" {
		e.ReplaceTrackCover(key, coverRef)
	}
}

// RefreshQueueCovers applies a library refresh with one notification, including duplicate queue entries.
// Do not replace transient online artwork with a missing sanitized database URL.
func (e *Engine) RefreshQueueCovers(refs map[domain.TrackKey]string) {
	if len(refs) == 0 {
		return
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	changed := false
	for i, tr := range e.queue.items {
		ref, ok := refs[tr.Key]
		if !ok || tr.CoverRef == ref {
			continue
		}
		if tr.SourceID != "local" && ref == "" && !strings.HasPrefix(tr.CoverRef, domain.LockedCoverPrefix) {
			continue
		}
		e.queue.detach(0)
		e.queue.items[i].CoverRef = ref
		changed = true
	}
	if !changed {
		e.mu.Unlock()
		return
	}
	snap := e.snapshotLocked()
	e.mu.Unlock()
	e.emitChange(snap)
}

// ReplaceTrackCover also permits an explicit return to a missing automatic cover.
func (e *Engine) ReplaceTrackCover(key domain.TrackKey, coverRef string) {
	e.mu.Lock()
	if e.closed || key == "" {
		e.mu.Unlock()
		return
	}
	if !e.queue.UpdateTrackCover(key, coverRef) {
		e.mu.Unlock()
		return
	}
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

// SetLoopPointA marks the current playhead as loop point A for the active track.
func (e *Engine) SetLoopPointA() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	cur, ok := e.queue.Current()
	if !ok {
		e.mu.Unlock()
		return
	}
	e.refreshActiveMetricsLocked()
	e.loopStartMS = max(e.positionMS, 0)
	e.loopASet = true
	if e.loopEndMS <= e.loopStartMS {
		e.loopEndMS = 0
		e.loopActive = false
	} else {
		e.loopActive = true
	}
	e.applyLoopLocked()
	prefs := e.currentPrefsLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitPrefsChanged(cur.Key, prefs)
	e.emitChange(snap)
}

// SetLoopPointB marks the current playhead as loop point B (when strictly after A) and activates looping.
func (e *Engine) SetLoopPointB() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	cur, ok := e.queue.Current()
	if !ok {
		e.mu.Unlock()
		return
	}
	e.refreshActiveMetricsLocked()
	pos := max(e.positionMS, 0)
	if !e.loopASet || pos <= e.loopStartMS {
		e.mu.Unlock()
		return
	}
	e.loopEndMS = pos
	e.loopActive = true
	e.applyLoopLocked()
	prefs := e.currentPrefsLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitPrefsChanged(cur.Key, prefs)
	e.emitChange(snap)
}

// ClearLoopRange removes A-B loop points for the active track and persists the cleared state.
func (e *Engine) ClearLoopRange() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	cur, ok := e.queue.Current()
	if !ok {
		e.mu.Unlock()
		return
	}
	e.loopStartMS = 0
	e.loopEndMS = 0
	e.loopASet = false
	e.loopActive = false
	e.applyLoopLocked()
	prefs := e.currentPrefsLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitPrefsChanged(cur.Key, prefs)
	e.emitChange(snap)
}

// Close cancels pending loads, stops the ticker and every crossfade goroutine, and closes all players.
func (e *Engine) Close() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	e.dropUndoLocked()
	e.cancelSleepLocked()
	e.generation++
	e.cancelLoadLocked()
	toClose := e.detachActiveLocked(0)
	e.stopTickerLocked()
	e.status = domain.PlaybackStopped
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.wg.Wait()
}

func (e *Engine) startTrackLocked(track domain.Track, seekMS int64, fadeOut, fadeIn time.Duration) (playerBackend, domain.PlaybackSnapshot) {
	e.generation++
	gen := e.generation
	e.cancelLoadLocked()
	toClose := e.detachActiveLocked(fadeOut)
	e.stopTickerLocked()

	e.dropUndoLocked()
	e.loadError = ""
	e.status = domain.PlaybackLoading
	e.positionMS = max(seekMS, 0)
	e.durationMS = max(track.DurationMS, 0)
	e.bufferedRatio = 0
	e.trackGainDB = 0
	e.loopStartMS = 0
	e.loopEndMS = 0
	e.loopASet = false
	e.loopActive = false
	e.crossfadeTriggered = false

	streamCtx, streamCancel := context.WithCancel(context.Background())
	// Report timeout even when the opener or decoder is slow to return after cancellation.
	e.wg.Add(1)
	openTimer := time.AfterFunc(defaultLoadTimeout, func() {
		defer e.wg.Done()
		e.failLoad(gen, fmt.Errorf("《%s》加载超时，请重试", trackTitle(track)))
	})
	stopTimeout := func() {
		if openTimer.Stop() {
			e.wg.Done() // The timer callback will not run.
		}
	}
	e.loadCancel = func() {
		stopTimeout()
		streamCancel()
	}
	snap := e.snapshotLocked()

	e.wg.Add(1)
	go e.loadTrackAsync(streamCtx, stopTimeout, streamCancel, gen, track, fadeIn)
	return toClose, snap
}

func (e *Engine) loadTrackAsync(ctx context.Context, stopTimeout func(), streamCancel context.CancelFunc, gen uint64, track domain.Track, fadeIn time.Duration) {
	defer e.wg.Done()
	if e.opener == nil {
		e.failLoad(gen, fmt.Errorf("未配置音频流提供者"))
		return
	}
	handle, err := openWithRetry(ctx, e.opener, track)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		e.failLoad(gen, err)
		return
	}
	if handle == nil || handle.Reader == nil {
		_ = handle.Close()
		e.failLoad(gen, fmt.Errorf("音源返回了空音频流"))
		return
	}
	if !e.isCurrentGen(gen) || ctx.Err() != nil {
		_ = handle.Close()
		return
	}

	var prefs domain.TrackAudioPrefs
	if e.prefsLookup != nil {
		if loaded, perr := e.prefsLookup(ctx, track.Key); perr == nil {
			prefs = loaded.Normalize()
		}
	}
	if !e.isCurrentGen(gen) || ctx.Err() != nil {
		_ = handle.Close()
		return
	}

	dec, _, err := e.decodeFunc(handle.Reader)
	if err != nil {
		_ = handle.Close()
		if ctx.Err() != nil {
			return
		}
		e.failLoad(gen, fmt.Errorf("无法解码《%s》：%w", trackTitle(track), err))
		return
	}

	e.mu.Lock()
	if e.closed || gen != e.generation || ctx.Err() != nil {
		e.mu.Unlock()
		if c, ok := dec.(io.Closer); ok {
			_ = c.Close()
		}
		_ = handle.Close()
		return
	}
	// Stop the open/decode timeout now that playback is starting; the stream's own lifetime
	// is governed by handle.Close() when the track finishes, switches, or stops.
	stopTimeout()
	e.loadCancel = nil
	e.trackGainDB = prefs.GainOffsetDB
	e.loopStartMS = prefs.LoopStartMS
	e.loopEndMS = prefs.LoopEndMS
	e.loopASet = prefs.LoopStartMS > 0
	e.loopActive = prefs.LoopEndMS > prefs.LoopStartMS
	totalGain := e.totalGainDBLocked(track)
	dsp := newDSPDecoder(dec, cancelCloser{inner: handle, cancel: streamCancel}, totalGain, e.stages...)
	dsp.control = &e.sound
	backend := e.buildBackend(dsp)
	if backend == nil {
		e.mu.Unlock()
		_ = dsp.Close()
		e.failLoad(gen, fmt.Errorf("初始化音频输出失败"))
		return
	}

	fadeGain := 1.0
	if fadeIn > 0 {
		fadeGain = 0
	}
	backend.SetVolume(e.effectiveVolumeLocked() * fadeGain)
	e.applySpeedLocked(backend)
	dur := backend.Duration()
	if dur > 0 {
		e.durationMS = dur.Milliseconds()
	}
	// The user may have moved the playhead (including back to zero) during open/decode.
	if e.durationMS > 0 {
		e.positionMS = min(e.positionMS, e.durationMS)
	}
	if e.positionMS > 0 {
		backend.Seek(time.Duration(e.positionMS) * time.Millisecond)
	}
	act := &activeStream{
		gen:           gen,
		backend:       backend,
		dsp:           dsp,
		bufferedRatio: handle.BufferedRatio,
		fadeGain:      fadeGain,
	}
	act.offEnd = backend.OnEnd(func() {
		go e.handleTrackEnd(gen)
	})
	e.active = act
	e.applyLoopLocked()
	e.status = domain.PlaybackPlaying
	if act.bufferedRatio != nil {
		e.bufferedRatio = clampUnit(act.bufferedRatio())
	}
	backend.Play()
	if fadeIn > 0 {
		e.startFadeInLocked(act, fadeIn)
	}
	e.ensureTickerLocked()
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
}

func (e *Engine) failLoad(gen uint64, err error) {
	e.mu.Lock()
	// A timer already firing can race with successful playback or another failure.
	if e.closed || gen != e.generation || e.status != domain.PlaybackLoading {
		e.mu.Unlock()
		return
	}
	e.cancelLoadLocked()
	e.retireFadeLocked()
	e.status = domain.PlaybackStopped
	if err != nil {
		e.loadError = err.Error()
	}
	e.bufferedRatio = 0
	snap := e.snapshotLocked()
	e.mu.Unlock()

	e.emitChange(snap)
	if e.onError != nil && err != nil {
		e.onError(err.Error())
	}
}

func (e *Engine) handleTrackEnd(gen uint64) {
	e.mu.Lock()
	if e.closed || gen != e.generation || e.active == nil || e.active.gen != gen {
		e.mu.Unlock()
		return
	}
	var tr domain.Track
	var ok bool
	if e.sleepAtEndLocked() {
		e.cancelSleepLocked()
	} else {
		tr, ok = e.queue.AdvanceNext(e.sleep.mode == domain.SleepQueue)
	}
	var toClose playerBackend
	var snap domain.PlaybackSnapshot
	if ok {
		toClose, snap = e.startTrackLocked(tr, 0, 0, 0)
	} else {
		e.generation++
		toClose = e.detachActiveLocked(0)
		e.stopTickerLocked()
		e.status = domain.PlaybackStopped
		e.positionMS = e.durationMS
		e.crossfadeTriggered = false
		snap = e.snapshotLocked()
	}
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

func (e *Engine) ensureTickerLocked() {
	if e.tickerCancel != nil || e.closed || e.status != domain.PlaybackPlaying {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.tickerCancel = cancel
	interval := e.tickInterval
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				e.onTick(ctx)
			}
		}
	}()
}

func (e *Engine) stopTickerLocked() {
	if e.tickerCancel != nil {
		e.tickerCancel()
		e.tickerCancel = nil
	}
}

func (e *Engine) onTick(ctx context.Context) {
	e.mu.Lock()
	if ctx.Err() != nil || e.closed || e.status != domain.PlaybackPlaying || e.active == nil {
		e.mu.Unlock()
		return
	}
	e.refreshActiveMetricsLocked()
	var toClose playerBackend
	if e.sleep.fade && time.Until(e.sleep.deadline) <= 30*time.Second {
		e.applyVolumeLocked()
	}
	if e.shouldTriggerCrossfadeLocked() {
		e.crossfadeTriggered = true
		if next, ok := e.queue.AdvanceNext(false); ok {
			dur := time.Duration(e.crossfadeSec * float64(time.Second))
			toClose, _ = e.startTrackLocked(next, 0, dur, dur)
		}
	}
	snap := e.snapshotLocked()
	e.mu.Unlock()

	closeBackendSafe(toClose)
	e.emitChange(snap)
}

func (e *Engine) shouldTriggerCrossfadeLocked() bool {
	if e.sleepAtEndLocked() || e.crossfadeTriggered || !e.crossfadeEnabled || e.crossfadeSec <= 0 {
		return false
	}
	if e.queue.repeat == domain.RepeatOne || e.loopActive || e.durationMS <= 0 {
		return false
	}
	if !e.queue.HasNext(false) {
		return false
	}
	speed := max(e.speed, 0.5)
	remainingSec := float64(e.durationMS-e.positionMS) / 1000.0 / speed
	maxWindow := float64(e.durationMS) / 2000.0 / speed
	window := min(e.crossfadeSec, maxWindow)
	return window > 0 && remainingSec > 0 && remainingSec <= window
}

func (e *Engine) manualFadeIfPlayingLocked() time.Duration {
	if e.status == domain.PlaybackPlaying && e.active != nil {
		return e.manualFade
	}
	return 0
}

func (e *Engine) detachActiveLocked(fadeOut time.Duration) playerBackend {
	e.retireFadeLocked()
	act := e.active
	if act == nil {
		return nil
	}
	e.active = nil
	act.cancelFadeIn()
	if act.offEnd != nil {
		act.offEnd()
		act.offEnd = nil
	}
	if fadeOut > 0 && act.fadeGain > 0 && e.effectiveVolumeLocked() > 0 && !e.closed {
		e.startFadeOutLocked(act.backend, act.fadeGain, fadeOut)
		return nil
	}
	return act.backend
}

// Silence the outgoing track synchronously. Its worker alone owns Close, outside e.mu.
func (e *Engine) retireFadeLocked() {
	if f := e.fading; f != nil {
		e.fading = nil
		f.backend.Pause()
		f.cancel()
	}
}

func (e *Engine) startFadeOutLocked(backend playerBackend, startGain float64, dur time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	handle := &faderHandle{backend: backend, gain: startGain, cancel: cancel}
	e.fading = handle
	step := e.fadeStep
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer closeBackendSafe(backend)
		defer cancel()
		start := time.Now()
		ticker := time.NewTicker(step)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				progress := float64(now.Sub(start)) / float64(dur)
				e.mu.Lock()
				if e.fading != handle {
					e.mu.Unlock()
					return
				}
				if progress >= 1 {
					e.fading = nil
					backend.SetVolume(0)
					e.mu.Unlock()
					return
				}
				handle.gain = startGain * math.Cos(progress*math.Pi/2)
				backend.SetVolume(e.effectiveVolumeLocked() * handle.gain)
				e.mu.Unlock()
			}
		}
	}()
}

func (e *Engine) startFadeInLocked(act *activeStream, dur time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	act.fadeInCancel = cancel
	step := e.fadeStep
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		start := time.Now()
		ticker := time.NewTicker(step)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				progress := float64(now.Sub(start)) / float64(dur)
				e.mu.Lock()
				if ctx.Err() != nil || e.closed || e.active != act || e.status != domain.PlaybackPlaying {
					e.mu.Unlock()
					return
				}
				target := e.effectiveVolumeLocked()
				if progress >= 1 {
					act.fadeGain = 1
					act.backend.SetVolume(target)
					act.fadeInCancel = nil
					e.mu.Unlock()
					return
				}
				act.fadeGain = math.Sin(progress * math.Pi / 2)
				act.backend.SetVolume(target * act.fadeGain)
				e.mu.Unlock()
			}
		}
	}()
}

func (e *Engine) applyLoopLocked() {
	if e.active == nil {
		return
	}
	if !e.sleepAtBoundaryLocked() && e.loopActive && e.loopEndMS > e.loopStartMS {
		start := time.Duration(e.loopStartMS) * time.Millisecond
		end := time.Duration(e.loopEndMS) * time.Millisecond
		e.active.backend.SetLoopRange(start, end)
		return
	}
	e.active.backend.SetLoopRange(0, 0)
	e.active.backend.SetLoop(false)
}

func (e *Engine) refreshActiveMetricsLocked() {
	if e.active == nil {
		return
	}
	pos := e.active.backend.Position().Milliseconds()
	if pos < 0 {
		pos = 0
	}
	e.positionMS = pos
	if dur := e.active.backend.Duration().Milliseconds(); dur > 0 {
		e.durationMS = dur
	}
	if e.active.bufferedRatio != nil {
		e.bufferedRatio = clampUnit(e.active.bufferedRatio())
	}
}

func (e *Engine) cancelLoadLocked() {
	if e.loadCancel != nil {
		e.loadCancel()
		e.loadCancel = nil
	}
}

func (e *Engine) isCurrentGen(gen uint64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.closed && e.generation == gen
}

func (e *Engine) effectiveVolumeLocked() float64 {
	if e.muted {
		return 0
	}
	if e.sleep.fade {
		return clampUnit(e.volume) * clampUnit(time.Until(e.sleep.deadline).Seconds()/30)
	}
	return clampUnit(e.volume)
}

func (e *Engine) totalGainDBLocked(track domain.Track) float64 {
	return clampGainDB(track.ReplayGainDB + e.pluginGains[track.SourceID] + e.trackGainDB)
}

func (e *Engine) currentPrefsLocked() domain.TrackAudioPrefs {
	return domain.TrackAudioPrefs{
		GainOffsetDB: e.trackGainDB,
		LoopStartMS:  e.loopStartMS,
		LoopEndMS:    e.loopEndMS,
	}.Normalize()
}

func (e *Engine) snapshotLocked() domain.PlaybackSnapshot {
	var current *domain.Track
	var pluginGain float64
	if tr, ok := e.queue.Current(); ok {
		cp := tr
		current = &cp
		pluginGain = e.pluginGains[tr.SourceID]
	}
	var energy float32
	if e.active != nil && e.status == domain.PlaybackPlaying {
		energy = e.active.dsp.Energy()
	}
	var next *domain.Track
	if tr, ok := e.queue.PeekNext(e.sleep.mode == domain.SleepQueue); ok && !e.sleepAtEndLocked() {
		cp := tr
		next = &cp
	}
	var undoID uint64
	if e.undo != nil {
		undoID = e.undo.id
	}
	var deadline int64
	if !e.sleep.deadline.IsZero() {
		deadline = e.sleep.deadline.UnixMilli()
	}
	var loadErrorID uint64
	if e.loadError != "" {
		loadErrorID = e.generation
	}
	return domain.PlaybackSnapshot{
		LoadErrorID:      loadErrorID,
		LoadError:        e.loadError,
		SleepMode:        e.sleep.mode,
		SleepUntilMS:     deadline,
		SleepFade:        e.sleep.fade,
		UndoClearID:      undoID,
		Status:           e.status,
		Current:          current,
		NextTrack:        next,
		CanSkip:          len(e.queue.items) > 1 && e.queue.HasNext(true),
		Queue:            e.queue.view(),
		QueueIndex:       e.queue.index,
		PositionMS:       e.positionMS,
		DurationMS:       e.durationMS,
		BufferedRatio:    e.bufferedRatio,
		Volume:           e.volume,
		Muted:            e.muted,
		RepeatMode:       e.queue.repeat,
		Shuffle:          e.queue.shuffle,
		Speed:            e.speed,
		PreservesPitch:   e.preservesPitch,
		CrossfadeEnabled: e.crossfadeEnabled,
		CrossfadeSec:     e.crossfadeSec,
		TrackGainDB:      e.trackGainDB,
		PluginGainDB:     pluginGain,
		LoopStartMS:      e.loopStartMS,
		LoopEndMS:        e.loopEndMS,
		LoopASet:         e.loopASet,
		LoopActive:       e.loopActive,
		Energy:           energy,
		AACSupported:     aacSupported,
	}
}

func (e *Engine) emitChange(snap domain.PlaybackSnapshot) {
	if e.onChange != nil {
		e.onChange(snap)
	}
}

func (e *Engine) emitPrefsChanged(key domain.TrackKey, prefs domain.TrackAudioPrefs) {
	if e.onPrefsChanged != nil && key != "" {
		e.onPrefsChanged(key, prefs)
	}
}

func closeBackendSafe(b playerBackend) {
	if b != nil {
		b.Close()
	}
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampGainDB(db float64) float64 {
	if math.IsNaN(db) || math.IsInf(db, 0) {
		return 0
	}
	if db < domain.MinTrackGainDB {
		return domain.MinTrackGainDB
	}
	if db > domain.MaxTrackGainDB {
		return domain.MaxTrackGainDB
	}
	return math.Round(db*10) / 10
}

func trackTitle(t domain.Track) string {
	if t.Title != "" {
		return t.Title
	}
	return string(t.Key)
}
