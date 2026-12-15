package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

// LyricsOverlayView renders the independent frameless transparent always-on-top desktop lyrics window.
// When locked (click-through), controls and backdrop chrome disappear completely so only pure lyrics remain.
type LyricsOverlayView struct {
	viewState
	snapshot func() domain.Snapshot
	dispatch func(domain.Action)
	resolver ThemeResolver
}

// NewLyricsOverlayView constructs a native reactive view for the floating desktop lyrics window.
func NewLyricsOverlayView(snapshot func() domain.Snapshot, dispatch func(domain.Action), resolver ThemeResolver) *LyricsOverlayView {
	return &LyricsOverlayView{
		snapshot: snapshot,
		dispatch: dispatch,
		resolver: resolver,
	}
}

// View mounts the floating desktop lyrics window.
func (v *LyricsOverlayView) View() { v.mount(v.render) }
func (v *LyricsOverlayView) render() {
	c := mygoui.Current()
	snap := v.snapshot()
	tok := resolveTokens(v.resolver, snap.Settings, snap.SystemDark)
	applyUITheme(tok)

	c.Root().Style(s.Background(s.Transparent))

	pb := snap.Playback
	reduced := snap.Settings.ReducedMotion || mygoui.Untrack(func() bool { return c.Preferences().ReduceMotion })
	locked := snap.Settings.LyricOverlayLocked
	singleLine := snap.Settings.LyricOverlaySingleLine
	fontSize := float32(snap.Settings.LyricOverlayFontSize)
	if fontSize < float32(domain.MinLyricOverlayFontSize) {
		fontSize = float32(domain.DefaultLyricOverlayFontSize)
	}
	subSize := max(fontSize*0.64, 13)
	v.bindPlayback(snap, snap.CurrentLyrics != nil && len(snap.CurrentLyrics.Lines) > 0, reduced)
	smoothPosMS := v.position.Peek()
	effPosMS := effectiveLyricPosMSFrom(smoothPosMS, snap.LyricOffsetMS)

	doc := snap.CurrentLyrics
	hasLyrics := doc != nil && len(doc.Lines) > 0

	activeIdx := -1
	primaryText := ""
	secondaryText := ""

	if hasLyrics {
		activeIdx = doc.ActiveLineIndex(effPosMS)
		if activeIdx < 0 {
			activeIdx = 0
		}
		if activeIdx >= len(doc.Lines) {
			activeIdx = len(doc.Lines) - 1
		}
		primaryText = strings.TrimSpace(doc.Lines[activeIdx].Text)
		if primaryText == "" {
			primaryText = "· · ·"
		}
		if !singleLine {
			if tr := strings.TrimSpace(doc.Lines[activeIdx].Translation); tr != "" {
				secondaryText = tr
			} else if activeIdx+1 < len(doc.Lines) {
				secondaryText = strings.TrimSpace(doc.Lines[activeIdx+1].Text)
			}
		}
	} else if pb.Current != nil {
		primaryText = trackDisplayTitle(*pb.Current)
		if !singleLine {
			secondaryText = fallbackText(pb.Current.Artist, "纯音乐或暂未匹配歌词")
		}
	} else {
		primaryText = "MusicForEV · 桌面悬浮歌词"
		if !singleLine {
			secondaryText = "播放任意曲目后在此实时同步歌词"
		}
	}

	// Luminous high-contrast foreground + soft ink shadow ensures crisp readability over any light or dark wallpaper.
	sungColor := s.RGB(252, 249, 243)
	unsungColor := s.RGBA(244, 241, 235, 0.58)
	secondaryColor := s.RGBA(236, 232, 224, 0.84)
	shadowColor := s.RGBA(10, 10, 14, 0.88)
	if tok.Colors.Accent.R > 160 || tok.Colors.Accent.G > 150 {
		// Warm/light accent highlights the active karaoke sweep gently while keeping brightness crisp.
		sungColor = toColor(tok.Colors.Accent)
	}

	rootBg := s.Transparent
	rootBorder := s.Transparent
	if !locked {
		rootBg = s.RGBA(20, 20, 24, 0.72)
		rootBorder = s.RGBA(255, 255, 255, 0.16)
	}

	root := mygoui.Column().Key("lyrics-overlay-root").
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8, 16, 10, 16), s.Gap(6), s.Radius(14), s.Background(rootBg), s.BorderWidth(1), s.BorderColor(rootBorder), s.Align(s.Stretch))

	root.Children(func() {
		if !locked {
			v.renderToolbar(snap, pb)
		}

		// Main centered lyrics stage (acts as a drag handle when unlocked).
		stage := mygoui.Column().Key("lyrics-overlay-stage").
			Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(4))
		if !locked {
			stage.DragWindow()
		}
		stage.Children(func() {
			if hasLyrics && activeIdx >= 0 && doc.Format != domain.LyricFormatPlain {
				spans := func() []mygoui.Span {
					return buildActiveLyricSpans(doc, activeIdx, effectiveLyricPosMSFrom(v.position.Get(), snap.LyricOffsetMS), pb.DurationMS, sungColor, unsungColor, reduced)
				}

				mygoui.Spans(spans).Key("overlay-line-primary").
					Style(s.Width(s.Fill), s.SingleLine(true), s.TextAlign(s.Center), s.FontSize(fontSize), s.FontWeight(700), s.LineHeight(1.32), mygoui.TextShadow(0, 1.5, 6, shadowColor))
			} else {
				mygoui.Text(primaryText).Key("overlay-line-primary").
					Style(s.Width(s.Fill), s.SingleLine(true), s.TextAlign(s.Center), s.FontSize(fontSize), s.FontWeight(700), s.LineHeight(1.32), s.TextColor(sungColor), mygoui.TextShadow(0, 1.5, 6, shadowColor))
			}

			if !singleLine && secondaryText != "" {
				mygoui.Text(secondaryText).Key("overlay-line-secondary").
					Style(s.Width(s.Fill), s.SingleLine(true), s.TextAlign(s.Center), s.FontSize(subSize), s.FontWeight(500), s.LineHeight(1.32), s.TextColor(secondaryColor), mygoui.TextShadow(0, 1, 5, shadowColor))
			}
		})
	})
}

func (v *LyricsOverlayView) renderToolbar(snap domain.Snapshot, pb domain.PlaybackSnapshot) {
	isPlaying := pb.Status == domain.PlaybackPlaying
	singleLine := snap.Settings.LyricOverlaySingleLine
	fontSize := snap.Settings.LyricOverlayFontSize

	mygoui.Row().Key("overlay-toolbar").
		Style(s.NoShrink(true), s.Width(s.Fill), s.Height(26), s.Gap(4), s.Align(s.Center)).
		DragWindow().
		Children(func() {
			// Left drag grip indicator.
			mygoui.Row().Key("overlay-drag-grip").Style(s.Gap(4), s.Align(s.Center)).DragWindow().Children(func() {
				mygoui.Icon(iconGrip).Style(s.Width(13), s.Height(13), s.TextColor(s.RGBA(255, 255, 255, 0.52)))
				mygoui.Text("拖动").Style(s.FontSize(11), s.TextColor(s.RGBA(255, 255, 255, 0.56)), s.NoWrap(true))
			})

			mygoui.Spacer()

			// Playback mini controls.
			v.renderOverlayIconBtn("ov-prev", iconPrev, "悬浮窗上一首", func() {
				v.dispatch(domain.Action{Kind: domain.ActionPrevTrack})
			})
			playIcon := iconPlay
			playLabel := "悬浮窗播放"
			if isPlaying {
				playIcon = iconPause
				playLabel = "悬浮窗暂停"
			}
			v.renderOverlayIconBtn("ov-play", playIcon, playLabel, func() {
				v.dispatch(domain.Action{Kind: domain.ActionTogglePlayPause})
			})
			v.renderOverlayIconBtn("ov-next", iconNext, "悬浮窗下一首", func() {
				v.dispatch(domain.Action{Kind: domain.ActionNextTrack})
			})

			mygoui.Box().Style(s.Width(1), s.Height(12), s.Margin(0, 3, 0, 3), s.Background(s.RGBA(255, 255, 255, 0.16)))

			// Font size controls (disabled at the 16–44 px host clamp).
			var fontDec, fontInc func()
			if fontSize > 16 {
				fontDec = func() {
					v.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayFontSize, Index: fontSize - 2})
				}
			}
			if fontSize < 44 {
				fontInc = func() {
					v.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayFontSize, Index: fontSize + 2})
				}
			}
			v.renderOverlayTextBtn("ov-font-dec", "A−", "减小悬浮歌词字号", false, fontDec)
			v.renderOverlayTextBtn("ov-font-inc", "A+", "增大悬浮歌词字号", false, fontInc)

			// Per-track lyric offset micro-adjust.
			v.renderOverlayTextBtn("ov-off-dec", "-0.25s", "歌词延后 0.25 秒", false, func() {
				v.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: -250})
			})
			if snap.LyricOffsetMS != 0 {
				v.renderOverlayTextBtn("ov-off-reset", formatLyricOffset(snap.LyricOffsetMS), "重置歌词偏移", true, func() {
					v.dispatch(domain.Action{Kind: domain.ActionResetLyricOffset})
				})
			}
			v.renderOverlayTextBtn("ov-off-inc", "+0.25s", "歌词提前 0.25 秒", false, func() {
				v.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: 250})
			})

			mygoui.Box().Style(s.Width(1), s.Height(12), s.Margin(0, 3, 0, 3), s.Background(s.RGBA(255, 255, 255, 0.16)))

			// Single/Two line switch.
			lineText := "双行"
			if singleLine {
				lineText = "单行"
			}
			v.renderOverlayTextBtn("ov-lines", lineText, fmt.Sprintf("切换单行或双行显示（当前%s）", lineText), singleLine, func() {
				v.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlaySingleLine, BoolValue: !singleLine})
			})

			mygoui.Spacer()

			// Lock click-through (unlocked via tray menu, Settings, Command Palette, or Ctrl+Alt+Shift+L).
			v.renderOverlayIconBtn("ov-lock", iconLock, "锁定穿透", func() {
				v.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayLocked, BoolValue: true})
			})
			v.renderOverlayIconBtn("ov-close", iconClose, "关闭悬浮歌词", func() {
				v.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayVisible, BoolValue: false})
			})
		})
}

func (v *LyricsOverlayView) renderOverlayIconBtn(key string, svg *mygoui.SVG, label string, onClick func()) {
	btn := mygoui.Box().Key(key).
		Style(s.Width(24), s.Height(22), s.Radius(6), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center)).Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	fg := s.RGBA(246, 244, 239, 0.82)

	overlayFeedback(btn)
	btn.OnClick(onClick)
	btn.Children(func() {
		mygoui.Icon(svg).Style(s.Width(13), s.Height(13), s.TextColor(fg))
	})
}

func (v *LyricsOverlayView) renderOverlayTextBtn(key, text, label string, active bool, onClick func()) {
	btn := mygoui.Box().Key(key).
		Style(s.Padding(2, 6, 2, 6), s.Radius(6), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center)).Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	if onClick == nil {
		btn.Disabled(true)
	}
	fg := s.RGBA(246, 244, 239, 0.82)

	if active {
		btn.Style(s.Background(s.RGBA(255, 255, 255, 0.18)))
		fg = s.RGB(255, 255, 255)
	} else {
		overlayFeedback(btn)
	}
	btn.OnClick(onClick)
	btn.Children(func() {
		mygoui.Text(text).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(fg), s.NoWrap(true))
	})
}

func overlayFeedback(btn mygoui.Element) {
	btn.Group().Style(s.Hover(s.Background(s.RGBA(255, 255, 255, 0.12))), s.Pressed(s.Background(s.RGBA(255, 255, 255, 0.22))))
}
