package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

type albumGroup struct {
	key        string
	title      string
	artist     string
	coverIndex int
	totalDurMS int64
	tracks     []domain.Track
}

type artistGroup struct {
	key        string
	name       string
	coverIndex int
	albumCount int
	tracks     []domain.Track
}

func catalogTracks(snap domain.Snapshot) []domain.Track {
	if len(snap.LibraryAllTracks) > 0 {
		return snap.LibraryAllTracks
	}
	if snap.LibraryFilter.Active() {
		return nil
	}
	return snap.LibraryTracks
}

func groupLibraryAlbums(tracks []domain.Track) []albumGroup {
	byKey := make(map[string]*albumGroup)
	for _, tr := range tracks {
		title := strings.TrimSpace(tr.Album)
		if title == "" {
			title = "单曲 / 未分专辑"
		}
		artist := strings.TrimSpace(tr.AlbumArtist)
		if artist == "" {
			artist = strings.TrimSpace(tr.Artist)
		}
		if artist == "" {
			artist = "未知艺人"
		}
		key := strings.ToLower(title) + "\x00" + strings.ToLower(artist)
		g, ok := byKey[key]
		if !ok {
			g = &albumGroup{key: key, title: title, artist: artist}
			byKey[key] = g
		}
		if tr.CoverRef != "" && (len(g.tracks) == 0 || g.tracks[g.coverIndex].CoverRef == "") {
			g.coverIndex = len(g.tracks)
		}
		g.totalDurMS += tr.DurationMS
		g.tracks = append(g.tracks, tr)
	}
	out := make([]albumGroup, 0, len(byKey))
	for _, g := range byKey {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].title == "单曲 / 未分专辑" && out[j].title != "单曲 / 未分专辑" {
			return false
		}
		if out[j].title == "单曲 / 未分专辑" && out[i].title != "单曲 / 未分专辑" {
			return true
		}
		li, lj := strings.ToLower(out[i].title), strings.ToLower(out[j].title)
		if li != lj {
			return li < lj
		}
		return strings.ToLower(out[i].artist) < strings.ToLower(out[j].artist)
	})
	return out
}

func groupLibraryArtists(tracks []domain.Track) []artistGroup {
	byKey := make(map[string]*artistGroup)
	albumsSeen := make(map[string]map[string]bool)
	for _, tr := range tracks {
		name := strings.TrimSpace(tr.Artist)
		if name == "" {
			name = "未知艺人"
		}
		key := strings.ToLower(name)
		g, ok := byKey[key]
		if !ok {
			g = &artistGroup{key: key, name: name}
			byKey[key] = g
			albumsSeen[key] = map[string]bool{}
		}
		if tr.CoverRef != "" && (len(g.tracks) == 0 || g.tracks[g.coverIndex].CoverRef == "") {
			g.coverIndex = len(g.tracks)
		}
		alb := strings.ToLower(strings.TrimSpace(tr.Album))
		if alb != "" && !albumsSeen[key][alb] {
			albumsSeen[key][alb] = true
			g.albumCount++
		}
		g.tracks = append(g.tracks, tr)
	}
	out := make([]artistGroup, 0, len(byKey))
	for _, g := range byKey {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].name == "未知艺人" && out[j].name != "未知艺人" {
			return false
		}
		if out[j].name == "未知艺人" && out[i].name != "未知艺人" {
			return true
		}
		return strings.ToLower(out[i].name) < strings.ToLower(out[j].name)
	})
	return out
}

func greetingForTime(now time.Time) (dateCN, dayEN, greeting string) {
	weekdaysCN := [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	dateCN = fmt.Sprintf("%d月%d日 %s", int(now.Month()), now.Day(), weekdaysCN[now.Weekday()])
	dayEN = now.Format("Monday")
	h := now.Hour()
	switch {
	case h < 5:
		greeting = "夜深了"
	case h < 12:
		greeting = "早上好"
	case h < 14:
		greeting = "中午好"
	case h < 18:
		greeting = "下午好"
	default:
		greeting = "晚上好"
	}
	return dateCN, dayEN, greeting
}

func firstRuneUpper(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "♪"
	}
	r, _ := utf8.DecodeRuneInString(trimmed)
	return strings.ToUpper(string(r))
}

func (s *Shell) renderAccentPillButton(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key string, ico *mygoui.SVG, text, label string, onClick func()) {
	btn := mygoui.Row(c.Key(key)).
		Padding(10, 22, 10, 20).
		Gap(7).
		AlignItems(mygoui.Center).
		Justify(mygoui.Center).
		Radius(tok.Metrics.RadiusPill).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()
	hovered := btn.Hovered()
	pressed := btn.Pressed()
	bg := tok.Colors.Accent
	if pressed {
		bg = tok.Colors.AccentPressed
	} else if hovered {
		bg = tok.Colors.AccentHover
	}
	btn.Background(toColor(bg)).
		Shadow(0, 6, 18, 0, toColor(tok.Colors.Accent.WithAlpha(0.24))).
		Transition(mp.hoverColors).
		OnClick(onClick)
	applyButtonPose(btn, mp, hovered, pressed, mygoui.Pose{Y: -1, Scale: 1.025}, mygoui.Pose{Scale: 0.96})
	btn.Children(func() {
		fg := toColor(pal.textOnAccent)
		if ico != nil {
			mygoui.Icon(c, ico).Width(15).Height(15).TextColor(fg)
		}
		mygoui.Text(c, text).FontSize(tok.Metrics.FontBody).FontWeight(500).TextColor(fg).NoWrap()
	})
}

// The first run offers two paths; only send users to Discover when a usable source exists.
func (s *Shell) renderEmptyLibraryHero(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	m := tok.Metrics
	w, h := c.Size()
	compact := h < 680 || snap.Section == domain.NavLibrary
	pad, gap, disc := m.SpaceXL, m.SpaceMD, 2*m.SpaceXL
	if compact {
		pad, gap, disc = m.SpaceMD, m.SpaceSM, m.SpaceXL+m.SpaceMD
	}
	target := domain.NavPlugins
	for _, p := range snap.Plugins {
		if p.Loaded && (p.Manifest.HasCapability(domain.CapBrowse) || p.Manifest.HasCapability(domain.CapSearch)) {
			target = domain.NavDiscover
			break
		}
	}
	hero := mygoui.Column(c.Key("empty-library-hero")).FillWidth().Center().Gap(gap).Padding(pad, m.SpaceMD, pad, m.SpaceMD).Radius(m.RadiusLG).Background(toColor(pal.cardBg)).Border(1, toColor(pal.divider))
	if snap.Section != domain.NavLibrary {
		hero.MinHeight(min(h*0.61, w*0.54))
	}
	hero.Children(func() {
		mygoui.Box(c.Key("welcome-disc")).Width(disc).Height(disc).Radius(m.RadiusPill).Background(toColor(pal.accentSoft)).Center().Children(func() {
			mygoui.Icon(c, iconDisc).Width(disc / 2).Height(disc / 2).TextColor(toColor(pal.accent))
		})
		mygoui.Column(c.Key("welcome-copy")).Center().Gap(m.SpaceXS).Children(func() {
			mygoui.Text(c, "从第一首歌开始").FontSize(m.FontTitle).FontWeight(600).TextColor(toColor(pal.textPrimary))
			mygoui.Text(c, "选择音乐文件夹，自动整理歌曲、专辑和艺人。\n也可以接入在线音源，发现新的音乐。").FontSize(m.FontBody).LineHeight(1.6).TextAlign(mygoui.Center).TextColor(toColor(pal.textSecondary))
		})
		if snap.LibraryBusy {
			mygoui.Text(c.Key("welcome-scanning"), "正在扫描曲库，读取标签与封面…").FontSize(m.FontSM).TextColor(toColor(pal.accent))
			return
		}
		mygoui.Row(c.Key("welcome-actions")).Gap(m.SpaceSM).AlignItems(mygoui.Center).Justify(mygoui.Center).Wrap().Children(func() {
			s.renderAccentPillButton(c, tok, pal, mp, "hero-add-folder", iconFolder, "添加本地音乐", "添加本地音乐文件夹", func() { s.dispatch(domain.Action{Kind: domain.ActionAddLocalFolder}) })
			btn := mygoui.Row(c.Key("hero-online")).
				Padding(m.SpaceXS*1.5, m.SpaceMD, m.SpaceXS*1.5, m.SpaceMD).
				Gap(m.SpaceXS).AlignItems(mygoui.Center).
				Radius(m.RadiusPill).Border(1, toColor(pal.controlBorder)).
				Cursor(mygoui.CursorPointer).Role(mygoui.RoleButton).Label("探索在线音源").Focusable()
			bg := pal.controlBg
			if btn.Pressed() {
				bg = pal.surfaceActive
			} else if btn.Hovered() {
				bg = pal.controlHoverBg
			}
			btn.Background(toColor(bg)).Transition(mp.hoverColors).OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: target}) }).Children(func() {
				mygoui.Icon(c, iconCompass).Width(m.FontHeading).Height(m.FontHeading).TextColor(toColor(pal.accent))
				mygoui.Text(c, "探索在线音源").FontSize(m.FontBody).FontWeight(500).NoWrap().TextColor(toColor(pal.textPrimary))
			})
		})
		if !compact {
			mygoui.Text(c.Key("welcome-formats"), "MP3   ·   FLAC   ·   WAV   ·   Ogg   ·   M4A").Font(tok.Fonts.Editorial).FontSize(m.FontXS).TextColor(toColor(pal.textMuted))
		}
	})
}

func (s *Shell) renderHomePage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	tracks := catalogTracks(snap)
	if len(tracks) == 0 && snap.Playback.Current == nil {
		s.renderEmptyLibraryHero(c, tok, pal, mp, snap)
		return
	}

	now := time.Now()
	dateCN, dayEN, greeting := greetingForTime(now)
	view := s.catalog(snap)
	view.index(tracks, snap.TrackMeta)
	var albums []albumGroup
	if !snap.Settings.Home.HideAlbums {
		albums = view.albumGroups(tracks)
	}
	featured := albums
	if len(featured) > 8 {
		featured = featured[:8]
	}

	likedCount := len(view.liked)
	mygoui.Column(c.Key("home-root")).FillWidth().Gap(28).Children(func() {
		// Editorial date line + calm time-of-day greeting.
		mygoui.Column(c.Key("home-greeting")).FillWidth().Gap(4).Children(func() {
			mygoui.Row(c.Key("home-date-row")).Gap(8).AlignItems(mygoui.Center).Children(func() {
				dt := mygoui.Text(c, dateCN).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted)).NoWrap()
				applyBackdropTextShadow(dt, pal, 6)
				en := mygoui.Text(c, "· "+dayEN).Font(tok.Fonts.Editorial).Italic().FontSize(12.5).TextColor(toColor(pal.textMuted)).NoWrap()
				applyBackdropTextShadow(en, pal, 5)
				mygoui.Spacer(c)
				s.renderChoiceChip(c, tok, pal, mp, "", "home-edit", "定制首页", s.editHome, func() { s.editHome = !s.editHome })
			})
			gr := mygoui.Text(c, greeting).FontSize(32).FontWeight(700).TextColor(toColor(pal.textPrimary))
			applyBackdropTextShadow(gr, pal, 10)
		})

		if s.editHome {
			s.renderHomeOptions(c, tok, pal, mp, snap.Settings.Home)
		}
		s.renderHomeListening(c, tok, pal, mp, snap)
		s.renderHomeShortcuts(c, tok, pal, mp, snap, tracks, view, now)
		if len(tracks) == 0 {
			s.renderEmptyLibraryHero(c, tok, pal, mp, snap)
			return
		}
		// Primary 4-column borderless album cover wall (up to 2 rows on Home).
		if len(featured) > 0 {
			mygoui.Column(c.Key("home-albums-section")).FillWidth().Gap(14).Children(func() {
				mygoui.Row(c.Key("home-albums-head")).FillWidth().AlignItems(mygoui.Center).Children(func() {
					hd := mygoui.Text(c, "专辑").FontSize(tok.Metrics.FontHeading).FontWeight(600).TextColor(toColor(pal.textPrimary))
					applyBackdropTextShadow(hd, pal, 8)
					mygoui.Spacer(c)
					if len(albums) > 0 {
						s.renderGhostButton(c, tok, pal, mp, "home-albums-all", "查看全部", "查看全部专辑", func() {
							s.selectedAlbumKey = ""
							s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavAlbums})
						})
					}
				})
				s.renderAlbumGrid(c, tok, pal, mp, "home-alb", featured)
			})
		}

		if !snap.Settings.Home.HideDigest {
			mygoui.Column(c.Key("home-digest-section")).FillWidth().Gap(12).Children(func() {
				mygoui.Row(c.Key("home-digest-head")).FillWidth().AlignItems(mygoui.Center).Children(func() {
					hd := mygoui.Text(c, "听歌小记").FontSize(tok.Metrics.FontHeading).FontWeight(600).TextColor(toColor(pal.textPrimary))
					applyBackdropTextShadow(hd, pal, 8)
					mygoui.Spacer(c)
					s.renderGhostButton(c, tok, pal, mp, "home-goto-stats", "查看统计", "前往听歌统计", func() {
						s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavStats})
					})
				})
				card := s.newSurfaceCard(c.Key("home-digest-card"), tok, pal, mp)
				card.Children(func() {
					mygoui.Row(c.Key("home-digest-metrics")).FillWidth().Gap(24).Wrap().AlignItems(mygoui.Center).Children(func() {
						renderDigestMetric(c, tok, pal, statsWindowDigestLabel(snap.Stats.Window), formatStatsDuration(snap.Stats.TotalListenMS))
						renderDigestMetric(c, tok, pal, "已收录歌曲", fmt.Sprintf("%d 首", len(tracks)))
						renderDigestMetric(c, tok, pal, "红心收藏", fmt.Sprintf("%d 首", likedCount))
						renderDigestMetric(c, tok, pal, "个人标签", fmt.Sprintf("%d 个", len(snap.Tags.All)))
					})
					if len(snap.Tags.All) > 0 {
						topTags := append([]domain.TagWithCount(nil), snap.Tags.All...)
						sort.SliceStable(topTags, func(i, j int) bool {
							return topTags[i].TrackCount > topTags[j].TrackCount
						})
						if len(topTags) > 6 {
							topTags = topTags[:6]
						}
						mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
						mygoui.Row(c.Key("home-digest-tags")).FillWidth().Gap(6).Wrap().AlignItems(mygoui.Center).Children(func() {
							mygoui.Text(c, "常用标签").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
							for _, tg := range topTags {
								item := tg
								s.renderChoiceChip(c, tok, pal, mp, "", fmt.Sprintf("home-tag-%d", item.Tag.ID), "#"+item.Tag.Name, false, func() {
									s.dispatch(domain.Action{Kind: domain.ActionClearTagFilter})
									s.dispatch(domain.Action{Kind: domain.ActionCycleTagFilter, Int64Value: item.Tag.ID})
									s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavTags})
								})
							}
						})
					}
				})
			})

		}
		if !snap.Settings.Home.HideDiscover && len(snap.Discover.Page.Tracks) > 0 {
			preview := snap.Discover.Page.Tracks
			if len(preview) > 4 {
				preview = preview[:4]
			}
			mygoui.Column(c.Key("home-discover-section")).FillWidth().Gap(12).Children(func() {
				mygoui.Row(c.Key("home-discover-head")).FillWidth().AlignItems(mygoui.Center).Children(func() {
					hd := mygoui.Text(c, "来自插件的发现").FontSize(tok.Metrics.FontHeading).FontWeight(600).TextColor(toColor(pal.textPrimary))
					applyBackdropTextShadow(hd, pal, 8)
					mygoui.Text(c, "试听不自动入库").Padding(0, 0, 0, 10).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
					mygoui.Spacer(c)
					s.renderGhostButton(c, tok, pal, mp, "home-goto-discover", "进入发现", "前往发现页", func() {
						s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavDiscover})
					})
				})
				s.renderCatalogTrackList(c, tok, pal, mp, snap, "home-disc", preview, true)
			})
		}
	})
}

func renderDigestMetric(c *mygoui.Context, tok theme.Tokens, pal uiPalette, label, value string) {
	mygoui.Column(c).Gap(2).Children(func() {
		mygoui.Text(c, label).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).NoWrap()
		mygoui.Text(c, value).FontSize(18).FontWeight(600).TextColor(toColor(pal.textPrimary)).NoWrap()
	})
}

func (s *Shell) renderAlbumGrid(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, prefix string, albums []albumGroup) {
	const cols = 4
	mygoui.Column(c.Key(prefix + "-grid")).FillWidth().Gap(22).Children(func() {
		for start := 0; start < len(albums); start += cols {
			end := min(start+cols, len(albums))
			mygoui.Row(c.Key(fmt.Sprintf("%s-row-%d", prefix, start))).
				FillWidth().
				Gap(18).
				AlignItems(mygoui.Start).
				Children(func() {
					for i := start; i < end; i++ {
						alb := albums[i]
						s.renderAlbumCard(c, tok, pal, mp, fmt.Sprintf("%s-card-%d", prefix, i), alb)
					}
					for pad := end - start; pad < cols; pad++ {
						mygoui.Box(c).Grow(1).Shrink(1).MinWidth(0)
					}
				})
		}
	})
}

func (s *Shell) renderAlbumCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key string, alb albumGroup) {
	card := mygoui.Column(c.Key(key)).
		Grow(1).
		Shrink(1).
		MinWidth(0).
		Gap(8).
		AlignItems(mygoui.Stretch).
		Cursor(mygoui.CursorPointer).
		Role(mygoui.RoleButton).
		Label("打开专辑 " + alb.title).
		Focusable()
	hovered := card.Hovered()
	pressed := card.Pressed()
	card.OnClick(func() {
		s.selectedAlbumKey = alb.key
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavAlbums})
	})
	card.Children(func() {
		shadowColor := theme.Color{R: 20, G: 18, B: 14, A: 0.11}
		if tok.IsDark() {
			shadowColor = theme.Color{R: 0, G: 0, B: 0, A: 0.34}
		}
		art := mygoui.Box(c.Key(key+"-art")).
			FillWidth().
			AspectRatio(1).
			Radius(tok.Metrics.RadiusMD).
			Clip().
			Background(toColor(pal.artworkBg)).
			Border(1, toColor(pal.controlBorder)).
			Shadow(0, 6, 18, 0, toColor(shadowColor)).
			Center()
		if art.InViewMargin(tok.Metrics.SpaceXL) {
			s.collectionArt.add(alb.tracks[alb.coverIndex])
		}
		applyButtonPose(art, mp, hovered, pressed, mygoui.Pose{Y: -2, Scale: 1.018}, mygoui.Pose{Scale: 0.975})
		art.Children(func() {
			if img := s.coverImage(alb.tracks[alb.coverIndex].CoverRef); img != nil {
				mygoui.Image(c, img).Fill().Fit(mygoui.Cover)
			} else {
				mygoui.Icon(c, iconDisc).Width(36).Height(36).TextColor(toColor(pal.textMuted.WithAlpha(0.55)))
			}
		})

		mygoui.Column(c).FillWidth().ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
			t := mygoui.Text(c, alb.title).
				FillWidth().SingleLine().
				FontSize(tok.Metrics.FontSM).
				FontWeight(500).
				TextColor(toColor(pal.textPrimary))
			applyBackdropTextShadow(t, pal, 6)
			sub := mygoui.Text(c, alb.artist).
				FillWidth().SingleLine().
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted))
			applyBackdropTextShadow(sub, pal, 5)
		})
	})
}

func (s *Shell) renderAlbumsPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	tracks := catalogTracks(snap)
	if len(tracks) == 0 && snap.Playback.Current == nil {
		s.renderEmptyLibraryHero(c, tok, pal, mp, snap)
		return
	}
	albums := s.catalog(snap).albumGroups(tracks)
	if s.selectedAlbumKey != "" {
		for _, alb := range albums {
			if alb.key == s.selectedAlbumKey {
				s.renderAlbumDetail(c, tok, pal, mp, snap, alb)
				return
			}
		}
		s.selectedAlbumKey = ""
	}
	mygoui.Column(c.Key("albums-root")).FillWidth().Gap(18).Children(func() {
		s.renderPageHeader(c, tok, pal, mp, pageMeta{
			title:   "专辑",
			summary: fmt.Sprintf("共整理 %d 张专辑。", len(albums)),
		})
		s.renderAlbumGrid(c, tok, pal, mp, "albums-all", albums)
	})
}

func (s *Shell) renderAlbumDetail(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, alb albumGroup) {
	s.collectionArt.add(alb.tracks[alb.coverIndex])
	mygoui.Column(c.Key("album-detail-root")).FillWidth().Gap(22).Children(func() {
		mygoui.Row(c.Key("album-detail-back-row")).FillWidth().Children(func() {
			s.renderGhostButton(c, tok, pal, mp, "btn-album-back", "← 返回专辑", "返回专辑列表", func() {
				s.selectedAlbumKey = ""
			})
		})
		mygoui.Row(c.Key("album-detail-hero")).FillWidth().Gap(24).AlignItems(mygoui.End).Children(func() {
			art := mygoui.Box(c.Key("album-detail-cover")).
				Width(164).
				Height(164).
				Shrink(0).
				Radius(12).
				Clip().
				Background(toColor(pal.artworkBg)).
				Border(1, toColor(pal.controlBorder)).
				Shadow(0, 10, 28, 0, toColor(theme.Color{R: 18, G: 16, B: 12, A: 0.16})).
				Center()
			art.Children(func() {
				if img := s.coverImage(alb.tracks[alb.coverIndex].CoverRef); img != nil {
					mygoui.Image(c, img).Fill().Fit(mygoui.Cover)
				} else {
					mygoui.Icon(c, iconDisc).Width(48).Height(48).TextColor(toColor(pal.textMuted.WithAlpha(0.55)))
				}
			})
			mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
				t := mygoui.Text(c, alb.title).FontSize(26).FontWeight(700).TextColor(toColor(pal.textPrimary))
				applyBackdropTextShadow(t, pal, 10)
				sub := mygoui.Textf(c, "%s · %d 首 · %s", alb.artist, len(alb.tracks), formatStatsDuration(alb.totalDurMS)).
					FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary))
				applyBackdropTextShadow(sub, pal, 7)
				mygoui.Row(c.Key("album-detail-actions")).Padding(6, 0, 0, 0).Gap(10).AlignItems(mygoui.Center).Children(func() {
					list := alb.tracks
					s.renderAccentPillButton(c, tok, pal, mp, "btn-album-play-all", iconPlay, "播放全部", "播放专辑 "+alb.title, func() {
						s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: list, Index: 0, SecondaryText: "album"})
					})
				})
			})
		})
		s.renderCollectionTrackRows(c, tok, pal, mp, snap, "alb-tr", alb.tracks, "album", 0)
	})
}

func (s *Shell) renderArtistsPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	tracks := catalogTracks(snap)
	if len(tracks) == 0 && snap.Playback.Current == nil {
		s.renderEmptyLibraryHero(c, tok, pal, mp, snap)
		return
	}
	artists := s.catalog(snap).artistGroups(tracks)
	if s.selectedArtistKey != "" {
		for _, ar := range artists {
			if ar.key == s.selectedArtistKey {
				s.renderArtistDetail(c, tok, pal, mp, snap, ar)
				return
			}
		}
		s.selectedArtistKey = ""
	}
	const cols = 5
	mygoui.Column(c.Key("artists-root")).FillWidth().Gap(18).Children(func() {
		s.renderPageHeader(c, tok, pal, mp, pageMeta{
			title:   "歌手",
			summary: fmt.Sprintf("共收录 %d 位歌手。", len(artists)),
		})
		mygoui.Column(c.Key("artists-grid")).FillWidth().Gap(22).Children(func() {
			for start := 0; start < len(artists); start += cols {
				end := min(start+cols, len(artists))
				mygoui.Row(c.Key(fmt.Sprintf("artists-row-%d", start))).FillWidth().Gap(18).AlignItems(mygoui.Start).Children(func() {
					for i := start; i < end; i++ {
						ar := artists[i]
						key := fmt.Sprintf("artist-card-%d", i)
						card := mygoui.Column(c.Key(key)).
							Grow(1).Shrink(1).MinWidth(0).Gap(8).AlignItems(mygoui.Center).
							Cursor(mygoui.CursorPointer).Role(mygoui.RoleButton).Label("打开歌手 " + ar.name).Focusable()
						hovered := card.Hovered()
						pressed := card.Pressed()
						card.OnClick(func() {
							s.selectedArtistKey = ar.key
						})
						card.Children(func() {
							avatar := mygoui.Box(c.Key(key+"-avatar")).
								FillWidth().AspectRatio(1).Radius(tok.Metrics.RadiusPill).Clip().
								Background(toColor(pal.artworkBg)).
								Border(1, toColor(pal.controlBorder)).
								Shadow(0, 5, 16, 0, toColor(theme.Color{R: 20, G: 18, B: 14, A: 0.10})).
								Center()
							if avatar.InViewMargin(tok.Metrics.SpaceXL) {
								s.collectionArt.add(ar.tracks[ar.coverIndex])
							}
							applyButtonPose(avatar, mp, hovered, pressed, mygoui.Pose{Y: -2, Scale: 1.02}, mygoui.Pose{Scale: 0.97})
							avatar.Children(func() {
								if img := s.coverImage(ar.tracks[ar.coverIndex].CoverRef); img != nil {
									mygoui.Image(c, img).Fill().Fit(mygoui.Cover)
								} else {
									mygoui.Text(c, firstRuneUpper(ar.name)).
										Font(tok.Fonts.Editorial).
										FontSize(34).
										TextColor(toColor(pal.textMuted))
								}
							})
							mygoui.Column(c).FillWidth().ClipX().AlignItems(mygoui.Stretch).Gap(1).Children(func() {
								t := mygoui.Text(c, ar.name).FillWidth().SingleLine().TextAlign(mygoui.Center).FontSize(tok.Metrics.FontSM).FontWeight(500).TextColor(toColor(pal.textPrimary))
								applyBackdropTextShadow(t, pal, 6)
								sub := mygoui.Textf(c, "%d 首", len(ar.tracks)).FillWidth().SingleLine().TextAlign(mygoui.Center).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
								applyBackdropTextShadow(sub, pal, 5)
							})
						})
					}
					for pad := end - start; pad < cols; pad++ {
						mygoui.Box(c).Grow(1).Shrink(1).MinWidth(0)
					}
				})
			}
		})
	})
}

func (s *Shell) renderArtistDetail(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, ar artistGroup) {
	s.collectionArt.add(ar.tracks[ar.coverIndex])
	mygoui.Column(c.Key("artist-detail-root")).FillWidth().Gap(22).Children(func() {
		mygoui.Row(c.Key("artist-detail-back-row")).FillWidth().Children(func() {
			s.renderGhostButton(c, tok, pal, mp, "btn-artist-back", "← 返回歌手", "返回歌手列表", func() {
				s.selectedArtistKey = ""
			})
		})
		mygoui.Row(c.Key("artist-detail-hero")).FillWidth().Gap(22).AlignItems(mygoui.Center).Children(func() {
			avatar := mygoui.Box(c.Key("artist-detail-avatar")).
				Width(124).Height(124).Shrink(0).Radius(tok.Metrics.RadiusPill).Clip().
				Background(toColor(pal.artworkBg)).
				Border(1, toColor(pal.controlBorder)).
				Center()
			avatar.Children(func() {
				if img := s.coverImage(ar.tracks[ar.coverIndex].CoverRef); img != nil {
					mygoui.Image(c, img).Fill().Fit(mygoui.Cover)
				} else {
					mygoui.Text(c, firstRuneUpper(ar.name)).Font(tok.Fonts.Editorial).FontSize(42).TextColor(toColor(pal.textMuted))
				}
			})
			mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
				t := mygoui.Text(c, ar.name).FontSize(26).FontWeight(700).TextColor(toColor(pal.textPrimary))
				applyBackdropTextShadow(t, pal, 10)
				sub := mygoui.Textf(c, "%d 首歌曲 · %d 张专辑", len(ar.tracks), ar.albumCount).
					FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary))
				applyBackdropTextShadow(sub, pal, 7)
				mygoui.Row(c.Key("artist-detail-actions")).Padding(4, 0, 0, 0).Children(func() {
					list := ar.tracks
					s.renderAccentPillButton(c, tok, pal, mp, "btn-artist-play-all", iconPlay, "播放全部", "播放歌手 "+ar.name, func() {
						s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: list, Index: 0, SecondaryText: "artist"})
					})
				})
			})
		})
		s.renderCollectionTrackRows(c, tok, pal, mp, snap, "ar-tr", ar.tracks, "artist", 0)
	})
}

func (s *Shell) renderFavoritesPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	all := catalogTracks(snap)
	view := s.catalog(snap)
	view.index(all, snap.TrackMeta)
	favs, totalMS := view.liked, view.likedDuration
	mygoui.Column(c.Key("favorites-root")).FillWidth().Gap(18).Children(func() {
		mygoui.Row(c.Key("favorites-head")).FillWidth().AlignItems(mygoui.End).Gap(16).Children(func() {
			mygoui.Column(c).Grow(1).MinWidth(0).Children(func() {
				summary := "在曲库、发现或搜索页点亮 ♡，喜欢的歌都会收藏在这里。"
				if len(favs) > 0 {
					summary = fmt.Sprintf("共 %d 首红心收藏 · 总时长 %s。", len(favs), formatStatsDuration(totalMS))
				}
				s.renderPageHeader(c, tok, pal, mp, pageMeta{
					title:   "我喜欢的音乐",
					summary: summary,
				})
			})
			if len(favs) > 0 {
				list := favs
				s.renderAccentPillButton(c, tok, pal, mp, "btn-favs-play-all", iconPlay, "播放全部", "播放我喜欢的音乐", func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: list, Index: 0, SecondaryText: "favorites"})
				})
			}
		})
		if len(favs) == 0 {
			s.renderEmptyStateCard(c, tok, pal, mp, pageMeta{
				eyebrow: "FAVORITES",
				detail:  "还没有红心曲目。点击任意本地或在线曲目旁的 ♡ 即可自动收藏并加入曲库，不会因插件更新或卸载丢失。",
			})
			return
		}
		s.renderCollectionTrackRows(c, tok, pal, mp, snap, "fav-tr", favs, "favorites", 0)
	})
}

// Keep the current session intact: resuming must not replace the queue or
// reopen a paused decoder at position zero.
func (s *Shell) renderHomeListening(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	p := snap.Playback
	m := tok.Metrics
	if tr := p.Current; tr != nil {
		mygoui.Row(c.Key("home-resume")).FillWidth().AlignItems(mygoui.Center).Gap(m.SpaceMD).Padding(m.SpaceMD).Background(toColor(pal.cardBg)).Border(1, toColor(pal.divider)).Radius(m.RadiusLG).Children(func() {
			s.renderCoverThumb(c, "resume-cover", tok, pal, tr.CoverRef, m.SpaceXL+m.SpaceMD)
			mygoui.Column(c.Key("resume-details")).Grow(1).MinWidth(0).Gap(m.SpaceXS).Children(func() {
				mygoui.Text(c, "继续听 · "+trackDisplayTitle(*tr)).FillWidth().SingleLine().Ellipsis("…").FontWeight(600).FontSize(m.FontBody).TextColor(toColor(pal.textPrimary))
				detail := formatDurationMS(p.PositionMS) + " / " + formatDurationMS(p.DurationMS)
				if tr.Artist != "" {
					detail += "  ·  " + tr.Artist
				}
				mygoui.Text(c, detail).FillWidth().SingleLine().Ellipsis("…").FontSize(m.FontXS).TextColor(toColor(pal.textSecondary))
			})
			label := "继续播放"
			kind := domain.ActionTogglePlayPause
			if p.Status == domain.PlaybackPlaying || p.Status == domain.PlaybackLoading {
				label = "正在播放"
				kind = domain.ActionToggleNowPlaying
			} else if p.LoadError != "" {
				label = "重新尝试"
			} else if p.Status == domain.PlaybackStopped {
				label = "重新播放"
			}
			s.renderAccentPillButton(c, tok, pal, mp, "home-continue", nil, label, label, func() { s.dispatch(domain.Action{Kind: kind}) })
		})
	}
}
