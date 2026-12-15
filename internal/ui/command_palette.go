package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

type paletteCommand struct {
	id       string
	group    string
	title    string
	subtitle string
	shortcut string
	keywords string
	run      func()
}

func (s *Shell) buildCommandPaletteItems(snap domain.Snapshot) []paletteCommand {
	closeAnd := func(actions ...domain.Action) func() {
		return func() {
			s.cmdQuery = ""
			s.cmdSelected = 0
			s.dispatch(domain.Action{Kind: domain.ActionSetCommandPaletteOpen, BoolValue: false})
			for _, a := range actions {
				s.dispatch(a)
			}
		}
	}

	items := make([]paletteCommand, 0, 48)

	// 1. Playback & overlay actions.
	if snap.Playback.Current != nil {
		playTitle := "播放当前曲目"
		if snap.Playback.Status == domain.PlaybackPlaying {
			playTitle = "暂停播放"
		}
		items = append(items,
			paletteCommand{
				id: "cmd-play-pause", group: "播放", title: playTitle, subtitle: "切换播放或暂停",
				keywords: "play pause 播放 暂停", run: closeAnd(domain.Action{Kind: domain.ActionTogglePlayPause}),
			},
			paletteCommand{
				id: "cmd-next", group: "播放", title: "下一首", subtitle: "切换到待播队列下一首曲目",
				keywords: "next skip 下一首 切歌", run: closeAnd(domain.Action{Kind: domain.ActionNextTrack}),
			},
			paletteCommand{
				id: "cmd-prev", group: "播放", title: "上一首", subtitle: "回到上一首或重头播放",
				keywords: "prev previous 上一首", run: closeAnd(domain.Action{Kind: domain.ActionPrevTrack}),
			},
		)
	}
	// Overlay commands stay available even with an empty queue.
	items = append(items,
		paletteCommand{
			id: "cmd-now-playing", group: "界面", title: "展开 / 收起正在播放", subtitle: "进入沉浸式播放页",
			keywords: "now playing vinyl 播放页 黑胶", run: closeAnd(domain.Action{Kind: domain.ActionToggleNowPlaying}),
		},
		paletteCommand{
			id: "cmd-queue", group: "界面", title: "展开 / 收起播放队列", subtitle: "查看与调整待播清单",
			keywords: "queue 待播 队列", run: closeAnd(domain.Action{Kind: domain.ActionToggleQueueDrawer}),
		},
		paletteCommand{
			id: "cmd-fullscreen", group: "界面", title: "切换全屏模式", subtitle: "进入或退出全屏窗口", shortcut: "F11",
			keywords: "fullscreen 全屏 f11", run: closeAnd(domain.Action{Kind: domain.ActionToggleFullscreen}),
		},
	)

	// 2. Desktop windows.
	miniTitle, miniMode := "显示常驻切歌小窗", domain.MiniPlayerPinned
	if snap.Settings.MiniPlayerMode == domain.MiniPlayerPinned {
		miniTitle, miniMode = "关闭常驻切歌小窗", domain.MiniPlayerOff
	}
	items = append(items, paletteCommand{
		id: "cmd-mini-player", group: "界面", title: miniTitle, subtitle: "在置顶小窗中控制上一首、暂停和下一首",
		keywords: "mini player 迷你播放器 悬浮窗 切歌", run: closeAnd(domain.Action{Kind: domain.ActionSetMiniPlayerMode, StringValue: string(miniMode)}),
	})
	ovVisTitle := "显示桌面悬浮歌词"
	if snap.Settings.LyricOverlayVisible {
		ovVisTitle = "隐藏桌面悬浮歌词"
	}
	ovLockTitle := "锁定悬浮歌词点击穿透"
	if snap.Settings.LyricOverlayLocked {
		ovLockTitle = "解锁悬浮歌词点击穿透"
	}
	items = append(items,
		paletteCommand{
			id: "cmd-overlay-vis", group: "悬浮歌词", title: ovVisTitle, subtitle: "切换独立透明置顶桌面歌词窗口", shortcut: "Ctrl+Alt+L",
			keywords: "lyrics overlay float 悬浮歌词 桌面歌词", run: closeAnd(domain.Action{Kind: domain.ActionToggleLyricOverlay}),
		},
		paletteCommand{
			id: "cmd-overlay-lock", group: "悬浮歌词", title: ovLockTitle, subtitle: "切换鼠标穿透锁定状态", shortcut: "Ctrl+Alt+Shift+L",
			keywords: "lock unlock click-through 锁定 解锁 穿透 悬浮歌词", run: closeAnd(domain.Action{Kind: domain.ActionToggleLyricOverlayLocked}),
		},
		paletteCommand{
			id: "cmd-overlay-lines", group: "悬浮歌词", title: "切换悬浮歌词单行 / 双行", subtitle: "在译文预告双行与单行极简之间切换",
			keywords: "single two line 单行 双行 悬浮歌词", run: closeAnd(domain.Action{Kind: domain.ActionSetLyricOverlaySingleLine, BoolValue: !snap.Settings.LyricOverlaySingleLine}),
		},
	)

	// 3. Now Playing skins.
	for _, sk := range NowPlayingSkinOptions() {
		skinID := sk.ID
		skinLabel := sk.Label
		items = append(items, paletteCommand{
			id:       "cmd-skin-" + skinID,
			group:    "播放页皮肤",
			title:    "切换播放页皮肤：" + skinLabel,
			subtitle: "Now Playing · " + skinID,
			keywords: "skin now playing 皮肤 " + skinID + " " + skinLabel,
			run: closeAnd(
				domain.Action{Kind: domain.ActionSetNowPlayingSkin, StringValue: skinID},
				domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: true},
			),
		})
	}

	// 4. Themes (built-in + hot-reloaded user JSON themes).
	for _, th := range snap.Themes {
		thID := th.ID
		thName := th.Name
		sub := "内置主题预设 · " + th.Variant
		if th.Custom {
			sub = "自定义主题"
		}
		items = append(items, paletteCommand{
			id:       "cmd-theme-" + thID,
			group:    "主题",
			title:    "切换主题：" + thName,
			subtitle: sub,
			keywords: "theme 主题 " + thID + " " + thName + " " + th.Variant,
			run:      closeAnd(domain.Action{Kind: domain.ActionSetThemeID, StringValue: thID}),
		})
	}
	items = append(items,
		paletteCommand{
			id: "cmd-theme-system", group: "主题", title: "主题跟随系统明暗", subtitle: "自动切换和纸浅色 / 墨韵深色",
			keywords: "theme system 跟随系统", run: closeAnd(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeSystem}),
		},
		paletteCommand{
			id: "cmd-fluid-main", group: "主题", title: "切换主窗口微弱流体背景", subtitle: "让动态背景轻柔延展到主工作区",
			keywords: "fluid shader 流体 背景 着色器", run: closeAnd(domain.Action{Kind: domain.ActionSetFluidInMain, BoolValue: !snap.Settings.FluidInMainWindow}),
		},
		paletteCommand{
			id: "cmd-themes-reload", group: "主题", title: "重新加载自定义主题", subtitle: "立即刷新自定义主题文件",
			keywords: "reload themes 热重载 主题", run: closeAnd(domain.Action{Kind: domain.ActionReloadThemes}),
		},
		paletteCommand{
			id: "cmd-themes-dir", group: "主题", title: "打开主题目录", subtitle: snap.Storage.ThemesDir,
			keywords: "open themes folder 目录 主题", run: closeAnd(domain.Action{Kind: domain.ActionOpenThemesDir}),
		},
	)

	// 5. Navigation destinations.
	navTargets := []struct {
		sec   domain.NavSection
		title string
		kw    string
	}{
		{domain.NavHome, "前往：首页", "home 首页"},
		{domain.NavDiscover, "前往：发现", "discover 发现 推荐"},
		{domain.NavSearch, "前往：搜索", "search 搜索"},
		{domain.NavLibrary, "前往：歌曲", "library tracks 歌曲 曲库"},
		{domain.NavAlbums, "前往：专辑", "albums 专辑"},
		{domain.NavArtists, "前往：歌手", "artists 歌手 艺人"},
		{domain.NavFavorites, "前往：我喜欢的音乐", "favorites liked 红心 喜欢"},
		{domain.NavPlaylists, "前往：歌单", "playlists 歌单"},
		{domain.NavSmartPlaylists, "前往：智能歌单", "smart playlists 智能歌单"},
		{domain.NavTags, "前往：标签", "tags 标签"},
		{domain.NavStats, "前往：听歌统计", "stats 统计"},
		{domain.NavPlugins, "前往：插件", "plugins market 插件 市场"},
		{domain.NavSettings, "前往：外观与设置", "settings preferences 设置 外观"},
	}
	for _, nt := range navTargets {
		sec := nt.sec
		shortcut := ""
		if sec == domain.NavSettings {
			shortcut = "Ctrl+,"
		}
		items = append(items, paletteCommand{
			id: "cmd-nav-" + string(sec), group: "导航", title: nt.title, subtitle: sectionMeta[sec].summary, shortcut: shortcut,
			keywords: "nav goto " + nt.kw, run: func() {
				// Match sidebar navigation: "前往：专辑/歌手" lands on the list view,
				// not on a detail page left over from an earlier visit.
				switch sec {
				case domain.NavAlbums:
					s.selectedAlbumKey = ""
				case domain.NavArtists:
					s.selectedArtistKey = ""
				}
				closeAnd(domain.Action{Kind: domain.ActionNavigate, Section: sec})()
			},
		})
	}

	// 6. Library utilities.
	items = append(items,
		paletteCommand{
			id: "cmd-rescan", group: "曲库", title: "重新扫描本地音乐目录", subtitle: "更新本地音频标签与封面",
			keywords: "rescan scan local 扫描 本地", run: closeAnd(domain.Action{Kind: domain.ActionRescanLocal}),
		},
		paletteCommand{
			id: "cmd-export-backup", group: "曲库", title: "导出曲库备份", subtitle: "不包含插件账号与密码",
			keywords: "export backup 导出 备份", run: closeAnd(domain.Action{Kind: domain.ActionExportBackup}),
		},
		paletteCommand{
			id: "cmd-import-backup", group: "曲库", title: "导入曲库备份", subtitle: "合并导入曲库、标签与歌单",
			keywords: "import backup 导入 恢复", run: closeAnd(domain.Action{Kind: domain.ActionImportBackup}),
		},
	)

	// 7. Quick track search hits from the local/collected catalog (up to 6 results when typing or browsing).
	query := strings.TrimSpace(s.cmdQuery)
	if query != "" {
		allTracks := catalogTracks(snap)
		added := 0
		for _, tr := range allTracks {
			if !matchesPaletteQuery(query, tr.Title+" "+tr.Artist+" "+tr.Album) {
				continue
			}
			item := tr
			items = append(items, paletteCommand{
				id:       "cmd-track-" + string(item.Key),
				group:    "点播曲目",
				title:    trackDisplayTitle(item),
				subtitle: trackArtistAlbum(item),
				keywords: item.Title + " " + item.Artist + " " + item.Album,
				run: closeAnd(domain.Action{
					Kind:          domain.ActionPlayTrackList,
					Tracks:        []domain.Track{item},
					Index:         0,
					SecondaryText: "command_palette",
				}),
			})
			added++
			if added >= 6 {
				break
			}
		}
	}

	if query == "" {
		return items
	}
	filtered := make([]paletteCommand, 0, len(items))
	for _, it := range items {
		if matchesPaletteQuery(query, it.group+" "+it.title+" "+it.subtitle+" "+it.keywords) {
			filtered = append(filtered, it)
		}
	}
	return filtered
}

func matchesPaletteQuery(query, haystack string) bool {
	tokens := strings.Fields(strings.ToLower(query))
	if len(tokens) == 0 {
		return true
	}
	lower := strings.ToLower(haystack)
	for _, tok := range tokens {
		if !strings.Contains(lower, tok) {
			return false
		}
	}
	return true
}

func (s *Shell) renderCommandPalette(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	items := s.buildCommandPaletteItems(snap)
	if s.cmdSelected < 0 {
		s.cmdSelected = 0
	}
	if len(items) == 0 {
		s.cmdSelected = 0
	} else if s.cmdSelected >= len(items) {
		s.cmdSelected = len(items) - 1
	}

	if !s.cmdWasOpen {
		s.cmdWasOpen = true
		s.cmdSelected = 0
		s.cmdFocus = true
		s.cmdScrollPending = true
	}

	dismiss := func() {
		s.cmdQuery = ""
		s.cmdSelected = 0
		s.cmdFocus = false
		s.dispatch(domain.Action{Kind: domain.ActionSetCommandPaletteOpen, BoolValue: false})
	}
	executeSelected := func() {
		if len(items) > 0 && s.cmdSelected >= 0 && s.cmdSelected < len(items) {
			items[s.cmdSelected].run()
		}
	}

	// Keyboard navigation inside the palette modal.

	mygoui.Shortcut(0, mygoui.KeyDown, func() {
		if len(items) > 0 {
			s.cmdSelected = (s.cmdSelected + 1) % len(items)
			s.cmdScrollPending = true
		}
	})
	mygoui.Shortcut(0, mygoui.KeyUp, func() {
		if len(items) > 0 {
			s.cmdSelected = (s.cmdSelected - 1 + len(items)) % len(items)
			s.cmdScrollPending = true
		}
	})

	scrimBg := theme.Color{R: 12, G: 12, B: 14, A: 0.36}
	if tok.IsDark() {
		scrimBg = theme.Color{R: 0, G: 0, B: 0, A: 0.54}
	}

	mygoui.Box().Key("command-palette-scrim").
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), style.ZIndex(24), style.Background(toColor(scrimBg)), style.Padding(76, 24, 48, 24), style.Align(style.Start), style.Justify(style.Center)).
		OnClick(dismiss).
		Children(func() {
			card := mygoui.Column().Key("command-palette-card").
				Style(style.Width(560), style.MaxHeight(470), style.Background(toColor(tok.Colors.OverlayCardBg.WithAlpha(0.97))), style.BorderWidth(1), style.BorderColor(toColor(pal.borderStrong)), style.Radius(tok.Metrics.RadiusLG), style.Shadow(style.BoxShadow{X: 0, Y: 20, Blur: 48, Spread: 0, Color: toColor(theme.Color{R: 0, G: 0, B: 0, A: 0.28})}), style.Overflow(style.Clip), style.Align(style.Stretch)).
				OnClick(func() {
					// Absorb clicks inside the modal so they do not dismiss the backdrop.
				})

			card.Children(func() {
				// Top search bar.
				mygoui.Row().Key("cmd-search-row").
					Style(style.NoShrink(true), style.Width(style.Fill), style.Padding(14, 16, 12, 16), style.Gap(10), style.Align(style.Center)).
					Children(func() {
						mygoui.Icon(iconCommand).Style(style.Width(16), style.Height(16), style.TextColor(toColor(pal.accent)))

						s.draftInput(&s.cmdQuery, mygoui.SearchField).
							Placeholder("输入命令、主题、皮肤、页面或歌曲名…").
							OnSubmit(executeSelected).Key("cmd-search-input").
							AutoFocus().
							Style(style.Grow(1), style.MinWidth(0)).
							Label("命令面板搜索").
							OnChange(func() {
								s.cmdSelected = 0
								s.cmdScrollPending = true
							})

						s.renderGhostButton(tok, pal, mp, "cmd-close", "Esc", "关闭命令面板", dismiss)
					})

				mygoui.Box().Style(style.NoShrink(true), style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))

				if len(items) == 0 {
					mygoui.Column().Key("cmd-empty").Style(style.Padding(36, 24, 36, 24), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
						mygoui.Text("没有匹配的命令或曲目").Style(style.FontSize(tok.Metrics.FontBody), style.TextColor(toColor(pal.textSecondary)))

						mygoui.Text("试试搜索「黑胶」「暖调」「悬浮歌词」「统计」或曲库歌名").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
					})
				} else {
					s.scrollView("cmd-results-scroll").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
						mygoui.Column().Key("cmd-results-list").Style(style.Width(style.Fill), style.Padding(8, 10, 10, 10), style.Gap(3), style.Align(style.Stretch)).Children(func() {
							for i, it := range items {
								idx := i
								cmd := it
								selected := idx == s.cmdSelected

								row := mygoui.Row().Key(fmt.Sprintf("cmd-item-%s", cmd.id)).
									Style(style.Width(style.Fill), style.Padding(8, 12, 8, 12), style.Gap(10), style.Radius(tok.Metrics.RadiusSM), style.Align(style.Center), style.Cursor(style.CursorPointer)).
									Role(mygoui.RoleButton).
									Label(cmd.title).
									Focusable()

								if selected {
									row.Style(style.Background(toColor(pal.accentSoft)))
									if s.cmdScrollPending {
										row.ScrollIntoView(mygoui.ScrollIntoViewOptions{})
										s.cmdScrollPending = false
									}
								} else {
									row.Style(controlFeedback(pal))
								}
								row.OnClick(cmd.run)
								row.Children(func() {
									mygoui.Box().
										Style(style.NoShrink(true), style.Padding(2, 7, 2, 7), style.Radius(tok.Metrics.RadiusPill), style.Background(toColor(pal.controlBg))).
										Children(func() {
											mygoui.Text(cmd.group).Style(style.FontSize(10.5), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
										})
									mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Gap(2)).Children(func() {
										titleCol := pal.textPrimary
										if selected && !tok.IsDark() {
											titleCol = pal.accent
										}

										mygoui.Text(cmd.title).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(500), style.TextColor(toColor(titleCol)))
										if cmd.subtitle != "" {
											mygoui.Text(cmd.subtitle).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(11.5), style.TextColor(toColor(pal.textMuted)))
										}
									})
									if cmd.shortcut != "" {
										mygoui.Box().
											Style(style.NoShrink(true), style.Padding(2, 7, 2, 7), style.Radius(5), style.BorderWidth(1), style.BorderColor(toColor(pal.border))).
											Children(func() {
												mygoui.Text(cmd.shortcut).Style(style.FontSize(10.5), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
											})
									}
								})
							}
						})
					})
				}

				mygoui.Box().Style(style.NoShrink(true), style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))
				mygoui.Row().Key("cmd-footer").Style(style.NoShrink(true), style.Width(style.Fill), style.Padding(8, 16, 8, 16), style.Gap(14), style.Align(style.Center)).Children(func() {
					mygoui.Text("↑↓ 选择 · Enter 执行 · Esc 关闭").Style(style.FontSize(11), style.TextColor(toColor(pal.textMuted)))
					mygoui.Spacer()

					mygoui.Textf("%d 项", len(items)).Style(style.FontSize(11), style.TextColor(toColor(pal.textMuted)))
				})
			})
		})
}
