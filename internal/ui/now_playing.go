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

// NowPlayingSkinRenderer defines the pluggable rendering contract for Now Playing overlay skins.
type NowPlayingSkinRenderer interface {
	ID() string
	Label() string
	Render(s *Shell, c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState)
}

type nowPlayingStageState struct {
	hasTrack    bool
	isPlaying   bool
	vinylSpin   bool
	trackKey    domain.TrackKey
	title       string
	subtitle    string
	coverImg    mygoui.ImageSource
	activeTab   string
	smoothPosMS int64
}

var nowPlayingSkins = []NowPlayingSkinRenderer{
	vinylSkinRenderer{},
	lyricFocusSkinRenderer{},
	minimalSkinRenderer{},
}

func resolveNowPlayingSkin(id string) NowPlayingSkinRenderer {
	for _, r := range nowPlayingSkins {
		if r.ID() == id {
			return r
		}
	}
	return nowPlayingSkins[0]
}

// NowPlayingSkinOptions returns registered skin ID/label pairs for Settings and Command Palette.
func NowPlayingSkinOptions() []struct{ ID, Label string } {
	out := make([]struct{ ID, Label string }, len(nowPlayingSkins))
	for i, r := range nowPlayingSkins {
		out[i] = struct{ ID, Label string }{ID: r.ID(), Label: r.Label()}
	}
	return out
}

const targetVinylVelDegPerSec = 22.0

// advanceVinylRotation integrates physical turntable angular velocity & angle using the coherent
// frame timestamp now, providing smooth direct-drive spin-up on play and damped coast-down on pause.
// It returns true while another animation frame is required.
func (s *Shell) advanceVinylRotation(now time.Time, trackKey domain.TrackKey, playing, reduced bool) bool {
	if trackKey != s.vinylTrackKey {
		s.vinylTrackKey = trackKey
		s.vinylAngleDeg = 0
		s.vinylVelDeg = 0
		s.vinylLastFrame = time.Time{}
	}
	if reduced {
		s.vinylVelDeg = 0
		s.vinylLastFrame = time.Time{}
		return false
	}
	if !playing && s.vinylVelDeg <= 0.15 {
		s.vinylVelDeg = 0
		s.vinylLastFrame = time.Time{}
		return false
	}

	targetVel := 0.0
	rate := 6.5 // smooth damped platter coast-down on pause (~0.75s to full stop)
	if playing {
		targetVel = targetVinylVelDegPerSec
		rate = 5.5 // responsive direct-drive spin-up on play
	}
	if !s.vinylLastFrame.IsZero() && now.After(s.vinylLastFrame) {
		dt := now.Sub(s.vinylLastFrame).Seconds()
		if dt > 0.06 {
			dt = 0.06
		}
		k := 1.0 - math.Exp(-dt*rate)
		s.vinylVelDeg += (targetVel - s.vinylVelDeg) * k
		if !playing && s.vinylVelDeg < 0.15 {
			s.vinylVelDeg = 0
		}
		if s.vinylVelDeg > 0 {
			s.vinylAngleDeg = math.Mod(s.vinylAngleDeg+dt*s.vinylVelDeg, 360.0)
		}
	}
	s.vinylLastFrame = now
	return playing || s.vinylVelDeg > 0.15
}

func (s *Shell) activeNowPlayingTab() string {
	switch s.nowPlayingTab {
	case npTabQueue, npTabTuning:
		return s.nowPlayingTab
	default:
		return npTabLyrics
	}
}

func effectiveLyricPosMS(pb domain.PlaybackSnapshot, offsetMS int64) int64 {
	return effectiveLyricPosMSFrom(pb.PositionMS, offsetMS)
}

func effectiveLyricPosMSFrom(posMS, offsetMS int64) int64 {
	pos := posMS + offsetMS
	if pos < 0 {
		return 0
	}
	return pos
}

func formatLyricOffset(ms int64) string {
	if ms == 0 {
		return "0.00 s"
	}
	return fmt.Sprintf("%+.2f s", float64(ms)/1000.0)
}

func (s *Shell) renderNowPlayingOverlay(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, usePlaybackWallpaper bool) {
	pb := snap.Playback
	bar := c.TitleBar()
	topPad := max(bar.Bottom, tok.Metrics.SpaceMD)
	w, _ := c.Size()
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

	// Playback may advance (or the queue may change) while the picker is open.
	// The picker belongs to the track it was opened for, so do not let it apply
	// a half-typed playlist name to a different track.
	if s.npPlaylistPickerOpen && s.npPickerTrackKey != curKey {
		s.npPlaylistPickerOpen = false
		s.npNewPlaylistName = ""
	}

	now := c.Now()
	smoothPosMS := s.playhead.Sample(now, pb, mp.reduced)

	skin := resolveNowPlayingSkin(snap.Settings.NowPlayingSkin)
	vinylSpin := false
	if skin.ID() == domain.NowPlayingSkinVinyl {
		vinylSpin = s.advanceVinylRotation(now, curKey, isPlaying, mp.reduced)
	} else {
		s.vinylVelDeg = 0
		s.vinylLastFrame = time.Time{}
	}

	overlayBg := tok.Colors.OverlayBg
	if usePlaybackWallpaper {
		overlayAlpha := min(max(float32(snap.Settings.Wallpaper.ScrimOpacity)+0.34, 0.56), 0.86)
		overlayBg = tok.Colors.OverlayBg.WithAlpha(overlayAlpha)
		s.fluid.pause()
	}
	dismiss := func() {
		s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: false})
	}
	activeTab := s.activeNowPlayingTab()
	stageState := nowPlayingStageState{
		hasTrack:    hasTrack,
		isPlaying:   isPlaying,
		vinylSpin:   vinylSpin,
		trackKey:    curKey,
		title:       title,
		subtitle:    subtitle,
		coverImg:    coverImg,
		activeTab:   activeTab,
		smoothPosMS: smoothPosMS,
	}

	mygoui.Box(c.Key("now-playing-overlay")).
		Absolute().
		Top(0).
		Right(0).
		Bottom(0).
		Left(0).
		ZIndex(20).
		Clip().
		Background(toColor(overlayBg)).
		Transition(mp.overlay).
		Children(func() {
			if !usePlaybackWallpaper {
				s.renderFluidBackdrop(c, "np-fluid-bg", tok, mp, snap, 0, 1)
			}

			mygoui.Column(c.Key("np-foreground")).
				Absolute().
				Fill().
				ZIndex(1).
				AlignItems(mygoui.Stretch).
				Children(func() {
					// Top bar: left view tabs, centered minimal down-chevron collapse, right skin switcher + overlay/fullscreen toggles.
					mygoui.Row(c.Key("np-header")).
						Shrink(0).
						FillWidth().
						Padding(topPad, max(bar.Right+tok.Metrics.SpaceXS, tok.Metrics.SpaceMD), tok.Metrics.SpaceSM, tok.Metrics.SpaceMD).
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
									s.renderSegment(c, tok, pal, mp, "np-tab-"+item.id, item.label, item.label, activeTab == item.id, func() {
										s.nowPlayingTab = item.id
									})
								}
							})

							// One dismiss control only: the drawer-handle pill used to sit
							// above this chevron and performed the same dismissal, which
							// read as two duplicate drop-down buttons stacked together.
							mygoui.Column(c.Key("np-header-center")).Shrink(0).AlignItems(mygoui.Center).Children(func() {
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

							mygoui.Row(c.Key("np-header-right")).Grow(1).MinWidth(0).Gap(6).Justify(mygoui.End).AlignItems(mygoui.Center).Children(func() {
								if !tok.Metrics.NarrowPane(w - bar.Right) {
									mygoui.Text(c.Key("np-eyebrow"), "Now Playing").Font(tok.Fonts.Editorial).FontSize(tok.Metrics.FontSM).NoWrap().TextColor(toColor(pal.textMuted))
								}
								for _, candidate := range nowPlayingSkins {
									cand := candidate
									s.renderSegment(c, tok, pal, mp, "np-skin-"+cand.ID(), cand.Label(), cand.Label(), skin.ID() == cand.ID(), func() {
										s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingSkin, StringValue: cand.ID()})
									})
								}
								s.renderSVGIconButton(c, tok, pal, mp, "np-btn-float-lyrics", iconFloatLyrics, "切换桌面悬浮歌词", 30, 15, snap.Settings.LyricOverlayVisible, func() {
									s.dispatch(domain.Action{Kind: domain.ActionToggleLyricOverlay})
								})
								fsIcon := iconMaximize
								fsLabel := "全屏播放页 (F11)"
								if snap.Fullscreen {
									fsIcon = iconMinimize
									fsLabel = "退出全屏 (F11)"
								}
								s.renderSVGIconButton(c, tok, pal, mp, "np-btn-fullscreen", fsIcon, fsLabel, 30, 15, snap.Fullscreen, func() {
									s.dispatch(domain.Action{Kind: domain.ActionToggleFullscreen})
								})
							})
						})

					// Active skin body via unified NowPlayingSkinRenderer interface.
					mygoui.Box(c.Key("np-skin-stage-" + skin.ID())).
						Grow(1).
						MinHeight(0).
						FillWidth().
						Transition(mp.overlay).
						Children(func() {
							skin.Render(s, c, tok, pal, mp, snap, stageState)
						})
				})
		})
}

// ---------------------------------------------------------------------------
// Skin 1: Vinyl (spinning platter + damped tonearm + synced lyrics / queue / tuning)
// ---------------------------------------------------------------------------

type vinylSkinRenderer struct{}

func (vinylSkinRenderer) ID() string    { return domain.NowPlayingSkinVinyl }
func (vinylSkinRenderer) Label() string { return "黑胶" }

func (vinylSkinRenderer) Render(s *Shell, c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState) {
	pb := snap.Playback
	layout := tok.Metrics.VinylLayout(c.Size())
	mygoui.Row(c.Key("np-stage")).
		Fill().
		Padding(layout.ControlsGap, layout.Margin, layout.Gap/2, layout.Margin).
		Gap(layout.Gap).
		AlignItems(mygoui.Stretch).
		Children(func() {
			s.renderNowPlayingLeftColumn(c, tok, pal, mp, snap, st)
			mygoui.Column(c.Key("np-right-stage")).
				Grow(1).
				Shrink(1).
				MinWidth(0).
				FillHeight().
				AlignItems(mygoui.Stretch).
				Children(func() {
					switch st.activeTab {
					case npTabQueue:
						s.renderNowPlayingQueuePanel(c, tok, pal, mp, pb)
					case npTabTuning:
						s.renderNowPlayingTuningPanel(c, tok, pal, mp, snap, st.hasTrack)
					default:
						s.renderNowPlayingLyricsPanel(c, tok, pal, mp, snap, st.trackKey, st.smoothPosMS, st.hasTrack, false)
					}
				})
		})
}

// ---------------------------------------------------------------------------
// Skin 2: Lyric Focus (misty fluid backdrop + centered large-type lyrics + sleek bottom bar)
// ---------------------------------------------------------------------------

type lyricFocusSkinRenderer struct{}

func (lyricFocusSkinRenderer) ID() string    { return domain.NowPlayingSkinLyricFocus }
func (lyricFocusSkinRenderer) Label() string { return "沉浸歌词" }

func (lyricFocusSkinRenderer) Render(s *Shell, c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState) {
	pb := snap.Playback
	um := domain.TrackUserSummary{}
	if st.hasTrack {
		um = snap.TrackMeta[pb.Current.Key]
	}

	mygoui.Column(c.Key("np-lyric-focus-stage")).
		Fill().
		Padding(4, 56, 26, 56).
		Gap(14).
		AlignItems(mygoui.Center).
		Children(func() {
			// Quiet centered track eyebrow above lyrics.
			mygoui.Column(c.Key("np-lf-eyebrow")).Shrink(0).MaxWidth(720).FillWidth().AlignItems(mygoui.Center).Gap(3).Children(func() {
				mygoui.Text(c, st.title).Tooltip(st.title).MinWidth(0).Shrink(1).
					FillWidth().
					SingleLine().
					TextAlign(mygoui.Center).
					FontSize(17).
					FontWeight(600).
					TextColor(toColor(pal.textPrimary))
				mygoui.Text(c, st.subtitle).Tooltip(st.subtitle).
					FillWidth().
					SingleLine().
					TextAlign(mygoui.Center).
					FontSize(tok.Metrics.FontXS).
					TextColor(toColor(pal.textMuted))
			})

			// Center stage: large centered lyrics (or queue/tuning card if chosen).
			mygoui.Column(c.Key("np-lf-center")).
				Grow(1).
				MinHeight(0).
				MaxWidth(780).
				FillWidth().
				AlignItems(mygoui.Stretch).
				Children(func() {
					switch st.activeTab {
					case npTabQueue:
						s.renderNowPlayingQueuePanel(c, tok, pal, mp, pb)
					case npTabTuning:
						s.renderNowPlayingTuningPanel(c, tok, pal, mp, snap, st.hasTrack)
					default:
						s.renderNowPlayingLyricsPanel(c, tok, pal, mp, snap, st.trackKey, st.smoothPosMS, st.hasTrack, true)
					}
				})

			// Restrained bottom control strip floating over the fluid mist.
			mygoui.Column(c.Key("np-lf-dock")).
				Shrink(0).
				MaxWidth(680).
				FillWidth().
				Padding(12, 18, 12, 18).
				Gap(8).
				Radius(tok.Metrics.RadiusLG).
				Background(toColor(tok.Colors.OverlayCardBg.WithAlpha(0.72))).
				Border(1, toColor(pal.border)).
				Children(func() {
					smoothPB := pb
					smoothPB.PositionMS = st.smoothPosMS
					s.renderProgressBar(c, tok, pal, mp, &s.npProgressHandle, "np-progress", "播放页进度", smoothPB, 14, 3, false, true)
					mygoui.Row(c.Key("np-lf-dock-row")).FillWidth().Gap(14).AlignItems(mygoui.Center).Children(func() {
						// Small cover + elapsed time.
						mygoui.Row(c.Key("np-lf-dock-left")).Grow(1).MinWidth(0).Gap(10).AlignItems(mygoui.Center).Children(func() {
							art := mygoui.Box(c.Key("np-lf-art")).Width(36).Height(36).Radius(6).Clip().Background(toColor(pal.artworkBg)).Center()
							art.Children(func() {
								if st.coverImg != nil {
									mygoui.Image(c, st.coverImg).Fill().Fit(mygoui.Cover)
								} else {
									mygoui.Icon(c, iconMusic).Width(15).Height(15).TextColor(toColor(pal.textMuted))
								}
							})
							mygoui.Textf(c, "%s / %s", formatCompactDurationMS(pb.PositionMS), formatCompactDurationMS(pb.DurationMS)).
								FontSize(11.5).
								TextColor(toColor(pal.textMuted)).
								NoWrap()
						})

						// Center transport buttons.
						s.renderTransportControls(c, tok, pal, mp, "np", "播放页", pb, 40)

						// Right: collect + playlist + heart + subtle lyric offset readout.
						mygoui.Row(c.Key("np-lf-dock-right")).Grow(1).MinWidth(0).Gap(tok.Metrics.SpaceXS).Wrap().Justify(mygoui.End).AlignItems(mygoui.Center).Children(func() {
							if st.hasTrack {
								trCopy := *pb.Current
								inLib := um.InLibrary || trCopy.SourceID == "local"
								if inLib {
									s.renderGhostButton(c, tok, pal, mp, "np-lf-collected", "已入库 · 查看", "该曲目已收藏在个人曲库中，点击前往歌曲页查看", func() {
										s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavLibrary})
										if snap.InspectedKey != st.trackKey {
											s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: st.trackKey})
										}
									})
								} else {
									s.renderChoiceChip(c, tok, pal, mp, "", "np-lf-collect", "+ 收藏", false, func() {
										s.dispatch(domain.Action{Kind: domain.ActionCollectTrack, Track: &trCopy})
									})
								}
								s.renderGhostButton(c, tok, pal, mp, "np-lf-off-dec", "-0.25s", "歌词延后 0.25 秒", func() {
									s.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: -250})
								})
								if snap.LyricOffsetMS != 0 {
									s.renderGhostButton(c, tok, pal, mp, "np-lf-off-reset", formatLyricOffset(snap.LyricOffsetMS), "重置歌词偏移", func() {
										s.dispatch(domain.Action{Kind: domain.ActionResetLyricOffset})
									})
								}
								s.renderGhostButton(c, tok, pal, mp, "np-lf-off-inc", "+0.25s", "歌词提前 0.25 秒", func() {
									s.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: 250})
								})
								heartIcon := iconHeart
								if um.Liked {
									heartIcon = iconHeartFilled
								}
								s.renderSVGIconButton(c, tok, pal, mp, "np-like-btn", heartIcon, "切换红心 "+st.title, 32, 16, um.Liked, func() {
									s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &trCopy, BoolValue: !um.Liked})
								})
							}
						})
					})
				})
		})
}

// ---------------------------------------------------------------------------
// Skin 3: Minimal (high-whitespace Japanese editorial square cover + quiet single-line lyric)
// ---------------------------------------------------------------------------

type minimalSkinRenderer struct{}

func (minimalSkinRenderer) ID() string    { return domain.NowPlayingSkinMinimal }
func (minimalSkinRenderer) Label() string { return "极简" }

func (minimalSkinRenderer) Render(s *Shell, c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState) {
	pb := snap.Playback
	um := domain.TrackUserSummary{}
	if st.hasTrack {
		um = snap.TrackMeta[pb.Current.Key]
	}

	if st.activeTab == npTabQueue || st.activeTab == npTabTuning {
		mygoui.Column(c.Key("np-min-alt-wrap")).Fill().Padding(16, 48, 36, 48).AlignItems(mygoui.Center).Children(func() {
			mygoui.Column(c.Key("np-min-alt-inner")).Grow(1).MinHeight(0).MaxWidth(640).FillWidth().AlignItems(mygoui.Stretch).Children(func() {
				if st.activeTab == npTabQueue {
					s.renderNowPlayingQueuePanel(c, tok, pal, mp, pb)
				} else {
					s.renderNowPlayingTuningPanel(c, tok, pal, mp, snap, st.hasTrack)
				}
			})
		})
		return
	}

	shadowCol := theme.Color{R: 18, G: 16, B: 13, A: 0.16}
	if tok.IsDark() {
		shadowCol = theme.Color{R: 0, G: 0, B: 0, A: 0.44}
	}

	activeLine, activeTrans := currentLyricSnippet(snap.CurrentLyrics, effectiveLyricPosMSFrom(st.smoothPosMS, snap.LyricOffsetMS))

	layout := tok.Metrics.VinylLayout(c.Size())
	mygoui.Column(c.Key("np-minimal-stage")).
		Fill().
		Padding(layout.ControlsGap, layout.Margin, layout.ControlsGap, layout.Margin).
		Justify(mygoui.Center).
		AlignItems(mygoui.Center).
		Gap(layout.ControlsGap).
		Children(func() {
			if !s.npPlaylistPickerOpen {
				// Crisp editorial square album artwork.
				mygoui.Box(c.Key("np-minimal-cover")).
					Width(layout.MinimalCover).
					Height(layout.MinimalCover).
					Radius(16).
					Clip().
					Background(toColor(pal.artworkBg)).
					Border(1, toColor(pal.border)).
					Shadow(0, 18, 42, 0, toColor(shadowCol)).
					Center().
					Children(func() {
						if st.coverImg != nil {
							mygoui.Image(c, st.coverImg).Fill().Fit(mygoui.Cover)
						} else {
							mygoui.Icon(c, iconDisc).Width(56).Height(56).TextColor(toColor(pal.textMuted.WithAlpha(0.55)))
						}
					})
			}

			// Clean centered title, artist, and quiet single-line active lyric.
			mygoui.Column(c.Key("np-minimal-meta")).MaxWidth(520).FillWidth().AlignItems(mygoui.Center).Gap(6).Children(func() {
				mygoui.Row(c.Key("np-minimal-title-row")).Gap(8).AlignItems(mygoui.Center).Justify(mygoui.Center).Children(func() {
					mygoui.Text(c, st.title).Tooltip(st.title).MinWidth(0).Shrink(1).
						SingleLine().
						FontSize(22).
						FontWeight(600).
						TextColor(toColor(pal.textPrimary))
					if st.hasTrack {
						heartIcon := iconHeart
						if um.Liked {
							heartIcon = iconHeartFilled
						}
						trCopy := *pb.Current
						s.renderSVGIconButton(c, tok, pal, mp, "np-like-btn", heartIcon, "切换红心 "+st.title, 30, 16, um.Liked, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &trCopy, BoolValue: !um.Liked})
						})
					}
				})
				mygoui.Text(c, st.subtitle).Tooltip(st.subtitle).
					FillWidth().
					SingleLine().
					TextAlign(mygoui.Center).
					FontSize(tok.Metrics.FontSM).
					TextColor(toColor(pal.textMuted))
				if st.hasTrack {
					s.renderNowPlayingCollectStrip(c, tok, pal, mp, snap, *pb.Current, um, true)
				}

				if activeLine != "" {
					lyricBtn := mygoui.Column(c.Key("np-minimal-lyric-peek")).
						Margin(8, 0, 0, 0).
						Padding(6, 14, 6, 14).
						Radius(tok.Metrics.RadiusSM).
						AlignItems(mygoui.Center).
						Gap(2).
						Cursor(mygoui.CursorPointer).
						Role(mygoui.RoleButton).
						Label("切换到沉浸歌词皮肤").
						Focusable()
					if lyricBtn.Hovered() {
						lyricBtn.Background(toColor(pal.surfaceHover))
					}
					lyricBtn.OnClick(func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingSkin, StringValue: domain.NowPlayingSkinLyricFocus})
					})
					lyricBtn.Children(func() {
						mygoui.Text(c, activeLine).
							FillWidth().
							SingleLine().
							TextAlign(mygoui.Center).
							FontSize(15).
							FontWeight(500).
							TextColor(toColor(pal.textSecondary))
						if activeTrans != "" {
							mygoui.Text(c, activeTrans).
								FillWidth().
								SingleLine().
								TextAlign(mygoui.Center).
								FontSize(12.5).
								TextColor(toColor(pal.textMuted))
						}
					})
				}
			})

			// Hairline progress bar + centered transport controls.
			mygoui.Column(c.Key("np-minimal-controls")).MaxWidth(420).FillWidth().Gap(12).AlignItems(mygoui.Stretch).Children(func() {
				mygoui.Column(c.Key("np-minimal-progress")).FillWidth().Gap(4).Children(func() {
					smoothPB := pb
					smoothPB.PositionMS = st.smoothPosMS
					s.renderProgressBar(c, tok, pal, mp, &s.npProgressHandle, "np-progress", "播放页进度", smoothPB, 14, 3, false, true)
					mygoui.Row(c.Key("np-minimal-times")).FillWidth().Children(func() {
						mygoui.Text(c, formatCompactDurationMS(pb.PositionMS)).FontSize(11.5).TextColor(toColor(pal.textMuted)).NoWrap()
						mygoui.Spacer(c)
						mygoui.Text(c, formatCompactDurationMS(pb.DurationMS)).FontSize(11.5).TextColor(toColor(pal.textMuted)).NoWrap()
					})
				})
				mygoui.Row(c.Key("np-minimal-transport")).FillWidth().Justify(mygoui.Center).Children(func() {
					s.renderTransportControls(c, tok, pal, mp, "np", "播放页", pb, 44)
				})
			})
		})
}

func currentLyricSnippet(doc *domain.LyricDocument, posMS int64) (line, trans string) {
	if doc == nil || len(doc.Lines) == 0 {
		return "", ""
	}
	idx := doc.ActiveLineIndex(posMS)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(doc.Lines) {
		idx = len(doc.Lines) - 1
	}
	return strings.TrimSpace(doc.Lines[idx].Text), strings.TrimSpace(doc.Lines[idx].Translation)
}

// ---------------------------------------------------------------------------
// Shared Now Playing sub-components
// ---------------------------------------------------------------------------

func (s *Shell) renderNowPlayingLeftColumn(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState) {
	pb := snap.Playback
	hasTrack := st.hasTrack
	isPlaying := st.isPlaying
	title := st.title
	subtitle := st.subtitle
	coverImg := st.coverImg
	um := domain.TrackUserSummary{}
	if hasTrack {
		um = snap.TrackMeta[pb.Current.Key]
	}

	var progress float32
	if pb.DurationMS > 0 && st.smoothPosMS > 0 {
		progress = float32(min(max(float64(st.smoothPosMS)/float64(pb.DurationMS), 0), 1))
	}

	layout := tok.Metrics.VinylLayout(c.Size())
	mygoui.Column(c.Key("np-left-col")).
		Width(layout.Column).
		Shrink(0).
		FillHeight().
		Justify(mygoui.Center).
		AlignItems(mygoui.Center).
		Gap(layout.ControlsGap).
		Children(func() {
			if !s.npPlaylistPickerOpen {
				s.renderSpinningVinylPlatter(c, tok, pal, mp, coverImg, isPlaying, st.vinylSpin, progress, layout.Record)
			}

			// Title + artist + collect/playlist/heart actions aligned cleanly beneath the vinyl platter.
			mygoui.Column(c.Key("np-left-controls")).FillWidth().MaxWidth(360).Gap(layout.ControlsGap).AlignItems(mygoui.Stretch).Children(func() {
				mygoui.Row(c.Key("np-caption-row")).FillWidth().Gap(10).AlignItems(mygoui.Center).Children(func() {
					mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(3).Children(func() {
						mygoui.Text(c, title).Tooltip(title).
							FillWidth().
							SingleLine().
							FontSize(19).
							FontWeight(600).
							TextColor(toColor(pal.textPrimary))
						mygoui.Text(c, subtitle).Tooltip(subtitle).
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

				if hasTrack {
					s.renderNowPlayingCollectStrip(c, tok, pal, mp, snap, *pb.Current, um, false)
				}

				// Progress rail + elapsed / remaining readout.
				mygoui.Column(c.Key("np-progress-wrap")).FillWidth().Gap(4).Children(func() {
					smoothPB := pb
					smoothPB.PositionMS = st.smoothPosMS
					s.renderProgressBar(c, tok, pal, mp, &s.npProgressHandle, "np-progress", "播放页进度", smoothPB, 16, 3.5, false, true)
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
						} else if pb.LoopASet {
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

				// Compact volume control directly beneath transport.
				mygoui.Row(c.Key("np-volume-row")).FillWidth().Gap(10).AlignItems(mygoui.Center).Padding(2, 16, 0, 16).Children(func() {
					volIcon := iconVolume
					volKey := "on"
					muteLabel := "播放页静音"
					if pb.Muted {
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

func (s *Shell) renderNowPlayingCollectStrip(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, tr domain.Track, um domain.TrackUserSummary, centered bool) {
	inLib := um.InLibrary || tr.SourceID == "local"
	trCopy := tr
	align := mygoui.Start
	if centered {
		align = mygoui.Center
	}

	mygoui.Column(c.Key("np-collect-wrap")).FillWidth().Gap(8).AlignItems(mygoui.Stretch).Children(func() {
		mygoui.Row(c.Key("np-collect-row")).FillWidth().Gap(6).Wrap().Justify(align).AlignItems(mygoui.Center).Children(func() {
			if inLib {
				s.renderChoiceChip(c, tok, pal, mp, "", "np-btn-collected", "已收藏到曲库 · 查看", true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavLibrary})
					// Actually reveal the track instead of dropping the user at the top of the
					// library list. ActionInspectTrack toggles, so only ask when it is not open.
					if snap.InspectedKey != tr.Key {
						s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: tr.Key})
					}
				})
			} else {
				s.renderChoiceChip(c, tok, pal, mp, "", "np-btn-collect", "+ 收藏到曲库", false, func() {
					s.dispatch(domain.Action{Kind: domain.ActionCollectTrack, Track: &trCopy})
				})
			}
			plLabel := "加入歌单"
			if s.npPlaylistPickerOpen {
				plLabel = "收起歌单"
			}
			s.renderChoiceChip(c, tok, pal, mp, "", "np-btn-playlist-picker", plLabel, s.npPlaylistPickerOpen, func() {
				s.npPlaylistPickerOpen = !s.npPlaylistPickerOpen
				if s.npPlaylistPickerOpen {
					s.npPickerTrackKey = tr.Key
				}
			})
			s.renderDownloadAction(c, tok, pal, mp, snap, "np", tr, false)
		})

		if s.npPlaylistPickerOpen {
			createSubmit := func() {
				name := strings.TrimSpace(s.npNewPlaylistName)
				if name == "" {
					return
				}
				s.npNewPlaylistName = ""
				s.npPlaylistPickerOpen = false
				// Carry the current track so "新建" also adds it (and collects it),
				// matching the picker's "加入后自动收藏入库" promise.
				s.dispatch(domain.Action{Kind: domain.ActionCreatePlaylist, StringValue: name, Track: &trCopy})
			}
			mygoui.Column(c.Key("np-pl-picker")).
				FillWidth().
				Padding(10, 12, 10, 12).
				Gap(8).
				Radius(tok.Metrics.RadiusMD).
				Background(toColor(tok.Colors.OverlayCardBg.WithAlpha(0.86))).
				Border(1, toColor(pal.border)).
				Children(func() {
					mygoui.Text(c, "添加到歌单（加入后自动收藏入库）").
						FontSize(tok.Metrics.FontXS).
						FontWeight(500).
						TextColor(toColor(pal.textMuted))
					if len(snap.Playlists.Items) > 0 {
						mygoui.Scroll(c.Key("np-pl-scroll")).FillWidth().MaxHeight(tok.Metrics.SpaceXL * 2).Children(func() {
							mygoui.Row(c.Key("np-pl-list")).FillWidth().Wrap().Gap(6).Children(func() {
								for _, pl := range snap.Playlists.Items {
									pid := pl.Playlist.ID
									pname := pl.Playlist.Name
									s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("np-pl-add-%d", pid), "+ "+pname, "添加到歌单 "+pname, func() {
										s.dispatch(domain.Action{Kind: domain.ActionAddTrackToPlaylist, Int64Value: pid, Track: &trCopy})
										s.npPlaylistPickerOpen = false
									})
								}
							})
						})
					} else {
						mygoui.Text(c, "还没有自建歌单，在下方输入名称即可快速新建。").
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textMuted))
					}
					mygoui.Row(c.Key("np-pl-create-row")).FillWidth().Gap(6).AlignItems(mygoui.Center).Children(func() {
						mygoui.TextInput(c.Key("np-pl-new-input"), &s.npNewPlaylistName).
							Grow(1).
							MinWidth(0).
							Placeholder("新建歌单名称…").
							Label("新建歌单").
							OnSubmit(createSubmit)
						var createAction func()
						if strings.TrimSpace(s.npNewPlaylistName) != "" {
							createAction = createSubmit
						}
						s.renderChoiceChip(c, tok, pal, mp, "", "np-pl-create-btn", "新建", false, createAction)
					})
				})
		}
	})
}

func (s *Shell) renderSpinningVinylPlatter(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, coverImg mygoui.ImageSource, isPlaying, keepSpinning bool, progress, stageSize float32) {
	if keepSpinning && !mp.reduced {
		// Vinyl angle and motor inertia velocity advance smoothly in View using c.Now().
		c.AnimationFrame()
	}
	assets := getVinylAssets()
	platterImg := assets.platterLight
	sheenImg := assets.sheenLight
	armImg := assets.tonearmLight
	if tok.IsDark() {
		platterImg = assets.platterDark
		sheenImg = assets.sheenDark
		armImg = assets.tonearmDark
	}

	scale := stageSize / 352 // geometry of the original artwork
	platterSize, discSize := 322*scale, 292*scale
	labelSize, spindleSize := 138*scale, 26*scale
	armW, armH := 114*scale, 228*scale
	mygoui.Box(c.Key("np-vinyl-stage")).
		Width(stageSize).
		Height(stageSize).
		Children(func() {
			// All 4 turntable layers use Absolute() positioning so mygo paints them in strict
			// declaration order (in-flow children would paint beneath Absolute siblings).

			// Layer 1: Stationary machined brushed-aluminum turntable platter with strobe rim & soft contact shadow.
			mygoui.Box(c.Key("np-vinyl-platter-base")).
				Absolute().
				Left((stageSize - platterSize) / 2).
				Top((stageSize - platterSize) / 2).
				Width(platterSize).
				Height(platterSize).
				IgnoreInput(true).
				Children(func() {
					mygoui.Image(c, platterImg).Fill().Fit(mygoui.Contain)
				})

			// Layer 2: Rotating high-DPI obsidian PVC vinyl LP record + center circular album artwork.
			// Rounded clipping is applied directly via Image.Radius on the GPU (no Box.Clip mask),
			// keeping 60fps rotation 100% GPU-accelerated with zero per-frame CPU clip-mask rasterization.
			disc := mygoui.Box(c.Key("np-vinyl-preview")).
				Absolute().
				Left((stageSize-discSize)/2).
				Top((stageSize-discSize)/2).
				Width(discSize).
				Height(discSize).
				IgnoreInput(true).
				TransformOrigin(0.5, 0.5).
				Transform(mygoui.Rotation(float32(s.vinylAngleDeg)))
			disc.Children(func() {
				mygoui.Image(c.Key("np-vinyl-disc-img"), assets.disc).
					Absolute().
					Left(0).
					Top(0).
					Width(discSize).
					Height(discSize).
					Fit(mygoui.Contain)
				if coverImg != nil {
					mygoui.Image(c.Key("np-vinyl-art"), coverImg).
						Absolute().
						Left((discSize - labelSize) / 2).
						Top((discSize - labelSize) / 2).
						Width(labelSize).
						Height(labelSize).
						Radius(labelSize / 2).
						Fit(mygoui.Cover)
				}
			})

			// Layer 3: Stationary anisotropic conical studio light reflection ("butterfly" sheen) + 3D machined spindle.
			// Keeping light reflections fixed while the record spins underneath creates true physical depth.
			mygoui.Box(c.Key("np-vinyl-sheen")).
				Absolute().
				Left((stageSize - discSize) / 2).
				Top((stageSize - discSize) / 2).
				Width(discSize).
				Height(discSize).
				IgnoreInput(true).
				Children(func() {
					mygoui.Image(c, sheenImg).
						Absolute().
						Left(0).
						Top(0).
						Width(discSize).
						Height(discSize).
						Fit(mygoui.Contain)
					mygoui.Image(c.Key("np-vinyl-spindle"), assets.spindle).
						Absolute().
						Left((discSize - spindleSize) / 2).
						Top((discSize - spindleSize) / 2).
						Width(spindleSize).
						Height(spindleSize).
						Fit(mygoui.Contain)
				})

			// Layer 4: Articulated brushed-aluminum audiophile tonearm.
			// Smoothly swings onto the outer groove when playing and tracks gently inward with playback progress.
			armTarget := float32(-26)
			if isPlaying {
				armTarget = 0 + progress*14.0
			}
			arm := mygoui.Box(c.Key("np-vinyl-tonearm")).
				Absolute().
				Top(4*scale).
				Right(0).
				Width(armW).
				Height(armH).
				IgnoreInput(true).
				TransformOrigin(0.64, 0.16)
			armAngle := armTarget
			if !mp.reduced {
				armAngle = arm.AnimateTo("tonearm", armTarget, mygoui.Animation{Duration: 420 * time.Millisecond, Ease: mygoui.EaseOut})
			}
			arm.Transform(mygoui.Rotation(armAngle)).
				Children(func() {
					mygoui.Image(c, armImg).Fill().Fit(mygoui.Contain)
				})
		})
}

func (s *Shell) renderNowPlayingLyricsPanel(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, trackKey domain.TrackKey, smoothPosMS int64, hasTrack, centered bool) {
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

	isTimed := doc.Format != domain.LyricFormatPlain
	if isTimed && pb.Status == domain.PlaybackPlaying && !mp.reduced {
		// Drive smooth 60fps interpolated karaoke word/syllable progression while playing.
		c.AnimationFrame()
	}

	effPosMS := effectiveLyricPosMSFrom(smoothPosMS, snap.LyricOffsetMS)
	activeIdx := doc.ActiveLineIndex(effPosMS)
	if activeIdx < 0 {
		activeIdx = 0
	}
	shouldAutoScroll := !s.npWasOpen || s.lyricScrollTrack != trackKey || s.lyricScrollLine != activeIdx
	if shouldAutoScroll {
		s.lyricScrollTrack = trackKey
		s.lyricScrollLine = activeIdx
	}

	w, h := c.Size()
	style := tok.LyricStyle(w, h, centered, pal.textPrimary)
	brightCol := toColor(pal.textPrimary)
	activeDimCol, inactiveCol := toColor(style.Pending), toColor(style.Inactive)
	inactiveHoverCol := toColor(style.Hover)
	activeTransCol, inactiveTransCol := toColor(style.Translation), toColor(style.SecondaryTranslation)
	// Keep line metrics stable while the karaoke highlight advances.
	baseSize, gap := style.Size, style.Gap
	scaleOriginX := float32(0)
	if centered {
		scaleOriginX = 0.5
	}

	mygoui.Scroll(c.Key("np-lyrics-scroll")).Grow(1).MinHeight(0).FillWidth().Scrollbars(false).Children(func() {
		mygoui.Column(c.Key("np-lyrics-list")).
			FillWidth().
			Padding(style.Top, style.Right, style.Bottom, tok.Metrics.SpaceSM).
			Gap(gap).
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
						targetSeekMS := max(ln.StartMS-snap.LyricOffsetMS, 0)
						row.Cursor(mygoui.CursorPointer).
							Role(mygoui.RoleButton).
							Label("跳转到歌词 " + text).
							Focusable().
							OnClick(func() {
								s.dispatch(domain.Action{Kind: domain.ActionSeekMS, Int64Value: targetSeekMS})
							})
					}
					hovered := row.Hovered()
					if hovered && isTimed {
						row.Background(toColor(pal.surfaceHover))
					}

					targetFocus := float32(0)
					if isActive {
						targetFocus = 1
					}
					focus := targetFocus
					if !mp.reduced {
						focus = row.AnimateTo("focus", targetFocus, mygoui.Animation{
							Duration: 280 * time.Millisecond,
							Ease:     mygoui.EaseOut,
						})
					}
					if focus > 0.002 {
						sc := 1.0 + 0.055*focus
						row.TransformOrigin(scaleOriginX, 0.5).Transform(mygoui.Scaling(sc, sc))
					}

					if isActive && shouldAutoScroll {
						row.ScrollIntoView(mygoui.ScrollIntoViewOptions{
							Block:     mygoui.ScrollCenter,
							Animation: &mygoui.Smooth,
						})
					}

					row.Children(func() {
						if isActive {
							lineBright := mixUIColor(inactiveCol, brightCol, float64(focus))
							lineDim := mixUIColor(inactiveCol, activeDimCol, float64(focus))
							spans := buildActiveLyricSpans(doc, idx, effPosMS, pb.DurationMS, lineBright, lineDim, mp.reduced)
							rt := mygoui.RichText(c.Key("lyric-text"), spans...).
								FillWidth().
								FontSize(baseSize).
								FontWeight(650).
								LineHeight(1.42)
							if centered {
								rt.TextAlign(mygoui.Center)
							}
						} else {
							col := mixUIColor(inactiveCol, brightCol, float64(focus))
							if hovered {
								col = inactiveHoverCol
							}
							t := mygoui.Text(c.Key("lyric-text"), text).
								FillWidth().
								FontSize(baseSize).
								FontWeight(500).
								LineHeight(1.42).
								TextColor(col)
							if centered {
								t.TextAlign(mygoui.Center)
							}
						}
						if strings.TrimSpace(ln.Translation) != "" {
							trCol := mixUIColor(inactiveTransCol, activeTransCol, float64(focus))
							tr := mygoui.Text(c.Key("lyric-trans"), ln.Translation).
								FillWidth().
								FontSize(tok.Metrics.FontBody).
								FontWeight(400).
								LineHeight(1.45).
								TextColor(trCol)
							if centered {
								tr.TextAlign(mygoui.Center)
							}
						}
					})
				}

				// Discreet lyric provenance & refresh trigger below the last line.
				sourceName := fallbackText(doc.SourceName, doc.SourceID)
				mygoui.Row(c.Key("np-lyrics-footer")).FillWidth().Padding(20, 12, 0, 12).Gap(12).AlignItems(mygoui.Center).Children(func() {
					if sourceName != "" {
						mygoui.Text(c.Key("source-name"), sourceName).Tooltip("歌词来源：" + sourceName).Grow(1).MinWidth(0).SingleLine().FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
					}
					if snap.LyricOffsetMS != 0 {
						mygoui.Textf(c, "偏移 %s", formatLyricOffset(snap.LyricOffsetMS)).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.accent))
					}
					s.renderGhostButton(c, tok, pal, mp, "np-lyrics-refresh-foot", "刷新", "重新获取歌词", func() {
						s.dispatch(domain.Action{Kind: domain.ActionRefreshLyrics})
					})
				})
			})
	})
}

func mixUIColor(a, b mygoui.Color, t float64) mygoui.Color {
	t = clamp01(t)
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	return mygoui.Color{
		R: clampU8(lerp(float64(a.R), float64(b.R), t)),
		G: clampU8(lerp(float64(a.G), float64(b.G), t)),
		B: clampU8(lerp(float64(a.B), float64(b.B), t)),
		A: clampU8(lerp(float64(a.A), float64(b.A), t)),
	}
}

// buildActiveLyricSpans produces smooth, feathered per-rune luminance transitions across the active
// lyric line for both word-timed (YRC / enhanced LRC) and line-timed (.lrc) lyrics.
// Emitting stable per-rune span boundaries lets mygo's RichText spanCache reuse the DirectWrite
// layout every frame with zero re-shaping while updating glyph colors at 60fps.
func buildActiveLyricSpans(doc *domain.LyricDocument, idx int, posMS, trackDurMS int64, bright, dim mygoui.Color, reduced bool) []mygoui.Span {
	ln := doc.Lines[idx]
	text := strings.TrimSpace(ln.Text)
	if text == "" {
		text = "· · ·"
	}
	if doc.Format == domain.LyricFormatPlain || reduced {
		return []mygoui.Span{{Text: text, Color: bright}}
	}

	lineEndMS := ln.EndMS
	if lineEndMS <= ln.StartMS && idx+1 < len(doc.Lines) {
		lineEndMS = doc.Lines[idx+1].StartMS
	}
	if lineEndMS <= ln.StartMS && trackDurMS > ln.StartMS {
		lineEndMS = trackDurMS
	}

	// Word-timed enhanced LRC / YRC / QRC karaoke words with silky eased per-rune progression.
	if len(ln.Words) > 0 {
		totalRunes := 0
		for _, w := range ln.Words {
			totalRunes += len([]rune(w.Text))
		}
		if totalRunes == 0 {
			return []mygoui.Span{{Text: text, Color: bright}}
		}
		spans := make([]mygoui.Span, 0, totalRunes)
		const (
			minFadeMS = 160.0 // smooth ~10-frame luminance ramp even on crisp short syllables
			leadInMS  = 24.0  // subtle perceptual onset anticipation
			wordFeath = 1.25  // feathered rune width across multi-rune words
		)
		for i, w := range ln.Words {
			wRunes := []rune(w.Text)
			n := len(wRunes)
			if n == 0 {
				continue
			}
			wStart := w.StartMS
			wEnd := w.EndMS
			if wEnd <= wStart {
				if i+1 < len(ln.Words) && ln.Words[i+1].StartMS > wStart {
					wEnd = ln.Words[i+1].StartMS
				} else if lineEndMS > wStart {
					wEnd = lineEndMS
				} else {
					wEnd = wStart + 260
				}
			}
			fadeDur := max(float64(wEnd-wStart), minFadeMS)
			prog := (float64(posMS) - (float64(wStart) - leadInMS)) / fadeDur

			if n == 1 {
				eased := smoothstep(0, 1, prog)
				spans = append(spans, mygoui.Span{
					Text:  string(wRunes[0]),
					Color: mixUIColor(dim, bright, eased),
				})
				continue
			}
			waveFront := prog * (float64(n-1) + wordFeath)
			for k, r := range wRunes {
				eased := smoothstep(0, 1, (waveFront-float64(k))/wordFeath)
				spans = append(spans, mygoui.Span{
					Text:  string(r),
					Color: mixUIColor(dim, bright, eased),
				})
			}
		}
		return spans
	}

	// Smooth feathered rune sweep across line duration for standard timed .lrc lines.
	spanMS := lineEndMS - ln.StartMS
	if spanMS < 800 {
		spanMS = 3200
	} else if spanMS > 12000 {
		spanMS = 12000
	}
	runes := []rune(text)
	n := len(runes)
	if n == 0 {
		return []mygoui.Span{{Text: text, Color: bright}}
	}
	ratio := clamp01(float64(posMS-ln.StartMS) / float64(spanMS))
	const lineFeather = 2.4
	waveFront := ratio * (float64(max(n-1, 0)) + lineFeather)
	spans := make([]mygoui.Span, n)
	for k, r := range runes {
		eased := smoothstep(0, 1, (waveFront-float64(k))/lineFeather)
		spans[k] = mygoui.Span{
			Text:  string(r),
			Color: mixUIColor(dim, bright, eased),
		}
	}
	return spans
}

func (s *Shell) renderNowPlayingQueuePanel(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, pb domain.PlaybackSnapshot) {
	queue := pb.Queue
	curIdx := pb.QueueIndex
	mygoui.Column(c.Key("np-queue-panel")).Fill().Gap(12).AlignItems(mygoui.Stretch).Children(func() {
		mygoui.Row(c.Key("np-queue-head")).Shrink(0).FillWidth().AlignItems(mygoui.Center).Children(func() {
			mygoui.Textf(c, "待播清单（%d 首）", len(queue)).FontSize(16).FontWeight(600).TextColor(toColor(pal.textPrimary))
			mygoui.Spacer(c)
			if len(queue) > 0 {
				s.renderConfirmDangerButton(c, tok, pal, mp, "np-queue-clear", "清空队列", "确认清空？", "清空待播清单", func() {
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
								s.renderTrackMetaLine(c, tok, pal, item, artist, "np-q", idx)
							})
						})
						mygoui.Text(c, formatCompactDurationMS(item.DurationMS)).Shrink(0).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).NoWrap()
						rmKey := fmt.Sprintf("np-q-rm-%d-%s", idx, item.Key)
						armed := s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil)
						rmText := "×"
						rmAria := "移除队列 " + title
						if armed {
							rmText = "确认?"
							rmAria = "再次点击确认移除队列 " + title
						}
						s.renderGhostButton(c, tok, pal, mp, rmKey, rmText, rmAria, func() {
							if s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil) {
								s.confirmActionKey = ""
								s.confirmActionUntil = time.Time{}
								s.dispatch(domain.Action{Kind: domain.ActionRemoveQueueIndex, Index: idx})
								return
							}
							s.confirmActionKey = rmKey
							s.confirmActionUntil = time.Now().Add(confirmActionWindow)
						})
					})
				}
			})
		})
	})
}

func (s *Shell) renderNowPlayingTuningPanel(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, hasTrack bool) {
	pb := snap.Playback
	mygoui.Scroll(c.Key("np-tuning-panel")).Fill().Children(func() {
		card := s.newSurfaceCard(c.Key("np-tuning-strip"), tok, pal, mp)
		card.Children(func() {
			mygoui.Text(c, "倍速、复读、增益与歌词偏移").FontSize(15).FontWeight(600).TextColor(toColor(pal.textPrimary))

			mygoui.Row(c.Key("np-speed-row")).FillWidth().Gap(6).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.Text(c, "倍速").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(54)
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
				mygoui.Text(c, "复读").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(54)
				var setA func()
				if hasTrack {
					setA = func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetLoopPointA})
					}
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-loop-a", "设 A", pb.LoopASet, setA)
				bCanSet := hasTrack && pb.LoopASet && pb.PositionMS > pb.LoopStartMS
				var setB func()
				if bCanSet {
					setB = func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetLoopPointB})
					}
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-loop-b", "设 B", pb.LoopActive, setB)
				if hasTrack && !bCanSet {
					hint := "B 需晚于 A，请先播放到 A 之后"
					if !pb.LoopASet {
						hint = "请先设置 A 点，B 需晚于 A"
					}
					mygoui.Text(c, hint).
						FontSize(tok.Metrics.FontXS).
						TextColor(toColor(pal.textMuted))
				}
				if pb.LoopASet || pb.LoopActive {
					s.renderGhostButton(c, tok, pal, mp, "btn-loop-clear", "清除 AB", "清除 AB 复读", func() {
						s.dispatch(domain.Action{Kind: domain.ActionClearLoopRange})
					})
				}
			})

			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))

			mygoui.Row(c.Key("np-gain-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.Text(c, "增益").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(54)
				curGain := pb.TrackGainDB
				var gainDec, gainReset, gainInc func()
				if hasTrack {
					gainDec = func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetTrackGainDB, FloatValue: curGain - 0.5})
					}
					gainReset = func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetTrackGainDB, FloatValue: 0})
					}
					gainInc = func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetTrackGainDB, FloatValue: curGain + 0.5})
					}
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-gain-dec", "−", false, gainDec)
				gainText := fmt.Sprintf("%+.1f dB", curGain)
				if math.Abs(curGain) < 0.05 {
					gainText = "0.0 dB"
				}
				s.renderGhostButton(c, tok, pal, mp, "btn-gain-reset", gainText, "重置单曲增益", gainReset)
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-gain-inc", "+", false, gainInc)
			})

			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))

			mygoui.Row(c.Key("np-lyric-offset-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.Text(c, "歌词偏移").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).Width(54)
				var offAdvance, offReset, offDelay func()
				if hasTrack {
					offAdvance = func() {
						s.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: 250})
					}
					offReset = func() {
						s.dispatch(domain.Action{Kind: domain.ActionResetLyricOffset})
					}
					offDelay = func() {
						s.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: -250})
					}
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-lyric-off-advance", "提前", false, offAdvance)
				if snap.LyricOffsetMS != 0 {
					s.renderGhostButton(c, tok, pal, mp, "btn-lyric-off-reset", formatLyricOffset(snap.LyricOffsetMS), "重置歌词时间偏移", offReset)
				} else {
					mygoui.Text(c, "0.00 s").Width(46).TextAlign(mygoui.Center).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted)).NoWrap()
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-lyric-off-delay", "延后", false, offDelay)
			})
			if !hasTrack {
				mygoui.Text(c, "播放任意曲目后可调整单曲增益与歌词偏移。").
					FontSize(tok.Metrics.FontXS).
					TextColor(toColor(pal.textMuted))
			}
		})
	})
}
