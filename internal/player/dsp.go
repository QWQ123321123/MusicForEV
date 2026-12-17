package player

import (
	"io"
	"math"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/audio"
	"musicforev/internal/domain"
)

const softClipKnee = 0.98

// DSPStage processes interleaved float32 PCM samples in place (before user sound settings).
type DSPStage func(buf []float32, sampleRate, channels int)

// dspDecoder wraps an audio.Decoder with atomic cross-source loudness balancing, soft clipping,
// an RMS envelope readout for ambient visuals, optional in-place DSP stages, and deterministic close propagation.
type dspDecoder struct {
	rate, channels int
	frames         int64
	control        *soundControl
	tone           toneProcessor
	inner          audio.Decoder
	closer         io.Closer
	stages         []DSPStage
	gainBits       atomic.Uint64
	energyBits     atomic.Uint32
	closeOnce      sync.Once
}

func newDSPDecoder(inner audio.Decoder, closer io.Closer, initialGainDB float64, stages ...DSPStage) *dspDecoder {
	d := &dspDecoder{
		rate:     inner.SampleRate(),
		channels: inner.Channels(),
		frames:   inner.Len(),
		inner:    inner,
		closer:   closer,
		stages:   stages,
	}
	d.SetGainDB(initialGainDB)
	return d
}

// dbToLinear converts a gain offset in decibels (clamped to safe domain bounds) into a linear sample multiplier.
func dbToLinear(db float64) float64 {
	if math.IsNaN(db) || math.IsInf(db, 0) {
		return 1
	}
	if db < domain.MinTrackGainDB {
		db = domain.MinTrackGainDB
	} else if db > domain.MaxTrackGainDB {
		db = domain.MaxTrackGainDB
	}
	if math.Abs(db) < 1e-6 {
		return 1
	}
	return math.Pow(10, db/20.0)
}

func softClipSample(s float64) float32 {
	abs := math.Abs(s)
	if abs <= softClipKnee {
		return float32(s)
	}
	headroom := 1.0 - softClipKnee
	shaped := softClipKnee + headroom*math.Tanh((abs-softClipKnee)/headroom)
	if s < 0 {
		return float32(-shaped)
	}
	return float32(shaped)
}

// SetGainDB updates the linear gain applied on subsequent audio Read calls.
func (d *dspDecoder) SetGainDB(db float64) {
	if d == nil {
		return
	}
	d.gainBits.Store(math.Float64bits(dbToLinear(db)))
}

// Energy returns the latest exponentially smoothed RMS loudness envelope in [0, 1].
func (d *dspDecoder) Energy() float32 {
	if d == nil {
		return 0
	}
	return math.Float32frombits(d.energyBits.Load())
}

func (d *dspDecoder) SampleRate() int {
	return d.rate
}

func (d *dspDecoder) Channels() int {
	return d.channels
}

func (d *dspDecoder) Len() int64 {
	return d.frames
}

func (d *dspDecoder) SetPosition(frame int64) error {
	if d.inner == nil {
		return io.ErrClosedPipe
	}
	if err := d.inner.SetPosition(frame); err != nil {
		return err
	}
	d.tone = toneProcessor{}
	d.energyBits.Store(0)
	return nil
}

func (d *dspDecoder) Read(buf []float32) (int, error) {
	if d.inner == nil {
		return 0, io.ErrClosedPipe
	}
	n, err := d.inner.Read(buf)
	if n > 0 {
		samples := buf[:n]
		if len(d.stages) > 0 {
			for _, stage := range d.stages {
				if stage != nil {
					stage(samples, d.rate, d.channels)
				}
			}
		}
		if d.control != nil {
			d.tone.apply(samples, d.rate, d.channels, d.control.Load())
		}
		gain := math.Float64frombits(d.gainBits.Load())
		var sumSq float64
		for i, raw := range samples {
			v := float64(raw) * gain
			clipped := softClipSample(v)
			samples[i] = clipped
			f := float64(clipped)
			sumSq += f * f
		}
		rms := float32(math.Sqrt(sumSq / float64(n)))
		if rms > 1 {
			rms = 1
		}
		prev := math.Float32frombits(d.energyBits.Load())
		smoothed := prev*0.7 + rms*0.3
		d.energyBits.Store(math.Float32bits(smoothed))
	}
	return n, err
}

// Close releases the wrapped decoder (when it implements io.Closer) and the underlying stream handle at most once.
func (d *dspDecoder) Close() error {
	var firstErr error
	d.closeOnce.Do(func() {
		d.energyBits.Store(0)
		if c, ok := d.inner.(io.Closer); ok {
			firstErr = c.Close()
		}
		if d.closer != nil {
			if err := d.closer.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		// MyGo serializes Read, SetPosition and Close on the decode worker.
		// Its player cleanup can retain this wrapper past Close; don't keep
		// the codec, stream buffers, stage closures or engine alive with it.
		d.inner, d.closer, d.stages, d.control = nil, nil, nil, nil
		d.tone = toneProcessor{}
	})
	return firstErr
}
