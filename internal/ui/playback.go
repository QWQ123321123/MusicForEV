package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

var playbackSpeedPresets = []float64{0.75, 1.0, 1.25, 1.5, 2.0}

func applyButtonPose(el mygoui.Element, mp motionProfile, hovered, pressed bool, hoverPose, pressPose mygoui.Pose) {
	if mp.reduced {
		return
	}
	switch {
	case pressed:
		el.AnimatePose(pressPose, mp.pressPose)
	case hovered:
		el.AnimatePose(hoverPose, mp.hoverPose)
	default:
		el.AnimatePose(mygoui.Pose{}, mp.pressPose)
	}
}

func (s *Shell) coverImage(ref string) mygoui.ImageSource {
	if s.media == nil || ref == "" {
		return nil
	}
	return s.media.Cover(ref)
}

// renderCoverThumb draws the compact rounded artwork tile used by personal
// collection rows and playlist cards. The key must be unique among siblings.
func (s *Shell) renderCoverThumb(c *mygoui.Context, key string, tok theme.Tokens, pal uiPalette, ref string, size float32) {
	thumb := mygoui.Box(c.Key(key)).
		Shrink(0).
		Width(size).
		Height(size).
		Radius(6).
		Clip().
		Background(toColor(pal.artworkBg)).
		Border(1, toColor(pal.controlBorder)).
		Center()
	thumb.Children(func() {
		if img := s.coverImage(ref); img != nil {
			mygoui.Image(c, img).Fill().Fit(mygoui.Cover)
			return
		}
		iconSize := size * 0.42
		mygoui.Icon(c, iconDisc).Width(iconSize).Height(iconSize).TextColor(toColor(pal.textMuted.WithAlpha(0.55)))
	})
}

func (s *Shell) syncPlaybackSliders(snap domain.Snapshot) {
	vol := snap.Playback.Volume
	if snap.Playback.Muted {
		vol = 0
	}
	if !s.volSliderInit || math.Abs(vol-s.lastSnapVol) > 1e-4 {
		s.volVal = vol
		s.lastSnapVol = vol
		s.volSliderInit = true
	}

	cf := snap.Settings.CrossfadeSec
	if cf < 0.5 {
		cf = 0.5
	} else if cf > 12 {
		cf = 12
	}
	cacheGB := float64(snap.Settings.CacheMaxBytes) / (1024 * 1024 * 1024)
	if cacheGB < 0.5 {
		cacheGB = 0.5
	} else if cacheGB > 32 {
		cacheGB = 32
	}
	if !s.playbackSlidersInit || math.Abs(cf-s.lastSnapCrossfade) > 1e-4 {
		s.crossfadeVal = cf
		s.lastSnapCrossfade = cf
	}
	if !s.playbackSlidersInit || math.Abs(cacheGB-s.lastSnapCacheGB) > 1e-4 {
		s.cacheGBVal = cacheGB
		s.lastSnapCacheGB = cacheGB
	}
	s.playbackSlidersInit = true
}

func (s *Shell) renderLibraryPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	tracks := snap.LibraryTracks
	folders := snap.Settings.LocalFolders
	var activeKey domain.TrackKey
	if snap.Playback.Current != nil {
		activeKey = snap.Playback.Current.Key
	}

	filter := snap.LibraryFilter
	meta := sectionMeta[domain.NavLibrary]
	hasFilter := filter.Active()
	hasPlayable := len(tracks) > 0 && filter.Issue != domain.IssueMissing
	if hasPlayable && filter.IncludeUnavailable {
		hasPlayable = slices.ContainsFunc(tracks, func(tr domain.Track) bool { return tr.Available })
	}
	m := tok.Metrics
	w, _ := c.Size()
	inset := m.PageInset(w)
	layout := m.TrackLayout(s.libraryCompact)
	titleWidth := snap.Settings.LibraryTitlePercent
	if titleWidth == 0 {
		titleWidth = 60
	}
	titleGrow, albumGrow := float32(titleWidth)/20, float32(100-titleWidth)/20
	mygoui.Column(c.Key("library-wrap")).
		Fill().
		Padding(m.SpaceSM, inset, m.SpaceMD, inset).
		AlignItems(mygoui.Stretch).
		Children(func() {
			mygoui.Column(c.Key("main-content-library")).
				Fill().
				MaxWidth(tok.Metrics.ContentMaxWidth).
				Gap(m.SpaceSM).
				AlignItems(mygoui.Stretch).
				Children(func() {
					mygoui.Row(c.Key("library-header-box")).Shrink(0).FillWidth().Gap(m.SpaceSM).AlignItems(mygoui.Center).Children(func() {
						mygoui.Text(c, meta.title).FontSize(m.FontTitle).FontWeight(600).TextColor(toColor(pal.textPrimary))
						if snap.LibraryBusy {
							mygoui.Text(c.Key("library-status"), "正在读取标签与封面…").FontSize(m.FontSM).TextColor(toColor(pal.accent))
						} else if snap.LibraryFiltering {
							mygoui.Text(c.Key("library-filtering"), "正在筛选…").FontSize(m.FontSM).TextColor(toColor(pal.accent))
						} else if len(tracks) > 0 {
							mygoui.Textf(c, "%d 首", len(tracks)).FontSize(m.FontSM).TextColor(toColor(pal.textMuted))
						}
						mygoui.Spacer(c)
						if len(tracks) > 0 {
							s.renderSegment(c, tok, pal, mp, "library-relaxed", "宽松", "宽松列表", !s.libraryCompact, func() { s.libraryCompact = false })
							s.renderSegment(c, tok, pal, mp, "library-compact", "紧凑", "紧凑列表", s.libraryCompact, func() { s.libraryCompact = true })
						}
					})
					showMissing := func() {
						if filter.Issue == domain.IssueMissing {
							return
						}
						s.renderChoiceChip(c, tok, pal, mp, "", "btn-lib-show-missing", "显示缺源", filter.IncludeUnavailable, func() {
							next := filter.Clone()
							next.IncludeUnavailable = !next.IncludeUnavailable
							s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
						})
					}
					if len(tracks) == 0 && !hasFilter && len(folders) == 0 && !snap.LibraryFiltering {
						s.renderEmptyLibraryHero(c, tok, pal, mp, snap)
						mygoui.Row(c.Key("library-empty-filters")).FillWidth().Justify(mygoui.Center).Children(showMissing)
						return
					}
					mygoui.Row(c.Key("library-toolbar")).
						Shrink(0).
						FillWidth().
						Gap(8).
						AlignItems(mygoui.Center).
						Wrap().
						Children(func() {
							var addFolder func()
							if !snap.LibraryBusy {
								addFolder = func() { s.dispatch(domain.Action{Kind: domain.ActionAddLocalFolder}) }
							}
							s.renderChoiceChip(c, tok, pal, mp, "", "btn-add-folder", "添加本地文件夹", true, addFolder)
							if len(folders) > 0 {
								rescanLabel := "重新扫描"
								var rescan func()
								if snap.LibraryBusy {
									rescanLabel = "扫描中…"
								} else {
									rescan = func() { s.dispatch(domain.Action{Kind: domain.ActionRescanLocal}) }
								}
								s.renderGhostButton(c, tok, pal, mp, "btn-rescan-local", rescanLabel, "重新扫描本地文件夹", rescan)
							}
							if hasPlayable {
								s.renderGhostButton(c, tok, pal, mp, "btn-play-all", "全部播放", "播放全部曲库曲目", func() {
									s.dispatch(domain.Action{Kind: domain.ActionPlayLibraryIndex, Index: 0})
								})
							}
							s.renderChoiceChip(c, tok, pal, mp, "", "btn-lib-liked-only", "只看红心", filter.LikedOnly, func() {
								next := filter.Clone()
								next.LikedOnly = !next.LikedOnly
								s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
							})
							showMissing()
							label := "曲库整理"
							if filter.Issue != "" || filter.Sort != "" {
								label = "整理中"
							}
							s.renderChoiceChip(c, tok, pal, mp, "", "library-organize", label, s.libraryOrganize, func() { s.libraryOrganize = !s.libraryOrganize })
							if filter.Album != "" {
								albumName := filter.Album
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-lib-album-filter", "专辑："+albumName, true, func() {
									next := filter.Clone()
									next.Album = ""
									s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
								})
							}
							if filter.Artist != "" {
								artistName := filter.Artist
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-lib-artist-filter", "艺人："+artistName, true, func() {
									next := filter.Clone()
									next.Artist = ""
									s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
								})
							}
							if len(snap.Tags.All) > 0 && len(tracks) > 0 {
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-lib-batch-tag", "批量打标", s.libraryBatchOpen, func() {
									s.libraryBatchOpen = !s.libraryBatchOpen
								})
							}
						})
					if len(folders) > 0 && !s.libraryOrganize {
						mygoui.Row(c.Key("library-folders")).
							Shrink(0).
							FillWidth().
							Wrap().
							Gap(8).
							Children(func() {
								for i, folder := range folders {
									target := folder
									base := folderBaseName(target)
									mygoui.Row(c.Key(fmt.Sprintf("folder-chip-%d", i))).
										Padding(4, 8, 4, 10).
										Gap(6).
										AlignItems(mygoui.Center).
										Radius(tok.Metrics.RadiusPill).
										Background(toColor(pal.controlBg)).
										Border(1, toColor(pal.controlBorder)).
										Children(func() {
											mygoui.Text(c, base).
												FontSize(tok.Metrics.FontXS).
												TextColor(toColor(pal.textSecondary)).
												NoWrap()
											rmKey := fmt.Sprintf("folder-rm-%d", i)
											armed := s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil)
											rmText := "×"
											rmAria := "移除文件夹 " + base
											if armed {
												rmText = "确认?"
												rmAria = "再次点击确认移除音乐文件夹 " + base
											}
											rm := mygoui.Box(c.Key(rmKey)).
												Padding(1, 5, 1, 5).
												Radius(tok.Metrics.RadiusPill).
												Cursor(mygoui.CursorPointer).
												Role(mygoui.RoleButton).
												Label(rmAria).
												Focusable().
												Disabled(snap.LibraryBusy)
											rmColor := pal.textMuted
											if armed || rm.Hovered() {
												rm.Background(toColor(pal.controlHoverBg))
												rmColor = tok.Colors.Danger
											}
											rm.OnClick(func() {
												if snap.LibraryBusy {
													return
												}
												if s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil) {
													s.confirmActionKey = ""
													s.confirmActionUntil = time.Time{}
													s.dispatch(domain.Action{Kind: domain.ActionRemoveLocalFolder, StringValue: target})
													return
												}
												s.confirmActionKey = rmKey
												s.confirmActionUntil = time.Now().Add(confirmActionWindow)
											})
											rm.Children(func() {
												mygoui.Text(c, rmText).FontSize(12).TextColor(toColor(rmColor))
											})
										})
								}
							})
					}

					if s.libraryOrganize {
						s.renderLibraryOrganizer(c, tok, pal, mp, snap, hasPlayable)
					}
					if s.libraryBatchOpen && len(snap.Tags.All) > 0 && len(tracks) > 0 {
						s.renderBatchTagStrip(c, tok, pal, mp, "lib-batch", snap.Tags.All, tracks)
					}

					if snap.InspectedKey != "" {
						for _, candidate := range tracks {
							if candidate.Key == snap.InspectedKey {
								s.renderTrackInspector(c, tok, pal, mp, snap, candidate)
								break
							}
						}
					}

					if len(tracks) == 0 {
						message := "没有找到音频文件，请检查文件夹或重新扫描。"
						if hasFilter {
							message = "没有符合当前筛选条件的歌曲。"
						}
						if !snap.LibraryBusy && !snap.LibraryFiltering {
							mygoui.Column(c.Key("library-empty")).Grow(1).FillWidth().Center().Gap(m.SpaceSM).Children(func() {
								mygoui.Text(c, message).FontSize(m.FontBody).TextColor(toColor(pal.textSecondary))
								if hasFilter {
									s.renderChoiceChip(c, tok, pal, mp, "", "library-reset", "清除筛选", true, func() {
										s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &domain.LibraryFilter{}})
									})
								}
							})
						}
						return
					}
					card := mygoui.Column(c.Key("library-list-card")).
						Grow(1).
						MinHeight(0).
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
						mygoui.Row(c.Key("library-table-head")).
							Shrink(0).
							FillWidth().
							Height(34).
							Padding(0, 26, 0, 16).
							Gap(12).
							AlignItems(mygoui.Center).
							Children(func() {
								mygoui.Box(c.Key("cover-space")).Width(layout.Cover).Shrink(0)
								mygoui.Text(c, "标题 / 艺人").Grow(titleGrow).MinWidth(0).FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textMuted))
								mygoui.Text(c, "专辑").Grow(albumGrow).MinWidth(0).FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textMuted))
								mygoui.Text(c, "时长").Width(layout.Time).Shrink(0).TextAlign(mygoui.End).FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textMuted))
								mygoui.Box(c).Width(layout.Actions).Shrink(0)
							})
						mygoui.Box(c).Shrink(0).FillWidth().Height(1).Background(toColor(pal.divider))

						s.syncLibraryWindow(snap)
						s.libraryList.Selected = &s.librarySelected
						s.libraryList.SelectionColor = toColor(pal.accentSoft)
						s.libraryList.SelectionTextColor = toColor(pal.textPrimary)
						s.libraryList.Label = func(i int) string {
							if i < 0 || i >= len(tracks) {
								return ""
							}
							return trackDisplayTitle(tracks[i])
						}
						mygoui.List(c.Key("library-list"), &s.libraryList, len(tracks)).
							Grow(1).
							MinHeight(0).
							FillWidth().
							ItemKey(func(i int) any {
								return tracks[i].Key
							}).
							Rows(func(r mygoui.ListRow) {
								rc := r.Context
								idx := r.Index
								tr := tracks[idx]
								title := trackDisplayTitle(tr)
								artist := tr.Artist
								if artist == "" {
									artist = "未知艺人"
								}
								album := tr.Album
								if album == "" {
									album = "—"
								}
								isCurrent := activeKey != "" && tr.Key == activeKey
								if r.Hovered() {
									s.noteTrackHover(tr)
								}

								rowBg := theme.Color{}
								switch {
								case r.Pressed():
									rowBg = pal.surfaceActive
								case r.Selected():
									// Outer List row already paints pal.accentSoft via ListState.SelectionColor.
								case isCurrent:
									rowBg = pal.accentSoft
								case r.Hovered():
									rowBg = pal.surfaceHover
								}

								menu := s.libraryTrackMenu(snap.DownloadByKey[tr.Key], tr, idx)
								row := mygoui.Row(rc.Key("track")).ContextMenu(menu).
									FillWidth().
									Height(layout.Row).
									Padding(0, 26, 0, 16).
									Gap(12).
									AlignItems(mygoui.Center).
									Background(toColor(rowBg))

								reveal := r.Hovered() || (r.Selected() && r.ListFocused()) || row.FocusWithin()
								row.Children(func() {
									if isCurrent {
										mygoui.Box(rc.Key("lib-active-bar")).
											Absolute().
											Left(4).
											Top((layout.Row - 24) / 2).
											Width(2.5).
											Height(24).
											Radius(tok.Metrics.RadiusPill).
											IgnoreInput(true).
											Background(toColor(pal.accent))
									}
									mainArea := mygoui.Row(rc.Key("lib-row-main")).
										Grow(5).
										Shrink(1).
										MinWidth(0).
										FillHeight().
										ClipX().
										Gap(12).
										AlignItems(mygoui.Center).
										Cursor(mygoui.CursorPointer)
									if mainArea.RowClicked() {
										if tr.Available {
											s.dispatch(domain.Action{Kind: domain.ActionPlayLibraryIndex, Index: idx})
										} else {
											cp := tr
											s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
										}
									}
									mainArea.Children(func() {
										coverImg := s.coverImage(tr.CoverRef)
										mygoui.Box(rc.Key("lib-cover")).
											Shrink(0).
											Width(layout.Cover).
											Height(layout.Cover).
											Radius(6).
											Clip().
											Background(toColor(pal.artworkBg)).
											Border(1, toColor(pal.controlBorder)).
											Center().
											Children(func() {
												if coverImg != nil {
													mygoui.Image(rc, coverImg).Fill().Fit(mygoui.Cover)
												} else {
													mygoui.Icon(rc.Key("music"), iconMusic).Width(m.FontBody).Height(m.FontBody).TextColor(toColor(pal.textMuted))
												}
											})

										mygoui.Column(rc).Grow(titleGrow).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
											titleColor := pal.textPrimary
											weight := 450
											if isCurrent {
												titleColor = pal.accent
												if tok.IsDark() && pal.hasWallpaper {
													titleColor = pal.textPrimary
												}
												weight = 600
											}
											titleEl := mygoui.Text(rc, title).
												FillWidth().
												SingleLine().
												FontSize(tok.Metrics.FontBody).
												FontWeight(weight).
												TextColor(toColor(titleColor))
											trackHint(rc, tok, titleEl, title, artist, album)
											s.renderTrackArtistLine(rc, tok, pal, tr, artist, "lib", idx)
										})

										if strings.TrimSpace(tr.Album) != "" {
											s.renderTrackAlbumCell(rc, tok, pal, tr, "lib", idx, albumGrow)
										} else {
											mygoui.Box(rc).Grow(albumGrow).Shrink(1).MinWidth(0).ClipX().Children(func() {
												mygoui.Text(rc, album).
													FillWidth().
													SingleLine().
													FontSize(tok.Metrics.FontSM).
													TextColor(toColor(pal.textSecondary))
											})
										}
									})

									mygoui.Text(rc, formatDurationMS(tr.DurationMS)).
										Shrink(0).
										Width(layout.Time).
										TextAlign(mygoui.End).
										FontSize(tok.Metrics.FontXS).
										TextColor(toColor(pal.textMuted))

									s.renderLibraryActions(rc, tok, pal, layout, tr, snap.TrackMeta[tr.Key].Liked, reveal, menu)
									mygoui.Box(rc).Absolute().Right(26).Bottom(0).Left(16).Height(1).IgnoreInput(true).Background(toColor(pal.divider))
								})
							})
					})
				})
		})
}

func (s *Shell) libraryTrackMenu(rec domain.DownloadRecord, tr domain.Track, index int) func(*mygoui.Menu) {
	return func(menu *mygoui.Menu) {
		if tr.Available {
			if menu.Item("播放").Chosen() {
				s.dispatch(domain.Action{Kind: domain.ActionPlayLibraryIndex, Index: index})
			}
			if menu.Item("下一首播放").Chosen() {
				s.dispatch(domain.Action{Kind: domain.ActionPlayNext, Track: &tr})
			}
			if menu.Item("加入队列").Chosen() {
				s.dispatch(domain.Action{Kind: domain.ActionEnqueueTrack, Track: &tr})
			}
		} else if menu.Item("缺源换源").Chosen() {
			s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &tr})
		}
		menu.Separator()
		if tr.Available {
			if menu.Item("更换封面并锁定…").Chosen() {
				s.dispatch(domain.Action{Kind: domain.ActionReplaceCover, Track: &tr})
			}
			if strings.HasPrefix(tr.CoverRef, domain.LockedCoverPrefix) {
				if menu.Item("解除锁定，恢复自动封面").Chosen() {
					s.dispatch(domain.Action{Kind: domain.ActionUnlockCover, Track: &tr})
				}
			} else if tr.CoverRef != "" && menu.Item("锁定当前封面").Chosen() {
				s.dispatch(domain.Action{Kind: domain.ActionLockCover, Track: &tr})
			}
			menu.Separator()
		}
		if menu.Item("曲目详情").Chosen() {
			s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: tr.Key})
		}
		if _, _, label, action := trackDownloadAction(rec, tr); label != "" && menu.Item(label).Chosen() {
			s.dispatch(action)
		}
	}
}

// Reserve the same three slots in every state so hover never shifts the columns.
func (s *Shell) renderLibraryActions(c *mygoui.Context, tok theme.Tokens, pal uiPalette, l theme.TrackLayout, tr domain.Track, liked, reveal bool, menu func(*mygoui.Menu)) {
	title := trackDisplayTitle(tr)
	button := func(key, label string) mygoui.Element {
		return mygoui.Box(c.Key(key)).Width(l.Button).Height(l.Button).Center().Radius(tok.Metrics.RadiusSM).Cursor(mygoui.CursorPointer).Role(mygoui.RoleButton).Label(label + " " + title).Tooltip(label).Focusable()
	}
	mygoui.Row(c.Key("lib-row-actions")).Shrink(0).Width(l.Actions).Justify(mygoui.End).AlignItems(mygoui.Center).Children(func() {
		heart, col := iconHeart, pal.textMuted
		if liked {
			heart, col = iconHeartFilled, pal.accent
		}
		button("like", "切换红心").OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &tr, BoolValue: !liked}) }).Children(func() {
			mygoui.Icon(c, heart).Width(tok.Metrics.FontBody).Height(tok.Metrics.FontBody).TextColor(toColor(col))
		})
		if !tr.Available {
			button("relink", "缺源换源").OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &tr}) }).Children(func() {
				mygoui.Text(c, "缺源").FontSize(tok.Metrics.FontXS).TextColor(toColor(tok.Colors.Danger)).NoWrap()
			})
		} else if reveal {
			button("next", "下一首播放").OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionPlayNext, Track: &tr}) }).Children(func() {
				mygoui.Icon(c, iconNext).Width(tok.Metrics.FontBody).Height(tok.Metrics.FontBody).TextColor(toColor(pal.textSecondary))
			})
		} else {
			mygoui.Box(c.Key("next-space")).Width(l.Button)
		}
		if reveal {
			button("more", "更多操作").Menu(menu).Children(func() {
				mygoui.Text(c, "···").NoWrap().FontWeight(600).FontSize(tok.Metrics.FontHeading).TextColor(toColor(pal.textSecondary))
			})
		} else {
			mygoui.Box(c.Key("more-space")).Width(l.Button)
		}
	})
}

func (s *Shell) renderProgressBar(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, handle *mygoui.Handle, key, label string, pb domain.PlaybackSnapshot, hitHeight, railHeight float32, alignTop, showLoop bool) {
	dur := pb.DurationMS
	playedRatio := float32(0)
	if dur > 0 {
		playedRatio = float32(min(max(float64(pb.PositionMS)/float64(dur), 0), 1))
	}
	bufRatio := float32(min(max(pb.BufferedRatio, 0), 1))
	if bufRatio < playedRatio {
		bufRatio = playedRatio
	}
	var loopStartRatio, loopEndRatio float32
	hasLoopA := showLoop && dur > 0 && pb.LoopASet
	hasLoopSpan := showLoop && dur > 0 && pb.LoopActive && pb.LoopEndMS > pb.LoopStartMS
	if hasLoopA || hasLoopSpan {
		loopStartRatio = float32(min(max(float64(pb.LoopStartMS)/float64(dur), 0), 1))
		loopEndRatio = float32(min(max(float64(pb.LoopEndMS)/float64(dur), 0), 1))
	}

	bar := mygoui.Box(c.Key(key)).
		Bind(handle).
		FillWidth().
		Height(hitHeight).
		Role(mygoui.RoleButton).
		Label(label)
	if dur > 0 {
		bar.Cursor(mygoui.CursorPointer)
	}
	px, _, over := bar.PointerPosition()
	pressed := bar.Pressed() && dur > 0
	bounds := handle.Bounds(c)
	canSeek := dur > 0 && over && bounds.W > 0
	var targetMS int64
	if canSeek {
		ratio := min(max(float64(px)/float64(bounds.W), 0), 1)
		targetMS = int64(math.Round(ratio * float64(dur)))
	}
	if dur > 0 {
		bar.OnClick(func() {
			if canSeek {
				s.dispatch(domain.Action{Kind: domain.ActionSeekMS, Int64Value: targetMS})
			}
		})
	}

	hovered := over && dur > 0
	targetRail := railHeight
	if hovered || pressed {
		targetRail = railHeight + 1.8
	}
	targetKnob := float32(0)
	if !alignTop {
		if pressed {
			targetKnob = 1.25
		} else if hovered {
			targetKnob = 1.0
		} else {
			targetKnob = 0.62
		}
	}
	effectiveRail := targetRail
	knobScale := targetKnob
	if !mp.reduced {
		effectiveRail = bar.AnimateTo("rail", targetRail, mp.hoverPose)
		knobScale = bar.AnimateTo("knob", targetKnob, mp.pressPose)
	}
	railCol := toColor(pal.trackRail)
	bufCol := toColor(pal.trackBuffer)
	fillCol := toColor(pal.trackFill)
	loopCol := toColor(pal.accent.WithAlpha(0.34))
	markerCol := toColor(pal.accent)
	hoverX := px
	if canSeek {
		m := tok.Metrics
		preview := formatDurationMS(targetMS)
		width := min(bounds.W, m.FontSM*7)
		if pb.BufferedRatio > 0 && pb.BufferedRatio < 1 && bounds.W >= m.FontXS*11 {
			preview += fmt.Sprintf("  ·  缓存 %.0f%%", pb.BufferedRatio*100)
			width = min(bounds.W, m.FontSM*13)
		}
		bottom := hitHeight + m.SpaceXS
		if handle == &s.barProgressHandle {
			// The bottom bar stacks its transport buttons above the rail.
			bottom = m.PlayerBarHeight
		}
		bar.Children(func() {
			mygoui.Box(c.Key("seek-preview")).Absolute().IgnoreInput(true).ZIndex(5).Bottom(bottom).Left(min(max(px-width/2, 0), bounds.W-width)).Width(width).Center().Padding(m.SpaceXS).Background(toColor(pal.drawerBg)).Border(1, toColor(pal.border)).Radius(m.RadiusSM).Children(func() {
				mygoui.Text(c, preview).SingleLine().FontSize(m.FontXS).TextColor(toColor(pal.textPrimary))
			})
		})
	}

	bar.Draw(func(p *mygoui.Painter, r mygoui.Rect) {
		if r.W <= 0 {
			return
		}
		ry := r.Y + (r.H-effectiveRail)/2
		if alignTop {
			ry = r.Y
		}
		rad := effectiveRail / 2
		p.Fill(mygoui.Rect{X: r.X, Y: ry, W: r.W, H: effectiveRail}, railCol, rad)
		if bufRatio > 0 {
			p.Fill(mygoui.Rect{X: r.X, Y: ry, W: r.W * bufRatio, H: effectiveRail}, bufCol, rad)
		}
		if hasLoopSpan {
			lx := r.X + r.W*loopStartRatio
			lw := max(r.W*(loopEndRatio-loopStartRatio), 2)
			p.Fill(mygoui.Rect{X: lx, Y: ry, W: lw, H: effectiveRail}, loopCol, rad)
		}
		if playedRatio > 0 {
			p.Fill(mygoui.Rect{X: r.X, Y: ry, W: r.W * playedRatio, H: effectiveRail}, fillCol, rad)
		}
		if hasLoopA || hasLoopSpan {
			ax := r.X + r.W*loopStartRatio
			p.Fill(mygoui.Rect{X: ax - 1, Y: ry - 2.5, W: 2, H: effectiveRail + 5}, markerCol, 1)
		}
		if hasLoopSpan {
			bx := r.X + r.W*loopEndRatio
			p.Fill(mygoui.Rect{X: bx - 1, Y: ry - 2.5, W: 2, H: effectiveRail + 5}, markerCol, 1)
		}
		if knobScale > 0.04 && !alignTop {
			kx := r.X + r.W*playedRatio
			if hovered {
				kx = r.X + min(max(hoverX, 0), r.W)
			}
			ks := (effectiveRail + 5.5) * knobScale
			p.Fill(mygoui.Rect{X: kx - ks/2, Y: ry + (effectiveRail-ks)/2, W: ks, H: ks}, fillCol, ks/2)
		}
	})
}

func (s *Shell) renderTransportControls(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, prefix, labelPrefix string, pb domain.PlaybackSnapshot, circleSize float32) {
	isPlaying := pb.Status == domain.PlaybackPlaying
	isLoading := pb.Status == domain.PlaybackLoading
	isCompactBar := prefix == "bar"
	mini := prefix == "mini"
	hasTrack := pb.Current != nil

	playIcon := iconPlay
	playStateKey := "paused"
	playLabel := labelPrefix + "播放"
	if !hasTrack {
		playLabel = "暂无曲目可播放"
	} else if isLoading {
		playIcon = iconLoader
		playStateKey = "loading"
		playLabel = labelPrefix + "暂停"
	} else if isPlaying {
		playIcon = iconPause
		playStateKey = "playing"
		playLabel = labelPrefix + "暂停"
	}

	repeatIcon := iconRepeat
	repeatStateKey := "off"
	repeatActive := pb.RepeatMode != domain.RepeatOff
	if pb.RepeatMode == domain.RepeatOne {
		repeatIcon = iconRepeat1
		repeatStateKey = "one"
	} else if pb.RepeatMode == domain.RepeatAll {
		repeatStateKey = "all"
	}

	var prev, next func()
	if hasTrack {
		prev = func() { s.dispatch(domain.Action{Kind: domain.ActionPrevTrack}) }
		if !mini || pb.CanSkip {
			next = func() { s.dispatch(domain.Action{Kind: domain.ActionNextTrack}) }
		}
	}
	gap := tok.Metrics.FontBody
	if mini {
		gap = min(tok.Metrics.SpaceXS, 6)
	} else if w, _ := c.Size(); isCompactBar && tok.Metrics.NarrowPane(w) {
		gap = tok.Metrics.SpaceXS
	}
	mygoui.Row(c.Key(prefix + "-transport")).Shrink(0).Gap(gap).AlignItems(mygoui.Center).Children(func() {
		if !mini {
			s.renderSVGIconButton(c, tok, pal, mp, prefix+"-shuffle", iconShuffle, labelPrefix+"随机播放", 30, 15, pb.Shuffle, func() {
				s.dispatch(domain.Action{Kind: domain.ActionToggleShuffle})
			})
		}
		s.renderTransportSkipButton(c, pal, mp, prefix+"-prev", iconPrev, labelPrefix+"上一首", -1, prev)

		playBtn := mygoui.Box(c.Key(prefix + "-play-circle")).
			Width(circleSize).
			Height(circleSize).
			Radius(tok.Metrics.RadiusPill).
			Cursor(mygoui.CursorPointer).
			Role(mygoui.RoleButton).
			Label(playLabel).
			Focusable().
			Center().
			Disabled(!hasTrack)
		playHovered := playBtn.Hovered()
		playPressed := playBtn.Pressed()
		circleBg := theme.Color{}
		circleBorder := theme.Color{}
		if !isCompactBar {
			circleBg = pal.controlBg
			circleBorder = pal.borderStrong
			if isPlaying {
				circleBg = pal.accentSoft
				circleBorder = pal.accentBorder
			}
		}
		if playPressed {
			circleBg = pal.surfaceActive
		} else if playHovered {
			circleBg = pal.surfaceHover
			if !isCompactBar {
				circleBorder = pal.accentBorder
			}
		}
		playBtn.
			Background(toColor(circleBg)).
			Border(1, toColor(circleBorder)).
			Transition(mp.hoverColors)
		applyButtonPose(playBtn, mp, playHovered, playPressed, mygoui.Pose{Scale: 1.09}, mygoui.Pose{Scale: 0.90})
		if hasTrack {
			playBtn.OnClick(func() {
				s.dispatch(domain.Action{Kind: domain.ActionTogglePlayPause})
			})
		}
		playBtn.Children(func() {
			mygoui.Box(c.Key(prefix + "-play-glyph-stage")).
				Width(22).
				Height(22).
				Clip().
				ChildExit(mp.glyphExit).
				Children(func() {
					slot := mygoui.Box(c.Key(prefix + "-play-glyph-" + playStateKey)).
						Absolute().
						Fill().
						Center().
						Transition(mp.glyphSwap)
					if playStateKey == "paused" {
						slot.Padding(0, 0, 0, 1.5)
					}
					slot.Children(func() {
						size := float32(19)
						if !isCompactBar {
							size = 21
						}
						glyphColor := pal.textPrimary
						if !isCompactBar && isPlaying && !tok.IsDark() {
							glyphColor = pal.accent
						}
						ico := mygoui.Icon(c, playIcon).Width(size).Height(size)
						ico.TextColor(ico.AnimateColor("fg", toColor(glyphColor), mp.hoverColor))
						if isLoading && !mp.reduced && !c.WindowHidden() {
							ico.Rotate(ico.Loop("spin", 900_000_000, mygoui.Linear) * 360)
						}
					})
				})
		})

		s.renderTransportSkipButton(c, pal, mp, prefix+"-next", iconNext, labelPrefix+"下一首", 1, next)
		if mini {
			return
		}
		s.renderSwapSVGButton(c, tok, pal, mp, prefix+"-repeat", repeatIcon, repeatStateKey, labelPrefix+"循环模式", 30, 15, repeatActive, func() {
			s.dispatch(domain.Action{Kind: domain.ActionCycleRepeat})
		})
	})
}

func (s *Shell) renderTransportSkipButton(c *mygoui.Context, pal uiPalette, mp motionProfile, key string, svg *mygoui.SVG, label string, dir float32, onClick func()) {
	btn := mygoui.Box(c.Key(key)).
		Width(32).
		Height(32).
		Radius(999).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable().
		Center()
	if onClick == nil {
		btn.Disabled(true)
	}
	hovered := btn.Hovered()
	pressed := btn.Pressed()
	bg := mygoui.Transparent
	fg := pal.textPrimary
	if onClick == nil {
		fg = pal.textMuted
	}
	if pressed {
		bg = toColor(pal.surfaceActive)
	} else if hovered {
		bg = toColor(pal.surfaceHover)
	}
	btn.Background(bg).Transition(mp.hoverColors)
	if onClick != nil {
		btn.OnClick(onClick)
	}
	applyButtonPose(btn, mp, hovered, pressed, mygoui.Pose{Scale: 1.07}, mygoui.Pose{Scale: 0.88})
	btn.Children(func() {
		ico := mygoui.Icon(c.Key(key+"-ico"), svg).Width(16).Height(16)
		ico.TextColor(ico.AnimateColor("fg", toColor(fg), mp.hoverColor))
		if !mp.reduced {
			pose := mygoui.Pose{}
			anim := mp.nudgePose
			if pressed {
				pose = mygoui.Pose{X: 3.4 * dir, Scale: 0.94}
			} else if hovered {
				pose = mygoui.Pose{X: 1.2 * dir}
				anim = mp.hoverPose
			}
			ico.AnimatePose(pose, anim)
		}
	})
}

func (s *Shell) renderSVGIconButton(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key string, svg *mygoui.SVG, label string, boxSize, iconSize float32, active bool, onClick func()) {
	btn := mygoui.Box(c.Key(key)).
		Width(boxSize).
		Height(boxSize).
		Radius(tok.Metrics.RadiusSM).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable().
		Center()
	hovered := btn.Hovered()
	pressed := btn.Pressed()
	bg := mygoui.Transparent
	fg := pal.textMuted
	if active {
		fg = pal.accent
		if tok.IsDark() {
			fg = pal.textPrimary
		}
		bg = toColor(pal.accentSoft)
	}
	if pressed {
		bg = toColor(pal.surfaceActive)
		fg = pal.textPrimary
	} else if hovered && !active {
		bg = toColor(pal.surfaceHover)
		fg = pal.textPrimary
	}
	btn.Background(bg).Transition(mp.hoverColors).OnClick(onClick)
	applyButtonPose(btn, mp, hovered, pressed, mygoui.Pose{Scale: 1.06}, mygoui.Pose{Scale: 0.90})
	btn.Children(func() {
		ico := mygoui.Icon(c.Key(key+"-ico"), svg).Width(iconSize).Height(iconSize)
		ico.TextColor(ico.AnimateColor("fg", toColor(fg), mp.hoverColor))
	})
}

func (s *Shell) renderSwapSVGButton(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key string, svg *mygoui.SVG, stateKey, label string, boxSize, iconSize float32, active bool, onClick func()) {
	btn := mygoui.Box(c.Key(key)).
		Width(boxSize).
		Height(boxSize).
		Radius(tok.Metrics.RadiusSM).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable().
		Center()
	hovered := btn.Hovered()
	pressed := btn.Pressed()
	bg := mygoui.Transparent
	fg := pal.textMuted
	if active {
		fg = pal.accent
		if tok.IsDark() {
			fg = pal.textPrimary
		}
		bg = toColor(pal.accentSoft)
	}
	if pressed {
		bg = toColor(pal.surfaceActive)
		fg = pal.textPrimary
	} else if hovered && !active {
		bg = toColor(pal.surfaceHover)
		fg = pal.textPrimary
	}
	btn.Background(bg).Transition(mp.hoverColors).OnClick(onClick)
	applyButtonPose(btn, mp, hovered, pressed, mygoui.Pose{Scale: 1.06}, mygoui.Pose{Scale: 0.90})
	btn.Children(func() {
		mygoui.Box(c.Key(key + "-stage")).
			Width(iconSize + 4).
			Height(iconSize + 4).
			Clip().
			ChildExit(mp.glyphExit).
			Children(func() {
				mygoui.Box(c.Key(key + "-s-" + stateKey)).
					Absolute().
					Fill().
					Center().
					Transition(mp.glyphSwap).
					Children(func() {
						ico := mygoui.Icon(c, svg).Width(iconSize).Height(iconSize)
						ico.TextColor(ico.AnimateColor("fg", toColor(fg), mp.hoverColor))
					})
			})
	})
}

func formatCompactDurationMS(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	totalSec := ms / 1000
	mins := totalSec / 60
	secs := totalSec % 60
	return fmt.Sprintf("%d:%02d", mins, secs)
}

func (s *Shell) renderPlayerBar(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	w, _ := c.Size()
	layout := tok.Metrics.PlayerLayout(w)
	pb := snap.Playback
	hasTrack := pb.Current != nil
	title := "未在播放"
	subtitle := ""
	var coverImg mygoui.ImageSource
	if hasTrack {
		title = trackDisplayTitle(*pb.Current)
		subtitle = fallbackText(pb.Current.Artist, "本地音频")
		coverImg = s.coverImage(pb.Current.CoverRef)
	}

	barBg := pal.paneBg
	if pal.hasWallpaper {
		barBg = pal.playerBarBg
	}
	bar := mygoui.Column(c.Key("player-bar")).
		Shrink(0).
		FillWidth().
		Height(tok.Metrics.PlayerBarHeight).
		Background(toColor(barBg)).
		Transition(mp.surfaceColors).
		AlignItems(mygoui.Stretch)
	bar.Children(func() {
		if !pal.hasWallpaper {
			mygoui.Box(c).Shrink(0).FillWidth().Height(1).Background(toColor(pal.divider))
		}

		mygoui.Row(c.Key("player-bar-inner")).
			Grow(1).
			FillWidth().
			Padding(tok.Metrics.SpaceXS, layout.Inset, tok.Metrics.SpaceXS, layout.Inset).
			Gap(layout.Gap).
			AlignItems(mygoui.Center).
			Children(func() {
				// Left: rounded square artwork + single-line track caption (opens Now Playing overlay).
				mygoui.Box(c.Key("player-bar-left")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					trackTrigger := mygoui.Row(c.Key("open-now-playing")).
						Bind(&s.openOverlayHandle).
						FillWidth().MaxWidth(280).Tooltip(title).
						MinWidth(0).
						Gap(layout.Gap).
						AlignItems(mygoui.Center).
						Padding(5, 8, 5, 6).
						Radius(tok.Metrics.RadiusSM).
						ClipX().
						Cursor(mygoui.CursorPointer).
						Role(mygoui.RoleButton).
						Label("展开正在播放").
						Focusable()
					hovered := trackTrigger.Hovered()
					pressed := trackTrigger.Pressed()
					triggerBg := mygoui.Transparent
					if pressed {
						triggerBg = toColor(pal.surfaceActive)
					} else if hovered {
						triggerBg = toColor(pal.surfaceHover)
					}
					trackTrigger.Background(triggerBg).Transition(mp.hoverColors)
					applyButtonPose(trackTrigger, mp, hovered, pressed, mygoui.Pose{}, mygoui.Pose{Scale: 0.985})
					trackTrigger.OnClick(func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: true})
					})
					trackTrigger.Children(func() {
						cover := mygoui.Box(c.Key("cover-placeholder")).
							Shrink(0).
							Width(layout.Artwork).
							Height(layout.Artwork).
							Radius(9).
							Clip().
							Background(toColor(pal.artworkBg)).
							Border(1, toColor(pal.controlBorder)).
							Center().
							Transition(mp.surfaceColors)
						applyButtonPose(cover, mp, hovered, pressed, mygoui.Pose{Y: -1, Scale: 1.04}, mygoui.Pose{Scale: 0.95})
						cover.Children(func() {
							if coverImg != nil {
								mygoui.Image(c, coverImg).Fill().Fit(mygoui.Cover)
							} else {
								mygoui.Icon(c, iconMusic).Width(18).Height(18).TextColor(toColor(pal.textMuted.WithAlpha(0.75)))
							}
						})
						mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
							titleCol := pal.textMuted
							weight := 400
							if hasTrack {
								titleCol = pal.textPrimary
								weight = 500
							}
							t := mygoui.Text(c, title).
								FillWidth().
								SingleLine().
								FontSize(tok.Metrics.FontSM).
								FontWeight(weight).
								TextColor(toColor(titleCol))
							applyBackdropTextShadow(t, pal, 5)
							if subtitle != "" {
								sub := mygoui.Text(c, subtitle).
									FillWidth().
									SingleLine().
									FontSize(tok.Metrics.FontXS).
									TextColor(toColor(pal.textMuted))
								applyBackdropTextShadow(sub, pal, 4)
							}
						})
					})
				})

				// Center: stacked monochrome SVG transport buttons directly over the flanked progress rail.
				mygoui.Column(c.Key("player-bar-center")).
					Width(layout.Transport).
					Shrink(1).
					MinWidth(0).
					AlignItems(mygoui.Center).
					Justify(mygoui.Center).
					Gap(2).
					Children(func() {
						s.renderTransportControls(c, tok, pal, mp, "bar", "", pb, 36)
						mygoui.Row(c.Key("player-bar-scrubber")).
							FillWidth().
							Gap(10).
							AlignItems(mygoui.Center).
							Children(func() {
								mygoui.Text(c, formatCompactDurationMS(pb.PositionMS)).
									Shrink(0).
									Width(34).
									TextAlign(mygoui.End).
									FontSize(11).
									TextColor(toColor(pal.textMuted)).
									NoWrap()
								mygoui.Box(c).Grow(1).MinWidth(60).Children(func() {
									s.renderProgressBar(c, tok, pal, mp, &s.barProgressHandle, "progress-rail", "播放进度", pb, 16, 3.5, false, false)
								})
								mygoui.Text(c, formatCompactDurationMS(pb.DurationMS)).
									Shrink(0).
									Width(34).
									FontSize(11).
									TextColor(toColor(pal.textMuted)).
									NoWrap()
							})
					})

				// Right: quiet SVG utility controls (Now Playing / lyrics, Queue drawer, Mute + compact slider).
				mygoui.Row(c.Key("player-bar-actions")).
					Grow(1).
					Shrink(1).
					MinWidth(0).
					Justify(mygoui.End).
					AlignItems(mygoui.Center).
					Gap(tok.Metrics.SpaceXS / 2).
					Children(func() {
						s.renderSVGIconButton(c, tok, pal, mp, "btn-toggle-float-lyrics", iconFloatLyrics, "切换桌面悬浮歌词", layout.Button, 16, snap.Settings.LyricOverlayVisible, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleLyricOverlay})
						})
						s.renderSVGIconButton(c, tok, pal, mp, "btn-expand-np", iconLyrics, "打开播放页", layout.Button, 16, snap.NowPlayingOpen, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleNowPlaying})
						})
						s.renderSVGIconButton(c, tok, pal, mp, "btn-toggle-queue", iconQueue, "切换播放队列", layout.Button, 16, snap.QueueOpen, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleQueueDrawer})
						})
						volIcon := iconVolume
						volKey := "on"
						muteLabel := "静音"
						if pb.Muted {
							volIcon = iconVolumeMute
							volKey = "muted"
							muteLabel = "取消静音"
						}
						s.renderSwapSVGButton(c, tok, pal, mp, "btn-mute", volIcon, volKey, muteLabel, layout.Button, 16, pb.Muted, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleMute})
						})
						mygoui.Slider(c.Key("slider-volume"), &s.volVal, 0, 1).
							Step(0.01).
							MinWidth(0).Width(layout.Volume).
							Label("音量").
							OnChange(func() {
								val := math.Round(s.volVal*100) / 100
								s.lastSnapVol = val
								s.dispatch(domain.Action{Kind: domain.ActionSetVolume, FloatValue: val})
							})
					})
			})
	})
}

type queueRowKey struct {
	key domain.TrackKey
	occ int
}

func (s *Shell) renderQueueDrawer(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	queue := snap.Playback.Queue
	curIdx := snap.Playback.QueueIndex
	bar := c.TitleBar()
	topPad := max(bar.Bottom, 18) + tok.Metrics.SpaceSM

	rowKeys := make([]queueRowKey, len(queue))
	seen := make(map[domain.TrackKey]int, len(queue))
	for i, tr := range queue {
		seen[tr.Key]++
		rowKeys[i] = queueRowKey{key: tr.Key, occ: seen[tr.Key]}
	}

	// The queue drawer sits below the full-window overlays; while one is open it
	// must not keep stealing pointer or Tab focus through the scrim above it.
	coveredByModal := snap.NowPlayingOpen || snap.CommandPaletteOpen || snap.Relink != nil

	mygoui.Box(c.Key("queue-scrim")).
		Absolute().
		Top(0).
		Right(0).
		Bottom(tok.Metrics.PlayerBarHeight).
		Left(0).
		ZIndex(11).
		Hidden(snap.NowPlayingOpen).
		IgnoreInput(coveredByModal).
		OnClick(func() {
			s.dispatch(domain.Action{Kind: domain.ActionSetQueueDrawerOpen, BoolValue: false})
		})

	mygoui.Column(c.Key("queue-drawer")).
		Absolute().
		Top(0).
		Right(0).
		Bottom(tok.Metrics.PlayerBarHeight).
		Width(340).
		ZIndex(12).
		Hidden(snap.NowPlayingOpen).
		IgnoreInput(coveredByModal).
		Background(toColor(pal.drawerBg)).
		Shadow(-6, 0, 24, 0, toColor(tok.Colors.GlassShadow)).
		Transition(mp.queueDrawer).
		AlignItems(mygoui.Stretch).
		Children(func() {
			mygoui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Width(1).IgnoreInput(true).Background(toColor(pal.border))
			mygoui.Row(c.Key("queue-drawer-head")).
				Shrink(0).
				FillWidth().
				Padding(topPad, 16, 14, 20).
				Gap(8).
				AlignItems(mygoui.Center).
				Children(func() {
					mygoui.Column(c).Grow(1).Gap(2).Children(func() {
						mygoui.Text(c, "播放队列").
							FontSize(tok.Metrics.FontBody).
							FontWeight(600).
							TextColor(toColor(pal.textPrimary))
						mygoui.Textf(c, "%d 首曲目", len(queue)).
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textMuted))
					})
					if len(queue) > 0 {
						s.renderConfirmDangerButton(c, tok, pal, mp, "btn-clear-queue", "清空", "确认清空？", "清空播放队列", func() {
							s.dispatch(domain.Action{Kind: domain.ActionClearQueue})
						})
					}
					s.renderGhostButton(c, tok, pal, mp, "btn-close-queue", "收起", "关闭播放队列", func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetQueueDrawerOpen, BoolValue: false})
					})
				})
			mygoui.Box(c).Shrink(0).FillWidth().Height(1).Background(toColor(pal.divider))

			s.renderQueueTools(c, tok, pal, mp, snap.Playback)
			if len(queue) == 0 {
				mygoui.Column(c.Key("queue-empty")).Grow(1).FillWidth().Center().Gap(6).Padding(24, 24, 24, 24).Children(func() {
					mygoui.Text(c, "队列为空").FontSize(tok.Metrics.FontBody).TextColor(toColor(pal.textSecondary))
					mygoui.Text(c, "从“全部曲库”点击曲目即可开始播放。").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				})
				return
			}

			s.queueList.Label = func(i int) string {
				if i < 0 || i >= len(queue) {
					return ""
				}
				return "队列 " + trackDisplayTitle(queue[i])
			}
			mygoui.List(c.Key("queue-list"), &s.queueList, len(queue)).
				Grow(1).
				MinHeight(0).
				FillWidth().
				ItemKey(func(i int) any {
					return rowKeys[i]
				}).
				Rows(func(r mygoui.ListRow) {
					rc := r.Context
					idx := r.Index
					tr := queue[idx]
					title := trackDisplayTitle(tr)
					artist := tr.Artist
					if artist == "" {
						artist = "未知艺人"
					}
					isCurrent := idx == curIdx
					if r.Hovered() {
						s.noteTrackHover(tr)
					}

					rowBg := theme.Color{}
					switch {
					case r.Pressed():
						rowBg = pal.surfaceActive
					case isCurrent:
						rowBg = pal.accentSoft
					case r.Hovered():
						rowBg = pal.surfaceHover
					}

					mygoui.Row(rc).
						FillWidth().
						Height(50).
						Padding(0, 24, 0, 18).
						Gap(8).
						AlignItems(mygoui.Center).
						Background(toColor(rowBg)).
						Children(func() {
							if isCurrent {
								mygoui.Box(rc.Key("queue-active-bar")).
									Absolute().
									Left(4).
									Top(14).
									Width(2.5).
									Height(22).
									Radius(tok.Metrics.RadiusPill).
									IgnoreInput(true).
									Background(toColor(pal.accent))
							}
							info := mygoui.Column(rc.Key("queue-row-main")).
								Grow(1).
								Shrink(1).
								MinWidth(0).
								FillHeight().
								Justify(mygoui.Center).
								ClipX().
								Gap(2).
								Cursor(mygoui.CursorPointer)
							if info.RowClicked() {
								s.dispatch(domain.Action{Kind: domain.ActionPlayQueueIndex, Index: idx})
							}
							info.AlignItems(mygoui.Stretch).Children(func() {
								titleColor := pal.textPrimary
								if !snap.Playback.Shuffle && idx < curIdx {
									titleColor = pal.textMuted
								}
								weight := 450
								if isCurrent {
									titleColor = pal.accent
									weight = 600
								}
								mygoui.Text(rc, title).
									FillWidth().
									SingleLine().
									FontSize(tok.Metrics.FontSM).
									FontWeight(weight).
									TextColor(toColor(titleColor))
								s.renderTrackMetaLine(rc, tok, pal, tr, artist, "queue", idx)
							})

							if s.queueTool == "sort" {
								for _, delta := range []int{-1, 1} {
									dest := idx + delta
									arrow, action := "↑", "上移"
									if delta > 0 {
										arrow, action = "↓", "下移"
									}
									var move func()
									if dest >= 0 && dest < len(queue) {
										move = func() {
											s.dispatch(domain.Action{Kind: domain.ActionMoveQueue, Index: idx, SecondaryID: int64(dest), TrackKey: tr.Key})
										}
									}
									s.renderGhostButton(rc, tok, pal, mp, fmt.Sprintf("queue-move-%d", delta), arrow, action+" "+title, move)
								}
								return
							}
							rmKey := fmt.Sprintf("queue-rm-%s-%d", tr.Key, idx)
							armed := s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil)
							rmText := "×"
							rmAria := fmt.Sprintf("从队列移除 %s", title)
							if armed {
								rmText = "确认?"
								rmAria = fmt.Sprintf("再次点击确认从队列移除 %s", title)
							}
							rm := mygoui.Box(rc.Key("queue-rm")).
								Shrink(0).
								Padding(4, 7, 4, 7).
								Radius(tok.Metrics.RadiusSM).
								Cursor(mygoui.CursorPointer).
								Role(mygoui.RoleButton).
								Label(rmAria).
								Focusable()
							if armed {
								rm.Background(toColor(pal.controlHoverBg))
							}
							rm.OnClick(func() {
								if s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil) {
									s.confirmActionKey = ""
									s.confirmActionUntil = time.Time{}
									s.dispatch(domain.Action{Kind: domain.ActionRemoveQueueIndex, Index: idx})
									return
								}
								s.confirmActionKey = rmKey
								s.confirmActionUntil = time.Now().Add(confirmActionWindow)
							})
							rm.Children(func() {
								mygoui.Text(rc, rmText).FontSize(13).TextColor(toColor(pal.textMuted))
							})
							mygoui.Box(rc).Absolute().Right(24).Bottom(0).Left(18).Height(1).IgnoreInput(true).Background(toColor(pal.divider))
						})
				})
		})
}

func (s *Shell) renderPlaybackSettingsCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	cfOn := snap.Settings.CrossfadeEnabled
	cfLabel := "已关闭"
	if cfOn {
		cfLabel = "已开启"
	}
	decoderInfo := "支持 WAV、FLAC、MP3、Ogg Vorbis 与 MP4 音频。"
	if snap.Playback.AACSupported {
		decoderInfo = "支持 WAV、FLAC、MP3、Ogg Vorbis、MP4 与 AAC-LC 音频。"
	}

	s.renderSettingsCard(c, tok, pal, mp, "settings-playback", "播放选项", func() {
		s.renderSettingRow(c, tok, pal, "row-mini-player", "切歌小窗", "新歌开始播放时显示 5 秒，或常驻桌面。拖动封面或曲名可移动小窗。", func() {
			mygoui.Row(c.Key("mini-player-modes")).Gap(tok.Metrics.SpaceXS).Children(func() {
				for _, option := range []struct {
					label string
					mode  domain.MiniPlayerMode
				}{
					{"关闭", domain.MiniPlayerOff}, {"切歌时显示", domain.MiniPlayerAuto}, {"常驻", domain.MiniPlayerPinned},
				} {
					s.renderChoiceChip(c, tok, pal, mp, "mini-player", "mini-mode-"+string(option.mode), option.label, snap.Settings.MiniPlayerMode == option.mode, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetMiniPlayerMode, StringValue: string(option.mode)})
					})
				}
			})
		})
		s.renderSettingRow(c, tok, pal, "row-crossfade-on", "切歌平滑淡变", "自动切歌时让上一首淡出、下一首淡入；单曲循环与 AB 复读期间不启用。", func() {
			next := !cfOn
			s.renderChoiceChip(c, tok, pal, mp, "", "toggle-crossfade", cfLabel, cfOn, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetCrossfadeEnabled, BoolValue: next})
			})
		})

		s.renderSettingRow(c, tok, pal, "row-crossfade-sec", "淡变重叠时长", "调整自动切歌时的淡入淡出重叠秒数（0.5–12.0 秒）。", func() {
			mygoui.Row(c.Key("crossfade-sec-control")).Width(228).Gap(12).AlignItems(mygoui.Center).Children(func() {
				mygoui.Slider(c.Key("slider-crossfade-sec"), &s.crossfadeVal, 0.5, 12.0).
					Step(0.5).
					Grow(1).
					Label("淡变重叠时长").
					OnChange(func() {
						val := math.Round(s.crossfadeVal*2) / 2
						s.lastSnapCrossfade = val
						s.dispatch(domain.Action{Kind: domain.ActionSetCrossfadeSec, FloatValue: val})
					})
				mygoui.Textf(c, "%.1f s", s.crossfadeVal).
					Width(44).
					TextAlign(mygoui.End).
					FontSize(tok.Metrics.FontSM).
					TextColor(toColor(pal.textSecondary))
			})
		})

		mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)

		devicePauseOn := snap.Settings.AutoPauseOnDeviceLost
		devicePauseLabel := "已关闭"
		if devicePauseOn {
			devicePauseLabel = "已开启"
		}
		s.renderSettingRow(c, tok, pal, "row-device-pause", "输出设备断开时自动暂停", "蓝牙耳机断连或音频输出设备被拔除时立即暂停播放，避免声音突然外放；手动切换设备不会暂停。", func() {
			next := !devicePauseOn
			s.renderChoiceChip(c, tok, pal, mp, "", "toggle-device-pause", devicePauseLabel, devicePauseOn, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetAutoPauseOnDeviceLost, BoolValue: next})
			})
		})

		mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)

		mygoui.Text(c.Key("decoder-status"), decoderInfo).
			FontSize(tok.Metrics.FontXS).
			TextColor(toColor(pal.textMuted)).
			LineHeight(1.5)
	})
}

func (s *Shell) renderCacheSettingsCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	usageDesc := fmt.Sprintf("当前占用 %s · %d 项（在线播放的临时缓存）。", formatBytes(snap.Cache.UsedBytes), snap.Cache.EntryCount)
	s.renderSettingsCard(c, tok, pal, mp, "settings-cache", "在线音频缓存", func() {
		s.renderSettingRow(c, tok, pal, "row-cache-cap", "在线音频缓存上限", usageDesc, func() {
			mygoui.Row(c.Key("cache-cap-control")).Width(228).Gap(12).AlignItems(mygoui.Center).Children(func() {
				mygoui.Slider(c.Key("slider-cache-cap"), &s.cacheGBVal, 0.5, 32.0).
					Step(0.5).
					Grow(1).
					Label("音频缓存上限").
					OnChange(func() {
						gb := math.Round(s.cacheGBVal*2) / 2
						s.lastSnapCacheGB = gb
						bytes := int64(gb * 1024 * 1024 * 1024)
						s.dispatch(domain.Action{Kind: domain.ActionSetCacheMaxBytes, Int64Value: bytes})
					})
				mygoui.Textf(c, "%.1f GB", s.cacheGBVal).
					Width(52).
					TextAlign(mygoui.End).
					FontSize(tok.Metrics.FontSM).
					TextColor(toColor(pal.textSecondary))
			})
		})

		s.renderSettingRow(c, tok, pal, "row-cache-actions", "缓存目录管理", snap.Storage.CacheDir, func() {
			mygoui.Row(c.Key("cache-action-buttons")).Gap(8).AlignItems(mygoui.Center).Children(func() {
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-pick-cache-dir", "更改目录", false, func() {
					s.dispatch(domain.Action{Kind: domain.ActionPickCacheDir})
				})
				if snap.Settings.CacheDir != "" {
					s.renderGhostButton(c, tok, pal, mp, "btn-reset-cache-dir", "恢复默认", "恢复默认缓存目录", func() {
						s.dispatch(domain.Action{Kind: domain.ActionResetCacheDir})
					})
				}
				s.renderConfirmDangerButton(c, tok, pal, mp, "btn-clear-cache", "清空缓存", "确认清空？", "清空在线音频缓存", func() {
					s.dispatch(domain.Action{Kind: domain.ActionClearAudioCache})
				})
			})
		})

	})
}

func formatDurationMS(ms int64) string {
	if ms <= 0 {
		return "00:00"
	}
	totalSec := ms / 1000
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	sec := totalSec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%02d:%02d", m, sec)
}

func formatBytes(b int64) string {
	if b <= 0 {
		return "0 MB"
	}
	const (
		mb = 1024 * 1024
		gb = 1024 * mb
	)
	if b >= gb {
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	}
	return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
}

func folderBaseName(path string) string {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	base := filepath.Base(cleaned)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return cleaned
	}
	return base
}

func trackDisplayTitle(t domain.Track) string {
	if s := strings.TrimSpace(t.Title); s != "" {
		return s
	}
	return string(t.Key)
}

func trackArtistAlbum(t domain.Track) string {
	artist := strings.TrimSpace(t.Artist)
	album := strings.TrimSpace(t.Album)
	switch {
	case artist != "" && album != "":
		return artist + " · " + album
	case artist != "":
		return artist
	case album != "":
		return album
	default:
		return "本地音频"
	}
}
