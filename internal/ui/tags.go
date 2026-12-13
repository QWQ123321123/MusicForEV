package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

type tagNamespaceGroup struct {
	label string
	items []domain.TagWithCount
}

func groupTagsByNamespace(tags []domain.TagWithCount) []tagNamespaceGroup {
	buckets := map[string][]domain.TagWithCount{}
	var order []string
	for _, t := range tags {
		key := t.Namespace
		if key == "" {
			key = "未分组"
		}
		if _, ok := buckets[key]; !ok {
			order = append(order, key)
		}
		buckets[key] = append(buckets[key], t)
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i] == "未分组" {
			return false
		}
		if order[j] == "未分组" {
			return true
		}
		return strings.ToLower(order[i]) < strings.ToLower(order[j])
	})
	out := make([]tagNamespaceGroup, 0, len(order))
	for _, k := range order {
		out = append(out, tagNamespaceGroup{label: k, items: buckets[k]})
	}
	return out
}

func (s *Shell) renderTagsPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	st := snap.Tags
	submitCreate := func() {
		name := strings.TrimSpace(s.tagNewName)
		if name == "" {
			return
		}
		s.dispatch(domain.Action{Kind: domain.ActionCreateTag, StringValue: name})
		s.tagNewName = ""
	}

	hasFilter := len(st.Filter.AllTagIDs) > 0 || len(st.Filter.AnyTagIDs) > 0 || len(st.Filter.ExcludeTagIDs) > 0
	canCreate := strings.TrimSpace(s.tagNewName) != ""
	createTag := submitCreate
	if !canCreate {
		// An enabled primary button that silently does nothing on empty input reads
		// as a broken control; disable it until there is a name to submit.
		createTag = nil
	}

	mygoui.Column(c.Key("tags-root")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		createCard := s.newSurfaceCard(c.Key("tags-create-card"), tok, pal, mp)
		createCard.Children(func() {
			mygoui.Row(c.Key("tags-create-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
				mygoui.TextInput(c.Key("tag-new-input"), &s.tagNewName).
					Grow(1).
					MinWidth(0).
					Placeholder("输入新标签，支持命名空间（如 mood/night、lang/jp、scene/focus）").
					Label("新标签名称").
					OnSubmit(createTag)
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-create-tag", "新建标签", true, createTag)
			})
			mygoui.Text(c, "点击下方标签可在“未启用 → 且 (必须包含) → 或 (任一命中) → 非 (排除)”之间循环组合筛选。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted))
		})

		if len(st.All) == 0 {
			s.renderEmptyStateCard(c, tok, pal, mp, sectionMeta[domain.NavTags])
			return
		}

		groups := groupTagsByNamespace(st.All)
		catalog := s.newSurfaceCard(c.Key("tags-catalog-card"), tok, pal, mp)
		catalog.Children(func() {
			for _, g := range groups {
				grp := g
				mygoui.Column(c.Key("tag-ns-" + grp.label)).FillWidth().Gap(8).Children(func() {
					mygoui.Text(c, grp.label).
						FontSize(tok.Metrics.FontXS).
						FontWeight(600).
						TextColor(toColor(pal.textMuted))
					mygoui.Row(c.Key("tag-ns-row-" + grp.label)).FillWidth().Wrap().Gap(8).Children(func() {
						for _, item := range grp.items {
							tg := item
							mode := st.Filter.ModeFor(tg.Tag.ID)
							prefix := ""
							bg := pal.controlBg
							border := pal.controlBorder
							fg := pal.textSecondary
							switch mode {
							case domain.TagFilterAll:
								prefix = "且 · "
								bg = pal.accentSoft
								border = pal.accentBorder
								fg = pal.textPrimary
							case domain.TagFilterAny:
								prefix = "或 · "
								bg = tok.Colors.NoticeBg
								border = tok.Colors.NoticeBorder
								fg = pal.textPrimary
							case domain.TagFilterExclude:
								prefix = "非 · "
								bg = tok.Colors.NoticeBg
								border = tok.Colors.Danger
								fg = tok.Colors.Danger
							}
							pill := mygoui.Row(c.Key(fmt.Sprintf("tag-pill-%d", tg.Tag.ID))).
								Padding(5, 8, 5, 11).
								Gap(6).
								AlignItems(mygoui.Center).
								Radius(tok.Metrics.RadiusPill).
								Background(toColor(bg)).
								Border(1, toColor(border)).
								Transition(mp.hoverColors)
							pill.Children(func() {
								trigger := mygoui.Row(c.Key(fmt.Sprintf("tag-filter-%d", tg.Tag.ID))).
									Gap(5).
									AlignItems(mygoui.Center).
									Cursor(mygoui.CursorPointer).
									Role(mygoui.RoleButton).
									Label("筛选标签 " + tg.Tag.Name).
									Focusable()
								trigger.OnClick(func() {
									s.dispatch(domain.Action{Kind: domain.ActionCycleTagFilter, Int64Value: tg.Tag.ID})
								})
								trigger.Children(func() {
									mygoui.Textf(c, "%s%s", prefix, tg.ShortName).
										FontSize(tok.Metrics.FontSM).
										TextColor(toColor(fg)).
										NoWrap()
									mygoui.Textf(c, "%d", tg.TrackCount).
										FontSize(11).
										TextColor(toColor(pal.textMuted)).
										NoWrap()
								})
								rmKey := fmt.Sprintf("tag-del-%d", tg.Tag.ID)
								armed := s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil)
								rmLabel := "×"
								rmAria := "删除标签 " + tg.Tag.Name
								if armed {
									rmLabel = "确认?"
									rmAria = "再次点击确认删除标签 " + tg.Tag.Name
								}
								rm := mygoui.Box(c.Key(rmKey)).
									Padding(1, 5, 1, 5).
									Radius(tok.Metrics.RadiusPill).
									Cursor(mygoui.CursorPointer).
									Role(mygoui.RoleButton).
									Label(rmAria).
									Focusable()
								rmCol := pal.textMuted
								if armed || rm.Hovered() {
									rm.Background(toColor(pal.controlHoverBg))
									rmCol = tok.Colors.Danger
								}
								rm.OnClick(func() {
									if s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil) {
										s.confirmActionKey = ""
										s.confirmActionUntil = time.Time{}
										s.dispatch(domain.Action{Kind: domain.ActionDeleteTag, Int64Value: tg.Tag.ID})
										return
									}
									s.confirmActionKey = rmKey
									s.confirmActionUntil = time.Now().Add(confirmActionWindow)
								})
								rm.Children(func() {
									mygoui.Text(c, rmLabel).FontSize(12).TextColor(toColor(rmCol))
								})
							})
						}
					})
				})
			}

			if hasFilter {
				mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
				mygoui.Row(c.Key("tag-active-bar")).FillWidth().Gap(10).AlignItems(mygoui.Center).Children(func() {
					mygoui.Textf(c, "当前筛选：且 %d · 或 %d · 非 %d",
						len(st.Filter.AllTagIDs), len(st.Filter.AnyTagIDs), len(st.Filter.ExcludeTagIDs)).
						FontSize(tok.Metrics.FontXS).
						TextColor(toColor(pal.accent))
					mygoui.Spacer(c)
					s.renderGhostButton(c, tok, pal, mp, "btn-tag-clear-filter", "清除筛选", "清除全部标签筛选", func() {
						s.dispatch(domain.Action{Kind: domain.ActionClearTagFilter})
					})
				})
			}
		})

		// Result header + batch tagging strip for currently matched tracks.
		mygoui.Row(c.Key("tags-result-head")).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
			mygoui.Textf(c, "匹配曲目（%d 首）", len(st.Tracks)).
				FontSize(tok.Metrics.FontSM).
				FontWeight(600).
				TextColor(toColor(pal.textPrimary))
			mygoui.Spacer(c)
			if len(st.Tracks) > 0 {
				tracks := st.Tracks
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-tags-play-all", "播放全部", true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: 0, SecondaryText: "tags"})
				})
			}
		})

		if len(st.Tracks) > 0 {
			s.renderBatchTagStrip(c, tok, pal, mp, "tags-batch", st.All, st.Tracks)
			s.renderCollectionTrackRows(c, tok, pal, mp, snap, "tag-tr", st.Tracks, "tags", 150)
		} else {
			empty := s.newSurfaceCard(c.Key("tags-result-empty"), tok, pal, mp)
			empty.Children(func() {
				mygoui.Text(c, "当前标签组合下暂无匹配曲目。").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
			})
		}
	})
}

func (s *Shell) renderBatchTagStrip(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key string, allTags []domain.TagWithCount, targetTracks []domain.Track) {
	if len(allTags) == 0 || len(targetTracks) == 0 {
		return
	}
	mygoui.Row(c.Key(key)).
		Shrink(0).
		FillWidth().
		Padding(10, 14, 10, 14).
		Gap(6).
		AlignItems(mygoui.Center).
		Wrap().
		Background(toColor(pal.cardBg)).
		Border(1, toColor(pal.border)).
		Radius(tok.Metrics.RadiusSM).
		Children(func() {
			mygoui.Textf(c, "批量作用于当前 %d 首：", len(targetTracks)).
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted))
			for _, item := range allTags {
				tg := item
				tracks := targetTracks
				s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("%s-add-%d", key, tg.Tag.ID), "+#"+tg.ShortName, "批量添加标签 "+tg.Tag.Name, func() {
					s.dispatch(domain.Action{Kind: domain.ActionBatchApplyTag, Int64Value: tg.Tag.ID, Tracks: tracks, BoolValue: true})
				})
				s.renderConfirmDangerButton(c, tok, pal, mp, fmt.Sprintf("%s-rm-%d", key, tg.Tag.ID), "-#"+tg.ShortName, "确认移除？", "批量移除标签 "+tg.Tag.Name, func() {
					s.dispatch(domain.Action{Kind: domain.ActionBatchApplyTag, Int64Value: tg.Tag.ID, Tracks: tracks, BoolValue: false})
				})
			}
		})
}

func (s *Shell) renderCollectionTrackRows(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, prefix string, tracks []domain.Track, playCtx string, maxShown int) {
	limit := len(tracks)
	if maxShown > 0 && limit > maxShown {
		limit = maxShown
	}
	var activeKey domain.TrackKey
	if snap.Playback.Current != nil {
		activeKey = snap.Playback.Current.Key
	}
	card := mygoui.Column(c.Key(prefix+"-card")).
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
		for i := 0; i < limit; i++ {
			idx := i
			tr := tracks[idx]
			title := trackDisplayTitle(tr)
			artist := fallbackText(tr.Artist, "未知艺人")
			um := snap.TrackMeta[tr.Key]
			isCurrent := activeKey != "" && tr.Key == activeKey
			row := mygoui.Row(c.Key(fmt.Sprintf("%s-row-%s-%d", prefix, tr.Key, idx))).
				FillWidth().
				Height(50).
				Padding(0, 14, 0, 16).
				Gap(10).
				AlignItems(mygoui.Center)
			if row.InViewMargin(tok.Metrics.SpaceXL) {
				s.collectionArt.add(tr)
			}
			hovered := row.Hovered()
			if hovered {
				s.noteTrackHover(tr)
			}
			if isCurrent {
				row.Background(toColor(pal.accentSoft))
			} else if hovered {
				row.Background(toColor(pal.surfaceHover))
			}
			row.Children(func() {
				playBtn := mygoui.Row(c.Key(fmt.Sprintf("%s-play-%d", prefix, idx))).
					Grow(1).Shrink(1).MinWidth(0).FillHeight().ClipX().Gap(12).AlignItems(mygoui.Center).
					Cursor(mygoui.CursorPointer).Role(mygoui.RoleButton).Label("播放 " + title).Focusable()
				playBtn.OnClick(func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: idx, SecondaryText: playCtx})
				})
				playBtn.Children(func() {
					s.renderCoverThumb(c, fmt.Sprintf("%s-cover-%d", prefix, idx), tok, pal, tr.CoverRef, 34)
					mygoui.Column(c).Grow(2).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
						mygoui.Text(c, title).FillWidth().SingleLine().FontSize(tok.Metrics.FontBody).FontWeight(450).TextColor(toColor(pal.textPrimary))
						s.renderTrackArtistLine(c, tok, pal, tr, artist, prefix, idx)
					})
					if strings.TrimSpace(tr.Album) != "" {
						s.renderTrackAlbumCell(c, tok, pal, tr, prefix, idx, 1)
					} else {
						mygoui.Box(c).Grow(1).Shrink(1).MinWidth(0).ClipX().Children(func() {
							mygoui.Text(c, "—").FillWidth().SingleLine().FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary))
						})
					}
				})
				mygoui.Text(c, formatDurationMS(tr.DurationMS)).Shrink(0).Width(46).TextAlign(mygoui.End).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				heart := "♡"
				if um.Liked {
					heart = "♥"
				}
				s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("%s-like-%d", prefix, idx), heart, "切换红心 "+title, func() {
					cp := tr
					s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &cp, BoolValue: !um.Liked})
				})
				s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("%s-enq-%d", prefix, idx), "+队列", "加入队列 "+title, func() {
					cp := tr
					s.dispatch(domain.Action{Kind: domain.ActionEnqueueTrack, Track: &cp})
				})
				if idx+1 < limit {
					mygoui.Box(c).Absolute().Right(14).Bottom(0).Left(16).Height(1).IgnoreInput(true).Background(toColor(pal.divider))
				}
			})
		}
		if len(tracks) > limit {
			mygoui.Box(c).FillWidth().Padding(10, 16, 10, 16).Children(func() {
				mygoui.Textf(c, "仅展示前 %d 首（点击“播放全部”可载入全部 %d 首）。", limit, len(tracks)).
					FontSize(tok.Metrics.FontXS).
					TextColor(toColor(pal.textMuted))
			})
		}
	})
}
