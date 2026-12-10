package ui

import (
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

type navItemSpec struct {
	section domain.NavSection
	label   string
}

type navGroupSpec struct {
	id    string
	title string
	items []navItemSpec
}

var navGroups = []navGroupSpec{
	{
		id:    "explore",
		title: "探索",
		items: []navItemSpec{
			{section: domain.NavDiscover, label: "发现"},
			{section: domain.NavSearch, label: "搜索"},
		},
	},
	{
		id:    "collection",
		title: "曲库",
		items: []navItemSpec{
			{section: domain.NavLibrary, label: "全部曲库"},
			{section: domain.NavPlaylists, label: "歌单"},
			{section: domain.NavSmartPlaylists, label: "智能歌单"},
			{section: domain.NavTags, label: "标签"},
			{section: domain.NavStats, label: "听歌统计"},
		},
	},
	{
		id:    "system",
		title: "系统",
		items: []navItemSpec{
			{section: domain.NavPlugins, label: "插件"},
			{section: domain.NavSettings, label: "外观与设置"},
		},
	},
}

type pageMeta struct {
	eyebrow string
	title   string
	summary string
	detail  string
}

var sectionMeta = map[domain.NavSection]pageMeta{
	domain.NavDiscover: {
		eyebrow: "DISCOVER",
		title:   "发现",
		summary: "尚未启用在线音源插件。",
		detail:  "Phase 2 将接入 MusicForEV 插件宿主，用于浏览第三方插件提供的首页推荐与分区榜单。",
	},
	domain.NavSearch: {
		eyebrow: "SEARCH",
		title:   "搜索",
		summary: "跨音源与本地曲库检索入口已就绪。",
		detail:  "后续将在这里聚合在线插件搜索结果与本地 SQLite FTS5 全文检索；试听不会自动写入个人曲库。",
	},
	domain.NavLibrary: {
		eyebrow: "LIBRARY",
		title:   "全部曲库",
		summary: "这里还很安静。",
		detail:  "收藏、点红心、打标签、评分或加入歌单的曲目都会沉淀在此，与音源缓存分离保存，不会因插件刷新或卸载而丢失。",
	},
	domain.NavPlaylists: {
		eyebrow: "PLAYLISTS",
		title:   "歌单",
		summary: "尚未创建歌单。",
		detail:  "支持混排来自不同插件与本地目录的曲目，并在原音源失效时保留曲目快照以便手动重新匹配。",
	},
	domain.NavSmartPlaylists: {
		eyebrow: "SMART PLAYLISTS",
		title:   "智能歌单",
		summary: "用克制的条件组合整理常听与遗忘的歌。",
		detail:  "Phase 3 将提供嵌套 且 / 或 / 非 可视化条件构造器与实时命中数预览，底层统一编译为参数化 SQL。",
	},
	domain.NavTags: {
		eyebrow: "TAGS",
		title:   "标签",
		summary: "尚未建立个人标签。",
		detail:  "支持命名空间分组（如 mood/night、lang/jp、scene/focus）、批量打标以及交集 / 并集 / 排除筛选。",
	},
	domain.NavStats: {
		eyebrow: "STATISTICS",
		title:   "听歌统计",
		summary: "暂无听歌记录。",
		detail:  "全部有效播放（含未入库的在线试听）都会记入本地流水，按 7 天、30 天、今年与全部汇总时长、常听排行与时段分布。",
	},
	domain.NavPlugins: {
		eyebrow: "PLUGINS",
		title:   "插件",
		summary: "插件运行时将在下一阶段启用。",
		detail:  "支持目录加载与本地文件夹 / ZIP 导入（先校验 manifest 并预览权限）、纯 Go goja 沙盒隔离、凭据密钥环保存与可选扫码登录。",
	},
	domain.NavSettings: {
		eyebrow: "PREFERENCES",
		title:   "外观与设置",
		summary: "调整纸感明暗基调、窗口关闭行为并查看本地存储位置。",
	},
}

func sectionOrder(section domain.NavSection) int {
	idx := 0
	for _, g := range navGroups {
		for _, it := range g.items {
			if it.section == section {
				return idx
			}
			idx++
		}
	}
	return 0
}

// Shell renders the primary MusicForEV native UI view from immutable domain snapshots.
// It stores only persistent ui.Handle identities and navigation direction—never *ui.Context or ui.Element values.
type Shell struct {
	snapshot           func() domain.Snapshot
	dispatch           func(domain.Action)
	media              WallpaperMediaProvider
	openOverlayHandle  mygoui.Handle
	closeOverlayHandle mygoui.Handle
	hasSection         bool
	lastSection        domain.NavSection
	navDir             float32
	hasPolarity        bool
	lastDark           bool
	editSlot           domain.WallpaperSlot
	slidersInit        bool
	scrimVal           float64
	blurVal            float64
	lastSnapScrim      float64
	lastSnapBlur       float64
}

// NewShell wires snapshot lookup, action dispatch, and optional wallpaper media lookup for the main window shell.
func NewShell(snapshot func() domain.Snapshot, dispatch func(domain.Action), media WallpaperMediaProvider) *Shell {
	return &Shell{
		snapshot: snapshot,
		dispatch: dispatch,
		media:    media,
		navDir:   1,
	}
}

func (s *Shell) updateNavDirection(current domain.NavSection) float32 {
	if !s.hasSection {
		s.hasSection = true
		s.lastSection = current
		s.navDir = 1
		return s.navDir
	}
	if current != s.lastSection {
		if sectionOrder(current) >= sectionOrder(s.lastSection) {
			s.navDir = 1
		} else {
			s.navDir = -1
		}
		s.lastSection = current
	}
	return s.navDir
}

// View builds one pure immediate-mode frame of the MusicForEV window.
func (s *Shell) View(c *mygoui.Context) {
	snap := s.snapshot()
	tok := theme.Resolve(snap.Settings.ThemeID, snap.Settings.ThemeMode, snap.SystemDark)
	applyUITheme(c, tok)

	reduced := snap.Settings.ReducedMotion || c.Preferences().ReduceMotion
	mp := newMotionProfile(reduced)
	dir := s.updateNavDirection(snap.Section)
	s.syncWallpaperSliders(snap.Settings.Wallpaper)

	activeWPID, wpMedia := s.resolveActiveWallpaper(tok, snap)
	hasWallpaper := wpMedia.Ready()
	pal := resolvePalette(tok, hasWallpaper, c.Vibrancy())

	if c.Vibrancy() && !hasWallpaper {
		c.Root().Background(mygoui.Transparent)
	} else {
		c.Root().Background(toColor(tok.Colors.WindowBg))
	}

	c.OnWindowShortcut(mygoui.Ctrl, mygoui.KeyComma, func() {
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSettings})
	})
	if snap.NowPlayingOpen {
		c.OnWindowShortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: false})
		})
	}

	rootBg := toColor(tok.Colors.WindowBg)
	if c.Vibrancy() && !hasWallpaper {
		rootBg = mygoui.Transparent
	}

	mygoui.Box(c.Key("shell-root")).Fill().Clip().Background(rootBg).Transition(mp.surfaceColors).Children(func() {
		s.renderWallpaperBackdrop(c, tok, mp, snap.Settings.Wallpaper, activeWPID, wpMedia)

		// Keep workspace static while the overlay slides so full-window wallpaper layers are never rescaled per frame.
		mygoui.Column(c.Key("workspace-frame")).Fill().ZIndex(1).AlignItems(mygoui.Stretch).Children(func() {
			mygoui.Row(c.Key("workspace-body")).Grow(1).AlignItems(mygoui.Stretch).Children(func() {
				s.renderSidebar(c, tok, pal, mp, snap)
				if !pal.hasWallpaper {
					mygoui.Box(c.Key("sidebar-divider")).
						Width(1).
						FillHeight().
						Background(toColor(pal.sidebarDivider)).
						Transition(mp.surfaceColors)
				}
				s.renderMainPane(c, tok, pal, mp, dir, snap)
			})
			s.renderPlayerBar(c, tok, pal, mp, snap)
		})

		if snap.NowPlayingOpen {
			s.renderNowPlayingOverlay(c, tok, pal, mp, snap)
		}
	})
}

func (s *Shell) renderSidebar(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	bar := c.TitleBar()
	topPad := max(bar.Bottom, 18) + tok.Metrics.SpaceSM

	side := mygoui.Column(c.Key("sidebar")).
		Width(tok.Metrics.SidebarWidth).
		FillHeight().
		Background(toColor(pal.sidebarBg)).
		Transition(mp.surfaceColors).
		Padding(topPad, tok.Metrics.SpaceSM, tok.Metrics.SpaceMD, tok.Metrics.SpaceSM)
	side.Children(func() {
		mygoui.Column(c.Key("brand-header")).
			Padding(0, tok.Metrics.SpaceSM, tok.Metrics.SpaceMD, tok.Metrics.SpaceSM).
			Gap(3).
			DragWindow().
			Children(func() {
				brand := mygoui.Text(c, domain.AppName).FontSize(tok.Metrics.FontBrand).FontWeight(600)
				brand.TextColor(brand.AnimateColor("fg", toColor(pal.textPrimary), mp.surfaceColor))
				sub := mygoui.Text(c, "quiet listening").FontSize(tok.Metrics.FontXS)
				sub.TextColor(sub.AnimateColor("fg", toColor(pal.textMuted), mp.surfaceColor))
			})

		mygoui.Scroll(c.Key("sidebar-scroll")).Grow(1).FillWidth().Children(func() {
			mygoui.Column(c.Key("nav-groups")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
				for _, group := range navGroups {
					mygoui.Column(c.Key("nav-group-"+group.id)).FillWidth().Gap(4).Children(func() {
						mygoui.Text(c, group.title).
							FontSize(tok.Metrics.FontXS).
							FontWeight(600).
							TextColor(toColor(pal.textMuted)).
							Padding(0, tok.Metrics.SpaceSM, 4, tok.Metrics.SpaceSM)
						for _, item := range group.items {
							s.renderNavItem(c, tok, pal, mp, item, snap.Section == item.section)
						}
					})
				}
			})
		})

		modeLabel := "标准模式"
		if snap.Storage.Portable {
			modeLabel = "便携模式"
		}
		mygoui.Row(c.Key("sidebar-footer")).
			FillWidth().
			Padding(tok.Metrics.SpaceSM, tok.Metrics.SpaceSM, 0, tok.Metrics.SpaceSM).
			AlignItems(mygoui.Center).
			Children(func() {
				mygoui.Text(c, tok.Name).
					FontSize(tok.Metrics.FontXS).
					TextColor(toColor(pal.textMuted))
				mygoui.Spacer(c)
				mygoui.Text(c, modeLabel).
					FontSize(tok.Metrics.FontXS).
					TextColor(toColor(pal.textMuted))
			})
	})
}

func (s *Shell) renderNavItem(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, item navItemSpec, active bool) {
	section := item.section
	keySuffix := string(section)
	row := mygoui.Row(c.Key("nav-" + keySuffix)).
		FillWidth().
		Height(36).
		Padding(0, tok.Metrics.SpaceSM, 0, 10).
		Gap(10).
		AlignItems(mygoui.Center).
		Radius(tok.Metrics.RadiusSM).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(item.label).
		Focusable()

	hoverBg := mygoui.Transparent
	textColor := pal.textSecondary
	fontWeight := 400
	if active {
		textColor = pal.accent
		if tok.IsDark() && pal.hasWallpaper {
			textColor = pal.textPrimary
		}
		fontWeight = 600
	} else if row.Hovered() {
		hoverBg = toColor(tok.Colors.SurfaceHover)
		textColor = pal.textPrimary
	}
	row.Background(hoverBg).Transition(mp.hoverColors)

	row.OnClick(func() {
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: section})
	})

	row.Children(func() {
		if active {
			mygoui.Box(c.Key("nav-bg-" + keySuffix)).
				Absolute().
				Top(0).
				Right(0).
				Bottom(0).
				Left(0).
				ZIndex(-1).
				IgnoreInput(true).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(pal.accentSoft)).
				Transition(mp.navBgTransition())
		}
		mygoui.Box(c.Key("nav-bar-slot-" + keySuffix)).Width(2.5).Height(15).Children(func() {
			if active {
				mygoui.Box(c.Key("nav-bar-" + keySuffix)).
					Fill().
					Radius(tok.Metrics.RadiusPill).
					Background(toColor(pal.accent)).
					Transition(mp.navBarTransition())
			}
		})
		label := mygoui.Text(c.Key("nav-label-"+keySuffix), item.label).
			FontSize(tok.Metrics.FontBody).
			FontWeight(fontWeight)
		label.TextColor(label.AnimateColor("fg", toColor(textColor), mp.hoverColor))
	})
}

func (s *Shell) renderMainPane(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, dir float32, snap domain.Snapshot) {
	bar := c.TitleBar()
	barHeight := max(bar.Height, tok.Metrics.TitleBarMinHeight)
	rightInset := bar.Right + tok.Metrics.SpaceMD
	eyebrowTr, eyebrowExit := mp.eyebrowTransition(dir)
	pageTr, pageExit := mp.pageTransition(dir)

	mygoui.Column(c.Key("main-pane")).
		Grow(1).
		FillHeight().
		Background(toColor(pal.paneBg)).
		Transition(mp.surfaceColors).
		AlignItems(mygoui.Stretch).
		Children(func() {
			// Seamless drag region aligned beside the native hidden-titlebar window controls.
			mygoui.Row(c.Key("titlebar-drag")).
				FillWidth().
				Height(barHeight).
				Padding(0, rightInset, 0, tok.Metrics.SpaceXL).
				AlignItems(mygoui.Center).
				DragWindow().
				Children(func() {
					mygoui.Box(c.Key("eyebrow-stage")).
						Grow(1).
						Height(20).
						Clip().
						ChildExit(eyebrowExit).
						Children(func() {
							meta := sectionMeta[snap.Section]
							mygoui.Row(c.Key("eyebrow-" + string(snap.Section))).
								Absolute().
								Fill().
								AlignItems(mygoui.Center).
								Transition(eyebrowTr).
								Children(func() {
									eyebrow := mygoui.Text(c, meta.eyebrow).
										FontSize(tok.Metrics.FontXS).
										FontWeight(600).
										TextColor(toColor(pal.textSecondary))
									applyBackdropTextShadow(eyebrow, pal, 6)
								})
						})
				})

			if snap.StatusNotice != "" {
				s.renderNoticeBanner(c, tok, pal, mp, snap.StatusNotice)
			}

			mygoui.Box(c.Key("main-stage")).
				Grow(1).
				FillWidth().
				Clip().
				ChildExit(pageExit).
				Children(func() {
					mygoui.Scroll(c.Key("page-" + string(snap.Section))).
						Absolute().
						Fill().
						Transition(pageTr).
						Children(func() {
							mygoui.Column(c.Key("main-content-wrap")).
								FillWidth().
								Padding(tok.Metrics.SpaceMD, tok.Metrics.SpaceXL, tok.Metrics.SpaceXL, tok.Metrics.SpaceXL).
								Children(func() {
									mygoui.Column(c.Key("main-content-"+string(snap.Section))).
										FillWidth().
										MaxWidth(tok.Metrics.ContentMaxWidth).
										Gap(tok.Metrics.SpaceLG).
										Children(func() {
											s.renderPageHeader(c, tok, pal, mp, sectionMeta[snap.Section])
											if snap.Section == domain.NavSettings {
												s.renderSettingsPage(c, tok, pal, mp, snap)
											} else {
												s.renderEmptyStateCard(c, tok, pal, mp, sectionMeta[snap.Section])
											}
										})
								})
						})
				})
		})
}

func (s *Shell) renderNoticeBanner(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, notice string) {
	mygoui.Row(c.Key("notice-banner")).
		Margin(0, tok.Metrics.SpaceXL, tok.Metrics.SpaceSM, tok.Metrics.SpaceXL).
		Padding(10, 14, 10, 16).
		Gap(tok.Metrics.SpaceSM).
		AlignItems(mygoui.Center).
		Background(toColor(tok.Colors.NoticeBg)).
		Border(1, toColor(tok.Colors.NoticeBorder)).
		Radius(tok.Metrics.RadiusSM).
		Transition(mp.notice).
		Children(func() {
			mygoui.Text(c, notice).
				Grow(1).
				FontSize(tok.Metrics.FontSM).
				TextColor(toColor(pal.textPrimary))
			s.renderGhostButton(c, tok, pal, mp, "dismiss-notice", "知道了", "关闭提示", func() {
				s.dispatch(domain.Action{Kind: domain.ActionDismissNotice})
			})
		})
}

func (s *Shell) renderPageHeader(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, meta pageMeta) {
	mygoui.Column(c.Key("page-header")).FillWidth().Gap(8).Children(func() {
		title := mygoui.Text(c, meta.title).FontSize(tok.Metrics.FontTitle).FontWeight(600)
		title.TextColor(title.AnimateColor("fg", toColor(pal.textPrimary), mp.surfaceColor))
		applyBackdropTextShadow(title, pal, 10)
		summary := mygoui.Text(c, meta.summary).FontSize(tok.Metrics.FontBody).LineHeight(1.6)
		summary.TextColor(summary.AnimateColor("fg", toColor(pal.textSecondary), mp.surfaceColor))
		applyBackdropTextShadow(summary, pal, 8)
	})
}

func (s *Shell) renderEmptyStateCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, meta pageMeta) {
	card := mygoui.Column(c.Key("empty-card")).
		FillWidth().
		Padding(tok.Metrics.SpaceLG, tok.Metrics.SpaceLG, tok.Metrics.SpaceLG, tok.Metrics.SpaceLG).
		Gap(tok.Metrics.SpaceSM).
		Background(toColor(pal.cardBg)).
		Border(1, toColor(pal.border)).
		Radius(tok.Metrics.RadiusLG).
		Transition(mp.surfaceColors)
	if pal.hasWallpaper {
		card.Shadow(0, 4, 20, 0, toColor(pal.cardShadow))
	}
	card.Children(func() {
		mygoui.Text(c, meta.eyebrow).
			FontSize(tok.Metrics.FontXS).
			FontWeight(600).
			TextColor(toColor(pal.accent))
		mygoui.Text(c, meta.detail).
			FontSize(tok.Metrics.FontBody).
			TextColor(toColor(pal.textSecondary)).
			LineHeight(1.75)
	})
}

func (s *Shell) renderSettingsPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	mygoui.Column(c.Key("settings-sections")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		s.renderSettingsCard(c, tok, pal, mp, "settings-appearance", "外观与氛围", func() {
			s.renderSettingRow(c, tok, pal, "row-theme-mode", "主题基调", "默认采用和纸暖白浅色，可随时切换墨韵深色或跟随系统。", func() {
				mygoui.Row(c.Key("theme-mode-group")).Gap(6).Children(func() {
					s.renderChoiceChip(c, tok, pal, mp, "theme-mode", "mode-light", "和纸浅色", snap.Settings.ThemeMode == domain.ThemeModeLight, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeLight})
					})
					s.renderChoiceChip(c, tok, pal, mp, "theme-mode", "mode-dark", "墨韵深色", snap.Settings.ThemeMode == domain.ThemeModeDark, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeDark})
					})
					s.renderChoiceChip(c, tok, pal, mp, "theme-mode", "mode-system", "跟随系统", snap.Settings.ThemeMode == domain.ThemeModeSystem, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeSystem})
					})
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			s.renderSettingRow(c, tok, pal, "row-fluid-main", "主窗口微弱流体背景", "默认仅在展开正在播放浮层时渲染雾感流体着色器以保持纸感纯净与低功耗。", func() {
				fluidLabel := "仅播放页"
				if snap.Settings.FluidInMainWindow {
					fluidLabel = "已延展"
				}
				next := !snap.Settings.FluidInMainWindow
				s.renderChoiceChip(c, tok, pal, mp, "", "toggle-fluid-main", fluidLabel, snap.Settings.FluidInMainWindow, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetFluidInMain, BoolValue: next})
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			s.renderSettingRow(c, tok, pal, "row-reduced-motion", "减弱动态效果", "关闭页面滑移、缩放与共享元素过渡，仅保留极轻淡入淡出（同时跟随系统设置）。", func() {
				motionLabel := "标准动效"
				if snap.Settings.ReducedMotion {
					motionLabel = "已减弱"
				}
				next := !snap.Settings.ReducedMotion
				s.renderChoiceChip(c, tok, pal, mp, "", "toggle-reduced-motion", motionLabel, snap.Settings.ReducedMotion, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetReducedMotion, BoolValue: next})
				})
			})
		})

		s.renderWallpaperSettingsCard(c, tok, pal, mp, snap)

		s.renderSettingsCard(c, tok, pal, mp, "settings-window", "窗口与托盘", func() {
			s.renderSettingRow(c, tok, pal, "row-close-action", "关闭主窗口时", "选择隐藏到系统托盘继续播放，或直接结束程序。", func() {
				mygoui.Row(c.Key("close-action-group")).Gap(6).Children(func() {
					s.renderChoiceChip(c, tok, pal, mp, "close-action", "close-tray", "最小化到托盘", snap.Settings.CloseAction == domain.CloseActionTray, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetCloseAction, CloseAction: domain.CloseActionTray})
					})
					s.renderChoiceChip(c, tok, pal, mp, "close-action", "close-quit", "直接退出", snap.Settings.CloseAction == domain.CloseActionQuit, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetCloseAction, CloseAction: domain.CloseActionQuit})
					})
				})
			})
		})

		s.renderSettingsCard(c, tok, pal, mp, "settings-storage", "存储路径", func() {
			modeText := "标准系统目录（可在程序同级放置 portable.flag 切换便携模式）"
			if snap.Storage.Portable {
				modeText = "便携模式（portable.flag 已生效）"
			}
			s.renderPathRow(c, tok, pal, "path-mode", "运行模式", modeText)
			s.renderPathRow(c, tok, pal, "path-data", "数据目录", snap.Storage.DataDir)
			s.renderPathRow(c, tok, pal, "path-db", "数据库", snap.Storage.DBPath)
			s.renderPathRow(c, tok, pal, "path-plugins", "插件目录", snap.Storage.PluginsDir)
			s.renderPathRow(c, tok, pal, "path-themes", "主题目录", snap.Storage.ThemesDir)
			s.renderPathRow(c, tok, pal, "path-wallpapers", "壁纸目录", snap.Storage.WallpapersDir)
			s.renderPathRow(c, tok, pal, "path-cache", "音频缓存", snap.Storage.CacheDir)
		})
	})
}

func (s *Shell) renderSettingsCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key, title string, body func()) {
	card := mygoui.Column(c.Key(key)).
		FillWidth().
		Padding(22, 24, 22, 24).
		Gap(16).
		Background(toColor(pal.cardBg)).
		Border(1, toColor(pal.border)).
		Radius(tok.Metrics.RadiusLG).
		Transition(mp.surfaceColors)
	if pal.hasWallpaper {
		card.Shadow(0, 4, 20, 0, toColor(pal.cardShadow))
	}
	card.Children(func() {
		mygoui.Text(c, title).
			FontSize(tok.Metrics.FontSM).
			FontWeight(600).
			TextColor(toColor(pal.textPrimary))
		body()
	})
}

func (s *Shell) renderSettingRow(c *mygoui.Context, tok theme.Tokens, pal uiPalette, key, title, desc string, control func()) {
	mygoui.Row(c.Key(key)).FillWidth().Gap(tok.Metrics.SpaceMD).AlignItems(mygoui.Center).Children(func() {
		mygoui.Column(c).Grow(1).Gap(4).Children(func() {
			mygoui.Text(c, title).
				FontSize(tok.Metrics.FontBody).
				FontWeight(500).
				TextColor(toColor(pal.textPrimary))
			mygoui.Text(c, desc).
				FontSize(tok.Metrics.FontSM).
				TextColor(toColor(pal.textMuted)).
				LineHeight(1.55)
		})
		control()
	})
}

func (s *Shell) renderPathRow(c *mygoui.Context, tok theme.Tokens, pal uiPalette, key, label, value string) {
	if value == "" {
		value = "—"
	}
	mygoui.Row(c.Key(key)).FillWidth().Gap(tok.Metrics.SpaceMD).AlignItems(mygoui.Start).Children(func() {
		mygoui.Text(c, label).
			Width(86).
			FontSize(tok.Metrics.FontSM).
			TextColor(toColor(pal.textMuted))
		mygoui.Text(c, value).
			Grow(1).
			FontSize(tok.Metrics.FontSM).
			TextColor(toColor(pal.textSecondary))
	})
}

func (s *Shell) renderChoiceChip(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, group, key, label string, selected bool, onClick func()) {
	chip := mygoui.Box(c.Key(key)).
		Padding(6, 13, 6, 13).
		Radius(tok.Metrics.RadiusSM).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	textColor := pal.textSecondary
	baseBg := pal.controlBg
	baseBorder := pal.controlBorder
	fontWeight := 400
	if selected {
		textColor = pal.accent
		if tok.IsDark() {
			textColor = pal.textPrimary
		}
		fontWeight = 500
		if group == "" {
			baseBg = pal.accentSoft
			baseBorder = pal.accentBorder
		} else {
			baseBg = theme.Color{}
			baseBorder = theme.Color{}
		}
	} else if chip.Hovered() {
		baseBg = pal.controlHoverBg
		textColor = pal.textPrimary
	}
	chip.Background(toColor(baseBg)).Border(1, toColor(baseBorder)).Transition(mp.hoverColors)
	chip.OnClick(onClick)
	chip.Children(func() {
		if selected && group != "" {
			mygoui.Box(c.Key("chip-active-" + key)).
				Absolute().
				Top(0).
				Right(0).
				Bottom(0).
				Left(0).
				ZIndex(-1).
				IgnoreInput(true).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(pal.accentSoft)).
				Border(1, toColor(pal.accentBorder)).
				Transition(mp.choiceIndicatorTransition(group))
		}
		txt := mygoui.Text(c.Key("chip-label-"+key), label).FontSize(tok.Metrics.FontSM).FontWeight(fontWeight).NoWrap()
		txt.TextColor(txt.AnimateColor("fg", toColor(textColor), mp.hoverColor))
	})
}

func (s *Shell) renderGhostButton(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key, text, label string, onClick func()) mygoui.Element {
	btn := mygoui.Box(c.Key(key)).
		Padding(6, 12, 6, 12).
		Radius(tok.Metrics.RadiusSM).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	bg := mygoui.Transparent
	textColor := pal.textSecondary
	if btn.Hovered() {
		bg = toColor(pal.controlHoverBg)
		textColor = pal.textPrimary
	}
	btn.Background(bg).Transition(mp.hoverColors)
	btn.OnClick(onClick)
	btn.Children(func() {
		txt := mygoui.Text(c.Key("btn-label-"+key), text).FontSize(tok.Metrics.FontSM).NoWrap()
		txt.TextColor(txt.AnimateColor("fg", toColor(textColor), mp.hoverColor))
	})
	return btn
}

func (s *Shell) renderPlayerBar(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, _ domain.Snapshot) {
	bar := mygoui.Column(c.Key("player-bar")).
		FillWidth().
		Height(tok.Metrics.PlayerBarHeight).
		Background(toColor(pal.playerBarBg)).
		Transition(mp.surfaceColors).
		AlignItems(mygoui.Stretch)
	bar.Children(func() {
		// Minimal hairline progress track (buffered and played segments will animate starting in Phase 1).
		mygoui.Box(c.Key("progress-rail")).
			FillWidth().
			Height(2).
			Background(toColor(pal.trackRail)).
			Transition(mp.surfaceColors)

		mygoui.Row(c.Key("player-bar-inner")).
			Grow(1).
			FillWidth().
			Padding(0, 24, 0, 20).
			Gap(tok.Metrics.SpaceMD).
			AlignItems(mygoui.Center).
			Children(func() {
				trackTrigger := mygoui.Row(c.Key("open-now-playing")).
					Bind(&s.openOverlayHandle).
					Width(264).
					Gap(12).
					AlignItems(mygoui.Center).
					Padding(6, 8, 6, 6).
					Radius(tok.Metrics.RadiusSM).
					Cursor(mygoui.CursorPointer).
					Role(mygoui.RoleButton).
					Label("展开正在播放").
					Focusable()
				hovered := trackTrigger.Hovered()
				triggerBg := mygoui.Transparent
				if hovered {
					triggerBg = toColor(tok.Colors.SurfaceHover)
				}
				trackTrigger.Background(triggerBg).Transition(mp.hoverColors)
				trackTrigger.OnClick(func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: true})
				})
				trackTrigger.Children(func() {
					cover := mygoui.Box(c.Key("cover-placeholder")).
						Width(44).
						Height(44).
						Radius(tok.Metrics.RadiusSM).
						Background(toColor(pal.artworkBg)).
						Border(1, toColor(pal.controlBorder)).
						Transition(mp.surfaceColors)
					if !mp.reduced {
						coverPose := mygoui.Pose{}
						if hovered {
							coverPose = mygoui.Pose{Y: -1, Scale: 1.04}
						}
						cover.AnimatePose(coverPose, mp.hoverPose)
					}
					mygoui.Column(c).Gap(2).Children(func() {
						mygoui.Text(c, "尚未播放").
							FontSize(tok.Metrics.FontBody).
							FontWeight(500).
							TextColor(toColor(pal.textPrimary))
						mygoui.Text(c, "点击展开播放浮层").
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textMuted))
					})
				})

				mygoui.Spacer(c)

				mygoui.Row(c.Key("transport-placeholder")).Gap(20).AlignItems(mygoui.Center).Children(func() {
					mygoui.Text(c, "‹‹").FontSize(15).TextColor(toColor(pal.textSecondary))
					playCircle := mygoui.Box(c.Key("play-circle")).
						Width(38).
						Height(38).
						Radius(tok.Metrics.RadiusPill).
						Border(1, toColor(pal.borderStrong)).
						Background(toColor(pal.controlBg)).
						Transition(mp.surfaceColors).
						Center()
					if !mp.reduced {
						playPose := mygoui.Pose{}
						if playCircle.Hovered() {
							playPose = mygoui.Pose{Scale: 1.05}
						}
						playCircle.AnimatePose(playPose, mp.hoverPose)
					}
					playCircle.Children(func() {
						mygoui.Text(c, "▷").FontSize(13).TextColor(toColor(pal.textPrimary))
					})
					mygoui.Text(c, "››").FontSize(15).TextColor(toColor(pal.textSecondary))
				})

				mygoui.Spacer(c)

				mygoui.Row(c.Key("player-bar-actions")).Width(264).Justify(mygoui.End).AlignItems(mygoui.Center).Gap(10).Children(func() {
					mygoui.Text(c, "00:00 / 00:00").
						FontSize(tok.Metrics.FontXS).
						TextColor(toColor(pal.textSecondary))
					s.renderGhostButton(c, tok, pal, mp, "btn-expand-np", "播放页", "打开播放页", func() {
						s.dispatch(domain.Action{Kind: domain.ActionToggleNowPlaying})
					})
				})
			})
	})
}

func (s *Shell) renderNowPlayingOverlay(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	bar := c.TitleBar()
	topHeight := max(bar.Height, tok.Metrics.TitleBarMinHeight) + 12
	discColor := toColor(tok.Colors.VinylDisc)
	grooveColor := toColor(tok.Colors.VinylGroove)
	labelColor := toColor(tok.Colors.ArtworkPlaceholder)
	spindleColor := toColor(tok.Colors.OverlayBg)
	borderColor := toColor(pal.borderStrong)
	overlayBg := tok.Colors.OverlayBg
	syncedOverlay := pal.hasWallpaper && snap.Settings.Wallpaper.ApplyToNowPlaying
	if syncedOverlay {
		overlayAlpha := min(max(float32(snap.Settings.Wallpaper.ScrimOpacity)+0.38, 0.62), 0.90)
		overlayBg = tok.Colors.OverlayBg.WithAlpha(overlayAlpha)
	}
	dismiss := func() {
		s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: false})
	}

	mygoui.Column(c.Key("now-playing-overlay")).
		Absolute().
		Top(0).
		Right(0).
		Bottom(0).
		Left(0).
		ZIndex(20).
		Background(toColor(overlayBg)).
		Transition(mp.overlay).
		AlignItems(mygoui.Stretch).
		Children(func() {
			// Equal horizontal insets keep the grabber pill dead-center above the vinyl disc; right column remains empty for window buttons.
			mygoui.Row(c.Key("np-header")).
				FillWidth().
				Height(topHeight+28).
				Padding(max(bar.Bottom-2, 20), 28, 8, 28).
				AlignItems(mygoui.Center).
				DragWindow().
				Children(func() {
					mygoui.Row(c.Key("np-header-left")).Grow(1).AlignItems(mygoui.Center).Children(func() {
						closeBtn := mygoui.Row(c.Key("close-now-playing")).
							Bind(&s.closeOverlayHandle).
							Padding(8, 18, 8, 14).
							Gap(7).
							AlignItems(mygoui.Center).
							Radius(tok.Metrics.RadiusPill).
							Border(1, toColor(pal.borderStrong)).
							Cursor(mygoui.CursorPointer).
							Role(mygoui.RoleButton).
							Label("收起正在播放").
							Focusable()
						btnBg := pal.controlBg
						if closeBtn.Hovered() {
							btnBg = pal.controlHoverBg
						}
						closeBtn.Background(toColor(btnBg)).Transition(mp.hoverColors)
						closeBtn.OnClick(dismiss)
						closeBtn.Children(func() {
							mygoui.Text(c, "⌄").FontSize(15).FontWeight(600).TextColor(toColor(pal.textPrimary))
							mygoui.Text(c, "收起").FontSize(tok.Metrics.FontSM).FontWeight(500).TextColor(toColor(pal.textPrimary)).NoWrap()
						})
					})

					grabber := mygoui.Column(c.Key("np-grabber")).
						Padding(8, 24, 6, 24).
						Gap(8).
						Center().
						Cursor(mygoui.CursorPointer).
						Role(mygoui.RoleButton).
						Label("下拉收起正在播放").
						Focusable()
					barColor := pal.borderStrong
					if grabber.Hovered() {
						barColor = pal.accent
					}
					grabber.OnClick(dismiss)
					grabber.Children(func() {
						mygoui.Box(c.Key("np-grabber-pill")).
							Width(52).
							Height(4.5).
							Radius(tok.Metrics.RadiusPill).
							Background(toColor(barColor)).
							Transition(mp.hoverColors)
						mygoui.Text(c, "NOW PLAYING · "+snap.Settings.NowPlayingSkin).
							FontSize(tok.Metrics.FontXS).
							FontWeight(600).
							TextColor(toColor(pal.textSecondary))
					})

					mygoui.Box(c.Key("np-header-right")).Grow(1)
				})

			mygoui.Column(c.Key("np-body")).
				Grow(1).
				FillWidth().
				Center().
				Gap(tok.Metrics.SpaceLG).
				Padding(0, tok.Metrics.SpaceXL, tok.Metrics.SpaceXL+20, tok.Metrics.SpaceXL).
				Children(func() {
					// Static vinyl preview disc; rides directly with the overlay transition with zero extra redraws.
					mygoui.Box(c.Key("np-vinyl-preview")).
						Width(232).
						Height(232).
						Draw(func(p *mygoui.Painter, r mygoui.Rect) {
							size := min(r.W, r.H)
							ox := r.X + (r.W-size)/2
							oy := r.Y + (r.H-size)/2
							discRect := mygoui.Rect{X: ox, Y: oy, W: size, H: size}
							p.Fill(discRect, discColor, size/2)
							p.Stroke(discRect, borderColor, size/2, 1)
							for _, inset := range [4]float32{18, 34, 50, 66} {
								gs := size - inset*2
								p.Stroke(mygoui.Rect{X: ox + inset, Y: oy + inset, W: gs, H: gs}, grooveColor, gs/2, 1)
							}
							ls := size * 0.34
							lo := (size - ls) / 2
							p.Fill(mygoui.Rect{X: ox + lo, Y: oy + lo, W: ls, H: ls}, labelColor, ls/2)
							ss := float32(10)
							so := (size - ss) / 2
							p.Fill(mygoui.Rect{X: ox + so, Y: oy + so, W: ss, H: ss}, spindleColor, ss/2)
						})

					mygoui.Column(c.Key("np-caption")).Center().Gap(8).Children(func() {
						mygoui.Text(c, "暂未播放曲目").
							FontSize(22).
							FontWeight(500).
							TextColor(toColor(pal.textPrimary))
						mygoui.Text(c, "Phase 4 将在此呈现雾感流体背景与可切换的黑胶 / 沉浸歌词 / 极简皮肤").
							FontSize(tok.Metrics.FontSM).
							TextColor(toColor(pal.textSecondary))
					})
				})
		})
}
