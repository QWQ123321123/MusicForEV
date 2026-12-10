package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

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
	if len(tracks) > 0 {
		meta.summary = fmt.Sprintf("已收录 %d 首曲目。", len(tracks))
	} else if filter.LikedOnly || filter.IncludeUnavailable || filter.MinRating > 0 || strings.TrimSpace(filter.Query) != "" {
		meta.summary = "当前筛选条件下暂无匹配曲目。"
	} else if len(folders) > 0 && !snap.LibraryBusy {
		meta.summary = "已关联本地目录，暂未发现可解码音频文件。"
	}

	mygoui.Column(c.Key("library-wrap")).
		Fill().
		Padding(tok.Metrics.SpaceMD, tok.Metrics.SpaceXL, tok.Metrics.SpaceMD, tok.Metrics.SpaceXL).
		AlignItems(mygoui.Stretch).
		Children(func() {
			mygoui.Column(c.Key("main-content-library")).
				Fill().
				MaxWidth(tok.Metrics.ContentMaxWidth).
				Gap(tok.Metrics.SpaceMD).
				AlignItems(mygoui.Stretch).
				Children(func() {
					mygoui.Box(c.Key("library-header-box")).Shrink(0).Children(func() {
						s.renderPageHeader(c, tok, pal, mp, meta)
					})

					mygoui.Row(c.Key("library-toolbar")).
						Shrink(0).
						FillWidth().
						Gap(8).
						AlignItems(mygoui.Center).
						Wrap().
						Children(func() {
							s.renderChoiceChip(c, tok, pal, mp, "", "btn-add-folder", "添加本地文件夹", true, func() {
								if !snap.LibraryBusy {
									s.dispatch(domain.Action{Kind: domain.ActionAddLocalFolder})
								}
							})
							if len(folders) > 0 {
								rescanLabel := "重新扫描"
								if snap.LibraryBusy {
									rescanLabel = "扫描中…"
								}
								s.renderGhostButton(c, tok, pal, mp, "btn-rescan-local", rescanLabel, "重新扫描本地文件夹", func() {
									if !snap.LibraryBusy {
										s.dispatch(domain.Action{Kind: domain.ActionRescanLocal})
									}
								})
							}
							if len(tracks) > 0 {
								s.renderGhostButton(c, tok, pal, mp, "btn-play-all", "全部播放", "播放全部曲库曲目", func() {
									s.dispatch(domain.Action{Kind: domain.ActionPlayLibraryIndex, Index: 0})
								})
							}
							s.renderChoiceChip(c, tok, pal, mp, "", "btn-lib-liked-only", "只看红心", filter.LikedOnly, func() {
								next := filter.Clone()
								next.LikedOnly = !next.LikedOnly
								s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
							})
							s.renderChoiceChip(c, tok, pal, mp, "", "btn-lib-show-missing", "显示缺源", filter.IncludeUnavailable, func() {
								next := filter.Clone()
								next.IncludeUnavailable = !next.IncludeUnavailable
								s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
							})
							if len(snap.Tags.All) > 0 && len(tracks) > 0 {
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-lib-batch-tag", "批量打标", s.libraryBatchOpen, func() {
									s.libraryBatchOpen = !s.libraryBatchOpen
								})
							}
							mygoui.Spacer(c)
							if snap.LibraryBusy {
								mygoui.Text(c.Key("library-status"), "正在读取标签与封面…").
									FontSize(tok.Metrics.FontXS).
									TextColor(toColor(pal.accent))
							} else if len(tracks) > 0 {
								mygoui.Textf(c, "共 %d 首", len(tracks)).
									FontSize(tok.Metrics.FontXS).
									TextColor(toColor(pal.textMuted))
							}
						})

					if len(folders) > 0 {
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
											rm := mygoui.Box(c.Key(fmt.Sprintf("folder-rm-%d", i))).
												Padding(1, 5, 1, 5).
												Radius(tok.Metrics.RadiusPill).
												Cursor(mygoui.CursorPointer).
												Role(mygoui.RoleButton).
												Label("移除文件夹 " + base).
												Focusable()
											rmColor := pal.textMuted
											if rm.Hovered() {
												rm.Background(toColor(pal.controlHoverBg))
												rmColor = tok.Colors.Danger
											}
											rm.OnClick(func() {
												if !snap.LibraryBusy {
													s.dispatch(domain.Action{Kind: domain.ActionRemoveLocalFolder, StringValue: target})
												}
											})
											rm.Children(func() {
												mygoui.Text(c, "×").FontSize(12).TextColor(toColor(rmColor))
											})
										})
								}
							})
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
						hasFilter := filter.LikedOnly || filter.IncludeUnavailable || filter.MinRating > 0 || strings.TrimSpace(filter.Query) != ""
						if !hasFilter && len(folders) == 0 {
							s.renderEmptyLibraryHero(c, tok, pal, mp, snap.LibraryBusy)
						} else {
							s.renderEmptyStateCard(c, tok, pal, mp, meta)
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
								mygoui.Text(c, "标题 / 艺人").Grow(3).MinWidth(0).FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textMuted))
								mygoui.Text(c, "专辑").Grow(2).MinWidth(0).FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textMuted))
								mygoui.Text(c, "时长").Width(52).TextAlign(mygoui.End).FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textMuted))
								mygoui.Box(c).Width(188)
							})
						mygoui.Box(c).Shrink(0).FillWidth().Height(1).Background(toColor(pal.divider))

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

								row := mygoui.Row(rc).
									FillWidth().
									Height(54).
									Padding(0, 26, 0, 16).
									Gap(12).
									AlignItems(mygoui.Center).
									Background(toColor(rowBg))

								row.Children(func() {
									if isCurrent {
										mygoui.Box(rc.Key("lib-active-bar")).
											Absolute().
											Left(4).
											Top(15).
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
											Width(36).
											Height(36).
											Radius(6).
											Clip().
											Background(toColor(pal.artworkBg)).
											Border(1, toColor(pal.controlBorder)).
											Center().
											Children(func() {
												if coverImg != nil {
													mygoui.Image(rc, coverImg).Fill().Fit(mygoui.Cover)
												} else if isCurrent {
													mygoui.Text(rc, "♪").FontSize(13).TextColor(toColor(pal.accent))
												}
											})

										mygoui.Column(rc).Grow(3).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
											titleColor := pal.textPrimary
											weight := 450
											if isCurrent {
												titleColor = pal.accent
												if tok.IsDark() && pal.hasWallpaper {
													titleColor = pal.textPrimary
												}
												weight = 600
											}
											mygoui.Text(rc, title).
												FillWidth().
												SingleLine().
												FontSize(tok.Metrics.FontBody).
												FontWeight(weight).
												TextColor(toColor(titleColor))
											mygoui.Text(rc, artist).
												FillWidth().
												SingleLine().
												FontSize(tok.Metrics.FontXS).
												TextColor(toColor(pal.textMuted))
										})

										mygoui.Box(rc).Grow(2).Shrink(1).MinWidth(0).ClipX().Children(func() {
											mygoui.Text(rc, album).
												FillWidth().
												SingleLine().
												FontSize(tok.Metrics.FontSM).
												TextColor(toColor(pal.textSecondary))
										})
									})

									mygoui.Text(rc, formatDurationMS(tr.DurationMS)).
										Shrink(0).
										Width(52).
										TextAlign(mygoui.End).
										FontSize(tok.Metrics.FontXS).
										TextColor(toColor(pal.textMuted))

									trackCopy := tr
									um := snap.TrackMeta[tr.Key]
									heartGlyph := "♡"
									heartColor := pal.textMuted
									if um.Liked {
										heartGlyph = "♥"
										heartColor = pal.accent
									}
									inspectLabel := "详情"
									inspectColor := pal.textSecondary
									if snap.InspectedKey == tr.Key {
										inspectLabel = "收起"
										inspectColor = pal.accent
									}
									mygoui.Row(rc.Key("lib-row-actions")).Shrink(0).Width(188).Justify(mygoui.End).Gap(4).AlignItems(mygoui.Center).Children(func() {
										likeBtn := mygoui.Box(rc.Key("lib-like")).
											Padding(4, 6, 4, 6).
											Radius(tok.Metrics.RadiusSM).
											Cursor(mygoui.CursorPointer).
											Role(mygoui.RoleButton).
											Label("切换红心 " + title).
											Focusable()
										likeBtn.OnClick(func() {
											cp := trackCopy
											s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &cp, BoolValue: !um.Liked})
										})
										likeBtn.Children(func() {
											mygoui.Text(rc, heartGlyph).FontSize(12).TextColor(toColor(heartColor)).NoWrap()
										})

										inspBtn := mygoui.Box(rc.Key("lib-inspect")).
											Padding(4, 6, 4, 6).
											Radius(tok.Metrics.RadiusSM).
											Cursor(mygoui.CursorPointer).
											Role(mygoui.RoleButton).
											Label("曲目详情 " + title).
											Focusable()
										inspBtn.OnClick(func() {
											s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: trackCopy.Key})
										})
										inspBtn.Children(func() {
											mygoui.Text(rc, inspectLabel).FontSize(11.5).TextColor(toColor(inspectColor)).NoWrap()
										})

										if !trackCopy.Available {
											relBtn := mygoui.Box(rc.Key("lib-relink")).
												Padding(4, 7, 4, 7).
												Radius(tok.Metrics.RadiusSM).
												Cursor(mygoui.CursorPointer).
												Role(mygoui.RoleButton).
												Label("缺源换源 " + title).
												Focusable()
											relBtn.OnClick(func() {
												cp := trackCopy
												s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: &cp})
											})
											relBtn.Children(func() {
												mygoui.Text(rc, "缺源·换源").FontSize(11.5).TextColor(toColor(tok.Colors.Danger)).NoWrap()
											})
											return
										}

										nextBtn := mygoui.Box(rc.Key("lib-next")).
											Padding(4, 7, 4, 7).
											Radius(tok.Metrics.RadiusSM).
											Cursor(mygoui.CursorPointer).
											Role(mygoui.RoleButton).
											Label("下一首播放 " + title).
											Focusable()
										nextBtn.OnClick(func() {
											cp := trackCopy
											s.dispatch(domain.Action{Kind: domain.ActionPlayNext, Track: &cp})
										})
										nextBtn.Children(func() {
											mygoui.Text(rc, "下一首").FontSize(11.5).TextColor(toColor(pal.textSecondary)).NoWrap()
										})

										enqBtn := mygoui.Box(rc.Key("lib-enqueue")).
											Padding(4, 7, 4, 7).
											Radius(tok.Metrics.RadiusSM).
											Cursor(mygoui.CursorPointer).
											Role(mygoui.RoleButton).
											Label("加入队列 " + title).
											Focusable()
										enqBtn.OnClick(func() {
											cp := trackCopy
											s.dispatch(domain.Action{Kind: domain.ActionEnqueueTrack, Track: &cp})
										})
										enqBtn.Children(func() {
											mygoui.Text(rc, "+队列").FontSize(11.5).TextColor(toColor(pal.textSecondary)).NoWrap()
										})
									})
									mygoui.Box(rc).Absolute().Right(26).Bottom(0).Left(16).Height(1).IgnoreInput(true).Background(toColor(pal.divider.WithAlpha(0.45)))
								})
							})
					})
				})
		})
}

func (s *Shell) renderProgressBar(c *mygoui.Context, pal uiPalette, mp motionProfile, handle *mygoui.Handle, key, label string, pb domain.PlaybackSnapshot, hitHeight, railHeight float32, alignTop, showLoop bool) {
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
	hasLoopA := showLoop && dur > 0 && pb.LoopStartMS > 0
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

	playIcon := iconPlay
	playStateKey := "paused"
	playLabel := labelPrefix + "播放"
	if isLoading {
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

	mygoui.Row(c.Key(prefix + "-transport")).Shrink(0).Gap(14).AlignItems(mygoui.Center).Children(func() {
		s.renderSVGIconButton(c, tok, pal, mp, prefix+"-shuffle", iconShuffle, labelPrefix+"随机播放", 30, 15, pb.Shuffle, func() {
			s.dispatch(domain.Action{Kind: domain.ActionToggleShuffle})
		})
		s.renderTransportSkipButton(c, pal, mp, prefix+"-prev", iconPrev, labelPrefix+"上一首", -1, func() {
			s.dispatch(domain.Action{Kind: domain.ActionPrevTrack})
		})

		playBtn := mygoui.Box(c.Key(prefix + "-play-circle")).
			Width(circleSize).
			Height(circleSize).
			Radius(tok.Metrics.RadiusPill).
			Cursor(mygoui.CursorPointer).
			Role(mygoui.RoleButton).
			Label(playLabel).
			Focusable().
			Center()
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
		playBtn.OnClick(func() {
			s.dispatch(domain.Action{Kind: domain.ActionTogglePlayPause})
		})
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
						if isLoading && !mp.reduced {
							ico.Rotate(ico.Loop("spin", 900_000_000, mygoui.Linear) * 360)
						}
					})
				})
		})

		s.renderTransportSkipButton(c, pal, mp, prefix+"-next", iconNext, labelPrefix+"下一首", 1, func() {
			s.dispatch(domain.Action{Kind: domain.ActionNextTrack})
		})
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
	hovered := btn.Hovered()
	pressed := btn.Pressed()
	bg := mygoui.Transparent
	fg := pal.textPrimary
	if pressed {
		bg = toColor(pal.surfaceActive)
	} else if hovered {
		bg = toColor(pal.surfaceHover)
	}
	btn.Background(bg).Transition(mp.hoverColors).OnClick(onClick)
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
			mygoui.Box(c).Shrink(0).FillWidth().Height(1).Background(toColor(pal.divider.WithAlpha(0.45)))
		}

		mygoui.Row(c.Key("player-bar-inner")).
			Grow(1).
			FillWidth().
			Padding(6, 22, 8, 18).
			Gap(16).
			AlignItems(mygoui.Center).
			Children(func() {
				// Left: rounded square artwork + single-line track caption (opens Now Playing overlay).
				mygoui.Box(c.Key("player-bar-left")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					trackTrigger := mygoui.Row(c.Key("open-now-playing")).
						Bind(&s.openOverlayHandle).
						MaxWidth(280).
						MinWidth(0).
						Gap(12).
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
							Width(46).
							Height(46).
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
					Width(400).
					Shrink(1).
					MinWidth(230).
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
									s.renderProgressBar(c, pal, mp, &s.barProgressHandle, "progress-rail", "播放进度", pb, 16, 3.5, false, false)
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
					Gap(4).
					Children(func() {
						s.renderSVGIconButton(c, tok, pal, mp, "btn-expand-np", iconLyrics, "打开播放页", 32, 16, snap.NowPlayingOpen, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleNowPlaying})
						})
						s.renderSVGIconButton(c, tok, pal, mp, "btn-toggle-queue", iconQueue, "切换播放队列", 32, 16, snap.QueueOpen, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleQueueDrawer})
						})
						volIcon := iconVolume
						volKey := "on"
						muteLabel := "静音"
						if pb.Muted || pb.Volume <= 0.001 {
							volIcon = iconVolumeMute
							volKey = "muted"
							muteLabel = "取消静音"
						}
						s.renderSwapSVGButton(c, tok, pal, mp, "btn-mute", volIcon, volKey, muteLabel, 32, 16, pb.Muted, func() {
							s.dispatch(domain.Action{Kind: domain.ActionToggleMute})
						})
						mygoui.Slider(c.Key("slider-volume"), &s.volVal, 0, 1).
							Step(0.01).
							Width(66).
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

	mygoui.Box(c.Key("queue-scrim")).
		Absolute().
		Top(0).
		Right(0).
		Bottom(tok.Metrics.PlayerBarHeight).
		Left(0).
		ZIndex(11).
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
						s.renderGhostButton(c, tok, pal, mp, "btn-clear-queue", "清空", "清空播放队列", func() {
							s.dispatch(domain.Action{Kind: domain.ActionClearQueue})
						})
					}
					s.renderGhostButton(c, tok, pal, mp, "btn-close-queue", "收起", "关闭播放队列", func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetQueueDrawerOpen, BoolValue: false})
					})
				})
			mygoui.Box(c).Shrink(0).FillWidth().Height(1).Background(toColor(pal.divider))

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
							info.Children(func() {
								titleColor := pal.textPrimary
								weight := 450
								if isCurrent {
									titleColor = pal.accent
									weight = 600
								}
								mygoui.Text(rc, title).
									MaxLines(1).
									NoWrap().
									Ellipsis("…").
									FontSize(tok.Metrics.FontSM).
									FontWeight(weight).
									TextColor(toColor(titleColor))
								mygoui.Text(rc, artist).
									MaxLines(1).
									NoWrap().
									Ellipsis("…").
									FontSize(tok.Metrics.FontXS).
									TextColor(toColor(pal.textMuted))
							})

							rm := mygoui.Box(rc.Key("queue-rm")).
								Shrink(0).
								Padding(4, 7, 4, 7).
								Radius(tok.Metrics.RadiusSM).
								Cursor(mygoui.CursorPointer).
								Role(mygoui.RoleButton).
								Label(fmt.Sprintf("从队列移除 %s", title)).
								Focusable()
							rm.OnClick(func() {
								s.dispatch(domain.Action{Kind: domain.ActionRemoveQueueIndex, Index: idx})
							})
							rm.Children(func() {
								mygoui.Text(rc, "×").FontSize(13).TextColor(toColor(pal.textMuted))
							})
							mygoui.Box(rc).Absolute().Right(24).Bottom(0).Left(18).Height(1).IgnoreInput(true).Background(toColor(pal.divider.WithAlpha(0.40)))
						})
				})
		})
}

func (s *Shell) renderNowPlayingOverlay(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	pb := snap.Playback
	bar := c.TitleBar()
	topHeight := max(bar.Height, tok.Metrics.TitleBarMinHeight) + 12
	discColor := toColor(tok.Colors.VinylDisc)
	grooveColor := toColor(tok.Colors.VinylGroove)
	labelColor := toColor(tok.Colors.ArtworkPlaceholder)
	spindleColor := toColor(tok.Colors.OverlayBg)
	borderColor := toColor(pal.borderStrong)
	overlayBg := tok.Colors.OverlayBg
	syncedOverlay := pal.hasWallpaper && snap.Settings.Wallpaper.ApplyToNowPlaying
	if syncedOverlay {
		overlayAlpha := min(max(float32(snap.Settings.Wallpaper.ScrimOpacity)+0.38, 0.62), 0.90)
		overlayBg = tok.Colors.OverlayBg.WithAlpha(overlayAlpha)
	}
	dismiss := func() {
		s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: false})
	}

	title := "暂未播放曲目"
	subtitle := "从全部曲库选择本地音频即可开始试听"
	var coverImg mygoui.ImageSource
	hasTrack := pb.Current != nil
	if hasTrack {
		title = trackDisplayTitle(*pb.Current)
		subtitle = trackArtistAlbum(*pb.Current)
		coverImg = s.coverImage(pb.Current.CoverRef)
	}

	mygoui.Column(c.Key("now-playing-overlay")).
		Absolute().
		Top(0).
		Right(0).
		Bottom(0).
		Left(0).
		ZIndex(20).
		Background(toColor(overlayBg)).
		Transition(mp.overlay).
		AlignItems(mygoui.Stretch).
		Children(func() {
			mygoui.Row(c.Key("np-header")).
				FillWidth().
				Height(topHeight+28).
				Padding(max(bar.Bottom-2, 20), 28, 8, 28).
				AlignItems(mygoui.Center).
				DragWindow().
				Children(func() {
					mygoui.Row(c.Key("np-header-left")).Grow(1).AlignItems(mygoui.Center).Children(func() {
						closeBtn := mygoui.Row(c.Key("close-now-playing")).
							Bind(&s.closeOverlayHandle).
							Padding(8, 18, 8, 14).
							Gap(7).
							AlignItems(mygoui.Center).
							Radius(tok.Metrics.RadiusPill).
							Border(1, toColor(pal.borderStrong)).
							Cursor(mygoui.CursorPointer).
							Role(mygoui.RoleButton).
							Label("收起正在播放").
							Focusable()
						closeHovered := closeBtn.Hovered()
						closePressed := closeBtn.Pressed()
						btnBg := pal.controlBg
						if closePressed {
							btnBg = pal.surfaceActive
						} else if closeHovered {
							btnBg = pal.controlHoverBg
						}
						closeBtn.Background(toColor(btnBg)).Transition(mp.hoverColors)
						applyButtonPose(closeBtn, mp, closeHovered, closePressed, mygoui.Pose{Y: 1, Scale: 1.03}, mygoui.Pose{Y: 2.5, Scale: 0.94})
						closeBtn.OnClick(dismiss)
						closeBtn.Children(func() {
							chev := mygoui.Text(c.Key("close-np-chev"), "⌄").FontSize(15).FontWeight(600).TextColor(toColor(pal.textPrimary))
							applyButtonPose(chev, mp, closeHovered, closePressed, mygoui.Pose{Y: 1.5}, mygoui.Pose{Y: 3})
							mygoui.Text(c, "收起").FontSize(tok.Metrics.FontSM).FontWeight(500).TextColor(toColor(pal.textPrimary)).NoWrap()
						})
					})

					grabber := mygoui.Column(c.Key("np-grabber")).
						Padding(8, 24, 6, 24).
						Gap(8).
						Center().
						Cursor(mygoui.CursorPointer).
						Role(mygoui.RoleButton).
						Label("下拉收起正在播放").
						Focusable()
					grabHovered := grabber.Hovered()
					grabPressed := grabber.Pressed()
					barColor := pal.borderStrong
					if grabHovered || grabPressed {
						barColor = pal.accent
					}
					grabber.OnClick(dismiss)
					grabber.Children(func() {
						pill := mygoui.Box(c.Key("np-grabber-pill")).
							Width(52).
							Height(4.5).
							Radius(tok.Metrics.RadiusPill).
							Background(toColor(barColor)).
							Transition(mp.hoverColors)
						applyButtonPose(pill, mp, grabHovered, grabPressed, mygoui.Pose{Scale: 1.08}, mygoui.Pose{Y: 2.5, Scale: 0.94})
						mygoui.Row(c.Key("np-grabber-label")).Gap(6).AlignItems(mygoui.Center).Children(func() {
							mygoui.Text(c, "Now Playing").
								Font(tok.Fonts.Display).
								FontSize(17).
								FontWeight(400).
								LetterSpacing(0.5).
								NoWrap().
								TextColor(toColor(pal.textPrimary))
							mygoui.Text(c, "· "+snap.Settings.NowPlayingSkin).
								Font(tok.Fonts.Editorial).
								Italic().
								FontSize(tok.Metrics.FontXS).
								LetterSpacing(0.5).
								NoWrap().
								TextColor(toColor(pal.textSecondary))
						})
					})

					mygoui.Box(c.Key("np-header-right")).Grow(1)
				})

			mygoui.Column(c.Key("np-body")).
				Grow(1).
				FillWidth().
				Center().
				Gap(22).
				Padding(0, tok.Metrics.SpaceXL, tok.Metrics.SpaceXL+12, tok.Metrics.SpaceXL).
				Children(func() {
					const discSize float32 = 224
					labelSize := discSize * 0.42
					mygoui.Box(c.Key("np-vinyl-preview")).
						Width(discSize).
						Height(discSize).
						Center().
						Draw(func(p *mygoui.Painter, r mygoui.Rect) {
							size := min(r.W, r.H)
							ox := r.X + (r.W-size)/2
							oy := r.Y + (r.H-size)/2
							discRect := mygoui.Rect{X: ox, Y: oy, W: size, H: size}
							p.Fill(discRect, discColor, size/2)
							p.Stroke(discRect, borderColor, size/2, 1)
							for _, inset := range [4]float32{16, 30, 44, 56} {
								gs := size - inset*2
								p.Stroke(mygoui.Rect{X: ox + inset, Y: oy + inset, W: gs, H: gs}, grooveColor, gs/2, 1)
							}
							ls := size * 0.42
							lo := (size - ls) / 2
							p.Fill(mygoui.Rect{X: ox + lo, Y: oy + lo, W: ls, H: ls}, labelColor, ls/2)
							if coverImg == nil {
								ss := float32(10)
								so := (size - ss) / 2
								p.Fill(mygoui.Rect{X: ox + so, Y: oy + so, W: ss, H: ss}, spindleColor, ss/2)
							}
						}).
						Children(func() {
							if coverImg != nil {
								mygoui.Box(c.Key("np-vinyl-art")).
									Width(labelSize).
									Height(labelSize).
									Radius(labelSize / 2).
									Clip().
									Center().
									Children(func() {
										mygoui.Image(c, coverImg).Fill().Fit(mygoui.Cover)
										mygoui.Box(c).
											Absolute().
											Width(10).
											Height(10).
											Radius(5).
											Background(spindleColor)
									})
							}
						})

					mygoui.Column(c.Key("np-caption")).FillWidth().MaxWidth(520).Center().Gap(6).Children(func() {
						mygoui.Text(c, title).
							MaxLines(1).
							NoWrap().
							Ellipsis("…").
							FontSize(22).
							FontWeight(500).
							TextColor(toColor(pal.textPrimary))
						mygoui.Text(c, subtitle).
							MaxLines(1).
							NoWrap().
							Ellipsis("…").
							FontSize(tok.Metrics.FontSM).
							TextColor(toColor(pal.textSecondary))
						if snap.CurrentLyrics != nil && len(snap.CurrentLyrics.Lines) > 0 {
							lineIdx := snap.CurrentLyrics.ActiveLineIndex(pb.PositionMS)
							if lineIdx < 0 {
								lineIdx = 0
							}
							ln := snap.CurrentLyrics.Lines[lineIdx]
							mygoui.Column(c.Key("np-lyric-preview")).Center().Gap(3).Padding(8, 0, 0, 0).Children(func() {
								mygoui.Text(c, ln.Text).
									MaxLines(1).
									NoWrap().
									Ellipsis("…").
									FontSize(tok.Metrics.FontBody).
									TextColor(toColor(pal.textPrimary))
								if ln.Translation != "" {
									mygoui.Text(c, ln.Translation).
										MaxLines(1).
										NoWrap().
										Ellipsis("…").
										FontSize(tok.Metrics.FontXS).
										TextColor(toColor(pal.textMuted))
								}
							})
						}
					})

					mygoui.Column(c.Key("np-progress-wrap")).FillWidth().MaxWidth(480).Gap(4).Children(func() {
						s.renderProgressBar(c, pal, mp, &s.npProgressHandle, "np-progress", "播放页进度", pb, 16, 3, false, true)
						mygoui.Row(c.Key("np-times")).FillWidth().AlignItems(mygoui.Center).Children(func() {
							mygoui.Text(c, formatDurationMS(pb.PositionMS)).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
							mygoui.Spacer(c)
							if pb.LoopActive {
								mygoui.Textf(c, "AB %s – %s", formatDurationMS(pb.LoopStartMS), formatDurationMS(pb.LoopEndMS)).
									FontSize(tok.Metrics.FontXS).
									TextColor(toColor(pal.accent))
								mygoui.Spacer(c)
							} else if pb.LoopStartMS > 0 {
								mygoui.Textf(c, "A %s", formatDurationMS(pb.LoopStartMS)).
									FontSize(tok.Metrics.FontXS).
									TextColor(toColor(pal.accent))
								mygoui.Spacer(c)
							}
							mygoui.Text(c, formatDurationMS(pb.DurationMS)).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
						})
					})

					s.renderTransportControls(c, tok, pal, mp, "np", "播放页", pb, 44)

					mygoui.Column(c.Key("np-tuning-strip")).
						FillWidth().
						MaxWidth(580).
						Padding(12, 16, 12, 16).
						Gap(10).
						Radius(tok.Metrics.RadiusMD).
						Background(toColor(pal.cardBg)).
						Border(1, toColor(pal.border)).
						Children(func() {
							mygoui.Row(c.Key("np-speed-row")).FillWidth().Gap(6).AlignItems(mygoui.Center).Wrap().Children(func() {
								mygoui.Text(c, "倍速").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(36)
								curSpeed := snap.Settings.PlaybackSpeed
								for _, sp := range playbackSpeedPresets {
									target := sp
									lbl := fmt.Sprintf("%g×", target)
									s.renderChoiceChip(c, tok, pal, mp, "np-speed", fmt.Sprintf("speed-%g", target), lbl, math.Abs(curSpeed-target) < 0.01, func() {
										s.dispatch(domain.Action{Kind: domain.ActionSetPlaybackSpeed, FloatValue: target})
									})
								}
								mygoui.Spacer(c)
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-preserve-pitch", "不变调", snap.Settings.PreservesPitch, func() {
									s.dispatch(domain.Action{Kind: domain.ActionTogglePreservesPitch})
								})
							})

							mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))

							mygoui.Row(c.Key("np-ab-gain-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
								mygoui.Text(c, "复读").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(36)
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-loop-a", "设 A", pb.LoopStartMS > 0, func() {
									if hasTrack {
										s.dispatch(domain.Action{Kind: domain.ActionSetLoopPointA})
									}
								})
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-loop-b", "设 B", pb.LoopActive, func() {
									if hasTrack {
										s.dispatch(domain.Action{Kind: domain.ActionSetLoopPointB})
									}
								})
								if pb.LoopStartMS > 0 || pb.LoopActive {
									s.renderGhostButton(c, tok, pal, mp, "btn-loop-clear", "清除 AB", "清除 AB 复读", func() {
										s.dispatch(domain.Action{Kind: domain.ActionClearLoopRange})
									})
								}

								mygoui.Spacer(c)

								mygoui.Text(c, "增益").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
								curGain := pb.TrackGainDB
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-gain-dec", "−", false, func() {
									if hasTrack {
										s.dispatch(domain.Action{Kind: domain.ActionSetTrackGainDB, FloatValue: curGain - 0.5})
									}
								})
								gainText := fmt.Sprintf("%+.1f dB", curGain)
								if math.Abs(curGain) < 0.05 {
									gainText = "0.0 dB"
								}
								s.renderGhostButton(c, tok, pal, mp, "btn-gain-reset", gainText, "重置单曲增益", func() {
									if hasTrack {
										s.dispatch(domain.Action{Kind: domain.ActionSetTrackGainDB, FloatValue: 0})
									}
								})
								s.renderChoiceChip(c, tok, pal, mp, "", "btn-gain-inc", "+", false, func() {
									if hasTrack {
										s.dispatch(domain.Action{Kind: domain.ActionSetTrackGainDB, FloatValue: curGain + 0.5})
									}
								})
							})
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
	usageDesc := fmt.Sprintf("当前占用 %s · %d 项（用于在线流媒体的 256 KiB 分片 LRU 磁盘缓存）。", formatBytes(snap.Cache.UsedBytes), snap.Cache.EntryCount)
	decoderInfo := "内置纯 Go 解码：WAV / FLAC / MP3 / Ogg Vorbis / MP4（当前为 -tags noaac 构建，已排除 AAC 解码器）。"
	if snap.Playback.AACSupported {
		decoderInfo = "内置纯 Go 解码：WAV / FLAC / MP3 / Ogg Vorbis / MP4 / AAC-LC（默认启用，不支持 HE-AAC）。"
	}

	s.renderSettingsCard(c, tok, pal, mp, "settings-playback", "播放与缓存", func() {
		s.renderSettingRow(c, tok, pal, "row-crossfade-on", "切歌平滑淡变（Crossfade）", "自动切至下一首时启用双播放器重叠淡出淡入；单曲循环与 AB 复读期间自动暂停淡变。", func() {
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
				s.renderGhostButton(c, tok, pal, mp, "btn-clear-cache", "清空缓存", "清空在线音频缓存", func() {
					s.dispatch(domain.Action{Kind: domain.ActionClearAudioCache})
				})
			})
		})

		s.renderLyricsPriorityRow(c, tok, pal, mp, snap)

		mygoui.Text(c.Key("decoder-status"), decoderInfo).
			FontSize(tok.Metrics.FontXS).
			TextColor(toColor(pal.textMuted)).
			LineHeight(1.5)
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
