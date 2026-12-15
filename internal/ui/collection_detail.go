package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

const (
	catalogRowHeight = 52
	collectionAll    = "全部歌曲"
	collectionHot    = "热门歌曲"
	collectionAlbums = "艺人专辑"
	sortOriginal     = "音源顺序"
	sortSong         = "按歌名"
	sortPopular      = "按热度"
	sortNewest       = "最新发布"
)

type collectionView struct {
	scroll                        *mygoui.ScrollState
	page                          *domain.CollectionPage
	query, order, tab             string
	lastQuery, lastOrder, lastTab string
	visible                       []domain.Track
	hot                           []domain.Track
	albums                        []domain.CatalogCollection
	choices                       []string
	autoPage                      int
	resumePending                 bool
}

func (s *Shell) openCollection(col domain.CatalogCollection) {
	v := &s.collection
	a := domain.Action{Kind: domain.ActionOpenCollection, Collection: &col}
	if v.page != nil {
		a.ReturnTo = domain.CollectionPosition{Tab: v.tab, Query: v.query, Order: v.order, OffsetY: v.scroll.Y()}
	}
	s.dispatch(a)
}

func (v *collectionView) begin(d domain.DiscoverState) {
	p := d.Collection
	if p == v.page {
		return
	}
	if p == nil {
		*v = collectionView{}
		return
	}
	if v.page == nil || v.page.Collection.SourceID != p.Collection.SourceID || v.page.Collection.ID != p.Collection.ID || v.page.Collection.Kind != p.Collection.Kind || p.Page < v.page.Page {
		*v = collectionView{scroll: mygoui.NewScrollState(), tab: collectionAll, order: sortOriginal}
		// Apply only when entering this visit, never on later append/error frames.
		if pos := d.CollectionResume; pos.Tab != "" {
			v.tab, v.query, v.order = pos.Tab, pos.Query, pos.Order
			v.scroll.ScrollTo(0, pos.OffsetY)
			v.resumePending = pos.OffsetY > 0
		}
	}
	v.page = p
	v.lastTab = "" // invalidate the projection on append, without resetting scroll
	v.hot, v.albums = p.HotTracks, p.Albums
	v.choices = []string{sortOriginal, sortSong}
	popular, dated := false, false
	for _, tr := range p.Tracks {
		popular = popular || tr.Popularity > 0
		dated = dated || tr.ReleaseDate != ""
	}
	if popular {
		v.choices = append(v.choices, sortPopular)
	}
	if dated {
		v.choices = append(v.choices, sortNewest)
	}
	if p.Collection.Kind != domain.CatalogArtist {
		return
	}
	if len(v.hot) == 0 && popular {
		var ranked []domain.Track
		for _, tr := range p.Tracks {
			if tr.Popularity > 0 {
				ranked = append(ranked, tr)
			}
		}
		slices.SortStableFunc(ranked, byPopularity)
		v.hot = ranked[:min(50, len(ranked))]
	}
	if len(v.albums) == 0 {
		seen := make(map[string]bool)
		for _, tr := range p.Tracks {
			id := tr.AlbumID()
			if id == "" || tr.Album == "" || seen[id] {
				continue
			}
			seen[id] = true
			v.albums = append(v.albums, domain.CatalogCollection{ID: id, Kind: domain.CatalogAlbum, SourceID: p.Collection.SourceID, Title: tr.Album, Subtitle: tr.Artist, CoverURL: tr.CoverRef})
		}
	}
}

func byPopularity(a, b domain.Track) int { return cmp.Compare(b.Popularity, a.Popularity) }

// The page pointer is a revision: the controller publishes a new immutable
// page only on successful load. Do not copy or sort the catalog every frame.
func (v *collectionView) tracks() []domain.Track {
	q := strings.ToLower(strings.TrimSpace(v.query))
	if v.lastQuery == q && v.lastOrder == v.order && v.lastTab == v.tab {
		return v.visible
	}
	if v.lastTab != "" {
		v.scroll.ScrollTo(0, 0)
	}
	v.lastQuery, v.lastOrder, v.lastTab = q, v.order, v.tab
	items := v.page.Tracks
	if v.tab == collectionHot {
		items = v.hot
	}
	if v.tab == collectionAlbums {
		items = nil
	}
	if q != "" {
		var matches []domain.Track
		for _, tr := range items {
			if strings.Contains(strings.ToLower(tr.Title), q) || strings.Contains(strings.ToLower(tr.Artist), q) || strings.Contains(strings.ToLower(tr.Album), q) {
				matches = append(matches, tr)
			}
		}
		items = matches
	} else if v.order != sortOriginal {
		items = slices.Clone(items)
	}
	switch v.order {
	case sortSong:
		slices.SortStableFunc(items, func(a, b domain.Track) int {
			return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		})
	case sortPopular:
		slices.SortStableFunc(items, byPopularity)
	case sortNewest:
		slices.SortStableFunc(items, func(a, b domain.Track) int { return strings.Compare(b.ReleaseDate, a.ReleaseDate) })
	}
	v.visible = items
	return items
}

func collectionProgress(p *domain.CollectionPage) string {
	if p.Collection.TrackCount > 0 {
		return fmt.Sprintf("已加载 %d / %d 首", len(p.Tracks), p.Collection.TrackCount)
	}
	return fmt.Sprintf("已加载 %d 首", len(p.Tracks))
}

func (s *Shell) renderCollectionControls(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	v := &s.collection

	if v.page.Collection.Kind == domain.CatalogArtist && (len(v.hot) > 0 || len(v.albums) > 0) {
		mygoui.Row().Key("collection-tabs").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(tok.Metrics.SpaceSM)).Children(func() {
			for _, tab := range []string{collectionAll, collectionHot, collectionAlbums} {
				if tab == collectionHot && len(v.hot) == 0 || tab == collectionAlbums && len(v.albums) == 0 {
					continue
				}
				s.renderChoiceChip(tok, pal, mp, "", "collection-tab-"+tab, tab, v.tab == tab, func() {
					if v.tab != tab {
						v.tab, v.query, v.order = tab, "", sortOriginal
						v.scroll.ScrollTo(0, 0)
					}
				})
			}
		})
	}
	if v.tab == collectionAlbums {
		return
	}

	mygoui.Row().Key("collection-filter").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(tok.Metrics.SpaceSM)).Children(func() {
		field := s.draftInput(&v.query, mygoui.SearchField)
		field.Placeholder("搜索已加载的歌名、艺人或专辑 (Ctrl+F)").Key("collection-query").Style(style.Grow(1), style.MinWidth(0)).Label("搜索已加载歌曲")
		if !snap.CommandPaletteOpen && !snap.QueueOpen && snap.Relink == nil {
			mygoui.Shortcut(mygoui.Ctrl, mygoui.KeyF, func() {
				v.scroll.ScrollTo(0, 0)
				field.Focus()
				field.SetTextSelection(0, utf8.RuneCountInString(v.query))
			})
		}

		s.draftSelect(&v.order, v.choices).Key("collection-sort").Label("歌曲排序").Style(style.NoShrink(true))
	})
}

func (s *Shell) renderCollectionFooter(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	v := &s.collection
	p := v.page
	if !p.HasMore || v.tab != collectionAll {
		return
	}
	col, number := p.Collection, p.Page+1
	load := func() {
		v.resumePending = false
		v.autoPage = number
		s.dispatch(domain.Action{Kind: domain.ActionLoadMoreCollection, Collection: &col, PageNumber: number})
	}

	footer := mygoui.Row().Key(fmt.Sprintf("collection-more-%d", number)).Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(tok.Metrics.SpaceSM))
	footer.Children(func() {
		mygoui.Text(collectionProgress(p)).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
		switch {
		case snap.Discover.CollectionBusy:

			mygoui.Text("正在加载更多歌曲…").Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
		case snap.Discover.CollectionError != "":
			s.renderGhostButton(tok, pal, mp, "retry-collection", "重试", "重试加载下一页", load)

			mygoui.Text("加载失败："+snap.Discover.CollectionError).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
		default:
			s.renderGhostButton(tok, pal, mp, "more-collection", "加载更多", "加载更多歌曲", load)
		}
	})
	// The marker has a separate identity for each page. Only a committed near-end
	// viewport may start one guarded request. A filter never drains the catalog.
	// The outer stage clips InViewMargin outside the visible scroll box.
	// Check remaining scroll distance, but not until this page has laid out.
	if v.scroll.MaxY() <= 0 {
		return
	}
	// Restoring the end of a long list is not a request to restart canceled I/O.
	// Manual loading is always available; scrolling away re-arms prefetch.
	if v.scroll.MaxY()-v.scroll.Y() > 5*catalogRowHeight || v.scroll.Y() <= 0 {
		v.resumePending = false
		return
	}
	covered := snap.CommandPaletteOpen || snap.NowPlayingOpen || snap.QueueOpen || snap.Relink != nil
	if !covered && !v.resumePending && v.autoPage != number && strings.TrimSpace(v.query) == "" && !snap.Discover.CollectionBusy && snap.Discover.CollectionError == "" {
		load()
	}
}

// Reserve the full extent in a single scroll container. Include the bounded
// detail header and several extra rows so even a scrollbar jump is covered.
func (v *collectionView) window(n int) (int, int) {
	_, h := windowSize()
	first := int(v.scroll.Y() / catalogRowHeight)
	return min(n, max(0, first-16)), min(n, first+int(h/catalogRowHeight)+7)
}
