package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

type navItemSpec struct {
	section domain.NavSection
	label   string
	icon    *mygoui.SVG
}

var primaryNavItems = []navItemSpec{
	{section: domain.NavHome, label: "首页", icon: iconHome},
	{section: domain.NavDiscover, label: "发现", icon: iconCompass},
	{section: domain.NavLibrary, label: "歌曲", icon: iconMusic},
	{section: domain.NavAlbums, label: "专辑", icon: iconDisc},
	{section: domain.NavArtists, label: "歌手", icon: iconUser},
	{section: domain.NavFavorites, label: "我喜欢的音乐", icon: iconHeart},
	{section: domain.NavTags, label: "标签", icon: iconTag},
	{section: domain.NavStats, label: "听歌统计", icon: iconStats},
}

var footerNavItems = []navItemSpec{
	{section: domain.NavPlugins, label: "插件", icon: iconPuzzle},
	{section: domain.NavSettings, label: "设置", icon: iconSettings},
}

type pageMeta struct {
	displayHeader string
	eyebrow       string
	title         string
	summary       string
	detail        string
}

var sectionMeta = map[domain.NavSection]pageMeta{
	domain.NavHome: {
		displayHeader: "Home",
		eyebrow:       "HOME",
		title:         "首页",
		summary:       "安静聆听，整理每一首留在心里的歌。",
	},
	domain.NavDiscover: {
		displayHeader: "Discover",
		eyebrow:       "DISCOVER",
		title:         "发现",
		summary:       "浏览已启用的在线音源提供的推荐与榜单。",
		detail:        "启用支持“发现”的音源插件后即可在这里浏览和试听；试听不会自动加入曲库。",
	},
	domain.NavSearch: {
		displayHeader: "Search",
		eyebrow:       "SEARCH",
		title:         "搜索",
		summary:       "同时搜索本地曲库与已启用的在线音源，试听不会自动加入曲库。",
		detail:        "收藏、点红心或打标后，曲目会自动加入个人曲库。",
	},
	domain.NavLibrary: {
		displayHeader: "Library",
		eyebrow:       "LIBRARY",
		title:         "歌曲",
		summary:       "这里还很安静。",
		detail:        "收藏、点红心、打标签、评分或加入歌单的曲目都会保存在这里，不会因插件刷新或卸载而丢失。",
	},
	domain.NavAlbums: {
		displayHeader: "Albums",
		eyebrow:       "ALBUMS",
		title:         "专辑",
		summary:       "按专辑封面浏览已收录曲目。",
	},
	domain.NavArtists: {
		displayHeader: "Artists",
		eyebrow:       "ARTISTS",
		title:         "歌手",
		summary:       "按歌手整理已收录曲目。",
	},
	domain.NavFavorites: {
		displayHeader: "Favorites",
		eyebrow:       "FAVORITES",
		title:         "我喜欢的音乐",
		summary:       "点亮红心收藏的曲目。",
	},
	domain.NavPlaylists: {
		displayHeader: "Playlists",
		eyebrow:       "PLAYLISTS",
		title:         "歌单",
		summary:       "跨音源与本地曲目自由混排，失效曲目会保留，方便手动换源。",
		detail:        "在左侧点击“我的歌单”旁的 + 或在此输入名称即可新建，随后在“歌曲”页展开任意曲目的“详情”快速加入。",
	},
	domain.NavSmartPlaylists: {
		displayHeader: "Smart Playlists",
		eyebrow:       "SMART PLAYLISTS",
		title:         "智能歌单",
		summary:       "用嵌套的 且 / 或 / 非 条件整理常听与遗忘的歌，实时预览命中数量。",
		detail:        "条件可以自由组合，修改时会实时显示命中的曲目。",
	},
	domain.NavTags: {
		displayHeader: "Tags",
		eyebrow:       "TAGS",
		title:         "标签",
		summary:       "支持命名空间分组、且 / 或 / 非 多维组合筛选与批量打标。",
		detail:        "使用斜杠建立分层标签（如 mood/night、lang/jp、scene/focus），点击标签芯片循环切换筛选模式。",
	},
	domain.NavStats: {
		displayHeader: "Statistics",
		eyebrow:       "STATISTICS",
		title:         "听歌统计",
		summary:       "按近 7 天、30 天、今年与全部汇总累计时长、时段分布与常听排行。",
		detail:        "所有有效播放（含未入库的在线试听）都会自动记录，切歌或退出前不会丢失。",
	},
	domain.NavPlugins: {
		displayHeader: "Plugins",
		eyebrow:       "PLUGINS",
		title:         "插件",
		summary:       "管理音源与歌词插件。",
		detail:        "支持导入插件文件夹或 ZIP 压缩包，安装前会展示插件需要的权限。",
	},
	domain.NavSettings: {
		displayHeader: "Preferences",
		eyebrow:       "PREFERENCES",
		title:         "设置",
		summary:       "管理播放、外观与音乐资料。",
	},
}

var sectionSequence = []domain.NavSection{
	domain.NavSearch,
	domain.NavHome,
	domain.NavDiscover,
	domain.NavLibrary,
	domain.NavAlbums,
	domain.NavArtists,
	domain.NavFavorites,
	domain.NavTags,
	domain.NavStats,
	domain.NavPlaylists,
	domain.NavSmartPlaylists,
	domain.NavPlugins,
	domain.NavSettings,
}

func sectionOrder(section domain.NavSection) int {
	for i, sec := range sectionSequence {
		if sec == section {
			return i
		}
	}
	return 0
}

// Shell renders the primary MusicForEV native UI view from immutable domain snapshots.
type Shell struct {
	viewState
	scrolls                    map[string]*mygoui.ScrollState
	snapshot                   func() domain.Snapshot
	dispatch                   func(domain.Action)
	media                      WallpaperMediaProvider
	libraryList                *mygoui.ListElement[domain.Track, domain.TrackKey]
	libraryScroll, queueScroll *mygoui.ScrollState
	collectionArt              collectionArtwork
	collection                 collectionView
	libraryRestored            bool
	librarySelected            int
	queueList                  *mygoui.ListElement[queueRowKey, queueRowKey]
	queueTool                  string
	queuePlaylistName          string
	sleepInput                 string
	sleepFade                  bool
	dismissedFailureID         uint64
	toastID                    uint64
	toastUntil                 time.Time
	hasSection                 bool
	lastSection                domain.NavSection
	navDir                     float32
	hasPolarity                bool
	lastDark                   bool
	editSlot                   domain.WallpaperSlot
	slidersInit                bool
	scrimVal                   float64
	blurVal                    float64
	lastSnapScrim              float64
	lastSnapBlur               float64
	volSliderInit              bool
	volVal                     float64
	lastSnapVol                float64
	playbackSlidersInit        bool
	crossfadeVal               float64
	lastSnapCrossfade          float64
	cacheGBVal                 float64
	lastSnapCacheGB            float64
	searchQuery                string
	pluginDraftID              string
	pluginDraftSig             string
	pluginDraftKeys            []string
	pluginDraftVals            []string
	pluginDraftSecs            []string
	localHostDraft             string
	marketQuery                string
	marketQueryEdited          bool
	marketURLDraft             string
	marketNameDraft            string
	communityQuery             string
	githubRepoDraft            string
	playlistNewName            string
	playlistRenameID           int64
	playlistRenameText         string
	tagNewName                 string
	editHome                   bool
	catalogCache               catalogView
	soundSliders               [7]float64
	lastSound                  domain.SoundSettings
	libraryOrganize            bool
	libraryPlaylistName        string
	libraryBatchOpen           bool
	libraryCompact             bool
	settingsTab                string
	statusBanner, updateBanner bannerMotion
	dismissedUpdateVersion     string
	inspectedDraftKey          domain.TrackKey
	inspectedNoteDraft         string
	relinkQueryKey             domain.TrackKey
	relinkQueryDraft           string
	relinkFocus                bool
	smartDraft                 smartEditorDraft
	sidebarPlaylistsCollapsed  bool
	sidebarSmartCollapsed      bool
	sidebarQuickPlaylistOpen   bool
	sidebarQuickPlaylistName   string
	selectedAlbumKey           string
	selectedArtistKey          string
	nowPlayingTab              string
	npPlaylistPickerOpen       bool
	npPickerTrackKey           domain.TrackKey
	npNewPlaylistName          string
	vinylAngleDeg              float64
	vinylVelDeg                float64
	vinylLastFrame             time.Time
	vinylTrackKey              domain.TrackKey
	tonearm                    tonearmMotion
	lyricScrollTrack           domain.TrackKey
	lyricScrollLine            int
	lyricFadeFrom              int
	lyricFadeStart             time.Time
	queueWasOpen               bool
	npWasOpen                  bool
	fluid                      fluidState
	fluidVals                  *shader.Values
	cmdQuery                   string
	cmdSelected                int
	cmdWasOpen                 bool
	cmdFocus                   bool
	cmdScrollPending           bool
	confirmActionKey           string
	confirmActionUntil         time.Time
	// hoverTrackKey is the track row under the pointer in the frame being built.
	// Hovering arms at most one delayed stream prepare per row instead of one per frame.
	hoverTrackKey domain.TrackKey
}

// NewShell wires snapshot lookup, action dispatch, and optional media lookup for the main window shell.
func NewShell(snapshot func() domain.Snapshot, dispatch func(domain.Action), media WallpaperMediaProvider) *Shell {
	_ = ensureDisplayFonts()
	shell := &Shell{
		snapshot: snapshot,

		media:           media,
		librarySelected: -1,
		navDir:          1}
	shell.dispatch = func(a domain.Action) {
		dispatch(a)
		switch a.Kind {
		case domain.ActionPrepareTrack, domain.ActionCancelTrackPrepare:
		default:
			shell.Refresh()
		}
	}
	return shell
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
		// Leaving a page must cancel any armed destructive confirmation.
		s.resetConfirm()
	}
	return s.navDir
}

// resetConfirm cancels an armed two-click destructive action.
func (s *Shell) resetConfirm() {
	s.confirmActionKey = ""
	s.confirmActionUntil = time.Time{}
}

// The row owns its hover subscription. A departing row must not cancel a newer one.
func (s *Shell) trackHover(row mygoui.Element, tr domain.Track) *mygoui.Signal[bool] {
	over := mygoui.NewSignal(false)
	leave := func() {
		if tr.Key != "" && s.hoverTrackKey == tr.Key {
			s.hoverTrackKey = ""
			s.dispatch(domain.Action{Kind: domain.ActionCancelTrackPrepare})
		}
	}
	row.OnHover(func(in bool) {
		over.Set(in)
		if !in {
			leave()
			return
		}
		if tr.Key != "" && tr.Key != s.hoverTrackKey {
			s.hoverTrackKey = tr.Key
			s.dispatch(domain.Action{Kind: domain.ActionPrepareTrack, Track: &tr})
		}
	})
	mygoui.OnCleanup(func() {
		if over.Peek() {
			leave()
		}
	})
	return over
}

func (s *Shell) themeResolver() ThemeResolver {
	if tr, ok := s.media.(ThemeResolver); ok {
		return tr
	}
	return nil
}

// ReleaseHiddenCatalog drops only derived indexes. Keyed controls keep their
// focus, drafts and scroll state; showing the window rebuilds from the latest
// immutable catalog even if its revision did not change.
func (s *Shell) ReleaseHiddenCatalog() {
	if s.hidden {
		s.catalogCache = catalogView{}
	}
}

// View mounts the MusicForEV window.
func (s *Shell) View() { s.mount(s.render) }
func (s *Shell) render() {
	c := mygoui.Current()
	snap := s.snapshot()
	// A detached ListElement retains its rows and the snapshot captured by
	// its callbacks. Keep only the separate scroll states across renders.
	s.libraryList, s.queueList = nil, nil
	// Cover pointers and detail slices must not keep a retired catalog alive
	// when a refresh arrives on another page or the library becomes empty.
	cache := s.catalog(snap)
	if (snap.Section != domain.NavAlbums || s.selectedAlbumKey == "") && (snap.Section != domain.NavArtists || s.selectedArtistKey == "") {
		cache.detailRows, cache.detailTracks = nil, nil
	}
	s.collectionArt.begin()
	s.collection.begin(snap.Discover)
	tok := resolveTokens(s.themeResolver(), snap.Settings, snap.SystemDark)
	applyUITheme(tok)

	reduced := snap.Settings.ReducedMotion || mygoui.Untrack(func() bool { return c.Preferences().ReduceMotion })
	s.bindPlayback(snap, snap.NowPlayingOpen, reduced)
	mp := newMotionProfile(reduced)
	navigating := s.hasSection && snap.Section != s.lastSection
	dir := s.updateNavDirection(snap.Section)
	s.syncWallpaperSliders(snap.Settings.Wallpaper)
	s.syncPlaybackSliders(snap)

	activeWPID, wpMedia := s.resolveActiveWallpaper(tok, snap)
	hasWallpaper := wpMedia.Ready()
	mainFluid := snap.Settings.FluidInMainWindow && !hasWallpaper

	pal := resolvePalette(tok, hasWallpaper, c.Vibrancy().Peek())
	if mainFluid {
		pal.paneBg = tok.Colors.WindowBg.WithAlpha(0.16)
		pal.sidebarBg = tok.Colors.SidebarBg.WithAlpha(0.68)
		pal.playerBarBg = tok.Colors.PlayerBarBg.WithAlpha(0.68)
	}

	if c.Vibrancy().Peek() && !hasWallpaper && !mainFluid {
		c.Root().Style(style.Background(style.Transparent))
	} else {
		c.Root().Style(style.Background(toColor(tok.Colors.WindowBg)))
	}

	mygoui.Shortcut(mygoui.Ctrl, mygoui.KeyComma, func() {
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSettings})
	})
	mygoui.Shortcut(mygoui.Ctrl, mygoui.KeyK, func() {
		s.dispatch(domain.Action{Kind: domain.ActionToggleCommandPalette})
	})
	mygoui.Shortcut(0, mygoui.KeyF11, func() {
		s.dispatch(domain.Action{Kind: domain.ActionToggleFullscreen})
	})
	if snap.CommandPaletteOpen {
		mygoui.Shortcut(0, mygoui.KeyEscape, func() {
			s.cmdQuery = ""
			s.cmdSelected = 0
			s.cmdFocus = false
			s.dispatch(domain.Action{Kind: domain.ActionSetCommandPaletteOpen, BoolValue: false})
		})
	} else if snap.NowPlayingOpen {
		mygoui.Shortcut(0, mygoui.KeyEscape, func() {
			// The playlist picker is an inner layer: Escape dismisses it first instead of
			// tearing down the whole Now Playing page.
			if s.npPlaylistPickerOpen {
				s.npPlaylistPickerOpen = false
				s.npNewPlaylistName = ""
				s.Refresh()
				return
			}
			s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: false})
		})
	} else if snap.Relink != nil {
		mygoui.Shortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionCloseRelink})
		})
	} else if snap.QueueOpen {
		mygoui.Shortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionSetQueueDrawerOpen, BoolValue: false})
		})
	} else if snap.Discover.Collection != nil || snap.Discover.CollectionReq != nil {
		mygoui.Shortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionCloseCollection})
		})
	} else if snap.Fullscreen {
		mygoui.Shortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionSetFullscreen, BoolValue: false})
		})
	}

	rootBg := toColor(tok.Colors.WindowBg)

	if c.Vibrancy().Peek() && !hasWallpaper && !mainFluid {
		rootBg = style.Transparent
	}

	shellRoot := mygoui.Box().Key("shell-root").Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip), style.Background(rootBg)).Style(mp.surfaceColors.attr())

	dragOver := mygoui.NewSignal(false)
	shellRoot.ObserveInput(func(ev mygoui.InputEvent) {
		if ev.Kind == mygoui.InputPointerUp || ev.Kind == mygoui.InputKeyDown && (ev.Key == mygoui.KeyDown || ev.Key == mygoui.KeyUp || ev.Key == mygoui.KeyEscape || ev.Key == mygoui.KeyEnter) {
			s.refreshAfterInput()
		}
	})
	shellRoot.OnFileDragOver(func(over bool) { dragOver.Set(over) }).OnFileDrop(func(files []string) {
		if len(files) > 0 {
			s.dispatch(domain.Action{Kind: domain.ActionImportPluginPath, StringValue: files[0]})
		}
	})
	shellRoot.Children(func() {
		if mainFluid {
			fluidAlpha := float32(0.42)
			if tok.IsDark() {
				fluidAlpha = 0.56
			}
			s.renderFluidBackdrop("main-fluid-bg", tok, mp, snap, 0, fluidAlpha)
		}
		usePlaybackWallpaper := snap.NowPlayingOpen && hasWallpaper && snap.Settings.Wallpaper.ApplyToNowPlaying
		s.renderWallpaperBackdrop(tok, mp, snap.Settings.Wallpaper, activeWPID, wpMedia, usePlaybackWallpaper)

		// Full-height sidebar on the left; right stage owns both main content and the centered bottom player bar.
		// Full-window overlays (Now Playing, relink, command palette) must not leave
		// background controls reachable by pointer or Tab while they cover the app.
		modalOpen := snap.NowPlayingOpen || snap.CommandPaletteOpen || snap.Relink != nil
		// An invisible workspace can still request animation frames. The scroll
		// and selection state live on Shell, so unmount it while covered.
		if !snap.NowPlayingOpen {
			mygoui.Row().Key("workspace-body").Style(style.Width(style.Fill), style.Height(style.Fill), style.ZIndex(1), style.Align(style.Stretch)).IgnoreInput(modalOpen).
				Children(func() {
					s.renderSidebar(tok, pal, mp, snap)

					if !pal.hasWallpaper {
						mygoui.Box().Key("sidebar-divider").
							Style(style.Width(1), style.Height(style.Fill), style.Background(toColor(pal.sidebarDivider))).
							Style(mp.surfaceColors.attr())
					}
					mygoui.Column().Key("right-stage").Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
						s.renderMainPane(tok, pal, mp, dir, navigating, snap)
						s.renderPlayerBar(tok, pal, mp, snap)
					})
				})

		}
		if snap.QueueOpen {
			s.renderQueueDrawer(tok, pal, mp, snap)
		} else {
			s.queueTool = ""
		}

		s.queueWasOpen = snap.QueueOpen
		if snap.NowPlayingOpen {
			s.statusBanner, s.updateBanner = bannerMotion{}, bannerMotion{}
			s.renderNowPlayingOverlay(tok, pal, mp, snap, usePlaybackWallpaper)
			s.npWasOpen = true
		} else {
			if s.npWasOpen {
				// Leaving Now Playing must not leak transient sub-state (playlist picker,
				// typed playlist name) or an armed destructive confirmation into the next open.
				s.npPlaylistPickerOpen = false
				s.npNewPlaylistName = ""
				s.resetConfirm()
			}
			s.npWasOpen = false
			s.tonearm = tonearmMotion{}
			s.vinylLastFrame = time.Time{}
			if !mainFluid {
				s.fluid.pause()
			}
		}

		if snap.Relink != nil {
			s.renderRelinkOverlay(tok, pal, mp, *snap.Relink)
		} else {
			// Forget the previous relink target so reopening the same track starts from
			// the host-provided query instead of a stale draft from last time.
			s.relinkQueryKey = ""
			s.relinkFocus = false
		}

		if snap.CommandPaletteOpen {
			s.renderCommandPalette(tok, pal, mp, snap)
		} else {
			if s.cmdWasOpen {
				// Any close path (Ctrl+K, sidebar navigation, executing a command) must
				// clear the query so the next open starts empty.
				s.cmdQuery = ""
				s.cmdSelected = 0
				s.cmdWasOpen = false
			}
			s.cmdFocus = false
			s.cmdScrollPending = false
		}

		s.renderPlaybackFeedback(tok, pal, mp, snap)
		mygoui.Show(dragOver, func() { s.renderFileDropOverlay(tok, pal) })
	})
	if !snap.NowPlayingOpen && snap.Discover.Collection == nil {
		s.observeArtwork(snap, shellRoot.InView(mygoui.InViewOptions{}))
	} else {
		s.syncWallpaperViewport(nil)
	}

}

func (s *Shell) renderFileDropOverlay(tok theme.Tokens, pal uiPalette) {
	scrim := theme.Color{R: 16, G: 16, B: 20, A: 0.42}
	if tok.IsDark() {
		scrim = theme.Color{R: 0, G: 0, B: 0, A: 0.58}
	}
	mygoui.Box().Key("file-drop-overlay").
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), style.ZIndex(26), style.Background(toColor(scrim)), style.Align(style.Center), style.Justify(style.Center)).IgnoreInput(true).
		Children(func() {
			mygoui.Column().Key("file-drop-card").
				Style(style.Width(420), style.Padding(28, 32, 28, 32), style.Gap(10), style.Radius(tok.Metrics.RadiusLG), style.Background(toColor(tok.Colors.OverlayCardBg.WithAlpha(0.96))), style.BorderWidth(2), style.BorderColor(toColor(pal.accent)), style.Align(style.Center), style.Justify(style.Center)).
				Children(func() {
					mygoui.Icon(iconPuzzle).Style(style.Width(32), style.Height(32), style.TextColor(toColor(pal.accent)))

					mygoui.Text("松开以预览并导入插件").
						Style(style.FontSize(18), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

					mygoui.Text("支持 ZIP 压缩包或插件文件夹，导入前会显示插件需要的权限。").
						Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)), style.TextAlign(style.Center), style.LineHeight(1.55))
				})
		})
}

func (s *Shell) renderSidebar(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	c := mygoui.Current()

	bar := c.TitleBar().Peek()
	topPad := max(bar.Bottom, 16) + 2

	submitQuickPlaylist := func() {
		name := strings.TrimSpace(s.sidebarQuickPlaylistName)
		if name == "" {
			s.sidebarQuickPlaylistOpen = false
			return
		}
		s.dispatch(domain.Action{Kind: domain.ActionCreatePlaylist, StringValue: name})
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlaylists})
		s.sidebarQuickPlaylistName = ""
		s.sidebarQuickPlaylistOpen = false
		s.sidebarPlaylistsCollapsed = false
	}

	side := mygoui.Column().Key("sidebar").
		Style(style.Width(tok.Metrics.SidebarWidth), style.NoShrink(true), style.Height(style.Fill), style.Gap(10), style.Background(toColor(pal.sidebarBg)), style.Padding(topPad, 12, 14, 12)).Style(mp.surfaceColors.attr()).
		IgnoreInput(snap.QueueOpen)
	side.Children(func() {
		// Compact gothic MusicForEV brand crest acting as a seamless drag strip.
		mygoui.Row().Key("brand-header").
			Style(style.Width(style.Fill), style.Padding(0, 8, 2, 10), style.Align(style.Center)).
			DragWindow().
			Children(func() {
				brand := mygoui.Text(domain.AppName).
					Style(style.Font(tok.Fonts.Display), style.FontSize(tok.Metrics.FontBrand), style.FontWeight(400), style.LetterSpacing(0.4), style.NoWrap(true))

				brand.Style(style.TextColor(toColor(pal.textPrimary)), mp.surfaceColors.attr())
				applyBackdropTextShadow(brand, pal, 8)
				mygoui.Spacer()
				if snap.Storage.Portable {
					mygoui.Text("便携模式").
						Style(style.FontSize(10.5), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
				}
				s.renderSVGIconButton(tok, pal, mp, "sidebar-cmd-palette", iconCommand, "打开命令面板 (Ctrl+K)", 30, 14, snap.CommandPaletteOpen, func() {
					s.dispatch(domain.Action{Kind: domain.ActionToggleCommandPalette})
				})
			})

		s.scrollView("sidebar-scroll").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			mygoui.Column().Key("sidebar-nav-list").Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
				for _, item := range primaryNavItems {
					s.renderNavItem(tok, pal, mp, item, snap.Section == item.section)
				}

				// Collapsible "我的歌单" section with inline quick-create "+".
				s.renderSidebarSectionHead(tok, pal, mp, "playlists", "我的歌单", s.sidebarPlaylistsCollapsed,
					func() { s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlaylists}) },
					func() { s.sidebarPlaylistsCollapsed = !s.sidebarPlaylistsCollapsed },
					func() {
						s.sidebarPlaylistsCollapsed = false
						s.sidebarQuickPlaylistOpen = !s.sidebarQuickPlaylistOpen
					},
					"新建歌单",
				)

				if s.sidebarQuickPlaylistOpen && !s.sidebarPlaylistsCollapsed {
					mygoui.Row().Key("sidebar-quick-pl-row").Style(style.Width(style.Fill), style.Padding(2, 4, 6, 8), style.Gap(6), style.Align(style.Center)).Children(func() {
						s.draftInput(&s.sidebarQuickPlaylistName, mygoui.TextInput).
							Placeholder("新歌单名，回车创建").
							OnSubmit(submitQuickPlaylist).Key("sidebar-quick-pl-input").
							Style(style.Grow(1), style.MinWidth(0)).
							Label("快速新建歌单名称")

					})
				}
				if !s.sidebarPlaylistsCollapsed {
					for _, pl := range snap.Playlists.Items {
						item := pl
						active := snap.Section == domain.NavPlaylists && snap.Playlists.SelectedID == item.Playlist.ID
						s.renderSidebarPlaylistItem(tok, pal, mp, fmt.Sprintf("side-pl-%d", item.Playlist.ID), item, active, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSelectPlaylist, Int64Value: item.Playlist.ID})
							s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlaylists})
						})
					}
				}

				// Collapsible "智能歌单" section listing presets & saved dynamic rules.
				s.renderSidebarSectionHead(tok, pal, mp, "smart", "智能歌单", s.sidebarSmartCollapsed,
					func() { s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSmartPlaylists}) },
					func() { s.sidebarSmartCollapsed = !s.sidebarSmartCollapsed },
					func() {
						s.sidebarSmartCollapsed = false
						s.smartDraft.startNew()
						s.dispatch(domain.Action{Kind: domain.ActionSelectSmartPlaylist, Int64Value: -1})
						if sp, err := s.smartDraft.buildDomain(); err == nil {
							s.dispatch(domain.Action{Kind: domain.ActionPreviewSmartPlaylist, SmartPlaylist: &sp})
						}
						s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSmartPlaylists})
					},
					"新建智能歌单",
				)
				if !s.sidebarSmartCollapsed {
					for _, sp := range snap.SmartPlaylists.Items {
						item := sp
						active := snap.Section == domain.NavSmartPlaylists && snap.SmartPlaylists.SelectedID == item.ID
						s.renderSidebarSubItem(tok, pal, mp, fmt.Sprintf("side-sp-%d", item.ID), iconSparkles, item.Name, "智能歌单 "+item.Name, active, func() {
							s.smartDraft.loadSaved(item)
							s.dispatch(domain.Action{Kind: domain.ActionSelectSmartPlaylist, Int64Value: item.ID})
							s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSmartPlaylists})
						})
					}
				}
			})
		})

		// Pinned system entries resting quietly at the bottom of the full-height sidebar.
		mygoui.Column().Key("sidebar-footer").Style(style.NoShrink(true), style.Width(style.Fill), style.Gap(2), style.Padding(6, 0, 0, 0)).Children(func() {
			if !pal.hasWallpaper {
				mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(0, 6, 6, 6), style.Background(toColor(pal.divider)))
			}
			for _, item := range footerNavItems {
				s.renderNavItem(tok, pal, mp, item, snap.Section == item.section)
			}
		})
	})
}

func (s *Shell) renderSidebarSectionHead(tok theme.Tokens, pal uiPalette, mp motionProfile, id, title string, collapsed bool, onOpen, onToggle, onAdd func(), addLabel string) {
	mygoui.Row().Key("side-sec-"+id).
		Style(style.Width(style.Fill), style.Padding(16, 4, 4, 10), style.Gap(2), style.Align(style.Center)).
		Children(func() {
			link := mygoui.Box().Key("side-sec-open-"+id).
				Style(style.Grow(1), style.MinWidth(0), style.Padding(2, 0, 2, 0), style.Cursor(style.CursorPointer)).
				Role(mygoui.RoleButton).
				Label(title).
				Focusable()
			fg := pal.textMuted

			link.Group()
			link.OnClick(onOpen)
			link.Children(func() {
				t := mygoui.Text(title).Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(500), style.TextColor(toColor(fg)), style.NoWrap(true))
				applyBackdropTextShadow(t, pal, 4)
			})

			chev := iconChevronDown
			if collapsed {
				chev = iconChevronRight
			}
			s.renderTinySidebarIconBtn(pal, mp, "side-sec-toggle-"+id, chev, "折叠或展开"+title, onToggle)
			s.renderTinySidebarIconBtn(pal, mp, "side-sec-add-"+id, iconPlus, addLabel, onAdd)
		})
}

func (s *Shell) renderTinySidebarIconBtn(pal uiPalette, mp motionProfile, key string, ico *mygoui.SVG, label string, onClick func()) {
	btn := mygoui.Box().Key(key).
		Style(style.Width(24), style.Height(24), style.Radius(6), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center)).Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	fg := pal.textMuted

	btn.Group().Style(pal.feedback)

	btn.Style(mp.hoverColors.attr()).OnClick(onClick)
	btn.Children(func() {
		mygoui.Icon(ico).Style(style.Width(13), style.Height(13), style.TextColor(toColor(fg)))
	})
}

func (s *Shell) renderSidebarSubItem(tok theme.Tokens, pal uiPalette, mp motionProfile, key string, ico *mygoui.SVG, title, label string, active bool, onClick func()) {
	row := mygoui.Row().Key(key).
		Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 10, 0, 12), style.Gap(9), style.Align(style.Center), style.Radius(tok.Metrics.RadiusSM), style.Overflow(style.ClipX), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	bg := style.Transparent
	fg := pal.textSecondary
	iconCol := pal.textMuted
	weight := 400

	if active {
		pillCol := pal.surfaceActive
		if pal.hasWallpaper {
			pillCol = pal.accentSoft
		}
		bg = toColor(pillCol)
		fg = pal.textPrimary
		iconCol = pal.accent
		if tok.IsDark() && pal.hasWallpaper {
			iconCol = pal.textPrimary
		}
		weight = 500
	} else {
		row.Group().Style(pal.feedback)
	}

	row.Style(style.Background(bg)).Style(mp.hoverColors.attr()).OnClick(onClick)
	row.Children(func() {
		mygoui.Icon(ico).Style(style.NoShrink(true), style.Width(14), style.Height(14), style.TextColor(toColor(iconCol)))

		t := mygoui.Text(title).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(style.Weight(weight)), style.TextColor(toColor(fg)))
		applyBackdropTextShadow(t, pal, 5)
	})
}

// renderSidebarPlaylistItem is the playlist variant of renderSidebarSubItem:
// it shows the playlist's first available artwork as a compact rounded tile,
// falling back to the standard disc glyph when no cover is cached yet.
func (s *Shell) renderSidebarPlaylistItem(tok theme.Tokens, pal uiPalette, mp motionProfile, key string, item domain.PlaylistSummary, active bool, onClick func()) {
	title, coverRef := item.Playlist.Name, item.CoverRef
	label := "歌单 " + title

	row := mygoui.Row().Key(key).
		Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 10, 0, 12), style.Gap(9), style.Align(style.Center), style.Radius(tok.Metrics.RadiusSM), style.Overflow(style.ClipX), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	bg := style.Transparent
	fg := pal.textSecondary
	weight := 400

	if active {
		pillCol := pal.surfaceActive
		if pal.hasWallpaper {
			pillCol = pal.accentSoft
		}
		bg = toColor(pillCol)
		fg = pal.textPrimary
		weight = 500
	} else {
		row.Group().Style(pal.feedback)
	}

	if coverRef != "" {
		s.collectionArt.observe(row, tok.Metrics.SpaceXL, func() {
			s.collectionArt.sidebar = append(s.collectionArt.sidebar, domain.Track{SourceID: item.CoverSourceID, CoverRef: coverRef})
		})
	}

	row.Style(style.Background(bg)).Style(mp.hoverColors.attr()).OnClick(onClick)
	row.Children(func() {
		s.renderCoverThumb(key+"-cover", tok, pal, coverRef, 20)

		t := mygoui.Text(title).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(style.Weight(weight)), style.TextColor(toColor(fg)))
		applyBackdropTextShadow(t, pal, 5)
	})
}

func (s *Shell) renderNavItem(tok theme.Tokens, pal uiPalette, mp motionProfile, item navItemSpec, active bool) {
	section := item.section
	keySuffix := string(section)

	row := mygoui.Row().Key("nav-"+keySuffix).
		Style(style.Width(style.Fill), style.Height(36), style.Padding(0, 10, 0, 10), style.Gap(11), style.Align(style.Center), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleButton).
		Label(item.label).
		Focusable()

	hoverBg := style.Transparent
	textColor := pal.textSecondary
	iconColor := pal.textSecondary
	fontWeight := 400

	if active {
		textColor = pal.textPrimary
		iconColor = pal.accent
		if tok.IsDark() && pal.hasWallpaper {
			iconColor = pal.textPrimary
		}
		fontWeight = 600
	} else {
		row.Group().Style(pal.feedback)
	}

	row.Style(style.Background(hoverBg)).Style(mp.hoverColors.attr())

	row.OnClick(func() {
		if section == domain.NavAlbums {
			s.selectedAlbumKey = ""
		} else if section == domain.NavArtists {
			s.selectedArtistKey = ""
		}
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: section})
	})

	row.Children(func() {
		if active {
			pillCol := pal.surfaceActive
			if pal.hasWallpaper {
				pillCol = pal.accentSoft
			}

			mygoui.Box().Key("nav-bg-"+keySuffix).
				Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), style.ZIndex(-1), style.Radius(tok.Metrics.RadiusSM), style.Background(toColor(pillCol))).IgnoreInput(true).
				Style(mp.navBackground)
		}
		ico := mygoui.Icon(item.icon).Key("nav-ico-"+keySuffix).Style(style.NoShrink(true), style.Width(17), style.Height(17))

		ico.Style(style.TextColor(toColor(iconColor)), mp.hoverColors.attr())

		label := mygoui.Text(item.label).Key("nav-label-"+keySuffix).
			Style(style.FontSize(tok.Metrics.FontBody), style.FontWeight(style.Weight(fontWeight)))

		label.Style(style.TextColor(toColor(textColor)), mp.hoverColors.attr())
	})
}

func (s *Shell) renderMainPane(tok theme.Tokens, pal uiPalette, mp motionProfile, dir float32, navigating bool, snap domain.Snapshot) {
	c := mygoui.Current()

	bar := c.TitleBar().Peek()

	w, _ := windowSize()
	inset := tok.Metrics.PageInset(w)
	barHeight := max(bar.Height, tok.Metrics.TitleBarMinHeight)
	rightInset := bar.Right + tok.Metrics.SpaceMD
	motion := mp.forward
	if dir < 0 {
		motion = mp.backward
	}
	if navigating && !mp.reduced && !s.hidden {
		initial := initialFrame()
		motion.page = style.Of(motion.page, style.When(initial, motion.pageEnter))
		motion.eyebrow = style.Of(motion.eyebrow, style.When(initial, motion.eyebrowEnter))
	}

	mygoui.Column().Key("main-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Background(toColor(pal.paneBg)), style.Align(style.Stretch)).Style(mp.surfaceColors.attr()).
		IgnoreInput(snap.QueueOpen).
		Children(func() {
			// Seamless drag region aligned beside the native hidden-titlebar window controls.

			mygoui.Row().Key("titlebar-drag").
				Style(style.Width(style.Fill), style.Height(barHeight), style.Padding(0, rightInset, 0, inset), style.Align(style.Center)).
				DragWindow().
				Children(func() {
					mygoui.Box().Key("eyebrow-stage").
						Style(style.Grow(1), style.Height(30), style.Overflow(style.Clip)).
						ChildExit(motion.eyebrowExit).
						Children(func() {
							meta := sectionMeta[snap.Section]
							mygoui.Row().Key("eyebrow-"+string(snap.Section)).
								Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center)).
								Style(motion.eyebrow).
								Children(func() {
									eyebrow := mygoui.Text(meta.displayHeader).
										Style(style.Font(tok.Fonts.Editorial), style.FontSize(tok.Metrics.FontEyebrow), style.FontWeight(400), style.LetterSpacing(0.6), style.NoWrap(true), style.TextColor(toColor(pal.textMuted)))
									applyBackdropTextShadow(eyebrow, pal, 7)
								})
						})
				})

			s.renderNoticeBanner(tok, pal, mp, snap.StatusNotice)

			s.renderUpdateReminder(tok, pal, mp, snap, inset)

			mygoui.Box().Key("main-stage").
				Style(style.Grow(1), style.Width(style.Fill), style.Overflow(style.Clip)).
				ChildExit(motion.pageExit).
				Children(func() {
					if snap.Discover.Collection != nil || snap.Discover.CollectionReq != nil {
						mygoui.ScrollView().Key("page-collection").
							TrackScroll(s.collection.scroll).
							Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).
							Style(motion.page).
							Children(func() {
								mygoui.Column().Key("collection-page-wrap").
									Style(style.Width(style.Fill), style.Padding(tok.Metrics.SpaceMD, inset, tok.Metrics.SpaceXL, inset)).
									Children(func() {
										mygoui.Column().Key("collection-page-content").
											Style(style.Width(style.Fill), style.MaxWidth(tok.Metrics.ContentMaxWidth), style.Gap(tok.Metrics.SpaceLG)).
											Children(func() {
												if page := snap.Discover.Collection; page != nil {
													s.renderCollectionDetail(tok, pal, mp, snap, *page)
												} else {
													s.renderCollectionPending(tok, pal, mp, snap)
												}
											})
									})
							})
						return
					}
					if snap.Section == domain.NavSettings {
						mygoui.Column().Key("page-"+string(snap.Section)).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).Style(motion.page).Children(func() {
							s.renderSettingsPage(tok, pal, mp, snap)
						})
						return
					}
					if snap.Section == domain.NavLibrary {
						mygoui.Column().Key("page-"+string(snap.Section)).
							Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).
							Style(motion.page).
							Children(func() {
								s.renderLibraryPage(tok, pal, mp, snap)
							})
						return
					}
					s.scrollView("page-"+string(snap.Section)).
						Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).
						Style(motion.page).
						Children(func() {
							mygoui.Column().Key("main-content-wrap").
								Style(style.Width(style.Fill), style.Padding(tok.Metrics.SpaceMD, inset, tok.Metrics.SpaceXL, inset)).
								Children(func() {
									mygoui.Column().Key("main-content-"+string(snap.Section)).
										Style(style.Width(style.Fill), style.MaxWidth(tok.Metrics.ContentMaxWidth), style.Gap(tok.Metrics.SpaceLG)).
										Children(func() {
											selfHeader := snap.Section == domain.NavHome ||
												snap.Section == domain.NavAlbums ||
												snap.Section == domain.NavArtists ||
												snap.Section == domain.NavFavorites ||
												snap.Section == domain.NavSmartPlaylists
											if !selfHeader {
												s.renderPageHeader(tok, pal, mp, sectionMeta[snap.Section])
											}
											switch snap.Section {
											case domain.NavHome:
												s.renderHomePage(tok, pal, mp, snap)
											case domain.NavAlbums:
												s.renderAlbumsPage(tok, pal, mp, snap)
											case domain.NavArtists:
												s.renderArtistsPage(tok, pal, mp, snap)
											case domain.NavFavorites:
												s.renderFavoritesPage(tok, pal, mp, snap)
											case domain.NavDiscover:
												s.renderDiscoverPage(tok, pal, mp, snap)
											case domain.NavSearch:
												s.renderSearchPage(tok, pal, mp, snap)
											case domain.NavPlaylists:
												s.renderPlaylistsPage(tok, pal, mp, snap)
											case domain.NavSmartPlaylists:
												s.renderSmartPlaylistsPage(tok, pal, mp, snap)
											case domain.NavTags:
												s.renderTagsPage(tok, pal, mp, snap)
											case domain.NavStats:
												s.renderStatsPage(tok, pal, mp, snap)
											case domain.NavPlugins:
												s.renderPluginsPage(tok, pal, mp, snap)
											default:
												s.renderEmptyStateCard(tok, pal, mp, sectionMeta[snap.Section])
											}
										})
								})
						})
				})
		})
}

func (s *Shell) renderNoticeBanner(tok theme.Tokens, pal uiPalette, mp motionProfile, notice string) {
	s.statusBanner.render(notice, mp, func(notice string) mygoui.Element {
		return mygoui.Row().Key("notice-banner").
			Style(style.Margin(0, tok.Metrics.SpaceXL, tok.Metrics.SpaceSM, tok.Metrics.SpaceXL), style.Padding(10, 14, 10, 16), style.Gap(tok.Metrics.SpaceSM), style.Align(style.Center), style.Background(toColor(tok.Colors.NoticeBg)), style.BorderWidth(1), style.BorderColor(toColor(tok.Colors.NoticeBorder)), style.Radius(tok.Metrics.RadiusSM)).
			Children(func() {
				mygoui.Text(notice).
					Style(style.Grow(1), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textPrimary)))
				s.renderGhostButton(tok, pal, mp, "dismiss-notice", "知道了", "关闭提示", func() {
					s.dispatch(domain.Action{Kind: domain.ActionDismissNotice})
				})
			})
	})
}

func (s *Shell) renderPageHeader(tok theme.Tokens, pal uiPalette, mp motionProfile, meta pageMeta) {
	mygoui.Column().Key("page-header").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		title := mygoui.Text(meta.title).Style(style.FontSize(tok.Metrics.FontTitle), style.FontWeight(600))

		title.Style(style.TextColor(toColor(pal.textPrimary)), mp.surfaceColors.attr())
		applyBackdropTextShadow(title, pal, 10)

		summary := mygoui.Text(meta.summary).Style(style.FontSize(tok.Metrics.FontBody), style.LineHeight(1.6))

		summary.Style(style.TextColor(toColor(pal.textSecondary)), mp.surfaceColors.attr())
		applyBackdropTextShadow(summary, pal, 8)
	})
}

func (s *Shell) renderEmptyStateCard(tok theme.Tokens, pal uiPalette, mp motionProfile, meta pageMeta) {
	card := mygoui.Column().Key("empty-card").
		Style(style.Width(style.Fill), style.Padding(tok.Metrics.SpaceLG, tok.Metrics.SpaceLG, tok.Metrics.SpaceLG, tok.Metrics.SpaceLG), style.Gap(tok.Metrics.SpaceSM), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusLG)).
		Style(mp.surfaceColors.attr())
	if pal.hasWallpaper {
		card.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 20, Color: toColor(pal.cardShadow)}))
	}
	card.Children(func() {
		mygoui.Text(meta.eyebrow).
			Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.accent)))

		mygoui.Text(meta.detail).
			Style(style.FontSize(tok.Metrics.FontBody), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.75))
	})
}

func (s *Shell) renderSettingsPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	m := tok.Metrics

	w, _ := windowSize()
	inset := m.PageInset(w)
	tab := s.settingsTab
	if tab == "" {
		tab = "外观"
	}

	mygoui.Row().Key("settings-tabs").Style(style.NoShrink(true), style.Width(style.Fill), style.Padding(m.SpaceSM, inset, m.SpaceSM, inset), style.Gap(m.SpaceXS), style.Wrap(true)).Children(func() {
		for _, name := range []string{"外观", "播放", "音效", "歌词", "下载与缓存", "快捷键", "插件", "数据管理", "关于与更新"} {
			s.renderSegment(tok, pal, mp, "settings-"+name, name, "设置分类："+name, tab == name, func() {
				s.settingsTab = name
				s.confirmActionKey = ""
			})
		}
	})
	s.scrollView("settings-scroll-"+tab).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		mygoui.Column().Key("settings-wrap").Style(style.Width(style.Fill), style.Padding(m.SpaceXS, inset, m.SpaceLG, inset)).Children(func() {
			mygoui.Column().Key("settings-sections").Style(style.Width(style.Fill), style.MaxWidth(m.ContentMaxWidth), style.Gap(m.SpaceMD)).Children(func() {
				s.renderSettingsSection(tok, pal, mp, snap, tab)
			})
		})
	})
}

func (s *Shell) renderSettingsSection(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, tab string) {
	m := tok.Metrics
	switch tab {
	case "外观":
		s.renderSettingsCard(tok, pal, mp, "settings-appearance", "外观与氛围", func() {
			s.renderSettingRow(tok, pal, "row-theme-mode", "主题与基调", "内置和纸浅色、墨韵深色、暖调黑胶与跟随系统；自定义主题放入主题目录后会自动刷新。", func() {
				mygoui.Column().Key("theme-preset-col").Style(style.Gap(8), style.Align(style.End)).Children(func() {
					mygoui.Row().Key("theme-mode-group").Style(style.Gap(6), style.Wrap(true), style.Justify(style.End)).Children(func() {
						isWashi := tok.ID == domain.DefaultThemeID && snap.Settings.ThemeMode != domain.ThemeModeSystem
						isSumi := tok.ID == domain.DefaultDarkThemeID && snap.Settings.ThemeMode != domain.ThemeModeSystem
						isWarm := tok.ID == domain.WarmVinylThemeID
						isSys := snap.Settings.ThemeMode == domain.ThemeModeSystem && (snap.Settings.ThemeID == domain.DefaultThemeID || snap.Settings.ThemeID == domain.DefaultDarkThemeID || snap.Settings.ThemeID == "")
						s.renderChoiceChip(tok, pal, mp, "theme-mode", "mode-light", "和纸浅色", isWashi, func() {
							// Preset chips select the preset itself: going through
							// ActionSetThemeMode alone would keep a same-variant theme
							// (e.g. 暖调黑胶) instead of switching presets.
							s.dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.DefaultThemeID})
						})
						s.renderChoiceChip(tok, pal, mp, "theme-mode", "mode-dark", "墨韵深色", isSumi, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.DefaultDarkThemeID})
						})
						s.renderChoiceChip(tok, pal, mp, "theme-mode", "mode-warm-vinyl", "暖调黑胶", isWarm, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.WarmVinylThemeID})
						})
						s.renderChoiceChip(tok, pal, mp, "theme-mode", "mode-system", "跟随系统", isSys, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeSystem})
						})
						for _, th := range snap.Themes {
							if !th.Custom {
								continue
							}
							opt := th
							s.renderChoiceChip(tok, pal, mp, "theme-mode", "theme-"+opt.ID, opt.Name, tok.ID == opt.ID, func() {
								s.dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: opt.ID})
							})
						}
					})
					mygoui.Row().Key("theme-dir-actions").Style(style.Gap(6)).Children(func() {
						s.renderGhostButton(tok, pal, mp, "btn-open-themes-dir", "打开主题目录", "打开用户主题目录", func() {
							s.dispatch(domain.Action{Kind: domain.ActionOpenThemesDir})
						})
						s.renderGhostButton(tok, pal, mp, "btn-reload-themes", "重载主题", "重新加载自定义主题", func() {
							s.dispatch(domain.Action{Kind: domain.ActionReloadThemes})
						})
					})
				})
			})

			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())
			s.renderSettingRow(tok, pal, "row-np-skin", "正在播放皮肤", "切换黑胶唱盘、沉浸歌词或极简封面样式（播放页内也可按 F11 全屏）。", func() {
				mygoui.Row().Key("np-skin-group").Style(style.Gap(6)).Children(func() {
					for _, sk := range NowPlayingSkinOptions() {
						opt := sk
						s.renderChoiceChip(tok, pal, mp, "settings-np-skin", "set-skin-"+opt.ID, opt.Label, snap.Settings.NowPlayingSkin == opt.ID, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingSkin, StringValue: opt.ID})
						})
					}
				})
			})

			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())
			s.renderSettingRow(tok, pal, "row-cover-ambient", "封面动态取色", "根据当前封面自动调整背景色调，并保持文字清晰。", func() {
				lbl := "跟随主题"
				if snap.Settings.DynamicCoverColors {
					lbl = "动态取色"
				}
				next := !snap.Settings.DynamicCoverColors
				s.renderChoiceChip(tok, pal, mp, "", "toggle-cover-ambient", lbl, snap.Settings.DynamicCoverColors, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetDynamicCoverColors, BoolValue: next})
				})
			})

			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())
			s.renderSettingRow(tok, pal, "row-fluid-main", "主窗口微弱流体背景", "默认仅在正在播放页显示动态背景，以减少资源占用。", func() {
				fluidLabel := "仅播放页"
				if snap.Settings.FluidInMainWindow {
					fluidLabel = "已延展"
				}
				next := !snap.Settings.FluidInMainWindow
				s.renderChoiceChip(tok, pal, mp, "", "toggle-fluid-main", fluidLabel, snap.Settings.FluidInMainWindow, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetFluidInMain, BoolValue: next})
				})
			})

			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())
			s.renderSettingRow(tok, pal, "row-reduced-motion", "减弱动态效果", "减少页面动画，只保留轻微的淡入淡出（跟随系统设置）。", func() {
				motionLabel := "标准动效"
				if snap.Settings.ReducedMotion {
					motionLabel = "已减弱"
				}
				next := !snap.Settings.ReducedMotion
				s.renderChoiceChip(tok, pal, mp, "", "toggle-reduced-motion", motionLabel, snap.Settings.ReducedMotion, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetReducedMotion, BoolValue: next})
				})
			})
		})

		s.renderWallpaperSettingsCard(tok, pal, mp, snap)

		s.renderSettingsCard(tok, pal, mp, "settings-window", "窗口与托盘", func() {
			s.renderSettingRow(tok, pal, "row-close-action", "关闭主窗口时", "选择隐藏到系统托盘继续播放，或直接结束程序。", func() {
				mygoui.Row().Key("close-action-group").Style(style.Gap(6)).Children(func() {
					s.renderChoiceChip(tok, pal, mp, "close-action", "close-tray", "最小化到托盘", snap.Settings.CloseAction == domain.CloseActionTray, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetCloseAction, CloseAction: domain.CloseActionTray})
					})
					s.renderChoiceChip(tok, pal, mp, "close-action", "close-quit", "直接退出", snap.Settings.CloseAction == domain.CloseActionQuit, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetCloseAction, CloseAction: domain.CloseActionQuit})
					})
				})
			})
		})

	case "音效":
		s.renderSoundCard(tok, pal, mp, snap.Settings.Sound)
	case "播放":
		s.renderPlaybackSettingsCard(tok, pal, mp, snap)
	case "下载与缓存":
		s.renderDownloadSettingsCard(tok, pal, mp, snap)
		s.renderCacheSettingsCard(tok, pal, mp, snap)
	case "关于与更新":
		s.renderUpdateSettingsCard(tok, pal, mp, snap)
	case "插件":
		s.renderSettingsCard(tok, pal, mp, "plugin-settings", "音源与歌词插件", func() {
			s.renderSettingRow(tok, pal, "settings-plugin-link", fmt.Sprintf("已安装 %d 个插件", len(snap.Plugins)), "在插件管理中添加音源、调整插件权限或检查更新。", func() {
				s.renderChoiceChip(tok, pal, mp, "", "settings-open-plugins", "管理插件", false, func() { s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlugins}) })
			})
		})
	case "歌词":
		if len(filterPluginsByCap(snap.Plugins, domain.CapLyrics)) > 0 {
			s.renderSettingsCard(tok, pal, mp, "settings-lyrics-source", "歌词来源", func() { s.renderLyricsPriorityRow(tok, pal, mp, snap) })
		}
		s.renderSettingsCard(tok, pal, mp, "settings-lyrics-overlay", "桌面悬浮歌词", func() {
			s.renderSettingRow(tok, pal, "row-overlay-visible", "独立桌面悬浮歌词", "悬浮在桌面最上层的歌词窗口，按 Ctrl+Alt+L 可随时显示或隐藏。", func() {
				lbl := "已隐藏"
				if snap.Settings.LyricOverlayVisible {
					lbl = "已开启"
				}
				next := !snap.Settings.LyricOverlayVisible
				s.renderChoiceChip(tok, pal, mp, "", "toggle-overlay-visible", lbl, snap.Settings.LyricOverlayVisible, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayVisible, BoolValue: next})
				})
			})

			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())
			s.renderSettingRow(tok, pal, "row-overlay-lock", "点击穿透锁定", "锁定后隐藏控制栏且鼠标完全穿透到底层应用；可通过全局快捷键 Ctrl+Alt+Shift+L 或系统托盘随时解锁。", func() {
				lbl := "可拖动交互"
				if snap.Settings.LyricOverlayLocked {
					lbl = "已锁定穿透"
				}
				next := !snap.Settings.LyricOverlayLocked
				s.renderChoiceChip(tok, pal, mp, "", "toggle-overlay-locked", lbl, snap.Settings.LyricOverlayLocked, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayLocked, BoolValue: next})
				})
			})

			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())
			s.renderSettingRow(tok, pal, "row-overlay-lines", "悬浮歌词排布", "默认横排双行（有译文显示原句+译文，无译文显示当前句+下一句预告）。", func() {
				mygoui.Row().Key("overlay-lines-group").Style(style.Gap(6)).Children(func() {
					s.renderChoiceChip(tok, pal, mp, "overlay-lines", "ov-mode-two", "双行（译文/预告）", !snap.Settings.LyricOverlaySingleLine, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlaySingleLine, BoolValue: false})
					})
					s.renderChoiceChip(tok, pal, mp, "overlay-lines", "ov-mode-one", "单行极简", snap.Settings.LyricOverlaySingleLine, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlaySingleLine, BoolValue: true})
					})
				})
			})

			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())
			s.renderSettingRow(tok, pal, "row-overlay-fontsize", "悬浮歌词字号", "调整桌面悬浮歌词主行字号（16–44 px），同时也可在未锁定的悬浮窗顶栏微调。", func() {
				sz := snap.Settings.LyricOverlayFontSize
				mygoui.Row().Key("overlay-fontsize-group").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					var fontDec, fontInc func()
					if sz > 16 {
						fontDec = func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayFontSize, Index: sz - 2})
						}
					}
					if sz < 44 {
						fontInc = func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayFontSize, Index: sz + 2})
						}
					}
					s.renderChoiceChip(tok, pal, mp, "", "btn-ov-font-dec", "A−", false, fontDec)

					mygoui.Textf("%d px", sz).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textPrimary)), style.Width(46), style.TextAlign(style.Center), style.NoWrap(true))
					s.renderChoiceChip(tok, pal, mp, "", "btn-ov-font-inc", "A+", false, fontInc)
				})
			})
		})
	case "快捷键":
		s.renderSettingsCard(tok, pal, mp, "settings-shortcuts", "键盘快捷键", func() {
			for _, item := range [][2]string{{"打开命令面板", "Ctrl + K"}, {"打开设置", "Ctrl + ,"}, {"搜索合集中已加载的歌曲", "Ctrl + F"}, {"切换全屏", "F11"}, {"关闭当前浮层", "Esc"}, {"显示或隐藏桌面歌词", "Ctrl + Alt + L"}, {"锁定或解锁歌词穿透", "Ctrl + Alt + Shift + L"}} {
				mygoui.Row().Key(item[0]).Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					mygoui.Text(item[0]).Style(style.FontSize(m.FontBody), style.TextColor(toColor(pal.textPrimary)))
					mygoui.Spacer()

					mygoui.Text(item[1]).Style(style.FontSize(m.FontSM), style.FontWeight(500), style.TextColor(toColor(pal.textSecondary)))
				})
			}
			s.renderChoiceChip(tok, pal, mp, "", "btn-open-cmd-palette", "打开命令面板", false, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetCommandPaletteOpen, BoolValue: true})
			})
		})
	case "数据管理":
		s.renderSettingsCard(tok, pal, mp, "settings-backup", "数据备份与恢复", func() {
			s.renderSettingRow(tok, pal, "row-auto-backup", "自动备份", "每天及导入、安装更新前保存，保留最近 7 份。选择备份后合并恢复，不清空现有曲库。", func() {
				s.renderChoiceChip(tok, pal, mp, "", "restore-snapshot", "选择自动备份", false, func() { s.dispatch(domain.Action{Kind: domain.ActionRestoreBackup}) })
			})
			s.renderSettingRow(tok, pal, "row-library-backup", "曲库备份", "导出或导入曲目、红心、评分、备注、标签、歌单、智能歌单、歌词与听歌记录；备份不包含插件账号与密码。", func() {
				mygoui.Row().Key("backup-actions").Style(style.Gap(6)).Children(func() {
					s.renderChoiceChip(tok, pal, mp, "", "btn-export-backup", "导出备份", false, func() {
						s.dispatch(domain.Action{Kind: domain.ActionExportBackup})
					})
					s.renderChoiceChip(tok, pal, mp, "", "btn-import-backup", "导入备份", false, func() {
						s.dispatch(domain.Action{Kind: domain.ActionImportBackup})
					})
				})
			})
		})

		s.renderSettingsCard(tok, pal, mp, "settings-storage", "存储路径", func() {
			modeText := "标准系统目录（便携版使用程序目录）"
			if snap.Storage.Portable {
				modeText = "便携模式（已启用）"
			}
			s.renderPathRow(tok, pal, "path-mode", "运行模式", modeText)
			s.renderPathRow(tok, pal, "path-data", "数据目录", snap.Storage.DataDir)
			s.renderPathRow(tok, pal, "path-db", "曲库数据", snap.Storage.DBPath)
			s.renderPathRow(tok, pal, "path-plugins", "插件目录", snap.Storage.PluginsDir)
			s.renderPathRow(tok, pal, "path-themes", "主题目录", snap.Storage.ThemesDir)
			s.renderPathRow(tok, pal, "path-wallpapers", "壁纸目录", snap.Storage.WallpapersDir)
			s.renderPathRow(tok, pal, "path-cache", "音频缓存", snap.Storage.CacheDir)
			s.renderPathRow(tok, pal, "path-download", "下载目录", snap.Storage.DownloadDir)
		})
	}
}

// Segments share a quiet, borderless treatment across navigation and player modes.
func (s *Shell) renderSegment(tok theme.Tokens, pal uiPalette, mp motionProfile, key, text, label string, active bool, action func()) {
	m := tok.Metrics

	btn := mygoui.Box().Key(key).Style(style.Padding(m.SpaceXS, m.SpaceSM, m.SpaceXS, m.SpaceSM), style.Radius(m.RadiusSM), style.Cursor(style.CursorPointer)).Role(mygoui.RoleButton).Label(label).Focusable()
	fg, bg, weight := pal.textSecondary, theme.Color{}, 400

	if active {
		fg, bg, weight = pal.textPrimary, pal.accentSoft, 600
	} else {
		btn.Group().Style(pal.feedback)
	}

	btn.Style(style.Background(toColor(bg))).Style(mp.hoverColors.attr()).OnClick(action).Children(func() {
		mygoui.Text(text).Style(style.NoWrap(true), style.FontSize(m.FontSM), style.FontWeight(style.Weight(weight)), style.TextColor(toColor(fg)))
	})
}

func (s *Shell) renderSettingsCard(tok theme.Tokens, pal uiPalette, mp motionProfile, key, title string, body func()) {
	card := mygoui.Column().Key(key).
		Style(style.Width(style.Fill), style.Padding(22, 24, 22, 24), style.Gap(16), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusLG)).
		Style(mp.surfaceColors.attr())
	if pal.hasWallpaper {
		card.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 20, Color: toColor(pal.cardShadow)}))
	}
	card.Children(func() {
		mygoui.Text(title).
			Style(style.FontSize(tok.Metrics.FontHeading), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
		body()
	})
}

func (s *Shell) renderSettingRow(tok theme.Tokens, pal uiPalette, key, title, desc string, control func()) {
	w, _ := windowSize()
	stacked := tok.Metrics.NarrowPane(w)
	var row mygoui.Element

	if stacked {
		row = mygoui.Column().Key(key).Style(style.Gap(tok.Metrics.SpaceSM), style.Align(style.Start))
	} else {
		row = mygoui.Row().Key(key).Style(style.Gap(tok.Metrics.SpaceMD), style.Align(style.Center))
	}

	row.Style(style.Width(style.Fill)).Children(func() {
		copyCol := mygoui.Column().Key("description").Style(style.MinWidth(0), style.Gap(tok.Metrics.SpaceXS))
		if stacked {
			copyCol.Style(style.Width(style.Fill))
		} else {
			copyCol.Style(style.Grow(1))
		}
		copyCol.Children(func() {
			mygoui.Text(title).
				Style(style.FontSize(tok.Metrics.FontBody), style.FontWeight(500), style.TextColor(toColor(pal.textPrimary)))

			mygoui.Text(desc).
				Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.55))
		})
		control()
	})
}

func (s *Shell) renderPathRow(tok theme.Tokens, pal uiPalette, key, label, value string) {
	if value == "" {
		value = "—"
	}

	mygoui.Row().Key(key).Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD), style.Align(style.Start)).Children(func() {
		mygoui.Text(label).
			Style(style.Width(86), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))

		mygoui.Text(value).
			Style(style.Grow(1), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
	})
}

func (s *Shell) renderChoiceChip(tok theme.Tokens, pal uiPalette, mp motionProfile, group, key, label string, selected bool, onClick func()) {
	chip := mygoui.Box().Key(key).
		Style(style.Padding(6, 13, 6, 13), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	if onClick == nil {
		chip.Disabled(true)
	}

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
	} else {
		chip.Group().Style(pal.feedback)
	}

	chip.Style(style.Background(toColor(baseBg)), style.BorderWidth(1), style.BorderColor(toColor(baseBorder))).Style(mp.hoverColors.attr())
	applyButtonPose(chip, mp, false, pose{Scale: 1.02}, pose{Scale: 0.94})
	if onClick != nil {
		chip.OnClick(onClick)
	}
	chip.Children(func() {
		if selected && group != "" {
			mygoui.Box().Key("chip-active-"+key).
				Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), style.ZIndex(-1), style.Radius(tok.Metrics.RadiusSM), style.Background(toColor(pal.accentSoft)), style.BorderWidth(1), style.BorderColor(toColor(pal.accentBorder))).IgnoreInput(true).
				Style(mp.choiceIndicatorTransition(group).attr())
		}

		txt := mygoui.Text(label).Key("chip-label-"+key).Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(style.Weight(fontWeight)), style.NoWrap(true))

		txt.Style(style.TextColor(toColor(textColor)), mp.hoverColors.attr())
	})
}

func (s *Shell) renderGhostButton(tok theme.Tokens, pal uiPalette, mp motionProfile, key, text, label string, onClick func()) mygoui.Element {
	btn := mygoui.Box().Key(key).
		Style(style.Padding(6, 12, 6, 12), style.Radius(tok.Metrics.RadiusSM), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	if onClick == nil {
		// A nil handler means the action is currently unavailable: render it
		// disabled instead of as a dead clickable control.
		btn.Disabled(true)
	}

	bg := style.Transparent
	textColor := pal.textSecondary
	btn.Group().Style(pal.feedback)

	btn.Style(style.Background(bg)).Style(mp.hoverColors.attr())
	applyButtonPose(btn, mp, false, pose{Scale: 1.03}, pose{Scale: 0.94})
	btn.OnClick(onClick)
	btn.Children(func() {
		txt := mygoui.Text(text).Key("btn-label-"+key).Style(style.FontSize(tok.Metrics.FontSM), style.NoWrap(true))

		txt.Style(style.TextColor(toColor(textColor)), mp.hoverColors.attr())
	})
	return btn
}
