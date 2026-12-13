package player

import (
	"context"
	"math"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"musicforev/internal/domain"
)

func TestSoundBandResponse(t *testing.T) {
	for band, hz := range [...]int{60, 250, 1000, 4000, 12000} {
		for _, rate := range []int{8000, 22050, 44100, 48000, 96000} {
			var p toneProcessor
			config := domain.SoundSettings{Enabled: true}
			config.Bands[band] = 6
			samples := make([]float32, rate*2)
			for i := 0; i < rate; i++ {
				samples[2*i] = float32(0.1 * math.Sin(2*math.Pi*float64(i*hz)/float64(rate)))
			}
			p.apply(samples, rate, 2, &config)
			if hz*2 >= rate {
				if !p.current.bypass {
					t.Fatalf("aliasing band %d at %d", hz, rate)
				}
				continue
			}
			var power float64
			for i := rate / 2; i < rate; i++ {
				if samples[2*i+1] != 0 {
					t.Fatal("channel bleed")
				}
				x := float64(samples[2*i])
				power += x * x
			}
			gain := 10 * math.Log10(power/float64(rate/2)/.005)
			if math.IsNaN(gain) || math.Abs(gain-6) > .02 {
				t.Fatalf("%d Hz @ %d got %.4f dB", hz, rate, gain)
			}
		}
	}
}

func TestSoundBypassSeekAndLiveChanges(t *testing.T) {
	samples := make([]float32, 2048)
	for i := 0; i < len(samples); i += 2 {
		samples[i] = .6
		samples[i+1] = .2
	}
	d := newDSPDecoder(&fakeDecoder{samples: samples}, nil, 0)
	defer d.Close()
	e := New(Options{})
	defer e.Close()
	d.control = &e.sound
	buf := make([]float32, 512)
	d.Read(buf)
	if !slices.Equal(buf, samples[:512]) {
		t.Fatal("bypass changed PCM")
	}
	e.SetSound(domain.SoundSettings{Enabled: true, Mono: true, Balance: 100, Preamp: -6})
	d.Read(buf)
	if buf[0] < .59 || buf[510] != 0 || math.Abs(float64(buf[511])-.4*dbToLinear(-6)) > 1e-6 {
		t.Fatal("incorrect ramp or mono mix", buf[0], buf[510:])
	}
	e.SetSound(domain.SoundSettings{Enabled: true, Bands: [5]int{12, 12, 12, 12, 12}, Preamp: 12})
	d.Read(buf)
	for _, x := range buf {
		if math.IsNaN(float64(x)) || math.Abs(float64(x)) > 1 {
			t.Fatal("invalid PCM", x)
		}
	}
	if err := d.SetPosition(0); err != nil {
		t.Fatal(err)
	}
	d.Read(buf)
	first := slices.Clone(buf)
	if err := d.SetPosition(0); err != nil {
		t.Fatal(err)
	}
	d.Read(buf)
	if !slices.Equal(first, buf) {
		t.Fatal("stale filter history after seek")
	}
	var p toneProcessor
	mono := []float32{.25}
	p.apply(mono, 44100, 1, &domain.SoundSettings{Enabled: true, Balance: 100})
	if mono[0] != .25 {
		t.Fatal("balance silenced mono source")
	}
}

func TestSoundConcurrentPublication(t *testing.T) {
	e := New(Options{})
	defer e.Close()
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			var p toneProcessor
			var buf [128]float32
			for range 1500 {
				buf[0] = .1
				p.apply(buf[:], 48000, 2, e.sound.Load())
				if math.IsNaN(float64(buf[0])) {
					t.Error("invalid output")
					return
				}
			}
		})
	}
	for i := range 3000 {
		e.SetSound(domain.SoundSettings{Enabled: true, Bands: [5]int{i%25 - 12}, Balance: i%201 - 100})
	}
	wg.Wait()
}

func TestSoundCrossfadeStress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		eng := newTransitionEngine("", nil)
		defer eng.Close()
		tracks := []domain.Track{sampleTrack("a", 10000), sampleTrack("b", 10000)}
		for i := range 100 {
			eng.PlayTracks(tracks, 0)
			synctest.Wait()
			a := currentOutput(t, eng)
			a.Seek(9 * time.Second)
			eng.onTick(context.Background())
			synctest.Wait()
			b := currentOutput(t, eng)
			sound := domain.SoundSettings{Enabled: true, Preamp: i%13 - 6}
			eng.SetSound(sound)
			for _, out := range []*fakeBackend{a, b} {
				if *out.dec.(*dspDecoder).control.Load() != sound {
					t.Fatal("stale crossfade EQ")
				}
			}
			eng.SeekMS(1200)
			eng.ToggleMute()
			eng.ToggleMute()
			eng.Pause()
			eng.Stop()
			synctest.Wait()
			if a.Playing() || b.Playing() || eng.Snapshot().Status != domain.PlaybackStopped {
				t.Fatal("stale playback at cycle", i)
			}
		}
	})
}

func BenchmarkSound(b *testing.B) {
	for _, tc := range []struct {
		name    string
		enabled bool
	}{{"Bypass", false}, {"FiveBands", true}} {
		b.Run(tc.name, func(b *testing.B) {
			var p toneProcessor
			cfg := domain.SoundSettings{Enabled: tc.enabled, Bands: [5]int{4, 1, -3, 2, 3}, Preamp: -5}
			var buf [960]float32
			var original [960]float32
			for i := range original {
				original[i] = float32(.2 * math.Sin(float64(i)))
			}
			b.ReportAllocs()
			for b.Loop() {
				buf = original
				p.apply(buf[:], 48000, 2, &cfg)
			}
		})
	}
}
