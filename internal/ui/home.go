package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// A card needs only the cover owner and the positions in the immutable
// catalog, not a growing copy of every Track in both grouping indexes.
type trackGroup struct {
	rows  []int
	cover *domain.Track
}

func (g *trackGroup) add(tracks []domain.Track, i int) {
	if g.cover == nil || (g.cover.CoverRef == "" && tracks[i].CoverRef != "") {
		g.cover = &tracks[i]
	}
	g.rows = append(g.rows, i)
}

type albumGroup struct {
	key    string
	title  string
	artist string
	trackGroup
	totalDurMS int64
}

type artistGroup struct {
	key  string
	name string
	trackGroup
	albumCount int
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
	for i, tr := range tracks {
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
		g.add(tracks, i)
		g.totalDurMS += tr.DurationMS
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
		// The key already orders folded title, then folded artist.
		return out[i].key < out[j].key
	})
	return out
}

func groupLibraryArtists(tracks []domain.Track) []artistGroup {
	byKey := make(map[string]*artistGroup)
	albumsSeen := make(map[string]map[string]bool)
	for i, tr := range tracks {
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
		g.add(tracks, i)
		alb := strings.ToLower(strings.TrimSpace(tr.Album))
		if alb != "" && !albumsSeen[key][alb] {
			albumsSeen[key][alb] = true
			g.albumCount++
		}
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
		return out[i].key < out[j].key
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

func (s *Shell) renderAccentPillButton(tok theme.Tokens, pal uiPalette, mp motionProfile, key string, ico *mygoui.SVG, text, label string, onClick func()) {
	btn := mygoui.Row().Key(key).
		Style(style.Padding(10, 22, 10, 20), style.Gap(7), style.Align(style.Center), style.Justify(style.Center), style.Radius(tok.Metrics.RadiusPill), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleButton).
		Label(label).
		Focusable()

	bg := tok.Colors.Accent
	btn.Style(style.Hover(style.Background(toColor(tok.Colors.AccentHover))), style.Pressed(style.Background(toColor(tok.Colors.AccentPressed))))

	btn.Style(style.Background(toColor(bg))).
		Style(style.Shadow(style.BoxShadow{Y: 6, Blur: 18, Color: toColor(tok.Colors.Accent.WithAlpha(0.24))})).
		Style(mp.hoverColors.attr()).
		OnPress(s.controlPress).
		OnClick(onClick)
	applyButtonPose(btn, mp, false, pose{Y: -1, Scale: 1.025}, pose{Scale: 0.96})
	btn.Children(func() {
		fg := toColor(pal.textOnAccent)

		if ico != nil {
			mygoui.Icon(ico).Style(style.Width(15), style.Height(15), style.TextColor(fg))
		}

		mygoui.Text(text).Style(style.FontSize(tok.Metrics.FontBody), style.FontWeight(500), style.TextColor(fg), style.NoWrap(true))
	})
}

// The first run offers two paths; only send users to Discover when a usable source exists.
func (s *Shell) renderEmptyLibraryHero(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	m := tok.Metrics
	if snap.LibraryLoading {
		mygoui.Text("正在加载曲库…").Key("library-loading").Style(style.FontSize(m.FontBody), style.TextColor(toColor(pal.textSecondary)))
		return
	}

	w, h := windowSize()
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

	hero := mygoui.Column().Key("empty-library-hero").Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(gap), style.Padding(pad, m.SpaceMD, pad, m.SpaceMD), style.Radius(m.RadiusLG), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.divider)))
	if snap.Section != domain.NavLibrary {
		hero.Style(style.MinHeight(min(h*0.61, w*0.54)))
	}
	hero.Children(func() {
		mygoui.Box().Key("welcome-disc").Style(style.Width(disc), style.Height(disc), style.Radius(m.RadiusPill), style.Background(toColor(pal.accentSoft)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			mygoui.Icon(iconDisc).Style(style.Width(disc/2), style.Height(disc/2), style.TextColor(toColor(pal.accent)))
		})

		mygoui.Column().Key("welcome-copy").Style(style.Align(style.Center), style.Justify(style.Center), style.Gap(m.SpaceXS)).Children(func() {
			mygoui.Text("从第一首歌开始").Style(style.FontSize(m.FontTitle), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

			mygoui.Text("选择音乐文件夹，自动整理歌曲、专辑和艺人。\n也可以接入在线音源，发现新的音乐。").Style(style.FontSize(m.FontBody), style.LineHeight(1.6), style.TextAlign(style.Center), style.TextColor(toColor(pal.textSecondary)))
		})
		if snap.LibraryBusy {
			mygoui.Text("正在扫描曲库，读取标签与封面…").Key("welcome-scanning").Style(style.FontSize(m.FontSM), style.TextColor(toColor(pal.accent)))
			return
		}

		mygoui.Row().Key("welcome-actions").Style(style.Gap(m.SpaceSM), style.Align(style.Center), style.Justify(style.Center), style.Wrap(true)).Children(func() {
			s.renderAccentPillButton(tok, pal, mp, "hero-add-folder", iconFolder, "添加本地音乐", "添加本地音乐文件夹", func() { s.dispatch(domain.Action{Kind: domain.ActionAddLocalFolder}) })

			btn := mygoui.Row().Key("hero-online").
				Style(style.Padding(m.SpaceXS*1.5, m.SpaceMD, m.SpaceXS*1.5, m.SpaceMD), style.Gap(m.SpaceXS), style.Align(style.Center), style.Radius(m.RadiusPill), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)), style.Cursor(style.CursorPointer)).Role(mygoui.RoleButton).Label("探索在线音源").Focusable()
			bg := pal.controlBg

			btn.Style(pal.feedback)

			btn.Style(style.Background(toColor(bg))).Style(mp.hoverColors.attr()).OnClick(func() { s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: target}) }).Children(func() {
				mygoui.Icon(iconCompass).Style(style.Width(m.FontHeading), style.Height(m.FontHeading), style.TextColor(toColor(pal.accent)))

				mygoui.Text("探索在线音源").Style(style.FontSize(m.FontBody), style.FontWeight(500), style.NoWrap(true), style.TextColor(toColor(pal.textPrimary)))
			})
		})

		if !compact {
			mygoui.Text("MP3   ·   FLAC   ·   WAV   ·   Ogg   ·   M4A").Key("welcome-formats").Style(style.Font(tok.Fonts.Editorial), style.FontSize(m.FontXS), style.TextColor(toColor(pal.textMuted)))
		}
	})
}

func (s *Shell) renderHomePage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	tracks := catalogTracks(snap)
	if len(tracks) == 0 && snap.Playback.Current == nil {
		s.renderEmptyLibraryHero(tok, pal, mp, snap)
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
	mygoui.Column().Key("home-root").Style(style.Width(style.Fill), style.Gap(28)).Children(func() {
		// Editorial date line + calm time-of-day greeting.
		mygoui.Column().Key("home-greeting").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			mygoui.Row().Key("home-date-row").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				dt := mygoui.Text(dateCN).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
				applyBackdropTextShadow(dt, pal, 6)

				en := mygoui.Text("· "+dayEN).Style(style.Font(tok.Fonts.Editorial), style.Italic(true), style.FontSize(12.5), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
				applyBackdropTextShadow(en, pal, 5)
				mygoui.Spacer()
				s.renderChoiceChip(tok, pal, mp, "", "home-edit", "定制首页", s.editHome, func() { s.editHome = !s.editHome })
			})

			gr := mygoui.Text(greeting).Style(style.FontSize(32), style.FontWeight(700), style.TextColor(toColor(pal.textPrimary)))
			applyBackdropTextShadow(gr, pal, 10)
		})

		if s.editHome {
			s.renderHomeOptions(tok, pal, mp, snap.Settings.Home)
		}
		s.renderHomeListening(tok, pal, mp, snap)
		s.renderHomeShortcuts(tok, pal, mp, snap, tracks, view, now)
		if len(tracks) == 0 {
			s.renderEmptyLibraryHero(tok, pal, mp, snap)
			return
		}
		// Primary 4-column borderless album cover wall (up to 2 rows on Home).
		if len(featured) > 0 {
			mygoui.Column().Key("home-albums-section").Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
				mygoui.Row().Key("home-albums-head").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					hd := mygoui.Text("专辑").Style(style.FontSize(tok.Metrics.FontHeading), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
					applyBackdropTextShadow(hd, pal, 8)
					mygoui.Spacer()
					if len(albums) > 0 {
						s.renderGhostButton(tok, pal, mp, "home-albums-all", "查看全部", "查看全部专辑", func() {
							s.selectedAlbumKey = ""
							s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavAlbums})
						})
					}
				})
				s.renderAlbumGrid(tok, pal, mp, "home-alb", featured)
			})
		}

		if !snap.Settings.Home.HideDigest {
			mygoui.Column().Key("home-digest-section").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
				mygoui.Row().Key("home-digest-head").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					hd := mygoui.Text("听歌小记").Style(style.FontSize(tok.Metrics.FontHeading), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
					applyBackdropTextShadow(hd, pal, 8)
					mygoui.Spacer()
					s.renderGhostButton(tok, pal, mp, "home-goto-stats", "查看统计", "前往听歌统计", func() {
						s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavStats})
					})
				})

				card := s.newSurfaceCard(tok, pal, mp)
				card.Children(func() {
					mygoui.Row().Key("home-digest-metrics").Style(style.Width(style.Fill), style.Gap(24), style.Wrap(true), style.Align(style.Center)).Children(func() {
						renderDigestMetric(tok, pal, statsWindowDigestLabel(snap.Stats.Window), formatStatsDuration(snap.Stats.TotalListenMS))
						renderDigestMetric(tok, pal, "已收录歌曲", fmt.Sprintf("%d 首", len(tracks)))
						renderDigestMetric(tok, pal, "红心收藏", fmt.Sprintf("%d 首", likedCount))
						renderDigestMetric(tok, pal, "个人标签", fmt.Sprintf("%d 个", len(snap.Tags.All)))
					})
					if len(snap.Tags.All) > 0 {
						topTags := append([]domain.TagWithCount(nil), snap.Tags.All...)
						sort.SliceStable(topTags, func(i, j int) bool {
							return topTags[i].TrackCount > topTags[j].TrackCount
						})
						if len(topTags) > 6 {
							topTags = topTags[:6]
						}

						mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))
						mygoui.Row().Key("home-digest-tags").Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
							mygoui.Text("常用标签").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
							for _, tg := range topTags {
								item := tg
								s.renderChoiceChip(tok, pal, mp, "", fmt.Sprintf("home-tag-%d", item.Tag.ID), "#"+item.Tag.Name, false, func() {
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
			mygoui.Column().Key("home-discover-section").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
				mygoui.Row().Key("home-discover-head").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					hd := mygoui.Text("来自插件的发现").Style(style.FontSize(tok.Metrics.FontHeading), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
					applyBackdropTextShadow(hd, pal, 8)

					mygoui.Text("试听不自动入库").Style(style.Padding(0, 0, 0, 10), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
					mygoui.Spacer()
					s.renderGhostButton(tok, pal, mp, "home-goto-discover", "进入发现", "前往发现页", func() {
						s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavDiscover})
					})
				})
				s.renderCatalogTrackList(tok, pal, mp, snap, "home-disc", preview, true)
			})
		}
	})
}

func renderDigestMetric(tok theme.Tokens, pal uiPalette, label, value string) {
	mygoui.Column().Style(style.Gap(2)).Children(func() {
		mygoui.Text(label).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))

		mygoui.Text(value).Style(style.FontSize(18), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)), style.NoWrap(true))
	})
}

func (s *Shell) renderAlbumGrid(tok theme.Tokens, pal uiPalette, mp motionProfile, prefix string, albums []albumGroup) {
	const cols = 4
	mygoui.Column().Key(prefix+"-grid").Style(style.Width(style.Fill), style.Gap(22)).Children(func() {
		for start := 0; start < len(albums); start += cols {
			end := min(start+cols, len(albums))
			mygoui.Row().Key(fmt.Sprintf("%s-row-%d", prefix, start)).
				Style(style.Width(style.Fill), style.Gap(18), style.Align(style.Start)).
				Children(func() {
					for i := start; i < end; i++ {
						alb := albums[i]
						s.renderAlbumCard(tok, pal, mp, fmt.Sprintf("%s-card-%d", prefix, i), alb)
					}
					for pad := end - start; pad < cols; pad++ {
						mygoui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
					}
				})
		}
	})
}

func (s *Shell) renderAlbumCard(tok theme.Tokens, pal uiPalette, mp motionProfile, key string, alb albumGroup) {
	card := mygoui.Column().Key(key).
		Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8), style.Align(style.Stretch), style.Cursor(style.CursorPointer)).
		Role(mygoui.RoleButton).
		Label("打开专辑 " + alb.title).
		Focusable()

	card.Group()
	card.OnClick(func() {
		s.selectedAlbumKey = alb.key
		s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavAlbums})
	})
	card.Children(func() {
		shadowColor := theme.Color{R: 20, G: 18, B: 14, A: 0.11}
		if tok.IsDark() {
			shadowColor = theme.Color{R: 0, G: 0, B: 0, A: 0.34}
		}

		art := mygoui.Box().Key(key+"-art").
			Style(style.Width(style.Fill), style.AspectRatio(1), style.Radius(tok.Metrics.RadiusMD), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: toColor(shadowColor)}), style.Align(style.Center), style.Justify(style.Center))

		s.collectionArt.observe(art, tok.Metrics.SpaceXL, func() { s.collectionArt.add(*alb.cover) })
		applyButtonPose(art, mp, true, pose{Y: -2, Scale: 1.018}, pose{Scale: 0.975})
		art.Children(func() {
			if img := s.coverImage(alb.cover.CoverRef); img != nil {
				mygoui.Image(func() mygoui.ImageSource { return img }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
			} else {
				mygoui.Icon(iconDisc).Style(style.Width(36), style.Height(36), style.TextColor(toColor(pal.textMuted.WithAlpha(0.55))))
			}
		})

		mygoui.Column().Style(style.Width(style.Fill), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).Children(func() {
			t := mygoui.Text(alb.title).
				Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(500), style.TextColor(toColor(pal.textPrimary)))
			applyBackdropTextShadow(t, pal, 6)

			sub := mygoui.Text(alb.artist).
				Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			applyBackdropTextShadow(sub, pal, 5)
		})
	})
}

func (s *Shell) renderAlbumsPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	tracks := catalogTracks(snap)
	if len(tracks) == 0 && snap.Playback.Current == nil {
		s.renderEmptyLibraryHero(tok, pal, mp, snap)
		return
	}
	albums := s.catalog(snap).albumGroups(tracks)
	if s.selectedAlbumKey != "" {
		for _, alb := range albums {
			if alb.key == s.selectedAlbumKey {
				s.renderAlbumDetail(tok, pal, mp, snap, alb)
				return
			}
		}
		s.selectedAlbumKey = ""
	}
	mygoui.Column().Key("albums-root").Style(style.Width(style.Fill), style.Gap(18)).Children(func() {
		s.renderPageHeader(tok, pal, mp, pageMeta{
			title:   "专辑",
			summary: fmt.Sprintf("共整理 %d 张专辑。", len(albums)),
		})
		s.renderAlbumGrid(tok, pal, mp, "albums-all", albums)
	})
}

func (s *Shell) renderAlbumDetail(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, alb albumGroup) {
	list := s.catalogCache.groupTracks(catalogTracks(snap), alb.rows)
	s.collectionArt.add(*alb.cover)
	mygoui.Column().Key("album-detail-root").Style(style.Width(style.Fill), style.Gap(22)).Children(func() {
		mygoui.Row().Key("album-detail-back-row").Style(style.Width(style.Fill)).Children(func() {
			s.renderGhostButton(tok, pal, mp, "btn-album-back", "← 返回专辑", "返回专辑列表", func() {
				s.selectedAlbumKey = ""
			})
		})
		mygoui.Row().Key("album-detail-hero").Style(style.Width(style.Fill), style.Gap(24), style.Align(style.End)).Children(func() {
			art := mygoui.Box().Key("album-detail-cover").
				Style(style.Width(164), style.Height(164), style.NoShrink(true), style.Radius(12), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)), style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: toColor(theme.Color{R: 18, G: 16, B: 12, A: 0.16})}), style.Align(style.Center), style.Justify(style.Center))
			art.Children(func() {
				if img := s.coverImage(alb.cover.CoverRef); img != nil {
					mygoui.Image(func() mygoui.ImageSource { return img }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
				} else {
					mygoui.Icon(iconDisc).Style(style.Width(48), style.Height(48), style.TextColor(toColor(pal.textMuted.WithAlpha(0.55))))
				}
			})
			mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
				t := mygoui.Text(alb.title).Style(style.FontSize(26), style.FontWeight(700), style.TextColor(toColor(pal.textPrimary)))
				applyBackdropTextShadow(t, pal, 10)

				sub := mygoui.Textf("%s · %d 首 · %s", alb.artist, len(alb.rows), formatStatsDuration(alb.totalDurMS)).
					Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
				applyBackdropTextShadow(sub, pal, 7)
				mygoui.Row().Key("album-detail-actions").Style(style.Padding(6, 0, 0, 0), style.Gap(10), style.Align(style.Center)).Children(func() {
					s.renderAccentPillButton(tok, pal, mp, "btn-album-play-all", iconPlay, "播放全部", "播放专辑 "+alb.title, func() {
						s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: list, Index: 0, SecondaryText: "album"})
					})
				})
			})
		})
		s.renderCollectionTrackRows(tok, pal, mp, snap, "alb-tr", list, "album", 0)
	})
}

func (s *Shell) renderArtistsPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	tracks := catalogTracks(snap)
	if len(tracks) == 0 && snap.Playback.Current == nil {
		s.renderEmptyLibraryHero(tok, pal, mp, snap)
		return
	}
	artists := s.catalog(snap).artistGroups(tracks)
	if s.selectedArtistKey != "" {
		for _, ar := range artists {
			if ar.key == s.selectedArtistKey {
				s.renderArtistDetail(tok, pal, mp, snap, ar)
				return
			}
		}
		s.selectedArtistKey = ""
	}
	const cols = 5
	mygoui.Column().Key("artists-root").Style(style.Width(style.Fill), style.Gap(18)).Children(func() {
		s.renderPageHeader(tok, pal, mp, pageMeta{
			title:   "歌手",
			summary: fmt.Sprintf("共收录 %d 位歌手。", len(artists)),
		})
		mygoui.Column().Key("artists-grid").Style(style.Width(style.Fill), style.Gap(22)).Children(func() {
			for start := 0; start < len(artists); start += cols {
				end := min(start+cols, len(artists))
				mygoui.Row().Key(fmt.Sprintf("artists-row-%d", start)).Style(style.Width(style.Fill), style.Gap(18), style.Align(style.Start)).Children(func() {
					for i := start; i < end; i++ {
						ar := artists[i]
						key := fmt.Sprintf("artist-card-%d", i)
						card := mygoui.Column().Key(key).
							Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.Cursor(style.CursorPointer)).Role(mygoui.RoleButton).Label("打开歌手 " + ar.name).Focusable()

						card.Group()
						card.OnClick(func() {
							s.selectedArtistKey = ar.key
						})
						card.Children(func() {
							avatar := mygoui.Box().Key(key+"-avatar").
								Style(style.Width(style.Fill), style.AspectRatio(1), style.Radius(tok.Metrics.RadiusPill), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)), style.Shadow(style.BoxShadow{X: 0, Y: 5, Blur: 16, Spread: 0, Color: toColor(theme.Color{R: 20, G: 18, B: 14, A: 0.10})}), style.Align(style.Center), style.Justify(style.Center))

							s.collectionArt.observe(avatar, tok.Metrics.SpaceXL, func() { s.collectionArt.add(*ar.cover) })
							applyButtonPose(avatar, mp, true, pose{Y: -2, Scale: 1.02}, pose{Scale: 0.97})
							avatar.Children(func() {
								if img := s.coverImage(ar.cover.CoverRef); img != nil {
									mygoui.Image(func() mygoui.ImageSource { return img }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
								} else {
									mygoui.Text(firstRuneUpper(ar.name)).
										Style(style.Font(tok.Fonts.Editorial), style.FontSize(34), style.TextColor(toColor(pal.textMuted)))
								}
							})
							mygoui.Column().Style(style.Width(style.Fill), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(1)).Children(func() {
								t := mygoui.Text(ar.name).Style(style.Width(style.Fill), style.SingleLine(true), style.TextAlign(style.Center), style.FontSize(tok.Metrics.FontSM), style.FontWeight(500), style.TextColor(toColor(pal.textPrimary)))
								applyBackdropTextShadow(t, pal, 6)

								sub := mygoui.Textf("%d 首", len(ar.rows)).Style(style.Width(style.Fill), style.SingleLine(true), style.TextAlign(style.Center), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
								applyBackdropTextShadow(sub, pal, 5)
							})
						})
					}
					for pad := end - start; pad < cols; pad++ {
						mygoui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
					}
				})
			}
		})
	})
}

func (s *Shell) renderArtistDetail(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, ar artistGroup) {
	list := s.catalogCache.groupTracks(catalogTracks(snap), ar.rows)
	s.collectionArt.add(*ar.cover)
	mygoui.Column().Key("artist-detail-root").Style(style.Width(style.Fill), style.Gap(22)).Children(func() {
		mygoui.Row().Key("artist-detail-back-row").Style(style.Width(style.Fill)).Children(func() {
			s.renderGhostButton(tok, pal, mp, "btn-artist-back", "← 返回歌手", "返回歌手列表", func() {
				s.selectedArtistKey = ""
			})
		})
		mygoui.Row().Key("artist-detail-hero").Style(style.Width(style.Fill), style.Gap(22), style.Align(style.Center)).Children(func() {
			avatar := mygoui.Box().Key("artist-detail-avatar").
				Style(style.Width(124), style.Height(124), style.NoShrink(true), style.Radius(tok.Metrics.RadiusPill), style.Overflow(style.Clip), style.Background(toColor(pal.artworkBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder)), style.Align(style.Center), style.Justify(style.Center))
			avatar.Children(func() {
				if img := s.coverImage(ar.cover.CoverRef); img != nil {
					mygoui.Image(func() mygoui.ImageSource { return img }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
				} else {
					mygoui.Text(firstRuneUpper(ar.name)).Style(style.Font(tok.Fonts.Editorial), style.FontSize(42), style.TextColor(toColor(pal.textMuted)))
				}
			})
			mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
				t := mygoui.Text(ar.name).Style(style.FontSize(26), style.FontWeight(700), style.TextColor(toColor(pal.textPrimary)))
				applyBackdropTextShadow(t, pal, 10)

				sub := mygoui.Textf("%d 首歌曲 · %d 张专辑", len(ar.rows), ar.albumCount).
					Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
				applyBackdropTextShadow(sub, pal, 7)
				mygoui.Row().Key("artist-detail-actions").Style(style.Padding(4, 0, 0, 0)).Children(func() {
					s.renderAccentPillButton(tok, pal, mp, "btn-artist-play-all", iconPlay, "播放全部", "播放歌手 "+ar.name, func() {
						s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: list, Index: 0, SecondaryText: "artist"})
					})
				})
			})
		})
		s.renderCollectionTrackRows(tok, pal, mp, snap, "ar-tr", list, "artist", 0)
	})
}

func (s *Shell) renderFavoritesPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	all := catalogTracks(snap)
	view := s.catalog(snap)
	view.index(all, snap.TrackMeta)
	favs, totalMS := view.liked, view.likedDuration
	mygoui.Column().Key("favorites-root").Style(style.Width(style.Fill), style.Gap(18)).Children(func() {
		mygoui.Row().Key("favorites-head").Style(style.Width(style.Fill), style.Align(style.End), style.Gap(16)).Children(func() {
			mygoui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				summary := "在曲库、发现或搜索页点亮 ♡，喜欢的歌都会收藏在这里。"
				if len(favs) > 0 {
					summary = fmt.Sprintf("共 %d 首红心收藏 · 总时长 %s。", len(favs), formatStatsDuration(totalMS))
				}
				s.renderPageHeader(tok, pal, mp, pageMeta{
					title:   "我喜欢的音乐",
					summary: summary,
				})
			})
			if len(favs) > 0 {
				list := favs
				s.renderAccentPillButton(tok, pal, mp, "btn-favs-play-all", iconPlay, "播放全部", "播放我喜欢的音乐", func() {
					s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: list, Index: 0, SecondaryText: "favorites"})
				})
			}
		})
		if len(favs) == 0 {
			s.renderEmptyStateCard(tok, pal, mp, pageMeta{
				eyebrow: "FAVORITES",
				detail:  "还没有红心曲目。点击任意本地或在线曲目旁的 ♡ 即可自动收藏并加入曲库，不会因插件更新或卸载丢失。",
			})
			return
		}
		s.renderCollectionTrackRows(tok, pal, mp, snap, "fav-tr", favs, "favorites", 0)
	})
}

// Keep the current session intact: resuming must not replace the queue or
// reopen a paused decoder at position zero.
func (s *Shell) renderHomeListening(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	p := snap.Playback
	m := tok.Metrics
	if tr := p.Current; tr != nil {
		mygoui.Row().Key("home-resume").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(m.SpaceMD), style.Padding(m.SpaceMD), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.divider)), style.Radius(m.RadiusLG)).Children(func() {
			s.renderCoverThumb("resume-cover", tok, pal, tr.CoverRef, m.SpaceXL+m.SpaceMD)

			mygoui.Column().Key("resume-details").Style(style.Grow(1), style.MinWidth(0), style.Gap(m.SpaceXS)).Children(func() {
				mygoui.Text("继续听 · "+trackDisplayTitle(*tr)).Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"), style.FontWeight(600), style.FontSize(m.FontBody), style.TextColor(toColor(pal.textPrimary)))
				mygoui.Text(func() string {
					detail := formatDurationMS(s.position.Get()) + " / " + formatDurationMS(p.DurationMS)
					if tr.Artist != "" {
						detail += "  ·  " + tr.Artist
					}

					return detail
				}).Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(m.FontXS), style.TextColor(toColor(pal.textSecondary)))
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
			s.renderAccentPillButton(tok, pal, mp, "home-continue", nil, label, label, func() { s.dispatch(domain.Action{Kind: kind}) })
		})
	}
}
