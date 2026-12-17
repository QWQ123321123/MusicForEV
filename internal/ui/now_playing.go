package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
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
	Render(s *Shell, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState)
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

// The stylus stays inside the stage while parked and on the grooves (not
// the center label) throughout playback. Angles are relative to the artwork.
const (
	tonearmPark  = -20.0
	tonearmOuter = -7.0
	tonearmInner = 8.5
	tonearmSwing = 420 * time.Millisecond
)

// A playback change remounts the platter. Keep the last painted angle and
// swing clock on the shell, not on the short-lived rotation binding.
type tonearmMotion struct {
	angle, from, target float32
	started             time.Time
	initialized         bool
}

func tonearmTarget(playing bool, pos, duration int64) float32 {
	target := float32(tonearmPark)
	if playing {
		target = tonearmOuter
		if duration > 0 {
			target += (tonearmInner - tonearmOuter) * min(max(float32(pos)/float32(duration), 0), 1)
		}
	}
	return target
}

func (a *tonearmMotion) sample(now time.Time, target float32, reduced bool) (float32, bool) {
	if !a.initialized {
		*a = tonearmMotion{angle: tonearmPark, target: tonearmPark, initialized: true}
	}
	// Play, pause and seeks retarget from the current pose. Ordinary clock
	// ticks move the destination without continually restarting the swing.
	if reduced {
		a.started = time.Time{}
	} else if math.Abs(float64(target-a.target)) > 0.5 {
		a.from, a.started = a.angle, now
	}
	a.target = target
	if !a.started.IsZero() && now.Sub(a.started) < tonearmSwing {
		t := float32(now.Sub(a.started)) / float32(tonearmSwing)
		a.angle = a.from + (target-a.from)*mygoui.EaseInOut(t)
		return a.angle, true
	}
	a.angle, a.started = target, time.Time{}
	return target, false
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

func (s *Shell) renderNowPlayingOverlay(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, usePlaybackWallpaper bool) {
	c := mygoui.Current()
	pb := snap.Playback

	bar := c.TitleBar().Peek()
	topPad := max(bar.Bottom, tok.Metrics.SpaceMD)

	w, _ := windowSize()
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
	smoothPosMS := s.position.Peek()

	skin := resolveNowPlayingSkin(snap.Settings.NowPlayingSkin)
	vinylSpin := false
	if skin.ID() == domain.NowPlayingSkinVinyl && !s.npPlaylistPickerOpen && !s.hidden {
		vinylSpin = s.advanceVinylRotation(now, curKey, isPlaying, mp.reduced)
	} else {
		s.tonearm = tonearmMotion{}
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

	mygoui.Box().Key("now-playing-overlay").
		Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Left(0), mygostyle.ZIndex(20), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(toColor(overlayBg))).
		Style(mp.overlay.attr()).
		Children(func() {
			if !usePlaybackWallpaper {
				s.renderFluidBackdrop("np-fluid-bg", tok, mp, snap, 0, 1)
			}

			mygoui.Column().Key("np-foreground").
				Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.ZIndex(1), mygostyle.Align(mygostyle.Stretch)).
				Children(func() {
					// Top bar: left view tabs, centered minimal down-chevron collapse, right skin switcher + overlay/fullscreen toggles.

					mygoui.Row().Key("np-header").
						Style(mygostyle.NoShrink(true), mygostyle.Width(mygostyle.Fill), mygostyle.Padding(topPad, max(bar.Right+tok.Metrics.SpaceXS, tok.Metrics.SpaceMD), tok.Metrics.SpaceSM, tok.Metrics.SpaceMD), mygostyle.Align(mygostyle.Center)).
						DragWindow().
						Children(func() {
							mygoui.Row().Key("np-header-left").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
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
									s.renderSegment(tok, pal, mp, "np-tab-"+item.id, item.label, item.label, activeTab == item.id, func() {
										s.nowPlayingTab = item.id
									})
								}
							})

							// One dismiss control only: the drawer-handle pill used to sit
							// above this chevron and performed the same dismissal, which
							// read as two duplicate drop-down buttons stacked together.
							mygoui.Column().Key("np-header-center").Style(mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center)).Children(func() {
								closeBtn := mygoui.Box().Key("close-now-playing").
									Style(mygostyle.Width(44), mygostyle.Height(30), mygostyle.Radius(tok.Metrics.RadiusPill), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Role(mygoui.RoleButton).
									Label("收起正在播放").
									Focusable()

								closeBg := mygostyle.Transparent
								closeFg := pal.textMuted
								closeBtn.Group().Style(pal.feedback)

								closeBtn.Style(mygostyle.Background(closeBg)).Style(mp.hoverColors.attr()).OnClick(dismiss)
								applyButtonPose(closeBtn, mp, false, pose{Y: 1.5, Scale: 1.06}, pose{Y: 3, Scale: 0.92})
								closeBtn.Children(func() {
									mygoui.Icon(iconChevronDown).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(toColor(closeFg)))
								})
							})

							mygoui.Row().Key("np-header-right").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(6), mygostyle.Justify(mygostyle.End), mygostyle.Align(mygostyle.Center)).Children(func() {
								if !tok.Metrics.NarrowPane(w - bar.Right) {
									mygoui.Text("Now Playing").Key("np-eyebrow").Style(mygostyle.Font(tok.Fonts.Editorial), mygostyle.FontSize(tok.Metrics.FontSM), mygostyle.NoWrap(true), mygostyle.TextColor(toColor(pal.textMuted)))
								}
								for _, candidate := range nowPlayingSkins {
									cand := candidate
									s.renderSegment(tok, pal, mp, "np-skin-"+cand.ID(), cand.Label(), cand.Label(), skin.ID() == cand.ID(), func() {
										s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingSkin, StringValue: cand.ID()})
									})
								}
								s.renderSVGIconButton(tok, pal, mp, "np-btn-float-lyrics", iconFloatLyrics, "切换桌面悬浮歌词", 30, 15, snap.Settings.LyricOverlayVisible, func() {
									s.dispatch(domain.Action{Kind: domain.ActionToggleLyricOverlay})
								})
								fsIcon := iconMaximize
								fsLabel := "全屏播放页 (F11)"
								if snap.Fullscreen {
									fsIcon = iconMinimize
									fsLabel = "退出全屏 (F11)"
								}
								s.renderSVGIconButton(tok, pal, mp, "np-btn-fullscreen", fsIcon, fsLabel, 30, 15, snap.Fullscreen, func() {
									s.dispatch(domain.Action{Kind: domain.ActionToggleFullscreen})
								})
							})
						})

					// Active skin body via unified NowPlayingSkinRenderer interface.
					mygoui.Box().Key("np-skin-stage-"+skin.ID()).
						Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Width(mygostyle.Fill)).
						Style(mp.overlay.onMount(!s.npWasOpen && !mp.reduced && !s.hidden)).
						Children(func() {
							skin.Render(s, tok, pal, mp, snap, stageState)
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

func (vinylSkinRenderer) Render(s *Shell, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState) {
	pb := snap.Playback

	layout := tok.Metrics.VinylLayout(windowSize())

	mygoui.Row().Key("np-stage").
		Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(layout.ControlsGap, layout.Margin, layout.Gap/2, layout.Margin), mygostyle.Gap(layout.Gap), mygostyle.Align(mygostyle.Stretch)).
		Children(func() {
			s.renderNowPlayingLeftColumn(tok, pal, mp, snap, st)
			mygoui.Column().Key("np-right-stage").
				Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Stretch)).
				Children(func() {
					switch st.activeTab {
					case npTabQueue:
						s.renderNowPlayingQueuePanel(tok, pal, mp, pb)
					case npTabTuning:
						s.renderNowPlayingTuningPanel(tok, pal, mp, snap, st.hasTrack)
					default:
						s.renderNowPlayingLyricsPanel(tok, pal, mp, snap, st.trackKey, st.smoothPosMS, st.hasTrack, false)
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

func (lyricFocusSkinRenderer) Render(s *Shell, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState) {
	pb := snap.Playback
	um := domain.TrackUserSummary{}
	if st.hasTrack {
		um = snap.TrackMeta[pb.Current.Key]
	}

	mygoui.Column().Key("np-lyric-focus-stage").
		Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(4, 56, 26, 56), mygostyle.Gap(14), mygostyle.Align(mygostyle.Center)).
		Children(func() {
			// Quiet centered track eyebrow above lyrics.
			mygoui.Column().Key("np-lf-eyebrow").Style(mygostyle.NoShrink(true), mygostyle.MaxWidth(720), mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(3)).Children(func() {
				mygoui.Text(st.title).Tooltip(st.title).Style(mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.TextAlign(mygostyle.Center), mygostyle.FontSize(17), mygostyle.FontWeight(600), mygostyle.TextColor(toColor(pal.textPrimary)))

				mygoui.Text(st.subtitle).Tooltip(st.subtitle).
					Style(mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.TextAlign(mygostyle.Center), mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)))
			})

			// Center stage: large centered lyrics (or queue/tuning card if chosen).
			mygoui.Column().Key("np-lf-center").
				Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.MaxWidth(780), mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Stretch)).
				Children(func() {
					switch st.activeTab {
					case npTabQueue:
						s.renderNowPlayingQueuePanel(tok, pal, mp, pb)
					case npTabTuning:
						s.renderNowPlayingTuningPanel(tok, pal, mp, snap, st.hasTrack)
					default:
						s.renderNowPlayingLyricsPanel(tok, pal, mp, snap, st.trackKey, st.smoothPosMS, st.hasTrack, true)
					}
				})

			// Restrained bottom control strip floating over the fluid mist.

			mygoui.Column().Key("np-lf-dock").
				Style(mygostyle.NoShrink(true), mygostyle.MaxWidth(680), mygostyle.Width(mygostyle.Fill), mygostyle.Padding(12, 18, 12, 18), mygostyle.Gap(8), mygostyle.Radius(tok.Metrics.RadiusLG), mygostyle.Background(toColor(tok.Colors.OverlayCardBg.WithAlpha(0.72))), mygostyle.BorderWidth(1), mygostyle.BorderColor(toColor(pal.border))).
				Children(func() {
					s.renderProgressBar(tok, pal, mp, "np-progress", "播放页进度", pb, 14, 3, false, true)
					mygoui.Row().Key("np-lf-dock-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(14), mygostyle.Align(mygostyle.Center)).Children(func() {
						// Small cover + elapsed time.
						mygoui.Row().Key("np-lf-dock-left").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
							art := mygoui.Box().Key("np-lf-art").Style(mygostyle.Width(36), mygostyle.Height(36), mygostyle.Radius(6), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(toColor(pal.artworkBg)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
							art.Children(func() {
								if st.coverImg != nil {
									mygoui.Image(func() mygoui.ImageSource { return st.coverImg }).Fit(mygoui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
								} else {
									mygoui.Icon(iconMusic).Style(mygostyle.Width(15), mygostyle.Height(15), mygostyle.TextColor(toColor(pal.textMuted)))
								}
							})

							mygoui.Text(func() string {
								return formatCompactDurationMS(s.position.Get()) + " / " + formatCompactDurationMS(pb.DurationMS)
							}).
								Style(mygostyle.FontSize(11.5), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.NoWrap(true))
						})

						// Center transport buttons.
						s.renderTransportControls(tok, pal, mp, "np", "播放页", pb, 40)

						// Right: collect + playlist + heart + subtle lyric offset readout.

						mygoui.Row().Key("np-lf-dock-right").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(tok.Metrics.SpaceXS), mygostyle.Wrap(true), mygostyle.Justify(mygostyle.End), mygostyle.Align(mygostyle.Center)).Children(func() {
							if st.hasTrack {
								trCopy := *pb.Current
								inLib := um.InLibrary || trCopy.SourceID == "local"
								if inLib {
									s.renderGhostButton(tok, pal, mp, "np-lf-collected", "已入库 · 查看", "该曲目已收藏在个人曲库中，点击前往歌曲页查看", func() {
										s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavLibrary})
										if snap.InspectedKey != st.trackKey {
											s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: st.trackKey})
										}
									})
								} else {
									s.renderChoiceChip(tok, pal, mp, "", "np-lf-collect", "+ 收藏", false, func() {
										s.dispatch(domain.Action{Kind: domain.ActionCollectTrack, Track: &trCopy})
									})
								}
								s.renderGhostButton(tok, pal, mp, "np-lf-off-dec", "-0.25s", "歌词延后 0.25 秒", func() {
									s.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: -250})
								})
								if snap.LyricOffsetMS != 0 {
									s.renderGhostButton(tok, pal, mp, "np-lf-off-reset", formatLyricOffset(snap.LyricOffsetMS), "重置歌词偏移", func() {
										s.dispatch(domain.Action{Kind: domain.ActionResetLyricOffset})
									})
								}
								s.renderGhostButton(tok, pal, mp, "np-lf-off-inc", "+0.25s", "歌词提前 0.25 秒", func() {
									s.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: 250})
								})
								heartIcon := iconHeart
								if um.Liked {
									heartIcon = iconHeartFilled
								}
								s.renderSVGIconButton(tok, pal, mp, "np-like-btn", heartIcon, "切换红心 "+st.title, 32, 16, um.Liked, func() {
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

func (minimalSkinRenderer) Render(s *Shell, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState) {
	pb := snap.Playback
	um := domain.TrackUserSummary{}
	if st.hasTrack {
		um = snap.TrackMeta[pb.Current.Key]
	}

	if st.activeTab == npTabQueue || st.activeTab == npTabTuning {
		mygoui.Column().Key("np-min-alt-wrap").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(16, 48, 36, 48), mygostyle.Align(mygostyle.Center)).Children(func() {
			mygoui.Column().Key("np-min-alt-inner").Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.MaxWidth(640), mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Stretch)).Children(func() {
				if st.activeTab == npTabQueue {
					s.renderNowPlayingQueuePanel(tok, pal, mp, pb)
				} else {
					s.renderNowPlayingTuningPanel(tok, pal, mp, snap, st.hasTrack)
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

	layout := tok.Metrics.VinylLayout(windowSize())

	mygoui.Column().Key("np-minimal-stage").
		Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(layout.ControlsGap, layout.Margin, layout.ControlsGap, layout.Margin), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Gap(layout.ControlsGap)).
		Children(func() {
			if !s.npPlaylistPickerOpen {
				// Crisp editorial square album artwork.

				mygoui.Box().Key("np-minimal-cover").
					Style(mygostyle.Width(layout.MinimalCover), mygostyle.Height(layout.MinimalCover), mygostyle.Radius(16), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(toColor(pal.artworkBg)), mygostyle.BorderWidth(1), mygostyle.BorderColor(toColor(pal.border)), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 18, Blur: 42, Spread: 0, Color: toColor(shadowCol)}), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).
					Children(func() {
						if st.coverImg != nil {
							mygoui.Image(func() mygoui.ImageSource { return st.coverImg }).Fit(mygoui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
						} else {
							mygoui.Icon(iconDisc).Style(mygostyle.Width(56), mygostyle.Height(56), mygostyle.TextColor(toColor(pal.textMuted.WithAlpha(0.55))))
						}
					})
			}

			// Clean centered title, artist, and quiet single-line active lyric.
			mygoui.Column().Key("np-minimal-meta").Style(mygostyle.MaxWidth(520), mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
				mygoui.Row().Key("np-minimal-title-row").Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
					mygoui.Text(st.title).Tooltip(st.title).Style(mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.SingleLine(true), mygostyle.FontSize(22), mygostyle.FontWeight(600), mygostyle.TextColor(toColor(pal.textPrimary)))
					if st.hasTrack {
						heartIcon := iconHeart
						if um.Liked {
							heartIcon = iconHeartFilled
						}
						trCopy := *pb.Current
						s.renderSVGIconButton(tok, pal, mp, "np-like-btn", heartIcon, "切换红心 "+st.title, 30, 16, um.Liked, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &trCopy, BoolValue: !um.Liked})
						})
					}
				})

				mygoui.Text(st.subtitle).Tooltip(st.subtitle).
					Style(mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.TextAlign(mygostyle.Center), mygostyle.FontSize(tok.Metrics.FontSM), mygostyle.TextColor(toColor(pal.textMuted)))
				if st.hasTrack {
					s.renderNowPlayingCollectStrip(tok, pal, mp, snap, *pb.Current, um, true)
				}

				if activeLine != "" {
					lyricBtn := mygoui.Column().Key("np-minimal-lyric-peek").
						Style(mygostyle.Margin(8, 0, 0, 0), mygostyle.Padding(6, 14, 6, 14), mygostyle.Radius(tok.Metrics.RadiusSM), mygostyle.Align(mygostyle.Center), mygostyle.Gap(2), mygostyle.Cursor(mygostyle.CursorPointer)).
						Role(mygoui.RoleButton).
						Label("切换到沉浸歌词皮肤").
						Focusable()

					lyricBtn.Style(mygostyle.Hover(mygostyle.Background(toColor(pal.surfaceHover))))
					lyricBtn.OnClick(func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingSkin, StringValue: domain.NowPlayingSkinLyricFocus})
					})
					lyricBtn.Children(func() {
						mygoui.Text(activeLine).
							Style(mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.TextAlign(mygostyle.Center), mygostyle.FontSize(15), mygostyle.FontWeight(500), mygostyle.TextColor(toColor(pal.textSecondary)))
						if activeTrans != "" {
							mygoui.Text(activeTrans).
								Style(mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.TextAlign(mygostyle.Center), mygostyle.FontSize(12.5), mygostyle.TextColor(toColor(pal.textMuted)))
						}
					})
				}
			})

			// Hairline progress bar + centered transport controls.
			mygoui.Column().Key("np-minimal-controls").Style(mygostyle.MaxWidth(420), mygostyle.Width(mygostyle.Fill), mygostyle.Gap(12), mygostyle.Align(mygostyle.Stretch)).Children(func() {
				mygoui.Column().Key("np-minimal-progress").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4)).Children(func() {
					s.renderProgressBar(tok, pal, mp, "np-progress", "播放页进度", pb, 14, 3, false, true)
					mygoui.Row().Key("np-minimal-times").Style(mygostyle.Width(mygostyle.Fill)).Children(func() {
						mygoui.Text(func() string { return formatCompactDurationMS(s.position.Get()) }).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.NoWrap(true))
						mygoui.Spacer()

						mygoui.Text(formatCompactDurationMS(pb.DurationMS)).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.NoWrap(true))
					})
				})
				mygoui.Row().Key("np-minimal-transport").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
					s.renderTransportControls(tok, pal, mp, "np", "播放页", pb, 44)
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

func (s *Shell) renderNowPlayingLeftColumn(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, st nowPlayingStageState) {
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

	layout := tok.Metrics.VinylLayout(windowSize())

	mygoui.Column().Key("np-left-col").
		Style(mygostyle.Width(layout.Column), mygostyle.NoShrink(true), mygostyle.Height(mygostyle.Fill), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Gap(layout.ControlsGap)).
		Children(func() {
			if !s.npPlaylistPickerOpen {
				s.renderSpinningVinylPlatter(tok, pal, mp, coverImg, isPlaying, st.vinylSpin, pb.DurationMS, layout.Record)
			}

			// Title + artist + collect/playlist/heart actions aligned cleanly beneath the vinyl platter.

			mygoui.Column().Key("np-left-controls").Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxWidth(360), mygostyle.Gap(layout.ControlsGap), mygostyle.Align(mygostyle.Stretch)).Children(func() {
				mygoui.Row().Key("np-caption-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
					mygoui.Column().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Overflow(mygostyle.ClipX), mygostyle.Align(mygostyle.Stretch), mygostyle.Gap(3)).Children(func() {
						mygoui.Text(title).Tooltip(title).
							Style(mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.FontSize(19), mygostyle.FontWeight(600), mygostyle.TextColor(toColor(pal.textPrimary)))

						mygoui.Text(subtitle).Tooltip(subtitle).
							Style(mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.FontSize(tok.Metrics.FontSM), mygostyle.TextColor(toColor(pal.textMuted)))
					})
					if hasTrack {
						heartIcon := iconHeart
						if um.Liked {
							heartIcon = iconHeartFilled
						}
						trCopy := *pb.Current
						s.renderSVGIconButton(tok, pal, mp, "np-like-btn", heartIcon, "切换红心 "+title, 34, 18, um.Liked, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetTrackLiked, Track: &trCopy, BoolValue: !um.Liked})
						})
					}
				})

				if hasTrack {
					s.renderNowPlayingCollectStrip(tok, pal, mp, snap, *pb.Current, um, false)
				}

				// Progress rail + elapsed / remaining readout.
				mygoui.Column().Key("np-progress-wrap").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4)).Children(func() {
					s.renderProgressBar(tok, pal, mp, "np-progress", "播放页进度", pb, 16, 3.5, false, true)
					remainingText := func() string {
						if pos := s.position.Get(); pb.DurationMS > 0 && pos > 0 {
							return "-" + formatCompactDurationMS(max(pb.DurationMS-pos, 0))
						}
						return formatCompactDurationMS(pb.DurationMS)
					}
					mygoui.Row().Key("np-times").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center)).Children(func() {
						mygoui.Text(func() string { return formatCompactDurationMS(s.position.Get()) }).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.NoWrap(true))
						mygoui.Spacer()
						if pb.LoopActive {
							mygoui.Textf("AB %s – %s", formatCompactDurationMS(pb.LoopStartMS), formatCompactDurationMS(pb.LoopEndMS)).
								Style(mygostyle.FontSize(11.5), mygostyle.TextColor(toColor(pal.accent)), mygostyle.NoWrap(true))
							mygoui.Spacer()
						} else if pb.LoopASet {
							mygoui.Textf("A %s", formatCompactDurationMS(pb.LoopStartMS)).
								Style(mygostyle.FontSize(11.5), mygostyle.TextColor(toColor(pal.accent)), mygostyle.NoWrap(true))
							mygoui.Spacer()
						}

						mygoui.Text(remainingText).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.NoWrap(true))
					})
				})

				// Transport buttons centered.
				mygoui.Row().Key("np-transport-center").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
					s.renderTransportControls(tok, pal, mp, "np", "播放页", pb, 44)
				})

				// Compact volume control directly beneath transport.
				mygoui.Row().Key("np-volume-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center), mygostyle.Padding(2, 16, 0, 16)).Children(func() {
					volIcon := iconVolume
					volKey := "on"
					muteLabel := "播放页静音"
					if pb.Muted {
						volIcon = iconVolumeMute
						volKey = "muted"
						muteLabel = "播放页取消静音"
					}
					s.renderSwapSVGButton(tok, pal, mp, "np-btn-mute", volIcon, volKey, muteLabel, 28, 15, pb.Muted, func() {
						s.dispatch(domain.Action{Kind: domain.ActionToggleMute})
					})

					volValSignal := mygoui.NewSignal(s.volVal)
					mygoui.Slider(volValSignal, 0, 1).Key("np-slider-volume").OnPress(s.controlPress).
						Step(0.01).
						Style(mygostyle.Grow(1)).
						Label("播放页音量").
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

func (s *Shell) renderNowPlayingCollectStrip(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, tr domain.Track, um domain.TrackUserSummary, centered bool) {
	inLib := um.InLibrary || tr.SourceID == "local"
	trCopy := tr
	align := mygostyle.Start
	if centered {
		align = mygostyle.Center
	}

	mygoui.Column().Key("np-collect-wrap").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		mygoui.Row().Key("np-collect-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Wrap(true), mygostyle.Justify(align), mygostyle.Align(mygostyle.Center)).Children(func() {
			if inLib {
				s.renderChoiceChip(tok, pal, mp, "", "np-btn-collected", "已收藏到曲库 · 查看", true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavLibrary})
					// Actually reveal the track instead of dropping the user at the top of the
					// library list. ActionInspectTrack toggles, so only ask when it is not open.
					if snap.InspectedKey != tr.Key {
						s.dispatch(domain.Action{Kind: domain.ActionInspectTrack, TrackKey: tr.Key})
					}
				})
			} else {
				s.renderChoiceChip(tok, pal, mp, "", "np-btn-collect", "+ 收藏到曲库", false, func() {
					s.dispatch(domain.Action{Kind: domain.ActionCollectTrack, Track: &trCopy})
				})
			}
			plLabel := "加入歌单"
			if s.npPlaylistPickerOpen {
				plLabel = "收起歌单"
			}
			s.renderChoiceChip(tok, pal, mp, "", "np-btn-playlist-picker", plLabel, s.npPlaylistPickerOpen, func() {
				s.npPlaylistPickerOpen = !s.npPlaylistPickerOpen
				if s.npPlaylistPickerOpen {
					s.npPickerTrackKey = tr.Key
				}
			})
			s.renderDownloadAction(tok, pal, mp, snap, "np", tr, false)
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

			mygoui.Column().Key("np-pl-picker").
				Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 12, 10, 12), mygostyle.Gap(8), mygostyle.Radius(tok.Metrics.RadiusMD), mygostyle.Background(toColor(tok.Colors.OverlayCardBg.WithAlpha(0.86))), mygostyle.BorderWidth(1), mygostyle.BorderColor(toColor(pal.border))).
				Children(func() {
					mygoui.Text("添加到歌单（加入后自动收藏入库）").
						Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.FontWeight(500), mygostyle.TextColor(toColor(pal.textMuted)))
					if len(snap.Playlists.Items) > 0 {
						s.scrollView("np-pl-scroll").Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxHeight(tok.Metrics.SpaceXL*2)).Children(func() {
							mygoui.Row().Key("np-pl-list").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6)).Children(func() {
								for _, pl := range snap.Playlists.Items {
									pid := pl.Playlist.ID
									pname := pl.Playlist.Name
									s.renderGhostButton(tok, pal, mp, fmt.Sprintf("np-pl-add-%d", pid), "+ "+pname, "添加到歌单 "+pname, func() {
										s.dispatch(domain.Action{Kind: domain.ActionAddTrackToPlaylist, Int64Value: pid, Track: &trCopy})
										s.npPlaylistPickerOpen = false
									})
								}
							})
						})
					} else {
						mygoui.Text("还没有自建歌单，在下方输入名称即可快速新建。").
							Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)))
					}
					mygoui.Row().Key("np-pl-create-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
						s.draftInput(&s.npNewPlaylistName, mygoui.TextInput).
							Placeholder("新建歌单名称…").
							OnSubmit(createSubmit).Key("np-pl-new-input").
							Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).
							Label("新建歌单")

						var createAction func()
						if strings.TrimSpace(s.npNewPlaylistName) != "" {
							createAction = createSubmit
						}
						s.renderChoiceChip(tok, pal, mp, "", "np-pl-create-btn", "新建", false, createAction)
					})
				})
		}
	})
}

func (s *Shell) renderSpinningVinylPlatter(tok theme.Tokens, pal uiPalette, mp motionProfile, coverImg mygoui.ImageSource, isPlaying, keepSpinning bool, durationMS int64, stageSize float32) {
	c := mygoui.Current()
	still := mp.reduced || c.WindowHidden().Peek()
	angle := mygoui.NewSignal(float32(s.vinylAngleDeg))
	target := tonearmTarget(isPlaying, s.position.Peek(), durationMS)
	arm, swinging := s.tonearm.sample(c.Now(), target, still)
	rotation := mygostyle.Rotate(arm)
	if still && isPlaying {
		// Follow host position changes without starting a frame clock.
		rotation = mygostyle.Rotate(func() float32 { return tonearmTarget(true, s.position.Get(), durationMS) })
	} else if !still && (keepSpinning || swinging) {
		armAngle := mygoui.NewSignal(arm)
		rotation = mygostyle.Rotate(armAngle)
		mygoui.OnFrame(func(f mygoui.Frame) bool {
			spinning := s.advanceVinylRotation(f.Now, s.vinylTrackKey, isPlaying, false)
			angle.Set(float32(s.vinylAngleDeg))
			next, moving := s.tonearm.sample(f.Now, tonearmTarget(isPlaying, s.position.Peek(), durationMS), false)
			armAngle.Set(next)
			return spinning || moving
		})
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
	mygoui.Box().Key("np-vinyl-stage").
		Style(mygostyle.Width(stageSize), mygostyle.Height(stageSize)).
		Children(func() {
			// All 4 turntable layers use Absolute() positioning so mygo paints them in strict
			// declaration order (in-flow children would paint beneath Absolute siblings).

			// Layer 1: Stationary machined brushed-aluminum turntable platter with strobe rim & soft contact shadow.

			mygoui.Box().Key("np-vinyl-platter-base").
				Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left((stageSize-platterSize)/2), mygostyle.Top((stageSize-platterSize)/2), mygostyle.Width(platterSize), mygostyle.Height(platterSize)).
				IgnoreInput(true).
				Children(func() {
					mygoui.Image(func() mygoui.ImageSource { return platterImg }).Fit(mygoui.Contain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
				})

			// Layer 2: Rotating high-DPI obsidian PVC vinyl LP record + center circular album artwork.
			// Rounded clipping is applied directly via Image.Radius on the GPU (no Box.Clip mask),
			// keeping 60fps rotation 100% GPU-accelerated with zero per-frame CPU clip-mask rasterization.

			disc := mygoui.Box().Key("np-vinyl-preview").
				Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left((stageSize-discSize)/2), mygostyle.Top((stageSize-discSize)/2), mygostyle.Width(discSize), mygostyle.Height(discSize)).
				IgnoreInput(true).
				Style(mygostyle.Origin(0.5, 0.5), mygostyle.Rotate(angle))
			disc.Children(func() {
				mygoui.Image(func() mygoui.ImageSource { return assets.disc }).
					Fit(mygoui.Contain).Key("np-vinyl-disc-img").
					Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Top(0), mygostyle.Width(discSize), mygostyle.Height(discSize))

				if coverImg != nil {
					mygoui.Image(func() mygoui.ImageSource { return coverImg }).
						Fit(mygoui.Cover).Key("np-vinyl-art").
						Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left((discSize-labelSize)/2), mygostyle.Top((discSize-labelSize)/2), mygostyle.Width(labelSize), mygostyle.Height(labelSize), mygostyle.Radius(labelSize/2))

				}
			})

			// Layer 3: Stationary anisotropic conical studio light reflection ("butterfly" sheen) + 3D machined spindle.
			// Keeping light reflections fixed while the record spins underneath creates true physical depth.

			mygoui.Box().Key("np-vinyl-sheen").
				Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left((stageSize-discSize)/2), mygostyle.Top((stageSize-discSize)/2), mygostyle.Width(discSize), mygostyle.Height(discSize)).
				IgnoreInput(true).
				Children(func() {
					mygoui.Image(func() mygoui.ImageSource { return sheenImg }).
						Fit(mygoui.Contain).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Top(0), mygostyle.Width(discSize), mygostyle.Height(discSize))

					mygoui.Image(func() mygoui.ImageSource { return assets.spindle }).
						Fit(mygoui.Contain).Key("np-vinyl-spindle").
						Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left((discSize-spindleSize)/2), mygostyle.Top((discSize-spindleSize)/2), mygostyle.Width(spindleSize), mygostyle.Height(spindleSize))

				})

			// Layer 4: Articulated brushed-aluminum audiophile tonearm.
			// Smoothly swings onto the outer groove when playing and tracks gently inward with playback progress.
			mygoui.Box().Key("np-vinyl-tonearm").
				Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(4*scale), mygostyle.Right(0), mygostyle.Width(armW), mygostyle.Height(armH)).
				IgnoreInput(true).
				Style(mygostyle.Origin(0.64, 0.16), rotation).
				Children(func() {
					mygoui.Image(func() mygoui.ImageSource { return armImg }).Fit(mygoui.Contain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
				})
		})
}

// Only the incoming and outgoing lines share a short-lived frame clock.
// Keep its start time through snapshot refreshes without retaining the document.
func (s *Shell) lyricFade(track domain.TrackKey, active int, reduced bool) *mygoui.Signal[float32] {
	const duration = 280 * time.Millisecond
	now := mygoui.Current().Now()
	if reduced || s.hidden || !s.npWasOpen || s.lyricScrollTrack != track {
		s.lyricFadeStart = time.Time{}
	} else if s.lyricScrollLine != active {
		s.lyricFadeFrom, s.lyricFadeStart = s.lyricScrollLine, now
	}
	start := s.lyricFadeStart
	if start.IsZero() || now.Sub(start) >= duration {
		return nil
	}
	progress := func(at time.Time) float32 {
		return mygoui.EaseOut(min(1, float32(at.Sub(start))/float32(duration)))
	}
	fade := mygoui.NewSignal(progress(now))
	mygoui.OnFrame(func(f mygoui.Frame) bool {
		fade.Set(progress(f.Now))
		return f.Now.Sub(start) < duration
	})
	return fade
}

func (s *Shell) renderNowPlayingLyricsPanel(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, trackKey domain.TrackKey, smoothPosMS int64, hasTrack, centered bool) {
	pb := snap.Playback
	if snap.LyricsBusy {
		mygoui.Column().Key("np-lyrics-loading").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(10)).Children(func() {
			spin := mygoui.Icon(iconLoader).Style(mygostyle.Width(22), mygostyle.Height(22), mygostyle.TextColor(toColor(pal.textMuted)))
			if !mp.reduced {
				spin.Style(spinnerRotation())
			}

			mygoui.Text("正在匹配歌词…").Style(mygostyle.FontSize(tok.Metrics.FontSM), mygostyle.TextColor(toColor(pal.textMuted)))
		})
		return
	}

	doc := snap.CurrentLyrics
	if doc == nil || len(doc.Lines) == 0 {
		mygoui.Column().Key("np-lyrics-empty").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(10), mygostyle.Padding(24, 32, 48, 32)).Children(func() {
			mygoui.Icon(iconLyrics).Style(mygostyle.Width(32), mygostyle.Height(32), mygostyle.TextColor(toColor(pal.textMuted.WithAlpha(0.55))))

			mygoui.Text("纯音乐或暂未匹配到歌词").
				Style(mygostyle.FontSize(18), mygostyle.FontWeight(500), mygostyle.TextColor(toColor(pal.textSecondary)))

			mygoui.Text("支持音频同目录 .lrc、MP3/FLAC/OGG/M4A 内嵌歌词，以及已启用的歌词插件。").
				Style(mygostyle.FontSize(tok.Metrics.FontSM), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.TextAlign(mygostyle.Center), mygostyle.LineHeight(1.6))
			if hasTrack {
				mygoui.Box().Style(mygostyle.Padding(6, 0, 0, 0)).Children(func() {
					s.renderChoiceChip(tok, pal, mp, "", "np-lyrics-refresh", "重新获取歌词", false, func() {
						s.dispatch(domain.Action{Kind: domain.ActionRefreshLyrics})
					})
				})
			}
		})
		return
	}

	isTimed := doc.Format != domain.LyricFormatPlain

	effPosMS := effectiveLyricPosMSFrom(smoothPosMS, snap.LyricOffsetMS)
	activeIdx := doc.ActiveLineIndex(effPosMS)
	if activeIdx < 0 {
		activeIdx = 0
	}
	fade := s.lyricFade(trackKey, activeIdx, mp.reduced)
	shouldAutoScroll := !s.npWasOpen || s.lyricScrollTrack != trackKey || s.lyricScrollLine != activeIdx
	if shouldAutoScroll {
		s.lyricScrollTrack = trackKey
		s.lyricScrollLine = activeIdx
	}

	w, h := windowSize()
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

	s.scrollView("np-lyrics-scroll").Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Width(mygostyle.Fill)).Scrollbars(false).Children(func() {
		mygoui.Column().Key("np-lyrics-list").
			Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(style.Top, style.Right, style.Bottom, tok.Metrics.SpaceSM), mygostyle.Gap(gap), mygostyle.Align(mygostyle.Stretch)).
			Children(func() {
				for i, line := range doc.Lines {
					idx := i
					ln := line
					isActive := idx == activeIdx
					text := strings.TrimSpace(ln.Text)
					if text == "" {
						text = "· · ·"
					}

					row := mygoui.Column().Key(fmt.Sprintf("np-lyric-line-%s-%d", trackKey, idx)).
						Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(6, 12, 6, 12), mygostyle.Gap(5), mygostyle.Radius(tok.Metrics.RadiusSM), mygostyle.Align(mygostyle.Stretch))
					if isTimed {
						targetSeekMS := max(ln.StartMS-snap.LyricOffsetMS, 0)

						row.Style(mygostyle.Cursor(mygostyle.CursorPointer)).
							Role(mygoui.RoleButton).
							Label("跳转到歌词 " + text).
							Focusable().
							OnClick(func() {
								s.dispatch(domain.Action{Kind: domain.ActionSeekMS, Int64Value: targetSeekMS})
							})
					}

					row.Group()
					if isTimed {
						row.Style(mygostyle.Hover(mygostyle.Background(toColor(pal.surfaceHover))))
					}

					var focus func() float32
					if fade != nil && (isActive || idx == s.lyricFadeFrom) {
						focus = fade.Get
						if !isActive {
							focus = func() float32 { return 1 - fade.Get() }
						}
						row.Style(mygostyle.Origin(scaleOriginX, 0.5), mygostyle.Scale(func() float32 { return 1 + 0.055*focus() }))
					} else if isActive {
						row.Style(mygostyle.Origin(scaleOriginX, 0.5), mygostyle.Scale(1.055))
					}

					if isActive && shouldAutoScroll {
						row.ScrollIntoView(mygoui.ScrollIntoViewOptions{
							Align:     mygostyle.Center,
							Animation: &mygoui.Smooth,
						})
					}

					row.Children(func() {
						if isActive {
							spans := func() []mygoui.Span {
								lineBright, lineDim := brightCol, activeDimCol
								if focus != nil {
									k := float64(focus())
									lineBright = mixUIColor(inactiveCol, brightCol, k)
									lineDim = mixUIColor(inactiveCol, activeDimCol, k)
								}
								return buildActiveLyricSpans(doc, idx, effectiveLyricPosMSFrom(s.position.Get(), snap.LyricOffsetMS), pb.DurationMS, lineBright, lineDim, mp.reduced)
							}

							rt := mygoui.Spans(spans).Key("lyric-text").
								Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(baseSize), mygostyle.FontWeight(650), mygostyle.LineHeight(1.42))
							if centered {
								rt.Style(mygostyle.TextAlign(mygostyle.Center))
							}
						} else {
							col := lyricTextColor(inactiveCol, brightCol, false, focus)

							t := mygoui.Text(text).Key("lyric-text").
								Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(baseSize), mygostyle.FontWeight(500), mygostyle.LineHeight(1.42), col)
							t.Style(mygostyle.GroupHover(mygostyle.TextColor(inactiveHoverCol)))
							if centered {
								t.Style(mygostyle.TextAlign(mygostyle.Center))
							}
						}
						if strings.TrimSpace(ln.Translation) != "" {
							trCol := lyricTextColor(inactiveTransCol, activeTransCol, isActive, focus)

							tr := mygoui.Text(ln.Translation).Key("lyric-trans").
								Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(tok.Metrics.FontBody), mygostyle.FontWeight(400), mygostyle.LineHeight(1.45), trCol)
							if centered {
								tr.Style(mygostyle.TextAlign(mygostyle.Center))
							}
						}
					})
				}

				// Discreet lyric provenance & refresh trigger below the last line.
				sourceName := fallbackText(doc.SourceName, doc.SourceID)
				mygoui.Row().Key("np-lyrics-footer").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(20, 12, 0, 12), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
					if sourceName != "" {
						mygoui.Text(sourceName).Key("source-name").Tooltip("歌词来源："+sourceName).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)))
					}
					if snap.LyricOffsetMS != 0 {
						mygoui.Textf("偏移 %s", formatLyricOffset(snap.LyricOffsetMS)).Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.accent)))
					}
					s.renderGhostButton(tok, pal, mp, "np-lyrics-refresh-foot", "刷新", "重新获取歌词", func() {
						s.dispatch(domain.Action{Kind: domain.ActionRefreshLyrics})
					})
				})
			})
	})
}

func lyricTextColor(dim, bright mygostyle.Color, active bool, focus func() float32) mygostyle.Attr {
	if focus != nil {
		return mygostyle.TextColor(func() mygostyle.Color { return mixUIColor(dim, bright, float64(focus())) })
	}
	if active {
		return mygostyle.TextColor(bright)
	}
	return mygostyle.TextColor(dim)
}

func mixUIColor(a, b mygostyle.Color, t float64) mygostyle.Color {
	t = clamp01(t)
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}

	return mygostyle.RGBA(clampU8(lerp(float64(a.R), float64(b.R), t)), clampU8(lerp(float64(a.G), float64(b.G), t)), clampU8(lerp(float64(a.B), float64(b.B), t)), float32(lerp(float64(a.A), float64(b.A), t)/255))
}

// buildActiveLyricSpans produces smooth, feathered per-rune luminance transitions across the active
// lyric line for both word-timed (YRC / enhanced LRC) and line-timed (.lrc) lyrics.
// Emitting stable per-rune span boundaries lets mygo's RichText spanCache reuse the DirectWrite
// layout every frame with zero re-shaping while updating glyph colors at 60fps.
func buildActiveLyricSpans(doc *domain.LyricDocument, idx int, posMS, trackDurMS int64, bright, dim mygostyle.Color, reduced bool) []mygoui.Span {
	ln := doc.Lines[idx]
	text := strings.TrimSpace(ln.Text)
	if text == "" {
		text = "· · ·"
	}
	if doc.Format == domain.LyricFormatPlain || reduced {
		return []mygoui.Span{{Text: text, Style: mygostyle.TextColor(bright)}}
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
			return []mygoui.Span{{Text: text, Style: mygostyle.TextColor(bright)}}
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
					Style: mygostyle.TextColor(mixUIColor(dim, bright, eased)),
				})
				continue
			}
			waveFront := prog * (float64(n-1) + wordFeath)
			for k, r := range wRunes {
				eased := smoothstep(0, 1, (waveFront-float64(k))/wordFeath)
				spans = append(spans, mygoui.Span{
					Text:  string(r),
					Style: mygostyle.TextColor(mixUIColor(dim, bright, eased)),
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
		return []mygoui.Span{{Text: text, Style: mygostyle.TextColor(bright)}}
	}
	ratio := clamp01(float64(posMS-ln.StartMS) / float64(spanMS))
	const lineFeather = 2.4
	waveFront := ratio * (float64(max(n-1, 0)) + lineFeather)
	spans := make([]mygoui.Span, n)
	for k, r := range runes {
		eased := smoothstep(0, 1, (waveFront-float64(k))/lineFeather)
		spans[k] = mygoui.Span{
			Text:  string(r),
			Style: mygostyle.TextColor(mixUIColor(dim, bright, eased)),
		}
	}
	return spans
}

func (s *Shell) renderNowPlayingQueuePanel(tok theme.Tokens, pal uiPalette, mp motionProfile, pb domain.PlaybackSnapshot) {
	queue := pb.Queue
	curIdx := pb.QueueIndex
	mygoui.Column().Key("np-queue-panel").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Gap(12), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		mygoui.Row().Key("np-queue-head").Style(mygostyle.NoShrink(true), mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center)).Children(func() {
			mygoui.Textf("待播清单（%d 首）", len(queue)).Style(mygostyle.FontSize(16), mygostyle.FontWeight(600), mygostyle.TextColor(toColor(pal.textPrimary)))
			mygoui.Spacer()
			if len(queue) > 0 {
				s.renderConfirmDangerButton(tok, pal, mp, "np-queue-clear", "清空队列", "确认清空？", "清空待播清单", func() {
					s.dispatch(domain.Action{Kind: domain.ActionClearQueue})
				})
			}
		})
		if len(queue) == 0 {
			mygoui.Column().Key("np-queue-empty").Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
				mygoui.Text("待播清单为空").Style(mygostyle.FontSize(tok.Metrics.FontBody), mygostyle.TextColor(toColor(pal.textSecondary)))
			})
			return
		}
		s.scrollView("np-queue-scroll").Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Width(mygostyle.Fill)).Children(func() {
			mygoui.Column().Key("np-queue-items").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4), mygostyle.Padding(0, 12, 16, 0)).Children(func() {
				for i, tr := range queue {
					idx := i
					item := tr
					isCur := idx == curIdx
					title := trackDisplayTitle(item)
					artist := fallbackText(item.Artist, "未知艺人")

					row := mygoui.Row().Key(fmt.Sprintf("np-q-row-%d-%s", idx, item.Key)).
						Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(50), mygostyle.Padding(0, 10, 0, 12), mygostyle.Gap(10), mygostyle.Radius(tok.Metrics.RadiusSM), mygostyle.Align(mygostyle.Center))

					if isCur {
						row.Style(mygostyle.Background(toColor(pal.accentSoft)))
					} else {
						row.Style(pal.feedback)
					}
					row.Children(func() {
						trigger := mygoui.Row().Key(fmt.Sprintf("np-q-play-%d", idx)).
							Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Height(mygostyle.Fill), mygostyle.Overflow(mygostyle.ClipX), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Role(mygoui.RoleButton).Label("播放队列 " + title).Focusable()
						trigger.OnClick(func() {
							s.dispatch(domain.Action{Kind: domain.ActionPlayQueueIndex, Index: idx})
						})
						trigger.Children(func() {
							mygoui.Column().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Overflow(mygostyle.ClipX), mygostyle.Align(mygostyle.Stretch), mygostyle.Gap(2)).Children(func() {
								tc := pal.textPrimary
								fw := 450
								if isCur {
									tc = pal.accent
									if tok.IsDark() {
										tc = pal.textPrimary
									}
									fw = 600
								}

								mygoui.Text(title).Style(mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.FontSize(tok.Metrics.FontSM), mygostyle.FontWeight(mygostyle.Weight(fw)), mygostyle.TextColor(toColor(tc)))
								s.renderTrackMetaLine(tok, pal, item, artist, "np-q", idx)
							})
						})

						mygoui.Text(formatCompactDurationMS(item.DurationMS)).Style(mygostyle.NoShrink(true), mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.NoWrap(true))
						rmKey := fmt.Sprintf("np-q-rm-%d-%s", idx, item.Key)
						armed := s.confirmActionKey == rmKey && time.Now().Before(s.confirmActionUntil)
						rmText := "×"
						rmAria := "移除队列 " + title
						if armed {
							rmText = "确认?"
							rmAria = "再次点击确认移除队列 " + title
						}
						s.renderGhostButton(tok, pal, mp, rmKey, rmText, rmAria, func() {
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

func (s *Shell) renderNowPlayingTuningPanel(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, hasTrack bool) {
	pb := snap.Playback
	s.scrollView("np-tuning-panel").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
		card := s.newSurfaceCard(tok, pal, mp)
		card.Children(func() {
			mygoui.Text("倍速、复读、增益与歌词偏移").Style(mygostyle.FontSize(15), mygostyle.FontWeight(600), mygostyle.TextColor(toColor(pal.textPrimary)))

			mygoui.Row().Key("np-speed-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				mygoui.Text("倍速").Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.Width(54))
				curSpeed := snap.Settings.PlaybackSpeed
				for _, sp := range playbackSpeedPresets {
					target := sp
					lbl := fmt.Sprintf("%g×", target)
					s.renderChoiceChip(tok, pal, mp, "np-speed", fmt.Sprintf("speed-%g", target), lbl, math.Abs(curSpeed-target) < 0.01, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetPlaybackSpeed, FloatValue: target})
					})
				}
				mygoui.Spacer()
				s.renderChoiceChip(tok, pal, mp, "", "btn-preserve-pitch", "不变调", snap.Settings.PreservesPitch, func() {
					s.dispatch(domain.Action{Kind: domain.ActionTogglePreservesPitch})
				})
			})

			mygoui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(toColor(pal.divider)))

			mygoui.Row().Key("np-ab-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				mygoui.Text("复读").Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.Width(54))
				var setA func()
				if hasTrack {
					setA = func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetLoopPointA})
					}
				}
				s.renderChoiceChip(tok, pal, mp, "", "btn-loop-a", "设 A", pb.LoopASet, setA)
				bCanSet := hasTrack && pb.LoopASet && pb.PositionMS > pb.LoopStartMS
				var setB func()
				if bCanSet {
					setB = func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetLoopPointB})
					}
				}
				s.renderChoiceChip(tok, pal, mp, "", "btn-loop-b", "设 B", pb.LoopActive, setB)
				if hasTrack && !bCanSet {
					hint := "B 需晚于 A，请先播放到 A 之后"
					if !pb.LoopASet {
						hint = "请先设置 A 点，B 需晚于 A"
					}

					mygoui.Text(hint).
						Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)))
				}
				if pb.LoopASet || pb.LoopActive {
					s.renderGhostButton(tok, pal, mp, "btn-loop-clear", "清除 AB", "清除 AB 复读", func() {
						s.dispatch(domain.Action{Kind: domain.ActionClearLoopRange})
					})
				}
			})

			mygoui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(toColor(pal.divider)))

			mygoui.Row().Key("np-gain-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				mygoui.Text("增益").Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.Width(54))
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
				s.renderChoiceChip(tok, pal, mp, "", "btn-gain-dec", "−", false, gainDec)
				gainText := fmt.Sprintf("%+.1f dB", curGain)
				if math.Abs(curGain) < 0.05 {
					gainText = "0.0 dB"
				}
				s.renderGhostButton(tok, pal, mp, "btn-gain-reset", gainText, "重置单曲增益", gainReset)
				s.renderChoiceChip(tok, pal, mp, "", "btn-gain-inc", "+", false, gainInc)
			})

			mygoui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(toColor(pal.divider)))

			mygoui.Row().Key("np-lyric-offset-row").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
				mygoui.Text("歌词偏移").Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.Width(54))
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
				s.renderChoiceChip(tok, pal, mp, "", "btn-lyric-off-advance", "提前", false, offAdvance)
				if snap.LyricOffsetMS != 0 {
					s.renderGhostButton(tok, pal, mp, "btn-lyric-off-reset", formatLyricOffset(snap.LyricOffsetMS), "重置歌词时间偏移", offReset)
				} else {
					mygoui.Text("0.00 s").Style(mygostyle.Width(46), mygostyle.TextAlign(mygostyle.Center), mygostyle.FontSize(tok.Metrics.FontSM), mygostyle.TextColor(toColor(pal.textMuted)), mygostyle.NoWrap(true))
				}
				s.renderChoiceChip(tok, pal, mp, "", "btn-lyric-off-delay", "延后", false, offDelay)
			})
			if !hasTrack {
				mygoui.Text("播放任意曲目后可调整单曲增益与歌词偏移。").
					Style(mygostyle.FontSize(tok.Metrics.FontXS), mygostyle.TextColor(toColor(pal.textMuted)))
			}
		})
	})
}
