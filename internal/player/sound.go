package player

import (
	"math"
	"sync/atomic"

	"musicforev/internal/domain"
)

// One writer publishes immutable values; each decoder owns its filter history.
type soundControl = atomic.Pointer[domain.SoundSettings]

type peakFilter struct {
	b0, b1, b2, a2 float64 // a1 == b1 for a peaking EQ
	z1, z2         [2]float64
}

type toneBank struct {
	filters [5]peakFilter
	count   int
	gain    [2]float64
	mono    bool
	bypass  bool
}

func makeToneBank(s *domain.SoundSettings, rate int) toneBank {
	if s == nil || !s.Enabled || rate <= 0 {
		return toneBank{bypass: true}
	}
	g := dbToLinear(float64(s.Preamp))
	b := toneBank{mono: s.Mono, gain: [2]float64{g * (1 - float64(max(s.Balance, 0))/100), g * (1 + float64(min(s.Balance, 0))/100)}}
	// Normalized constant-Q peaking biquads. Skip bands outside the source bandwidth.
	for i, hz := range [...]int{60, 250, 1000, 4000, 12000} {
		db := s.Bands[i]
		if db == 0 || hz*2 >= rate {
			continue
		}
		sin, cos := math.Sincos(2 * math.Pi * float64(hz) / float64(rate))
		a := math.Pow(10, float64(db)/40)
		alpha := sin / 2 // Q = 1
		inv := 1 / (1 + alpha/a)
		b.filters[b.count] = peakFilter{b0: (1 + alpha*a) * inv, b1: -2 * cos * inv, b2: (1 - alpha*a) * inv, a2: (1 - alpha/a) * inv}
		b.count++
	}
	b.bypass = b.count == 0 && s.Preamp == 0 && !s.Mono && s.Balance == 0
	return b
}

func (b *toneBank) sample(x float64, ch int) float64 {
	for i := 0; i < b.count; i++ {
		f := &b.filters[i]
		y := f.b0*x + f.z1[ch]
		f.z1[ch] = f.b1*(x-y) + f.z2[ch]
		f.z2[ch] = f.b2*x - f.a2*y
		x = y
	}
	return x * b.gain[ch]
}

func (b *toneBank) frame(l, r float64, stereo bool) (float64, float64) {
	if b.bypass {
		return l, r
	}
	if stereo {
		if b.mono {
			l = (l + r) * 0.5
			r = l
		}
		r = b.sample(r, 1)
	}
	return b.sample(l, 0), r
}

type toneProcessor struct {
	config            *domain.SoundSettings
	current, previous toneBank
	remaining, ramp   int
}

func (p *toneProcessor) apply(buf []float32, rate, channels int, config *domain.SoundSettings) {
	if config == nil || channels < 1 {
		return
	}
	if config != p.config && p.remaining == 0 {
		if p.config != nil {
			p.previous = p.current
			p.ramp = max(1, rate/200) // five milliseconds; coalesce faster slider motion
			p.remaining = p.ramp
		}
		p.config = config
		p.current = makeToneBank(config, rate)
		if channels == 1 && config.Enabled {
			p.current.gain[0] = dbToLinear(float64(config.Preamp))
		}
	}
	if p.current.bypass && p.remaining == 0 {
		return
	}
	stereo := channels > 1
	for i := 0; i+channels <= len(buf); i += channels {
		l, r := float64(buf[i]), 0.0
		if stereo {
			r = float64(buf[i+1])
		}
		a, b := p.current.frame(l, r, stereo)
		if p.remaining > 0 {
			x, y := p.previous.frame(l, r, stereo)
			p.remaining--
			mix := float64(p.remaining) / float64(p.ramp)
			a += (x - a) * mix
			b += (y - b) * mix
		}
		buf[i] = float32(a)
		if stereo {
			buf[i+1] = float32(b)
		}
	}
}
