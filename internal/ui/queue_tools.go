package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// The engine owns the five-second undo window. Success messages have their
// own UI clock and may expire without changing the persistent error banner.
func (s *Shell) renderPlaybackFeedback(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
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
	failed := p.LoadError != "" && p.Current != nil && p.LoadErrorID != s.dismissedFailureID
	text := snap.Toast
	switch {
	case undo:
		text = "已清空播放队列"
	case failed:
		text = "播放失败 · " + p.LoadError
	case text == "" || !now.Before(s.toastUntil):
		return
	default:
		c.After(s.toastUntil.Sub(now))
	}
	w, _ := c.Size()
	limit := min(w/2, m.FontBody*32)
	mygoui.Row(c.Key("playback-feedback")).Absolute().ZIndex(24).Left(m.SpaceLG).Bottom(m.PlayerBarHeight+m.SpaceMD).MaxWidth(limit).IgnoreInput(!undo && !failed).AlignItems(mygoui.Center).Gap(m.SpaceSM).Padding(m.SpaceSM, m.SpaceMD).Radius(m.RadiusMD).Border(1, toColor(pal.border)).Background(toColor(pal.drawerBg)).Children(func() {
		msg := mygoui.Text(c.Key("feedback-text"), text).MinWidth(0).Shrink(1).SingleLine().Ellipsis("…").FontSize(m.FontSM).TextColor(toColor(pal.textPrimary))
		if undo {
			s.renderChoiceChip(c, tok, pal, mp, "", "undo-queue", "撤销", true, func() { s.dispatch(domain.Action{Kind: domain.ActionUndoClearQueue, Int64Value: int64(p.UndoClearID)}) })
		}
		if failed {
			msg.Tooltip(text)
			s.renderChoiceChip(c, tok, pal, mp, "", "retry-playback", "重试", true, func() { s.dispatch(domain.Action{Kind: domain.ActionTogglePlayPause}) })
			s.renderGhostButton(c, tok, pal, mp, "relink-playback", "换源", "为当前曲目换源", func() { s.dispatch(domain.Action{Kind: domain.ActionOpenRelink, Track: p.Current}) })
			s.renderGhostButton(c, tok, pal, mp, "dismiss-failure", "×", "关闭播放错误", func() { s.dismissedFailureID = p.LoadErrorID })
		}
	})
}

func (s *Shell) renderQueueTools(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, p domain.PlaybackSnapshot) {
	m := tok.Metrics
	toggle := func(tool string) {
		if s.queueTool == tool {
			s.queueTool = ""
		} else {
			s.queueTool = tool
		}
	}
	mygoui.Column(c.Key("queue-tools")).FillWidth().Shrink(0).Padding(m.SpaceXS, m.SpaceSM).Gap(m.SpaceXS).Children(func() {
		mygoui.Row(c.Key("queue-toolbar")).FillWidth().Wrap().AlignItems(mygoui.Center).Children(func() {
			if len(p.Queue) > 0 {
				s.renderGhostButton(c, tok, pal, mp, "queue-locate", "定位", "定位当前曲目", func() { s.queueList.ScrollTo(p.QueueIndex, mygoui.Center) })
				s.renderGhostButton(c, tok, pal, mp, "queue-unique", "去重", "队列去重", func() { s.dispatch(domain.Action{Kind: domain.ActionDedupeQueue}) })
				order := "排序"
				if s.queueTool == "sort" {
					order = "完成"
				}
				s.renderGhostButton(c, tok, pal, mp, "queue-sort", order, "调整队列顺序", func() { toggle("sort") })
				s.renderGhostButton(c, tok, pal, mp, "queue-save", "存歌单", "保存队列为歌单", func() { toggle("save") })
			}
			s.renderGhostButton(c, tok, pal, mp, "queue-sleep", "定时", "睡眠定时器", func() { toggle("sleep") })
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
			mygoui.Row(c.Key("sleep-status")).FillWidth().AlignItems(mygoui.Center).Children(func() {
				mygoui.Text(c, caption).Grow(1).FontSize(m.FontSM).TextColor(toColor(pal.accent))
				s.renderGhostButton(c, tok, pal, mp, "sleep-cancel", "取消定时", "取消定时", func() { s.dispatch(domain.Action{Kind: domain.ActionSetSleepTimer}) })
			})
		}
		if s.queueTool == "sleep" {
			s.renderSleepTools(c, tok, pal, mp, p)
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
			mygoui.Row(c.Key("queue-save-form")).FillWidth().Gap(m.SpaceXS).AlignItems(mygoui.Center).Children(func() {
				mygoui.TextInput(c.Key("queue-name"), &s.queuePlaylistName).MinWidth(0).Grow(1).Placeholder("歌单名称").Label("队列歌单名称").OnSubmit(save)
				var submit func()
				if strings.TrimSpace(s.queuePlaylistName) != "" {
					submit = save
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "queue-create", "保存歌单", true, submit)
			})
		}
	})
}

func (s *Shell) renderSleepTools(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, p domain.PlaybackSnapshot) {
	m := tok.Metrics
	start := func(mode domain.SleepMode, n int) {
		s.queueTool = ""
		s.dispatch(domain.Action{Kind: domain.ActionSetSleepTimer, StringValue: string(mode), Index: n, BoolValue: mode == domain.SleepMinutes && s.sleepFade})
	}
	mygoui.Column(c.Key("sleep-editor")).FillWidth().Gap(m.SpaceXS).Padding(m.SpaceXS).Children(func() {
		mygoui.Text(c, "睡眠定时器 · 分钟").FontSize(m.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
		mygoui.Row(c.Key("sleep-presets")).FillWidth().Wrap().Gap(m.SpaceXS).Children(func() {
			for _, n := range []int{15, 30, 45, 60, 90} {
				s.renderChoiceChip(c, tok, pal, mp, "", fmt.Sprintf("sleep-%d", n), strconv.Itoa(n), false, func() { start(domain.SleepMinutes, n) })
			}
		})
		mygoui.Row(c.Key("sleep-custom")).FillWidth().AlignItems(mygoui.Center).Gap(m.SpaceXS).Children(func() {
			n, err := strconv.Atoi(strings.TrimSpace(s.sleepInput))
			valid := err == nil && n > 0 && n <= 1440
			submit := func() {
				if valid {
					start(domain.SleepMinutes, n)
				}
			}
			mygoui.TextInput(c.Key("sleep-minutes"), &s.sleepInput).Grow(1).MinWidth(0).Placeholder("自定义 1–1440 分钟").Label("自定义分钟数").OnSubmit(submit)
			var apply func()
			if valid {
				apply = submit
			}
			s.renderChoiceChip(c, tok, pal, mp, "", "sleep-start", "开始定时", true, apply)
		})
		s.renderChoiceChip(c, tok, pal, mp, "", "sleep-fade", "最后 30 秒渐弱", s.sleepFade, func() { s.sleepFade = !s.sleepFade })
		if len(p.Queue) > 0 {
			mygoui.Row(c.Key("sleep-ends")).FillWidth().Gap(m.SpaceXS).Wrap().Children(func() {
				s.renderChoiceChip(c, tok, pal, mp, "", "sleep-track", "本曲结束", p.SleepMode == domain.SleepTrack, func() { start(domain.SleepTrack, 0) })
				s.renderChoiceChip(c, tok, pal, mp, "", "sleep-queue", "队列结束", p.SleepMode == domain.SleepQueue, func() { start(domain.SleepQueue, 0) })
			})
		}
	})
}
