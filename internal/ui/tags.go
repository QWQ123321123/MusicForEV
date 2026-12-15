package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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

func (s *Shell) renderTagsPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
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

	mygoui.Column().Key("tags-root").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		createCard := s.newSurfaceCard(tok, pal, mp)
		createCard.Children(func() {
			mygoui.Row().Key("tags-create-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				s.draftInput(&s.tagNewName, mygoui.TextInput).
					Placeholder("输入新标签，支持命名空间（如 mood/night、lang/jp、scene/focus）").
					OnSubmit(createTag).Key("tag-new-input").
					Style(style.Grow(1), style.MinWidth(0)).
					Label("新标签名称")

				s.renderChoiceChip(tok, pal, mp, "", "btn-create-tag", "新建标签", true, createTag)
			})

			mygoui.Text("点击下方标签可在“未启用 → 且 (必须包含) → 或 (任一命中) → 非 (排除)”之间循环组合筛选。").
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
		})

		if len(st.All) == 0 {
			s.renderEmptyStateCard(tok, pal, mp, sectionMeta[domain.NavTags])
			return
		}

		groups := groupTagsByNamespace(st.All)

		catalog := s.newSurfaceCard(tok, pal, mp)
		catalog.Children(func() {
			for _, g := range groups {
				grp := g
				mygoui.Column().Key("tag-ns-"+grp.label).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
					mygoui.Text(grp.label).
						Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.textMuted)))
					mygoui.Row().Key("tag-ns-row-"+grp.label).Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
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

							pill := mygoui.Row().Key(fmt.Sprintf("tag-pill-%d", tg.Tag.ID)).
								Style(style.Padding(5, 8, 5, 11), style.Gap(6), style.Align(style.Center), style.Radius(tok.Metrics.RadiusPill), style.Background(toColor(bg)), style.BorderWidth(1), style.BorderColor(toColor(border))).
								Style(mp.hoverColors.attr())
							pill.Children(func() {
								trigger := mygoui.Row().Key(fmt.Sprintf("tag-filter-%d", tg.Tag.ID)).
									Style(style.Gap(5), style.Align(style.Center), style.Cursor(style.CursorPointer)).
									Role(mygoui.RoleButton).
									Label("筛选标签 " + tg.Tag.Name).
									Focusable()
								trigger.OnClick(func() {
									s.dispatch(domain.Action{Kind: domain.ActionCycleTagFilter, Int64Value: tg.Tag.ID})
								})
								trigger.Children(func() {
									mygoui.Textf("%s%s", prefix, tg.ShortName).
										Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(fg)), style.NoWrap(true))

									mygoui.Textf("%d", tg.TrackCount).
										Style(style.FontSize(11), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
								})
								rmKey := fmt.Sprintf("tag-del-%d", tg.Tag.ID)
								armed := s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil)
								rmLabel := "×"
								rmAria := "删除标签 " + tg.Tag.Name
								if armed {
									rmLabel = "确认?"
									rmAria = "再次点击确认删除标签 " + tg.Tag.Name
								}

								rm := mygoui.Box().Key(rmKey).
									Style(style.Padding(1, 5, 1, 5), style.Radius(tok.Metrics.RadiusPill), style.Cursor(style.CursorPointer)).
									Role(mygoui.RoleButton).
									Label(rmAria).
									Focusable()
								rmCol := pal.textMuted

								rm.Group().Style(controlFeedback(pal))
								if armed {
									rm.Style(style.Background(toColor(pal.controlHoverBg)))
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
									mygoui.Text(rmLabel).Style(style.FontSize(12), style.TextColor(toColor(rmCol)))
								})
							})
						}
					})
				})
			}

			if hasFilter {
				mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))
				mygoui.Row().Key("tag-active-bar").Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
					mygoui.Textf("当前筛选：且 %d · 或 %d · 非 %d",
						len(st.Filter.AllTagIDs), len(st.Filter.AnyTagIDs), len(st.Filter.ExcludeTagIDs)).
						Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.accent)))
					mygoui.Spacer()
					s.renderGhostButton(tok, pal, mp, "btn-tag-clear-filter", "清除筛选", "清除全部标签筛选", func() {
						s.dispatch(domain.Action{Kind: domain.ActionClearTagFilter})
					})
				})
			}
		})

		// Result header + batch tagging strip for currently matched tracks.
		mygoui.Row().Key("tags-result-head").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			mygoui.Textf("匹配曲目（%d 首）", len(st.Tracks)).
				Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
			mygoui.Spacer()
			if len(st.Tracks) > 0 {
				tracks := st.Tracks
				s.renderChoiceChip(tok, pal, mp, "", "btn-tags-play-all", "播放全部", true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: 0, SecondaryText: "tags"})
				})
			}
		})

		if len(st.Tracks) > 0 {
			s.renderBatchTagStrip(tok, pal, mp, "tags-batch", st.All, st.Tracks)
			s.renderCollectionTrackRows(tok, pal, mp, snap, "tag-tr", st.Tracks, "tags", 150)
		} else {
			empty := s.newSurfaceCard(tok, pal, mp)
			empty.Children(func() {
				mygoui.Text("当前标签组合下暂无匹配曲目。").Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
			})
		}
	})
}

func (s *Shell) renderBatchTagStrip(tok theme.Tokens, pal uiPalette, mp motionProfile, key string, allTags []domain.TagWithCount, targetTracks []domain.Track) {
	if len(allTags) == 0 || len(targetTracks) == 0 {
		return
	}

	mygoui.Row().Key(key).
		Style(style.NoShrink(true), style.Width(style.Fill), style.Padding(10, 14, 10, 14), style.Gap(6), style.Align(style.Center), style.Wrap(true), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusSM)).
		Children(func() {
			mygoui.Textf("批量作用于当前 %d 首：", len(targetTracks)).
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			for _, item := range allTags {
				tg := item
				tracks := targetTracks
				s.renderGhostButton(tok, pal, mp, fmt.Sprintf("%s-add-%d", key, tg.Tag.ID), "+#"+tg.ShortName, "批量添加标签 "+tg.Tag.Name, func() {
					s.dispatch(domain.Action{Kind: domain.ActionBatchApplyTag, Int64Value: tg.Tag.ID, Tracks: tracks, BoolValue: true})
				})
				s.renderConfirmDangerButton(tok, pal, mp, fmt.Sprintf("%s-rm-%d", key, tg.Tag.ID), "-#"+tg.ShortName, "确认移除？", "批量移除标签 "+tg.Tag.Name, func() {
					s.dispatch(domain.Action{Kind: domain.ActionBatchApplyTag, Int64Value: tg.Tag.ID, Tracks: tracks, BoolValue: false})
				})
			}
		})
}

func (s *Shell) renderCollectionTrackRows(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, prefix string, tracks []domain.Track, playCtx string, maxShown int) {
	limit := len(tracks)
	if maxShown > 0 && limit > maxShown {
		limit = maxShown
	}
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
		for i := 0; i < limit; i++ {
			idx := i
			tr := tracks[idx]
			title := trackDisplayTitle(tr)
			artist := fallbackText(tr.Artist, "未知艺人")
			um := snap.TrackMeta[tr.Key]
			isCurrent := activeKey != "" && tr.Key == activeKey
			row := mygoui.Row().Key(fmt.Sprintf("%s-row-%s-%d", prefix, tr.Key, idx)).
				Style(style.Width(style.Fill), style.Height(50), style.Padding(0, 14, 0, 16), style.Gap(10), style.Align(style.Center))

			s.collectionArt.observe(row, tok.Metrics.SpaceXL, func() { s.collectionArt.add(tr) })

			s.trackHover(row, tr)
			if isCurrent {
				row.Style(style.Background(toColor(pal.accentSoft)))
			} else {
				row.Style(controlFeedback(pal))
			}
			row.Children(func() {
				playBtn := mygoui.Row().Key(fmt.Sprintf("%s-play-%d", prefix, idx)).
					Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(style.Fill), style.Overflow(style.ClipX), style.Gap(12), style.Align(style.Center), style.Cursor(style.CursorPointer)).Role(mygoui.RoleButton).Label("播放 " + title).Focusable()
				playBtn.OnClick(func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks, Index: idx, SecondaryText: playCtx})
				})
				playBtn.Children(func() {
					s.renderCoverThumb(fmt.Sprintf("%s-cover-%d", prefix, idx), tok, pal, tr.CoverRef, 34)
					mygoui.Column().Style(style.Grow(2), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).Children(func() {
						mygoui.Text(title).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontBody), style.FontWeight(450), style.TextColor(toColor(pal.textPrimary)))
						s.renderTrackArtistLine(tok, pal, tr, artist, prefix, idx)
					})
					if strings.TrimSpace(tr.Album) != "" {
						s.renderTrackAlbumCell(tok, pal, tr, prefix, idx, 1)
					} else {
						mygoui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
							mygoui.Text("—").Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
						})
					}
				})

				mygoui.Text(formatDurationMS(tr.DurationMS)).Style(style.NoShrink(true), style.Width(46), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				heart := "♡"
				if um.Liked {
					heart = "♥"
				}
				s.renderGhostButton(tok, pal, mp, fmt.Sprintf("%s-like-%d", prefix, idx), heart, "切换红心 "+title, func() {
					cp := tr
					s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &cp, BoolValue: !um.Liked})
				})
				s.renderGhostButton(tok, pal, mp, fmt.Sprintf("%s-enq-%d", prefix, idx), "+队列", "加入队列 "+title, func() {
					cp := tr
					s.dispatch(domain.Action{Kind: domain.ActionEnqueueTrack, Track: &cp})
				})
				if idx+1 < limit {
					mygoui.Box().Style(style.Position(style.Absolute), style.Right(14), style.Bottom(0), style.Left(16), style.Height(1), style.Background(toColor(pal.divider))).IgnoreInput(true)
				}
			})
		}
		if len(tracks) > limit {
			mygoui.Box().Style(style.Width(style.Fill), style.Padding(10, 16, 10, 16)).Children(func() {
				mygoui.Textf("仅展示前 %d 首（点击“播放全部”可载入全部 %d 首）。", limit, len(tracks)).
					Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			})
		}
	})
}
