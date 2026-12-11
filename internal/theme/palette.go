package theme

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"

	"musicforev/internal/domain"
)

type rgbFloat struct {
	r, g, b float64
}

// ExtractAmbientPaletteFromBytes decodes standard image bytes (PNG/JPEG/GIF) off the UI thread
// and extracts four desaturated, contrast-safe ambient fluid colors for both light and dark themes.
func ExtractAmbientPaletteFromBytes(raw []byte) (domain.AmbientPalette, error) {
	if len(raw) == 0 {
		return domain.AmbientPalette{}, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return domain.AmbientPalette{}, err
	}
	return ExtractAmbientPalette(img), nil
}

// ExtractAmbientPalette samples img onto a 24x24 grid, clusters into 4 representative cover tones,
// and harmonizes them into airy light-mode and misty dark-mode ambient palettes.
func ExtractAmbientPalette(img image.Image) domain.AmbientPalette {
	if img == nil {
		return domain.AmbientPalette{}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return domain.AmbientPalette{}
	}

	const grid = 24
	samples := make([]rgbFloat, 0, grid*grid)
	for gy := range grid {
		y := b.Min.Y + (gy*h)/grid + h/(grid*2)
		if y >= b.Max.Y {
			y = b.Max.Y - 1
		}
		for gx := range grid {
			x := b.Min.X + (gx*w)/grid + w/(grid*2)
			if x >= b.Max.X {
				x = b.Max.X - 1
			}
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			if a16 < 0x2000 {
				continue
			}
			samples = append(samples, rgbFloat{
				r: float64(r16>>8) / 255.0,
				g: float64(g16>>8) / 255.0,
				b: float64(b16>>8) / 255.0,
			})
		}
	}
	if len(samples) == 0 {
		return domain.AmbientPalette{}
	}

	// Deterministic 4-quadrant seed centroids for repeatable results without RNG jitter.
	centroids := [4]rgbFloat{
		samples[0],
		samples[len(samples)/3],
		samples[(2*len(samples))/3],
		samples[len(samples)-1],
	}
	// Nudge identical seeds slightly along hue/luminance so solid images still yield gentle misty depth.
	for i := 1; i < 4; i++ {
		if distSq(centroids[i], centroids[0]) < 0.002 {
			h0, s0, l0 := rgbToHSL(centroids[0])
			centroids[i] = hslToRGB(math.Mod(h0+float64(i)*0.08, 1.0), clamp01(s0*0.85+0.05), clamp01(l0+float64(i-2)*0.07))
		}
	}

	// 6 iterations of deterministic k-means.
	for range 6 {
		var sums [4]rgbFloat
		var counts [4]int
		for _, s := range samples {
			bestIdx := 0
			bestDist := distSq(s, centroids[0])
			for k := 1; k < 4; k++ {
				if d := distSq(s, centroids[k]); d < bestDist {
					bestDist = d
					bestIdx = k
				}
			}
			sums[bestIdx].r += s.r
			sums[bestIdx].g += s.g
			sums[bestIdx].b += s.b
			counts[bestIdx]++
		}
		for k := range 4 {
			if counts[k] > 0 {
				inv := 1.0 / float64(counts[k])
				centroids[k] = rgbFloat{
					r: sums[k].r * inv,
					g: sums[k].g * inv,
					b: sums[k].b * inv,
				}
			}
		}
	}

	var out domain.AmbientPalette
	out.Valid = true
	washiBase := rgbFloat{r: 245.0 / 255.0, g: 242.0 / 255.0, b: 235.0 / 255.0}
	sumiBase := rgbFloat{r: 18.0 / 255.0, g: 18.0 / 255.0, b: 21.0 / 255.0}

	lightTargets := [4]float64{0.92, 0.88, 0.85, 0.90}
	darkTargets := [4]float64{0.11, 0.16, 0.21, 0.14}

	for i, c := range centroids {
		h0, s0, _ := rgbToHSL(c)
		// Light mode: airy Japanese washi pastels with restrained saturation (contrast against dark ink > 8:1).
		lightSat := clampRange(s0*0.42+0.05, 0.06, 0.28)
		lightCol := hslToRGB(h0, lightSat, lightTargets[i])
		lightCol = lerpRGB(lightCol, washiBase, 0.34)
		out.Light[i] = toAmbientRGB(lightCol)

		// Dark mode: deep misty cinema tones with soft warmth (contrast against ivory text > 8:1).
		darkSat := clampRange(s0*0.52+0.08, 0.10, 0.38)
		darkCol := hslToRGB(h0, darkSat, darkTargets[i])
		darkCol = lerpRGB(darkCol, sumiBase, 0.28)
		out.Dark[i] = toAmbientRGB(darkCol)
	}
	return out
}

// DefaultAmbientColors derives four quiet ambient fluid stops from the active theme tokens.
func DefaultAmbientColors(tok Tokens) [4]Color {
	bg := tok.Colors.OverlayBg
	side := tok.Colors.SidebarBg
	acc := tok.Colors.Accent
	surf := tok.Colors.Surface
	if tok.IsDark() {
		return [4]Color{
			bg,
			mixColor(bg, acc, 0.24),
			mixColor(side, acc, 0.16),
			mixColor(surf, bg, 0.45),
		}
	}
	return [4]Color{
		bg,
		mixColor(bg, acc, 0.13),
		mixColor(side, acc, 0.09),
		mixColor(surf, bg, 0.35),
	}
}

// ResolveAmbientColors selects cover-extracted ambient stops when enabled and valid, otherwise falls back to theme tokens.
func ResolveAmbientColors(tok Tokens, pal domain.AmbientPalette, dynamicEnabled bool) [4]Color {
	if !dynamicEnabled || !pal.Valid {
		return DefaultAmbientColors(tok)
	}
	src := pal.Light
	if tok.IsDark() {
		src = pal.Dark
	}
	var out [4]Color
	for i := range 4 {
		c := rgb(src[i].R, src[i].G, src[i].B)
		// Gently tint 16% toward the active theme's OverlayBg so WarmVinyl / custom themes keep their signature mood.
		out[i] = mixColor(c, tok.Colors.OverlayBg, 0.16)
	}
	return out
}

func mixColor(a, b Color, t float32) Color {
	t = max(0, min(1, t))
	inv := 1 - t
	return Color{
		R: uint8(math.Round(float64(a.R)*float64(inv) + float64(b.R)*float64(t))),
		G: uint8(math.Round(float64(a.G)*float64(inv) + float64(b.G)*float64(t))),
		B: uint8(math.Round(float64(a.B)*float64(inv) + float64(b.B)*float64(t))),
		A: 1,
	}
}

func toAmbientRGB(c rgbFloat) domain.AmbientRGB {
	return domain.AmbientRGB{
		R: uint8(math.Round(clamp01(c.r) * 255)),
		G: uint8(math.Round(clamp01(c.g) * 255)),
		B: uint8(math.Round(clamp01(c.b) * 255)),
	}
}

func lerpRGB(a, b rgbFloat, t float64) rgbFloat {
	inv := 1 - t
	return rgbFloat{
		r: a.r*inv + b.r*t,
		g: a.g*inv + b.g*t,
		b: a.b*inv + b.b*t,
	}
}

func distSq(a, b rgbFloat) float64 {
	dr := a.r - b.r
	dg := a.g - b.g
	db := a.b - b.b
	return dr*dr + dg*dg + db*db
}

func clamp01(v float64) float64 {
	return clampRange(v, 0, 1)
}

func clampRange(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func rgbToHSL(c rgbFloat) (h, s, l float64) {
	mx := math.Max(c.r, math.Max(c.g, c.b))
	mn := math.Min(c.r, math.Min(c.g, c.b))
	l = (mx + mn) / 2
	d := mx - mn
	if d < 1e-6 {
		return 0, 0, l
	}
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case c.r:
		h = (c.g - c.b) / d
		if c.g < c.b {
			h += 6
		}
	case c.g:
		h = (c.b-c.r)/d + 2
	default:
		h = (c.r-c.g)/d + 4
	}
	h /= 6
	return h, s, l
}

func hslToRGB(h, s, l float64) rgbFloat {
	if s < 1e-6 {
		return rgbFloat{r: l, g: l, b: l}
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	return rgbFloat{
		r: hue2rgb(p, q, h+1.0/3.0),
		g: hue2rgb(p, q, h),
		b: hue2rgb(p, q, h-1.0/3.0),
	}
}

func hue2rgb(p, q, t float64) float64 {
	if t < 0 {
		t += 1
	}
	if t > 1 {
		t -= 1
	}
	if t < 1.0/6.0 {
		return p + (q-p)*6*t
	}
	if t < 0.5 {
		return q
	}
	if t < 2.0/3.0 {
		return p + (q-p)*(2.0/3.0-t)*6
	}
	return p
}
