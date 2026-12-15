package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"musicforev/internal/domain"
)

func hasTrackKey(tracks []domain.Track, key domain.TrackKey) bool {
	for _, tr := range tracks {
		if tr.Key == key {
			return true
		}
	}
	return false
}

func TestRunSearchTasksPublishesIncrementalResultsInTaskOrder(t *testing.T) {
	releaseSlow := make(chan struct{})
	slowStarted := make(chan struct{})
	fastDone := make(chan struct{})
	tasks := []searchTask{
		{
			name: "慢源",
			run: func(context.Context) ([]domain.Track, []domain.CatalogCollection, error) {
				close(slowStarted)
				<-releaseSlow
				return []domain.Track{{Key: "slow", Title: "Slow"}}, nil, nil
			},
		},
		{
			name: "快源",
			run: func(context.Context) ([]domain.Track, []domain.CatalogCollection, error) {
				close(fastDone)
				return []domain.Track{{Key: "fast", Title: "Fast"}}, nil, nil
			},
		},
	}

	var (
		mu      sync.Mutex
		batches []searchBatch
	)
	done := make(chan struct{})
	go func() {
		runSearchTasks(context.Background(), 2*time.Second, tasks, func(batch searchBatch) {
			mu.Lock()
			batches = append(batches, batch)
			mu.Unlock()
		})
		close(done)
	}()

	<-slowStarted
	<-fastDone
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		incremental := false
		for _, batch := range batches {
			if batch.Busy && hasTrackKey(batch.Tracks, "fast") {
				incremental = true
				break
			}
		}
		mu.Unlock()
		if incremental {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fast source result was not published before the slow source finished")
		}
		time.Sleep(5 * time.Millisecond)
	}

	close(releaseSlow)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("search did not settle after all sources finished")
	}

	mu.Lock()
	defer mu.Unlock()
	final := batches[len(batches)-1]
	if final.Busy {
		t.Fatal("final batch must not be busy")
	}
	if len(final.Tracks) != 2 || final.Tracks[0].Key != "slow" || final.Tracks[1].Key != "fast" {
		t.Fatalf("final tracks not merged in task order: %+v", final.Tracks)
	}
}

func TestRunSearchTasksStartsEveryTaskConcurrently(t *testing.T) {
	const taskCount = 3
	started := make(chan struct{}, taskCount)
	release := make(chan struct{})
	tasks := make([]searchTask, 0, taskCount)
	for idx := 0; idx < taskCount; idx++ {
		tasks = append(tasks, searchTask{
			name: "源",
			run: func(context.Context) ([]domain.Track, []domain.CatalogCollection, error) {
				started <- struct{}{}
				<-release
				return nil, nil, nil
			},
		})
	}

	done := make(chan struct{})
	go func() {
		runSearchTasks(context.Background(), 2*time.Second, tasks, func(searchBatch) {})
		close(done)
	}()
	for idx := 0; idx < taskCount; idx++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d of %d search tasks started; provider fan-out is not concurrent", idx, taskCount)
		}
	}
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("search did not finish after all tasks returned")
	}
}

func TestRunSearchTasksReportsProviderTimeout(t *testing.T) {
	tasks := []searchTask{
		{
			name: "慢源",
			run: func(ctx context.Context) ([]domain.Track, []domain.CatalogCollection, error) {
				<-ctx.Done()
				return nil, nil, ctx.Err()
			},
		},
		{
			name: "快源",
			run: func(context.Context) ([]domain.Track, []domain.CatalogCollection, error) {
				return []domain.Track{{Key: "fast", Title: "Fast"}}, nil, nil
			},
		},
	}

	var final searchBatch
	start := time.Now()
	runSearchTasks(context.Background(), 40*time.Millisecond, tasks, func(batch searchBatch) {
		final = batch
	})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("per-provider timeout was not enforced, took %v", elapsed)
	}
	if final.Busy {
		t.Fatal("final batch must not be busy")
	}
	if !strings.Contains(final.Error, "慢源：搜索超时") {
		t.Fatalf("expected timeout error, got %q", final.Error)
	}
	if len(final.Tracks) != 1 || final.Tracks[0].Key != "fast" {
		t.Fatalf("fast source results missing after peer timeout: %+v", final.Tracks)
	}
}

func TestCollectionDetailMetadataKeepsArtwork(t *testing.T) {
	card := domain.CatalogCollection{ID: "album", SourceID: "demo", Title: "Card", CoverURL: "https://example.invalid/card.png"}
	detail := domain.CatalogCollection{ID: card.ID, Title: "Detail"}
	if got := collectionDetailMetadata(card, detail); got.Title != detail.Title || got.CoverURL != card.CoverURL || got.SourceID != card.SourceID {
		t.Fatal(got)
	}
	detail.CoverURL = "https://example.invalid/full.png"
	for _, title := range []string{"Detail", ""} {
		detail.Title = title
		if got := collectionDetailMetadata(card, detail); got.CoverURL != detail.CoverURL || got.SourceID != card.SourceID || got.Title == "" {
			t.Fatal(got)
		}
	}
}

func TestCollectionPagingGuardsAndMerge(t *testing.T) {
	col := domain.CatalogCollection{SourceID: "src", Kind: domain.CatalogArtist, ID: "s", Title: "Singer", TrackCount: 3}
	first := &domain.CollectionPage{Collection: col, Page: 1, HasMore: true, Tracks: []domain.Track{{Key: "src:1"}, {Key: "src:2"}}, Albums: []domain.CatalogCollection{{ID: "al"}}, HotTracks: []domain.Track{{Key: "src:2"}}}
	state := domain.DiscoverState{Collection: first, CollectionError: "retry"}
	other := col
	other.Kind = domain.CatalogAlbum
	if !canLoadCollectionPage(state, col, 2) || canLoadCollectionPage(state, col, 3) || canLoadCollectionPage(state, other, 2) || canLoadCollectionPage(domain.DiscoverState{}, col, 2) {
		t.Fatal("stale or invalid page accepted, or retry blocked")
	}
	state.CollectionBusy = true
	if canLoadCollectionPage(state, col, 2) {
		t.Fatal("duplicate page request accepted")
	}
	for _, tracks := range [][]domain.Track{nil, first.Tracks, {{Key: "src:2"}, {Key: "src:3"}}} {
		got := mergeCollectionPage(col, first, domain.CollectionPage{Page: 2, HasMore: true, Tracks: tracks})
		want := 2
		if len(tracks) > 0 && tracks[0].Key == "src:2" {
			want = 3
		}
		if got.HasMore || len(got.Tracks) != want || got.Collection != col || len(got.Albums) != 1 || len(got.HotTracks) != 1 || got.Page != 2 {
			t.Fatal(got)
		}
		got.Tracks[0].Key = "changed"
		if first.Tracks[0].Key != "src:1" {
			t.Fatal("mutated previous page")
		}
	}
}
