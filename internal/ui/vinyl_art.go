package ui

import (
	"image"
	"image/color"
	"math"
	"sync"

	mygoui "github.com/egoist/mygo/ui"
)

// vinylAssets caches lazily synthesized, high-DPI procedural vinyl turntable textures so Draw/View
// frames perform zero per-frame allocations while delivering realistic lacquer grooves, stationary
// anisotropic studio light reflections, brushed aluminum platter rim, and an audiophile tonearm.
type vinylAssets struct {
	platterLight *mygoui.Bitmap
	platterDark  *mygoui.Bitmap
	disc         *mygoui.Bitmap
	sheenLight   *mygoui.Bitmap
	sheenDark    *mygoui.Bitmap
	spindle      *mygoui.Bitmap
	tonearmLight *mygoui.Bitmap
	tonearmDark  *mygoui.Bitmap
}

var (
	vinylOnce  sync.Once
	vinylCache vinylAssets
)

func getVinylAssets() *vinylAssets {
	vinylOnce.Do(func() {
		vinylCache = vinylAssets{
			platterLight: mygoui.NewBitmap(buildTurntablePlatterImage(640, false)),
			platterDark:  mygoui.NewBitmap(buildTurntablePlatterImage(640, true)),
			disc:         mygoui.NewBitmap(buildVinylDiscImage(600)),
			sheenLight:   mygoui.NewBitmap(buildVinylSheenImage(600, false)),
			sheenDark:    mygoui.NewBitmap(buildVinylSheenImage(600, true)),
			spindle:      mygoui.NewBitmap(buildSpindleImage(64)),
			tonearmLight: mygoui.NewBitmap(buildTonearmImage(220, 440, false)),
			tonearmDark:  mygoui.NewBitmap(buildTonearmImage(220, 440, true)),
		}
	})
	return &vinylCache
}

// buildTurntablePlatterImage renders the stationary brushed-metal turntable platter with strobe dots
// and a soft multi-layer studio contact shadow underneath the record.
func buildTurntablePlatterImage(size int, dark bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx := float64(size) * 0.5
	cy := float64(size) * 0.5
	maxR := float64(size) * 0.455
	platterOuter := maxR * 0.965
	platterInner := maxR * 0.905

	for y := 0; y < size; y++ {
		dy := float64(y) + 0.5 - cy
		for x := 0; x < size; x++ {
			dx := float64(x) + 0.5 - cx
			// Soft offset ambient drop shadow beneath platter.
			sdx := dx
			sdy := dy - float64(size)*0.022
			sr := math.Hypot(sdx, sdy)
			var rCol, gCol, bCol, aCol float64
			if sr < float64(size)*0.495 {
				t := (sr - platterOuter*0.92) / (float64(size)*0.495 - platterOuter*0.92)
				if t < 0 {
					t = 0
				}
				if t < 1 {
					falloff := (1 - t) * (1 - t)
					maxA := 0.24
					if dark {
						maxA = 0.52
					}
					aCol = falloff * maxA
					rCol, gCol, bCol = 12, 11, 10
				}
			}

			dist := math.Hypot(dx, dy)
			if dist <= platterOuter+1.2 {
				edgeAA := clamp01((platterOuter + 1.0 - dist) / 1.8)
				angle := math.Atan2(dy, dx)
				// Directional brushed aluminum light from top-left (-135 deg).
				light := 0.5 + 0.5*math.Cos(angle+2.35)
				brush := 0.5 + 0.5*math.Sin(dist*2.4+math.Sin(angle*6)*0.4)

				var baseR, baseG, baseB float64
				if dist >= platterInner {
					// Machined beveled aluminum outer ring.
					bevel := (dist - platterInner) / (platterOuter - platterInner)
					if dark {
						v := 44 + light*34 + brush*5 - bevel*10
						baseR, baseG, baseB = v*0.98, v, v*1.04
					} else {
						v := 196 + light*38 + brush*5 - bevel*14
						baseR, baseG, baseB = v, v*0.99, v*0.96
					}
					// Subtle precision strobe dots around mid-bevel (72 dots around circumference).
					dotRing := math.Abs(bevel - 0.52)
					if dotRing < 0.17 {
						phase := (angle + math.Pi) / (2 * math.Pi) * 72.0
						frac := phase - math.Floor(phase) - 0.5
						d := math.Hypot(frac*2.2, (bevel-0.52)/0.14)
						if d < 1.0 {
							dotStrength := (1.0 - d*d) * 0.58
							if dark {
								baseR = lerp(baseR, 150+light*45, dotStrength)
								baseG = lerp(baseG, 152+light*45, dotStrength)
								baseB = lerp(baseB, 158+light*45, dotStrength)
							} else {
								baseR = lerp(baseR, 118+light*30, dotStrength)
								baseG = lerp(baseG, 114+light*30, dotStrength)
								baseB = lerp(baseB, 108+light*28, dotStrength)
							}
						}
					}
					// Crisp outer and inner chamfer highlight rings.
					if math.Abs(dist-platterOuter) < 1.3 {
						baseR = min(255, baseR+18*light)
						baseG = min(255, baseG+18*light)
						baseB = min(255, baseB+18*light)
					} else if math.Abs(dist-platterInner) < 1.5 {
						baseR *= 0.62
						baseG *= 0.62
						baseB *= 0.62
					}
				} else {
					// Dark recessed rubber platter mat beneath the vinyl record.
					if dark {
						baseR, baseG, baseB = 14, 14, 15
					} else {
						baseR, baseG, baseB = 26, 25, 24
					}
				}
				rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, baseR, baseG, baseB, edgeAA)
			}

			if aCol > 0.001 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: clampU8(rCol),
					G: clampU8(gCol),
					B: clampU8(bCol),
					A: clampU8(aCol * 255.0),
				})
			}
		}
	}
	return img
}

// buildVinylDiscImage renders the rotating 33-1/3 RPM obsidian PVC record with authentic concentric
// micro-grooves, distinct track bands, glossy dead-wax run-out, organic grain, and a pressed paper label seat.
func buildVinylDiscImage(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx := float64(size) * 0.5
	cy := float64(size) * 0.5
	R := float64(size) * 0.492

	// Track band dividers (glossy smooth gaps between songs on an LP side).
	trackGaps := []float64{0.875, 0.765, 0.655, 0.565}

	for y := 0; y < size; y++ {
		dy := float64(y) + 0.5 - cy
		for x := 0; x < size; x++ {
			dx := float64(x) + 0.5 - cx
			dist := math.Hypot(dx, dy)
			if dist > R+1.2 {
				continue
			}
			edgeAA := clamp01((R + 0.8 - dist) / 1.6)
			rn := dist / R // normalized radius in [0, 1]
			angle := math.Atan2(dy, dx)

			// Base deep obsidian-lacquer PVC tone.
			v := 17.5

			switch {
			case rn > 0.975:
				// Rounded outer beaded lip of a 180g audiophile LP.
				lip := (rn - 0.975) / 0.025
				v = 24.0 + math.Sin(lip*math.Pi)*16.0
			case rn > 0.506:
				// Grooved music zone + run-out dead wax.
				inGap := false
				gapGloss := 0.0
				for _, g := range trackGaps {
					d := math.Abs(rn - g)
					if d < 0.010 {
						inGap = true
						gapGloss = 1.0 - d/0.010
						break
					}
				}
				if rn < 0.552 {
					// Glossy inner run-out / dead-wax area with a single spiral lock groove.
					v = 14.5 + 3.0*math.Sin(rn*58.0)
					if math.Abs(rn-0.520) < 0.004 {
						v += 11.0
					}
				} else if inGap {
					// Smooth glossy band gap between tracks.
					v = 13.5 + gapGloss*3.5
				} else {
					// High-density micro-grooves modulated by subtle musical dynamics per band.
					fine1 := math.Sin(dist * 2.85)
					fine2 := math.Sin(dist*5.4 + 1.1)
					bandMod := 0.65 + 0.35*math.Sin(rn*46.0+0.7)
					groove := (fine1*0.62 + fine2*0.38) * bandMod
					// Subtle rotating angular modulation so physical spin is unmistakably visible on grooves.
					spinGrain := math.Sin(angle*3.0+rn*18.0)*1.9 + math.Cos(angle*7.0-rn*9.0)*1.1
					v = 21.0 + groove*6.4 + spinGrain
				}
				// Subtle lead-in outer chamfer highlight.
				if rn > 0.955 && rn <= 0.975 {
					v += 5.5
				}
			case rn > 0.476:
				// Raised glossy lacquer collar tightly framing the circular album art.
				collar := (rn - 0.476) / 0.030
				v = 16.0 + math.Sin(collar*math.Pi)*15.0
			default:
				// Warm matte-cream paper record label base (visible when cover is absent).
				v = 232.0
				// Classic vinyl pressing ring indentation on the paper label.
				if math.Abs(rn-0.320) < 0.010 {
					v -= 18.0 * (1.0 - math.Abs(rn-0.320)/0.010)
				}
				// Subtle concentric editorial rule + orientation marker so coverless records visibly rotate.
				if math.Abs(rn-0.432) < 0.005 {
					v -= 28.0
				}
				if rn > 0.20 && rn < 0.25 && math.Abs(angle+math.Pi/2) < 0.08 {
					v -= 48.0
				}
				img.SetNRGBA(x, y, color.NRGBA{
					R: clampU8(v),
					G: clampU8(v * 0.985),
					B: clampU8(v * 0.955),
					A: clampU8(edgeAA * 255.0),
				})
				continue
			}

			// Cool-warm obsidian lacquer tint (slightly warm charcoal rather than sterile #000).
			img.SetNRGBA(x, y, color.NRGBA{
				R: clampU8(v * 1.03),
				G: clampU8(v * 1.01),
				B: clampU8(v * 1.06),
				A: clampU8(edgeAA * 255.0),
			})
		}
	}
	return img
}

// buildVinylSheenImage renders the STATIONARY anisotropic studio light reflection ("butterfly"
// conical sheen + subtle lacquer rim highlight + pressed label emboss shadow) composited above
// the rotating vinyl disc so the light stays anchored while the record turns underneath.
func buildVinylSheenImage(size int, dark bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx := float64(size) * 0.5
	cy := float64(size) * 0.5
	R := float64(size) * 0.492

	// Primary studio key light at -130 deg (top-left) & opposing reflection at +50 deg (bottom-right).
	const lightAxis = -2.26

	for y := 0; y < size; y++ {
		dy := float64(y) + 0.5 - cy
		for x := 0; x < size; x++ {
			dx := float64(x) + 0.5 - cx
			dist := math.Hypot(dx, dy)
			if dist > R {
				continue
			}
			rn := dist / R
			angle := math.Atan2(dy, dx)

			var rCol, gCol, bCol, aCol float64

			// 1. Anisotropic groove butterfly specular sheen (music groove ring only).
			if rn > 0.485 && rn < 0.975 {
				// Conical light falls off smoothly around both opposing lobes.
				delta := math.Cos(angle - lightAxis)
				absD := math.Abs(delta)
				// Sharp inner core + broader soft fan.
				broad := math.Pow(absD, 5.5)
				core := math.Pow(absD, 18.0)
				// Slightly stronger on the top-left key-light side than the bottom-right fill side.
				sideBoost := 0.74
				if delta > 0 {
					sideBoost = 1.12
				}
				// Soft radial fade near outer rim and label collar.
				radialMask := smoothstep(0.485, 0.550, rn) * (1.0 - smoothstep(0.92, 0.975, rn))
				// Fine groove modulation inside the highlight makes individual grooves sparkle!
				grooveSparkle := 0.78 + 0.22*math.Sin(dist*2.85)
				intensity := (broad*0.24 + core*0.23) * sideBoost * radialMask * grooveSparkle
				if dark {
					intensity *= 0.88
				}
				// Whisper-subtle warm-silver / optical dispersion shift across the fan.
				irid := math.Sin((angle-lightAxis)*4.0+rn*10.0) * 14.0
				rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol,
					246+irid*0.5, 244, 240-irid*0.6, clamp01(intensity))
			}

			// 2. Crisp specular crescent along the top-left beveled vinyl lip.
			if rn > 0.962 && rn < 0.996 {
				rimLight := clamp01(math.Cos(angle - lightAxis))
				rimPeak := math.Sin(((rn - 0.962) / 0.034) * math.Pi)
				a := math.Pow(rimLight, 2.2) * rimPeak * 0.34
				rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, 255, 252, 248, a)
			}

			// 3. Subtle recessed border chamfer + soft pressing-ring emboss over the rotating cover artwork.
			if rn > 0.465 && rn < 0.494 {
				d := 1.0 - math.Abs(rn-0.479)/0.015
				light := math.Cos(angle - lightAxis)
				if light > 0 {
					rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, 255, 250, 244, d*light*0.24)
				} else {
					rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, 0, 0, 0, d*(-light)*0.26)
				}
			}
			if rn > 0.305 && rn < 0.335 {
				// Authentic 33-1/3 pressing indentation ring delicately visible across the cover label.
				ring := 1.0 - math.Abs(rn-0.320)/0.015
				light := math.Cos(angle - lightAxis)
				if light > 0 {
					rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, 255, 252, 248, ring*light*0.11)
				} else {
					rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, 0, 0, 0, ring*(-light)*0.15)
				}
			}

			if aCol > 0.002 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: clampU8(rCol),
					G: clampU8(gCol),
					B: clampU8(bCol),
					A: clampU8(aCol * 255.0),
				})
			}
		}
	}
	return img
}

// buildSpindleImage renders the precision 3D machined steel center spindle pin with ambient shadow.
func buildSpindleImage(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx := float64(size) * 0.5
	cy := float64(size) * 0.5
	holeR := float64(size) * 0.36
	pinR := float64(size) * 0.24

	for y := 0; y < size; y++ {
		dy := float64(y) + 0.5 - cy
		for x := 0; x < size; x++ {
			dx := float64(x) + 0.5 - cx
			dist := math.Hypot(dx, dy)
			var rCol, gCol, bCol, aCol float64

			// Subtle recess shadow around spindle hole.
			if dist < holeR*1.32 {
				t := clamp01(1.0 - dist/(holeR*1.32))
				rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, 0, 0, 0, t*t*0.55)
			}
			// Dark machined collar ring.
			if dist <= holeR {
				aa := clamp01((holeR - dist) / 1.4)
				angle := math.Atan2(dy, dx)
				light := 0.5 + 0.5*math.Cos(angle+2.35)
				v := 34 + light*36
				rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, v, v, v*1.04, aa)
			}
			// Brushed stainless-steel dome pin with crisp specular spot.
			if dist <= pinR {
				aa := clamp01((pinR - dist) / 1.4)
				nx := dx / pinR
				ny := dy / pinR
				nz := math.Sqrt(max(0, 1.0-nx*nx-ny*ny))
				// Key light from top-left (-0.55, -0.55, 0.63).
				diff := clamp01(-0.55*nx - 0.55*ny + 0.63*nz)
				spec := math.Pow(clamp01(-0.45*nx-0.45*ny+0.77*nz), 14.0)
				v := 115 + diff*105 + spec*60
				rCol, gCol, bCol, aCol = blendOver(rCol, gCol, bCol, aCol, v, v*0.99, v*0.97, aa)
			}
			if aCol > 0.002 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: clampU8(rCol),
					G: clampU8(gCol),
					B: clampU8(bCol),
					A: clampU8(aCol * 255.0),
				})
			}
		}
	}
	return img
}

// buildTonearmImage renders a high-DPI brushed-aluminum S-shaped audiophile tonearm with cast shadow,
// gimbal bearing tower, rear counterweight, cylindrical chrome tube, headshell, finger lift, and stylus.
// Pivot center is located at normalized (0.64, 0.16) of the image bounds.
func buildTonearmImage(w, h int, dark bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	px := float64(w) * 0.64
	py := float64(h) * 0.16

	// Rear counterweight tail behind pivot.
	tailX := px + float64(w)*0.07
	tailY := py - float64(h)*0.095
	// Curved tonearm shaft points (pivot -> upper shaft -> gentle elbow -> headshell).
	p1x, p1y := px-float64(w)*0.03, py+float64(h)*0.34
	p2x, p2y := px-float64(w)*0.11, py+float64(h)*0.56
	tipX, tipY := px-float64(w)*0.30, py+float64(h)*0.72

	metalBase := func(highlight float64) (float64, float64, float64) {
		if dark {
			v := 124 + highlight*96
			return v * 0.98, v, v * 1.04
		}
		v := 148 + highlight*92
		return v, v * 0.99, v * 0.96
	}

	// Pass 1: Soft cast shadow offset slightly down-right.
	const shX, shY = 7.0, 10.0
	drawTube := func(ax, ay, bx, by, radius float64, shadowOnly bool) {
		minX := max(0, int(math.Floor(min(ax, bx)-radius-14)))
		maxX := min(w-1, int(math.Ceil(max(ax, bx)+radius+14)))
		minY := max(0, int(math.Floor(min(ay, by)-radius-14)))
		maxY := min(h-1, int(math.Ceil(max(ay, by)+radius+14)))
		vx, vy := bx-ax, by-ay
		segLen2 := vx*vx + vy*vy
		if segLen2 < 1e-6 {
			return
		}
		invLen := 1.0 / math.Sqrt(segLen2)
		nx, ny := -vy*invLen, vx*invLen // unit normal across tube cross-section
		for y := minY; y <= maxY; y++ {
			for x := minX; x <= maxX; x++ {
				fx, fy := float64(x)+0.5, float64(y)+0.5
				t := clamp01(((fx-ax)*vx + (fy-ay)*vy) / segLen2)
				qx, qy := ax+vx*t, ay+vy*t
				dx, dy := fx-qx, fy-qy
				d := math.Hypot(dx, dy)
				if shadowOnly {
					shR := radius + 8.0
					if d >= shR {
						continue
					}
					a := math.Pow(1.0-d/shR, 2.2) * 0.24
					if dark {
						a *= 1.45
					}
					blendPixel(img, x, y, 8, 8, 10, a)
					continue
				}
				if d >= radius+1.2 {
					continue
				}
				aa := clamp01((radius + 0.8 - d) / 1.6)
				// Cylindrical specular shading across the tube normal.
				across := clampRange((dx*nx+dy*ny)/radius, -1, 1)
				cyl := math.Sqrt(max(0, 1.0-across*across))
				spec := math.Pow(clamp01(1.0-math.Abs(across+0.35)*1.5), 3.0)
				hl := clamp01(cyl*0.55 + spec*0.55)
				mr, mg, mb := metalBase(hl)
				blendPixel(img, x, y, mr, mg, mb, aa)
			}
		}
	}

	drawCircle := func(cx, cy, rad float64, r, g, b, alpha float64) {
		minX := max(0, int(math.Floor(cx-rad-2)))
		maxX := min(w-1, int(math.Ceil(cx+rad+2)))
		minY := max(0, int(math.Floor(cy-rad-2)))
		maxY := min(h-1, int(math.Ceil(cy+rad+2)))
		for y := minY; y <= maxY; y++ {
			for x := minX; x <= maxX; x++ {
				d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
				if d >= rad+1.2 {
					continue
				}
				aa := clamp01((rad + 0.8 - d) / 1.6) * alpha
				blendPixel(img, x, y, r, g, b, aa)
			}
		}
	}

	// Cast shadows first.
	drawTube(tailX+shX, tailY+shY, px+shX, py+shY, 13.0, true)
	drawTube(px+shX, py+shY, p1x+shX, p1y+shY, 6.2, true)
	drawTube(p1x+shX, p1y+shY, p2x+shX, p2y+shY, 5.8, true)
	drawTube(p2x+shX, p2y+shY, tipX+shX, tipY+shY, 5.2, true)
	drawTube(tipX-12+shX, tipY+10+shY, tipX+8+shX, tipY-8+shY, 12.0, true)
	drawCircle(px+shX*0.7, py+shY*0.7, 37.0, 8, 8, 10, 0.22)

	// Counterweight cylinder behind pivot.
	drawTube(tailX, tailY, px, py, 13.5, false)
	// Tonearm curved metallic tube.
	drawTube(px, py, p1x, p1y, 5.8, false)
	drawTube(p1x, p1y, p2x, p2y, 5.4, false)
	drawTube(p2x, p2y, tipX, tipY, 4.8, false)

	// Headshell & cartridge assembly angled along final tube segment.
	hx, hy := tipX-14, tipY+12
	vx, vy := hx-p2x, hy-p2y
	hlen := math.Hypot(vx, vy)
	ux, uy := vx/hlen, vy/hlen
	nx, ny := -uy, ux

	// Finger lift lever extending to the right of headshell.
	liftStartX, liftStartY := tipX+nx*6, tipY+ny*6
	liftEndX, liftEndY := liftStartX+nx*18+ux*6, liftStartY+ny*18+uy*6
	drawTube(liftStartX, liftStartY, liftEndX, liftEndY, 2.4, false)

	// Matte-anodized headshell body + brushed top plate + crimson stylus dot.
	shellMinX := max(0, int(math.Floor(tipX-44)))
	shellMaxX := min(w-1, int(math.Ceil(tipX+32)))
	shellMinY := max(0, int(math.Floor(tipY-34)))
	shellMaxY := min(h-1, int(math.Ceil(tipY+44)))
	for y := shellMinY; y <= shellMaxY; y++ {
		for x := shellMinX; x <= shellMaxX; x++ {
			dx := float64(x) + 0.5 - tipX
			dy := float64(y) + 0.5 - tipY
			along := dx*ux + dy*uy
			perp := dx*nx + dy*ny
			// Rounded rectangular headshell: along in [-8, +32], perp in [-12, +12].
			if along >= -9 && along <= 33 && math.Abs(perp) <= 13.5 {
				// Soft rounded corners.
				cxBox := clampRange(along, -4, 28)
				cyBox := clampRange(perp, -8.5, 8.5)
				cornerDist := math.Hypot(along-cxBox, perp-cyBox)
				if cornerDist <= 5.2 {
					aa := clamp01((5.0 - cornerDist) / 1.4)
					sh := 0.5 + 0.5*(1.0-perp/12.0)
					if dark {
						v := 28 + sh*28
						blendPixel(img, x, y, v, v, v+4, aa)
					} else {
						v := 32 + sh*26
						blendPixel(img, x, y, v, v, v+2, aa)
					}
					// Machined silver racing stripe / screw mounts on top of headshell.
					if along >= 2 && along <= 22 && math.Abs(perp) <= 3.2 {
						mr, mg, mb := metalBase(0.6 + sh*0.3)
						blendPixel(img, x, y, mr, mg, mb, aa*0.85)
					}
					// Subtle crimson audiophile cartridge tip near front of headshell.
					if along >= 24 && along <= 30 && math.Abs(perp) <= 5.5 {
						blendPixel(img, x, y, 178, 56, 52, aa*0.92)
					}
				}
			}
		}
	}

	// Precision multi-ring brushed-aluminum gimbal bearing base at (px, py).
	const baseR = 34.0
	minX := max(0, int(math.Floor(px-baseR-2)))
	maxX := min(w-1, int(math.Ceil(px+baseR+2)))
	minY := max(0, int(math.Floor(py-baseR-2)))
	maxY := min(h-1, int(math.Ceil(py+baseR+2)))
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			dx := float64(x) + 0.5 - px
			dy := float64(y) + 0.5 - py
			d := math.Hypot(dx, dy)
			if d > baseR+1.2 {
				continue
			}
			aa := clamp01((baseR + 0.8 - d) / 1.6)
			rn := d / baseR
			angle := math.Atan2(dy, dx)
			light := 0.5 + 0.5*math.Cos(angle+2.35)
			var rCol, gCol, bCol float64
			switch {
			case rn > 0.86:
				// Outer chamfered rim.
				rCol, gCol, bCol = metalBase(0.25 + light*0.65)
			case rn > 0.64:
				// Recessed dark anodized bearing well.
				v := 34 + light*24
				rCol, gCol, bCol = v, v, v+3
			case rn > 0.34:
				// Inner brushed gimbal cap.
				rCol, gCol, bCol = metalBase(0.35 + light*0.58)
			default:
				// Center pivot jewel screw.
				v := 56 + light*62
				rCol, gCol, bCol = v, v, v+4
			}
			blendPixel(img, x, y, rCol, gCol, bCol, aa)
		}
	}

	return img
}

func blendPixel(img *image.NRGBA, x, y int, r, g, b, a float64) {
	if a <= 0.001 {
		return
	}
	cur := img.NRGBAAt(x, y)
	nr, ng, nb, na := blendOver(float64(cur.R), float64(cur.G), float64(cur.B), float64(cur.A)/255.0, r, g, b, clamp01(a))
	img.SetNRGBA(x, y, color.NRGBA{
		R: clampU8(nr),
		G: clampU8(ng),
		B: clampU8(nb),
		A: clampU8(na * 255.0),
	})
}

func blendOver(dstR, dstG, dstB, dstA, srcR, srcG, srcB, srcA float64) (float64, float64, float64, float64) {
	outA := srcA + dstA*(1.0-srcA)
	if outA <= 1e-6 {
		return 0, 0, 0, 0
	}
	outR := (srcR*srcA + dstR*dstA*(1.0-srcA)) / outA
	outG := (srcG*srcA + dstG*dstA*(1.0-srcA)) / outA
	outB := (srcB*srcA + dstB*dstA*(1.0-srcA)) / outA
	return outR, outG, outB, outA
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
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

func clampU8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func smoothstep(edge0, edge1, x float64) float64 {
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3.0 - 2.0*t)
}
