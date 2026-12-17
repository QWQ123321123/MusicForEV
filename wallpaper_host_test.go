package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"testing"

	"musicforev/internal/domain"
	"musicforev/internal/store"
)

func TestWallpaperTarget(t *testing.T) {
	src := image.Pt(3840, 2160)
	for _, tc := range []struct {
		w, h int
		fit  domain.WallpaperFit
		want int
	}{
		{1160, 760, domain.WallpaperFitCover, 1536},
		{1200, 780, domain.WallpaperFitCover, 1536},
		{1160, 760, domain.WallpaperFitContain, 1280},
		{1740, 1140, domain.WallpaperFitCover, 2048},
		{3840, 2160, domain.WallpaperFitCover, 3840},
		{5000, 3000, domain.WallpaperFitContain, 3840},
	} {
		target := wallpaperTarget{image.Pt(tc.w, tc.h), tc.fit}
		if got := target.side(src); got != tc.want {
			t.Errorf("%+v: got %d", tc, got)
		}
	}
}

func TestWallpaperOrientationAfterResize(t *testing.T) {
	src := wallpaperSource{image.Pt(3840, 2160), true}
	for _, size := range []image.Point{image.Pt(1160, 760), image.Pt(760, 1160)} {
		if got := src.side(wallpaperTarget{size, domain.WallpaperFitCover}); got != 2304 {
			t.Fatalf("%v: EXIF cover side %d", size, got)
		}
	}
}

func TestDecodeWallpaper(t *testing.T) {
	target := wallpaperTarget{image.Pt(960, 540), domain.WallpaperFitCover}
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for _, format := range []string{"jpg", "png"} {
		var raw bytes.Buffer
		var err error
		if format == "jpg" {
			err = jpeg.Encode(&raw, img, nil)
		} else {
			err = png.Encode(&raw, img)
		}
		if err != nil {
			t.Fatal(err)
		}
		bmp, src, side, err := decodeWallpaper(raw.Bytes(), target)
		if err != nil {
			t.Fatal(err)
		}
		if w, h := bmp.Size(); src.size != img.Bounds().Size() || side != 1024 || w != 1024 || h != 576 {
			t.Errorf("%s: src %v side %d bitmap %dx%d", format, src, side, w, h)
		}
	}
	if _, _, _, err := decodeWallpaper([]byte("invalid"), target); err == nil {
		t.Fatal("invalid wallpaper accepted")
	}
}

func TestWallpaperRetiresStaleRequests(t *testing.T) {
	h := newWallpaperHost(nil, nil, nil, store.Paths{})
	ctx, cancel := context.WithCancel(context.Background())
	h.activeLoadID, h.cancelActiveCtx = "old.jpg", cancel
	oldGen := h.activeLoadGen
	h.cancelPendingLoad()
	if ctx.Err() == nil || h.activeLoadID != "" || oldGen == h.activeLoadGen {
		t.Fatal("late active bitmap could replace the current wallpaper")
	}
	items := []domain.WallpaperItem{{ID: "a"}, {ID: "b"}}
	h.setThumbViewport(items)
	thumbCtx, cancelThumb := context.WithCancel(context.Background())
	h.cancelThumbs = cancelThumb
	before := h.thumbGen
	h.setThumbViewport(items)
	if thumbCtx.Err() != nil {
		t.Fatal("identical viewport canceled pending thumbnails")
	}
	h.thumbs["a"] = nil
	h.setThumbViewport(items[1:])
	if thumbCtx.Err() == nil || h.thumbGen == before || len(h.thumbs) != 0 {
		t.Fatal("late thumbnail could repopulate a retired card")
	}
	h.Close()
}
