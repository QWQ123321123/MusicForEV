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
	coverRef   string
	totalDurMS int64
	tracks     []domain.Track
}

type artistGroup struct {
	key        string
	name       string
	coverRef   string
	albumCount int
	tracks     []domain.Track
}

func catalogTracks(snap domain.Snapshot) []domain.Track {
	if len(snap.LibraryAllTracks) > 0 {
		return snap.LibraryAllTracks
	}
	f := snap.LibraryFilter
	filtered := f.LikedOnly || f.IncludeUnavailable || f.MinRating > 0 ||
		strings.TrimSpace(f.Query) != "" ||
		len(f.AllTagIDs) > 0 || len(f.AnyTagIDs) > 0 || len(f.ExcludeTagIDs) > 0
	if filtered {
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
		if g.coverRef == "" && tr.CoverRef != "" {
			g.coverRef = tr.CoverRef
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
		if g.coverRef == "" && tr.CoverRef != "" {
			g.coverRef = tr.CoverRef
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

// renderEmptyLibraryHero renders the quiet centered folder prompt inspired by MyGo Music when no tracks are indexed.
func (s *Shell) renderEmptyLibraryHero(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, busy bool) {
	mygoui.Column(c.Key("empty-library-hero")).
		Fill().
		MinHeight(460).
		Center().
		Gap(14).
		Padding(24, 32, 48, 32).
		Children(func() {
			badge := mygoui.Box(c.Key("empty-folder-badge")).
				Width(72).
				Height(72).
				Radius(18).
				Background(toColor(pal.controlBg)).
				Border(1, toColor(pal.controlBorder)).
				Center()
			if pal.hasWallpaper {
				badge.Shadow(0, 8, 24, 0, toColor(pal.cardShadow))
			}
			badge.Children(func() {
				mygoui.Icon(c, iconFolder).Width(30).Height(30).TextColor(toColor(pal.textMuted))
			})

			title := mygoui.Text(c, "添加音乐文件夹").
				FontSize(22).
				FontWeight(600).
				TextColor(toColor(pal.textPrimary))
			applyBackdropTextShadow(title, pal, 8)

			desc := mygoui.Text(c, "选择存放音乐的位置，歌曲会立即出现在这里：MP3、FLAC、Ogg、\nWAV 与 M4A 文件，连同标签、封面与歌词。").
				FontSize(tok.Metrics.FontSM).
				TextColor(toColor(pal.textMuted)).
				TextAlign(mygoui.Center).
				LineHeight(1.65)
			applyBackdropTextShadow(desc, pal, 6)

			ctaLabel := "添加音乐文件夹"
			if busy {
				ctaLabel = "正在扫描曲库…"
			}
			mygoui.Box(c).Padding(8, 0, 0, 0).Children(func() {
				s.renderAccentPillButton(c, tok, pal, mp, "hero-add-folder", iconPlus, ctaLabel, "添加本地音乐文件夹", func() {
					if !busy {
						s.dispatch(domain.Action{Kind: domain.ActionAddLocalFolder})
					}
				})
			})

			s.renderGhostButton(c, tok, pal, mp, "hero-goto-plugins", "或安装在线音源插件", "前往插件管理", func() {
				s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavPlugins})
			})
		})
}

func (s *Shell) renderHomePage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	tracks := catalogTracks(snap)
	if len(tracks) == 0 && !snap.LibraryBusy {
		s.renderEmptyLibraryHero(c, tok, pal, mp, false)
		return
	}

	dateCN, dayEN, greeting := greetingForTime(time.Now())
	albums := groupLibraryAlbums(tracks)
	featured := albums
	if len(featured) > 8 {
		featured = featured[:8]
	}

	likedCount := 0
	for _, m := range snap.TrackMeta {
		if m.InLibrary && m.Liked {
			likedCount++
		}
	}

	mygoui.Column(c.Key("home-root")).FillWidth().Gap(28).Children(func() {
		// Editorial date line + calm time-of-day greeting.
		mygoui.Column(c.Key("home-greeting")).FillWidth().Gap(4).Children(func() {
			mygoui.Row(c.Key("home-date-row")).Gap(8).AlignItems(mygoui.Center).Children(func() {
				dt := mygoui.Text(c, dateCN).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted)).NoWrap()
				applyBackdropTextShadow(dt, pal, 6)
				en := mygoui.Text(c, "· "+dayEN).Font(tok.Fonts.Editorial).Italic().FontSize(12.5).TextColor(toColor(pal.textMuted)).NoWrap()
				applyBackdropTextShadow(en, pal, 5)
			})
			gr := mygoui.Text(c, greeting).FontSize(32).FontWeight(700).TextColor(toColor(pal.textPrimary))
			applyBackdropTextShadow(gr, pal, 10)
		})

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

		// MusicForEV signature quiet listening digest strip (stats + tag shortcuts).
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

		// Conditional online plugin recommendations when a browse plugin has returned tracks.
		if len(snap.Discover.Page.Tracks) > 0 {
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
		art := mygoui.Box(c.Key(key + "-art")).
			FillWidth().
			AspectRatio(1).
			Radius(tok.Metrics.RadiusMD).
			Clip().
			Background(toColor(pal.artworkBg)).
			Border(1, toColor(pal.controlBorder)).
			Shadow(0, 6, 18, 0, toColor(shadowColor)).
			Center()
		applyButtonPose(art, mp, hovered, pressed, mygoui.Pose{Y: -2, Scale: 1.018}, mygoui.Pose{Scale: 0.975})
		art.Children(func() {
			if img := s.coverImage(alb.coverRef); img != nil {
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
	if len(tracks) == 0 && !snap.LibraryBusy {
		s.renderEmptyLibraryHero(c, tok, pal, mp, false)
		return
	}
	albums := groupLibraryAlbums(tracks)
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
				if img := s.coverImage(alb.coverRef); img != nil {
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
	if len(tracks) == 0 && !snap.LibraryBusy {
		s.renderEmptyLibraryHero(c, tok, pal, mp, false)
		return
	}
	artists := groupLibraryArtists(tracks)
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
							avatar := mygoui.Box(c.Key(key + "-avatar")).
								FillWidth().AspectRatio(1).Radius(tok.Metrics.RadiusPill).Clip().
								Background(toColor(pal.artworkBg)).
								Border(1, toColor(pal.controlBorder)).
								Shadow(0, 5, 16, 0, toColor(theme.Color{R: 20, G: 18, B: 14, A: 0.10})).
								Center()
							applyButtonPose(avatar, mp, hovered, pressed, mygoui.Pose{Y: -2, Scale: 1.02}, mygoui.Pose{Scale: 0.97})
							avatar.Children(func() {
								if img := s.coverImage(ar.coverRef); img != nil {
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
				if img := s.coverImage(ar.coverRef); img != nil {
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
	var favs []domain.Track
	var totalMS int64
	for _, tr := range all {
		if snap.TrackMeta[tr.Key].Liked {
			favs = append(favs, tr)
			totalMS += tr.DurationMS
		}
	}
	mygoui.Column(c.Key("favorites-root")).FillWidth().Gap(18).Children(func() {
		mygoui.Row(c.Key("favorites-head")).FillWidth().AlignItems(mygoui.End).Gap(16).Children(func() {
			mygoui.Column(c).Grow(1).MinWidth(0).Children(func() {
				summary := "在曲库、发现或搜索页点亮 ♡，喜欢的歌都会沉淀在这里。"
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
				detail:  "还没有红心曲目。点击任意本地或在线曲目旁的 ♡ 即可自动收藏并归档至个人曲库，不会因插件更新或卸载丢失。",
			})
			return
		}
		s.renderCollectionTrackRows(c, tok, pal, mp, snap, "fav-tr", favs, "favorites", 0)
	})
}
