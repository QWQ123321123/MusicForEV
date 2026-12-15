package ui

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

const mistyFluidShaderSrc = `package main

var Time float
var Energy float
var Alpha float
var Grain float
var C0 vec4
var C1 vec4
var C2 vec4
var C3 vec4

func hash12(p vec2) float {
	p3 := fract(vec3(p.x, p.y, p.x) * 0.1031)
	p3 += dot(p3, p3.yzx + 33.33)
	return fract((p3.x + p3.y) * p3.z)
}

func Fragment(dst vec4, pos vec2) vec4 {
	sz := max(rectSize(), vec2(1.0, 1.0))
	uv := pos / sz
	aspect := sz.x / sz.y

	t := Time
	pulse := 1.0 + Energy * 0.24

	// Subtle domain warp for calm Japanese misty ink / washi cloud motion.
	wx := 0.055 * sin(uv.y*3.1 + t*0.55) + 0.032 * cos(uv.x*2.4 - t*0.38)
	wy := 0.055 * cos(uv.x*2.8 + t*0.47) + 0.030 * sin(uv.y*2.2 + t*0.33)
	p := uv + vec2(wx, wy)

	// Four gently orbiting color fields.
	p0 := vec2(0.24 + 0.14*sin(t*0.31), 0.28 + 0.12*cos(t*0.27))
	p1 := vec2(0.76 + 0.13*cos(t*0.23+1.3), 0.30 + 0.15*sin(t*0.29+0.6))
	p2 := vec2(0.32 + 0.16*cos(t*0.19+2.4), 0.78 + 0.11*sin(t*0.25+1.8))
	p3 := vec2(0.74 + 0.12*sin(t*0.26+3.7), 0.74 + 0.14*cos(t*0.21+2.9))

	scale := vec2(aspect, 1.0)
	d0 := length((p - p0) * scale)
	d1 := length((p - p1) * scale)
	d2 := length((p - p2) * scale)
	d3 := length((p - p3) * scale)

	w0 := exp(-d0*d0 * (1.85 / pulse))
	w1 := exp(-d1*d1 * (1.65 / pulse))
	w2 := exp(-d2*d2 * (1.75 / pulse))
	w3 := exp(-d3*d3 * (1.60 / pulse))
	wSum := max(w0 + w1 + w2 + w3, 0.0001)

	rgb := (C0.rgb*w0 + C1.rgb*w1 + C2.rgb*w2 + C3.rgb*w3) / wSum

	// Very soft diagonal paper sheen + a fine anti-banding dither. The dither is
	// pinned to the canvas instead of the clock so a repaint never makes the
	// backdrop shimmer.
	sheen := (uv.x*0.35 + (1.0-uv.y)*0.65 - 0.5) * 0.032
	noise := (hash12(dst.xy) - 0.5) * Grain
	rgb = clamp(rgb + vec3(sheen + noise), 0.0, 1.0)

	a := clamp(Alpha, 0.0, 1.0)
	return vec4(rgb * a, a)
}
`

type fluidShaderProgram struct {
	sh      *shader.Shader
	uTime   shader.Uniform
	uEnergy shader.Uniform
	uAlpha  shader.Uniform
	uGrain  shader.Uniform
	uC0     shader.Uniform
	uC1     shader.Uniform
	uC2     shader.Uniform
	uC3     shader.Uniform
}

var (
	fluidProgramOnce sync.Once
	fluidProgram     *fluidShaderProgram
)

func getFluidShader() *fluidShaderProgram {
	fluidProgramOnce.Do(func() {
		sh := shader.MustCompile(mistyFluidShaderSrc)
		fluidProgram = &fluidShaderProgram{
			sh:      sh,
			uTime:   sh.Uniform("Time"),
			uEnergy: sh.Uniform("Energy"),
			uAlpha:  sh.Uniform("Alpha"),
			uGrain:  sh.Uniform("Grain"),
			uC0:     sh.Uniform("C0"),
			uC1:     sh.Uniform("C1"),
			uC2:     sh.Uniform("C2"),
			uC3:     sh.Uniform("C3"),
		}
	})
	return fluidProgram
}

type fluidState struct {
	initialized bool
	colors      [4][3]float32
	timeSec     float32
	energy      float32
	lastFrame   time.Time

	canvas       *mygoui.Canvas
	renderedOnce bool
	lastTime     float32
	lastEnergy   float32
	lastAlpha    float32
	lastGrain    float32
	lastColors   [4][3]float32
}

func (f *fluidState) step(now time.Time, target [4]theme.Color, targetEnergy float32, playing, reduced bool) bool {
	if targetEnergy < 0 {
		targetEnergy = 0
	} else if targetEnergy > 1 {
		targetEnergy = 1
	}

	if !f.initialized || reduced {
		for i := range 4 {
			f.colors[i] = [3]float32{
				float32(target[i].R) / 255.0,
				float32(target[i].G) / 255.0,
				float32(target[i].B) / 255.0,
			}
		}
		f.energy = targetEnergy
		f.initialized = true
		f.lastFrame = time.Time{}
		return playing && !reduced
	}

	dt := float32(0)
	if !f.lastFrame.IsZero() {
		sec := now.Sub(f.lastFrame).Seconds()
		if sec > 0 {
			if sec > 0.08 {
				sec = 0.08
			}
			dt = float32(sec)
		}
	}

	// Smooth color interpolation across track or theme changes.
	blend := float32(0.18)
	if dt > 0 {
		blend = float32(1.0 - math.Exp(-float64(dt)*3.6))
	}
	maxDiff := float32(0)
	for i := range 4 {
		tr := [3]float32{
			float32(target[i].R) / 255.0,
			float32(target[i].G) / 255.0,
			float32(target[i].B) / 255.0,
		}
		for ch := range 3 {
			diff := tr[ch] - f.colors[i][ch]
			absDiff := diff
			if absDiff < 0 {
				absDiff = -absDiff
			}
			if absDiff < 0.0025 {
				f.colors[i][ch] = tr[ch]
			} else {
				f.colors[i][ch] += diff * blend
				if absDiff > maxDiff {
					maxDiff = absDiff
				}
			}
		}
	}
	colorTransitioning := maxDiff >= 0.0025

	// Smooth audio RMS energy for gentle organic breathing.
	eTarget := float32(0)
	if playing {
		eTarget = targetEnergy
	}
	eDiff := eTarget - f.energy
	if eDiff < 0 {
		eDiff = -eDiff
	}
	if eDiff < 0.003 {
		f.energy = eTarget
	} else {
		f.energy += (eTarget - f.energy) * min(blend*1.4, 0.35)
	}

	if playing && dt > 0 {
		f.timeSec += dt * (0.28 + 0.42*f.energy)
		if f.timeSec > 6283.0 {
			f.timeSec -= 6283.0
		}
	}

	active := playing || colorTransitioning
	if active {
		f.lastFrame = now
	} else {
		f.lastFrame = time.Time{}
	}
	return active
}

func (f *fluidState) pause() {
	f.lastFrame = time.Time{}
}

func (s *Shell) renderFluidBackdrop(key string, tok theme.Tokens, mp motionProfile, snap domain.Snapshot, zIndex int, alpha float32) {
	targetColors := theme.ResolveAmbientColors(tok, snap.Ambient, snap.Settings.DynamicCoverColors)
	isPlaying := snap.Playback.Status == domain.PlaybackPlaying
	hidden := mygoui.Current().WindowHidden().Peek()

	prog := getFluidShader()
	if s.fluidVals == nil {
		s.fluidVals = prog.sh.NewValues()
	}
	grain := float32(0.004)
	if tok.IsDark() {
		grain = 0.005
	}
	vals := s.fluidVals

	const (
		canvasW = 96
		canvasH = 60
	)

	if s.fluid.canvas == nil {
		s.fluid.canvas = mygoui.NewCanvas(canvasW, canvasH)
	}
	cv := s.fluid.canvas
	mygoui.Box().Key(key).
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), style.ZIndex(zIndex)).
		IgnoreInput(true).
		Draw(func(p *mygoui.Painter, r mygoui.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			animating := s.fluid.step(p.Now(), targetColors, s.playback.Energy, isPlaying, mp.reduced || hidden)
			c0 := s.fluid.colors[0]
			c1 := s.fluid.colors[1]
			c2 := s.fluid.colors[2]
			c3 := s.fluid.colors[3]
			tVal := s.fluid.timeSec
			eVal := s.fluid.energy
			needRedraw := !s.fluid.renderedOnce ||
				s.fluid.lastTime != tVal ||
				s.fluid.lastEnergy != eVal ||
				s.fluid.lastAlpha != alpha ||
				s.fluid.lastGrain != grain ||
				s.fluid.lastColors != s.fluid.colors
			if needRedraw {
				s.fluid.renderedOnce = true
				s.fluid.lastTime = tVal
				s.fluid.lastEnergy = eVal
				s.fluid.lastAlpha = alpha
				s.fluid.lastGrain = grain
				s.fluid.lastColors = s.fluid.colors
			}

			if needRedraw {
				cv.Draw(p, func(cp *mygoui.Painter) {
					vals.
						Float(prog.uTime, tVal).
						Float(prog.uEnergy, eVal).
						Float(prog.uAlpha, alpha).
						Float(prog.uGrain, grain).
						Vec4(prog.uC0, c0[0], c0[1], c0[2], 1).
						Vec4(prog.uC1, c1[0], c1[1], c1[2], 1).
						Vec4(prog.uC2, c2[0], c2[1], c2[2], 1).
						Vec4(prog.uC3, c3[0], c3[1], c3[2], 1)
					prog.sh.Draw(cp, mygoui.Rect{W: canvasW, H: canvasH}, shader.Options{Values: vals})
				})
			}
			p.Image(cv.Bitmap(), r, mygoui.Cover)
			if animating {
				p.AnimationFrame()
			}
		})
}
