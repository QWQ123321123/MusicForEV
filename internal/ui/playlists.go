package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// confirmActionWindow is how long an armed destructive button waits for its
// second click before reverting to its neutral label.
const confirmActionWindow = 4 * time.Second

func (s *Shell) renderPlaylistsPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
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

	mygoui.Row(c.Key("playlists-layout")).FillWidth().Gap(tok.Metrics.SpaceMD).AlignItems(mygoui.Start).Children(func() {
		// Left sidebar list of standard playlists + inline creator.
		left := mygoui.Column(c.Key("playlists-sidebar-card")).
			Width(248).
			Shrink(0).
			Padding(16, 16, 16, 16).
			Gap(12).
			Background(toColor(pal.cardBg)).
			Border(1, toColor(pal.border)).
			Radius(tok.Metrics.RadiusLG).
			Transition(mp.surfaceColors)
		if pal.hasWallpaper {
			left.Shadow(0, 4, 20, 0, toColor(pal.cardShadow))
		}
		left.Children(func() {
			mygoui.Text(c, "新建歌单").FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textMuted))
			mygoui.Row(c.Key("playlist-create-row")).FillWidth().Gap(6).AlignItems(mygoui.Center).Children(func() {
				mygoui.TextInput(c.Key("playlist-new-input"), &s.playlistNewName).
					Grow(1).
					MinWidth(0).
					Placeholder("输入歌单名称").
					Label("新歌单名称").
					OnSubmit(submitCreate)
				var createAction func()
				if strings.TrimSpace(s.playlistNewName) != "" {
					createAction = submitCreate
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-create-playlist", "创建", true, createAction)
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))

			if len(st.Items) == 0 {
				mygoui.Text(c.Key("playlists-empty-hint"), "暂无歌单，支持跨音源与本地曲目混排。").
					FontSize(tok.Metrics.FontSM).
					TextColor(toColor(pal.textMuted)).
					LineHeight(1.6)
				return
			}
			for _, item := range st.Items {
				pl := item
				isSel := selected != nil && selected.Playlist.ID == pl.Playlist.ID
				row := mygoui.Row(c.Key(fmt.Sprintf("pl-nav-%d", pl.Playlist.ID))).
					FillWidth().
					ClipX().
					AlignItems(mygoui.Center).
					Padding(10, 12, 10, 12).
					Gap(10).
					Radius(tok.Metrics.RadiusSM).
					Cursor(mygoui.CursorPointer).
					Role(mygoui.RoleButton).
					Label("选择歌单 " + pl.Playlist.Name).
					Focusable()
				if row.InViewMargin(tok.Metrics.SpaceXL) {
					s.collectionArt.addCard(pl.CoverSourceID, pl.CoverRef)
				}
				bg := theme.Color{}
				border := theme.Color{}
				switch {
				case isSel:
					bg = pal.accentSoft
					border = pal.accentBorder
				case row.Pressed():
					bg = pal.surfaceActive
				case row.Hovered():
					bg = pal.surfaceHover
				}
				row.Background(toColor(bg)).Border(1, toColor(border)).Transition(mp.hoverColors)
				row.OnClick(func() {
					s.dispatch(domain.Action{Kind: domain.ActionSelectPlaylist, Int64Value: pl.Playlist.ID})
				})
				row.Children(func() {
					s.renderCoverThumb(c, fmt.Sprintf("pl-nav-cover-%d", pl.Playlist.ID), tok, pal, pl.CoverRef, 38)
					mygoui.Column(c.Key(fmt.Sprintf("pl-nav-meta-%d", pl.Playlist.ID))).
						Grow(1).Shrink(1).MinWidth(0).ClipX().
						AlignItems(mygoui.Stretch).
						Gap(2).
						Children(func() {
							mygoui.Text(c, pl.Playlist.Name).
								FillWidth().SingleLine().
								FontSize(tok.Metrics.FontBody).
								FontWeight(500).
								TextColor(toColor(pal.textPrimary))
							mygoui.Textf(c, "%d 首 · %s", pl.TrackCount, formatStatsDuration(pl.TotalDurationMS)).
								FontSize(tok.Metrics.FontXS).
								TextColor(toColor(pal.textMuted))
						})
				})
			}
		})

		// Right detail pane for the selected playlist.
		right := mygoui.Column(c.Key("playlists-detail-col")).Grow(1).MinWidth(0).Gap(tok.Metrics.SpaceMD)
		right.Children(func() {
			if selected == nil {
				s.renderEmptyStateCard(c, tok, pal, mp, sectionMeta[domain.NavPlaylists])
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

			head := s.newSurfaceCard(c.Key(fmt.Sprintf("pl-head-%d", selID)), tok, pal, mp)
			submitRename := func() {
				name := strings.TrimSpace(s.playlistRenameText)
				if name == "" {
					return
				}
				s.dispatch(domain.Action{Kind: domain.ActionRenamePlaylist, Int64Value: selID, StringValue: name})
			}
			head.Children(func() {
				mygoui.Row(c.Key("pl-head-hero")).FillWidth().Gap(14).AlignItems(mygoui.Center).Children(func() {
					sourceID, ref := playlistCover(selected, st.Entries)
					s.collectionArt.addCard(sourceID, ref)
					s.renderCoverThumb(c, "pl-head-cover", tok, pal, ref, 64)
					mygoui.Column(c.Key("pl-head-body")).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
						mygoui.Row(c.Key("pl-rename-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
							mygoui.TextInput(c.Key("pl-rename-input"), &s.playlistRenameText).
								Grow(1).
								MinWidth(180).
								Label("重命名歌单").
								OnSubmit(submitRename)
							var renameAction func()
							if name := strings.TrimSpace(s.playlistRenameText); name != "" && name != selected.Playlist.Name {
								renameAction = submitRename
							}
							s.renderGhostButton(c, tok, pal, mp, "btn-pl-rename", "重命名", "保存歌单名称", renameAction)
							if len(playable) > 0 {
								list := playable
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-pl-play-all", "播放全部", true, func() {
									s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: list, Index: 0, SecondaryText: "playlist"})
								})
							}
							s.renderConfirmDangerButton(c, tok, pal, mp, fmt.Sprintf("btn-pl-delete-%d", selected.Playlist.ID), "删除歌单", "确认删除歌单？", "删除歌单 "+selected.Playlist.Name, func() {
								s.dispatch(domain.Action{Kind: domain.ActionDeletePlaylist, Int64Value: selID})
							})
						})
						mygoui.Textf(c, "共 %d 首（可播放 %d 首）· 总时长 %s · 失效曲目会保留，方便手动换源",
							len(st.Entries), len(playable), formatStatsDuration(selected.TotalDurationMS)).
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textMuted))
					})
				})
			})

			if len(st.Entries) == 0 {
				empty := s.newSurfaceCard(c.Key("pl-entries-empty"), tok, pal, mp)
				empty.Children(func() {
					mygoui.Text(c, "歌单里还没有曲目。可在“歌曲”页点击任意曲目的“详情”将其快速加入本歌单。").
						FontSize(tok.Metrics.FontSM).
						TextColor(toColor(pal.textMuted)).
						LineHeight(1.6)
				})
				return
			}

			listCard := mygoui.Column(c.Key(fmt.Sprintf("pl-entries-%d", selID))).
				FillWidth().
				Background(toColor(pal.cardBg)).
				Border(1, toColor(pal.border)).
				Radius(tok.Metrics.RadiusLG).
				Clip().
				Transition(mp.surfaceColors)
			if pal.hasWallpaper {
				listCard.Shadow(0, 4, 20, 0, toColor(pal.cardShadow))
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
					row := mygoui.Row(c.Key(fmt.Sprintf("pl-item-%d", ent.Item.ID))).
						FillWidth().
						Height(56).
						Padding(0, 14, 0, 16).
						Gap(10).
						AlignItems(mygoui.Center)
					if row.InViewMargin(tok.Metrics.SpaceXL) {
						s.collectionArt.add(disp)
					}
					if row.Hovered() {
						s.noteTrackHover(disp)
						row.Background(toColor(pal.surfaceHover))
					}
					row.Children(func() {
						mygoui.Textf(c, "%d", idx+1).
							Width(22).
							TextAlign(mygoui.End).
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textMuted))

						s.renderCoverThumb(c, fmt.Sprintf("pl-cover-%d", ent.Item.ID), tok, pal, disp.CoverRef, 38)

						main := mygoui.Row(c.Key(fmt.Sprintf("pl-item-main-%d", ent.Item.ID))).
							Grow(1).
							Shrink(1).
							MinWidth(0).
							FillHeight().
							ClipX().
							Gap(12).
							AlignItems(mygoui.Center)
						if ent.Available {
							main.Cursor(mygoui.CursorPointer).Role(mygoui.RoleButton).Label("播放 " + title).Focusable()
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
							mygoui.Column(c).Grow(2).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
								mygoui.Text(c, title).FillWidth().SingleLine().FontSize(tok.Metrics.FontBody).FontWeight(450).TextColor(toColor(titleCol))
								s.renderTrackArtistLine(c, tok, pal, disp, artist, "pl", idx)
							})
							if strings.TrimSpace(disp.Album) != "" {
								s.renderTrackAlbumCell(c, tok, pal, disp, "pl", idx, 1)
							} else {
								mygoui.Box(c).Grow(1).Shrink(1).MinWidth(0).ClipX().Children(func() {
									mygoui.Text(c, "—").FillWidth().SingleLine().FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary))
								})
							}
							if !ent.Available {
								mygoui.Box(c.Key(fmt.Sprintf("pl-missing-%d", ent.Item.ID))).
									Shrink(0).
									Padding(2, 7, 2, 7).
									Radius(4).
									Background(toColor(tok.Colors.NoticeBg)).
									Border(1, toColor(tok.Colors.NoticeBorder)).
									Children(func() {
										mygoui.Text(c, "缺源").FontSize(11).FontWeight(600).TextColor(toColor(tok.Colors.Danger)).NoWrap()
									})
							}
						})

						mygoui.Text(c, formatDurationMS(disp.DurationMS)).Shrink(0).Width(46).TextAlign(mygoui.End).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))

						if !ent.Available {
							s.renderChoiceChip(c, tok, pal, mp, "", fmt.Sprintf("pl-relink-%d", ent.Item.ID), "换源", false, func() {
								cp := disp
								s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
							})
						} else {
							s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("pl-relink-%d", ent.Item.ID), "换源", "为 "+title+" 换源", func() {
								cp := disp
								s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
							})
						}
						if idx > 0 {
							s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("pl-up-%d", ent.Item.ID), "↑", "上移 "+title, func() {
								s.dispatch(domain.Action{Kind: domain.ActionMovePlaylistItem, Int64Value: selID, SecondaryID: ent.Item.ID, Index: -1})
							})
						}
						if idx+1 < len(st.Entries) {
							s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("pl-down-%d", ent.Item.ID), "↓", "下移 "+title, func() {
								s.dispatch(domain.Action{Kind: domain.ActionMovePlaylistItem, Int64Value: selID, SecondaryID: ent.Item.ID, Index: 1})
							})
						}
						s.renderConfirmDangerButton(c, tok, pal, mp, fmt.Sprintf("pl-rm-%d", ent.Item.ID), "移除", "确认移除？", "从歌单移除 "+title, func() {
							s.dispatch(domain.Action{Kind: domain.ActionRemovePlaylistItem, Int64Value: selID, SecondaryID: ent.Item.ID})
						})

						if idx+1 < len(st.Entries) {
							mygoui.Box(c).Absolute().Right(14).Bottom(0).Left(16).Height(1).IgnoreInput(true).Background(toColor(pal.divider))
						}
					})
				}
			})
		})
	})
}

func (s *Shell) renderTrackInspector(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, tr domain.Track) {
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

	card := mygoui.Column(c.Key("track-inspector-card")).
		Shrink(0).
		FillWidth().
		Padding(14, 18, 14, 18).
		Gap(10).
		Background(toColor(pal.cardBg)).
		Border(1, toColor(pal.accentBorder)).
		Radius(tok.Metrics.RadiusLG).
		Transition(mp.surfaceColors)
	card.Children(func() {
		mygoui.Row(c.Key("insp-head")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
			mygoui.Text(c, title).FontSize(tok.Metrics.FontBody).FontWeight(600).TextColor(toColor(pal.textPrimary)).NoWrap()
			mygoui.Textf(c, "来源：%s · 播放 %d 次", srcLabel, um.PlayCount).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).NoWrap()
			mygoui.Spacer(c)
			likeText := "♡ 红心"
			if um.Liked {
				likeText = "♥ 已红心"
			}
			s.renderChoiceChip(c, tok, pal, mp, "", "insp-like", likeText, um.Liked, func() {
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
				s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("insp-star-%d", val), glyph, fmt.Sprintf("评分 %d 星", val), func() {
					cp := tr
					s.dispatch(domain.Action{Kind: domain.ActionSetTrackRating, Track: &cp, Index: nextRating})
				})
			}
			s.renderDownloadAction(c, tok, pal, mp, snap, "insp", tr, false)
			s.renderGhostButton(c, tok, pal, mp, "insp-relink", "换源", "为 "+title+" 手动换源", func() {
				cp := tr
				s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
			})
			s.renderConfirmDangerButton(c, tok, pal, mp, "insp-remove-"+string(tr.Key), "移出曲库", "确认移出？", "将 "+title+" 移出个人曲库", func() {
				s.dispatch(domain.Action{Kind: domain.ActionRemoveFromLibrary, TrackKey: tr.Key})
				s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: ""})
			})
			s.renderGhostButton(c, tok, pal, mp, "insp-close", "收起", "收起曲目详情", func() {
				s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: ""})
			})
		})

		s.renderInspectorMetaRow(c, tok, pal, mp, tr)

		mygoui.Row(c.Key("insp-note-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
			mygoui.Text(c, "备注").Width(40).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			mygoui.TextInput(c.Key("insp-note-input"), &s.inspectedNoteDraft).
				Grow(1).
				MinWidth(0).
				Placeholder("记录版本信息、场景或个人笔记…").
				Label("曲目备注").
				OnSubmit(func() {
					cp := tr
					s.dispatch(domain.Action{Kind: domain.ActionSetTrackNote, Track: &cp, StringValue: s.inspectedNoteDraft})
				})
			s.renderGhostButton(c, tok, pal, mp, "insp-note-save", "保存备注", "保存曲目备注", func() {
				cp := tr
				s.dispatch(domain.Action{Kind: domain.ActionSetTrackNote, Track: &cp, StringValue: s.inspectedNoteDraft})
			})
		})

		mygoui.Row(c.Key("insp-tags-row")).FillWidth().Gap(6).AlignItems(mygoui.Center).Wrap().Children(func() {
			mygoui.Text(c, "标签").Width(40).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			if len(snap.Tags.All) == 0 {
				mygoui.Text(c, "暂无标签，可前往“标签”页新建。").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			} else {
				for _, tg := range snap.Tags.All {
					tagID := tg.Tag.ID
					has := slices.Contains(um.TagIDs, tagID)
					s.renderChoiceChip(c, tok, pal, mp, "", fmt.Sprintf("insp-tag-%d", tagID), "#"+tg.Tag.Name, has, func() {
						cp := tr
						s.dispatch(domain.Action{Kind: domain.ActionToggleTrackTag, Track: &cp, Int64Value: tagID})
					})
				}
			}
		})

		if len(snap.Playlists.Items) > 0 {
			mygoui.Row(c.Key("insp-playlists-row")).FillWidth().Gap(6).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.Text(c, "歌单").Width(40).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				for _, pl := range snap.Playlists.Items {
					pid := pl.Playlist.ID
					pname := pl.Playlist.Name
					s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("insp-add-pl-%d", pid), "+ "+pname, "加入歌单 "+pname, func() {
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
func (s *Shell) renderInspectorMetaRow(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, tr domain.Track) {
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
		s.dispatch(domain.Action{Kind: domain.ActionOpenCollection, Collection: &cp})
	}

	mygoui.Row(c.Key("insp-meta-row")).FillWidth().Gap(8).Wrap().AlignItems(mygoui.Center).Children(func() {
		if album != "" {
			mygoui.Text(c, "专辑").Width(40).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			switch {
			case isLocal:
				s.renderInspectorLink(c, tok, pal, "insp-meta-album", album, "筛选专辑 "+album, func() {
					s.dispatch(domain.Action{Kind: domain.ActionFocusLibrary, CatalogKind: domain.CatalogAlbum, StringValue: album})
				})
			case tr.AlbumID() != "":
				subtitle := tr.AlbumArtistName()
				if subtitle == "" {
					subtitle = plainArtist
				}
				s.renderInspectorLink(c, tok, pal, "insp-meta-album", album, "打开专辑 "+album, func() {
					openCollection(domain.CatalogAlbum, tr.AlbumID(), album, subtitle)
				})
			default:
				mygoui.Text(c, album).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textSecondary))
			}
		}
		if len(refs) > 0 {
			mygoui.Text(c, "艺人").Width(40).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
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
					mygoui.Text(c, "、").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				}
				switch {
				case isLocal:
					s.renderInspectorLink(c, tok, pal, fmt.Sprintf("insp-meta-artist-%d", idx), name, "筛选艺人 "+name, func() {
						s.dispatch(domain.Action{Kind: domain.ActionFocusLibrary, CatalogKind: domain.CatalogArtist, StringValue: name})
					})
				case ref.ID != "":
					s.renderInspectorLink(c, tok, pal, fmt.Sprintf("insp-meta-artist-%d", idx), name, "打开艺人 "+name, func() {
						openCollection(domain.CatalogArtist, ref.ID, name, "")
					})
				default:
					mygoui.Text(c, name).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textSecondary))
				}
			}
		} else if plainArtist != "" {
			mygoui.Text(c, "艺人").Width(40).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			if isLocal {
				s.renderInspectorLink(c, tok, pal, "insp-meta-artist", plainArtist, "筛选艺人 "+plainArtist, func() {
					s.dispatch(domain.Action{Kind: domain.ActionFocusLibrary, CatalogKind: domain.CatalogArtist, StringValue: plainArtist})
				})
			} else {
				mygoui.Text(c, plainArtist).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textSecondary))
			}
		}
	})
}

func (s *Shell) renderInspectorLink(c *mygoui.Context, tok theme.Tokens, pal uiPalette, key, text, label string, onClick func()) {
	link := mygoui.Box(c.Key(key)).
		Padding(1, 4, 1, 4).
		Radius(tok.Metrics.RadiusSM).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleLink).
		Label(label).
		Focusable()
	hovered := link.Hovered()
	color := pal.textSecondary
	if hovered {
		color = pal.accent
		link.Background(toColor(pal.controlHoverBg))
	}
	link.OnClick(onClick)
	link.Children(func() {
		mygoui.Text(c, text).FontSize(tok.Metrics.FontXS).TextColor(toColor(color)).Underline().NoWrap()
	})
}

func (s *Shell) renderRelinkOverlay(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, relink domain.RelinkState) {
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

	backdrop := mygoui.Box(c.Key("relink-backdrop")).
		Absolute().
		Fill().
		ZIndex(18).
		Background(toColor(theme.Color{R: 12, G: 12, B: 14, A: 0.42})).
		Center().
		Padding(28, 28, 28, 28)
	backdrop.OnClick(closeModal)
	backdrop.Children(func() {
		modal := mygoui.Column(c.Key("relink-modal")).
			Width(580).
			MaxHeight(540).
			Padding(22, 24, 20, 24).
			Gap(14).
			Background(toColor(tok.Colors.OverlayBg)).
			Border(1, toColor(pal.borderStrong)).
			Radius(tok.Metrics.RadiusLG).
			Shadow(0, 14, 42, 0, toColor(theme.Color{R: 0, G: 0, B: 0, A: 0.24}))
		// Absorb clicks inside the dialog surface so they do not dismiss the backdrop.
		modal.OnClick(func() {})
		modal.Children(func() {
			mygoui.Row(c.Key("relink-head")).FillWidth().Gap(10).AlignItems(mygoui.Center).Children(func() {
				mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(3).Children(func() {
					mygoui.Text(c, "手动跨源换源").FontSize(17).FontWeight(600).TextColor(toColor(pal.textPrimary))
					mygoui.Textf(c, "原曲目：%s · %s", trackDisplayTitle(relink.OldTrack), fallbackText(relink.OldTrack.Artist, "未知艺人")).
						FillWidth().SingleLine().
						FontSize(tok.Metrics.FontXS).
						TextColor(toColor(pal.textMuted))
				})
				s.renderGhostButton(c, tok, pal, mp, "btn-relink-close", "取消", "关闭换源窗口", closeModal)
			})

			mygoui.Text(c, "确认后会迁移红心、评分、备注、标签、歌单与歌词等个人数据，原有播放记录不会改变。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textSecondary)).
				LineHeight(1.55)

			mygoui.Row(c.Key("relink-search-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
				mygoui.SearchField(c.Key("relink-search-input"), &s.relinkQueryDraft).
					Grow(1).
					MinWidth(0).
					FocusBind(&s.relinkFocus, true).
					Placeholder("输入曲名、艺人或关键词筛选可用曲目").
					Label("搜索换源候选曲目").
					OnChange(runSearch).
					OnSubmit(runSearch)
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-relink-search", "筛选", true, runSearch)
			})

			mygoui.Scroll(c.Key("relink-candidates-scroll")).Grow(1).MinHeight(140).MaxHeight(300).FillWidth().Children(func() {
				mygoui.Column(c.Key("relink-candidates")).FillWidth().Gap(6).Children(func() {
					if len(relink.Candidates) == 0 {
						mygoui.Text(c.Key("relink-empty"), "未找到匹配的可用曲目。可以先去“搜索”页试听新音源曲目，再回来换源。").
							FontSize(tok.Metrics.FontSM).
							TextColor(toColor(pal.textMuted)).
							LineHeight(1.6)
						return
					}
					for i, cand := range relink.Candidates {
						item := cand
						row := mygoui.Row(c.Key(fmt.Sprintf("relink-cand-%d", i))).
							FillWidth().
							Padding(8, 12, 8, 12).
							Gap(10).
							AlignItems(mygoui.Center).
							Radius(tok.Metrics.RadiusSM).
							Background(toColor(pal.controlBg)).
							Border(1, toColor(pal.controlBorder))
						row.Children(func() {
							mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
								mygoui.Text(c, trackDisplayTitle(item)).FillWidth().SingleLine().FontSize(tok.Metrics.FontSM).FontWeight(500).TextColor(toColor(pal.textPrimary))
								mygoui.Textf(c, "%s · %s · %s", fallbackText(item.Artist, "未知艺人"), fallbackText(item.Album, "—"), item.SourceID).
									FillWidth().SingleLine().FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
							})
							mygoui.Text(c, formatDurationMS(item.DurationMS)).Shrink(0).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
							s.renderChoiceChip(c, tok, pal, mp, "", fmt.Sprintf("relink-pick-%d", i), "确认换源", true, func() {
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

func (s *Shell) renderDangerGhostButton(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key, text, label string, onClick func()) {
	btn := mygoui.Box(c.Key(key)).
		Padding(6, 11, 6, 11).
		Radius(tok.Metrics.RadiusSM).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	if onClick == nil {
		btn.Disabled(true)
	}
	hovered := btn.Hovered()
	pressed := btn.Pressed()
	bg := mygoui.Transparent
	fg := pal.textMuted
	if pressed {
		bg = toColor(pal.surfaceActive)
		fg = tok.Colors.Danger
	} else if hovered {
		bg = toColor(pal.controlHoverBg)
		fg = tok.Colors.Danger
	}
	btn.Background(bg).Transition(mp.hoverColors)
	applyButtonPose(btn, mp, hovered, pressed, mygoui.Pose{Scale: 1.02}, mygoui.Pose{Scale: 0.94})
	btn.OnClick(onClick)
	btn.Children(func() {
		mygoui.Text(c, text).FontSize(tok.Metrics.FontSM).TextColor(toColor(fg)).NoWrap()
	})
}

// renderConfirmDangerButton guards a destructive action behind a second click:
// the first click arms the button for confirmActionWindow, the second executes.
// This keeps one stray click from deleting user data while avoiding a modal.
// The armed state is re-checked inside the click handler so an expired arm never
// executes just because no frame was rendered since the timeout.
func (s *Shell) renderConfirmDangerButton(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key, text, confirmText, label string, onClick func()) {
	armed := s.confirmActionKey == key && time.Now().Before(s.confirmActionUntil)
	if armed {
		text = confirmText
		label = "再次点击确认：" + label
	}
	s.renderDangerGhostButton(c, tok, pal, mp, key, text, label, func() {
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
