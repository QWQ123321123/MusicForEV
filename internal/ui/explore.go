package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

func (s *Shell) renderDiscoverPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	submitDiscoverSearch := func() {
		q := strings.TrimSpace(s.searchQuery)
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSearch})
		// Always run the search, even for an empty query: the host clears the
		// previous result set, so an empty field never sits above stale hits.
		s.dispatch(domain.Action{
			Kind:        domain.ActionRunSearch,
			StringValue: q,
			PluginID:    snap.Search.SourceID,
			CatalogKind: snap.Search.Kind,
		})
	}

	browsePlugins := filterPluginsByCap(snap.Plugins, domain.CapBrowse)
	disc := snap.Discover

	mygoui.Column().Key("discover-root").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		mygoui.Row().Key("discover-search-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			s.draftInput(&s.searchQuery, mygoui.SearchField).
				Placeholder("搜索歌曲、艺人或专辑").
				OnSubmit(submitDiscoverSearch).Key("discover-search-input").
				Style(style.Grow(1), style.MinWidth(0)).
				Label("搜索曲库与插件")

			s.renderSVGIconButton(tok, pal, mp, "discover-cmd-palette", iconCommand, "打开命令面板 (Ctrl+K)", 34, 15, snap.CommandPaletteOpen, func() {
				s.dispatch(domain.Action{Kind: domain.ActionToggleCommandPalette})
			})
		})

		if len(browsePlugins) == 0 {
			card := s.newSurfaceCard(tok, pal, mp)
			card.Children(func() {
				mygoui.Text("DISCOVER").
					Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.accent)))

				mygoui.Text("还没有启用支持“发现”的在线音源。可以在“插件”页安装或启用一个音源插件。").
					Style(style.FontSize(tok.Metrics.FontBody), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.7))
				mygoui.Row().Key("discover-empty-actions").Style(style.Padding(6, 0, 0, 0)).Children(func() {
					s.renderChoiceChip(tok, pal, mp, "", "btn-goto-plugins", "前往插件市场", true, func() {
						// Land on the market tab the copy above points at, not the
						// default "已安装" tab.
						s.dispatch(domain.Action{Kind: domain.ActionSetPluginsTab, PluginsTab: domain.PluginsTabMarket})
						s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlugins})
					})
				})
			})
			return
		}

		mygoui.Row().Key("discover-sources").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			for _, p := range browsePlugins {
				pid := p.Manifest.ID
				s.renderChoiceChip(tok, pal, mp, "disc-src", "disc-src-"+pid, p.Manifest.Name, disc.SourceID == pid, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSelectDiscoverSource, PluginID: pid})
				})
			}
			mygoui.Spacer()
			if disc.Busy {
				mygoui.Text("正在加载…").Key("discover-busy").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.accent)))
			} else if disc.SourceID != "" {
				s.renderGhostButton(tok, pal, mp, "btn-discover-refresh", "刷新", "刷新发现内容", func() {
					s.dispatch(domain.Action{Kind: domain.ActionSelectDiscoverSource, PluginID: disc.SourceID})
				})
			}
		})

		if disc.Error != "" {
			mygoui.Column().Key("discover-error-wrap").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				s.renderInlineError(tok, pal, "discover-error", disc.Error)
				mygoui.Row().Key("discover-error-actions").Style(style.Gap(8)).Children(func() {
					if disc.SourceID != "" {
						s.renderChoiceChip(tok, pal, mp, "", "btn-discover-retry", "重试加载", true, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSelectDiscoverSource, PluginID: disc.SourceID})
						})
					}
					s.renderGhostButton(tok, pal, mp, "btn-discover-goto-plugins", "前往插件配置", "前往插件管理检查配置与主机授权", func() {
						if disc.SourceID != "" {
							s.dispatch(domain.Action{Kind: domain.ActionSelectPlugin, PluginID: disc.SourceID})
						}
						s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlugins})
					})
				})
			})
		}

		if len(disc.Page.Sections) > 0 {
			mygoui.Row().Key("discover-sections").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
				for _, sec := range disc.Page.Sections {
					secID := sec.ID
					s.renderChoiceChip(tok, pal, mp, "disc-sec", "disc-sec-"+secID, sec.Title, disc.Section == secID, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSelectDiscoverTab, PluginID: disc.SourceID, StringValue: secID})
					})
				}
			})
		}

		if len(disc.Page.Collections) > 0 {
			mygoui.Column().Key("discover-collections-wrap").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				mygoui.Text("合集与专辑").Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
				s.renderCollectionGrid(tok, pal, mp, "disc-col", disc.SourceID, disc.Page.Collections)
			})
		}

		if len(disc.Page.Tracks) > 0 {
			heading := disc.Page.Title
			if heading == "" {
				heading = "推荐曲目"
			}
			mygoui.Column().Key("discover-tracks-wrap").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				mygoui.Row().Key("discover-tracks-head").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					mygoui.Text(heading).Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
					mygoui.Spacer()

					mygoui.Text("试听不会自动加入曲库").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				})
				s.renderCatalogTrackList(tok, pal, mp, snap, "disc-tr", disc.Page.Tracks, false)
			})
		} else if !disc.Busy && len(disc.Page.Collections) == 0 && disc.Error == "" {
			mygoui.Text("该分区暂无可展示曲目。").Key("discover-none").Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
		}

		if disc.Page.HasMore && disc.Page.NextCursor != "" && !disc.Busy {
			mygoui.Row().Key("discover-more-row").Style(style.Justify(style.Center), style.Width(style.Fill)).Children(func() {
				s.renderGhostButton(tok, pal, mp, "btn-disc-more", "加载更多", "加载更多发现内容", func() {
					s.dispatch(domain.Action{Kind: domain.ActionLoadMoreDiscover})
				})
			})
		}
	})
}

func collectionKindLabel(kind domain.CatalogKind) string {
	switch kind {
	case domain.CatalogAlbum:
		return "专辑"
	case domain.CatalogArtist:
		return "艺人"
	case domain.CatalogPlaylist:
		return "歌单"
	default:
		return "合集"
	}
}

func collectionSourceName(snap domain.Snapshot, sourceID string) string {
	if sourceID == "local" {
		return "本地曲库"
	}
	for _, p := range snap.Plugins {
		if p.Manifest.ID == sourceID {
			if name := strings.TrimSpace(p.Manifest.Name); name != "" {
				return name
			}
		}
	}
	return sourceID
}

func (s *Shell) renderCollectionDetail(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, page domain.CollectionPage) {
	col := page.Collection
	s.collectionArt.addCard(col.SourceID, col.CoverURL)
	v := &s.collection
	tracks := v.tracks()
	play, download := "播放全部", "下载全部"
	if strings.TrimSpace(v.query) != "" || v.tab == collectionHot {
		play, download = "播放结果", "下载结果"
	} else if page.HasMore {
		play, download = "播放已加载", "下载已加载"
	}

	mygoui.Column().Key("collection-detail").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		mygoui.Row().Key("col-detail-bar").Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
			s.renderGhostButton(tok, pal, mp, "btn-col-back", "← 返回", "返回上一页", func() {
				s.dispatch(domain.Action{Kind: domain.ActionCloseCollection})
			})
			if len(tracks) > 0 {
				s.renderChoiceChip(tok, pal, mp, "", "btn-col-play-all", play, true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: 0})
				})
				s.renderGhostButton(tok, pal, mp, "btn-col-download-all", download, download+"曲目", func() {
					s.dispatch(domain.Action{Kind: domain.ActionDownloadTracks, Tracks: tracks})
				})
			}
		})

		card := s.newSurfaceCard(tok, pal, mp)
		card.Children(func() {
			colCover := s.coverImage(col.CoverURL)
			mygoui.Row().Key("col-detail-head-row").Style(style.Width(style.Fill), style.Gap(18), style.Align(style.Center)).Children(func() {
				art := mygoui.Box().Key("col-detail-cover").
					Style(style.Width(112), style.Height(112), style.NoShrink(true), style.Radius(tok.Metrics.RadiusMD), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Align(style.Center), style.Justify(style.Center))
				art.Children(func() {
					if colCover != nil {
						mygoui.Image(func() mygoui.ImageSource { return colCover }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
					} else {
						mygoui.Icon(collectionPlaceholderIcon(col.Kind)).Style(style.Width(34), style.Height(34), style.TextColor(toColor(pal.textMuted.WithAlpha(0.65))))
					}
				})
				mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6)).Children(func() {
					mygoui.Text(collectionKindLabel(col.Kind)+" · "+collectionSourceName(snap, col.SourceID)).
						Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.accent)))

					mygoui.Text(col.Title).Style(style.MaxLines(2), style.FontSize(22), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
					progress := collectionProgress(v.page)
					if v.tab == collectionAlbums {
						progress = fmt.Sprintf("%d 张专辑", len(v.albums))
					} else if strings.TrimSpace(v.query) != "" || v.tab == collectionHot {
						progress += fmt.Sprintf(" · 显示 %d 首", len(tracks))
					}

					mygoui.Text(progress).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
					if col.Subtitle != "" {
						mygoui.Text(col.Subtitle).Style(style.MaxLines(2), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
					}
					if col.Description != "" {
						mygoui.Text(col.Description).Style(style.MaxLines(3), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.6))
					}
				})
			})
		})
		s.renderCollectionControls(tok, pal, mp, snap)
		// Keep the filter mounted while the virtual rows change under it.
		art := &s.collectionArt
		baseRows, baseCandidates := len(art.rows), len(art.candidates)
		mygoui.DynamicOn(func() int { return int(v.scroll.Y() / catalogRowHeight) }, func(int) {
			art.rows = art.rows[:baseRows]
			clear(art.candidates[baseCandidates:])
			art.candidates = art.candidates[:baseCandidates]
			defer s.observeArtwork(snap)
			if v.tab == collectionAlbums {
				s.renderCollectionGrid(tok, pal, mp, "artist-albums", col.SourceID, v.albums)
				return
			}

			if len(tracks) > 0 {
				s.renderCatalogTrackList(tok, pal, mp, snap, "col-tr", tracks, false)
			} else {
				msg := "该合集暂无曲目。"
				if strings.TrimSpace(v.query) != "" {
					msg = "已加载的歌曲中没有匹配结果。"
				}

				mygoui.Text(msg).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
			}
			s.renderCollectionFooter(tok, pal, mp, snap)
		})
	})
}

// renderCollectionPending shows the in-flight or failed state of a collection
// request. It renders in the same global slot as the detail page so navigation
// never forces the user into the Discover section.
func (s *Shell) renderCollectionPending(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	req := snap.Discover.CollectionReq
	if req == nil {
		return
	}
	col := *req

	mygoui.Column().Key("collection-pending").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		mygoui.Row().Key("col-pending-bar").Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
			s.renderGhostButton(tok, pal, mp, "btn-col-back", "← 返回", "返回上一页", func() {
				s.dispatch(domain.Action{Kind: domain.ActionCloseCollection})
			})
		})

		card := s.newSurfaceCard(tok, pal, mp)
		card.Children(func() {
			mygoui.Text(collectionKindLabel(col.Kind)+" · "+collectionSourceName(snap, col.SourceID)).
				Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.accent)))

			mygoui.Text(col.Title).
				Style(style.FontSize(22), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
			if snap.Discover.CollectionBusy {
				mygoui.Text("正在载入合集曲目…").
					Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
				return
			}
			errText := snap.Discover.CollectionError
			if errText == "" {
				errText = "合集加载未完成，请重试。"
			}

			mygoui.Text(errText).
				Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(tok.Colors.Danger)), style.LineHeight(1.55))
			s.renderChoiceChip(tok, pal, mp, "", "btn-col-retry", "重试加载", true, func() {
				s.openCollection(col)
			})
		})
	})
}

func (s *Shell) renderSearchPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	sr := snap.Search
	searchPlugins := filterPluginsByCap(snap.Plugins, domain.CapSearch)
	submitSearch := func() {
		s.dispatch(domain.Action{
			Kind:        domain.ActionRunSearch,
			StringValue: s.searchQuery,
			PluginID:    sr.SourceID,
			CatalogKind: sr.Kind,
		})
	}

	mygoui.Column().Key("search-root").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		mygoui.Row().Key("search-bar-row").Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
			s.draftInput(&s.searchQuery, mygoui.SearchField).
				Placeholder("搜索歌曲、艺人或专辑（本地曲库与已启用的在线音源）").
				OnSubmit(submitSearch).Key("search-input").
				Style(style.Grow(1), style.MinWidth(0)).
				Label("搜索关键词")

			s.renderChoiceChip(tok, pal, mp, "", "btn-run-search", "搜索", true, submitSearch)
		})

		mygoui.Row().Key("search-filters").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			s.renderChoiceChip(tok, pal, mp, "sr-src", "sr-src-all", "全部来源", sr.SourceID == "", func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetSearchSource, PluginID: ""})
			})
			s.renderChoiceChip(tok, pal, mp, "sr-src", "sr-src-local", "本地曲库", sr.SourceID == "local", func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetSearchSource, PluginID: "local"})
			})
			for _, p := range searchPlugins {
				pid := p.Manifest.ID
				s.renderChoiceChip(tok, pal, mp, "sr-src", "sr-src-"+pid, p.Manifest.Name, sr.SourceID == pid, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetSearchSource, PluginID: pid})
				})
			}
		})

		kindSpecs := []struct {
			kind  domain.CatalogKind
			label string
		}{
			{domain.CatalogTrack, "歌曲"},
			{domain.CatalogAlbum, "专辑"},
			{domain.CatalogPlaylist, "歌单"},
			{domain.CatalogArtist, "艺人"},
		}
		mygoui.Row().Key("search-kinds").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			for _, ks := range kindSpecs {
				k := ks.kind
				s.renderChoiceChip(tok, pal, mp, "sr-kind", "sr-kind-"+string(k), ks.label, sr.Kind == k, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetSearchKind, CatalogKind: k})
				})
			}
			mygoui.Spacer()
			if sr.Busy {
				mygoui.Text("搜索中…").Key("search-busy").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.accent)))
			}
		})

		if sr.Error != "" {
			s.renderInlineError(tok, pal, "search-error", sr.Error)
		}

		if strings.TrimSpace(sr.Query) == "" {
			s.renderEmptyStateCard(tok, pal, mp, sectionMeta[domain.NavSearch])
			return
		}

		if len(sr.Collections) > 0 {
			mygoui.Column().Key("search-col-wrap").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				mygoui.Text("匹配合集").Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
				s.renderCollectionGrid(tok, pal, mp, "sr-col", sr.SourceID, sr.Collections)
			})
		}

		if len(sr.Tracks) > 0 {
			mygoui.Column().Key("search-tr-wrap").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				mygoui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					mygoui.Textf("找到 %d 首曲目", len(sr.Tracks)).Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
					mygoui.Spacer()

					mygoui.Text("在线试听不会污染个人曲库").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				})
				s.renderCatalogTrackList(tok, pal, mp, snap, "sr-tr", sr.Tracks, true)
			})
		} else if !sr.Busy && len(sr.Collections) == 0 {
			mygoui.Textf("未找到与“%s”匹配的结果。", sr.Query).Key("search-empty-hit").
				Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
		}
	})
}

func collectionPlaceholderIcon(kind domain.CatalogKind) *mygoui.SVG {
	switch kind {
	case domain.CatalogArtist:
		return iconUser
	case domain.CatalogPlaylist:
		return iconPlaylist
	default:
		return iconDisc
	}
}

func (s *Shell) renderCollectionGrid(tok theme.Tokens, pal uiPalette, mp motionProfile, prefix, defaultSourceID string, cols []domain.CatalogCollection) {
	mygoui.Row().Key(prefix+"-grid").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(16)).Children(func() {
		for i, col := range cols {
			item := col
			if item.SourceID == "" {
				item.SourceID = defaultSourceID
			}
			coverImg := s.coverImage(item.CoverURL)

			card := mygoui.Column().Key(fmt.Sprintf("%s-%d-%s", prefix, i, item.ID)).
				Style(style.Width(182), style.Padding(10, 10, 12, 10), style.Gap(8), style.Radius(tok.Metrics.RadiusMD), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Cursor(style.CursorPointer)).
				Role(mygoui.RoleButton).
				Label("打开合集 " + item.Title).
				Focusable()

			s.collectionArt.observe(card, tok.Metrics.SpaceXL, func() { s.collectionArt.addCard(item.SourceID, item.CoverURL) })

			card.Style(controlFeedback(pal), style.Hover(style.BorderColor(toColor(pal.accentBorder))))

			card.Style(mp.hoverColors.attr())
			applyButtonPose(card, mp, false, pose{Y: -2, Scale: 1.015}, pose{Scale: 0.97})
			card.OnClick(func() {
				s.openCollection(item)
			})
			card.Children(func() {
				art := mygoui.Box().Key(fmt.Sprintf("%s-art-%d", prefix, i)).
					Style(style.Width(160), style.Height(160), style.Radius(tok.Metrics.RadiusSM), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Align(style.Center), style.Justify(style.Center))
				art.Children(func() {
					if coverImg != nil {
						mygoui.Image(func() mygoui.ImageSource { return coverImg }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
					} else {
						mygoui.Icon(collectionPlaceholderIcon(item.Kind)).Style(style.Width(36), style.Height(36), style.TextColor(toColor(pal.textMuted.WithAlpha(0.55))))
					}
				})
				mygoui.Column().Style(style.Width(style.Fill), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(3), style.Padding(0, 2, 0, 2)).Children(func() {
					mygoui.Text(item.Title).
						Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
					sub := item.Subtitle
					if sub == "" {
						sub = strings.ToUpper(string(item.Kind))
					}

					mygoui.Text(sub).
						Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				})
			})
		}
	})
}

func (s *Shell) renderCatalogTrackList(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, prefix string, tracks []domain.Track, showSource bool) {
	var activeKey domain.TrackKey
	if snap.Playback.Current != nil {
		activeKey = snap.Playback.Current.Key
	}

	card := mygoui.Column().Key(prefix+"-card").
		Style(style.Width(style.Fill), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusLG), style.Overflow(style.Clip)).
		Style(mp.surfaceColors.attr())
	if pal.hasWallpaper {
		card.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 20, Color: toColor(pal.cardShadow)}))
	}
	card.Children(func() {
		start, end := 0, len(tracks)
		if prefix == "col-tr" {
			start, end = s.collection.window(len(tracks))
		}
		spacer := func(key string, rows int) {
			if rows > 0 {
				mygoui.Box().Key(key).Style(style.Height(float32(rows)*catalogRowHeight), style.NoShrink(true))
			}
		}
		spacer("skipped-before", start)
		for idx := start; idx < end; idx++ {
			item := tracks[idx]
			title := trackDisplayTitle(item)
			artist := item.Artist
			if artist == "" {
				artist = "未知艺人"
			}
			isCurrent := activeKey != "" && item.Key == activeKey
			row := mygoui.Row().Key(fmt.Sprintf("%s-row-%s-%d", prefix, item.Key, idx)).
				Style(style.Width(style.Fill), style.Height(catalogRowHeight), style.NoShrink(true), style.Padding(0, 14, 0, 16), style.Gap(10), style.Align(style.Center))

			s.collectionArt.observe(row, tok.Metrics.SpaceXL, func() {
				art := item
				if art.SourceID == "" {
					if page := snap.Discover.Collection; page != nil {
						art.SourceID = page.Collection.SourceID
					} else if snap.Section == domain.NavSearch {
						art.SourceID = snap.Search.SourceID
					} else {
						art.SourceID = snap.Discover.SourceID
					}
				}
				s.collectionArt.add(art)
			})

			s.trackHover(row, item)
			bg := theme.Color{}
			if isCurrent {
				bg = pal.accentSoft
			} else {
				row.Style(controlFeedback(pal))
			}

			row.Style(style.Background(toColor(bg))).Style(mp.hoverColors.attr())
			row.Children(func() {
				if isCurrent {
					mygoui.Box().Style(style.Position(style.Absolute), style.Left(4), style.Top(14), style.Width(2.5), style.Height(24), style.Radius(tok.Metrics.RadiusPill), style.Background(toColor(pal.accent))).IgnoreInput(true)
				}
				trigger := mygoui.Row().Key(fmt.Sprintf("%s-play-%d", prefix, idx)).
					Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(style.Fill), style.Overflow(style.ClipX), style.Gap(12), style.Align(style.Center), style.Cursor(style.CursorPointer)).
					Role(mygoui.RoleButton).
					Label("试听 " + title).
					Focusable()
				trigger.OnClick(func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: idx})
				})
				trigger.Children(func() {
					trCover := s.coverImage(item.CoverRef)

					art := mygoui.Box().Key(fmt.Sprintf("%s-art-%d", prefix, idx)).
						Style(style.Width(36), style.Height(36), style.NoShrink(true), style.Radius(6), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.Align(style.Center), style.Justify(style.Center))
					art.Children(func() {
						if trCover != nil {
							mygoui.Image(func() mygoui.ImageSource { return trCover }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
						} else {
							mygoui.Icon(iconMusic).Style(style.Width(15), style.Height(15), style.TextColor(toColor(pal.textMuted.WithAlpha(0.6))))
						}
					})
					mygoui.Column().Style(style.Grow(2), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).Children(func() {
						tc := pal.textPrimary
						fw := 450
						if isCurrent {
							tc = pal.accent
							if tok.IsDark() && pal.hasWallpaper {
								tc = pal.textPrimary
							}
							fw = 600
						}

						mygoui.Text(title).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontBody), style.FontWeight(style.Weight(fw)), style.TextColor(toColor(tc)))
						s.renderTrackArtistLine(tok, pal, item, artist, prefix, idx)
					})
					s.renderTrackAlbumCell(tok, pal, item, prefix, idx, 1)
					if showSource {
						srcLabel := item.SourceID
						if srcLabel == "local" {
							srcLabel = "本地"
						}

						mygoui.Box().Style(style.NoShrink(true), style.Padding(2, 7, 2, 7), style.Radius(4), style.Background(toColor(pal.controlBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder))).Children(func() {
							mygoui.Text(srcLabel).Style(style.FontSize(11), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
						})
					}
				})

				um := snap.TrackMeta[item.Key]
				heart := "♡"
				if um.Liked {
					heart = "♥"
				}

				mygoui.Text(formatDurationMS(item.DurationMS)).Style(style.NoShrink(true), style.Width(48), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				s.renderDownloadAction(tok, pal, mp, snap, prefix, item, true)
				likeLabel := "红心并收藏 " + title
				if um.Liked {
					likeLabel = "取消红心 " + title
				}
				s.renderGhostButton(tok, pal, mp, fmt.Sprintf("%s-like-%d", prefix, idx), heart, likeLabel, func() {
					cp := item
					s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &cp, BoolValue: !um.Liked})
				})
				if !um.InLibrary {
					s.renderGhostButton(tok, pal, mp, fmt.Sprintf("%s-collect-%d", prefix, idx), "+曲库", "收藏 "+title+" 到曲库", func() {
						cp := item
						s.dispatch(domain.Action{Kind: domain.ActionCollectTrack, Track: &cp})
					})
				} else {
					mygoui.Text("已入库").Style(style.NoShrink(true), style.FontSize(11), style.TextColor(toColor(pal.accent)), style.NoWrap(true))
				}
				s.renderGhostButton(tok, pal, mp, fmt.Sprintf("%s-next-%d", prefix, idx), "下一首", "下一首试听 "+title, func() {
					cp := item
					s.dispatch(domain.Action{Kind: domain.ActionPlayNext, Track: &cp})
				})
				s.renderGhostButton(tok, pal, mp, fmt.Sprintf("%s-enq-%d", prefix, idx), "+队列", "加入试听队列 "+title, func() {
					cp := item
					s.dispatch(domain.Action{Kind: domain.ActionEnqueueTrack, Track: &cp})
				})
				if idx+1 < len(tracks) {
					mygoui.Box().Style(style.Position(style.Absolute), style.Right(14), style.Bottom(0), style.Left(16), style.Height(1), style.Background(toColor(pal.divider))).IgnoreInput(true)
				}
			})
		}
		spacer("skipped-after", len(tracks)-end)
	})
}

// renderCatalogMetaLink renders an inline artist/album link inside a catalog
// track row. Online tracks open the source collection; local tracks jump to an
// exact library filter, matching the song inspector links.
func (s *Shell) renderCatalogMetaLink(tok theme.Tokens, pal uiPalette, key, text, label string, fontSize float32, color theme.Color, onClick func()) {
	link := mygoui.Box().Key(key).
		Style(style.Padding(0, 2, 0, 2), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleLink).
		Label(label).
		Focusable()

	link.Group().Style(controlFeedback(pal))
	link.OnClick(onClick)
	link.Children(func() {
		mygoui.Text(text).Style(style.FontSize(fontSize), style.TextColor(toColor(color)), style.SingleLine(true))
	})
}

// renderTrackArtistLine shows the artist subline of a catalog track row. Each
// online artist with a source id becomes a link to its artist collection;
// local rows link to the exact library filter.
func (s *Shell) renderTrackArtistLine(tok theme.Tokens, pal uiPalette, item domain.Track, fallback, prefix string, idx int) {
	mygoui.Row().Key(fmt.Sprintf("%s-meta-artists-%d", prefix, idx)).Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center)).Children(func() {
		s.renderTrackArtistInline(tok, pal, item, fallback, fmt.Sprintf("%s-meta-artist-%d", prefix, idx))
	})
}

// renderTrackArtistInline writes the artist label(s) into the current row and
// links them to the source artist collection (online) or the exact library
// filter (local). keyBase is the key of the first artist; further artists
// append their index.
func (s *Shell) renderTrackArtistInline(tok theme.Tokens, pal uiPalette, item domain.Track, fallback, keyBase string) {
	if item.SourceID == "local" {
		if name := strings.TrimSpace(item.Artist); name != "" {
			s.renderCatalogMetaLink(tok, pal, keyBase, name, "筛选艺人 "+name, tok.Metrics.FontXS, pal.textMuted, func() {
				s.dispatch(domain.Action{Kind: domain.ActionFocusLibrary, CatalogKind: domain.CatalogArtist, StringValue: name})
			})
			return
		}
		if fallback != "" {
			mygoui.Text(fallback).Style(style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
		}
		return
	}
	refs := item.ArtistRefs()
	if len(refs) == 0 {
		if fallback != "" {
			mygoui.Text(fallback).Style(style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
		}
		return
	}
	for ri, ref := range refs {
		name := strings.TrimSpace(ref.Name)
		if name == "" {
			name = fallback
		}
		if name == "" {
			continue
		}
		if ri > 0 {
			mygoui.Text("、").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
		}
		refID := strings.TrimSpace(ref.ID)
		if refID == "" {
			mygoui.Text(name).Style(style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			continue
		}
		artistName := name
		s.renderCatalogMetaLink(tok, pal, fmt.Sprintf("%s-%d", keyBase, ri), artistName, "打开艺人 "+artistName, tok.Metrics.FontXS, pal.textMuted, func() {
			cp := domain.CatalogCollection{
				SourceID: item.SourceID,
				ID:       refID,
				Kind:     domain.CatalogArtist,
				Title:    artistName,
				CoverURL: item.CoverRef,
			}
			s.openCollection(cp)
		})
	}
}

// renderTrackAlbumInline renders the album label, linked to the source album
// collection (or the exact local library filter). Sources without an album id
// keep a plain label.
func (s *Shell) renderTrackAlbumInline(tok theme.Tokens, pal uiPalette, item domain.Track, key string, fontSize float32, color theme.Color) {
	album := strings.TrimSpace(item.Album)
	if album == "" {
		return
	}
	if item.SourceID == "local" {
		s.renderCatalogMetaLink(tok, pal, key, album, "筛选专辑 "+album, fontSize, color, func() {
			s.dispatch(domain.Action{Kind: domain.ActionFocusLibrary, CatalogKind: domain.CatalogAlbum, StringValue: album})
		})
		return
	}
	if id := item.AlbumID(); id != "" {
		subtitle := item.AlbumArtistName()
		if subtitle == "" {
			subtitle = item.Artist
		}
		s.renderCatalogMetaLink(tok, pal, key, album, "打开专辑 "+album, fontSize, color, func() {
			cp := domain.CatalogCollection{
				SourceID: item.SourceID,
				ID:       id,
				Kind:     domain.CatalogAlbum,
				Title:    album,
				Subtitle: subtitle,
				CoverURL: item.CoverRef,
			}
			s.openCollection(cp)
		})
		return
	}
	mygoui.Text(album).Style(style.SingleLine(true), style.FontSize(fontSize), style.TextColor(toColor(color)))
}

// renderTrackAlbumCell shows the album column of a track row, linked to the
// source album collection (or the exact local library filter). grow sets the
// column's share of the row width, matching the surrounding header.
func (s *Shell) renderTrackAlbumCell(tok theme.Tokens, pal uiPalette, item domain.Track, prefix string, idx int, grow float32) {
	if strings.TrimSpace(item.Album) == "" {
		return
	}
	mygoui.Box().Style(style.Grow(grow), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
		s.renderTrackAlbumInline(tok, pal, item, fmt.Sprintf("%s-meta-album-%d", prefix, idx), tok.Metrics.FontSM, pal.textSecondary)
	})
}

// renderTrackMetaLine shows a compact "artist · album" subtitle for narrow
// rows that have no dedicated album column, such as playback queues. The
// caller is expected to clip the enclosing column.
func (s *Shell) renderTrackMetaLine(tok theme.Tokens, pal uiPalette, item domain.Track, fallback, prefix string, idx int) {
	mygoui.Row().Key(fmt.Sprintf("%s-meta-%d", prefix, idx)).Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center)).Children(func() {
		s.renderTrackArtistInline(tok, pal, item, fallback, fmt.Sprintf("%s-meta-artist-%d", prefix, idx))
		if strings.TrimSpace(item.Album) == "" {
			return
		}

		mygoui.Text(" · ").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
		s.renderTrackAlbumInline(tok, pal, item, fmt.Sprintf("%s-meta-album-%d", prefix, idx), tok.Metrics.FontXS, pal.textMuted)
	})
}

func (s *Shell) newSurfaceCard(tok theme.Tokens, pal uiPalette, mp motionProfile) mygoui.Element {
	card := mygoui.Column().
		Style(style.Width(style.Fill), style.Padding(20, 22, 20, 22), style.Gap(12), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusLG)).
		Style(mp.surfaceColors.attr())
	if pal.hasWallpaper {
		card.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 20, Color: toColor(pal.cardShadow)}))
	}
	return card
}

func (s *Shell) renderInlineError(tok theme.Tokens, pal uiPalette, key, msg string) {
	mygoui.Row().Key(key).
		Style(style.Width(style.Fill), style.Padding(10, 14, 10, 14), style.Radius(tok.Metrics.RadiusSM), style.Background(toColor(tok.Colors.NoticeBg)), style.BorderWidth(1), style.BorderColor(toColor(tok.Colors.Danger.WithAlpha(0.45)))).
		Children(func() {
			mygoui.Text(msg).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textPrimary)), style.LineHeight(1.5))
		})
}

func filterPluginsByCap(all []domain.PluginInfo, cap domain.PluginCapability) []domain.PluginInfo {
	var out []domain.PluginInfo
	for _, p := range all {
		if p.Loaded && p.Manifest.HasCapability(cap) {
			out = append(out, p)
		}
	}
	return out
}
