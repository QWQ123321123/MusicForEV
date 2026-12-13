package ui

import (
	"fmt"
	"strings"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

func (s *Shell) renderLibraryOrganizer(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, hasPlayable bool) {
	m := tok.Metrics
	f := snap.LibraryFilter
	change := func(next domain.LibraryFilter) {
		s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
	}
	mygoui.Row(c.Key("library-issues")).FillWidth().Gap(m.SpaceXS).Wrap().AlignItems(mygoui.Center).Children(func() {
		for _, item := range []struct {
			label string
			issue domain.LibraryIssue
		}{
			{"疑似重复", domain.IssueDuplicate}, {"仅缺源", domain.IssueMissing}, {"资料不全", domain.IssueIncomplete}, {"未打标", domain.IssueUntagged},
		} {
			selected := f.Issue == item.issue
			s.renderChoiceChip(c, tok, pal, mp, "", "issue-"+string(item.issue), item.label, selected, func() {
				next := f.Clone()
				next.Issue = item.issue
				if selected {
					next.Issue = ""
				}
				change(next)
			})
		}
		if f.Active() {
			s.renderGhostButton(c, tok, pal, mp, "reset-organizer", "全部重置", "重置排序和筛选", func() { change(domain.LibraryFilter{}) })
		}
	})
	mygoui.Row(c.Key("library-order")).FillWidth().Gap(m.SpaceXS).Wrap().AlignItems(mygoui.Center).Children(func() {
		mygoui.Text(c.Key("sort-title"), "排序").FontSize(m.FontSM).TextColor(toColor(pal.textSecondary))
		for _, item := range []struct {
			label string
			sort  domain.LibrarySort
		}{
			{"默认", ""}, {"曲名", domain.SortTitle}, {"高分优先", domain.SortRating}, {"时长优先", domain.SortDuration},
		} {
			s.renderChoiceChip(c, tok, pal, mp, "", "order-"+item.label, item.label, f.Sort == item.sort, func() {
				next := f.Clone()
				next.Sort = item.sort
				change(next)
			})
		}
	})
	mygoui.Row(c.Key("library-view-options")).FillWidth().Gap(m.SpaceXS).Wrap().AlignItems(mygoui.Center).Children(func() {
		pct := snap.Settings.LibraryTitlePercent
		if pct == 0 {
			pct = 60
		}
		mygoui.Textf(c, "标题列 %d%%", pct).FontSize(m.FontSM).TextColor(toColor(pal.textSecondary))
		for _, opt := range []struct {
			label string
			n     int
		}{{"缩窄", pct - 5}, {"默认宽度", 60}, {"加宽", pct + 5}} {
			var click func()
			if opt.n >= 40 && opt.n <= 80 && opt.n != pct {
				click = func() { s.dispatch(domain.Action{Kind: domain.ActionLibraryWidth, Index: opt.n}) }
			}
			s.renderChoiceChip(c, tok, pal, mp, "", "column-"+opt.label, opt.label, false, click)
		}
		label := "补全缺失封面"
		if snap.CoverProgress != "" {
			label = fmt.Sprintf("停止补图 %s", snap.CoverProgress)
		}
		s.renderChoiceChip(c, tok, pal, mp, "", "cover-batch", label, snap.CoverProgress != "", func() { s.dispatch(domain.Action{Kind: domain.ActionCoverBatch, BoolValue: snap.CoverProgress == ""}) })
	})
	if f.Issue == domain.IssueDuplicate {
		mygoui.Text(c.Key("duplicate-note"), "同名、同艺人且时长相差不超过 2 秒，仅供核对，不会自动合并。").FillWidth().FontSize(m.FontXS).TextColor(toColor(pal.textSecondary))
	}
	if !hasPlayable || snap.LibraryBusy {
		return
	}
	label := "将结果存为歌单"
	if f.IncludeUnavailable {
		label = "仅保存可用歌曲"
	}
	save := func() {
		name := strings.TrimSpace(s.libraryPlaylistName)
		if name == "" {
			return
		}
		tracks := snap.LibraryTracks
		if f.IncludeUnavailable {
			tracks = make([]domain.Track, 0, len(snap.LibraryTracks))
			for _, tr := range snap.LibraryTracks {
				if tr.Available {
					tracks = append(tracks, tr)
				}
			}
			if len(tracks) == 0 {
				return
			}
		}
		s.dispatch(domain.Action{Kind: domain.ActionCreatePlaylist, StringValue: name, Tracks: tracks})
		s.libraryPlaylistName = ""
	}
	mygoui.Row(c.Key("library-save")).FillWidth().Gap(m.SpaceSM).AlignItems(mygoui.Center).Children(func() {
		mygoui.TextInput(c.Key("library-playlist-name"), &s.libraryPlaylistName).MinWidth(0).Grow(1).Placeholder("新歌单名称").Label("整理歌单名称").OnSubmit(save)
		var submit func()
		if strings.TrimSpace(s.libraryPlaylistName) != "" {
			submit = save
		}
		s.renderChoiceChip(c, tok, pal, mp, "", "save-organized", label, true, submit)
	})
}
