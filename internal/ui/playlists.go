package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// confirmActionWindow is how long an armed destructive button waits for its
// second click before reverting to its neutral label.
const confirmActionWindow = 4 * time.Second

func (s *Shell) renderPlaylistsPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	st := snap.Playlists
	var selected *domain.PlaylistSummary
	for i := range st.Items {
		if st.Items[i].Playlist.ID == st.SelectedID {
			selected = &st.Items[i]
			break
		}
	}
	if selected == nil && len(st.Items) > 0 {
		selected = &st.Items[0]
	}
	if selected != nil && s.playlistRenameID != selected.Playlist.ID {
		s.playlistRenameID = selected.Playlist.ID
		s.playlistRenameText = selected.Playlist.Name
	}

	submitCreate := func() {
		name := strings.TrimSpace(s.playlistNewName)
		if name == "" {
			return
		}
		s.dispatch(domain.Action{Kind: domain.ActionCreatePlaylist, StringValue: name})
		s.playlistNewName = ""
	}

	mygoui.Row().Key("playlists-layout").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD), style.Align(style.Start)).Children(func() {
		// Left sidebar list of standard playlists + inline creator.

		left := mygoui.Column().Key("playlists-sidebar-card").
			Style(style.Width(248), style.NoShrink(true), style.Padding(16, 16, 16, 16), style.Gap(12), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusLG)).
			Style(mp.surfaceColors.attr())
		if pal.hasWallpaper {
			left.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 20, Color: toColor(pal.cardShadow)}))
		}
		left.Children(func() {
			mygoui.Text("新建歌单").Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.textMuted)))
			mygoui.Row().Key("playlist-create-row").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
				s.draftInput(&s.playlistNewName, mygoui.TextInput).
					Placeholder("输入歌单名称").
					OnSubmit(submitCreate).Key("playlist-new-input").
					Style(style.Grow(1), style.MinWidth(0)).
					Label("新歌单名称")

				var createAction func()
				if strings.TrimSpace(s.playlistNewName) != "" {
					createAction = submitCreate
				}
				s.renderChoiceChip(tok, pal, mp, "", "btn-create-playlist", "创建", true, createAction)
			})

			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))

			if len(st.Items) == 0 {
				mygoui.Text("暂无歌单，支持跨音源与本地曲目混排。").Key("playlists-empty-hint").
					Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.6))
				return
			}
			for _, item := range st.Items {
				pl := item
				isSel := selected != nil && selected.Playlist.ID == pl.Playlist.ID

				row := mygoui.Row().Key(fmt.Sprintf("pl-nav-%d", pl.Playlist.ID)).
					Style(style.Width(style.Fill), style.Overflow(style.ClipX), style.Align(style.Center), style.Padding(10, 12, 10, 12), style.Gap(10), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).
					Role(mygoui.RoleButton).
					Label("选择歌单 " + pl.Playlist.Name).
					Focusable()

				s.collectionArt.observe(row, tok.Metrics.SpaceXL, func() { s.collectionArt.addCard(pl.CoverSourceID, pl.CoverRef) })
				bg := theme.Color{}
				border := theme.Color{}

				switch {
				case isSel:
					bg = pal.accentSoft
					border = pal.accentBorder
				default:
					row.Style(controlFeedback(pal))
				}

				row.Style(style.Background(toColor(bg)), style.BorderWidth(1), style.BorderColor(toColor(border))).Style(mp.hoverColors.attr())
				row.OnClick(func() {
					s.dispatch(domain.Action{Kind: domain.ActionSelectPlaylist, Int64Value: pl.Playlist.ID})
				})
				row.Children(func() {
					s.renderCoverThumb(fmt.Sprintf("pl-nav-cover-%d", pl.Playlist.ID), tok, pal, pl.CoverRef, 38)
					mygoui.Column().Key(fmt.Sprintf("pl-nav-meta-%d", pl.Playlist.ID)).
						Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).
						Children(func() {
							mygoui.Text(pl.Playlist.Name).
								Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontBody), style.FontWeight(500), style.TextColor(toColor(pal.textPrimary)))

							mygoui.Textf("%d 首 · %s", pl.TrackCount, formatStatsDuration(pl.TotalDurationMS)).
								Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
						})
				})
			}
		})

		// Right detail pane for the selected playlist.

		right := mygoui.Column().Key("playlists-detail-col").Style(style.Grow(1), style.MinWidth(0), style.Gap(tok.Metrics.SpaceMD))
		right.Children(func() {
			if selected == nil {
				s.renderEmptyStateCard(tok, pal, mp, sectionMeta[domain.NavPlaylists])
				return
			}
			selID := selected.Playlist.ID
			var playable []domain.Track
			playIdxByItem := make(map[int64]int, len(st.Entries))
			for _, e := range st.Entries {
				if e.Available {
					playIdxByItem[e.Item.ID] = len(playable)
					playable = append(playable, e.DisplayTrack())
				}
			}

			head := s.newSurfaceCard(tok, pal, mp)
			submitRename := func() {
				name := strings.TrimSpace(s.playlistRenameText)
				if name == "" {
					return
				}
				s.dispatch(domain.Action{Kind: domain.ActionRenamePlaylist, Int64Value: selID, StringValue: name})
			}
			head.Children(func() {
				mygoui.Row().Key("pl-head-hero").Style(style.Width(style.Fill), style.Gap(14), style.Align(style.Center)).Children(func() {
					sourceID, ref := playlistCover(selected, st.Entries)
					s.collectionArt.addCard(sourceID, ref)
					s.renderCoverThumb("pl-head-cover", tok, pal, ref, 64)
					mygoui.Column().Key("pl-head-body").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
						mygoui.Row().Key("pl-rename-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
							s.draftInput(&s.playlistRenameText, mygoui.TextInput).
								OnSubmit(submitRename).Key("pl-rename-input").
								Style(style.Grow(1), style.MinWidth(180)).
								Label("重命名歌单")

							var renameAction func()
							if name := strings.TrimSpace(s.playlistRenameText); name != "" && name != selected.Playlist.Name {
								renameAction = submitRename
							}
							s.renderGhostButton(tok, pal, mp, "btn-pl-rename", "重命名", "保存歌单名称", renameAction)
							if len(playable) > 0 {
								list := playable
								s.renderChoiceChip(tok, pal, mp, "", "btn-pl-play-all", "播放全部", true, func() {
									s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: list, Index: 0, SecondaryText: "playlist"})
								})
							}
							s.renderConfirmDangerButton(tok, pal, mp, fmt.Sprintf("btn-pl-delete-%d", selected.Playlist.ID), "删除歌单", "确认删除歌单？", "删除歌单 "+selected.Playlist.Name, func() {
								s.dispatch(domain.Action{Kind: domain.ActionDeletePlaylist, Int64Value: selID})
							})
						})

						mygoui.Textf("共 %d 首（可播放 %d 首）· 总时长 %s · 失效曲目会保留，方便手动换源",
							len(st.Entries), len(playable), formatStatsDuration(selected.TotalDurationMS)).
							Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
					})
				})
			})

			if len(st.Entries) == 0 {
				empty := s.newSurfaceCard(tok, pal, mp)
				empty.Children(func() {
					mygoui.Text("歌单里还没有曲目。可在“歌曲”页点击任意曲目的“详情”将其快速加入本歌单。").
						Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.6))
				})
				return
			}

			listCard := mygoui.Column().Key(fmt.Sprintf("pl-entries-%d", selID)).
				Style(style.Width(style.Fill), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusLG), style.Overflow(style.Clip)).
				Style(mp.surfaceColors.attr())
			if pal.hasWallpaper {
				listCard.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 20, Color: toColor(pal.cardShadow)}))
			}
			listCard.Children(func() {
				for i, entry := range st.Entries {
					idx := i
					ent := entry
					disp := ent.DisplayTrack()
					title := trackDisplayTitle(disp)
					artist := disp.Artist
					if artist == "" {
						artist = "未知艺人"
					}
					row := mygoui.Row().Key(fmt.Sprintf("pl-item-%d", ent.Item.ID)).
						Style(style.Width(style.Fill), style.Height(56), style.Padding(0, 14, 0, 16), style.Gap(10), style.Align(style.Center))
					s.collectionArt.observe(row, tok.Metrics.SpaceXL, func() { s.collectionArt.add(disp) })

					s.trackHover(row, disp)
					row.Style(controlFeedback(pal))

					row.Children(func() {
						mygoui.Textf("%d", idx+1).
							Style(style.Width(22), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))

						s.renderCoverThumb(fmt.Sprintf("pl-cover-%d", ent.Item.ID), tok, pal, disp.CoverRef, 38)

						main := mygoui.Row().Key(fmt.Sprintf("pl-item-main-%d", ent.Item.ID)).
							Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(style.Fill), style.Overflow(style.ClipX), style.Gap(12), style.Align(style.Center))
						if ent.Available {
							main.Style(style.Cursor(style.CursorPointer)).Role(mygoui.RoleButton).Label("播放 " + title).Focusable()
							main.OnClick(func() {
								// Address the entry by its row ID: the playable slice skips
								// unavailable entries, and matching Track.Key could resolve to
								// a different row than the one the user clicked.
								playIdx := playIdxByItem[ent.Item.ID]
								s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: playable, Index: playIdx, SecondaryText: "playlist"})
							})
						}
						main.Children(func() {
							titleCol := pal.textPrimary
							if !ent.Available {
								titleCol = pal.textMuted
							}
							mygoui.Column().Style(style.Grow(2), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).Children(func() {
								mygoui.Text(title).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontBody), style.FontWeight(450), style.TextColor(toColor(titleCol)))
								s.renderTrackArtistLine(tok, pal, disp, artist, "pl", idx)
							})
							if strings.TrimSpace(disp.Album) != "" {
								s.renderTrackAlbumCell(tok, pal, disp, "pl", idx, 1)
							} else {
								mygoui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
									mygoui.Text("—").Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
								})
							}
							if !ent.Available {
								mygoui.Box().Key(fmt.Sprintf("pl-missing-%d", ent.Item.ID)).
									Style(style.NoShrink(true), style.Padding(2, 7, 2, 7), style.Radius(4), style.Background(toColor(tok.Colors.NoticeBg)), style.BorderWidth(1), style.BorderColor(toColor(tok.Colors.NoticeBorder))).
									Children(func() {
										mygoui.Text("缺源").Style(style.FontSize(11), style.FontWeight(600), style.TextColor(toColor(tok.Colors.Danger)), style.NoWrap(true))
									})
							}
						})

						mygoui.Text(formatDurationMS(disp.DurationMS)).Style(style.NoShrink(true), style.Width(46), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))

						if !ent.Available {
							s.renderChoiceChip(tok, pal, mp, "", fmt.Sprintf("pl-relink-%d", ent.Item.ID), "换源", false, func() {
								cp := disp
								s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
							})
						} else {
							s.renderGhostButton(tok, pal, mp, fmt.Sprintf("pl-relink-%d", ent.Item.ID), "换源", "为 "+title+" 换源", func() {
								cp := disp
								s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
							})
						}
						if idx > 0 {
							s.renderGhostButton(tok, pal, mp, fmt.Sprintf("pl-up-%d", ent.Item.ID), "↑", "上移 "+title, func() {
								s.dispatch(domain.Action{Kind: domain.ActionMovePlaylistItem, Int64Value: selID, SecondaryID: ent.Item.ID, Index: -1})
							})
						}
						if idx+1 < len(st.Entries) {
							s.renderGhostButton(tok, pal, mp, fmt.Sprintf("pl-down-%d", ent.Item.ID), "↓", "下移 "+title, func() {
								s.dispatch(domain.Action{Kind: domain.ActionMovePlaylistItem, Int64Value: selID, SecondaryID: ent.Item.ID, Index: 1})
							})
						}
						s.renderConfirmDangerButton(tok, pal, mp, fmt.Sprintf("pl-rm-%d", ent.Item.ID), "移除", "确认移除？", "从歌单移除 "+title, func() {
							s.dispatch(domain.Action{Kind: domain.ActionRemovePlaylistItem, Int64Value: selID, SecondaryID: ent.Item.ID})
						})

						if idx+1 < len(st.Entries) {
							mygoui.Box().Style(style.Position(style.Absolute), style.Right(14), style.Bottom(0), style.Left(16), style.Height(1), style.Background(toColor(pal.divider))).IgnoreInput(true)
						}
					})
				}
			})
		})
	})
}

func (s *Shell) renderTrackInspector(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, tr domain.Track) {
	um := snap.TrackMeta[tr.Key]
	if s.inspectedDraftKey != tr.Key {
		s.inspectedDraftKey = tr.Key
		s.inspectedNoteDraft = um.Note
	}
	title := trackDisplayTitle(tr)
	srcLabel := tr.SourceID
	if srcLabel == "local" {
		srcLabel = "本地"
	}

	card := mygoui.Column().Key("track-inspector-card").
		Style(style.NoShrink(true), style.Width(style.Fill), style.Padding(14, 18, 14, 18), style.Gap(10), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.accentBorder)), style.Radius(tok.Metrics.RadiusLG)).
		Style(mp.surfaceColors.attr())
	card.Children(func() {
		mygoui.Row().Key("insp-head").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			mygoui.Text(title).Style(style.FontSize(tok.Metrics.FontBody), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)), style.NoWrap(true))

			mygoui.Textf("来源：%s · 播放 %d 次", srcLabel, um.PlayCount).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
			mygoui.Spacer()
			likeText := "♡ 红心"
			if um.Liked {
				likeText = "♥ 已红心"
			}
			s.renderChoiceChip(tok, pal, mp, "", "insp-like", likeText, um.Liked, func() {
				cp := tr
				s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &cp, BoolValue: !um.Liked})
			})
			for star := 1; star <= 5; star++ {
				val := star
				glyph := "☆"
				if um.Rating >= val {
					glyph = "★"
				}
				nextRating := val
				if um.Rating == val {
					nextRating = 0
				}
				s.renderGhostButton(tok, pal, mp, fmt.Sprintf("insp-star-%d", val), glyph, fmt.Sprintf("评分 %d 星", val), func() {
					cp := tr
					s.dispatch(domain.Action{Kind: domain.ActionSetTrackRating, Track: &cp, Index: nextRating})
				})
			}
			s.renderDownloadAction(tok, pal, mp, snap, "insp", tr, false)
			s.renderGhostButton(tok, pal, mp, "insp-relink", "换源", "为 "+title+" 手动换源", func() {
				cp := tr
				s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
			})
			s.renderConfirmDangerButton(tok, pal, mp, "insp-remove-"+string(tr.Key), "移出曲库", "确认移出？", "将 "+title+" 移出个人曲库", func() {
				s.dispatch(domain.Action{Kind: domain.ActionRemoveFromLibrary, TrackKey: tr.Key})
				s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: ""})
			})
			s.renderGhostButton(tok, pal, mp, "insp-close", "收起", "收起曲目详情", func() {
				s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: ""})
			})
		})

		s.renderInspectorMetaRow(tok, pal, mp, tr)

		mygoui.Row().Key("insp-note-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			mygoui.Text("备注").Style(style.Width(40), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))

			s.draftInput(&s.inspectedNoteDraft, mygoui.TextInput).
				Placeholder("记录版本信息、场景或个人笔记…").
				OnSubmit(func() {
					cp := tr
					s.dispatch(domain.Action{Kind: domain.ActionSetTrackNote, Track: &cp, StringValue: s.inspectedNoteDraft})
				}).Key("insp-note-input").
				Style(style.Grow(1), style.MinWidth(0)).
				Label("曲目备注")

			s.renderGhostButton(tok, pal, mp, "insp-note-save", "保存备注", "保存曲目备注", func() {
				cp := tr
				s.dispatch(domain.Action{Kind: domain.ActionSetTrackNote, Track: &cp, StringValue: s.inspectedNoteDraft})
			})
		})

		mygoui.Row().Key("insp-tags-row").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			mygoui.Text("标签").Style(style.Width(40), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			if len(snap.Tags.All) == 0 {
				mygoui.Text("暂无标签，可前往“标签”页新建。").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			} else {
				for _, tg := range snap.Tags.All {
					tagID := tg.Tag.ID
					has := slices.Contains(um.TagIDs, tagID)
					s.renderChoiceChip(tok, pal, mp, "", fmt.Sprintf("insp-tag-%d", tagID), "#"+tg.Tag.Name, has, func() {
						cp := tr
						s.dispatch(domain.Action{Kind: domain.ActionToggleTrackTag, Track: &cp, Int64Value: tagID})
					})
				}
			}
		})

		if len(snap.Playlists.Items) > 0 {
			mygoui.Row().Key("insp-playlists-row").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
				mygoui.Text("歌单").Style(style.Width(40), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				for _, pl := range snap.Playlists.Items {
					pid := pl.Playlist.ID
					pname := pl.Playlist.Name
					s.renderGhostButton(tok, pal, mp, fmt.Sprintf("insp-add-pl-%d", pid), "+ "+pname, "加入歌单 "+pname, func() {
						cp := tr
						s.dispatch(domain.Action{Kind: domain.ActionAddTrackToPlaylist, Int64Value: pid, Track: &cp})
					})
				}
			})
		}
	})
}

// renderInspectorMetaRow shows album and artist as links: online tracks open the
// source collection, local tracks jump to an exact library filter.
func (s *Shell) renderInspectorMetaRow(tok theme.Tokens, pal uiPalette, mp motionProfile, tr domain.Track) {
	album := strings.TrimSpace(tr.Album)
	plainArtist := strings.TrimSpace(tr.Artist)
	refs := tr.ArtistRefs()
	if album == "" && plainArtist == "" && len(refs) == 0 {
		return
	}
	isLocal := tr.SourceID == "local"

	openCollection := func(kind domain.CatalogKind, id, title, subtitle string) {
		cp := domain.CatalogCollection{
			SourceID: tr.SourceID,
			ID:       id,
			Kind:     kind,
			Title:    title,
			Subtitle: subtitle,
			CoverURL: tr.CoverRef,
		}
		s.openCollection(cp)
	}

	mygoui.Row().Key("insp-meta-row").Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
		if album != "" {
			mygoui.Text("专辑").Style(style.Width(40), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			switch {
			case isLocal:
				s.renderInspectorLink(tok, pal, "insp-meta-album", album, "筛选专辑 "+album, func() {
					s.dispatch(domain.Action{Kind: domain.ActionFocusLibrary, CatalogKind: domain.CatalogAlbum, StringValue: album})
				})
			case tr.AlbumID() != "":
				subtitle := tr.AlbumArtistName()
				if subtitle == "" {
					subtitle = plainArtist
				}
				s.renderInspectorLink(tok, pal, "insp-meta-album", album, "打开专辑 "+album, func() {
					openCollection(domain.CatalogAlbum, tr.AlbumID(), album, subtitle)
				})
			default:

				mygoui.Text(album).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)))
			}
		}
		if len(refs) > 0 {
			mygoui.Text("艺人").Style(style.Width(40), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			for i, ref := range refs {
				idx := i
				name := ref.Name
				if name == "" {
					name = plainArtist
				}
				if name == "" {
					continue
				}
				if idx > 0 {
					mygoui.Text("、").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				}
				switch {
				case isLocal:
					s.renderInspectorLink(tok, pal, fmt.Sprintf("insp-meta-artist-%d", idx), name, "筛选艺人 "+name, func() {
						s.dispatch(domain.Action{Kind: domain.ActionFocusLibrary, CatalogKind: domain.CatalogArtist, StringValue: name})
					})
				case ref.ID != "":
					s.renderInspectorLink(tok, pal, fmt.Sprintf("insp-meta-artist-%d", idx), name, "打开艺人 "+name, func() {
						openCollection(domain.CatalogArtist, ref.ID, name, "")
					})
				default:

					mygoui.Text(name).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)))
				}
			}
		} else if plainArtist != "" {
			mygoui.Text("艺人").Style(style.Width(40), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			if isLocal {
				s.renderInspectorLink(tok, pal, "insp-meta-artist", plainArtist, "筛选艺人 "+plainArtist, func() {
					s.dispatch(domain.Action{Kind: domain.ActionFocusLibrary, CatalogKind: domain.CatalogArtist, StringValue: plainArtist})
				})
			} else {
				mygoui.Text(plainArtist).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)))
			}
		}
	})
}

func (s *Shell) renderInspectorLink(tok theme.Tokens, pal uiPalette, key, text, label string, onClick func()) {
	link := mygoui.Box().Key(key).
		Style(style.Padding(1, 4, 1, 4), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleLink).
		Label(label).
		Focusable()

	color := pal.textSecondary
	link.Group().Style(controlFeedback(pal))

	link.OnClick(onClick)
	link.Children(func() {
		mygoui.Text(text).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(color)), style.Underline(true), style.NoWrap(true))
	})
}

func (s *Shell) renderRelinkOverlay(tok theme.Tokens, pal uiPalette, mp motionProfile, relink domain.RelinkState) {
	if s.relinkQueryKey != relink.OldTrack.Key {
		s.relinkQueryKey = relink.OldTrack.Key
		s.relinkQueryDraft = relink.Query
		s.relinkFocus = true
	}
	runSearch := func() {
		s.dispatch(domain.Action{Kind: domain.ActionSearchRelink, StringValue: s.relinkQueryDraft})
	}
	closeModal := func() {
		s.dispatch(domain.Action{Kind: domain.ActionCloseRelink})
	}

	backdrop := mygoui.Box().Key("relink-backdrop").
		Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.ZIndex(18), style.Background(toColor(theme.Color{R: 12, G: 12, B: 14, A: 0.42})), style.Align(style.Center), style.Justify(style.Center), style.Padding(28, 28, 28, 28))
	backdrop.OnClick(closeModal)
	backdrop.Children(func() {
		modal := mygoui.Column().Key("relink-modal").
			Style(style.Width(580), style.MaxHeight(540), style.Padding(22, 24, 20, 24), style.Gap(14), style.Background(toColor(tok.Colors.OverlayBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.borderStrong)), style.Radius(tok.Metrics.RadiusLG), style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 42, Spread: 0, Color: toColor(theme.Color{R: 0, G: 0, B: 0, A: 0.24})}))
		// Absorb clicks inside the dialog surface so they do not dismiss the backdrop.
		modal.OnClick(func() {})
		modal.Children(func() {
			mygoui.Row().Key("relink-head").Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
				mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(3)).Children(func() {
					mygoui.Text("手动跨源换源").Style(style.FontSize(17), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

					mygoui.Textf("原曲目：%s · %s", trackDisplayTitle(relink.OldTrack), fallbackText(relink.OldTrack.Artist, "未知艺人")).
						Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				})
				s.renderGhostButton(tok, pal, mp, "btn-relink-close", "取消", "关闭换源窗口", closeModal)
			})

			mygoui.Text("确认后会迁移红心、评分、备注、标签、歌单与歌词等个人数据，原有播放记录不会改变。").
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.55))

			mygoui.Row().Key("relink-search-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				s.draftInput(&s.relinkQueryDraft, mygoui.TextInput).OnTextKey(func(k mygoui.TextKey) bool {
					if k.Key == mygoui.KeyEscape && k.Mods == 0 {
						s.dispatch(domain.Action{Kind: domain.ActionCloseRelink})
						return true
					}
					return false
				}).
					Placeholder("输入曲名、艺人或关键词筛选可用曲目").
					OnSubmit(runSearch).Key("relink-search-input").
					Style(style.Grow(1), style.MinWidth(0)).
					AutoFocus().
					Label("搜索换源候选曲目").
					OnChange(runSearch)

				s.renderChoiceChip(tok, pal, mp, "", "btn-relink-search", "筛选", true, runSearch)
			})

			s.scrollView("relink-candidates-scroll").Style(style.Grow(1), style.MinHeight(140), style.MaxHeight(300), style.Width(style.Fill)).Children(func() {
				mygoui.Column().Key("relink-candidates").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					if len(relink.Candidates) == 0 {
						mygoui.Text("未找到匹配的可用曲目。可以先去“搜索”页试听新音源曲目，再回来换源。").Key("relink-empty").
							Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.6))
						return
					}
					for i, cand := range relink.Candidates {
						item := cand

						row := mygoui.Row().Key(fmt.Sprintf("relink-cand-%d", i)).
							Style(style.Width(style.Fill), style.Padding(8, 12, 8, 12), style.Gap(10), style.Align(style.Center), style.Radius(tok.Metrics.RadiusSM), style.Background(toColor(pal.controlBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)))
						row.Children(func() {
							mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).Children(func() {
								mygoui.Text(trackDisplayTitle(item)).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(500), style.TextColor(toColor(pal.textPrimary)))

								mygoui.Textf("%s · %s · %s", fallbackText(item.Artist, "未知艺人"), fallbackText(item.Album, "—"), item.SourceID).
									Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
							})

							mygoui.Text(formatDurationMS(item.DurationMS)).Style(style.NoShrink(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
							s.renderChoiceChip(tok, pal, mp, "", fmt.Sprintf("relink-pick-%d", i), "确认换源", true, func() {
								cp := item
								s.dispatch(domain.Action{Kind: domain.ActionConfirmRelink, TrackKey: relink.OldTrack.Key, Track: &cp})
							})
						})
					}
				})
			})
		})
	})
}

func (s *Shell) renderDangerGhostButton(tok theme.Tokens, pal uiPalette, mp motionProfile, key, text, label string, onClick func()) {
	btn := mygoui.Box().Key(key).
		Style(style.Padding(6, 11, 6, 11), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	if onClick == nil {
		btn.Disabled(true)
	}

	bg := style.Transparent
	fg := pal.textMuted
	btn.Group().Style(controlFeedback(pal))

	btn.Style(style.Background(bg)).Style(mp.hoverColors.attr())
	applyButtonPose(btn, mp, false, pose{Scale: 1.02}, pose{Scale: 0.94})
	btn.OnClick(onClick)
	btn.Children(func() {
		mygoui.Text(text).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(fg)), style.NoWrap(true))
	})
}

// renderConfirmDangerButton guards a destructive action behind a second click:
// the first click arms the button for confirmActionWindow, the second executes.
// This keeps one stray click from deleting user data while avoiding a modal.
// The armed state is re-checked inside the click handler so an expired arm never
// executes just because no frame was rendered since the timeout.
func (s *Shell) renderConfirmDangerButton(tok theme.Tokens, pal uiPalette, mp motionProfile, key, text, confirmText, label string, onClick func()) {
	armed := s.confirmActionKey == key && time.Now().Before(s.confirmActionUntil)
	if armed {
		text = confirmText
		label = "再次点击确认：" + label
	}
	s.renderDangerGhostButton(tok, pal, mp, key, text, label, func() {
		if s.confirmActionKey == key && time.Now().Before(s.confirmActionUntil) {
			s.confirmActionKey = ""
			s.confirmActionUntil = time.Time{}
			onClick()
			return
		}
		s.confirmActionKey = key
		s.confirmActionUntil = time.Now().Add(confirmActionWindow)
	})
}

// playlistCoverRef prefers the summary's stored artwork and falls back to the
// first loaded entry that has a cached cover.
func playlistCover(summary *domain.PlaylistSummary, entries []domain.PlaylistEntry) (sourceID, ref string) {
	if summary != nil && summary.CoverRef != "" {
		return summary.CoverSourceID, summary.CoverRef
	}
	for _, e := range entries {
		if tr := e.Track; tr != nil && tr.CoverRef != "" {
			return tr.SourceID, tr.CoverRef
		}
	}
	return "", ""
}

func formatStatsDuration(ms int64) string {
	if ms <= 0 {
		return "0 分钟"
	}
	totalSec := ms / 1000
	hours := totalSec / 3600
	mins := (totalSec % 3600) / 60
	secs := totalSec % 60
	switch {
	case hours > 0:
		return fmt.Sprintf("%d 小时 %d 分", hours, mins)
	case mins > 0:
		return fmt.Sprintf("%d 分钟", mins)
	default:
		return fmt.Sprintf("%d 秒", secs)
	}
}

func fallbackText(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
