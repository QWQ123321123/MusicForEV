package store

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"musicforev/internal/domain"
)

func testPaths(t *testing.T) Paths {
	t.Helper()
	root := t.TempDir()
	p, err := ResolvePaths(PathOptions{
		UserDataDir:    filepath.Join(root, "data"),
		SystemCacheDir: filepath.Join(root, "cache"),
	})
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	if err := p.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	return p
}

func writeSamplePNG(t *testing.T, path string, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("encode png: %v", err)
	}
	_ = f.Close()
}

func writeAnimatedGIF(t *testing.T, path string) {
	t.Helper()
	pal := color.Palette{color.Black, color.White}
	f1 := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create gif: %v", err)
	}
	err = gif.EncodeAll(f, &gif.GIF{
		Image: []*image.Paletted{f1, f2},
		Delay: []int{10, 10},
	})
	_ = f.Close()
	if err != nil {
		t.Fatalf("encode gif: %v", err)
	}
}

func TestResolveWallpaperFileRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"", ".", "..", "../secret.png", `..\secret.png`, "sub/a.png", `sub\a.png`} {
		if _, err := ResolveWallpaperFile(root, bad); !errors.Is(err, ErrInvalidWallpaperID) {
			t.Fatalf("expected ErrInvalidWallpaperID for %q, got %v", bad, err)
		}
	}
	got, err := ResolveWallpaperFile(root, "abc123.png")
	if err != nil || got != filepath.Join(root, "abc123.png") {
		t.Fatalf("ResolveWallpaperFile valid failed: (%q, %v)", got, err)
	}
}

func TestRejectOversizedWallpaperBeforeThumbnail(t *testing.T) {
	paths := testPaths(t)
	file := filepath.Join(t.TempDir(), "huge.png")
	writeSamplePNG(t, file, color.RGBA{A: 255})
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// Change just the IHDR dimensions and checksum, without a huge fixture.
	binary.BigEndian.PutUint32(data[16:20], 8001)
	binary.BigEndian.PutUint32(data[20:24], 8000)
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := Open(ctx, paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, _, err := s.ImportWallpaper(ctx, paths, file); err == nil {
		t.Fatal("accepted oversized wallpaper")
	}
	if files, err := os.ReadDir(paths.WallpapersDir); err != nil || len(files) != 0 {
		t.Fatalf("unexpected files: %v, %v", files, err)
	}
}

func TestImportDeduplicateListAndDeleteWallpapers(t *testing.T) {
	ctx := context.Background()
	paths := testPaths(t)
	s, err := Open(ctx, paths.DBPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	srcDir := t.TempDir()
	pngPath := filepath.Join(srcDir, "morning-paper.png")
	writeSamplePNG(t, pngPath, color.RGBA{R: 220, G: 214, B: 202, A: 255})

	gifPath := filepath.Join(srcDir, "rain.gif")
	writeAnimatedGIF(t, gifPath)

	mp4Path := filepath.Join(srcDir, "clouds.mp4")
	if err := os.WriteFile(mp4Path, []byte("fake-mp4-header"), 0o644); err != nil {
		t.Fatalf("write mp4: %v", err)
	}

	badPath := filepath.Join(srcDir, "script.exe")
	if err := os.WriteFile(badPath, []byte("mz"), 0o644); err != nil {
		t.Fatalf("write bad file: %v", err)
	}
	if _, _, err := s.ImportWallpaper(ctx, paths, badPath); !errors.Is(err, ErrUnsupportedWallpaper) {
		t.Fatalf("expected ErrUnsupportedWallpaper, got %v", err)
	}

	imgItem, list, err := s.ImportWallpaper(ctx, paths, pngPath)
	if err != nil {
		t.Fatalf("import png: %v", err)
	}
	if imgItem.Kind != domain.WallpaperKindImage || imgItem.ThumbFile == "" || len(list) != 1 {
		t.Fatalf("unexpected imported png item=%+v len=%d", imgItem, len(list))
	}
	if _, err := os.Stat(filepath.Join(paths.WallpaperThumbsDir, imgItem.ThumbFile)); err != nil {
		t.Fatalf("expected thumbnail file: %v", err)
	}

	// Removing original source file does not affect the copied managed wallpaper.
	_ = os.Remove(pngPath)
	if _, err := os.Stat(filepath.Join(paths.WallpapersDir, imgItem.ID)); err != nil {
		t.Fatalf("expected copied wallpaper to persist: %v", err)
	}

	gifItem, _, err := s.ImportWallpaper(ctx, paths, gifPath)
	if err != nil || gifItem.Kind != domain.WallpaperKindAnimated {
		t.Fatalf("import animated gif = (%+v, %v)", gifItem, err)
	}

	// Re-importing the exact same GIF bytes deduplicates rather than creating a second entry.
	gifDup, list, err := s.ImportWallpaper(ctx, paths, gifPath)
	if err != nil || gifDup.ID != gifItem.ID || len(list) != 2 {
		t.Fatalf("deduplicate gif failed: dup=%+v len=%d err=%v", gifDup, len(list), err)
	}

	vidItem, list, err := s.ImportWallpaper(ctx, paths, mp4Path)
	if err != nil || vidItem.Kind != domain.WallpaperKindVideo || vidItem.ThumbFile != "" || len(list) != 3 {
		t.Fatalf("import mp4 = (%+v, len=%d, err=%v)", vidItem, len(list), err)
	}

	kept, err := s.DeleteWallpaper(ctx, paths, imgItem.ID)
	if err != nil || len(kept) != 2 {
		t.Fatalf("DeleteWallpaper failed: len=%d err=%v", len(kept), err)
	}
	if _, err := os.Stat(filepath.Join(paths.WallpapersDir, imgItem.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected deleted wallpaper file removed, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.WallpaperThumbsDir, imgItem.ThumbFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected deleted thumbnail removed, got err=%v", err)
	}
}
