package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

const (
	npTabLyrics = "lyrics"
	npTabQueue  = "queue"
	npTabTuning = "tuning"
)

func (s *Shell) advanceVinylRotation(trackKey domain.TrackKey, playing, reduced bool) {
	if trackKey != s.vinylTrackKey {
		s.vinylTrackKey = trackKey
		s.vinylAngleDeg = 0
		s.vinylLastFrame = time.Time{}
	}
	if !playing || reduced {
		s.vinylLastFrame = time.Time{}
		return
	}
	now := time.Now()
	if !s.vinylLastFrame.IsZero() {
		dt := now.Sub(s.vinylLastFrame).Seconds()
		if dt > 0 {
			if dt > 0.08 {
				dt = 0.08
			}
			// Calm ~20s per full revolution (~18 deg/s) keeps cover artwork and grooves smooth and readable.
			s.vinylAngleDeg = math.Mod(s.vinylAngleDeg+dt*18.0, 360.0)
		}
	}
	s.vinylLastFrame = now
}

func (s *Shell) activeNowPlayingTab() string {
	switch s.nowPlayingTab {
	case npTabQueue, npTabTuning:
		return s.nowPlayingTab
	default:
		return npTabLyrics
	}
}

func (s *Shell) renderNowPlayingOverlay(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	pb := snap.Playback
	bar := c.TitleBar()
	topPad := max(bar.Bottom, 18)
	isPlaying := pb.Status == domain.PlaybackPlaying
	hasTrack := pb.Current != nil

	var curKey domain.TrackKey
	title := "暂未播放曲目"
	subtitle := "从曲库、专辑或发现页点击曲目开始聆听"
	var coverImg mygoui.ImageSource
	if hasTrack {
		curKey = pb.Current.Key
		title = trackDisplayTitle(*pb.Current)
		subtitle = trackArtistAlbum(*pb.Current)
		coverImg = s.coverImage(pb.Current.CoverRef)
	}
	s.advanceVinylRotation(curKey, isPlaying, mp.reduced)

	overlayBg := tok.Colors.OverlayBg
	syncedOverlay := pal.hasWallpaper && snap.Settings.Wallpaper.ApplyToNowPlaying
	if syncedOverlay {
		overlayAlpha := min(max(float32(snap.Settings.Wallpaper.ScrimOpacity)+0.38, 0.62), 0.90)
		overlayBg = tok.Colors.OverlayBg.WithAlpha(overlayAlpha)
	}
	dismiss := func() {
		s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: false})
	}
	activeTab := s.activeNowPlayingTab()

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
			// Top bar: left pill tabs (歌词 / 待播清单 / 音效与复读), centered minimal down-chevron collapse, right gothic mark.
			mygoui.Row(c.Key("np-header")).
				Shrink(0).
				FillWidth().
				Padding(topPad, max(bar.Right+24, 32), 10, 32).
				AlignItems(mygoui.Center).
				DragWindow().
				Children(func() {
					mygoui.Row(c.Key("np-header-left")).Grow(1).MinWidth(0).Gap(6).AlignItems(mygoui.Center).Children(func() {
						tabs := []struct {
							id    string
							label string
						}{
							{npTabLyrics, "歌词"},
							{npTabQueue, "待播清单"},
							{npTabTuning, "音效与复读"},
						}
						for _, t := range tabs {
							item := t
							s.renderChoiceChip(c, tok, pal, mp, "np-tab", "np-tab-"+item.id, item.label, activeTab == item.id, func() {
								s.nowPlayingTab = item.id
							})
						}
					})

					mygoui.Column(c.Key("np-header-center")).Shrink(0).Gap(2).AlignItems(mygoui.Center).Children(func() {
						grabber := mygoui.Box(c.Key("np-grabber")).
							Width(64).
							Height(10).
							Cursor(mygoui.CursorPointer).
							Role(mygoui.RoleButton).
							Label("下拉收起正在播放").
							Focusable().
							Center()
						grabHovered := grabber.Hovered()
						grabPressed := grabber.Pressed()
						grabColor := pal.borderStrong
						if grabHovered || grabPressed {
							grabColor = pal.accent
						}
						grabber.OnClick(dismiss)
						applyButtonPose(grabber, mp, grabHovered, grabPressed, mygoui.Pose{Scale: 1.06}, mygoui.Pose{Y: 2, Scale: 0.94})
						grabber.Children(func() {
							mygoui.Box(c.Key("np-grabber-pill")).
								Width(40).
								Height(3).
								Radius(tok.Metrics.RadiusPill).
								IgnoreInput(true).
								Background(toColor(grabColor)).
								Transition(mp.hoverColors)
						})

						closeBtn := mygoui.Box(c.Key("close-now-playing")).
							Bind(&s.closeOverlayHandle).
							Width(44).
							Height(30).
							Radius(tok.Metrics.RadiusPill).
							Cursor(mygoui.CursorPointer).
							Role(mygoui.RoleButton).
							Label("收起正在播放").
							Focusable().
							Center()
						closeHovered := closeBtn.Hovered()
						closePressed := closeBtn.Pressed()
						closeBg := mygoui.Transparent
						closeFg := pal.textMuted
						if closePressed {
							closeBg = toColor(pal.surfaceActive)
							closeFg = pal.textPrimary
						} else if closeHovered {
							closeBg = toColor(pal.surfaceHover)
							closeFg = pal.textPrimary
						}
						closeBtn.Background(closeBg).Transition(mp.hoverColors).OnClick(dismiss)
						applyButtonPose(closeBtn, mp, closeHovered, closePressed, mygoui.Pose{Y: 1.5, Scale: 1.06}, mygoui.Pose{Y: 3, Scale: 0.92})
						closeBtn.Children(func() {
							mygoui.Icon(c, iconChevronDown).Width(18).Height(18).TextColor(toColor(closeFg))
						})
					})

					mygoui.Row(c.Key("np-header-right")).Grow(1).MinWidth(0).Justify(mygoui.End).AlignItems(mygoui.Center).Children(func() {
						mygoui.Text(c, "Now Playing").
							Font(tok.Fonts.Display).
							FontSize(17).
							FontWeight(400).
							LetterSpacing(0.5).
							NoWrap().
							TextColor(toColor(pal.textMuted))
					})
				})

			// Two-column immersive stage (spinning vinyl + player controls left, synced scrolling lyrics / queue / tuning right).
			mygoui.Row(c.Key("np-stage")).
				Grow(1).
				MinHeight(0).
				FillWidth().
				Padding(12, 48, 36, 48).
				Gap(48).
				AlignItems(mygoui.Stretch).
				Children(func() {
					s.renderNowPlayingLeftColumn(c, tok, pal, mp, snap, hasTrack, isPlaying, title, subtitle, coverImg)
					mygoui.Column(c.Key("np-right-stage")).
						Grow(1).
						Shrink(1).
						MinWidth(0).
						FillHeight().
						AlignItems(mygoui.Stretch).
						Children(func() {
							switch activeTab {
							case npTabQueue:
								s.renderNowPlayingQueuePanel(c, tok, pal, mp, pb)
							case npTabTuning:
								s.renderNowPlayingTuningPanel(c, tok, pal, mp, snap, hasTrack)
							default:
								s.renderNowPlayingLyricsPanel(c, tok, pal, mp, snap, curKey, hasTrack)
							}
						})
				})
		})
}

func (s *Shell) renderNowPlayingLeftColumn(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, hasTrack, isPlaying bool, title, subtitle string, coverImg mygoui.ImageSource) {
	pb := snap.Playback
	um := domain.TrackUserSummary{}
	if hasTrack {
		um = snap.TrackMeta[pb.Current.Key]
	}

	mygoui.Column(c.Key("np-left-col")).
		Width(372).
		Shrink(0).
		FillHeight().
		Justify(mygoui.Center).
		AlignItems(mygoui.Center).
		Gap(22).
		Children(func() {
			s.renderSpinningVinylPlatter(c, tok, pal, mp, coverImg, isPlaying)

			// Title + artist + heart toggle aligned cleanly beneath the vinyl platter.
			mygoui.Column(c.Key("np-left-controls")).FillWidth().MaxWidth(348).Gap(14).AlignItems(mygoui.Stretch).Children(func() {
				mygoui.Row(c.Key("np-caption-row")).FillWidth().Gap(10).AlignItems(mygoui.Center).Children(func() {
					mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(3).Children(func() {
						mygoui.Text(c, title).
							FillWidth().
							SingleLine().
							FontSize(20).
							FontWeight(600).
							TextColor(toColor(pal.textPrimary))
						mygoui.Text(c, subtitle).
							FillWidth().
							SingleLine().
							FontSize(tok.Metrics.FontSM).
							TextColor(toColor(pal.textMuted))
					})
					if hasTrack {
						heartIcon := iconHeart
						if um.Liked {
							heartIcon = iconHeartFilled
						}
						trCopy := *pb.Current
						s.renderSVGIconButton(c, tok, pal, mp, "np-like-btn", heartIcon, "切换红心 "+title, 34, 18, um.Liked, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &trCopy, BoolValue: !um.Liked})
						})
					}
				})

				// Progress rail + elapsed / remaining readout.
				mygoui.Column(c.Key("np-progress-wrap")).FillWidth().Gap(4).Children(func() {
					s.renderProgressBar(c, pal, mp, &s.npProgressHandle, "np-progress", "播放页进度", pb, 16, 3.5, false, true)
					remainingText := formatCompactDurationMS(pb.DurationMS)
					if pb.DurationMS > 0 && pb.PositionMS > 0 {
						rem := max(pb.DurationMS-pb.PositionMS, 0)
						remainingText = "-" + formatCompactDurationMS(rem)
					}
					mygoui.Row(c.Key("np-times")).FillWidth().AlignItems(mygoui.Center).Children(func() {
						mygoui.Text(c, formatCompactDurationMS(pb.PositionMS)).FontSize(11.5).TextColor(toColor(pal.textMuted)).NoWrap()
						mygoui.Spacer(c)
						if pb.LoopActive {
							mygoui.Textf(c, "AB %s – %s", formatCompactDurationMS(pb.LoopStartMS), formatCompactDurationMS(pb.LoopEndMS)).
								FontSize(11.5).
								TextColor(toColor(pal.accent)).
								NoWrap()
							mygoui.Spacer(c)
						} else if pb.LoopStartMS > 0 {
							mygoui.Textf(c, "A %s", formatCompactDurationMS(pb.LoopStartMS)).
								FontSize(11.5).
								TextColor(toColor(pal.accent)).
								NoWrap()
							mygoui.Spacer(c)
						}
						mygoui.Text(c, remainingText).FontSize(11.5).TextColor(toColor(pal.textMuted)).NoWrap()
					})
				})

				// Transport buttons centered.
				mygoui.Row(c.Key("np-transport-center")).FillWidth().Justify(mygoui.Center).Children(func() {
					s.renderTransportControls(c, tok, pal, mp, "np", "播放页", pb, 44)
				})

				// Compact volume control directly beneath transport (matching Image 4).
				mygoui.Row(c.Key("np-volume-row")).FillWidth().Gap(10).AlignItems(mygoui.Center).Padding(2, 16, 0, 16).Children(func() {
					volIcon := iconVolume
					volKey := "on"
					muteLabel := "播放页静音"
					if pb.Muted || pb.Volume <= 0.001 {
						volIcon = iconVolumeMute
						volKey = "muted"
						muteLabel = "播放页取消静音"
					}
					s.renderSwapSVGButton(c, tok, pal, mp, "np-btn-mute", volIcon, volKey, muteLabel, 28, 15, pb.Muted, func() {
						s.dispatch(domain.Action{Kind: domain.ActionToggleMute})
					})
					mygoui.Slider(c.Key("np-slider-volume"), &s.volVal, 0, 1).
						Step(0.01).
						Grow(1).
						Label("播放页音量").
						OnChange(func() {
							val := math.Round(s.volVal*100) / 100
							s.lastSnapVol = val
							s.dispatch(domain.Action{Kind: domain.ActionSetVolume, FloatValue: val})
						})
				})
			})
		})
}

func (s *Shell) renderSpinningVinylPlatter(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, coverImg mygoui.ImageSource, isPlaying bool) {
	if isPlaying && !mp.reduced {
		// The angle is model state advanced during View, so request a rebuilding frame.
		c.AnimationFrame()
	}
	const (
		stageSize float32 = 304
		discSize  float32 = 272
		labelSize float32 = 122
	)
	discColor := toColor(tok.Colors.VinylDisc)
	grooveColor := toColor(tok.Colors.VinylGroove)
	labelColor := toColor(tok.Colors.ArtworkPlaceholder)
	spindleColor := toColor(tok.Colors.OverlayBg)
	rimColor := toColor(pal.borderStrong)
	markColor := toColor(pal.accent.WithAlpha(0.75))
	armMetal := toColor(pal.textSecondary)
	armPivot := toColor(pal.borderStrong)
	armHub := toColor(pal.controlBg)
	shadowCol := theme.Color{R: 16, G: 14, B: 12, A: 0.22}
	if tok.IsDark() {
		shadowCol = theme.Color{R: 0, G: 0, B: 0, A: 0.48}
	}

	mygoui.Box(c.Key("np-vinyl-stage")).
		Width(stageSize).
		Height(stageSize).
		Center().
		Children(func() {
			// Rotating vinyl disc + center circular album artwork (pauses smoothly at exact angle).
			disc := mygoui.Box(c.Key("np-vinyl-preview")).
				Width(discSize).
				Height(discSize).
				Radius(discSize/2).
				Shadow(0, 16, 40, 0, toColor(shadowCol)).
				Center().
				Transform(mygoui.Rotation(float32(s.vinylAngleDeg))).
				Draw(func(p *mygoui.Painter, r mygoui.Rect) {
					size := min(r.W, r.H)
					ox := r.X + (r.W-size)/2
					oy := r.Y + (r.H-size)/2
					discRect := mygoui.Rect{X: ox, Y: oy, W: size, H: size}
					p.Fill(discRect, discColor, size/2)
					p.Stroke(discRect, rimColor, size/2, 1.2)
					for _, inset := range [6]float32{12, 23, 34, 45, 56, 67} {
						gs := size - inset*2
						p.Stroke(mygoui.Rect{X: ox + inset, Y: oy + inset, W: gs, H: gs}, grooveColor, gs/2, 0.9)
					}
					// Subtle index ticks on the vinyl run-out make rotation clearly legible even without cover art.
					cx := ox + size/2
					cy := oy + size/2
					p.Line(cx, oy+14, cx, oy+26, 1.5, toColor(theme.Color{R: 255, G: 255, B: 255, A: 0.14}))
					p.Line(cx, oy+size-26, cx, oy+size-14, 1.5, toColor(theme.Color{R: 255, G: 255, B: 255, A: 0.14}))

					ls := labelSize
					lo := (size - ls) / 2
					p.Fill(mygoui.Rect{X: ox + lo, Y: oy + lo, W: ls, H: ls}, labelColor, ls/2)
					p.Stroke(mygoui.Rect{X: ox + lo, Y: oy + lo, W: ls, H: ls}, rimColor, ls/2, 1)
					if coverImg == nil {
						// Minimalist record label ring + orientation dot so coverless tracks visibly turn.
						p.Stroke(mygoui.Rect{X: ox + lo + 12, Y: oy + lo + 12, W: ls - 24, H: ls - 24}, rimColor, (ls-24)/2, 1)
						p.Fill(mygoui.Rect{X: cx - 3, Y: oy + lo + 18, W: 6, H: 6}, markColor, 3)
						p.Fill(mygoui.Rect{X: cx - 6, Y: cy - 6, W: 12, H: 12}, spindleColor, 6)
						p.Stroke(mygoui.Rect{X: cx - 6, Y: cy - 6, W: 12, H: 12}, rimColor, 6, 1)
					}
				})
			disc.Children(func() {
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
								Width(14).
								Height(14).
								Radius(7).
								Background(spindleColor).
								Border(1.5, rimColor)
						})
				}
			})

			// Animated minimalist tonearm: swings smoothly onto the record when playing, lifts off when paused.
			armTarget := float32(-26)
			if isPlaying {
				armTarget = 0
			}
			arm := mygoui.Box(c.Key("np-vinyl-tonearm")).
				Absolute().
				Top(4).
				Right(4).
				Width(76).
				Height(148).
				IgnoreInput(true).
				TransformOrigin(0.74, 0.14)
			armAngle := armTarget
			if !mp.reduced {
				armAngle = arm.AnimateTo("tonearm", armTarget, mygoui.Animation{Duration: 360 * time.Millisecond, Ease: mygoui.EaseOut})
			}
			arm.Transform(mygoui.Rotation(armAngle)).
				Draw(func(p *mygoui.Painter, r mygoui.Rect) {
					px := r.X + r.W*0.74
					py := r.Y + r.H*0.14
					elbowX := r.X + r.W*0.56
					elbowY := r.Y + r.H*0.68
					tipX := r.X + r.W*0.26
					tipY := r.Y + r.H*0.86

					p.Line(px, py, elbowX, elbowY, 3.2, armMetal)
					p.Line(elbowX, elbowY, tipX, tipY, 2.8, armMetal)
					// Headshell cartridge tip.
					p.Fill(mygoui.Rect{X: tipX - 5, Y: tipY - 4, W: 11, H: 14}, discColor, 3)
					p.Stroke(mygoui.Rect{X: tipX - 5, Y: tipY - 4, W: 11, H: 14}, armMetal, 3, 1)
					// Gimbal pivot base.
					p.Fill(mygoui.Rect{X: px - 12, Y: py - 12, W: 24, H: 24}, armHub, 12)
					p.Stroke(mygoui.Rect{X: px - 12, Y: py - 12, W: 24, H: 24}, armPivot, 12, 1.5)
					p.Fill(mygoui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, armMetal, 4)
				})
		})
}

func (s *Shell) renderNowPlayingLyricsPanel(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, trackKey domain.TrackKey, hasTrack bool) {
	pb := snap.Playback
	if snap.LyricsBusy {
		mygoui.Column(c.Key("np-lyrics-loading")).Fill().Center().Gap(10).Children(func() {
			spin := mygoui.Icon(c, iconLoader).Width(22).Height(22).TextColor(toColor(pal.textMuted))
			if !mp.reduced {
				spin.Rotate(spin.Loop("lyr-spin", 900_000_000, mygoui.Linear) * 360)
			}
			mygoui.Text(c, "正在匹配歌词…").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
		})
		return
	}

	doc := snap.CurrentLyrics
	if doc == nil || len(doc.Lines) == 0 {
		mygoui.Column(c.Key("np-lyrics-empty")).Fill().Center().Gap(10).Padding(24, 32, 48, 32).Children(func() {
			mygoui.Icon(c, iconLyrics).Width(32).Height(32).TextColor(toColor(pal.textMuted.WithAlpha(0.55)))
			mygoui.Text(c, "纯音乐或暂未匹配到歌词").
				FontSize(18).
				FontWeight(500).
				TextColor(toColor(pal.textSecondary))
			mygoui.Text(c, "支持音频同目录 .lrc、MP3/FLAC/OGG/M4A 内嵌歌词，以及已启用的歌词插件。").
				FontSize(tok.Metrics.FontSM).
				TextColor(toColor(pal.textMuted)).
				TextAlign(mygoui.Center).
				LineHeight(1.6)
			if hasTrack {
				mygoui.Box(c).Padding(6, 0, 0, 0).Children(func() {
					s.renderChoiceChip(c, tok, pal, mp, "", "np-lyrics-refresh", "重新获取歌词", false, func() {
						s.dispatch(domain.Action{Kind: domain.ActionRefreshLyrics})
					})
				})
			}
		})
		return
	}

	activeIdx := doc.ActiveLineIndex(pb.PositionMS)
	if activeIdx < 0 {
		activeIdx = 0
	}
	shouldAutoScroll := !s.npWasOpen || s.lyricScrollTrack != trackKey || s.lyricScrollLine != activeIdx
	if shouldAutoScroll {
		s.lyricScrollTrack = trackKey
		s.lyricScrollLine = activeIdx
	}

	brightCol := toColor(pal.textPrimary)
	activeDimCol := toColor(pal.textPrimary.WithAlpha(0.42))
	inactiveCol := toColor(pal.textPrimary.WithAlpha(0.34))
	inactiveHoverCol := toColor(pal.textPrimary.WithAlpha(0.68))
	activeTransCol := toColor(pal.textPrimary.WithAlpha(0.68))
	inactiveTransCol := toColor(pal.textPrimary.WithAlpha(0.26))
	isTimed := doc.Format != domain.LyricFormatPlain

	mygoui.Scroll(c.Key("np-lyrics-scroll")).Grow(1).MinHeight(0).FillWidth().Scrollbars(false).Children(func() {
		mygoui.Column(c.Key("np-lyrics-list")).
			FillWidth().
			Padding(110, 24, 160, 8).
			Gap(18).
			AlignItems(mygoui.Stretch).
			Children(func() {
				for i, line := range doc.Lines {
					idx := i
					ln := line
					isActive := idx == activeIdx
					text := strings.TrimSpace(ln.Text)
					if text == "" {
						text = "· · ·"
					}

					row := mygoui.Column(c.Key(fmt.Sprintf("np-lyric-line-%s-%d", trackKey, idx))).
						FillWidth().
						Padding(6, 12, 6, 12).
						Gap(5).
						Radius(tok.Metrics.RadiusSM).
						AlignItems(mygoui.Stretch)
					if isTimed {
						row.Cursor(mygoui.CursorPointer).
							Role(mygoui.RoleButton).
							Label("跳转到歌词 " + text).
							Focusable().
							OnClick(func() {
								s.dispatch(domain.Action{Kind: domain.ActionSeekMS, Int64Value: ln.StartMS})
							})
					}
					hovered := row.Hovered()
					if hovered && isTimed {
						row.Background(toColor(pal.surfaceHover))
					}
					if isActive && shouldAutoScroll {
						row.ScrollIntoView(mygoui.ScrollIntoViewOptions{
							Block:     mygoui.ScrollCenter,
							Animation: &mygoui.Smooth,
						})
					}

					row.Children(func() {
						if isActive {
							spans := buildActiveLyricSpans(doc, idx, pb.PositionMS, pb.DurationMS, brightCol, activeDimCol)
							mygoui.RichText(c, spans...).
								FillWidth().
								FontSize(25).
								FontWeight(700).
								LineHeight(1.42)
						} else {
							col := inactiveCol
							if hovered {
								col = inactiveHoverCol
							}
							mygoui.Text(c, text).
								FillWidth().
								FontSize(21).
								FontWeight(600).
								LineHeight(1.42).
								TextColor(col)
						}
						if strings.TrimSpace(ln.Translation) != "" {
							trCol := inactiveTransCol
							if isActive {
								trCol = activeTransCol
							}
							mygoui.Text(c, ln.Translation).
								FillWidth().
								FontSize(14).
								FontWeight(400).
								LineHeight(1.45).
								TextColor(trCol)
						}
					})
				}

				// Discreet lyric provenance & refresh trigger below the last line.
				sourceName := fallbackText(doc.SourceName, doc.SourceID)
				mygoui.Row(c.Key("np-lyrics-footer")).FillWidth().Padding(20, 12, 0, 12).Gap(12).AlignItems(mygoui.Center).Children(func() {
					if sourceName != "" {
						mygoui.Textf(c, "歌词来源：%s", sourceName).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
					}
					mygoui.Spacer(c)
					s.renderGhostButton(c, tok, pal, mp, "np-lyrics-refresh-foot", "重新获取歌词", "重新获取歌词", func() {
						s.dispatch(domain.Action{Kind: domain.ActionRefreshLyrics})
					})
				})
			})
	})
}

// buildActiveLyricSpans highlights sung syllables in full brightness ahead of remaining text (Apple Music / karaoke style).
func buildActiveLyricSpans(doc *domain.LyricDocument, idx int, posMS, trackDurMS int64, bright, dim mygoui.Color) []mygoui.Span {
	ln := doc.Lines[idx]
	text := strings.TrimSpace(ln.Text)
	if text == "" {
		text = "· · ·"
	}
	// Word-timed enhanced LRC / karaoke words.
	if len(ln.Words) > 0 {
		var sung, rest strings.Builder
		for _, w := range ln.Words {
			if w.StartMS <= posMS {
				sung.WriteString(w.Text)
			} else {
				rest.WriteString(w.Text)
			}
		}
		if sung.Len() > 0 && rest.Len() > 0 {
			return []mygoui.Span{
				{Text: sung.String(), Color: bright},
				{Text: rest.String(), Color: dim},
			}
		}
		if sung.Len() > 0 {
			return []mygoui.Span{{Text: sung.String(), Color: bright}}
		}
		return []mygoui.Span{{Text: rest.String(), Color: dim}}
	}
	if doc.Format == domain.LyricFormatPlain {
		return []mygoui.Span{{Text: text, Color: bright}}
	}
	// Smooth proportional rune sweep across line duration for standard timed .lrc lines.
	endMS := ln.EndMS
	if endMS <= ln.StartMS && idx+1 < len(doc.Lines) {
		endMS = doc.Lines[idx+1].StartMS
	}
	if endMS <= ln.StartMS && trackDurMS > ln.StartMS {
		endMS = trackDurMS
	}
	spanMS := endMS - ln.StartMS
	if spanMS < 800 {
		spanMS = 3200
	} else if spanMS > 12000 {
		spanMS = 12000
	}
	ratio := float64(posMS-ln.StartMS) / float64(spanMS)
	if ratio <= 0 {
		return []mygoui.Span{{Text: text, Color: bright}}
	}
	if ratio >= 1 {
		return []mygoui.Span{{Text: text, Color: bright}}
	}
	runes := []rune(text)
	cut := int(math.Ceil(ratio * float64(len(runes))))
	if cut < 1 {
		cut = 1
	}
	if cut >= len(runes) {
		return []mygoui.Span{{Text: text, Color: bright}}
	}
	return []mygoui.Span{
		{Text: string(runes[:cut]), Color: bright},
		{Text: string(runes[cut:]), Color: dim},
	}
}

func (s *Shell) renderNowPlayingQueuePanel(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, pb domain.PlaybackSnapshot) {
	queue := pb.Queue
	curIdx := pb.QueueIndex
	mygoui.Column(c.Key("np-queue-panel")).Fill().Gap(12).AlignItems(mygoui.Stretch).Children(func() {
		mygoui.Row(c.Key("np-queue-head")).Shrink(0).FillWidth().AlignItems(mygoui.Center).Children(func() {
			mygoui.Textf(c, "待播清单（%d 首）", len(queue)).FontSize(16).FontWeight(600).TextColor(toColor(pal.textPrimary))
			mygoui.Spacer(c)
			if len(queue) > 0 {
				s.renderGhostButton(c, tok, pal, mp, "np-queue-clear", "清空队列", "清空待播清单", func() {
					s.dispatch(domain.Action{Kind: domain.ActionClearQueue})
				})
			}
		})
		if len(queue) == 0 {
			mygoui.Column(c.Key("np-queue-empty")).Grow(1).FillWidth().Center().Gap(6).Children(func() {
				mygoui.Text(c, "待播清单为空").FontSize(tok.Metrics.FontBody).TextColor(toColor(pal.textSecondary))
			})
			return
		}
		mygoui.Scroll(c.Key("np-queue-scroll")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			mygoui.Column(c.Key("np-queue-items")).FillWidth().Gap(4).Padding(0, 12, 16, 0).Children(func() {
				for i, tr := range queue {
					idx := i
					item := tr
					isCur := idx == curIdx
					title := trackDisplayTitle(item)
					artist := fallbackText(item.Artist, "未知艺人")
					row := mygoui.Row(c.Key(fmt.Sprintf("np-q-row-%d-%s", idx, item.Key))).
						FillWidth().
						Height(50).
						Padding(0, 10, 0, 12).
						Gap(10).
						Radius(tok.Metrics.RadiusSM).
						AlignItems(mygoui.Center)
					if isCur {
						row.Background(toColor(pal.accentSoft))
					} else if row.Hovered() {
						row.Background(toColor(pal.surfaceHover))
					}
					row.Children(func() {
						trigger := mygoui.Row(c.Key(fmt.Sprintf("np-q-play-%d", idx))).
							Grow(1).Shrink(1).MinWidth(0).FillHeight().ClipX().Gap(10).AlignItems(mygoui.Center).
							Cursor(mygoui.CursorPointer).Role(mygoui.RoleButton).Label("播放队列 " + title).Focusable()
						trigger.OnClick(func() {
							s.dispatch(domain.Action{Kind: domain.ActionPlayQueueIndex, Index: idx})
						})
						trigger.Children(func() {
							mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
								tc := pal.textPrimary
								fw := 450
								if isCur {
									tc = pal.accent
									if tok.IsDark() {
										tc = pal.textPrimary
									}
									fw = 600
								}
								mygoui.Text(c, title).FillWidth().SingleLine().FontSize(tok.Metrics.FontSM).FontWeight(fw).TextColor(toColor(tc))
								mygoui.Text(c, artist).FillWidth().SingleLine().FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
							})
						})
						mygoui.Text(c, formatCompactDurationMS(item.DurationMS)).Shrink(0).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).NoWrap()
						s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("np-q-rm-%d", idx), "×", "移除队列 "+title, func() {
							s.dispatch(domain.Action{Kind: domain.ActionRemoveQueueIndex, Index: idx})
						})
					})
				}
			})
		})
	})
}

func (s *Shell) renderNowPlayingTuningPanel(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, hasTrack bool) {
	pb := snap.Playback
	mygoui.Column(c.Key("np-tuning-panel")).Fill().Justify(mygoui.Center).AlignItems(mygoui.Stretch).Children(func() {
		card := s.newSurfaceCard(c.Key("np-tuning-strip"), tok, pal, mp)
		card.Children(func() {
			mygoui.Text(c, "倍速、复读与增益").FontSize(15).FontWeight(600).TextColor(toColor(pal.textPrimary))

			mygoui.Row(c.Key("np-speed-row")).FillWidth().Gap(6).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.Text(c, "倍速").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(40)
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

			mygoui.Row(c.Key("np-ab-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.Text(c, "复读").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(40)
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
			})

			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))

			mygoui.Row(c.Key("np-gain-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.Text(c, "增益").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(40)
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
}
