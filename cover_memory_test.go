package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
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
	full, err := mygoui.DecodeBitmapScaled(raw, coverDecodeMaxSide)
	if err != nil {
		t.Fatal(err)
	}
	if w, height := full.Size(); w != 384 || height != 384 {
		t.Fatalf("playback artwork: %d x %d", w, height)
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
