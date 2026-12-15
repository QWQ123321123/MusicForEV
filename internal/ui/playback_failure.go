package ui

import (
	"strings"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// Only interpret stream rejections. In particular, "unavailable" alone says
// nothing about copyright, and some providers report VIP and rights together.
func playbackFailureReason(raw string) string {
	hook, reason, ok := strings.Cut(raw, " 失败：")
	if !ok || !strings.HasPrefix(hook, "插件 ") || !(strings.HasSuffix(hook, ".stream") || strings.HasSuffix(hook, ".resolveStream")) {
		return raw
	}
	reason = strings.TrimSpace(reason)
	code, message, coded := strings.Cut(reason, ": ")
	if coded && (code == "unavailable" || code == "signIn" || code == "Error") {
		reason = strings.TrimSpace(message)
	}
	switch {
	case strings.HasSuffix(reason, "需要 VIP 或没有版权"), strings.HasSuffix(reason, "VIP or copyright"):
		return "可能需要 VIP，或该音源暂无版权。请在原平台确认，或尝试换源。"
	case reason == "暂无版权", reason == "无版权", reason == "没有版权", reason == "No copyright":
		return "该音源暂无这首歌的播放版权，请尝试换源。"
	case reason == "登录后才能播放这首", reason == "Sign in to play this":
		return "请先登录该音源，再重试播放。"
	case strings.HasSuffix(reason, "登录已失效，请重新登录"), strings.HasSuffix(reason, "sign-in has expired, sign in again"):
		return "登录已失效，请重新登录该音源后重试。"
	case reason == "", reason == "unavailable":
		return "音源未提供可播放的音频，请稍后重试或换源。"
	default:
		return reason
	}
}

func (s *Shell) renderPlaybackFailure(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	p, m := snap.Playback, tok.Metrics
	heading := "播放失败"
	if name := collectionSourceName(snap, p.Current.SourceID); name != "" {
		heading += " · " + name
	}

	w, _ := windowSize()

	mygoui.Column().Key("playback-failure").Style(style.Position(style.Absolute), style.ZIndex(24), style.Left(m.SpaceLG), style.Bottom(m.PlayerBarHeight+m.SpaceMD), style.Width(min(w-2*m.SpaceLG, m.FontBody*34)), style.Gap(m.SpaceXS), style.Padding(m.SpaceSM, m.SpaceMD), style.Radius(m.RadiusMD), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Background(toColor(pal.drawerBg))).Children(func() {
		mygoui.Row().Key("failure-header").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(m.SpaceXS)).Children(func() {
			mygoui.Text(heading).Key("failure-title").Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.FontSize(m.FontBody), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary))).Tooltip(heading)
			s.renderChoiceChip(tok, pal, mp, "", "retry-playback", "重试", true, func() { s.dispatch(domain.Action{Kind: domain.ActionTogglePlayPause}) })
			s.renderGhostButton(tok, pal, mp, "relink-playback", "换源", "为当前曲目换源", func() { s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: p.Current}) })
			if p.CanSkip {
				s.renderGhostButton(tok, pal, mp, "skip-failure", "跳过", "跳过播放失败的歌曲", func() { s.dispatch(domain.Action{Kind: domain.ActionNextTrack}) })
			}
			s.renderGhostButton(tok, pal, mp, "dismiss-failure", "×", "关闭播放错误", func() { s.dismissedFailureID = p.LoadErrorID })
		})

		mygoui.Text(playbackFailureReason(p.LoadError)).Key("failure-reason").Style(style.Width(style.Fill), style.MaxLines(3), style.FontSize(m.FontSM), style.TextColor(toColor(pal.textPrimary))).Tooltip(p.LoadError)
	})
}
