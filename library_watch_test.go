package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/store"
)

func TestLibraryWatchFiltersAndDetectsNewTrack(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "album")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	opts := libraryWatchOptions(root, store.Paths{DataDir: root, CoversCacheDir: filepath.Join(root, "covers")})
	opts.Debounce = 30 * time.Millisecond
	if !opts.Ignore("musicforev.db-wal", false) || !opts.Ignore("artwork", true) || !opts.Ignore("covers", true) || opts.Ignore("album", true) || opts.Ignore("album/song.FLAC", false) || opts.Ignore("cover.png", false) {
		t.Fatal("incorrect watch filter")
	}
	ctx, stop := context.WithTimeout(t.Context(), 6*time.Second)
	defer stop()
	w, err := mygo.WatchFiles(ctx, root, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, name := range []string{"ignored.tmp", "added.wav"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for {
		batch, err := w.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range batch {
			if event.Path == "album/ignored.tmp" {
				t.Fatal("unrelated write triggered scan")
			}
			if event.Path == "album/added.wav" {
				return
			}
		}
	}
}
func TestCoverBudgetOnlyRetainsPlayingOriginal(t *testing.T) {
	h := newCoverCacheForTest()
	h.playbackPin = "now"
	h.storeCover("now", &cachedCover{rawBytes: []byte("media")})
	h.setPinnedCovers([]string{"visible"})
	h.storeCover("visible", &cachedCover{rawBytes: []byte("large")})
	for i := range 10000 {
		h.storeCover(fmt.Sprint(i), &cachedCover{rawBytes: []byte("large")})
	}
	if len(h.covers) != maxCachedCovers || h.covers["visible"] == nil || h.covers["now"] == nil || len(h.covers["now"].rawBytes) == 0 {
		t.Fatal("evicted pinned artwork or exceeded budget")
	}
	for ref, e := range h.covers {
		if ref != "now" && len(e.rawBytes) != 0 {
			t.Fatal("retained original", ref)
		}
	}
}
