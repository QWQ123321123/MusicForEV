package ui

import (
	"fmt"
	"strings"
	"time"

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
// It stores only persistent ui.Handle identities and navigation direction—never *ui.Context or ui.Element values.
type Shell struct {
	snapshot                  func() domain.Snapshot
	dispatch                  func(domain.Action)
	media                     WallpaperMediaProvider
	openOverlayHandle         mygoui.Handle
	closeOverlayHandle        mygoui.Handle
	barProgressHandle         mygoui.Handle
	npProgressHandle          mygoui.Handle
	libraryList               mygoui.ListState
	collectionArt             collectionArtwork
	collection                collectionView
	collectionSearch          mygoui.Handle
	libraryRestored           bool
	librarySelected           int
	queueList                 mygoui.ListState
	queueTool                 string
	queuePlaylistName         string
	sleepInput                string
	sleepFade                 bool
	dismissedFailureID        uint64
	toastID                   uint64
	toastUntil                time.Time
	hasSection                bool
	lastSection               domain.NavSection
	navDir                    float32
	hasPolarity               bool
	lastDark                  bool
	editSlot                  domain.WallpaperSlot
	slidersInit               bool
	scrimVal                  float64
	blurVal                   float64
	lastSnapScrim             float64
	lastSnapBlur              float64
	volSliderInit             bool
	volVal                    float64
	lastSnapVol               float64
	playbackSlidersInit       bool
	crossfadeVal              float64
	lastSnapCrossfade         float64
	cacheGBVal                float64
	lastSnapCacheGB           float64
	searchQuery               string
	pluginDraftID             string
	pluginDraftSig            string
	pluginDraftKeys           []string
	pluginDraftVals           []string
	pluginDraftSecs           []string
	localHostDraft            string
	marketQuery               string
	marketQueryEdited         bool
	marketURLDraft            string
	marketNameDraft           string
	communityQuery            string
	githubRepoDraft           string
	playlistNewName           string
	playlistRenameID          int64
	playlistRenameText        string
	tagNewName                string
	editHome                  bool
	catalogCache              catalogView
	soundSliders              [7]float64
	lastSound                 domain.SoundSettings
	libraryOrganize           bool
	libraryPlaylistName       string
	libraryBatchOpen          bool
	libraryCompact            bool
	settingsTab               string
	dismissedUpdateVersion    string
	inspectedDraftKey         domain.TrackKey
	inspectedNoteDraft        string
	relinkQueryKey            domain.TrackKey
	relinkQueryDraft          string
	relinkFocus               bool
	smartDraft                smartEditorDraft
	sidebarPlaylistsCollapsed bool
	sidebarSmartCollapsed     bool
	sidebarQuickPlaylistOpen  bool
	sidebarQuickPlaylistName  string
	selectedAlbumKey          string
	selectedArtistKey         string
	nowPlayingTab             string
	npPlaylistPickerOpen      bool
	npPickerTrackKey          domain.TrackKey
	npNewPlaylistName         string
	vinylAngleDeg             float64
	vinylVelDeg               float64
	vinylLastFrame            time.Time
	vinylTrackKey             domain.TrackKey
	playhead                  smoothPlayhead
	lyricScrollTrack          domain.TrackKey
	lyricScrollLine           int
	npWasOpen                 bool
	fluid                     fluidState
	fluidVals                 *shader.Values
	cmdQuery                  string
	cmdSelected               int
	cmdWasOpen                bool
	cmdInputHandle            mygoui.Handle
	cmdFocus                  bool
	cmdScrollPending          bool
	confirmActionKey          string
	confirmActionUntil        time.Time
	// hoverTrackKey is the track row under the pointer in the frame being built.
	// Hovering arms at most one delayed stream prepare per row instead of one per frame.
	hoverTrackKey domain.TrackKey
	hoverSeen     bool
}

// NewShell wires snapshot lookup, action dispatch, and optional media lookup for the main window shell.
func NewShell(snapshot func() domain.Snapshot, dispatch func(domain.Action), media WallpaperMediaProvider) *Shell {
	_ = ensureDisplayFonts()
	return &Shell{
		snapshot:        snapshot,
		dispatch:        dispatch,
		media:           media,
		librarySelected: -1,
		navDir:          1,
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

// noteTrackHover reports that a track row is under the pointer in this frame. Only a
// change of row dispatches an action; the host waits 250 ms before resolving the stream,
// so merely passing the pointer over the list costs no network work.
func (s *Shell) noteTrackHover(track domain.Track) {
	s.hoverSeen = true
	if track.Key == "" || track.Key == s.hoverTrackKey {
		return
	}
	s.hoverTrackKey = track.Key
	cp := track
	s.dispatch(domain.Action{Kind: domain.ActionPrepareTrack, Track: &cp})
}

// settleTrackHover cancels a pending prepare once the pointer leaves every track row.
func (s *Shell) settleTrackHover() {
	if s.hoverSeen || s.hoverTrackKey == "" {
		return
	}
	s.hoverTrackKey = ""
	s.dispatch(domain.Action{Kind: domain.ActionCancelTrackPrepare})
}

func (s *Shell) themeResolver() ThemeResolver {
	if tr, ok := s.media.(ThemeResolver); ok {
		return tr
	}
	return nil
}

// View builds one pure immediate-mode frame of the MusicForEV window.
func (s *Shell) View(c *mygoui.Context) {
	snap := s.snapshot()
	s.collectionArt.begin()
	s.collection.begin(snap.Discover)
	// Track-row hover is only meaningful for the frame being built; settleTrackHover
	// at the end cancels the pending prepare once nothing is hovered any more.
	s.hoverSeen = false
	tok := resolveTokens(s.themeResolver(), snap.Settings, snap.SystemDark)
	applyUITheme(c, tok)

	reduced := snap.Settings.ReducedMotion || c.Preferences().ReduceMotion
	mp := newMotionProfile(reduced)
	dir := s.updateNavDirection(snap.Section)
	s.syncWallpaperSliders(snap.Settings.Wallpaper)
	s.syncPlaybackSliders(snap)

	activeWPID, wpMedia := s.resolveActiveWallpaper(tok, snap)
	hasWallpaper := wpMedia.Ready()
	mainFluid := snap.Settings.FluidInMainWindow && !hasWallpaper
	pal := resolvePalette(tok, hasWallpaper, c.Vibrancy())
	if mainFluid {
		pal.paneBg = tok.Colors.WindowBg.WithAlpha(0.16)
		pal.sidebarBg = tok.Colors.SidebarBg.WithAlpha(0.68)
		pal.playerBarBg = tok.Colors.PlayerBarBg.WithAlpha(0.68)
	}

	if c.Vibrancy() && !hasWallpaper && !mainFluid {
		c.Root().Background(mygoui.Transparent)
	} else {
		c.Root().Background(toColor(tok.Colors.WindowBg))
	}

	c.OnWindowShortcut(mygoui.Ctrl, mygoui.KeyComma, func() {
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSettings})
	})
	c.OnWindowShortcut(mygoui.Ctrl, mygoui.KeyK, func() {
		s.dispatch(domain.Action{Kind: domain.ActionToggleCommandPalette})
	})
	c.OnWindowShortcut(0, mygoui.KeyF11, func() {
		s.dispatch(domain.Action{Kind: domain.ActionToggleFullscreen})
	})
	if snap.CommandPaletteOpen {
		c.OnWindowShortcut(0, mygoui.KeyEscape, func() {
			s.cmdQuery = ""
			s.cmdSelected = 0
			s.cmdFocus = false
			s.dispatch(domain.Action{Kind: domain.ActionSetCommandPaletteOpen, BoolValue: false})
		})
	} else if snap.NowPlayingOpen {
		c.OnWindowShortcut(0, mygoui.KeyEscape, func() {
			// The playlist picker is an inner layer: Escape dismisses it first instead of
			// tearing down the whole Now Playing page.
			if s.npPlaylistPickerOpen {
				s.npPlaylistPickerOpen = false
				s.npNewPlaylistName = ""
				return
			}
			s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingOpen, BoolValue: false})
		})
	} else if snap.Relink != nil {
		c.OnWindowShortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionCloseRelink})
		})
	} else if snap.QueueOpen {
		c.OnWindowShortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionSetQueueDrawerOpen, BoolValue: false})
		})
	} else if snap.Discover.Collection != nil || snap.Discover.CollectionReq != nil {
		c.OnWindowShortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionCloseCollection})
		})
		if snap.Discover.Collection != nil && s.collection.tab != collectionAlbums {
			c.OnWindowShortcut(mygoui.Ctrl, mygoui.KeyF, func() {
				s.collection.scroll.Y = 0
				s.collectionSearch.SelectAll()
			})
		}
	} else if snap.Fullscreen {
		c.OnWindowShortcut(0, mygoui.KeyEscape, func() {
			s.dispatch(domain.Action{Kind: domain.ActionSetFullscreen, BoolValue: false})
		})
	}

	rootBg := toColor(tok.Colors.WindowBg)
	if c.Vibrancy() && !hasWallpaper && !mainFluid {
		rootBg = mygoui.Transparent
	}

	shellRoot := mygoui.Box(c.Key("shell-root")).Fill().Clip().Background(rootBg).Transition(mp.surfaceColors)
	dragOver := shellRoot.FileDragOver()
	if dropped := shellRoot.DroppedFiles(); len(dropped) > 0 {
		s.dispatch(domain.Action{Kind: domain.ActionImportPluginPath, StringValue: dropped[0]})
	}
	shellRoot.Children(func() {
		if mainFluid {
			fluidAlpha := float32(0.42)
			if tok.IsDark() {
				fluidAlpha = 0.56
			}
			s.renderFluidBackdrop(c, "main-fluid-bg", tok, mp, snap, 0, fluidAlpha)
		}
		usePlaybackWallpaper := snap.NowPlayingOpen && hasWallpaper && snap.Settings.Wallpaper.ApplyToNowPlaying
		s.renderWallpaperBackdrop(c, tok, mp, snap.Settings.Wallpaper, activeWPID, wpMedia, usePlaybackWallpaper)

		// Full-height sidebar on the left; right stage owns both main content and the centered bottom player bar.
		// Full-window overlays (Now Playing, relink, command palette) must not leave
		// background controls reachable by pointer or Tab while they cover the app.
		modalOpen := snap.NowPlayingOpen || snap.CommandPaletteOpen || snap.Relink != nil
		// Hide rather than unmount the workspace so a translucent playback page
		// shows only its backdrop and the library keeps its scroll position.
		mygoui.Row(c.Key("workspace-body")).Fill().ZIndex(1).
			Hidden(snap.NowPlayingOpen).IgnoreInput(modalOpen).
			AlignItems(mygoui.Stretch).Children(func() {
			s.renderSidebar(c, tok, pal, mp, snap)
			if !pal.hasWallpaper {
				mygoui.Box(c.Key("sidebar-divider")).
					Width(1).
					FillHeight().
					Background(toColor(pal.sidebarDivider)).
					Transition(mp.surfaceColors)
			}
			mygoui.Column(c.Key("right-stage")).Grow(1).MinWidth(0).FillHeight().AlignItems(mygoui.Stretch).Children(func() {
				s.renderMainPane(c, tok, pal, mp, dir, snap)
				s.renderPlayerBar(c, tok, pal, mp, snap)
			})
		})

		if snap.QueueOpen {
			s.renderQueueDrawer(c, tok, pal, mp, snap)
		} else {
			s.queueTool = ""
		}

		if snap.NowPlayingOpen {
			s.renderNowPlayingOverlay(c, tok, pal, mp, snap, usePlaybackWallpaper)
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
			s.vinylLastFrame = time.Time{}
			if !mainFluid {
				s.fluid.pause()
			}
		}

		if snap.Relink != nil {
			s.renderRelinkOverlay(c, tok, pal, mp, *snap.Relink)
		} else {
			// Forget the previous relink target so reopening the same track starts from
			// the host-provided query instead of a stale draft from last time.
			s.relinkQueryKey = ""
			s.relinkFocus = false
		}

		if snap.CommandPaletteOpen {
			s.renderCommandPalette(c, tok, pal, mp, snap)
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

		s.renderPlaybackFeedback(c, tok, pal, mp, snap)
		if dragOver {
			s.renderFileDropOverlay(c, tok, pal)
		}
	})
	if !snap.NowPlayingOpen {
		s.syncCollectionArtwork(snap)
	}
	s.settleTrackHover()
}

func (s *Shell) renderFileDropOverlay(c *mygoui.Context, tok theme.Tokens, pal uiPalette) {
	scrim := theme.Color{R: 16, G: 16, B: 20, A: 0.42}
	if tok.IsDark() {
		scrim = theme.Color{R: 0, G: 0, B: 0, A: 0.58}
	}
	mygoui.Box(c.Key("file-drop-overlay")).
		Absolute().
		Top(0).
		Right(0).
		Bottom(0).
		Left(0).
		ZIndex(26).
		IgnoreInput(true).
		Background(toColor(scrim)).
		Center().
		Children(func() {
			mygoui.Column(c.Key("file-drop-card")).
				Width(420).
				Padding(28, 32, 28, 32).
				Gap(10).
				Radius(tok.Metrics.RadiusLG).
				Background(toColor(tok.Colors.OverlayCardBg.WithAlpha(0.96))).
				Border(2, toColor(pal.accent)).
				Center().
				Children(func() {
					mygoui.Icon(c, iconPuzzle).Width(32).Height(32).TextColor(toColor(pal.accent))
					mygoui.Text(c, "松开以预览并导入插件").
						FontSize(18).
						FontWeight(600).
						TextColor(toColor(pal.textPrimary))
					mygoui.Text(c, "支持 ZIP 压缩包或插件文件夹，导入前会显示插件需要的权限。").
						FontSize(tok.Metrics.FontSM).
						TextColor(toColor(pal.textSecondary)).
						TextAlign(mygoui.Center).
						LineHeight(1.55)
				})
		})
}

func (s *Shell) renderSidebar(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	bar := c.TitleBar()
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

	side := mygoui.Column(c.Key("sidebar")).
		Width(tok.Metrics.SidebarWidth).
		Shrink(0).
		FillHeight().
		Gap(10).
		Background(toColor(pal.sidebarBg)).
		Transition(mp.surfaceColors).
		Padding(topPad, 12, 14, 12).
		IgnoreInput(snap.QueueOpen)
	side.Children(func() {
		// Compact gothic MusicForEV brand crest acting as a seamless drag strip.
		mygoui.Row(c.Key("brand-header")).
			FillWidth().
			Padding(0, 8, 2, 10).
			AlignItems(mygoui.Center).
			DragWindow().
			Children(func() {
				brand := mygoui.Text(c, domain.AppName).
					Font(tok.Fonts.Display).
					FontSize(tok.Metrics.FontBrand).
					FontWeight(400).
					LetterSpacing(0.4).
					NoWrap()
				brand.TextColor(brand.AnimateColor("fg", toColor(pal.textPrimary), mp.surfaceColor))
				applyBackdropTextShadow(brand, pal, 8)
				mygoui.Spacer(c)
				if snap.Storage.Portable {
					mygoui.Text(c, "便携模式").
						FontSize(10.5).
						TextColor(toColor(pal.textMuted)).
						NoWrap()
				}
				s.renderSVGIconButton(c, tok, pal, mp, "sidebar-cmd-palette", iconCommand, "打开命令面板 (Ctrl+K)", 30, 14, snap.CommandPaletteOpen, func() {
					s.dispatch(domain.Action{Kind: domain.ActionToggleCommandPalette})
				})
			})

		mygoui.Scroll(c.Key("sidebar-scroll")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			mygoui.Column(c.Key("sidebar-nav-list")).FillWidth().Gap(2).Children(func() {
				for _, item := range primaryNavItems {
					s.renderNavItem(c, tok, pal, mp, item, snap.Section == item.section)
				}

				// Collapsible "我的歌单" section with inline quick-create "+".
				s.renderSidebarSectionHead(c, tok, pal, mp, "playlists", "我的歌单", s.sidebarPlaylistsCollapsed,
					func() { s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlaylists}) },
					func() { s.sidebarPlaylistsCollapsed = !s.sidebarPlaylistsCollapsed },
					func() {
						s.sidebarPlaylistsCollapsed = false
						s.sidebarQuickPlaylistOpen = !s.sidebarQuickPlaylistOpen
					},
					"新建歌单",
				)
				if s.sidebarQuickPlaylistOpen && !s.sidebarPlaylistsCollapsed {
					mygoui.Row(c.Key("sidebar-quick-pl-row")).FillWidth().Padding(2, 4, 6, 8).Gap(6).AlignItems(mygoui.Center).Children(func() {
						mygoui.TextInput(c.Key("sidebar-quick-pl-input"), &s.sidebarQuickPlaylistName).
							Grow(1).
							MinWidth(0).
							Placeholder("新歌单名，回车创建").
							Label("快速新建歌单名称").
							OnSubmit(submitQuickPlaylist)
					})
				}
				if !s.sidebarPlaylistsCollapsed {
					for _, pl := range snap.Playlists.Items {
						item := pl
						active := snap.Section == domain.NavPlaylists && snap.Playlists.SelectedID == item.Playlist.ID
						s.renderSidebarPlaylistItem(c, tok, pal, mp, fmt.Sprintf("side-pl-%d", item.Playlist.ID), item, active, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSelectPlaylist, Int64Value: item.Playlist.ID})
							s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlaylists})
						})
					}
				}

				// Collapsible "智能歌单" section listing presets & saved dynamic rules.
				s.renderSidebarSectionHead(c, tok, pal, mp, "smart", "智能歌单", s.sidebarSmartCollapsed,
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
						s.renderSidebarSubItem(c, tok, pal, mp, fmt.Sprintf("side-sp-%d", item.ID), iconSparkles, item.Name, "智能歌单 "+item.Name, active, func() {
							s.smartDraft.loadSaved(item)
							s.dispatch(domain.Action{Kind: domain.ActionSelectSmartPlaylist, Int64Value: item.ID})
							s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSmartPlaylists})
						})
					}
				}
			})
		})

		// Pinned system entries resting quietly at the bottom of the full-height sidebar.
		mygoui.Column(c.Key("sidebar-footer")).Shrink(0).FillWidth().Gap(2).Padding(6, 0, 0, 0).Children(func() {
			if !pal.hasWallpaper {
				mygoui.Box(c).FillWidth().Height(1).Margin(0, 6, 6, 6).Background(toColor(pal.divider))
			}
			for _, item := range footerNavItems {
				s.renderNavItem(c, tok, pal, mp, item, snap.Section == item.section)
			}
		})
	})
}

func (s *Shell) renderSidebarSectionHead(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, id, title string, collapsed bool, onOpen, onToggle, onAdd func(), addLabel string) {
	mygoui.Row(c.Key("side-sec-"+id)).
		FillWidth().
		Padding(16, 4, 4, 10).
		Gap(2).
		AlignItems(mygoui.Center).
		Children(func() {
			link := mygoui.Box(c.Key("side-sec-open-"+id)).
				Grow(1).
				MinWidth(0).
				Padding(2, 0, 2, 0).
				Cursor(mygoui.CursorPointer).
				Role(mygoui.RoleButton).
				Label(title).
				Focusable()
			fg := pal.textMuted
			if link.Hovered() {
				fg = pal.textPrimary
			}
			link.OnClick(onOpen)
			link.Children(func() {
				t := mygoui.Text(c, title).FontSize(tok.Metrics.FontXS).FontWeight(500).TextColor(toColor(fg)).NoWrap()
				applyBackdropTextShadow(t, pal, 4)
			})

			chev := iconChevronDown
			if collapsed {
				chev = iconChevronRight
			}
			s.renderTinySidebarIconBtn(c, pal, mp, "side-sec-toggle-"+id, chev, "折叠或展开"+title, onToggle)
			s.renderTinySidebarIconBtn(c, pal, mp, "side-sec-add-"+id, iconPlus, addLabel, onAdd)
		})
}

func (s *Shell) renderTinySidebarIconBtn(c *mygoui.Context, pal uiPalette, mp motionProfile, key string, ico *mygoui.SVG, label string, onClick func()) {
	btn := mygoui.Box(c.Key(key)).
		Width(24).
		Height(24).
		Radius(6).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable().
		Center()
	fg := pal.textMuted
	if btn.Pressed() {
		btn.Background(toColor(pal.surfaceActive))
		fg = pal.textPrimary
	} else if btn.Hovered() {
		btn.Background(toColor(pal.surfaceHover))
		fg = pal.textPrimary
	}
	btn.Transition(mp.hoverColors).OnClick(onClick)
	btn.Children(func() {
		mygoui.Icon(c, ico).Width(13).Height(13).TextColor(toColor(fg))
	})
}

func (s *Shell) renderSidebarSubItem(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key string, ico *mygoui.SVG, title, label string, active bool, onClick func()) {
	row := mygoui.Row(c.Key(key)).
		FillWidth().
		Height(32).
		Padding(0, 10, 0, 12).
		Gap(9).
		AlignItems(mygoui.Center).
		Radius(tok.Metrics.RadiusSM).
		ClipX().
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	bg := mygoui.Transparent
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
	} else if row.Hovered() {
		bg = toColor(pal.surfaceHover)
		fg = pal.textPrimary
		iconCol = pal.textPrimary
	}
	row.Background(bg).Transition(mp.hoverColors).OnClick(onClick)
	row.Children(func() {
		mygoui.Icon(c, ico).Shrink(0).Width(14).Height(14).TextColor(toColor(iconCol))
		t := mygoui.Text(c, title).Grow(1).Shrink(1).MinWidth(0).FillWidth().SingleLine().FontSize(tok.Metrics.FontSM).FontWeight(weight).TextColor(toColor(fg))
		applyBackdropTextShadow(t, pal, 5)
	})
}

// renderSidebarPlaylistItem is the playlist variant of renderSidebarSubItem:
// it shows the playlist's first available artwork as a compact rounded tile,
// falling back to the standard disc glyph when no cover is cached yet.
func (s *Shell) renderSidebarPlaylistItem(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key string, item domain.PlaylistSummary, active bool, onClick func()) {
	title, coverRef := item.Playlist.Name, item.CoverRef
	label := "歌单 " + title
	row := mygoui.Row(c.Key(key)).
		FillWidth().
		Height(32).
		Padding(0, 10, 0, 12).
		Gap(9).
		AlignItems(mygoui.Center).
		Radius(tok.Metrics.RadiusSM).
		ClipX().
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	bg := mygoui.Transparent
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
	} else if row.Hovered() {
		bg = toColor(pal.surfaceHover)
		fg = pal.textPrimary
	}
	if coverRef != "" && row.InViewMargin(tok.Metrics.SpaceXL) {
		s.collectionArt.sidebar = append(s.collectionArt.sidebar, domain.Track{SourceID: item.CoverSourceID, CoverRef: coverRef})
	}
	row.Background(bg).Transition(mp.hoverColors).OnClick(onClick)
	row.Children(func() {
		s.renderCoverThumb(c, key+"-cover", tok, pal, coverRef, 20)
		t := mygoui.Text(c, title).Grow(1).Shrink(1).MinWidth(0).FillWidth().SingleLine().FontSize(tok.Metrics.FontSM).FontWeight(weight).TextColor(toColor(fg))
		applyBackdropTextShadow(t, pal, 5)
	})
}

func (s *Shell) renderNavItem(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, item navItemSpec, active bool) {
	section := item.section
	keySuffix := string(section)
	row := mygoui.Row(c.Key("nav-"+keySuffix)).
		FillWidth().
		Height(36).
		Padding(0, 10, 0, 10).
		Gap(11).
		AlignItems(mygoui.Center).
		Radius(tok.Metrics.RadiusSM).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(item.label).
		Focusable()

	hoverBg := mygoui.Transparent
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
	} else if row.Hovered() {
		hoverBg = toColor(pal.surfaceHover)
		textColor = pal.textPrimary
		iconColor = pal.textPrimary
	}
	row.Background(hoverBg).Transition(mp.hoverColors)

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
			mygoui.Box(c.Key("nav-bg-" + keySuffix)).
				Absolute().
				Top(0).
				Right(0).
				Bottom(0).
				Left(0).
				ZIndex(-1).
				IgnoreInput(true).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(pillCol)).
				Transition(mp.navBgTransition())
		}
		ico := mygoui.Icon(c.Key("nav-ico-"+keySuffix), item.icon).Shrink(0).Width(17).Height(17)
		ico.TextColor(ico.AnimateColor("fg", toColor(iconColor), mp.hoverColor))
		label := mygoui.Text(c.Key("nav-label-"+keySuffix), item.label).
			FontSize(tok.Metrics.FontBody).
			FontWeight(fontWeight)
		label.TextColor(label.AnimateColor("fg", toColor(textColor), mp.hoverColor))
	})
}

func (s *Shell) renderMainPane(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, dir float32, snap domain.Snapshot) {
	bar := c.TitleBar()
	w, _ := c.Size()
	inset := tok.Metrics.PageInset(w)
	barHeight := max(bar.Height, tok.Metrics.TitleBarMinHeight)
	rightInset := bar.Right + tok.Metrics.SpaceMD
	eyebrowTr, eyebrowExit := mp.eyebrowTransition(dir)
	pageTr, pageExit := mp.pageTransition(dir)

	mygoui.Column(c.Key("main-pane")).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Background(toColor(pal.paneBg)).
		Transition(mp.surfaceColors).
		AlignItems(mygoui.Stretch).
		IgnoreInput(snap.QueueOpen).
		Children(func() {
			// Seamless drag region aligned beside the native hidden-titlebar window controls.
			mygoui.Row(c.Key("titlebar-drag")).
				FillWidth().
				Height(barHeight).
				Padding(0, rightInset, 0, inset).
				AlignItems(mygoui.Center).
				DragWindow().
				Children(func() {
					mygoui.Box(c.Key("eyebrow-stage")).
						Grow(1).
						Height(30).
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
									eyebrow := mygoui.Text(c, meta.displayHeader).
										Font(tok.Fonts.Editorial).
										FontSize(tok.Metrics.FontEyebrow).
										FontWeight(400).
										LetterSpacing(0.6).
										NoWrap().
										TextColor(toColor(pal.textMuted))
									applyBackdropTextShadow(eyebrow, pal, 7)
								})
						})
				})

			if snap.StatusNotice != "" {
				s.renderNoticeBanner(c, tok, pal, mp, snap.StatusNotice)
			}

			s.renderUpdateReminder(c, tok, pal, mp, snap, inset)

			mygoui.Box(c.Key("main-stage")).
				Grow(1).
				FillWidth().
				Clip().
				ChildExit(pageExit).
				Children(func() {
					if snap.Discover.Collection != nil || snap.Discover.CollectionReq != nil {
						mygoui.Scroll(c.Key("page-collection")).
							TrackScroll(&s.collection.scroll).
							Absolute().
							Fill().
							Transition(pageTr).
							Children(func() {
								mygoui.Column(c.Key("collection-page-wrap")).
									FillWidth().
									Padding(tok.Metrics.SpaceMD, inset, tok.Metrics.SpaceXL, inset).
									Children(func() {
										mygoui.Column(c.Key("collection-page-content")).
											FillWidth().
											MaxWidth(tok.Metrics.ContentMaxWidth).
											Gap(tok.Metrics.SpaceLG).
											Children(func() {
												if page := snap.Discover.Collection; page != nil {
													s.renderCollectionDetail(c, tok, pal, mp, snap, *page)
												} else {
													s.renderCollectionPending(c, tok, pal, mp, snap)
												}
											})
									})
							})
						return
					}
					if snap.Section == domain.NavSettings {
						mygoui.Column(c.Key("page-" + string(snap.Section))).Absolute().Fill().Transition(pageTr).Children(func() {
							s.renderSettingsPage(c, tok, pal, mp, snap)
						})
						return
					}
					if snap.Section == domain.NavLibrary {
						mygoui.Column(c.Key("page-" + string(snap.Section))).
							Absolute().
							Fill().
							Transition(pageTr).
							Children(func() {
								s.renderLibraryPage(c, tok, pal, mp, snap)
							})
						return
					}
					mygoui.Scroll(c.Key("page-" + string(snap.Section))).
						Absolute().
						Fill().
						Transition(pageTr).
						Children(func() {
							mygoui.Column(c.Key("main-content-wrap")).
								FillWidth().
								Padding(tok.Metrics.SpaceMD, inset, tok.Metrics.SpaceXL, inset).
								Children(func() {
									mygoui.Column(c.Key("main-content-" + string(snap.Section))).
										FillWidth().
										MaxWidth(tok.Metrics.ContentMaxWidth).
										Gap(tok.Metrics.SpaceLG).
										Children(func() {
											selfHeader := snap.Section == domain.NavHome ||
												snap.Section == domain.NavAlbums ||
												snap.Section == domain.NavArtists ||
												snap.Section == domain.NavFavorites ||
												snap.Section == domain.NavSmartPlaylists
											if !selfHeader {
												s.renderPageHeader(c, tok, pal, mp, sectionMeta[snap.Section])
											}
											switch snap.Section {
											case domain.NavHome:
												s.renderHomePage(c, tok, pal, mp, snap)
											case domain.NavAlbums:
												s.renderAlbumsPage(c, tok, pal, mp, snap)
											case domain.NavArtists:
												s.renderArtistsPage(c, tok, pal, mp, snap)
											case domain.NavFavorites:
												s.renderFavoritesPage(c, tok, pal, mp, snap)
											case domain.NavDiscover:
												s.renderDiscoverPage(c, tok, pal, mp, snap)
											case domain.NavSearch:
												s.renderSearchPage(c, tok, pal, mp, snap)
											case domain.NavPlaylists:
												s.renderPlaylistsPage(c, tok, pal, mp, snap)
											case domain.NavSmartPlaylists:
												s.renderSmartPlaylistsPage(c, tok, pal, mp, snap)
											case domain.NavTags:
												s.renderTagsPage(c, tok, pal, mp, snap)
											case domain.NavStats:
												s.renderStatsPage(c, tok, pal, mp, snap)
											case domain.NavPlugins:
												s.renderPluginsPage(c, tok, pal, mp, snap)
											default:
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
	m := tok.Metrics
	w, _ := c.Size()
	inset := m.PageInset(w)
	tab := s.settingsTab
	if tab == "" {
		tab = "外观"
	}
	mygoui.Row(c.Key("settings-tabs")).Shrink(0).FillWidth().Padding(m.SpaceSM, inset, m.SpaceSM, inset).Gap(m.SpaceXS).Wrap().Children(func() {
		for _, name := range []string{"外观", "播放", "音效", "歌词", "下载与缓存", "快捷键", "插件", "数据管理", "关于与更新"} {
			s.renderSegment(c, tok, pal, mp, "settings-"+name, name, "设置分类："+name, tab == name, func() {
				s.settingsTab = name
				s.confirmActionKey = ""
			})
		}
	})
	mygoui.Scroll(c.Key("settings-scroll-" + tab)).Grow(1).MinHeight(0).FillWidth().Children(func() {
		mygoui.Column(c.Key("settings-wrap")).FillWidth().Padding(m.SpaceXS, inset, m.SpaceLG, inset).Children(func() {
			mygoui.Column(c.Key("settings-sections")).FillWidth().MaxWidth(m.ContentMaxWidth).Gap(m.SpaceMD).Children(func() {
				s.renderSettingsSection(c, tok, pal, mp, snap, tab)
			})
		})
	})
}

func (s *Shell) renderSettingsSection(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, tab string) {
	m := tok.Metrics
	switch tab {
	case "外观":
		s.renderSettingsCard(c, tok, pal, mp, "settings-appearance", "外观与氛围", func() {
			s.renderSettingRow(c, tok, pal, "row-theme-mode", "主题与基调", "内置和纸浅色、墨韵深色、暖调黑胶与跟随系统；自定义主题放入主题目录后会自动刷新。", func() {
				mygoui.Column(c.Key("theme-preset-col")).Gap(8).AlignItems(mygoui.End).Children(func() {
					mygoui.Row(c.Key("theme-mode-group")).Gap(6).Wrap().Justify(mygoui.End).Children(func() {
						isWashi := tok.ID == domain.DefaultThemeID && snap.Settings.ThemeMode != domain.ThemeModeSystem
						isSumi := tok.ID == domain.DefaultDarkThemeID && snap.Settings.ThemeMode != domain.ThemeModeSystem
						isWarm := tok.ID == domain.WarmVinylThemeID
						isSys := snap.Settings.ThemeMode == domain.ThemeModeSystem && (snap.Settings.ThemeID == domain.DefaultThemeID || snap.Settings.ThemeID == domain.DefaultDarkThemeID || snap.Settings.ThemeID == "")
						s.renderChoiceChip(c, tok, pal, mp, "theme-mode", "mode-light", "和纸浅色", isWashi, func() {
							// Preset chips select the preset itself: going through
							// ActionSetThemeMode alone would keep a same-variant theme
							// (e.g. 暖调黑胶) instead of switching presets.
							s.dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.DefaultThemeID})
						})
						s.renderChoiceChip(c, tok, pal, mp, "theme-mode", "mode-dark", "墨韵深色", isSumi, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.DefaultDarkThemeID})
						})
						s.renderChoiceChip(c, tok, pal, mp, "theme-mode", "mode-warm-vinyl", "暖调黑胶", isWarm, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: domain.WarmVinylThemeID})
						})
						s.renderChoiceChip(c, tok, pal, mp, "theme-mode", "mode-system", "跟随系统", isSys, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: domain.ThemeModeSystem})
						})
						for _, th := range snap.Themes {
							if !th.Custom {
								continue
							}
							opt := th
							s.renderChoiceChip(c, tok, pal, mp, "theme-mode", "theme-"+opt.ID, opt.Name, tok.ID == opt.ID, func() {
								s.dispatch(domain.Action{Kind: domain.ActionSetThemeID, StringValue: opt.ID})
							})
						}
					})
					mygoui.Row(c.Key("theme-dir-actions")).Gap(6).Children(func() {
						s.renderGhostButton(c, tok, pal, mp, "btn-open-themes-dir", "打开主题目录", "打开用户主题目录", func() {
							s.dispatch(domain.Action{Kind: domain.ActionOpenThemesDir})
						})
						s.renderGhostButton(c, tok, pal, mp, "btn-reload-themes", "重载主题", "重新加载自定义主题", func() {
							s.dispatch(domain.Action{Kind: domain.ActionReloadThemes})
						})
					})
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			s.renderSettingRow(c, tok, pal, "row-np-skin", "正在播放皮肤", "切换黑胶唱盘、沉浸歌词或极简封面样式（播放页内也可按 F11 全屏）。", func() {
				mygoui.Row(c.Key("np-skin-group")).Gap(6).Children(func() {
					for _, sk := range NowPlayingSkinOptions() {
						opt := sk
						s.renderChoiceChip(c, tok, pal, mp, "settings-np-skin", "set-skin-"+opt.ID, opt.Label, snap.Settings.NowPlayingSkin == opt.ID, func() {
							s.dispatch(domain.Action{Kind: domain.ActionSetNowPlayingSkin, StringValue: opt.ID})
						})
					}
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			s.renderSettingRow(c, tok, pal, "row-cover-ambient", "封面动态取色", "根据当前封面自动调整背景色调，并保持文字清晰。", func() {
				lbl := "跟随主题"
				if snap.Settings.DynamicCoverColors {
					lbl = "动态取色"
				}
				next := !snap.Settings.DynamicCoverColors
				s.renderChoiceChip(c, tok, pal, mp, "", "toggle-cover-ambient", lbl, snap.Settings.DynamicCoverColors, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetDynamicCoverColors, BoolValue: next})
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			s.renderSettingRow(c, tok, pal, "row-fluid-main", "主窗口微弱流体背景", "默认仅在正在播放页显示动态背景，以减少资源占用。", func() {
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
			s.renderSettingRow(c, tok, pal, "row-reduced-motion", "减弱动态效果", "减少页面动画，只保留轻微的淡入淡出（跟随系统设置）。", func() {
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

	case "音效":
		s.renderSoundCard(c, tok, pal, mp, snap.Settings.Sound)
	case "播放":
		s.renderPlaybackSettingsCard(c, tok, pal, mp, snap)
	case "下载与缓存":
		s.renderDownloadSettingsCard(c, tok, pal, mp, snap)
		s.renderCacheSettingsCard(c, tok, pal, mp, snap)
	case "关于与更新":
		s.renderUpdateSettingsCard(c, tok, pal, mp, snap)
	case "插件":
		s.renderSettingsCard(c, tok, pal, mp, "plugin-settings", "音源与歌词插件", func() {
			s.renderSettingRow(c, tok, pal, "settings-plugin-link", fmt.Sprintf("已安装 %d 个插件", len(snap.Plugins)), "在插件管理中添加音源、调整插件权限或检查更新。", func() {
				s.renderChoiceChip(c, tok, pal, mp, "", "settings-open-plugins", "管理插件", false, func() { s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlugins}) })
			})
		})
	case "歌词":
		if len(filterPluginsByCap(snap.Plugins, domain.CapLyrics)) > 0 {
			s.renderSettingsCard(c, tok, pal, mp, "settings-lyrics-source", "歌词来源", func() { s.renderLyricsPriorityRow(c, tok, pal, mp, snap) })
		}
		s.renderSettingsCard(c, tok, pal, mp, "settings-lyrics-overlay", "桌面悬浮歌词", func() {
			s.renderSettingRow(c, tok, pal, "row-overlay-visible", "独立桌面悬浮歌词", "悬浮在桌面最上层的歌词窗口，按 Ctrl+Alt+L 可随时显示或隐藏。", func() {
				lbl := "已隐藏"
				if snap.Settings.LyricOverlayVisible {
					lbl = "已开启"
				}
				next := !snap.Settings.LyricOverlayVisible
				s.renderChoiceChip(c, tok, pal, mp, "", "toggle-overlay-visible", lbl, snap.Settings.LyricOverlayVisible, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayVisible, BoolValue: next})
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			s.renderSettingRow(c, tok, pal, "row-overlay-lock", "点击穿透锁定", "锁定后隐藏控制栏且鼠标完全穿透到底层应用；可通过全局快捷键 Ctrl+Alt+Shift+L 或系统托盘随时解锁。", func() {
				lbl := "可拖动交互"
				if snap.Settings.LyricOverlayLocked {
					lbl = "已锁定穿透"
				}
				next := !snap.Settings.LyricOverlayLocked
				s.renderChoiceChip(c, tok, pal, mp, "", "toggle-overlay-locked", lbl, snap.Settings.LyricOverlayLocked, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlayLocked, BoolValue: next})
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			s.renderSettingRow(c, tok, pal, "row-overlay-lines", "悬浮歌词排布", "默认横排双行（有译文显示原句+译文，无译文显示当前句+下一句预告）。", func() {
				mygoui.Row(c.Key("overlay-lines-group")).Gap(6).Children(func() {
					s.renderChoiceChip(c, tok, pal, mp, "overlay-lines", "ov-mode-two", "双行（译文/预告）", !snap.Settings.LyricOverlaySingleLine, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlaySingleLine, BoolValue: false})
					})
					s.renderChoiceChip(c, tok, pal, mp, "overlay-lines", "ov-mode-one", "单行极简", snap.Settings.LyricOverlaySingleLine, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetLyricOverlaySingleLine, BoolValue: true})
					})
				})
			})
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			s.renderSettingRow(c, tok, pal, "row-overlay-fontsize", "悬浮歌词字号", "调整桌面悬浮歌词主行字号（16–44 px），同时也可在未锁定的悬浮窗顶栏微调。", func() {
				sz := snap.Settings.LyricOverlayFontSize
				mygoui.Row(c.Key("overlay-fontsize-group")).Gap(6).AlignItems(mygoui.Center).Children(func() {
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
					s.renderChoiceChip(c, tok, pal, mp, "", "btn-ov-font-dec", "A−", false, fontDec)
					mygoui.Textf(c, "%d px", sz).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textPrimary)).Width(46).TextAlign(mygoui.Center).NoWrap()
					s.renderChoiceChip(c, tok, pal, mp, "", "btn-ov-font-inc", "A+", false, fontInc)
				})
			})
		})
	case "快捷键":
		s.renderSettingsCard(c, tok, pal, mp, "settings-shortcuts", "键盘快捷键", func() {
			for _, item := range [][2]string{{"打开命令面板", "Ctrl + K"}, {"打开设置", "Ctrl + ,"}, {"搜索合集中已加载的歌曲", "Ctrl + F"}, {"切换全屏", "F11"}, {"关闭当前浮层", "Esc"}, {"显示或隐藏桌面歌词", "Ctrl + Alt + L"}, {"锁定或解锁歌词穿透", "Ctrl + Alt + Shift + L"}} {
				mygoui.Row(c.Key(item[0])).FillWidth().AlignItems(mygoui.Center).Children(func() {
					mygoui.Text(c, item[0]).FontSize(m.FontBody).TextColor(toColor(pal.textPrimary))
					mygoui.Spacer(c)
					mygoui.Text(c, item[1]).FontSize(m.FontSM).FontWeight(500).TextColor(toColor(pal.textSecondary))
				})
			}
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-open-cmd-palette", "打开命令面板", false, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetCommandPaletteOpen, BoolValue: true})
			})
		})
	case "数据管理":
		s.renderSettingsCard(c, tok, pal, mp, "settings-backup", "数据备份与恢复", func() {
			s.renderSettingRow(c, tok, pal, "row-auto-backup", "自动备份", "每天及导入、安装更新前保存，保留最近 7 份。选择备份后合并恢复，不清空现有曲库。", func() {
				s.renderChoiceChip(c, tok, pal, mp, "", "restore-snapshot", "选择自动备份", false, func() { s.dispatch(domain.Action{Kind: domain.ActionRestoreBackup}) })
			})
			s.renderSettingRow(c, tok, pal, "row-library-backup", "曲库备份", "导出或导入曲目、红心、评分、备注、标签、歌单、智能歌单、歌词与听歌记录；备份不包含插件账号与密码。", func() {
				mygoui.Row(c.Key("backup-actions")).Gap(6).Children(func() {
					s.renderChoiceChip(c, tok, pal, mp, "", "btn-export-backup", "导出备份", false, func() {
						s.dispatch(domain.Action{Kind: domain.ActionExportBackup})
					})
					s.renderChoiceChip(c, tok, pal, mp, "", "btn-import-backup", "导入备份", false, func() {
						s.dispatch(domain.Action{Kind: domain.ActionImportBackup})
					})
				})
			})
		})

		s.renderSettingsCard(c, tok, pal, mp, "settings-storage", "存储路径", func() {
			modeText := "标准系统目录（便携版使用程序目录）"
			if snap.Storage.Portable {
				modeText = "便携模式（已启用）"
			}
			s.renderPathRow(c, tok, pal, "path-mode", "运行模式", modeText)
			s.renderPathRow(c, tok, pal, "path-data", "数据目录", snap.Storage.DataDir)
			s.renderPathRow(c, tok, pal, "path-db", "曲库数据", snap.Storage.DBPath)
			s.renderPathRow(c, tok, pal, "path-plugins", "插件目录", snap.Storage.PluginsDir)
			s.renderPathRow(c, tok, pal, "path-themes", "主题目录", snap.Storage.ThemesDir)
			s.renderPathRow(c, tok, pal, "path-wallpapers", "壁纸目录", snap.Storage.WallpapersDir)
			s.renderPathRow(c, tok, pal, "path-cache", "音频缓存", snap.Storage.CacheDir)
			s.renderPathRow(c, tok, pal, "path-download", "下载目录", snap.Storage.DownloadDir)
		})
	}
}

// Segments share a quiet, borderless treatment across navigation and player modes.
func (s *Shell) renderSegment(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key, text, label string, active bool, action func()) {
	m := tok.Metrics
	btn := mygoui.Box(c.Key(key)).Padding(m.SpaceXS, m.SpaceSM, m.SpaceXS, m.SpaceSM).Radius(m.RadiusSM).Cursor(mygoui.CursorPointer).Role(mygoui.RoleButton).Label(label).Focusable()
	fg, bg, weight := pal.textSecondary, theme.Color{}, 400
	switch {
	case btn.Pressed():
		fg, bg = pal.textPrimary, pal.surfaceActive
	case active:
		fg, bg, weight = pal.textPrimary, pal.accentSoft, 600
	case btn.Hovered():
		fg, bg = pal.textPrimary, pal.surfaceHover
	}
	btn.Background(toColor(bg)).Transition(mp.hoverColors).OnClick(action).Children(func() {
		mygoui.Text(c, text).NoWrap().FontSize(m.FontSM).FontWeight(weight).TextColor(toColor(fg))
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
			FontSize(tok.Metrics.FontHeading).
			FontWeight(600).
			TextColor(toColor(pal.textPrimary))
		body()
	})
}

func (s *Shell) renderSettingRow(c *mygoui.Context, tok theme.Tokens, pal uiPalette, key, title, desc string, control func()) {
	w, _ := c.Size()
	stacked := tok.Metrics.NarrowPane(w)
	var row mygoui.Element
	if stacked {
		row = mygoui.Column(c.Key(key)).Gap(tok.Metrics.SpaceSM).AlignItems(mygoui.Start)
	} else {
		row = mygoui.Row(c.Key(key)).Gap(tok.Metrics.SpaceMD).AlignItems(mygoui.Center)
	}
	row.FillWidth().Children(func() {
		copyCol := mygoui.Column(c.Key("description")).MinWidth(0).Gap(tok.Metrics.SpaceXS)
		if stacked {
			copyCol.FillWidth()
		} else {
			copyCol.Grow(1)
		}
		copyCol.Children(func() {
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
	if onClick == nil {
		chip.Disabled(true)
	}

	hovered := chip.Hovered()
	pressed := chip.Pressed()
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
	} else if pressed {
		baseBg = pal.surfaceActive
		textColor = pal.textPrimary
	} else if hovered {
		baseBg = pal.controlHoverBg
		textColor = pal.textPrimary
	}
	chip.Background(toColor(baseBg)).Border(1, toColor(baseBorder)).Transition(mp.hoverColors)
	applyButtonPose(chip, mp, hovered, pressed, mygoui.Pose{Scale: 1.02}, mygoui.Pose{Scale: 0.94})
	if onClick != nil {
		chip.OnClick(onClick)
	}
	chip.Children(func() {
		if selected && group != "" {
			mygoui.Box(c.Key("chip-active-"+key)).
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
	if onClick == nil {
		// A nil handler means the action is currently unavailable: render it
		// disabled instead of as a dead clickable control.
		btn.Disabled(true)
	}

	hovered := btn.Hovered()
	pressed := btn.Pressed()
	bg := mygoui.Transparent
	textColor := pal.textSecondary
	if pressed {
		bg = toColor(pal.surfaceActive)
		textColor = pal.textPrimary
	} else if hovered {
		bg = toColor(pal.controlHoverBg)
		textColor = pal.textPrimary
	}
	btn.Background(bg).Transition(mp.hoverColors)
	applyButtonPose(btn, mp, hovered, pressed, mygoui.Pose{Scale: 1.03}, mygoui.Pose{Scale: 0.94})
	btn.OnClick(onClick)
	btn.Children(func() {
		txt := mygoui.Text(c.Key("btn-label-"+key), text).FontSize(tok.Metrics.FontSM).NoWrap()
		txt.TextColor(txt.AnimateColor("fg", toColor(textColor), mp.hoverColor))
	})
	return btn
}
