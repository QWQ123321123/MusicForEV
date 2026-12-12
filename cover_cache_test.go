package main

import (
	"strconv"
	"testing"

	mygoui "github.com/egoist/mygo/ui"
)

func newCoverCacheForTest() *audioHost {
	return &audioHost{covers: map[string]*cachedCover{}}
}

func TestCoverCacheEvictsUnshownBeforeVisible(t *testing.T) {
	h := newCoverCacheForTest()
	first := "visible-first"
	h.storeCover(first, &cachedCover{bmp: &mygoui.Bitmap{}})
	if img := h.Cover(first); img == nil {
		t.Fatal("stored cover should be returned")
	}
	for i := 0; i < maxCachedCovers-1; i++ {
		h.storeCover(coverRefForTest(i), &cachedCover{bmp: &mygoui.Bitmap{}})
	}
	// The cache is now full. A newly prefetched cover must displace an
	// off-screen entry rather than the one the current frame rendered.
	h.storeCover("newcomer", &cachedCover{bmp: &mygoui.Bitmap{}})

	if _, ok := h.covers[first]; !ok {
		t.Fatal("visible cover was evicted by prefetch churn")
	}
	if got := h.covers[coverRefForTest(0)]; got != nil {
		t.Fatal("oldest unshown cover should have been evicted")
	}
	if _, ok := h.covers["newcomer"]; !ok {
		t.Fatal("new cover was not stored")
	}
	if len(h.covers) != maxCachedCovers {
		t.Fatalf("cache size = %d, want %d", len(h.covers), maxCachedCovers)
	}
}

func TestCoverAccessRefreshesEvictionOrder(t *testing.T) {
	h := newCoverCacheForTest()
	h.storeCover("a", &cachedCover{bmp: &mygoui.Bitmap{}})
	h.storeCover("b", &cachedCover{bmp: &mygoui.Bitmap{}})
	h.storeCover("c", &cachedCover{bmp: &mygoui.Bitmap{}})

	if img := h.Cover("a"); img == nil {
		t.Fatal("cover a should be available")
	}
	if got := h.coverOrder[len(h.coverOrder)-1]; got != "a" {
		t.Fatalf("most recent cover = %q, want a", got)
	}

	h.storeCover("a", &cachedCover{bmp: &mygoui.Bitmap{}})
	count := 0
	for _, ref := range h.coverOrder {
		if ref == "a" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("cover order contains %d entries for a, want 1", count)
	}
}

func TestPinnedCoverSurvivesPrefetchChurn(t *testing.T) {
	h := newCoverCacheForTest()
	h.setPinnedCovers([]string{"page-cover"})
	h.storeCover("page-cover", &cachedCover{bmp: &mygoui.Bitmap{}})
	if img := h.Cover("page-cover"); img == nil {
		t.Fatal("page cover should be available")
	}
	for i := 0; i < maxCachedCovers-1; i++ {
		h.storeCover(coverRefForTest(i), &cachedCover{bmp: &mygoui.Bitmap{}})
	}
	// Long after the page has rendered, in-flight Discover prefetches keep
	// completing. The cover on screen must never be one of their victims.
	for i := 0; i < maxCachedCovers*2; i++ {
		h.storeCover("late-prefetch-"+strconv.Itoa(i), &cachedCover{bmp: &mygoui.Bitmap{}})
	}
	if _, ok := h.covers["page-cover"]; !ok {
		t.Fatal("pinned page cover was evicted by prefetch churn")
	}
	if len(h.covers) != maxCachedCovers {
		t.Fatalf("cache size = %d, want %d", len(h.covers), maxCachedCovers)
	}
}

func TestPlaybackPinSurvivesPrefetchChurn(t *testing.T) {
	h := newCoverCacheForTest()
	h.playbackPin = "now-playing-cover"
	h.storeCover(h.playbackPin, &cachedCover{bmp: &mygoui.Bitmap{}})
	if img := h.Cover(h.playbackPin); img == nil {
		t.Fatal("now playing cover should be available")
	}
	for i := 0; i < maxCachedCovers*2; i++ {
		h.storeCover(coverRefForTest(i), &cachedCover{bmp: &mygoui.Bitmap{}})
	}
	if _, ok := h.covers[h.playbackPin]; !ok {
		t.Fatal("now playing cover was evicted by prefetch churn")
	}
}

func TestAllPinnedCoverCacheStaysBounded(t *testing.T) {
	h := newCoverCacheForTest()
	h.pinnedCovers = map[string]bool{}
	for i := 0; i < maxCachedCovers; i++ {
		ref := coverRefForTest(i)
		h.pinnedCovers[ref] = true
		h.storeCover(ref, &cachedCover{bmp: &mygoui.Bitmap{}})
	}
	h.storeCover("newcomer", &cachedCover{bmp: &mygoui.Bitmap{}})
	if len(h.covers) != maxCachedCovers {
		t.Fatalf("cache size = %d, want %d", len(h.covers), maxCachedCovers)
	}
	if _, ok := h.covers["newcomer"]; !ok {
		t.Fatal("new cover was not stored")
	}
}

func TestSetPinnedCoversCapsReservation(t *testing.T) {
	h := newCoverCacheForTest()
	refs := make([]string, maxCachedCovers*2)
	for i := range refs {
		refs[i] = coverRefForTest(i)
	}
	h.setPinnedCovers(refs)
	if len(h.pinnedCovers) != maxPinnedCovers {
		t.Fatalf("pinned covers = %d, want %d", len(h.pinnedCovers), maxPinnedCovers)
	}
}

func coverRefForTest(i int) string {
	return "prefetch-" + strconv.Itoa(i)
}
