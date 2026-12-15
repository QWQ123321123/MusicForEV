package ui

import (
	"fmt"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// statsWindowDigestLabel describes the active statistics horizon for the home digest.
func statsWindowDigestLabel(w domain.StatsWindow) string {
	switch w {
	case domain.StatsWindow30Days:
		return "近 30 天收听"
	case domain.StatsWindowYear:
		return "今年收听"
	case domain.StatsWindowAll:
		return "全部时间收听"
	default:
		return "近 7 天收听"
	}
}

func (s *Shell) renderStatsPage(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	rep := snap.Stats
	win := rep.Window
	if !win.Valid() {
		win = domain.StatsWindow7Days
	}

	windows := []struct {
		id    domain.StatsWindow
		label string
	}{
		{domain.StatsWindow7Days, "近 7 天"},
		{domain.StatsWindow30Days, "近 30 天"},
		{domain.StatsWindowYear, "今年"},
		{domain.StatsWindowAll, "全部"},
	}

	mygoui.Column().Key("stats-root").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		mygoui.Row().Key("stats-toolbar").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			for _, w := range windows {
				item := w
				s.renderChoiceChip(tok, pal, mp, "stats-win", "stats-win-"+string(item.id), item.label, win == item.id, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetStatsWindow, StatsWindow: item.id})
				})
			}
			s.renderGhostButton(tok, pal, mp, "btn-stats-refresh", "刷新", "刷新听歌统计", func() {
				s.dispatch(domain.Action{Kind: domain.ActionRefreshStats})
			})
			mygoui.Spacer()

			mygoui.Text("统计包含未入库的在线试听记录").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
		})

		// KPI overview cards.
		mygoui.Row().Key("stats-kpi-row").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			s.renderStatsKPICard(tok, pal, mp, "kpi-duration", "累计时长", formatStatsDuration(rep.TotalListenMS))
			s.renderStatsKPICard(tok, pal, mp, "kpi-completed", "完播次数", fmt.Sprintf("%d", rep.CompletedCount))
			s.renderStatsKPICard(tok, pal, mp, "kpi-unique", "听过曲目", fmt.Sprintf("%d", rep.UniqueTracks))
			s.renderStatsKPICard(tok, pal, mp, "kpi-skipped", "跳过次数", fmt.Sprintf("%d", rep.SkippedCount))
		})

		// 24-hour local-time histogram rendered directly with ui.Painter (zero per-frame heap allocations).
		hourly := rep.HourlyMS
		var maxHour int64
		for _, v := range hourly {
			if v > maxHour {
				maxHour = v
			}
		}
		barColor := toColor(pal.accent)
		emptyBarColor := toColor(pal.trackRail)
		gridColor := toColor(pal.divider.WithAlpha(0.55))

		chartCard := s.newSurfaceCard(tok, pal, mp)
		chartCard.Children(func() {
			mygoui.Row().Key("stats-hourly-head").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				mygoui.Text("24 小时时段分布").Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
				mygoui.Spacer()
				if maxHour > 0 {
					mygoui.Textf("峰值时段 %s", formatStatsDuration(maxHour)).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				}
			})
			mygoui.Box().Key("stats-hourly-canvas").
				Style(style.Width(style.Fill), style.Height(132)).
				Draw(func(p *mygoui.Painter, r mygoui.Rect) {
					if r.W <= 24 || r.H <= 16 {
						return
					}
					topPad := float32(8)
					botPad := float32(4)
					plotH := r.H - topPad - botPad
					baseY := r.Y + topPad + plotH
					p.Line(r.X, baseY, r.X+r.W, baseY, 1, gridColor)
					p.Line(r.X, r.Y+topPad+plotH*0.5, r.X+r.W, r.Y+topPad+plotH*0.5, 1, gridColor)

					slotW := r.W / 24
					gap := float32(4)
					if slotW < 10 {
						gap = 2
					}
					barW := slotW - gap
					if barW < 2 {
						barW = 2
					}
					radii := [4]float32{3, 3, 0, 0}
					for h := 0; h < 24; h++ {
						x := r.X + float32(h)*slotW + (slotW-barW)*0.5
						val := hourly[h]
						if maxHour <= 0 || val <= 0 {
							p.FillRadii(mygoui.Rect{X: x, Y: baseY - 2, W: barW, H: 2}, radii, emptyBarColor)
							continue
						}
						bh := float32(float64(val)/float64(maxHour)) * (plotH - 2)
						if bh < 3 {
							bh = 3
						}
						p.FillRadii(mygoui.Rect{X: x, Y: baseY - bh, W: barW, H: bh}, radii, barColor)
					}
				})
			mygoui.Row().Key("stats-hourly-axis").Style(style.Width(style.Fill), style.Justify(style.SpaceBetween)).Children(func() {
				for _, tick := range []string{"00:00", "04:00", "08:00", "12:00", "16:00", "20:00", "23:00"} {
					mygoui.Text(tick).Style(style.FontSize(11), style.TextColor(toColor(pal.textMuted)))
				}
			})
		})

		s.renderStatsRankCard(tok, pal, mp, "stats-top-tracks", "常听曲目 Top 10", rep.TopTracks)

		mygoui.Row().Key("stats-rank-split").Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Start)).Children(func() {
			mygoui.Box().Key("stats-top-artists-wrap").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				s.renderStatsRankCard(tok, pal, mp, "stats-top-artists", "常听艺人 Top 10", rep.TopArtists)
			})
			mygoui.Box().Key("stats-top-tags-wrap").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				s.renderStatsRankCard(tok, pal, mp, "stats-top-tags", "常听标签 Top 10", rep.TopTags)
			})
		})

		recentCard := s.newSurfaceCard(tok, pal, mp)
		recentCard.Children(func() {
			mygoui.Text("最近播放").Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
			if len(rep.Recent) == 0 {
				mygoui.Text("该时间范围内暂无有效播放记录。").Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
				return
			}
			for i, ev := range rep.Recent {
				outcomeLabel := "部分"
				outcomeColor := pal.textMuted
				switch ev.Event.Outcome {
				case domain.PlayOutcomeCompleted:
					outcomeLabel = "完播"
					outcomeColor = pal.accent
				case domain.PlayOutcomeSkipped:
					outcomeLabel = "跳过"
					outcomeColor = tok.Colors.Danger
				}
				mygoui.Row().Key(fmt.Sprintf("stats-recent-%d-%d", ev.Event.ID, i)).
					Style(style.Width(style.Fill), style.Padding(5, 0, 5, 0), style.Gap(10), style.Align(style.Center)).
					Children(func() {
						mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(1)).Children(func() {
							mygoui.Text(fallbackText(ev.Title, string(ev.Event.TrackKey))).
								Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textPrimary)))

							mygoui.Text(fallbackText(ev.Artist, ev.Event.SourceID)).
								Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
						})

						mygoui.Text(outcomeLabel).Style(style.NoShrink(true), style.FontSize(11), style.FontWeight(500), style.TextColor(toColor(outcomeColor)))

						mygoui.Text(formatStatsDuration(ev.Event.ListenedMS)).Style(style.NoShrink(true), style.Width(64), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)))

						mygoui.Text(ev.Event.StartedAt.Local().Format("01-02 15:04")).Style(style.NoShrink(true), style.Width(78), style.TextAlign(style.End), style.FontSize(11), style.TextColor(toColor(pal.textMuted)))
					})
			}
		})
	})
}

func (s *Shell) renderStatsKPICard(tok theme.Tokens, pal uiPalette, mp motionProfile, key, label, value string) {
	card := mygoui.Column().Key(key).
		Style(style.Grow(1), style.MinWidth(0), style.Padding(16, 18, 16, 18), style.Gap(6), style.Background(toColor(pal.cardBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.border)), style.Radius(tok.Metrics.RadiusLG)).
		Style(mp.surfaceColors.attr())
	if pal.hasWallpaper {
		card.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 20, Color: toColor(pal.cardShadow)}))
	}
	card.Children(func() {
		mygoui.Text(label).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))

		mygoui.Text(value).Style(style.FontSize(22), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)), style.NoWrap(true))
	})
}

func (s *Shell) renderStatsRankCard(tok theme.Tokens, pal uiPalette, mp motionProfile, key, title string, items []domain.StatsRankItem) {
	card := s.newSurfaceCard(tok, pal, mp)
	card.Children(func() {
		mygoui.Text(title).Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
		if len(items) == 0 {
			mygoui.Text("暂无排行数据。").Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
			return
		}
		peak := items[0].ListenMS
		if peak <= 0 {
			peak = 1
		}
		railCol := toColor(pal.trackRail)
		fillCol := toColor(pal.accent)
		for i, item := range items {
			ratio := float32(float64(item.ListenMS) / float64(peak))
			if ratio < 0.04 && item.ListenMS > 0 {
				ratio = 0.04
			}
			mygoui.Column().Key(fmt.Sprintf("%s-item-%d", key, i)).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				mygoui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					mygoui.Textf("%d", i+1).Style(style.NoShrink(true), style.Width(18), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
					mygoui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
						mygoui.Text(item.Title).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textPrimary)))
					})
					if item.Subtitle != "" {
						mygoui.Box().Style(style.Shrink(1), style.MinWidth(0), style.MaxWidth(150), style.Overflow(style.ClipX)).Children(func() {
							mygoui.Text(item.Subtitle).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
						})
					}

					mygoui.Textf("%d 次 · %s", item.PlayCount, formatStatsDuration(item.ListenMS)).
						Style(style.NoShrink(true), style.FontSize(11), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
				})
				mygoui.Box().Style(style.Width(style.Fill), style.Height(4)).Draw(func(p *mygoui.Painter, r mygoui.Rect) {
					p.Fill(r, railCol, 2)
					if ratio > 0 {
						p.Fill(mygoui.Rect{X: r.X, Y: r.Y, W: r.W * ratio, H: r.H}, fillCol, 2)
					}
				})
			})
		}
	})
}
