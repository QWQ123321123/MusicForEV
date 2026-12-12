package ui

import (
	"fmt"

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

func (s *Shell) renderStatsPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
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

	mygoui.Column(c.Key("stats-root")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		mygoui.Row(c.Key("stats-toolbar")).FillWidth().Gap(6).AlignItems(mygoui.Center).Wrap().Children(func() {
			for _, w := range windows {
				item := w
				s.renderChoiceChip(c, tok, pal, mp, "stats-win", "stats-win-"+string(item.id), item.label, win == item.id, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetStatsWindow, StatsWindow: item.id})
				})
			}
			s.renderGhostButton(c, tok, pal, mp, "btn-stats-refresh", "刷新", "刷新听歌统计", func() {
				s.dispatch(domain.Action{Kind: domain.ActionRefreshStats})
			})
			mygoui.Spacer(c)
			mygoui.Text(c, "统计包含未入库的在线试听记录").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
		})

		// KPI overview cards.
		mygoui.Row(c.Key("stats-kpi-row")).FillWidth().Gap(12).Children(func() {
			s.renderStatsKPICard(c, tok, pal, mp, "kpi-duration", "累计时长", formatStatsDuration(rep.TotalListenMS))
			s.renderStatsKPICard(c, tok, pal, mp, "kpi-completed", "完播次数", fmt.Sprintf("%d", rep.CompletedCount))
			s.renderStatsKPICard(c, tok, pal, mp, "kpi-unique", "听过曲目", fmt.Sprintf("%d", rep.UniqueTracks))
			s.renderStatsKPICard(c, tok, pal, mp, "kpi-skipped", "跳过次数", fmt.Sprintf("%d", rep.SkippedCount))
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

		chartCard := s.newSurfaceCard(c.Key("stats-hourly-card"), tok, pal, mp)
		chartCard.Children(func() {
			mygoui.Row(c.Key("stats-hourly-head")).FillWidth().AlignItems(mygoui.Center).Children(func() {
				mygoui.Text(c, "24 小时时段分布").FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
				mygoui.Spacer(c)
				if maxHour > 0 {
					mygoui.Textf(c, "峰值时段 %s", formatStatsDuration(maxHour)).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				}
			})
			mygoui.Box(c.Key("stats-hourly-canvas")).
				FillWidth().
				Height(132).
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
			mygoui.Row(c.Key("stats-hourly-axis")).FillWidth().Justify(mygoui.SpaceBetween).Children(func() {
				for _, tick := range []string{"00:00", "04:00", "08:00", "12:00", "16:00", "20:00", "23:00"} {
					mygoui.Text(c, tick).FontSize(11).TextColor(toColor(pal.textMuted))
				}
			})
		})

		s.renderStatsRankCard(c, tok, pal, mp, "stats-top-tracks", "常听曲目 Top 10", rep.TopTracks)

		mygoui.Row(c.Key("stats-rank-split")).FillWidth().Gap(12).AlignItems(mygoui.Start).Children(func() {
			mygoui.Box(c.Key("stats-top-artists-wrap")).Grow(1).MinWidth(0).Children(func() {
				s.renderStatsRankCard(c, tok, pal, mp, "stats-top-artists", "常听艺人 Top 10", rep.TopArtists)
			})
			mygoui.Box(c.Key("stats-top-tags-wrap")).Grow(1).MinWidth(0).Children(func() {
				s.renderStatsRankCard(c, tok, pal, mp, "stats-top-tags", "常听标签 Top 10", rep.TopTags)
			})
		})

		recentCard := s.newSurfaceCard(c.Key("stats-recent-card"), tok, pal, mp)
		recentCard.Children(func() {
			mygoui.Text(c, "最近播放流水").FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
			if len(rep.Recent) == 0 {
				mygoui.Text(c, "该时间范围内暂无有效播放记录。").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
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
				mygoui.Row(c.Key(fmt.Sprintf("stats-recent-%d-%d", ev.Event.ID, i))).
					FillWidth().
					Padding(5, 0, 5, 0).
					Gap(10).
					AlignItems(mygoui.Center).
					Children(func() {
						mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(1).Children(func() {
							mygoui.Text(c, fallbackText(ev.Title, string(ev.Event.TrackKey))).
								FillWidth().SingleLine().
								FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textPrimary))
							mygoui.Text(c, fallbackText(ev.Artist, ev.Event.SourceID)).
								FillWidth().SingleLine().
								FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
						})
						mygoui.Text(c, outcomeLabel).Shrink(0).FontSize(11).FontWeight(500).TextColor(toColor(outcomeColor))
						mygoui.Text(c, formatStatsDuration(ev.Event.ListenedMS)).Shrink(0).Width(64).TextAlign(mygoui.End).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textSecondary))
						mygoui.Text(c, ev.Event.StartedAt.Local().Format("01-02 15:04")).Shrink(0).Width(78).TextAlign(mygoui.End).FontSize(11).TextColor(toColor(pal.textMuted))
					})
			}
		})
	})
}

func (s *Shell) renderStatsKPICard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key, label, value string) {
	card := mygoui.Column(c.Key(key)).
		Grow(1).
		MinWidth(0).
		Padding(16, 18, 16, 18).
		Gap(6).
		Background(toColor(pal.cardBg)).
		Border(1, toColor(pal.border)).
		Radius(tok.Metrics.RadiusLG).
		Transition(mp.surfaceColors)
	if pal.hasWallpaper {
		card.Shadow(0, 4, 20, 0, toColor(pal.cardShadow))
	}
	card.Children(func() {
		mygoui.Text(c, label).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).NoWrap()
		mygoui.Text(c, value).FontSize(22).FontWeight(600).TextColor(toColor(pal.textPrimary)).NoWrap()
	})
}

func (s *Shell) renderStatsRankCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, key, title string, items []domain.StatsRankItem) {
	card := s.newSurfaceCard(c.Key(key), tok, pal, mp)
	card.Children(func() {
		mygoui.Text(c, title).FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
		if len(items) == 0 {
			mygoui.Text(c, "暂无排行数据。").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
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
			mygoui.Column(c.Key(fmt.Sprintf("%s-item-%d", key, i))).FillWidth().Gap(4).Children(func() {
				mygoui.Row(c).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
					mygoui.Textf(c, "%d", i+1).Shrink(0).Width(18).TextAlign(mygoui.End).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
					mygoui.Box(c).Grow(1).Shrink(1).MinWidth(0).ClipX().Children(func() {
						mygoui.Text(c, item.Title).FillWidth().SingleLine().FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textPrimary))
					})
					if item.Subtitle != "" {
						mygoui.Box(c).Shrink(1).MinWidth(0).MaxWidth(150).ClipX().Children(func() {
							mygoui.Text(c, item.Subtitle).FillWidth().SingleLine().FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
						})
					}
					mygoui.Textf(c, "%d 次 · %s", item.PlayCount, formatStatsDuration(item.ListenMS)).
						Shrink(0).FontSize(11).TextColor(toColor(pal.textMuted)).NoWrap()
				})
				mygoui.Box(c).FillWidth().Height(4).Draw(func(p *mygoui.Painter, r mygoui.Rect) {
					p.Fill(r, railCol, 2)
					if ratio > 0 {
						p.Fill(mygoui.Rect{X: r.X, Y: r.Y, W: r.W * ratio, H: r.H}, fillCol, 2)
					}
				})
			})
		}
	})
}
