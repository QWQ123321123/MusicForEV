package ui

import (
	"fmt"
	"strings"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

func (s *Shell) renderDiscoverPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	browsePlugins := filterPluginsByCap(snap.Plugins, domain.CapBrowse)
	if len(browsePlugins) == 0 {
		card := s.newSurfaceCard(c.Key("discover-empty-card"), tok, pal, mp)
		card.Children(func() {
			mygoui.Text(c, "DISCOVER").
				FontSize(tok.Metrics.FontXS).
				FontWeight(600).
				TextColor(toColor(pal.accent))
			mygoui.Text(c, "尚未启用具备“发现（browse）”能力的在线音源插件。可在“插件市场”内置示例源安装 Subsonic / Navidrome 或 Mock Catalog，也可导入其他兼容 MusicForEV v1 协议的插件。").
				FontSize(tok.Metrics.FontBody).
				TextColor(toColor(pal.textSecondary)).
				LineHeight(1.7)
			mygoui.Row(c.Key("discover-empty-actions")).Padding(6, 0, 0, 0).Children(func() {
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-goto-plugins", "前往插件市场", true, func() {
					// Land on the market tab the copy above points at, not the
					// default "已安装" tab.
					s.dispatch(domain.Action{Kind: domain.ActionSetPluginsTab, PluginsTab: domain.PluginsTabMarket})
					s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlugins})
				})
			})
		})
		return
	}

	disc := snap.Discover
	mygoui.Column(c.Key("discover-root")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		mygoui.Row(c.Key("discover-sources")).FillWidth().Wrap().Gap(8).AlignItems(mygoui.Center).Children(func() {
			for _, p := range browsePlugins {
				pid := p.Manifest.ID
				s.renderChoiceChip(c, tok, pal, mp, "disc-src", "disc-src-"+pid, p.Manifest.Name, disc.SourceID == pid, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSelectDiscoverSource, PluginID: pid})
				})
			}
			mygoui.Spacer(c)
			if disc.Busy {
				mygoui.Text(c.Key("discover-busy"), "正在加载…").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.accent))
			} else if disc.SourceID != "" {
				s.renderGhostButton(c, tok, pal, mp, "btn-discover-refresh", "刷新", "刷新发现内容", func() {
					s.dispatch(domain.Action{Kind: domain.ActionSelectDiscoverSource, PluginID: disc.SourceID})
				})
			}
		})

		if disc.Error != "" {
			mygoui.Column(c.Key("discover-error-wrap")).FillWidth().Gap(8).Children(func() {
				s.renderInlineError(c, tok, pal, "discover-error", disc.Error)
				mygoui.Row(c.Key("discover-error-actions")).Gap(8).Children(func() {
					if disc.SourceID != "" {
						s.renderChoiceChip(c, tok, pal, mp, "", "btn-discover-retry", "重试加载", true, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSelectDiscoverSource, PluginID: disc.SourceID})
						})
					}
					s.renderGhostButton(c, tok, pal, mp, "btn-discover-goto-plugins", "前往插件配置", "前往插件管理检查配置与主机授权", func() {
						if disc.SourceID != "" {
							s.dispatch(domain.Action{Kind: domain.ActionSelectPlugin, PluginID: disc.SourceID})
						}
						s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlugins})
					})
				})
			})
		}

		if disc.Collection != nil {
			s.renderCollectionDetail(c, tok, pal, mp, snap, *disc.Collection)
			return
		}

		if len(disc.Page.Sections) > 0 {
			mygoui.Row(c.Key("discover-sections")).FillWidth().Wrap().Gap(6).Children(func() {
				for _, sec := range disc.Page.Sections {
					secID := sec.ID
					s.renderChoiceChip(c, tok, pal, mp, "disc-sec", "disc-sec-"+secID, sec.Title, disc.Section == secID, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSelectDiscoverTab, PluginID: disc.SourceID, StringValue: secID})
					})
				}
			})
		}

		if len(disc.Page.Collections) > 0 {
			mygoui.Column(c.Key("discover-collections-wrap")).FillWidth().Gap(10).Children(func() {
				mygoui.Text(c, "合集与专辑").FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
				s.renderCollectionGrid(c, tok, pal, mp, "disc-col", disc.Page.Collections)
			})
		}

		if len(disc.Page.Tracks) > 0 {
			heading := disc.Page.Title
			if heading == "" {
				heading = "推荐曲目"
			}
			mygoui.Column(c.Key("discover-tracks-wrap")).FillWidth().Gap(10).Children(func() {
				mygoui.Row(c.Key("discover-tracks-head")).FillWidth().AlignItems(mygoui.Center).Children(func() {
					mygoui.Text(c, heading).FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
					mygoui.Spacer(c)
					mygoui.Text(c, "试听不自动写入个人曲库").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				})
				s.renderCatalogTrackList(c, tok, pal, mp, snap, "disc-tr", disc.Page.Tracks, false)
			})
		} else if !disc.Busy && len(disc.Page.Collections) == 0 && disc.Error == "" {
			mygoui.Text(c.Key("discover-none"), "该分区暂无可展示曲目。").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
		}

		if disc.Page.HasMore && disc.Page.NextCursor != "" && !disc.Busy {
			mygoui.Row(c.Key("discover-more-row")).Justify(mygoui.Center).FillWidth().Children(func() {
				s.renderGhostButton(c, tok, pal, mp, "btn-disc-more", "加载更多", "加载更多发现内容", func() {
					s.dispatch(domain.Action{Kind: domain.ActionLoadMoreDiscover})
				})
			})
		}
	})
}

func (s *Shell) renderCollectionDetail(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, page domain.CollectionPage) {
	col := page.Collection
	tracks := page.Tracks
	mygoui.Column(c.Key("collection-detail")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		mygoui.Row(c.Key("col-detail-bar")).FillWidth().Gap(10).AlignItems(mygoui.Center).Children(func() {
			s.renderGhostButton(c, tok, pal, mp, "btn-col-back", "← 返回发现", "返回发现页", func() {
				s.dispatch(domain.Action{Kind: domain.ActionCloseCollection})
			})
			if len(tracks) > 0 {
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-col-play-all", "播放全部", true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: 0})
				})
			}
		})
		card := s.newSurfaceCard(c.Key("col-detail-head"), tok, pal, mp)
		card.Children(func() {
			colCover := s.coverImage(col.CoverURL)
			mygoui.Row(c.Key("col-detail-head-row")).FillWidth().Gap(18).AlignItems(mygoui.Center).Children(func() {
				art := mygoui.Box(c.Key("col-detail-cover")).
					Width(112).
					Height(112).
					Shrink(0).
					Radius(tok.Metrics.RadiusMD).
					Clip().
					Background(toColor(pal.artworkBg)).
					Border(1, toColor(pal.border)).
					Center()
				art.Children(func() {
					if colCover != nil {
						mygoui.Image(c, colCover).Fill().Fit(mygoui.Cover)
					} else {
						mygoui.Icon(c, collectionPlaceholderIcon(col.Kind)).Width(34).Height(34).TextColor(toColor(pal.textMuted.WithAlpha(0.65)))
					}
				})
				mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
					mygoui.Text(c, strings.ToUpper(string(col.Kind))+" · "+col.SourceID).
						FontSize(tok.Metrics.FontXS).
						FontWeight(600).
						TextColor(toColor(pal.accent))
					mygoui.Text(c, col.Title).
						FontSize(22).
						FontWeight(600).
						TextColor(toColor(pal.textPrimary))
					if col.Subtitle != "" {
						mygoui.Text(c, col.Subtitle).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary))
					}
					if col.Description != "" {
						mygoui.Text(c, col.Description).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted)).LineHeight(1.6)
					}
				})
			})
		})
		if len(tracks) > 0 {
			s.renderCatalogTrackList(c, tok, pal, mp, snap, "col-tr", tracks, false)
		} else {
			mygoui.Text(c, "该合集暂无曲目。").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
		}
	})
}

func (s *Shell) renderSearchPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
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

	mygoui.Column(c.Key("search-root")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		mygoui.Row(c.Key("search-bar-row")).FillWidth().Gap(10).AlignItems(mygoui.Center).Children(func() {
			mygoui.SearchField(c.Key("search-input"), &s.searchQuery).
				Grow(1).
				MinWidth(0).
				Placeholder("搜索歌曲、艺人或专辑（本地 FTS5 与已启用在线插件）").
				Label("搜索关键词").
				OnSubmit(submitSearch)
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-run-search", "搜索", true, submitSearch)
		})

		mygoui.Row(c.Key("search-filters")).FillWidth().Wrap().Gap(8).AlignItems(mygoui.Center).Children(func() {
			s.renderChoiceChip(c, tok, pal, mp, "sr-src", "sr-src-all", "全部来源", sr.SourceID == "", func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetSearchSource, PluginID: ""})
			})
			s.renderChoiceChip(c, tok, pal, mp, "sr-src", "sr-src-local", "本地曲库", sr.SourceID == "local", func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetSearchSource, PluginID: "local"})
			})
			for _, p := range searchPlugins {
				pid := p.Manifest.ID
				s.renderChoiceChip(c, tok, pal, mp, "sr-src", "sr-src-"+pid, p.Manifest.Name, sr.SourceID == pid, func() {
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
		mygoui.Row(c.Key("search-kinds")).FillWidth().Gap(6).AlignItems(mygoui.Center).Children(func() {
			for _, ks := range kindSpecs {
				k := ks.kind
				s.renderChoiceChip(c, tok, pal, mp, "sr-kind", "sr-kind-"+string(k), ks.label, sr.Kind == k, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetSearchKind, CatalogKind: k})
				})
			}
			mygoui.Spacer(c)
			if sr.Busy {
				mygoui.Text(c.Key("search-busy"), "搜索中…").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.accent))
			}
		})

		if sr.Error != "" {
			s.renderInlineError(c, tok, pal, "search-error", sr.Error)
		}

		if strings.TrimSpace(sr.Query) == "" {
			s.renderEmptyStateCard(c, tok, pal, mp, sectionMeta[domain.NavSearch])
			return
		}

		if len(sr.Collections) > 0 {
			mygoui.Column(c.Key("search-col-wrap")).FillWidth().Gap(10).Children(func() {
				mygoui.Text(c, "匹配合集").FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
				s.renderCollectionGrid(c, tok, pal, mp, "sr-col", sr.Collections)
			})
		}

		if len(sr.Tracks) > 0 {
			mygoui.Column(c.Key("search-tr-wrap")).FillWidth().Gap(10).Children(func() {
				mygoui.Row(c).FillWidth().AlignItems(mygoui.Center).Children(func() {
					mygoui.Textf(c, "找到 %d 首曲目", len(sr.Tracks)).FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
					mygoui.Spacer(c)
					mygoui.Text(c, "在线试听不会污染个人曲库").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				})
				s.renderCatalogTrackList(c, tok, pal, mp, snap, "sr-tr", sr.Tracks, true)
			})
		} else if !sr.Busy && len(sr.Collections) == 0 {
			mygoui.Textf(c.Key("search-empty-hit"), "未找到与“%s”匹配的结果。", sr.Query).
				FontSize(tok.Metrics.FontSM).
				TextColor(toColor(pal.textMuted))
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

func (s *Shell) renderCollectionGrid(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, prefix string, cols []domain.CatalogCollection) {
	mygoui.Row(c.Key(prefix + "-grid")).FillWidth().Wrap().Gap(16).Children(func() {
		for i, col := range cols {
			item := col
			coverImg := s.coverImage(item.CoverURL)
			card := mygoui.Column(c.Key(fmt.Sprintf("%s-%d-%s", prefix, i, item.ID))).
				Width(182).
				Padding(10, 10, 12, 10).
				Gap(8).
				Radius(tok.Metrics.RadiusMD).
				ClipX().
				AlignItems(mygoui.Stretch).
				Background(toColor(pal.cardBg)).
				Border(1, toColor(pal.border)).
				Cursor(mygoui.CursorPointer).
				Role(mygoui.RoleButton).
				Label("打开合集 " + item.Title).
				Focusable()
			hovered := card.Hovered()
			pressed := card.Pressed()
			if pressed {
				card.Background(toColor(pal.surfaceActive))
			} else if hovered {
				card.Background(toColor(pal.controlHoverBg)).Border(1, toColor(pal.accentBorder))
			}
			card.Transition(mp.hoverColors)
			applyButtonPose(card, mp, hovered, pressed, mygoui.Pose{Y: -2, Scale: 1.015}, mygoui.Pose{Scale: 0.97})
			card.OnClick(func() {
				cp := item
				s.dispatch(domain.Action{Kind: domain.ActionOpenCollection, Collection: &cp})
			})
			card.Children(func() {
				art := mygoui.Box(c.Key(fmt.Sprintf("%s-art-%d", prefix, i))).
					Width(160).
					Height(160).
					Radius(tok.Metrics.RadiusSM).
					Clip().
					Background(toColor(pal.artworkBg)).
					Border(1, toColor(pal.border)).
					Center()
				art.Children(func() {
					if coverImg != nil {
						mygoui.Image(c, coverImg).Fill().Fit(mygoui.Cover)
					} else {
						mygoui.Icon(c, collectionPlaceholderIcon(item.Kind)).Width(36).Height(36).TextColor(toColor(pal.textMuted.WithAlpha(0.55)))
					}
				})
				mygoui.Column(c).FillWidth().ClipX().AlignItems(mygoui.Stretch).Gap(3).Padding(0, 2, 0, 2).Children(func() {
					mygoui.Text(c, item.Title).
						FillWidth().
						SingleLine().
						FontSize(tok.Metrics.FontSM).
						FontWeight(600).
						TextColor(toColor(pal.textPrimary))
					sub := item.Subtitle
					if sub == "" {
						sub = strings.ToUpper(string(item.Kind))
					}
					mygoui.Text(c, sub).
						FillWidth().
						SingleLine().
						FontSize(tok.Metrics.FontXS).
						TextColor(toColor(pal.textMuted))
				})
			})
		}
	})
}

func (s *Shell) renderCatalogTrackList(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, prefix string, tracks []domain.Track, showSource bool) {
	var activeKey domain.TrackKey
	if snap.Playback.Current != nil {
		activeKey = snap.Playback.Current.Key
	}
	card := mygoui.Column(c.Key(prefix + "-card")).
		FillWidth().
		Background(toColor(pal.cardBg)).
		Border(1, toColor(pal.border)).
		Radius(tok.Metrics.RadiusLG).
		Clip().
		Transition(mp.surfaceColors)
	if pal.hasWallpaper {
		card.Shadow(0, 4, 20, 0, toColor(pal.cardShadow))
	}
	card.Children(func() {
		for i, tr := range tracks {
			idx := i
			item := tr
			title := trackDisplayTitle(item)
			artist := item.Artist
			if artist == "" {
				artist = "未知艺人"
			}
			isCurrent := activeKey != "" && item.Key == activeKey
			row := mygoui.Row(c.Key(fmt.Sprintf("%s-row-%s-%d", prefix, item.Key, idx))).
				FillWidth().
				Height(52).
				Padding(0, 14, 0, 16).
				Gap(10).
				AlignItems(mygoui.Center)
			hovered := row.Hovered()
			pressed := row.Pressed()
			bg := theme.Color{}
			switch {
			case pressed:
				bg = pal.surfaceActive
			case isCurrent:
				bg = pal.accentSoft
			case hovered:
				bg = pal.surfaceHover
			}
			row.Background(toColor(bg)).Transition(mp.hoverColors)
			row.Children(func() {
				if isCurrent {
					mygoui.Box(c).Absolute().Left(4).Top(14).Width(2.5).Height(24).Radius(tok.Metrics.RadiusPill).IgnoreInput(true).Background(toColor(pal.accent))
				}
				trigger := mygoui.Row(c.Key(fmt.Sprintf("%s-play-%d", prefix, idx))).
					Grow(1).
					Shrink(1).
					MinWidth(0).
					FillHeight().
					ClipX().
					Gap(12).
					AlignItems(mygoui.Center).
					Cursor(mygoui.CursorPointer).
					Role(mygoui.RoleButton).
					Label("试听 " + title).
					Focusable()
				trigger.OnClick(func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: idx})
				})
				trigger.Children(func() {
					trCover := s.coverImage(item.CoverRef)
					art := mygoui.Box(c.Key(fmt.Sprintf("%s-art-%d", prefix, idx))).
						Width(36).
						Height(36).
						Shrink(0).
						Radius(6).
						Clip().
						Background(toColor(pal.artworkBg)).
						Center()
					art.Children(func() {
						if trCover != nil {
							mygoui.Image(c, trCover).Fill().Fit(mygoui.Cover)
						} else {
							mygoui.Icon(c, iconMusic).Width(15).Height(15).TextColor(toColor(pal.textMuted.WithAlpha(0.6)))
						}
					})
					mygoui.Column(c).Grow(2).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
						tc := pal.textPrimary
						fw := 450
						if isCurrent {
							tc = pal.accent
							if tok.IsDark() && pal.hasWallpaper {
								tc = pal.textPrimary
							}
							fw = 600
						}
						mygoui.Text(c, title).FillWidth().SingleLine().FontSize(tok.Metrics.FontBody).FontWeight(fw).TextColor(toColor(tc))
						mygoui.Text(c, artist).FillWidth().SingleLine().FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
					})
					if item.Album != "" {
						mygoui.Box(c).Grow(1).Shrink(1).MinWidth(0).ClipX().Children(func() {
							mygoui.Text(c, item.Album).FillWidth().SingleLine().FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary))
						})
					}
					if showSource {
						srcLabel := item.SourceID
						if srcLabel == "local" {
							srcLabel = "本地"
						}
						mygoui.Box(c).Shrink(0).Padding(2, 7, 2, 7).Radius(4).Background(toColor(pal.controlBg)).Border(1, toColor(pal.controlBorder)).Children(func() {
							mygoui.Text(c, srcLabel).FontSize(11).TextColor(toColor(pal.textMuted)).NoWrap()
						})
					}
				})

				um := snap.TrackMeta[item.Key]
				heart := "♡"
				if um.Liked {
					heart = "♥"
				}
				mygoui.Text(c, formatDurationMS(item.DurationMS)).Shrink(0).Width(48).TextAlign(mygoui.End).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				likeLabel := "红心并收藏 " + title
				if um.Liked {
					likeLabel = "取消红心 " + title
				}
				s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("%s-like-%d", prefix, idx), heart, likeLabel, func() {
					cp := item
					s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &cp, BoolValue: !um.Liked})
				})
				if !um.InLibrary {
					s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("%s-collect-%d", prefix, idx), "+曲库", "收藏 "+title+" 到曲库", func() {
						cp := item
						s.dispatch(domain.Action{Kind: domain.ActionCollectTrack, Track: &cp})
					})
				} else {
					mygoui.Text(c, "已入库").Shrink(0).FontSize(11).TextColor(toColor(pal.accent)).NoWrap()
				}
				s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("%s-next-%d", prefix, idx), "下一首", "下一首试听 "+title, func() {
					cp := item
					s.dispatch(domain.Action{Kind: domain.ActionPlayNext, Track: &cp})
				})
				s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("%s-enq-%d", prefix, idx), "+队列", "加入试听队列 "+title, func() {
					cp := item
					s.dispatch(domain.Action{Kind: domain.ActionEnqueueTrack, Track: &cp})
				})
				if idx+1 < len(tracks) {
					mygoui.Box(c).Absolute().Right(14).Bottom(0).Left(16).Height(1).IgnoreInput(true).Background(toColor(pal.divider.WithAlpha(0.45)))
				}
			})
		}
	})
}

func (s *Shell) newSurfaceCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile) mygoui.Element {
	card := mygoui.Column(c).
		FillWidth().
		Padding(20, 22, 20, 22).
		Gap(12).
		Background(toColor(pal.cardBg)).
		Border(1, toColor(pal.border)).
		Radius(tok.Metrics.RadiusLG).
		Transition(mp.surfaceColors)
	if pal.hasWallpaper {
		card.Shadow(0, 4, 20, 0, toColor(pal.cardShadow))
	}
	return card
}

func (s *Shell) renderInlineError(c *mygoui.Context, tok theme.Tokens, pal uiPalette, key, msg string) {
	mygoui.Row(c.Key(key)).
		FillWidth().
		Padding(10, 14, 10, 14).
		Radius(tok.Metrics.RadiusSM).
		Background(toColor(tok.Colors.NoticeBg)).
		Border(1, toColor(tok.Colors.Danger.WithAlpha(0.45))).
		Children(func() {
			mygoui.Text(c, msg).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textPrimary)).LineHeight(1.5)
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
