package ui

import (
	"fmt"
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func collectionFixture(n int) *domain.CollectionPage {
	p := &domain.CollectionPage{Collection: domain.CatalogCollection{Kind: domain.CatalogArtist, ID: "s", SourceID: "test", Title: "AQUAPLUS", TrackCount: n + 1}, Page: 1, HasMore: true, Albums: []domain.CatalogCollection{{Kind: domain.CatalogAlbum, ID: "a", Title: "First Album"}}}
	for i := 1; i <= n; i++ {
		p.Tracks = append(p.Tracks, domain.Track{Key: domain.TrackKey(fmt.Sprintf("test:%d", i)), Title: fmt.Sprintf("Song %03d", i), Artist: "AQUAPLUS", Album: "First Album", SourceID: "test", Available: true})
	}
	p.HotTracks = []domain.Track{p.Tracks[n-1]}
	return p
}

func TestCollectionVirtualScrollRetryAppend(t *testing.T) {
	p := collectionFixture(100)
	var requests []domain.Action
	var played domain.Action
	state, s, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavLibrary, Settings: domain.DefaultSettings(), Discover: domain.DiscoverState{Collection: p}}, nil, func(a domain.Action) {
		switch a.Kind {
		case domain.ActionLoadMoreCollection:
			requests = append(requests, a)
		case domain.ActionPlayTrackList:
			played = a
		}
	})
	tt.Resize(1180, 800)
	tt.Frame()
	if len(requests) != 0 || !tt.HasText("已加载 100 / 101 首") || tt.HasText("Song 100") || !tt.HasText("Song 001") || s.collection.scroll.MaxY() < 4500 {
		t.Fatalf("initial rows: requests=%d max=%v %v", len(requests), s.collection.scroll.MaxY(), tt.Texts())
	}
	s.collection.scroll.ScrollTo(0, s.collection.scroll.MaxY()-160)
	tt.Frame()
	tt.Frame()
	if len(requests) != 1 {
		t.Fatalf("expected one prefetch before reaching the bottom, got %d", len(requests))
	}
	s.collection.scroll.ScrollTo(0, s.collection.scroll.MaxY())
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Song 100") || tt.HasText("Song 001") || len(requests) != 1 || requests[0].PageNumber != 2 || requests[0].Collection.ID != "s" {
		t.Fatalf("near-end requests=%v, rows=%v", requests, tt.Texts())
	}
	state.Discover.CollectionBusy = true
	tt.Frame()
	if !tt.HasText("正在加载更多歌曲…") || len(requests) != 1 {
		t.Fatal("loading state lost")
	}
	state.Discover.CollectionBusy = false
	state.Discover.CollectionError = "超时"
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Song 100") || len(requests) != 1 || !tt.HasText("重试") {
		t.Fatalf("existing page lost on failure: %v", tt.Texts())
	}
	if err := tt.Click("重试加载下一页"); err != nil || len(requests) != 2 || requests[1].PageNumber != 2 {
		t.Fatalf("retry failed: %v, requests=%v", err, requests)
	}
	next := p.Clone()
	next.Page = 2
	next.HasMore = false
	next.Tracks = append(next.Tracks, domain.Track{Key: "test:101", Title: "Song 101", SourceID: "test", Available: true})
	state.Discover = domain.DiscoverState{Collection: next}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Song 101") || tt.HasText("Song 001") || len(requests) != 2 {
		t.Fatalf("append lost scroll position: %v", tt.Texts())
	}
	if err := tt.Click("试听 Song 101"); err != nil || played.Index != 100 || len(played.Tracks) != 101 {
		t.Fatalf("wrong playback: %v index=%d size=%d", err, played.Index, len(played.Tracks))
	}
}

func TestCollectionFilterTabsAndReopen(t *testing.T) {
	p := collectionFixture(100)
	var opened, played domain.Action
	state, s, tt := newTestShellWithMedia(domain.Snapshot{Settings: domain.DefaultSettings(), Discover: domain.DiscoverState{Collection: p}}, nil, func(a domain.Action) {
		switch a.Kind {
		case domain.ActionOpenCollection:
			opened = a
		case domain.ActionPlayTrackList:
			played = a
		case domain.ActionLoadMoreCollection:
			t.Error("filter/tab triggered automatic paging")
		}
	})
	tt.Resize(1060, 850)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v %v", label, err, tt.Texts())
		}
	}
	click("搜索已加载歌曲")
	tt.Type("temporary")
	tt.Key(mygoui.Ctrl, mygoui.KeyA)
	tt.Type("sOnG 049")
	tt.Frame()
	if tt.HasText("Song 001") || !tt.HasText("Song 049") {
		t.Fatalf("filter: %v", tt.Texts())
	}
	click("播放结果")
	if len(played.Tracks) != 1 || played.Tracks[0].Key != "test:49" {
		t.Fatal("filtered play ignored")
	}
	click("热门歌曲")
	tt.Frame()
	if !tt.HasText("Song 100") || tt.HasText("Song 049") {
		t.Fatal("hot tracks missing")
	}
	click("艺人专辑")
	tt.Frame()
	if tt.HasText("Song 100") {
		t.Fatalf("album tab retained tracks: tab=%s section=%s %v", s.collection.tab, state.Section, tt.Texts())
	}
	click("打开合集 First Album")
	if opened.Collection == nil || opened.Collection.SourceID != "test" || opened.Collection.ID != "a" {
		t.Fatal(opened)
	}
	click("全部歌曲")
	click("搜索已加载歌曲")
	tt.Type("nothing")
	tt.Frame()
	if !tt.HasText("已加载的歌曲中没有匹配结果。") {
		t.Fatal(tt.Texts())
	}
	state.Discover = domain.DiscoverState{}
	tt.Frame()
	tt.Frame()
	state.Discover.Collection = p
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Song 001") || s.collection.query != "" || s.collection.scroll.Y() != 0 {
		t.Fatal("stale filter after reopen")
	}
}

func TestCollectionSortDoesNotMutatePage(t *testing.T) {
	p := collectionFixture(3)
	p.HotTracks = nil
	p.Albums = nil
	p.Collection.TrackCount = 0
	p.Tracks[0].Title = "Zulu"
	p.Tracks[1].Popularity = 8
	p.Tracks[2].ReleaseDate = "2026-01-02"
	p.Tracks[1].ExtraJSON = `{"albumId":"a"}`
	var v collectionView
	v.begin(domain.DiscoverState{Collection: p})
	if len(v.hot) != 1 || len(v.albums) != 1 || len(v.choices) != 4 || collectionProgress(p) != "已加载 3 首" {
		t.Fatal("source metadata missing")
	}
	for order, key := range map[string]domain.TrackKey{sortSong: "test:2", sortNewest: "test:3", sortPopular: "test:2", sortOriginal: "test:1"} {
		v.order = order
		if v.tracks()[0].Key != key || p.Tracks[0].Title != "Zulu" {
			t.Fatalf("bad ordering %s", order)
		}
	}
}

func TestCollectionKeyboardSearchAndBack(t *testing.T) {
	p := collectionFixture(120)
	var closed int
	state, s, tt := newTestShellWithMedia(domain.Snapshot{Settings: domain.DefaultSettings(), Discover: domain.DiscoverState{Collection: p}}, nil, func(a domain.Action) {
		if a.Kind == domain.ActionCloseCollection {
			closed++
		}
	})
	tt.Resize(960, 680)
	tt.Frame()
	s.collection.scroll.ScrollTo(0, 3250)
	tt.Frame()
	tt.Key(mygoui.Ctrl, mygoui.KeyF)
	tt.Type("Song 070")
	tt.Frame()
	if s.collection.query != "Song 070" || s.collection.scroll.Y() != 0 || !tt.HasText("Song 070") {
		t.Fatalf("search did not focus from deep scroll: query=%q y=%v %v", s.collection.query, s.collection.scroll.Y(), tt.Texts())
	}
	tt.Key(mygoui.Ctrl, mygoui.KeyF)
	tt.Type("Song 017")
	if s.collection.query != "Song 017" {
		t.Fatalf("search not selected: %q", s.collection.query)
	}
	tt.Key(0, mygoui.KeyEscape)
	tt.Frame()
	if closed != 0 || s.collection.query != "" {
		t.Fatalf("Escape should clear the query first: %q, closed=%d", s.collection.query, closed)
	}
	state.QueueOpen = true
	tt.Frame()
	tt.Key(0, mygoui.KeyEscape)
	if closed != 0 || state.QueueOpen {
		t.Fatal("Escape skipped the queue layer")
	}
	tt.Frame()
	tt.Key(0, mygoui.KeyEscape)
	if closed != 1 {
		t.Fatalf("expected collection back, got %d", closed)
	}
	state.Discover = domain.DiscoverState{CollectionReq: &p.Collection, CollectionBusy: true}
	tt.Frame()
	tt.Key(0, mygoui.KeyEscape)
	if closed != 2 {
		t.Fatal("pending page did not accept Escape")
	}
}

func TestCollectionReturnRestoresPositionOnce(t *testing.T) {
	p := collectionFixture(120)
	var opened domain.Action
	state, s, tt := newTestShellWithMedia(domain.Snapshot{Settings: domain.DefaultSettings(), Discover: domain.DiscoverState{Collection: p}}, nil, func(a domain.Action) {
		if a.Kind == domain.ActionOpenCollection {
			opened = a
		}
	})
	tt.Resize(1050, 800)
	tt.Frame()
	if err := tt.Click("艺人专辑"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("打开合集 First Album"); err != nil {
		t.Fatal(err)
	}
	if opened.ReturnTo.Tab != collectionAlbums {
		t.Fatalf("missing parent tab: %+v", opened)
	}
	state.Discover = domain.DiscoverState{CollectionReq: opened.Collection, CollectionError: "offline"}
	tt.Frame()
	tt.Frame()
	state.Discover = domain.DiscoverState{Collection: p, CollectionResume: opened.ReturnTo}
	tt.Frame()
	if s.collection.tab != collectionAlbums || tt.HasText("Song 001") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("全部歌曲"); err != nil {
		t.Fatal(err)
	}
	tt.Key(mygoui.Ctrl, mygoui.KeyF)
	tt.Type("song 0")
	s.collection.order = sortSong
	s.Refresh()
	tt.Frame()
	s.collection.scroll.ScrollTo(0, 2800)
	tt.Frame()
	s.openCollection(p.Albums[0])
	state.Discover = domain.DiscoverState{Collection: &domain.CollectionPage{Collection: *opened.Collection, Page: 1}}
	tt.Frame()
	tt.Frame()
	state.Discover = domain.DiscoverState{Collection: p, CollectionResume: opened.ReturnTo}
	tt.Frame()
	tt.Frame()
	v := &s.collection
	if v.scroll.Y() != 2800 || v.order != sortSong || v.query != "song 0" || tt.HasText("Song 001") || !tt.HasText("Song 050") {
		t.Fatalf("wrong position after back: %+v y=%v %v", opened.ReturnTo, v.scroll.Y(), tt.Texts())
	}
	tt.Key(mygoui.Ctrl, mygoui.KeyF)
	tt.Type("Song 004")
	next := p.Clone()
	next.Page++
	state.Discover.Collection = next
	tt.Frame()
	if v.query != "Song 004" || v.scroll.Y() != 0 || !tt.HasText("Song 004") {
		t.Fatal("append reapplied old position")
	}
}

func TestCollectionBackNearEndDoesNotRestartLoad(t *testing.T) {
	p := collectionFixture(100)
	requests := 0
	state, s, tt := newTestShellWithMedia(domain.Snapshot{Settings: domain.DefaultSettings(), Discover: domain.DiscoverState{Collection: p}}, nil, func(a domain.Action) {
		if a.Kind == domain.ActionLoadMoreCollection {
			requests++
		}
	})
	tt.Resize(960, 680)
	tt.Frame()
	bottom := s.collection.scroll.MaxY()
	state.Discover = domain.DiscoverState{CollectionReq: &p.Albums[0], CollectionBusy: true}
	tt.Frame()
	state.Discover = domain.DiscoverState{Collection: p, CollectionResume: domain.CollectionPosition{Tab: collectionAll, Order: sortOriginal, OffsetY: bottom}}
	tt.Frame()
	tt.Frame()
	if requests != 0 || !tt.HasText("Song 100") {
		t.Fatalf("back restarted load: %d %v", requests, tt.Texts())
	}
	s.collection.scroll.ScrollTo(0, 0)
	tt.Frame()
	s.collection.scroll.ScrollTo(0, bottom)
	tt.Frame()
	tt.Frame()
	if requests != 1 {
		t.Fatalf("scroll did not re-arm prefetch: %d", requests)
	}
}
