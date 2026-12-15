package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// The engine owns the five-second undo window. Success messages have their
// own UI clock and may expire without changing the persistent error banner.
func (s *Shell) renderPlaybackFeedback(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	c := mygoui.Current()
	now := c.Now()
	if snap.ToastID != s.toastID {
		s.toastID = snap.ToastID
		s.toastUntil = now.Add(3 * time.Second)
	}
	if snap.CommandPaletteOpen || snap.Relink != nil {
		return
	}
	p := snap.Playback
	m := tok.Metrics
	undo := p.UndoClearID != 0 && len(p.Queue) == 0
	text := snap.Toast
	switch {
	case undo:
		text = "已清空播放队列"
	case p.LoadError != "" && p.Current != nil && p.LoadErrorID != s.dismissedFailureID:
		s.renderPlaybackFailure(tok, pal, mp, snap)
		return
	case text == "" || !now.Before(s.toastUntil):
		return
	default:

		mygoui.OnCleanup(c.After(s.toastUntil.Sub(now), s.Refresh))
	}

	w, _ := windowSize()
	limit := min(w/2, m.FontBody*32)

	mygoui.Row().Key("playback-feedback").Style(style.Position(style.Absolute), style.ZIndex(24), style.Left(m.SpaceLG), style.Bottom(m.PlayerBarHeight+m.SpaceMD), style.MaxWidth(limit), style.Align(style.Center), style.Gap(m.SpaceSM), style.Padding(m.SpaceSM, m.SpaceMD), style.Radius(m.RadiusMD), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Background(toColor(pal.drawerBg))).IgnoreInput(!undo).Children(func() {
		mygoui.Text(text).Key("feedback-text").Style(style.MinWidth(0), style.Shrink(1), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(m.FontSM), style.TextColor(toColor(pal.textPrimary)))
		if undo {
			s.renderChoiceChip(tok, pal, mp, "", "undo-queue", "撤销", true, func() { s.dispatch(domain.Action{Kind: domain.ActionUndoClearQueue, Int64Value: int64(p.UndoClearID)}) })
		}
	})
}

func (s *Shell) renderQueueTools(tok theme.Tokens, pal uiPalette, mp motionProfile, p domain.PlaybackSnapshot) {
	m := tok.Metrics
	toggle := func(tool string) {
		if s.queueTool == tool {
			s.queueTool = ""
		} else {
			s.queueTool = tool
		}
	}

	mygoui.Column().Key("queue-tools").Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(m.SpaceXS, m.SpaceSM), style.Gap(m.SpaceXS)).Children(func() {
		mygoui.Row().Key("queue-toolbar").Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center)).Children(func() {
			if len(p.Queue) > 0 {
				s.renderGhostButton(tok, pal, mp, "queue-locate", "定位", "定位当前曲目", func() { s.queueList.ScrollTo(p.QueueIndex, style.Center) })
				s.renderGhostButton(tok, pal, mp, "queue-unique", "去重", "队列去重", func() { s.dispatch(domain.Action{Kind: domain.ActionDedupeQueue}) })
				order := "排序"
				if s.queueTool == "sort" {
					order = "完成"
				}
				s.renderGhostButton(tok, pal, mp, "queue-sort", order, "调整队列顺序", func() { toggle("sort") })
				s.renderGhostButton(tok, pal, mp, "queue-save", "存歌单", "保存队列为歌单", func() { toggle("save") })
			}
			s.renderGhostButton(tok, pal, mp, "queue-sleep", "定时", "睡眠定时器", func() { toggle("sleep") })
		})
		if p.SleepMode != domain.SleepOff {
			caption := "本曲结束后停止"
			switch p.SleepMode {
			case domain.SleepMinutes:
				caption = "将在 " + time.UnixMilli(p.SleepUntilMS).Format("15:04") + " 暂停"
				if p.SleepFade {
					caption += " · 渐弱"
				}
			case domain.SleepQueue:
				caption = "队列播完后停止"
			}
			mygoui.Row().Key("sleep-status").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				mygoui.Text(caption).Style(style.Grow(1), style.FontSize(m.FontSM), style.TextColor(toColor(pal.accent)))
				s.renderGhostButton(tok, pal, mp, "sleep-cancel", "取消定时", "取消定时", func() { s.dispatch(domain.Action{Kind: domain.ActionSetSleepTimer}) })
			})
		}
		if s.queueTool == "sleep" {
			s.renderSleepTools(tok, pal, mp, p)
		}

		if s.queueTool == "save" && len(p.Queue) > 0 {
			save := func() {
				name := strings.TrimSpace(s.queuePlaylistName)
				if name != "" {
					s.dispatch(domain.Action{Kind: domain.ActionCreatePlaylist, StringValue: name, Tracks: p.Queue})
					s.queuePlaylistName = ""
					s.queueTool = ""
				}
			}

			mygoui.Row().Key("queue-save-form").Style(style.Width(style.Fill), style.Gap(m.SpaceXS), style.Align(style.Center)).Children(func() {
				s.draftInput(&s.queuePlaylistName, mygoui.TextInput).Placeholder("歌单名称").OnSubmit(save).Key("queue-name").Style(style.MinWidth(0), style.Grow(1)).Label("队列歌单名称")
				var submit func()
				if strings.TrimSpace(s.queuePlaylistName) != "" {
					submit = save
				}
				s.renderChoiceChip(tok, pal, mp, "", "queue-create", "保存歌单", true, submit)
			})
		}
	})
}

func (s *Shell) renderSleepTools(tok theme.Tokens, pal uiPalette, mp motionProfile, p domain.PlaybackSnapshot) {
	m := tok.Metrics
	start := func(mode domain.SleepMode, n int) {
		s.queueTool = ""
		s.dispatch(domain.Action{Kind: domain.ActionSetSleepTimer, StringValue: string(mode), Index: n, BoolValue: mode == domain.SleepMinutes && s.sleepFade})
	}

	mygoui.Column().Key("sleep-editor").Style(style.Width(style.Fill), style.Gap(m.SpaceXS), style.Padding(m.SpaceXS)).Children(func() {
		mygoui.Text("睡眠定时器 · 分钟").Style(style.FontSize(m.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

		mygoui.Row().Key("sleep-presets").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(m.SpaceXS)).Children(func() {
			for _, n := range []int{15, 30, 45, 60, 90} {
				s.renderChoiceChip(tok, pal, mp, "", fmt.Sprintf("sleep-%d", n), strconv.Itoa(n), false, func() { start(domain.SleepMinutes, n) })
			}
		})

		mygoui.Row().Key("sleep-custom").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(m.SpaceXS)).Children(func() {
			n, err := strconv.Atoi(strings.TrimSpace(s.sleepInput))
			valid := err == nil && n > 0 && n <= 1440
			submit := func() {
				if valid {
					start(domain.SleepMinutes, n)
				}
			}

			s.draftInput(&s.sleepInput, mygoui.TextInput).Placeholder("自定义 1–1440 分钟").OnSubmit(submit).Key("sleep-minutes").Style(style.Grow(1), style.MinWidth(0)).Label("自定义分钟数")
			var apply func()
			if valid {
				apply = submit
			}
			s.renderChoiceChip(tok, pal, mp, "", "sleep-start", "开始定时", true, apply)
		})
		s.renderChoiceChip(tok, pal, mp, "", "sleep-fade", "最后 30 秒渐弱", s.sleepFade, func() { s.sleepFade = !s.sleepFade })
		if len(p.Queue) > 0 {
			mygoui.Row().Key("sleep-ends").Style(style.Width(style.Fill), style.Gap(m.SpaceXS), style.Wrap(true)).Children(func() {
				s.renderChoiceChip(tok, pal, mp, "", "sleep-track", "本曲结束", p.SleepMode == domain.SleepTrack, func() { start(domain.SleepTrack, 0) })
				s.renderChoiceChip(tok, pal, mp, "", "sleep-queue", "队列结束", p.SleepMode == domain.SleepQueue, func() { start(domain.SleepQueue, 0) })
			})
		}
	})
}
