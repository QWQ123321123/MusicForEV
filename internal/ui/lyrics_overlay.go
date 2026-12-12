package ui

import (
	"fmt"
	"strings"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

// LyricsOverlayView renders the independent frameless transparent always-on-top desktop lyrics window.
// When locked (click-through), controls and backdrop chrome disappear completely so only pure lyrics remain.
type LyricsOverlayView struct {
	snapshot func() domain.Snapshot
	dispatch func(domain.Action)
	resolver ThemeResolver
	playhead smoothPlayhead
}

// NewLyricsOverlayView constructs a pure immediate-mode view for the floating desktop lyrics window.
func NewLyricsOverlayView(snapshot func() domain.Snapshot, dispatch func(domain.Action), resolver ThemeResolver) *LyricsOverlayView {
	return &LyricsOverlayView{
		snapshot: snapshot,
		dispatch: dispatch,
		resolver: resolver,
	}
}

// View renders one frame of the floating desktop lyrics window.
func (v *LyricsOverlayView) View(c *mygoui.Context) {
	snap := v.snapshot()
	tok := resolveTokens(v.resolver, snap.Settings, snap.SystemDark)
	applyUITheme(c, tok)

	c.Root().Background(mygoui.Transparent)

	pb := snap.Playback
	reduced := snap.Settings.ReducedMotion || c.Preferences().ReduceMotion
	locked := snap.Settings.LyricOverlayLocked
	singleLine := snap.Settings.LyricOverlaySingleLine
	fontSize := float32(snap.Settings.LyricOverlayFontSize)
	if fontSize < float32(domain.MinLyricOverlayFontSize) {
		fontSize = float32(domain.DefaultLyricOverlayFontSize)
	}
	subSize := max(fontSize*0.64, 13)
	smoothPosMS := v.playhead.Sample(c.Now(), pb, reduced)
	effPosMS := effectiveLyricPosMSFrom(smoothPosMS, snap.LyricOffsetMS)

	doc := snap.CurrentLyrics
	hasLyrics := doc != nil && len(doc.Lines) > 0
	if hasLyrics && doc.Format != domain.LyricFormatPlain && pb.Status == domain.PlaybackPlaying && !reduced {
		c.AnimationFrame()
	}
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
	sungColor := mygoui.RGB(252, 249, 243)
	unsungColor := mygoui.RGBA(244, 241, 235, 0.58)
	secondaryColor := mygoui.RGBA(236, 232, 224, 0.84)
	shadowColor := mygoui.RGBA(10, 10, 14, 0.88)
	if tok.Colors.Accent.R > 160 || tok.Colors.Accent.G > 150 {
		// Warm/light accent highlights the active karaoke sweep gently while keeping brightness crisp.
		sungColor = toColor(tok.Colors.Accent)
	}

	rootBg := mygoui.Transparent
	rootBorder := mygoui.Transparent
	if !locked {
		rootBg = mygoui.RGBA(20, 20, 24, 0.72)
		rootBorder = mygoui.RGBA(255, 255, 255, 0.16)
	}

	root := mygoui.Column(c.Key("lyrics-overlay-root")).
		Fill().
		Padding(8, 16, 10, 16).
		Gap(6).
		Radius(14).
		Background(rootBg).
		Border(1, rootBorder).
		AlignItems(mygoui.Stretch)

	root.Children(func() {
		if !locked {
			v.renderToolbar(c, snap, pb)
		}

		// Main centered lyrics stage (acts as a drag handle when unlocked).
		stage := mygoui.Column(c.Key("lyrics-overlay-stage")).
			Grow(1).
			MinHeight(0).
			FillWidth().
			Justify(mygoui.Center).
			AlignItems(mygoui.Center).
			Gap(4)
		if !locked {
			stage.DragWindow()
		}
		stage.Children(func() {
			if hasLyrics && activeIdx >= 0 && doc.Format != domain.LyricFormatPlain {
				spans := buildActiveLyricSpans(doc, activeIdx, effPosMS, pb.DurationMS, sungColor, unsungColor, reduced)
				mygoui.RichText(c.Key("overlay-line-primary"), spans...).
					FillWidth().
					SingleLine().
					TextAlign(mygoui.Center).
					FontSize(fontSize).
					FontWeight(700).
					LineHeight(1.32).
					TextShadow(0, 1.5, 6, shadowColor)
			} else {
				mygoui.Text(c.Key("overlay-line-primary"), primaryText).
					FillWidth().
					SingleLine().
					TextAlign(mygoui.Center).
					FontSize(fontSize).
					FontWeight(700).
					LineHeight(1.32).
					TextColor(sungColor).
					TextShadow(0, 1.5, 6, shadowColor)
			}

			if !singleLine && secondaryText != "" {
				mygoui.Text(c.Key("overlay-line-secondary"), secondaryText).
					FillWidth().
					SingleLine().
					TextAlign(mygoui.Center).
					FontSize(subSize).
					FontWeight(500).
					LineHeight(1.32).
					TextColor(secondaryColor).
					TextShadow(0, 1, 5, shadowColor)
			}
		})
	})
}

func (v *LyricsOverlayView) renderToolbar(c *mygoui.Context, snap domain.Snapshot, pb domain.PlaybackSnapshot) {
	isPlaying := pb.Status == domain.PlaybackPlaying
	singleLine := snap.Settings.LyricOverlaySingleLine
	fontSize := snap.Settings.LyricOverlayFontSize

	mygoui.Row(c.Key("overlay-toolbar")).
		Shrink(0).
		FillWidth().
		Height(26).
		Gap(4).
		AlignItems(mygoui.Center).
		DragWindow().
		Children(func() {
			// Left drag grip indicator.
			mygoui.Row(c.Key("overlay-drag-grip")).Gap(4).AlignItems(mygoui.Center).DragWindow().Children(func() {
				mygoui.Icon(c, iconGrip).Width(13).Height(13).TextColor(mygoui.RGBA(255, 255, 255, 0.52))
				mygoui.Text(c, "拖动").FontSize(11).TextColor(mygoui.RGBA(255, 255, 255, 0.56)).NoWrap()
			})

			mygoui.Spacer(c)

			// Playback mini controls.
			v.renderOverlayIconBtn(c, "ov-prev", iconPrev, "悬浮窗上一首", func() {
				v.dispatch(domain.Action{Kind: domain.ActionPrevTrack})
			})
			playIcon := iconPlay
			playLabel := "悬浮窗播放"
			if isPlaying {
				playIcon = iconPause
				playLabel = "悬浮窗暂停"
			}
			v.renderOverlayIconBtn(c, "ov-play", playIcon, playLabel, func() {
				v.dispatch(domain.Action{Kind: domain.ActionTogglePlayPause})
			})
			v.renderOverlayIconBtn(c, "ov-next", iconNext, "悬浮窗下一首", func() {
				v.dispatch(domain.Action{Kind: domain.ActionNextTrack})
			})

			mygoui.Box(c).Width(1).Height(12).Margin(0, 3, 0, 3).Background(mygoui.RGBA(255, 255, 255, 0.16))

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
			v.renderOverlayTextBtn(c, "ov-font-dec", "A−", "减小悬浮歌词字号", false, fontDec)
			v.renderOverlayTextBtn(c, "ov-font-inc", "A+", "增大悬浮歌词字号", false, fontInc)

			// Per-track lyric offset micro-adjust.
			v.renderOverlayTextBtn(c, "ov-off-dec", "-0.25s", "歌词延后 0.25 秒", false, func() {
				v.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: -250})
			})
			if snap.LyricOffsetMS != 0 {
				v.renderOverlayTextBtn(c, "ov-off-reset", formatLyricOffset(snap.LyricOffsetMS), "重置歌词偏移", true, func() {
					v.dispatch(domain.Action{Kind: domain.ActionResetLyricOffset})
				})
			}
			v.renderOverlayTextBtn(c, "ov-off-inc", "+0.25s", "歌词提前 0.25 秒", false, func() {
				v.dispatch(domain.Action{Kind: domain.ActionAdjustLyricOffset, Int64Value: 250})
			})

			mygoui.Box(c).Width(1).Height(12).Margin(0, 3, 0, 3).Background(mygoui.RGBA(255, 255, 255, 0.16))

			// Single/Two line switch.
			lineText := "双行"
			if singleLine {
				lineText = "单行"
			}
			v.renderOverlayTextBtn(c, "ov-lines", lineText, fmt.Sprintf("切换单行或双行显示（当前%s）", lineText), singleLine, func() {
				v.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlaySingleLine, BoolValue: !singleLine})
			})

			mygoui.Spacer(c)

			// Lock click-through (unlocked via tray menu, Settings, Command Palette, or Ctrl+Alt+Shift+L).
			v.renderOverlayIconBtn(c, "ov-lock", iconLock, "锁定穿透", func() {
				v.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayLocked, BoolValue: true})
			})
			v.renderOverlayIconBtn(c, "ov-close", iconClose, "关闭悬浮歌词", func() {
				v.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayVisible, BoolValue: false})
			})
		})
}

func (v *LyricsOverlayView) renderOverlayIconBtn(c *mygoui.Context, key string, svg *mygoui.SVG, label string, onClick func()) {
	btn := mygoui.Box(c.Key(key)).
		Width(24).
		Height(22).
		Radius(6).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable().
		Center()
	fg := mygoui.RGBA(246, 244, 239, 0.82)
	if btn.Pressed() {
		btn.Background(mygoui.RGBA(255, 255, 255, 0.22))
		fg = mygoui.RGB(255, 255, 255)
	} else if btn.Hovered() {
		btn.Background(mygoui.RGBA(255, 255, 255, 0.12))
		fg = mygoui.RGB(255, 255, 255)
	}
	btn.OnClick(onClick)
	btn.Children(func() {
		mygoui.Icon(c, svg).Width(13).Height(13).TextColor(fg)
	})
}

func (v *LyricsOverlayView) renderOverlayTextBtn(c *mygoui.Context, key, text, label string, active bool, onClick func()) {
	btn := mygoui.Box(c.Key(key)).
		Padding(2, 6, 2, 6).
		Radius(6).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable().
		Center()
	if onClick == nil {
		btn.Disabled(true)
	}
	fg := mygoui.RGBA(246, 244, 239, 0.82)
	if active {
		btn.Background(mygoui.RGBA(255, 255, 255, 0.18))
		fg = mygoui.RGB(255, 255, 255)
	} else if btn.Pressed() {
		btn.Background(mygoui.RGBA(255, 255, 255, 0.22))
		fg = mygoui.RGB(255, 255, 255)
	} else if btn.Hovered() {
		btn.Background(mygoui.RGBA(255, 255, 255, 0.12))
		fg = mygoui.RGB(255, 255, 255)
	}
	btn.OnClick(onClick)
	btn.Children(func() {
		mygoui.Text(c, text).FontSize(11).FontWeight(500).TextColor(fg).NoWrap()
	})
}
