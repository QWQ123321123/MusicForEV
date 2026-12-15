package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

func (s *Shell) renderLibraryOrganizer(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, hasPlayable bool) {
	m := tok.Metrics
	f := snap.LibraryFilter
	change := func(next domain.LibraryFilter) {
		s.dispatch(domain.Action{Kind: domain.ActionSetLibraryFilter, LibraryFilter: &next})
	}

	mygoui.Row().Key("library-issues").Style(style.Width(style.Fill), style.Gap(m.SpaceXS), style.Wrap(true), style.Align(style.Center)).Children(func() {
		for _, item := range []struct {
			label string
			issue domain.LibraryIssue
		}{
			{"疑似重复", domain.IssueDuplicate}, {"仅缺源", domain.IssueMissing}, {"资料不全", domain.IssueIncomplete}, {"未打标", domain.IssueUntagged},
		} {
			selected := f.Issue == item.issue
			s.renderChoiceChip(tok, pal, mp, "", "issue-"+string(item.issue), item.label, selected, func() {
				next := f.Clone()
				next.Issue = item.issue
				if selected {
					next.Issue = ""
				}
				change(next)
			})
		}
		if f.Active() {
			s.renderGhostButton(tok, pal, mp, "reset-organizer", "全部重置", "重置排序和筛选", func() { change(domain.LibraryFilter{}) })
		}
	})

	mygoui.Row().Key("library-order").Style(style.Width(style.Fill), style.Gap(m.SpaceXS), style.Wrap(true), style.Align(style.Center)).Children(func() {
		mygoui.Text("排序").Key("sort-title").Style(style.FontSize(m.FontSM), style.TextColor(toColor(pal.textSecondary)))
		for _, item := range []struct {
			label string
			sort  domain.LibrarySort
		}{
			{"默认", ""}, {"曲名", domain.SortTitle}, {"高分优先", domain.SortRating}, {"时长优先", domain.SortDuration},
		} {
			s.renderChoiceChip(tok, pal, mp, "", "order-"+item.label, item.label, f.Sort == item.sort, func() {
				next := f.Clone()
				next.Sort = item.sort
				change(next)
			})
		}
	})

	mygoui.Row().Key("library-view-options").Style(style.Width(style.Fill), style.Gap(m.SpaceXS), style.Wrap(true), style.Align(style.Center)).Children(func() {
		pct := snap.Settings.LibraryTitlePercent
		if pct == 0 {
			pct = 60
		}

		mygoui.Textf("标题列 %d%%", pct).Style(style.FontSize(m.FontSM), style.TextColor(toColor(pal.textSecondary)))
		for _, opt := range []struct {
			label string
			n     int
		}{{"缩窄", pct - 5}, {"默认宽度", 60}, {"加宽", pct + 5}} {
			var click func()
			if opt.n >= 40 && opt.n <= 80 && opt.n != pct {
				click = func() { s.dispatch(domain.Action{Kind: domain.ActionLibraryWidth, Index: opt.n}) }
			}
			s.renderChoiceChip(tok, pal, mp, "", "column-"+opt.label, opt.label, false, click)
		}
		label := "补全缺失封面"
		if snap.CoverProgress != "" {
			label = fmt.Sprintf("停止补图 %s", snap.CoverProgress)
		}
		s.renderChoiceChip(tok, pal, mp, "", "cover-batch", label, snap.CoverProgress != "", func() { s.dispatch(domain.Action{Kind: domain.ActionCoverBatch, BoolValue: snap.CoverProgress == ""}) })
	})
	if f.Issue == domain.IssueDuplicate {
		mygoui.Text("同名、同艺人且时长相差不超过 2 秒，仅供核对，不会自动合并。").Key("duplicate-note").Style(style.Width(style.Fill), style.FontSize(m.FontXS), style.TextColor(toColor(pal.textSecondary)))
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

	mygoui.Row().Key("library-save").Style(style.Width(style.Fill), style.Gap(m.SpaceSM), style.Align(style.Center)).Children(func() {
		s.draftInput(&s.libraryPlaylistName, mygoui.TextInput).Placeholder("新歌单名称").OnSubmit(save).Key("library-playlist-name").Style(style.MinWidth(0), style.Grow(1)).Label("整理歌单名称")
		var submit func()
		if strings.TrimSpace(s.libraryPlaylistName) != "" {
			submit = save
		}
		s.renderChoiceChip(tok, pal, mp, "", "save-organized", label, true, submit)
	})
}
