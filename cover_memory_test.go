package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"runtime"
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

func memoryCoverJPEG(t testing.TB) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = byte(i / 4)
		img.Pix[i+1] = byte(i / 4096)
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func BenchmarkListCover1024(b *testing.B) {
	raw := memoryCoverJPEG(b)
	b.ReportAllocs()
	var w, h int
	for b.Loop() {
		bmp, err := decodeCoverThumbnail(raw)
		if err != nil {
			b.Fatal(err)
		}
		w, h = bmp.Size()
	}
	b.ReportMetric(float64(w*h*4*maxCachedCovers)/(1<<20), "MiB/full-cache")
}

// Measure only live Go heap attributable to independent thumbnail buffers.
// GC is confined to this isolated benchmark; the application just drops refs.
func BenchmarkBackgroundCoverRetention(b *testing.B) {
	live := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	var full, hidden int64
	for b.Loop() {
		h := newCoverCacheForTest()
		var page []string
		for i := range 16 {
			page = append(page, coverRefForTest(i))
		}
		h.setPinnedCovers(page)
		h.setPlaybackPin(coverRefForTest(len(page)))
		base := live()
		for i := range maxCachedCovers {
			img := image.NewRGBA(image.Rect(0, 0, coverThumbMaxSide, coverThumbMaxSide))
			h.storeCover(coverRefForTest(i), &cachedCover{bmp: mygoui.NewBitmap(img), shown: true})
		}
		full += live() - base
		h.setCoverCacheHidden(true)
		hidden += live() - base
		runtime.KeepAlive(h)
	}
	b.ReportMetric(float64(full)/float64(b.N)/(1<<20), "MiB/full")
	b.ReportMetric(float64(hidden)/float64(b.N)/(1<<20), "MiB/hidden")
}

func TestCoverPlaybackBudgetAndSwitch(t *testing.T) {
	raw := memoryCoverJPEG(t)
	thumb, err := decodeCoverThumbnail(raw)
	if err != nil {
		t.Fatal(err)
	}
	w, height := thumb.Size()
	if w != 192 || height != 192 || w*height*4*maxCachedCovers > 23<<20 {
		t.Fatalf("thumbnail budget exceeded: %d x %d", w, height)
	}
	full, ambient, err := decodePlaybackCover(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if w, height := full.Size(); w != 384 || height != 384 {
		t.Fatalf("playback artwork: %d x %d", w, height)
	}
	wantPalette, err := theme.ExtractAmbientPaletteFromBytes(raw)
	if err != nil || !ambient.Valid || ambient != wantPalette {
		t.Fatal("playback palette differs from original image")
	}
	h := newCoverCacheForTest()
	h.storeCover("a", &cachedCover{bmp: thumb, full: full, rawBytes: raw})
	if h.Cover("a") != thumb || h.covers["a"].rawBytes != nil {
		t.Fatal("unselected tile kept original")
	}
	h.setPlaybackPin("a")
	gen := h.mediaArtGen
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.mediaArtCancel = cancel
	pal := domain.AmbientPalette{Valid: true}
	if !h.applyMediaArt(gen, "a", full, raw, pal) || h.Cover("a") != full {
		t.Fatal("current artwork was not promoted")
	}
	if h.setPlaybackPin("a") || ctx.Err() != nil {
		t.Fatal("same cover started a new generation")
	}
	h.setPlaybackPin("b")
	if ctx.Err() == nil || h.Cover("a") != thumb || h.covers["a"].rawBytes != nil || !h.covers["a"].ambient.Valid {
		t.Fatal("old artwork not demoted")
	}
	h.setPlaybackPin("a")
	if h.applyMediaArt(gen, "a", full, raw, pal) || h.Cover("a") != thumb {
		t.Fatal("late result replaced the new generation")
	}
	h.closed = true
	if h.applyMediaArt(h.mediaArtGen, "a", full, raw, pal) {
		t.Fatal("closed host accepted a result")
	}
}

func TestCoverThumbnailAspectAndSmallImages(t *testing.T) {
	for _, tc := range []struct{ w, h, wantW, wantH int }{{800, 400, 192, 96}, {1, 512, 1, 192}, {24, 32, 24, 32}} {
		img := image.NewRGBA(image.Rect(0, 0, tc.w, tc.h))
		for _, format := range []string{"jpeg", "png"} {
			var buf bytes.Buffer
			var err error
			if format == "png" {
				err = png.Encode(&buf, img)
			} else {
				err = jpeg.Encode(&buf, img, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			bmp, err := decodeCoverThumbnail(buf.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			if w, h := bmp.Size(); w != tc.wantW || h != tc.wantH {
				t.Fatalf("%s %dx%d became %dx%d", format, tc.w, tc.h, w, h)
			}
		}
	}
}

func TestCancelledCoverDoesNotHoldDecodeSlot(t *testing.T) {
	h := &audioHost{decodeSem: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if h.acquireCoverSlot(ctx) || len(h.decodeSem) != 0 {
		t.Fatal("cancelled job took capacity")
	}
	h.decodeSem <- struct{}{}
	if h.acquireCoverSlot(ctx) || len(h.decodeSem) != 1 {
		t.Fatal("cancelled job disturbed active decode")
	}
}

func TestPlaybackCoverFallbackAndCancellation(t *testing.T) {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 1024, 512))); err != nil {
		t.Fatal(err)
	}
	jpegData := memoryCoverJPEG(t)
	// EXIF orientation 6 (rotate 90 degrees clockwise), big-endian TIFF.
	var landscape bytes.Buffer
	if err := jpeg.Encode(&landscape, image.NewRGBA(image.Rect(0, 0, 800, 400)), nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte{0xff, 0xe1, 0, 34, 'E', 'x', 'i', 'f', 0, 0, 'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 1, 0x12, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0, 0, 0, 0, 0}
	oriented := append([]byte{0xff, 0xd8}, exif...)
	oriented = append(oriented, landscape.Bytes()[2:]...)
	for _, tc := range []struct {
		raw  []byte
		w, h int
	}{
		{pngBuf.Bytes(), 384, 192}, {oriented, 192, 384}, {jpegData, 384, 384},
	} {
		bmp, _, err := decodePlaybackCover(t.Context(), tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		if w, h := bmp.Size(); w != tc.w || h != tc.h {
			t.Fatalf("got %dx%d, want %dx%d", w, h, tc.w, tc.h)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if bmp, _, err := decodePlaybackCover(ctx, tc.raw); err != context.Canceled || bmp != nil {
			t.Fatal("cancelled playback returned artwork")
		}
	}
}

func BenchmarkPlaybackCover1024(b *testing.B) {
	raw := memoryCoverJPEG(b)
	b.ReportAllocs()
	for b.Loop() {
		bmp, pal, err := decodePlaybackCover(b.Context(), raw)
		if err != nil || bmp == nil || !pal.Valid {
			b.Fatalf("playback artwork: %v", err)
		}
	}
}
