package ui

import (
	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

const (
	MiniPlayerWidth  = 356
	MiniPlayerHeight = 108
)

// MiniPlayerView uses a separate Shell so controls never share handles with
// the main window. No artwork requests or timers originate from the view.
func (s *Shell) MiniPlayerView(dismiss func()) { s.mount(func() { s.renderMini(dismiss) }) }
func (s *Shell) renderMini(dismiss func()) {
	c := mygoui.Current()
	snap := s.snapshot()
	tok := resolveTokens(s.themeResolver(), snap.Settings, snap.SystemDark)
	applyUITheme(tok)
	pal := resolvePalette(tok, false, false)
	m := tok.Metrics
	mp := newMotionProfile(snap.Settings.ReducedMotion || mygoui.Untrack(func() bool { return c.Preferences().ReduceMotion }))
	pb := snap.Playback
	title, artist, cover := domain.AppName, "未在播放", ""
	if tr := pb.Current; tr != nil {
		title, artist, cover = trackDisplayTitle(*tr), trackArtistAlbum(*tr), tr.CoverRef
		if tr.Artist == "" && tr.Album == "" && tr.SourceID != "local" {
			artist = "未知艺人"
		}
	}
	clock := ""
	switch {
	case pb.Current == nil:
	case pb.LoadError != "":
		clock = "播放失败"
	case pb.Status == domain.PlaybackLoading:
		clock = "加载中…"
	default:
		clock = formatCompactDurationMS(pb.PositionMS)
		if pb.DurationMS > 0 {
			clock += " / " + formatCompactDurationMS(pb.DurationMS)
		}
	}
	c.Root().Style(style.Background(style.Transparent))

	mygoui.Shortcut(0, mygoui.KeyEscape, dismiss)
	gap := min(m.SpaceSM, 12)

	mygoui.Row().Key("mini-player").Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip), style.Radius(m.RadiusLG), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.borderStrong)), style.Padding(gap), style.Gap(gap), style.Align(style.Center)).Children(func() {
		mygoui.Box().Key("mini-drag-cover").Style(style.NoShrink(true)).DragWindow().Children(func() {
			s.renderCoverThumb("mini-cover", tok, pal, cover, 80)
		})

		mygoui.Column().Key("mini-content").Style(style.Grow(1), style.MinWidth(0), style.Gap(min(m.SpaceXS, 6))).Children(func() {
			mygoui.Row().Key("mini-caption").Style(style.Width(style.Fill), style.Align(style.Start), style.Gap(m.SpaceXS)).Children(func() {
				mygoui.Column().Key("mini-drag-title").Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.ClipX)).DragWindow().Children(func() {
					mygoui.Text(title).Key("mini-title").Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(min(m.FontBody, 16)), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

					mygoui.Text(artist).Key("mini-artist").Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(min(m.FontSM, 13)), style.TextColor(toColor(pal.textSecondary)))
				})
				s.renderSVGIconButton(tok, pal, mp, "mini-close", iconClose, "关闭切歌小窗", 26, 14, false, dismiss)
			})

			mygoui.Row().Key("mini-actions").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(m.SpaceXS)).Children(func() {
				s.renderTransportControls(tok, pal, mp, "mini", "小窗", pb, 34)

				mygoui.Text(clock).Key("mini-clock").Style(style.Grow(1), style.MinWidth(0), style.TextAlign(style.End), style.SingleLine(true), style.FontSize(min(m.FontXS, 12)), style.TextColor(toColor(pal.textMuted)))
			})
		})
	})
}
