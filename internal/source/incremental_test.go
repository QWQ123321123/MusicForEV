package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"musicforev/internal/domain"
)

func indexScan(r ScanResult) map[domain.TrackKey]domain.Track {
	m := make(map[domain.TrackKey]domain.Track, len(r.Tracks))
	for _, tr := range r.Tracks {
		m[tr.Key] = tr
	}
	return m
}
func TestIncrementalScanChangesAndOfflineRoot(t *testing.T) {
	dir, covers := t.TempDir(), t.TempDir()
	p := NewLocalProvider(true)
	folders := []string{dir}
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.wav", buildTestWAV(8000, 80))
	write("b.wav", buildTestWAV(8000, 80))
	var prev ScanResult
	scan := func(want int) {
		t.Helper()
		r, err := p.ScanIncremental(t.Context(), folders, covers, indexScan(prev))
		if err != nil || len(r.Tracks) != 2 || len(r.Reused) != want {
			t.Fatalf("reused=%d want %d tracks=%d err=%v", len(r.Reused), want, len(r.Tracks), err)
		}
		prev = r
	}
	scan(0)
	scan(2)
	write("a.wav", buildTestWAV(8000, 90))
	scan(1)
	write("a.png", []byte("per-track"))
	scan(1)
	scan(2)
	write("cover.jpg", []byte("shared"))
	scan(0)
	scan(2)
	ref := prev.Tracks[0].CoverRef
	if ref == "" {
		t.Fatal("no cover")
	}
	f := filepath.Join(covers, ref)
	if err := os.Truncate(f, 0); err != nil {
		t.Fatal(err)
	}
	scan(1)
	scan(2)
	if _, err := p.ScanIncremental(t.Context(), []string{filepath.Join(dir, "offline")}, covers, indexScan(prev)); err == nil {
		t.Fatal("offline root silently treated as empty")
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := p.ScanIncremental(ctx, folders, covers, indexScan(prev)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func BenchmarkLocalScan10K(b *testing.B) {
	dir, covers := b.TempDir(), b.TempDir()
	folders := []string{dir}
	data := buildTestWAV(8000, 80)
	for i := range 10000 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("track%05d.wav", i)), data, 0600); err != nil {
			b.Fatal(err)
		}
	}
	p := NewLocalProvider(true)
	var cold ScanResult
	b.Run("Cold", func(b *testing.B) {
		for b.Loop() {
			var err error
			cold, err = p.ScanFolders(b.Context(), folders, covers)
			if err != nil || len(cold.Tracks) != 10000 {
				b.Fatal(err, len(cold.Tracks))
			}
		}
	})
	prior := indexScan(cold)
	if len(prior) == 0 {
		return
	}
	b.Run("Unchanged", func(b *testing.B) {
		for b.Loop() {
			r, err := p.ScanIncremental(b.Context(), folders, covers, prior)
			if err != nil || len(r.Reused) != 10000 {
				b.Fatal(err, len(r.Reused))
			}
		}
	})
}
