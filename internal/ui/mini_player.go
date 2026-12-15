package ui

import (
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

const (
	MiniPlayerWidth  = 356
	MiniPlayerHeight = 108
)

// MiniPlayerView uses a separate Shell so controls never share handles with
// the main window. No artwork requests or timers originate from the view.
func (s *Shell) MiniPlayerView(c *mygoui.Context, dismiss func()) {
	snap := s.snapshot()
	tok := resolveTokens(s.themeResolver(), snap.Settings, snap.SystemDark)
	applyUITheme(c, tok)
	pal := resolvePalette(tok, false, false)
	m := tok.Metrics
	mp := newMotionProfile(snap.Settings.ReducedMotion || c.Preferences().ReduceMotion)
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
	c.Root().Background(mygoui.Transparent)
	c.OnWindowShortcut(0, mygoui.KeyEscape, dismiss)
	gap := min(m.SpaceSM, 12)
	mygoui.Row(c.Key("mini-player")).Fill().Clip().Radius(m.RadiusLG).
		Background(toColor(pal.cardBg)).Border(1, toColor(pal.borderStrong)).
		Padding(gap).Gap(gap).AlignItems(mygoui.Center).Children(func() {
		mygoui.Box(c.Key("mini-drag-cover")).Shrink(0).DragWindow().Children(func() {
			s.renderCoverThumb(c, "mini-cover", tok, pal, cover, 80)
		})
		mygoui.Column(c.Key("mini-content")).Grow(1).MinWidth(0).Gap(min(m.SpaceXS, 6)).Children(func() {
			mygoui.Row(c.Key("mini-caption")).FillWidth().AlignItems(mygoui.Start).Gap(m.SpaceXS).Children(func() {
				mygoui.Column(c.Key("mini-drag-title")).Grow(1).MinWidth(0).ClipX().DragWindow().Children(func() {
					mygoui.Text(c.Key("mini-title"), title).FillWidth().SingleLine().FontSize(min(m.FontBody, 16)).FontWeight(600).TextColor(toColor(pal.textPrimary))
					mygoui.Text(c.Key("mini-artist"), artist).FillWidth().SingleLine().FontSize(min(m.FontSM, 13)).TextColor(toColor(pal.textSecondary))
				})
				s.renderSVGIconButton(c, tok, pal, mp, "mini-close", iconClose, "关闭切歌小窗", 26, 14, false, dismiss)
			})
			mygoui.Row(c.Key("mini-actions")).FillWidth().AlignItems(mygoui.Center).Gap(m.SpaceXS).Children(func() {
				s.renderTransportControls(c, tok, pal, mp, "mini", "小窗", pb, 34)
				mygoui.Text(c.Key("mini-clock"), clock).Grow(1).MinWidth(0).TextAlign(mygoui.End).SingleLine().FontSize(min(m.FontXS, 12)).TextColor(toColor(pal.textMuted))
			})
		})
	})
}
