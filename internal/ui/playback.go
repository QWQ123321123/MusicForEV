package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

var playbackSpeedPresets = []float64{0.75, 1.0, 1.25, 1.5, 2.0}

// Repeated transport controls share the same constant state attributes.
var (
	iconButtonPose = buttonPose(false, pose{Scale: 1.06}, pose{Scale: 0.90})
	skipButtonPose = buttonPose(false, pose{Scale: 1.07}, pose{Scale: 0.88})
	playButtonPose = buttonPose(false, pose{Scale: 1.09}, pose{Scale: 0.90})
	prevGlyphPose  = buttonPose(true, pose{X: -1.2}, pose{X: -3.4, Scale: 0.94})
	nextGlyphPose  = buttonPose(true, pose{X: 1.2}, pose{X: 3.4, Scale: 0.94})
)

func buttonPose(group bool, hoverPose, pressPose pose) style.Attr {
	hover, press := style.Hover, style.Pressed
	if group {
		hover, press = style.GroupHover, style.GroupPressed
	}
	return style.Of(hover(hoverPose.attrs()), press(pressPose.attrs()))
}

func applyButtonPose(el mygoui.Element, mp motionProfile, group bool, hoverPose, pressPose pose) {
	if !mp.reduced {
		transition := mp.pressTransition
		if group {
			transition = mp.groupTransition
		}
		el.Style(buttonPose(group, hoverPose, pressPose), transition)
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
func (s *Shell) renderCoverThumb(key string, tok theme.Tokens, pal uiPalette, ref string, size float32) {
	thumb := mygoui.Box().Key(key).
		Style(style.NoShrink(true), style.Width(size), style.Height(size), style.Radius(6), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)), style.Align(style.Center), style.Justify(style.Center))
	thumb.Children(func() {
		if img := s.coverImage(ref); img != nil {
			mygoui.Image(func() mygoui.ImageSource { return img }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
			return
		}
		iconSize := size * 0.42

		mygoui.Icon(iconDisc).Style(style.Width(iconSize), style.Height(iconSize), style.TextColor(toColor(pal.textMuted.WithAlpha(0.55))))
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

func (s *Shell) renderLibraryPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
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

	w, _ := windowSize()
	inset := m.PageInset(w)
	layout := m.TrackLayout(s.libraryCompact)
	titleWidth := snap.Settings.LibraryTitlePercent
	if titleWidth == 0 {
		titleWidth = 60
	}
	titleGrow, albumGrow := float32(titleWidth)/20, float32(100-titleWidth)/20

	mygoui.Column().Key("library-wrap").
		Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(m.SpaceSM, inset, m.SpaceMD, inset), style.Align(style.Stretch)).
		Children(func() {
			mygoui.Column().Key("main-content-library").
				Style(style.Width(style.Fill), style.Height(style.Fill), style.MaxWidth(tok.Metrics.ContentMaxWidth), style.Gap(m.SpaceSM), style.Align(style.Stretch)).
				Children(func() {
					mygoui.Row().Key("library-header-box").Style(style.NoShrink(true), style.Width(style.Fill), style.Gap(m.SpaceSM), style.Align(style.Center)).Children(func() {
						mygoui.Text(meta.title).Style(style.FontSize(m.FontTitle), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
						if snap.LibraryBusy {
							mygoui.Text("正在读取标签与封面…").Key("library-status").Style(style.FontSize(m.FontSM), style.TextColor(toColor(pal.accent)))
						} else if snap.LibraryFiltering {
							mygoui.Text("正在筛选…").Key("library-filtering").Style(style.FontSize(m.FontSM), style.TextColor(toColor(pal.accent)))
						} else if len(tracks) > 0 {
							mygoui.Textf("%d 首", len(tracks)).Style(style.FontSize(m.FontSM), style.TextColor(toColor(pal.textMuted)))
						}
						mygoui.Spacer()
						if len(tracks) > 0 {
							s.renderSegment(tok, pal, mp, "library-relaxed", "宽松", "宽松列表", !s.libraryCompact, func() { s.libraryCompact = false })
							s.renderSegment(tok, pal, mp, "library-compact", "紧凑", "紧凑列表", s.libraryCompact, func() { s.libraryCompact = true })
						}
					})
					showMissing := func() {
						if filter.Issue == domain.IssueMissing {
							return
						}
						s.renderChoiceChip(tok, pal, mp, "", "btn-lib-show-missing", "显示缺源", filter.IncludeUnavailable, func() {
							next := filter.Clone()
							next.IncludeUnavailable = !next.IncludeUnavailable
							s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
						})
					}
					if len(tracks) == 0 && !hasFilter && len(folders) == 0 && !snap.LibraryFiltering {
						s.renderEmptyLibraryHero(tok, pal, mp, snap)
						mygoui.Row().Key("library-empty-filters").Style(style.Width(style.Fill), style.Justify(style.Center)).Children(showMissing)
						return
					}
					mygoui.Row().Key("library-toolbar").
						Style(style.NoShrink(true), style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).
						Children(func() {
							var addFolder func()
							if !snap.LibraryBusy {
								addFolder = func() { s.dispatch(domain.Action{Kind: domain.ActionAddLocalFolder}) }
							}
							s.renderChoiceChip(tok, pal, mp, "", "btn-add-folder", "添加本地文件夹", true, addFolder)
							if len(folders) > 0 {
								rescanLabel := "重新扫描"
								var rescan func()
								if snap.LibraryBusy {
									rescanLabel = "扫描中…"
								} else {
									rescan = func() { s.dispatch(domain.Action{Kind: domain.ActionRescanLocal}) }
								}
								s.renderGhostButton(tok, pal, mp, "btn-rescan-local", rescanLabel, "重新扫描本地文件夹", rescan)
							}
							if hasPlayable {
								s.renderGhostButton(tok, pal, mp, "btn-play-all", "全部播放", "播放全部曲库曲目", func() {
									s.dispatch(domain.Action{Kind: domain.ActionPlayLibraryIndex, Index: 0})
								})
							}
							s.renderChoiceChip(tok, pal, mp, "", "btn-lib-liked-only", "只看红心", filter.LikedOnly, func() {
								next := filter.Clone()
								next.LikedOnly = !next.LikedOnly
								s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
							})
							showMissing()
							label := "曲库整理"
							if filter.Issue != "" || filter.Sort != "" {
								label = "整理中"
							}
							s.renderChoiceChip(tok, pal, mp, "", "library-organize", label, s.libraryOrganize, func() { s.libraryOrganize = !s.libraryOrganize })
							if filter.Album != "" {
								albumName := filter.Album
								s.renderChoiceChip(tok, pal, mp, "", "btn-lib-album-filter", "专辑："+albumName, true, func() {
									next := filter.Clone()
									next.Album = ""
									s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
								})
							}
							if filter.Artist != "" {
								artistName := filter.Artist
								s.renderChoiceChip(tok, pal, mp, "", "btn-lib-artist-filter", "艺人："+artistName, true, func() {
									next := filter.Clone()
									next.Artist = ""
									s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
								})
							}
							if len(snap.Tags.All) > 0 && len(tracks) > 0 {
								s.renderChoiceChip(tok, pal, mp, "", "btn-lib-batch-tag", "批量打标", s.libraryBatchOpen, func() {
									s.libraryBatchOpen = !s.libraryBatchOpen
								})
							}
						})

					if len(folders) > 0 && !s.libraryOrganize {
						mygoui.Row().Key("library-folders").
							Style(style.NoShrink(true), style.Width(style.Fill), style.Wrap(true), style.Gap(8)).
							Children(func() {
								for i, folder := range folders {
									target := folder
									base := folderBaseName(target)

									mygoui.Row().Key(fmt.Sprintf("folder-chip-%d", i)).
										Style(style.Padding(4, 8, 4, 10), style.Gap(6), style.Align(style.Center), style.Radius(tok.Metrics.RadiusPill), style.Background(toColor(pal.controlBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder))).
										Children(func() {
											mygoui.Text(base).
												Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)), style.NoWrap(true))
											rmKey := fmt.Sprintf("folder-rm-%d", i)
											armed := s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil)
											rmText := "×"
											rmAria := "移除文件夹 " + base
											if armed {
												rmText = "确认?"
												rmAria = "再次点击确认移除音乐文件夹 " + base
											}

											rm := mygoui.Box().Key(rmKey).
												Style(style.Padding(1, 5, 1, 5), style.Radius(tok.Metrics.RadiusPill), style.Cursor(style.CursorPointer)).
												Role(mygoui.RoleButton).
												Label(rmAria).
												Focusable().
												Disabled(snap.LibraryBusy)
											rmColor := pal.textMuted

											rm.Group().Style(pal.feedback)
											if armed {
												rm.Style(style.Background(toColor(pal.controlHoverBg)))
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
												mygoui.Text(rmText).Style(style.FontSize(12), style.TextColor(toColor(rmColor)))
											})
										})
								}
							})
					}

					if s.libraryOrganize {
						s.renderLibraryOrganizer(tok, pal, mp, snap, hasPlayable)
					}
					if s.libraryBatchOpen && len(snap.Tags.All) > 0 && len(tracks) > 0 {
						s.renderBatchTagStrip(tok, pal, mp, "lib-batch", snap.Tags.All, tracks)
					}

					if snap.InspectedKey != "" {
						for _, candidate := range tracks {
							if candidate.Key == snap.InspectedKey {
								s.renderTrackInspector(tok, pal, mp, snap, candidate)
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
							mygoui.Column().Key("library-empty").Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(m.SpaceSM)).Children(func() {
								mygoui.Text(message).Style(style.FontSize(m.FontBody), style.TextColor(toColor(pal.textSecondary)))
								if hasFilter {
									s.renderChoiceChip(tok, pal, mp, "", "library-reset", "清除筛选", true, func() {
										s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &domain.LibraryFilter{}})
									})
								}
							})
						}
						return
					}

					card := mygoui.Column().Key("library-list-card").
						Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusLG), style.Overflow(style.Clip)).
						Style(mp.surfaceColors.attr())
					if pal.hasWallpaper {
						card.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 20, Color: toColor(pal.cardShadow)}))
					}
					card.Children(func() {
						mygoui.Row().Key("library-table-head").
							Style(style.NoShrink(true), style.Width(style.Fill), style.Height(34), style.Padding(0, 26, 0, 16), style.Gap(12), style.Align(style.Center)).
							Children(func() {
								mygoui.Box().Key("cover-space").Style(style.Width(layout.Cover), style.NoShrink(true))

								mygoui.Text("标题 / 艺人").Style(style.Grow(titleGrow), style.MinWidth(0), style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.textMuted)))

								mygoui.Text("专辑").Style(style.Grow(albumGrow), style.MinWidth(0), style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.textMuted)))

								mygoui.Text("时长").Style(style.Width(layout.Time), style.NoShrink(true), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.textMuted)))

								mygoui.Box().Style(style.Width(layout.Actions), style.NoShrink(true))
							})

						mygoui.Box().Style(style.NoShrink(true), style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))

						var selected domain.TrackKey
						if s.librarySelected >= 0 && s.librarySelected < len(tracks) {
							selected = tracks[s.librarySelected].Key
						}
						sel := mygoui.NewSignal(selected)
						mygoui.Watch(sel.Get, func(k, prev domain.TrackKey) {
							s.librarySelected = slices.IndexFunc(tracks, func(tr domain.Track) bool { return tr.Key == k })
						})
						s.libraryList = mygoui.List(tracks, func(t domain.Track) domain.TrackKey { return t.Key }, func(tr domain.Track, r mygoui.ListRow) {
							idx := mygoui.Untrack(r.Index) // This list is remounted with each immutable snapshot.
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
							rowBg := theme.Color{}
							if isCurrent {
								rowBg = pal.accentSoft
							}

							menu := s.libraryTrackMenu(snap.DownloadByKey[tr.Key], tr, idx)

							row := mygoui.Row().Key("track").ContextMenu(menu).
								Style(style.Width(style.Fill), style.Height(layout.Row), style.Padding(0, 26, 0, 16), style.Gap(12), style.Align(style.Center), style.Background(toColor(rowBg)))

							over := s.trackHover(row, tr)
							row.Style(pal.feedback)
							row.Children(func() {
								if isCurrent {
									mygoui.Box().Key("lib-active-bar").
										Style(style.Position(style.Absolute), style.Left(4), style.Top((layout.Row-24)/2), style.Width(2.5), style.Height(24), style.Radius(tok.Metrics.RadiusPill), style.Background(toColor(pal.accent))).IgnoreInput(true)

								}
								mainArea := mygoui.Row().Key("lib-row-main").
									Style(style.Grow(5), style.Shrink(1), style.MinWidth(0), style.Height(style.Fill), style.Overflow(style.ClipX), style.Gap(12), style.Align(style.Center), style.Cursor(style.CursorPointer))

								mainArea.OnClick(func() {
									s.librarySelected = idx
									sel.Set(tr.Key)
									s.libraryList.Focus()
									if tr.Available {
										s.dispatch(domain.Action{Kind: domain.ActionPlayLibraryIndex, Index: idx})
									} else {
										cp := tr
										s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
									}
								})
								mainArea.Children(func() {
									coverImg := s.coverImage(tr.CoverRef)

									mygoui.Box().Key("lib-cover").
										Style(style.NoShrink(true), style.Width(layout.Cover), style.Height(layout.Cover), style.Radius(6), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)), style.Align(style.Center), style.Justify(style.Center)).
										Children(func() {
											if coverImg != nil {
												mygoui.Image(func() mygoui.ImageSource { return coverImg }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
											} else {
												mygoui.Icon(iconMusic).Key("music").Style(style.Width(m.FontBody), style.Height(m.FontBody), style.TextColor(toColor(pal.textMuted)))
											}
										})

									mygoui.Column().Style(style.Grow(titleGrow), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).Children(func() {
										titleColor := pal.textPrimary
										weight := 450
										if isCurrent {
											titleColor = pal.accent
											if tok.IsDark() && pal.hasWallpaper {
												titleColor = pal.textPrimary
											}
											weight = 600
										}

										titleEl := mygoui.Text(title).
											Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontBody), style.FontWeight(style.Weight(weight)), style.TextColor(toColor(titleColor)))

										trackHint(tok, titleEl, title, artist, album)

										s.renderTrackArtistLine(tok, pal, tr, artist, "lib", idx)
									})

									if strings.TrimSpace(tr.Album) != "" {
										s.renderTrackAlbumCell(tok, pal, tr, "lib", idx, albumGrow)
									} else {
										mygoui.Box().Style(style.Grow(albumGrow), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
											mygoui.Text(album).
												Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
										})
									}
								})

								mygoui.Text(formatDurationMS(tr.DurationMS)).
									Style(style.NoShrink(true), style.Width(layout.Time), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))

								mygoui.DynamicOn(func() bool { return sel.Get() == tr.Key || over.Get() || row.FocusWithin() }, func(reveal bool) {
									s.renderLibraryActions(tok, pal, layout, tr, snap.TrackMeta[tr.Key].Liked, reveal, menu)
								})

								mygoui.Box().Style(style.Position(style.Absolute), style.Right(26), style.Bottom(0), style.Left(16), style.Height(1), style.Background(toColor(pal.divider))).IgnoreInput(true)
							})
						}).RowHeight(layout.Row).Select(sel).RowLabel(trackDisplayTitle).SelectionColor(toColor(pal.accentSoft)).SelectionTextColor(toColor(pal.textPrimary)).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
						if s.libraryScroll == nil {
							s.libraryScroll = mygoui.NewScrollState()
						}
						s.libraryList.Key("library-list").Label("曲库列表").TrackScroll(s.libraryScroll)
						s.collectionArt.library = true
					})
				})
		})
}

func (s *Shell) libraryTrackMenu(rec domain.DownloadRecord, tr domain.Track, index int) func(*mygoui.Menu) {
	return func(menu *mygoui.Menu) {
		if tr.Available {
			menu.Item("播放").OnClick(func() {
				s.dispatch(domain.Action{Kind: domain.ActionPlayLibraryIndex, Index: index})
			})
			menu.Item("下一首播放").OnClick(func() {
				s.dispatch(domain.Action{Kind: domain.ActionPlayNext, Track: &tr})
			})
			menu.Item("加入队列").OnClick(func() {
				s.dispatch(domain.Action{Kind: domain.ActionEnqueueTrack, Track: &tr})
			})
		} else {
			menu.Item("缺源换源").OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &tr}) })
		}
		menu.Separator()
		if tr.Available {
			menu.Item("更换封面并锁定…").OnClick(func() {
				s.dispatch(domain.Action{Kind: domain.ActionReplaceCover, Track: &tr})
			})

			if strings.HasPrefix(tr.CoverRef, domain.LockedCoverPrefix) {
				menu.Item("解除锁定，恢复自动封面").OnClick(func() {
					s.dispatch(domain.Action{Kind: domain.ActionUnlockCover, Track: &tr})
				})
			} else if tr.CoverRef != "" {
				menu.Item("锁定当前封面").OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionLockCover, Track: &tr}) })
			}
			menu.Separator()
		}
		menu.Item("曲目详情").OnClick(func() {
			s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: tr.Key})
		})

		if _, _, label, action := trackDownloadAction(rec, tr); label != "" {
			menu.Item(label).OnClick(func() { s.dispatch(action) })
		}
	}
}

// Reserve the same three slots in every state so hover never shifts the columns.
func (s *Shell) renderLibraryActions(tok theme.Tokens, pal uiPalette, l theme.TrackLayout, tr domain.Track, liked, reveal bool, menu func(*mygoui.Menu)) {
	title := trackDisplayTitle(tr)
	button := func(key, label string) mygoui.Element {
		return mygoui.Box().Key(key).Style(style.Width(l.Button), style.Height(l.Button), style.Align(style.Center), style.Justify(style.Center), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).Role(mygoui.RoleButton).Label(label + " " + title).Tooltip(label).Focusable()
	}

	mygoui.Row().Key("lib-row-actions").Style(style.NoShrink(true), style.Width(l.Actions), style.Justify(style.End), style.Align(style.Center)).Children(func() {
		heart, col := iconHeart, pal.textMuted
		if liked {
			heart, col = iconHeartFilled, pal.accent
		}
		button("like", "切换红心").OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &tr, BoolValue: !liked}) }).Children(func() {
			mygoui.Icon(heart).Style(style.Width(tok.Metrics.FontBody), style.Height(tok.Metrics.FontBody), style.TextColor(toColor(col)))
		})
		if !tr.Available {
			button("relink", "缺源换源").OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &tr}) }).Children(func() {
				mygoui.Text("缺源").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(tok.Colors.Danger)), style.NoWrap(true))
			})
		} else if reveal {
			button("next", "下一首播放").OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionPlayNext, Track: &tr}) }).Children(func() {
				mygoui.Icon(iconNext).Style(style.Width(tok.Metrics.FontBody), style.Height(tok.Metrics.FontBody), style.TextColor(toColor(pal.textSecondary)))
			})
		} else {
			mygoui.Box().Key("next-space").Style(style.Width(l.Button))
		}
		if reveal {
			button("more", "更多操作").Menu(menu).Children(func() {
				mygoui.Text("···").Style(style.NoWrap(true), style.FontWeight(600), style.FontSize(tok.Metrics.FontHeading), style.TextColor(toColor(pal.textSecondary)))
			})
		} else {
			mygoui.Box().Key("more-space").Style(style.Width(l.Button))
		}
	})
}

func (s *Shell) renderProgressBar(tok theme.Tokens, pal uiPalette, mp motionProfile, key, label string, pb domain.PlaybackSnapshot, hitHeight, railHeight float32, alignTop, showLoop bool) {
	dur := pb.DurationMS
	var loopStartRatio, loopEndRatio float32
	hasLoopA := showLoop && dur > 0 && pb.LoopASet
	hasLoopSpan := showLoop && dur > 0 && pb.LoopActive && pb.LoopEndMS > pb.LoopStartMS
	if hasLoopA || hasLoopSpan {
		loopStartRatio = float32(min(max(float64(pb.LoopStartMS)/float64(dur), 0), 1))
		loopEndRatio = float32(min(max(float64(pb.LoopEndMS)/float64(dur), 0), 1))
	}

	bar := mygoui.Box().Key(key).
		Style(style.Width(style.Fill), style.Height(hitHeight)).
		Role(mygoui.RoleButton).
		Label(label)
	if dur > 0 {
		bar.Style(style.Cursor(style.CursorPointer))
	}

	x := mygoui.NewSignal(float32(0))
	over, down := mygoui.NewSignal(false), mygoui.NewSignal(false)
	seekAt := func(px, w float32) int64 {
		return int64(math.Round(min(max(float64(px)/float64(w), 0), 1) * float64(dur)))
	}
	if dur > 0 {
		bar.OnHover(func(in bool) { over.Set(in) }).OnPress(func(pressed bool) {
			down.Set(pressed)
			s.controlPress(pressed)
		}).OnPointerMove(func(px, _ float32) { x.Set(px) }).OnPointer(func(ev mygoui.PointerEvent) { x.Set(ev.X) })
		bar.OnClick(func() {
			// A new track can start while its predecessor's rail is held.
			current := s.snapshot().Playback.Current
			if current == nil || pb.Current == nil || current.Key != pb.Current.Key {
				return
			}
			if w := bar.Bounds().W; w > 0 {
				s.dispatch(domain.Action{Kind: domain.ActionSeekMS, Int64Value: seekAt(x.Peek(), w)})
			}
		})
		bar.Children(func() {
			mygoui.Dynamic(func() {
				px := x.Get()
				bounds := bar.Bounds()
				canSeek := over.Get() && bounds.W > 0
				if !canSeek {
					return
				}
				targetMS := seekAt(px, bounds.W)
				if canSeek {
					m := tok.Metrics
					preview := formatDurationMS(targetMS)
					width := min(bounds.W, m.FontSM*7)
					if buffered := s.buffered.Get(); buffered > 0 && buffered < 1 && bounds.W >= m.FontXS*11 {
						preview += fmt.Sprintf("  ·  缓存 %.0f%%", buffered*100)
						width = min(bounds.W, m.FontSM*13)
					}
					bottom := hitHeight + m.SpaceXS
					if !showLoop {
						// The bottom bar stacks its transport buttons above the rail.
						bottom = m.PlayerBarHeight
					}

					mygoui.Box().Key("seek-preview").Style(style.Position(style.Absolute), style.ZIndex(5), style.Bottom(bottom), style.Left(min(max(px-width/2, 0), bounds.W-width)), style.Width(width), style.Align(style.Center), style.Justify(style.Center), style.Padding(m.SpaceXS), style.Background(toColor(pal.drawerBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(m.RadiusSM)).IgnoreInput(true).Children(func() {
						mygoui.Text(preview).Style(style.SingleLine(true), style.FontSize(m.FontXS), style.TextColor(toColor(pal.textPrimary)))
					})
				}
			})
		})
	}
	rail := func() float32 {
		if over.Get() || down.Get() {
			return railHeight + 1.8
		}
		return railHeight
	}
	knob := func() float32 {
		if down.Get() {
			return 1.25
		}
		if over.Get() {
			return 1
		}
		return 0.62
	}
	if !mp.reduced {
		rail = mygoui.AnimateTo(rail, mp.hoverPose).Get
		knob = mygoui.AnimateTo(knob, mp.pressPose).Get
	}
	mygoui.Effect(func() {
		x.Get()
		rail()
		knob()
		s.position.Get()
		s.buffered.Get()
		bar.Repaint()
	})
	railCol := toColor(pal.trackRail)
	bufCol := toColor(pal.trackBuffer)
	fillCol := toColor(pal.trackFill)
	loopCol := toColor(pal.accent.WithAlpha(0.34))
	markerCol := toColor(pal.accent)

	bar.Draw(func(p *mygoui.Painter, r mygoui.Rect) {
		playedRatio := float32(0)
		if dur > 0 {
			playedRatio = float32(min(max(float64(s.position.Peek())/float64(dur), 0), 1))
		}
		bufRatio := float32(min(max(s.buffered.Peek(), 0), 1))
		if bufRatio < playedRatio {
			bufRatio = playedRatio
		}

		effectiveRail, knobScale := rail(), knob()
		hovered, hoverX := over.Peek(), x.Peek()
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

func (s *Shell) renderTransportControls(tok theme.Tokens, pal uiPalette, mp motionProfile, prefix, labelPrefix string, pb domain.PlaybackSnapshot, circleSize float32) {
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
	} else if w, _ := windowSize(); isCompactBar && tok.Metrics.NarrowPane(w) {
		gap = tok.Metrics.SpaceXS
	}

	mygoui.Row().Key(prefix+"-transport").Style(style.NoShrink(true), style.Gap(gap), style.Align(style.Center)).Children(func() {
		if !mini {
			s.renderSVGIconButton(tok, pal, mp, prefix+"-shuffle", iconShuffle, labelPrefix+"随机播放", 30, 15, pb.Shuffle, func() {
				s.dispatch(domain.Action{Kind: domain.ActionToggleShuffle})
			})
		}
		s.renderTransportSkipButton(pal, mp, prefix+"-prev", iconPrev, labelPrefix+"上一首", prevGlyphPose, prev)

		playBtn := mygoui.Box().Key(prefix+"-play-circle").
			Style(style.Width(circleSize), style.Height(circleSize), style.Radius(tok.Metrics.RadiusPill), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center)).Role(mygoui.RoleButton).
			Label(playLabel).
			Focusable().
			Disabled(!hasTrack)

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
		playBtn.Style(style.Background(toColor(circleBg)), style.BorderWidth(1), style.BorderColor(toColor(circleBorder)), pal.feedback, mp.hoverColors.attr())
		if !isCompactBar {
			playBtn.Style(style.Hover(style.BorderColor(toColor(pal.accentBorder))))
		}
		if !mp.reduced {
			playBtn.Style(playButtonPose, mp.pressTransition)
		}
		if hasTrack {
			playBtn.OnPress(s.controlPress).OnClick(func() {
				s.dispatch(domain.Action{Kind: domain.ActionTogglePlayPause})
			})
		}
		playBtn.Children(func() {
			mygoui.Box().Key(prefix+"-play-glyph-stage").
				Style(style.Width(22), style.Height(22), style.Overflow(style.Clip)).
				ChildExit(mp.glyphExit).
				Children(func() {
					slot := mygoui.Box().Key(prefix+"-play-glyph-"+playStateKey).
						Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).
						Style(mp.glyphSwap)
					if playStateKey == "paused" {
						slot.Style(style.Padding(0, 0, 0, 1.5))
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
						ico := mygoui.Icon(playIcon).Style(style.Width(size), style.Height(size))

						ico.Style(style.TextColor(toColor(glyphColor)), mp.hoverColors.attr())

						if isLoading && !mp.reduced {
							ico.Style(spinnerRotation())
						}
					})
				})
		})

		s.renderTransportSkipButton(pal, mp, prefix+"-next", iconNext, labelPrefix+"下一首", nextGlyphPose, next)
		if mini {
			return
		}
		s.renderSwapSVGButton(tok, pal, mp, prefix+"-repeat", repeatIcon, repeatStateKey, labelPrefix+"循环模式", 30, 15, repeatActive, func() {
			s.dispatch(domain.Action{Kind: domain.ActionCycleRepeat})
		})
	})
}

func (s *Shell) renderTransportSkipButton(pal uiPalette, mp motionProfile, key string, svg *mygoui.SVG, label string, glyphPose style.Attr, onClick func()) {
	btn := mygoui.Box().Key(key).
		Style(style.Width(32), style.Height(32), style.Radius(999), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center)).Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	if onClick == nil {
		btn.Disabled(true)
	}

	bg := style.Transparent
	fg := pal.textPrimary
	if onClick == nil {
		fg = pal.textMuted
	}
	btn.Group().Style(pal.feedback)

	btn.Style(style.Background(bg)).Style(mp.hoverColors.attr())
	if onClick != nil {
		btn.OnClick(onClick)
	}
	if !mp.reduced {
		btn.Style(skipButtonPose, mp.pressTransition)
	}
	btn.Children(func() {
		ico := mygoui.Icon(svg).Key(key+"-ico").Style(style.Width(16), style.Height(16))

		ico.Style(style.TextColor(toColor(fg)), mp.hoverColors.attr())
		if !mp.reduced {
			ico.Style(glyphPose, mp.nudgeTransition)
		}
	})
}

func (s *Shell) renderSVGIconButton(tok theme.Tokens, pal uiPalette, mp motionProfile, key string, svg *mygoui.SVG, label string, boxSize, iconSize float32, active bool, onClick func()) {
	btn := mygoui.Box().Key(key).
		Style(style.Width(boxSize), style.Height(boxSize), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center)).Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	bg := style.Transparent
	fg := pal.textMuted
	if active {
		fg = pal.accent
		if tok.IsDark() {
			fg = pal.textPrimary
		}
		bg = toColor(pal.accentSoft)
	}
	if !active {
		btn.Style(pal.feedback)
	}
	btn.Group()

	btn.Style(style.Background(bg)).Style(mp.hoverColors.attr()).OnClick(onClick)
	if !mp.reduced {
		btn.Style(iconButtonPose, mp.pressTransition)
	}
	btn.Children(func() {
		ico := mygoui.Icon(svg).Key(key+"-ico").Style(style.Width(iconSize), style.Height(iconSize))

		ico.Style(style.TextColor(toColor(fg)), mp.hoverColors.attr())
	})
}

func (s *Shell) renderSwapSVGButton(tok theme.Tokens, pal uiPalette, mp motionProfile, key string, svg *mygoui.SVG, stateKey, label string, boxSize, iconSize float32, active bool, onClick func()) {
	btn := mygoui.Box().Key(key).
		Style(style.Width(boxSize), style.Height(boxSize), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center)).Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	bg := style.Transparent
	fg := pal.textMuted
	if active {
		fg = pal.accent
		if tok.IsDark() {
			fg = pal.textPrimary
		}
		bg = toColor(pal.accentSoft)
	}
	if !active {
		btn.Style(pal.feedback)
	}
	btn.Group()

	btn.Style(style.Background(bg)).Style(mp.hoverColors.attr()).OnClick(onClick)
	if !mp.reduced {
		btn.Style(iconButtonPose, mp.pressTransition)
	}
	btn.Children(func() {
		mygoui.Box().Key(key+"-stage").
			Style(style.Width(iconSize+4), style.Height(iconSize+4), style.Overflow(style.Clip)).
			ChildExit(mp.glyphExit).
			Children(func() {
				mygoui.Box().Key(key+"-s-"+stateKey).
					Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).
					Style(mp.glyphSwap).
					Children(func() {
						ico := mygoui.Icon(svg).Style(style.Width(iconSize), style.Height(iconSize))

						ico.Style(style.TextColor(toColor(fg)), mp.hoverColors.attr())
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

func (s *Shell) renderPlayerBar(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	w, _ := windowSize()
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

	bar := mygoui.Column().Key("player-bar").
		Style(style.NoShrink(true), style.Width(style.Fill), style.Height(tok.Metrics.PlayerBarHeight), style.Background(toColor(barBg)), style.Align(style.Stretch)).Style(mp.surfaceColors.attr())

	bar.Children(func() {
		if !pal.hasWallpaper {
			mygoui.Box().Style(style.NoShrink(true), style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))
		}

		mygoui.Row().Key("player-bar-inner").
			Style(style.Grow(1), style.Width(style.Fill), style.Padding(tok.Metrics.SpaceXS, layout.Inset, tok.Metrics.SpaceXS, layout.Inset), style.Gap(layout.Gap), style.Align(style.Center)).
			Children(func() {
				// Left: rounded square artwork + single-line track caption (opens Now Playing overlay).
				mygoui.Box().Key("player-bar-left").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
					trackTrigger := mygoui.Row().Key("open-now-playing").
						Style(style.Width(style.Fill), style.MaxWidth(280), style.MinWidth(0), style.Gap(layout.Gap), style.Align(style.Center), style.Padding(5, 8, 5, 6), style.Radius(tok.Metrics.RadiusSM), style.Overflow(style.ClipX), style.Cursor(style.CursorPointer)).Tooltip(title).
						Role(mygoui.RoleButton).
						Label("展开正在播放").
						Focusable()

					trackTrigger.Group().Style(pal.feedback, mp.hoverColors.attr())
					applyButtonPose(trackTrigger, mp, false, pose{}, pose{Scale: 0.985})
					trackTrigger.OnClick(func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: true})
					})
					trackTrigger.Children(func() {
						cover := mygoui.Box().Key("cover-placeholder").
							Style(style.NoShrink(true), style.Width(layout.Artwork), style.Height(layout.Artwork), style.Radius(9), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)), style.Align(style.Center), style.Justify(style.Center)).
							Style(mp.surfaceColors.attr())
						applyButtonPose(cover, mp, true, pose{Y: -1, Scale: 1.04}, pose{Scale: 0.95})
						cover.Children(func() {
							if coverImg != nil {
								mygoui.Image(func() mygoui.ImageSource { return coverImg }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
							} else {
								mygoui.Icon(iconMusic).Style(style.Width(18), style.Height(18), style.TextColor(toColor(pal.textMuted.WithAlpha(0.75))))
							}
						})
						mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).Children(func() {
							titleCol := pal.textMuted
							weight := 400
							if hasTrack {
								titleCol = pal.textPrimary
								weight = 500
							}

							t := mygoui.Text(title).
								Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(style.Weight(weight)), style.TextColor(toColor(titleCol)))
							applyBackdropTextShadow(t, pal, 5)
							if subtitle != "" {
								sub := mygoui.Text(subtitle).
									Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
								applyBackdropTextShadow(sub, pal, 4)
							}
						})
					})
				})

				// Center: stacked monochrome SVG transport buttons directly over the flanked progress rail.

				mygoui.Column().Key("player-bar-center").
					Style(style.Width(layout.Transport), style.Shrink(1), style.MinWidth(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(2)).
					Children(func() {
						s.renderTransportControls(tok, pal, mp, "bar", "", pb, 36)
						mygoui.Row().Key("player-bar-scrubber").
							Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).
							Children(func() {
								mygoui.Text(func() string { return formatCompactDurationMS(s.position.Get()) }).
									Style(style.NoShrink(true), style.Width(34), style.TextAlign(style.End), style.FontSize(11), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
								mygoui.Box().Style(style.Grow(1), style.MinWidth(60)).Children(func() {
									s.renderProgressBar(tok, pal, mp, "progress-rail", "播放进度", pb, 16, 3.5, false, false)
								})

								mygoui.Text(formatCompactDurationMS(pb.DurationMS)).
									Style(style.NoShrink(true), style.Width(34), style.FontSize(11), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
							})
					})

				// Right: quiet SVG utility controls (Now Playing / lyrics, Queue drawer, Mute + compact slider).

				mygoui.Row().Key("player-bar-actions").
					Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Justify(style.End), style.Align(style.Center), style.Gap(tok.Metrics.SpaceXS/2)).
					Children(func() {
						s.renderSVGIconButton(tok, pal, mp, "btn-toggle-float-lyrics", iconFloatLyrics, "切换桌面悬浮歌词", layout.Button, 16, snap.Settings.LyricOverlayVisible, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleLyricOverlay})
						})
						s.renderSVGIconButton(tok, pal, mp, "btn-expand-np", iconLyrics, "打开播放页", layout.Button, 16, snap.NowPlayingOpen, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleNowPlaying})
						})
						s.renderSVGIconButton(tok, pal, mp, "btn-toggle-queue", iconQueue, "切换播放队列", layout.Button, 16, snap.QueueOpen, func() {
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
						s.renderSwapSVGButton(tok, pal, mp, "btn-mute", volIcon, volKey, muteLabel, layout.Button, 16, pb.Muted, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleMute})
						})

						volValSignal := mygoui.NewSignal(s.volVal)
						mygoui.Slider(volValSignal, 0, 1).Key("slider-volume").OnPress(s.controlPress).
							Step(0.01).
							Style(style.MinWidth(0), style.Width(layout.Volume)).
							Label("音量").
							OnChange(func() {
								s.volVal = volValSignal.Peek()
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

func (s *Shell) renderQueueDrawer(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	c := mygoui.Current()
	queue := snap.Playback.Queue
	curIdx := snap.Playback.QueueIndex

	bar := c.TitleBar().Peek()
	topPad := max(bar.Bottom, 18) + tok.Metrics.SpaceSM

	labels := make(map[domain.TrackKey]string, len(queue))
	rowKeys := make([]queueRowKey, len(queue))
	seen := make(map[domain.TrackKey]int, len(queue))
	for i, tr := range queue {
		seen[tr.Key]++
		labels[tr.Key] = trackDisplayTitle(tr)
		rowKeys[i] = queueRowKey{key: tr.Key, occ: seen[tr.Key]}
	}

	// The queue drawer sits below the full-window overlays; while one is open it
	// must not keep stealing pointer or Tab focus through the scrim above it.
	coveredByModal := snap.NowPlayingOpen || snap.CommandPaletteOpen || snap.Relink != nil

	mygoui.Box().Key("queue-scrim").
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(tok.Metrics.PlayerBarHeight), style.Left(0), style.ZIndex(11)).
		Hidden(snap.NowPlayingOpen).
		IgnoreInput(coveredByModal).
		OnClick(func() {
			s.dispatch(domain.Action{Kind: domain.ActionSetQueueDrawerOpen, BoolValue: false})
		})

	mygoui.Column().Key("queue-drawer").
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(tok.Metrics.PlayerBarHeight), style.Width(340), style.ZIndex(12), style.Background(toColor(pal.drawerBg)), style.Shadow(style.BoxShadow{X: -6, Y: 0, Blur: 24, Spread: 0, Color: toColor(tok.Colors.GlassShadow)}), style.Align(style.Stretch)).Hidden(snap.NowPlayingOpen).
		IgnoreInput(coveredByModal).
		Style(mp.queueDrawer.onMount(!s.queueWasOpen && !coveredByModal && !mp.reduced && !s.hidden)).
		Children(func() {
			mygoui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Width(1), style.Background(toColor(pal.border))).IgnoreInput(true)

			mygoui.Row().Key("queue-drawer-head").
				Style(style.NoShrink(true), style.Width(style.Fill), style.Padding(topPad, 16, 14, 20), style.Gap(8), style.Align(style.Center)).
				Children(func() {
					mygoui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
						mygoui.Text("播放队列").
							Style(style.FontSize(tok.Metrics.FontBody), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

						mygoui.Textf("%d 首曲目", len(queue)).
							Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
					})
					if len(queue) > 0 {
						s.renderConfirmDangerButton(tok, pal, mp, "btn-clear-queue", "清空", "确认清空？", "清空播放队列", func() {
							s.dispatch(domain.Action{Kind: domain.ActionClearQueue})
						})
					}
					s.renderGhostButton(tok, pal, mp, "btn-close-queue", "收起", "关闭播放队列", func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetQueueDrawerOpen, BoolValue: false})
					})
				})

			mygoui.Box().Style(style.NoShrink(true), style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))

			s.renderQueueTools(tok, pal, mp, snap.Playback)
			if len(queue) == 0 {
				mygoui.Column().Key("queue-empty").Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Padding(24, 24, 24, 24)).Children(func() {
					mygoui.Text("队列为空").Style(style.FontSize(tok.Metrics.FontBody), style.TextColor(toColor(pal.textSecondary)))

					mygoui.Text("从“全部曲库”点击曲目即可开始播放。").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				})
				return
			}

			s.queueList = mygoui.List(rowKeys, func(k queueRowKey) queueRowKey { return k }, func(_ queueRowKey, r mygoui.ListRow) {
				idx := mygoui.Untrack(r.Index) // This list is remounted with each immutable snapshot.
				tr := queue[idx]
				title := trackDisplayTitle(tr)
				artist := tr.Artist
				if artist == "" {
					artist = "未知艺人"
				}
				isCurrent := idx == curIdx
				rowBg := theme.Color{}
				if isCurrent {
					rowBg = pal.accentSoft
				}
				row := mygoui.Row()
				s.trackHover(row, tr)
				row.Style(pal.feedback).
					Style(style.Width(style.Fill), style.Height(50), style.Padding(0, 24, 0, 18), style.Gap(8), style.Align(style.Center), style.Background(toColor(rowBg))).
					Children(func() {
						if isCurrent {
							mygoui.Box().Key("queue-active-bar").
								Style(style.Position(style.Absolute), style.Left(4), style.Top(14), style.Width(2.5), style.Height(22), style.Radius(tok.Metrics.RadiusPill), style.Background(toColor(pal.accent))).IgnoreInput(true)

						}
						info := mygoui.Column().Key("queue-row-main").
							Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(style.Fill), style.Justify(style.Center), style.Overflow(style.ClipX), style.Gap(2), style.Cursor(style.CursorPointer))

						info.OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionPlayQueueIndex, Index: idx}) })

						info.Style(style.Align(style.Stretch)).Children(func() {
							titleColor := pal.textPrimary
							if !snap.Playback.Shuffle && idx < curIdx {
								titleColor = pal.textMuted
							}
							weight := 450
							if isCurrent {
								titleColor = pal.accent
								weight = 600
							}

							mygoui.Text(title).
								Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(style.Weight(weight)), style.TextColor(toColor(titleColor)))

							s.renderTrackMetaLine(tok, pal, tr, artist, "queue", idx)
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

								s.renderGhostButton(tok, pal, mp, fmt.Sprintf("queue-move-%d", delta), arrow, action+" "+title, move)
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

						rm := mygoui.Box().Key("queue-rm").
							Style(style.NoShrink(true), style.Padding(4, 7, 4, 7), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).
							Role(mygoui.RoleButton).
							Label(rmAria).
							Focusable()
						if armed {
							rm.Style(style.Background(toColor(pal.controlHoverBg)))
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
							mygoui.Text(rmText).Style(style.FontSize(13), style.TextColor(toColor(pal.textMuted)))
						})

						mygoui.Box().Style(style.Position(style.Absolute), style.Right(24), style.Bottom(0), style.Left(18), style.Height(1), style.Background(toColor(pal.divider))).IgnoreInput(true)
					})
			}).RowHeight(50).RowLabel(func(k queueRowKey) string { return "队列 " + labels[k.key] }).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
			if s.queueScroll == nil {
				s.queueScroll = mygoui.NewScrollState()
			}
			s.queueList.Key("queue-list").TrackScroll(s.queueScroll)
		})
}

func (s *Shell) renderPlaybackSettingsCard(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	cfOn := snap.Settings.CrossfadeEnabled
	cfLabel := "已关闭"
	if cfOn {
		cfLabel = "已开启"
	}
	decoderInfo := "支持 WAV、FLAC、MP3、Ogg Vorbis 与 MP4 音频。"
	if snap.Playback.AACSupported {
		decoderInfo = "支持 WAV、FLAC、MP3、Ogg Vorbis、MP4 与 AAC-LC 音频。"
	}

	s.renderSettingsCard(tok, pal, mp, "settings-playback", "播放选项", func() {
		s.renderSettingRow(tok, pal, "row-mini-player", "切歌小窗", "新歌开始播放时显示 5 秒，或常驻桌面。拖动封面或曲名可移动小窗。", func() {
			mygoui.Row().Key("mini-player-modes").Style(style.Gap(tok.Metrics.SpaceXS)).Children(func() {
				for _, option := range []struct {
					label string
					mode  domain.MiniPlayerMode
				}{
					{"关闭", domain.MiniPlayerOff}, {"切歌时显示", domain.MiniPlayerAuto}, {"常驻", domain.MiniPlayerPinned},
				} {
					s.renderChoiceChip(tok, pal, mp, "mini-player", "mini-mode-"+string(option.mode), option.label, snap.Settings.MiniPlayerMode == option.mode, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetMiniPlayerMode, StringValue: string(option.mode)})
					})
				}
			})
		})
		s.renderSettingRow(tok, pal, "row-crossfade-on", "切歌平滑淡变", "自动切歌时让上一首淡出、下一首淡入；单曲循环与 AB 复读期间不启用。", func() {
			next := !cfOn
			s.renderChoiceChip(tok, pal, mp, "", "toggle-crossfade", cfLabel, cfOn, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetCrossfadeEnabled, BoolValue: next})
			})
		})

		s.renderSettingRow(tok, pal, "row-crossfade-sec", "淡变重叠时长", "调整自动切歌时的淡入淡出重叠秒数（0.5–12.0 秒）。", func() {
			mygoui.Row().Key("crossfade-sec-control").Style(style.Width(228), style.Gap(12), style.Align(style.Center)).Children(func() {
				crossfadeValSignal := mygoui.NewSignal(s.crossfadeVal)
				mygoui.Slider(crossfadeValSignal, 0.5, 12.0).Key("slider-crossfade-sec").OnPress(s.controlPress).
					Step(0.5).
					Style(style.Grow(1)).
					Label("淡变重叠时长").
					OnChange(func() {
						s.crossfadeVal = crossfadeValSignal.Peek()
						val := math.Round(s.crossfadeVal*2) / 2
						s.lastSnapCrossfade = val
						s.dispatch(domain.Action{Kind: domain.ActionSetCrossfadeSec, FloatValue: val})
					})

				mygoui.Textf("%.1f s", crossfadeValSignal).
					Style(style.Width(44), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
			})
		})

		mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())

		devicePauseOn := snap.Settings.AutoPauseOnDeviceLost
		devicePauseLabel := "已关闭"
		if devicePauseOn {
			devicePauseLabel = "已开启"
		}
		s.renderSettingRow(tok, pal, "row-device-pause", "输出设备断开时自动暂停", "蓝牙耳机断连或音频输出设备被拔除时立即暂停播放，避免声音突然外放；手动切换设备不会暂停。", func() {
			next := !devicePauseOn
			s.renderChoiceChip(tok, pal, mp, "", "toggle-device-pause", devicePauseLabel, devicePauseOn, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetAutoPauseOnDeviceLost, BoolValue: next})
			})
		})

		mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())

		mygoui.Text(decoderInfo).Key("decoder-status").
			Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.5))
	})
}

func (s *Shell) renderCacheSettingsCard(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	usageDesc := fmt.Sprintf("当前占用 %s · %d 项（在线播放的临时缓存）。", formatBytes(snap.Cache.UsedBytes), snap.Cache.EntryCount)
	s.renderSettingsCard(tok, pal, mp, "settings-cache", "在线音频缓存", func() {
		s.renderSettingRow(tok, pal, "row-cache-cap", "在线音频缓存上限", usageDesc, func() {
			mygoui.Row().Key("cache-cap-control").Style(style.Width(228), style.Gap(12), style.Align(style.Center)).Children(func() {
				cacheGBValSignal := mygoui.NewSignal(s.cacheGBVal)
				mygoui.Slider(cacheGBValSignal, 0.5, 32.0).Key("slider-cache-cap").OnPress(s.controlPress).
					Step(0.5).
					Style(style.Grow(1)).
					Label("音频缓存上限").
					OnChange(func() {
						s.cacheGBVal = cacheGBValSignal.Peek()
						gb := math.Round(s.cacheGBVal*2) / 2
						s.lastSnapCacheGB = gb
						bytes := int64(gb * 1024 * 1024 * 1024)
						s.dispatch(domain.Action{Kind: domain.ActionSetCacheMaxBytes, Int64Value: bytes})
					})

				mygoui.Textf("%.1f GB", cacheGBValSignal).
					Style(style.Width(52), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
			})
		})

		s.renderSettingRow(tok, pal, "row-cache-actions", "缓存目录管理", snap.Storage.CacheDir, func() {
			mygoui.Row().Key("cache-action-buttons").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				s.renderChoiceChip(tok, pal, mp, "", "btn-pick-cache-dir", "更改目录", false, func() {
					s.dispatch(domain.Action{Kind: domain.ActionPickCacheDir})
				})
				if snap.Settings.CacheDir != "" {
					s.renderGhostButton(tok, pal, mp, "btn-reset-cache-dir", "恢复默认", "恢复默认缓存目录", func() {
						s.dispatch(domain.Action{Kind: domain.ActionResetCacheDir})
					})
				}
				s.renderConfirmDangerButton(tok, pal, mp, "btn-clear-cache", "清空缓存", "确认清空？", "清空在线音频缓存", func() {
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
