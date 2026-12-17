package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// WallpaperMedia is a decoded display-ready wallpaper source owned by the host runtime.
type WallpaperMedia struct {
	Kind  domain.WallpaperKind
	Image mygoui.ImageSource
	Video *mygoui.VideoPlayer
}

// Ready reports whether either a bitmap image or a video player is attached for rendering.
func (m WallpaperMedia) Ready() bool {
	return m.Image != nil || m.Video != nil
}

// WallpaperMediaProvider supplies pre-decoded active wallpapers, thumbnails, and track covers without exposing I/O to internal/ui.
type WallpaperMediaProvider interface {
	Active(id string) WallpaperMedia
	Thumb(id string) mygoui.ImageSource
	Cover(ref string) mygoui.ImageSource
}

type anchorCell struct {
	key   string
	label string
	x     float64
	y     float64
}

var anchorGrid = [3][3]anchorCell{
	{
		{key: "tl", label: "焦点 左上", x: 0, y: 0},
		{key: "tc", label: "焦点 上中", x: 0.5, y: 0},
		{key: "tr", label: "焦点 右上", x: 1, y: 0},
	},
	{
		{key: "ml", label: "焦点 左中", x: 0, y: 0.5},
		{key: "mc", label: "焦点 居中", x: 0.5, y: 0.5},
		{key: "mr", label: "焦点 右中", x: 1, y: 0.5},
	},
	{
		{key: "bl", label: "焦点 左下", x: 0, y: 1},
		{key: "bc", label: "焦点 下中", x: 0.5, y: 1},
		{key: "br", label: "焦点 右下", x: 1, y: 1},
	},
}

func anchorLabel(x, y float64) string {
	for _, row := range anchorGrid {
		for _, cell := range row {
			if math.Abs(cell.x-x) < 0.1 && math.Abs(cell.y-y) < 0.1 {
				return strings.TrimPrefix(cell.label, "焦点 ")
			}
		}
	}
	return "居中"
}

func toMyGoFit(fit domain.WallpaperFit) mygoui.Fit {
	if fit == domain.WallpaperFitContain {
		return mygoui.Contain
	}
	return mygoui.Cover
}

func (s *Shell) resolveActiveWallpaper(tok theme.Tokens, snap domain.Snapshot) (string, WallpaperMedia) {
	if s.media == nil {
		return "", WallpaperMedia{}
	}
	id := snap.Settings.Wallpaper.IDFor(tok.IsDark())
	if id == "" {
		return "", WallpaperMedia{}
	}
	return id, s.media.Active(id)
}

func (s *Shell) syncWallpaperSliders(wp domain.WallpaperSettings) {
	if !s.slidersInit || math.Abs(wp.ScrimOpacity-s.lastSnapScrim) > 1e-6 {
		s.scrimVal = wp.ScrimOpacity
		s.lastSnapScrim = wp.ScrimOpacity
	}
	if !s.slidersInit || math.Abs(wp.Blur-s.lastSnapBlur) > 1e-6 {
		s.blurVal = wp.Blur
		s.lastSnapBlur = wp.Blur
	}
	s.slidersInit = true
}

func (s *Shell) activeEditSlot(tok theme.Tokens) domain.WallpaperSlot {
	isDark := tok.IsDark()
	if !s.hasPolarity || s.lastDark != isDark || !s.editSlot.Valid() {
		s.hasPolarity = true
		s.lastDark = isDark
		if isDark {
			s.editSlot = domain.WallpaperSlotDark
		} else {
			s.editSlot = domain.WallpaperSlotLight
		}
	}
	return s.editSlot
}

func (s *Shell) renderWallpaperBackdrop(tok theme.Tokens, mp motionProfile, wp domain.WallpaperSettings, activeID string, media WallpaperMedia, usePlaybackWallpaper bool) {
	mygoui.Box().Key("wallpaper-stage").
		Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), style.ZIndex(0), style.Overflow(style.Clip)).IgnoreInput(true).
		Children(func() {
			if activeID != "" && media.Ready() {
				fit := toMyGoFit(wp.Fit)
				ax := float32(wp.AnchorX)
				ay := float32(wp.AnchorY)
				blur := float32(wp.Blur)
				// Overscan blurred media by 3*sigma inside the clipped stage to eliminate transparent edge halos.
				pad := float32(0)
				if blur > 0.1 {
					pad = blur * 3
				}

				mygoui.Box().Key("wp-layer-"+activeID).
					Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), style.Overflow(style.Clip)).
					Style(mp.wallpaperCrossfade.attr()).
					Children(func() {
						var elem *mygoui.ImageElement
						if media.Video != nil {
							elem = mygoui.Video(media.Video)
							elem.Key("wp-video-" + activeID)
						} else {
							elem = mygoui.Image(func() mygoui.ImageSource { return media.Image })
							elem.Key("wp-image-" + activeID)
						}

						elem.Style(style.Position(style.Absolute), style.Top(-pad), style.Right(-pad), style.Bottom(-pad), style.Left(-pad))
						elem.Fit(fit).ObjectPosition(ax, ay)
						if blur > 0.1 {
							elem.Blur(blur)
						}
					})

				// Now Playing applies its own uniform scrim to this same image or video.
				if usePlaybackWallpaper {
					return
				}
				scrim := tok.Colors.WindowBg.WithAlpha(float32(wp.ScrimOpacity))

				mygoui.Box().Key("wallpaper-scrim").
					Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), style.Background(toColor(scrim))).
					Style(mp.surfaceColors.attr())

				// Soft horizontal and bottom directional veils feather sidebar, card column,
				// and player bar straight into the wallpaper with zero hard seams or backdrop blur copies.
				base := tok.Colors.WindowBg
				ha := tok.Colors.VeilHorizontalAlphas

				mygoui.Box().Key("wallpaper-veil-h").
					Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0), mygoui.GradientFill(mygoui.LinearGradient{
						Angle: 90,
						Stops: []mygoui.GradientStop{
							{Color: toColor(base.WithAlpha(ha[0])), At: 0.00},
							{Color: toColor(base.WithAlpha(ha[1])), At: 0.19},
							{Color: toColor(base.WithAlpha(ha[2])), At: 0.35},
							{Color: toColor(base.WithAlpha(ha[3])), At: 0.64},
							{Color: toColor(base.WithAlpha(ha[4])), At: 1.00},
						},
					}))

				ba := tok.Colors.VeilBottomAlphas

				mygoui.Box().Key("wallpaper-veil-b").
					Style(style.Position(style.Absolute), style.Right(0), style.Bottom(0), style.Left(0), style.Height(148), mygoui.GradientFill(mygoui.LinearGradient{
						Angle: 0,
						Stops: []mygoui.GradientStop{
							{Color: toColor(base.WithAlpha(ba[0])), At: 0.00},
							{Color: toColor(base.WithAlpha(ba[1])), At: 0.52},
							{Color: toColor(base.WithAlpha(ba[2])), At: 1.00},
						},
					}))
			}
		})
}

func (s *Shell) renderWallpaperSettingsCard(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	wp := snap.Settings.Wallpaper
	slot := s.activeEditSlot(tok)
	slotID := wp.IDForSlot(slot)
	currentSlot := domain.WallpaperSlotLight
	if tok.IsDark() {
		currentSlot = domain.WallpaperSlotDark
	}

	s.renderSettingsCard(tok, pal, mp, "settings-wallpaper", "自定义壁纸", func() {
		s.renderSettingRow(tok, pal, "row-wp-slot", "当前编辑槽位", "和纸浅色与墨韵深色可分别绑定不同壁纸，切换主题时自动平滑交叉过渡。", func() {
			mygoui.Row().Key("wp-slot-group").Style(style.Gap(6)).Children(func() {
				s.renderChoiceChip(tok, pal, mp, "wp-slot", "slot-light", "浅色壁纸", slot == domain.WallpaperSlotLight, func() {
					s.editSlot = domain.WallpaperSlotLight
				})
				s.renderChoiceChip(tok, pal, mp, "wp-slot", "slot-dark", "深色壁纸", slot == domain.WallpaperSlotDark, func() {
					s.editSlot = domain.WallpaperSlotDark
				})
			})
		})

		if slot != currentSlot {
			tip := "当前界面为和纸浅色，正在编辑深色壁纸槽位；需切到墨韵深色才能预览。"
			previewBtn := "切到深色预览"
			targetMode := domain.ThemeModeDark
			if currentSlot == domain.WallpaperSlotDark {
				tip = "当前界面为墨韵深色，正在编辑浅色壁纸槽位；需切到和纸浅色才能预览。"
				previewBtn = "切到浅色预览"
				targetMode = domain.ThemeModeLight
			}

			mygoui.Row().Key("wp-slot-hint-row").
				Style(style.Width(style.Fill), style.Padding(8, 10, 8, 12), style.Gap(10), style.Align(style.Center), style.Radius(tok.Metrics.RadiusSM), style.Background(toColor(pal.accentSoft)), style.BorderWidth(1), style.BorderColor(toColor(pal.accentBorder.WithAlpha(0.36)))).
				Children(func() {
					mygoui.Text(tip).Key("wp-slot-hint").
						Style(style.Grow(1), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textPrimary)))
					s.renderGhostButton(tok, pal, mp, "btn-preview-slot", previewBtn, previewBtn, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: targetMode})
					})
				})
		}

		s.renderSettingRow(tok, pal, "row-wp-actions", "壁纸文件", "支持 PNG / JPG / WebP / BMP、GIF / APNG 动图与 MP4 / MOV / MKV / WebM 静音循环视频（导入后复制到数据目录）。", func() {
			mygoui.Row().Key("wp-action-buttons").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				pickLabel := "选择并导入"
				var pickWallpaper func()
				if snap.WallpaperBusy {
					pickLabel = "处理中…"
				} else {
					pickWallpaper = func() {
						s.dispatch(domain.Action{Kind: domain.ActionPickWallpaper, WallpaperSlot: slot})
					}
				}
				s.renderChoiceChip(tok, pal, mp, "", "btn-pick-wallpaper", pickLabel, true, pickWallpaper)
				if slotID != "" {
					s.renderGhostButton(tok, pal, mp, "btn-sync-both-wallpaper", "双主题共用", "将该壁纸同时用于浅色和深色", func() {
						s.dispatch(domain.Action{Kind: domain.ActionApplyWallpaperBoth, StringValue: slotID})
					})
					s.renderGhostButton(tok, pal, mp, "btn-clear-wallpaper", "清除", "清除当前槽位壁纸", func() {
						s.dispatch(domain.Action{Kind: domain.ActionSelectWallpaper, WallpaperSlot: slot, StringValue: ""})
					})
				}
			})
		})

		mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())

		s.renderSettingRow(tok, pal, "row-wp-scrim", "遮罩浓度", "自动随浅色/深色叠加和纸暖白或墨韵暗色柔光层（0% 为无遮罩原图，默认 38%）。", func() {
			mygoui.Row().Key("wp-scrim-control").Style(style.Width(228), style.Gap(12), style.Align(style.Center)).Children(func() {
				scrimValSignal := mygoui.NewSignal(s.scrimVal)
				mygoui.Slider(scrimValSignal, domain.MinWallpaperScrimOpacity, domain.MaxWallpaperScrimOpacity).Key("slider-wp-scrim").OnPress(s.controlPress).
					Step(0.01).
					Style(style.Grow(1)).
					Label("遮罩浓度").
					OnChange(func() {
						s.scrimVal = scrimValSignal.Peek()
						val := math.Round(s.scrimVal*100) / 100
						s.lastSnapScrim = val
						s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperScrim, FloatValue: val})
					})

				mygoui.Text(func() string { return fmt.Sprintf("%.0f%%", scrimValSignal.Get()*100) }).
					Style(style.Width(44), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
			})
		})

		s.renderSettingRow(tok, pal, "row-wp-blur", "高斯模糊", "让壁纸呈现柔和的宣纸质感（0–32 px）。", func() {
			mygoui.Row().Key("wp-blur-control").Style(style.Width(228), style.Gap(12), style.Align(style.Center)).Children(func() {
				blurValSignal := mygoui.NewSignal(s.blurVal)
				mygoui.Slider(blurValSignal, domain.MinWallpaperBlur, domain.MaxWallpaperBlur).Key("slider-wp-blur").OnPress(s.controlPress).
					Step(1).
					Style(style.Grow(1)).
					Label("高斯模糊").
					OnChange(func() {
						s.blurVal = blurValSignal.Peek()
						val := math.Round(s.blurVal)
						s.lastSnapBlur = val
						s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperBlur, FloatValue: val})
					})

				mygoui.Textf("%.0f px", blurValSignal).
					Style(style.Width(44), style.TextAlign(style.End), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))
			})
		})

		mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())

		s.renderSettingRow(tok, pal, "row-wp-fit", "填充方式", "铺满裁剪适合横竖比接近的画面，完整适应保留整幅构图。", func() {
			mygoui.Row().Key("wp-fit-group").Style(style.Gap(6)).Children(func() {
				s.renderChoiceChip(tok, pal, mp, "wp-fit", "fit-cover", "铺满裁剪", wp.Fit == domain.WallpaperFitCover, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperFit, WallpaperFit: domain.WallpaperFitCover})
				})
				s.renderChoiceChip(tok, pal, mp, "wp-fit", "fit-contain", "完整适应", wp.Fit == domain.WallpaperFitContain, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperFit, WallpaperFit: domain.WallpaperFitContain})
				})
			})
		})

		s.renderSettingRow(tok, pal, "row-wp-anchor", "焦点位置", "控制裁剪或留白时的对齐锚点，例如选择“上中”避免裁掉人物头部。", func() {
			mygoui.Row().Key("wp-anchor-wrap").Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				mygoui.Text(anchorLabel(wp.AnchorX, wp.AnchorY)).
					Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)))

				mygoui.Column().Key("wp-anchor-grid").
					Style(style.Padding(5, 5, 5, 5), style.Gap(4), style.Radius(tok.Metrics.RadiusSM), style.Background(toColor(pal.controlBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder))).
					Children(func() {
						for rIdx, row := range anchorGrid {
							mygoui.Row().Key(fmt.Sprintf("anchor-row-%d", rIdx)).Style(style.Gap(4)).Children(func() {
								for _, cell := range row {
									targetX, targetY := cell.x, cell.y
									selected := math.Abs(wp.AnchorX-targetX) < 0.1 && math.Abs(wp.AnchorY-targetY) < 0.1
									dot := mygoui.Box().Key("anchor-"+cell.key).
										Style(style.Width(19), style.Height(19), style.Radius(4), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center)).Role(mygoui.RoleButton).
										Label(cell.label).
										Focusable()

									bg := pal.controlBg
									border := pal.controlBorder

									if selected {
										bg = pal.accentSoft
										border = pal.accentBorder
									} else {
										dot.Style(pal.feedback, style.Hover(style.BorderColor(toColor(pal.borderStrong))))
									}

									dot.Style(style.Background(toColor(bg)), style.BorderWidth(1), style.BorderColor(toColor(border))).Style(mp.hoverColors.attr())
									dot.OnClick(func() {
										s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperAnchor, FloatX: targetX, FloatY: targetY})
									})
									dot.Children(func() {
										pipColor := pal.textMuted.WithAlpha(0.70)
										pipSize := float32(4)
										if selected {
											pipColor = pal.accent
											pipSize = 6
										}

										mygoui.Box().Style(style.Width(pipSize), style.Height(pipSize), style.Radius(tok.Metrics.RadiusPill), style.Background(toColor(pipColor)))
									})
								}
							})
						}
					})
			})
		})

		s.renderSettingRow(tok, pal, "row-wp-overlay", "同步用于正在播放浮层", "开启后，播放页以壁纸为背景，不叠加主界面或流体效果。", func() {
			label := "仅主界面"
			if wp.ApplyToNowPlaying {
				label = "已同步浮层"
			}
			next := !wp.ApplyToNowPlaying
			s.renderChoiceChip(tok, pal, mp, "", "toggle-wp-overlay", label, wp.ApplyToNowPlaying, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperOverlay, BoolValue: next})
			})
		})

		mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())

		s.renderWallpaperHistory(tok, pal, mp, snap, slot, slotID)
	})
}

func (s *Shell) renderWallpaperHistory(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, slot domain.WallpaperSlot, activeSlotID string) {
	slotName := "浅色壁纸"
	if slot == domain.WallpaperSlotDark {
		slotName = "深色壁纸"
	}
	mygoui.Column().Key("wp-history-section").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
		mygoui.Row().Key("wp-history-header").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			mygoui.Text("历史壁纸").
				Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

			mygoui.Text("点击应用到："+slotName).
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.accent)))
			mygoui.Spacer()

			mygoui.Textf("%d 项", len(snap.Wallpapers)).
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
		})

		if len(snap.Wallpapers) == 0 {
			mygoui.Text("尚未导入壁纸。点击上方“选择并导入”添加本地图片、动图或视频。").Key("wp-history-empty").
				Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)), style.Padding(4, 0, 2, 0))
			return
		}

		mygoui.Row().Key("wp-history-grid").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
			for _, item := range snap.Wallpapers {
				s.renderWallpaperCard(tok, pal, mp, snap.Settings.Wallpaper, item, slot, item.ID == activeSlotID, snap.WallpaperBusy)
			}
		})
	})
}

func (s *Shell) renderWallpaperCard(tok theme.Tokens, pal uiPalette, mp motionProfile, wp domain.WallpaperSettings, item domain.WallpaperItem, slot domain.WallpaperSlot, selectedForSlot, busy bool) {
	itemID := item.ID
	itemName := item.Name
	border := pal.controlBorder
	if selectedForSlot {
		border = pal.accentBorder
	}

	var thumb mygoui.ImageSource
	if s.media != nil {
		thumb = s.media.Thumb(itemID)
	}

	kindBadge := ""
	switch item.Kind {
	case domain.WallpaperKindAnimated:
		kindBadge = strings.ToUpper(item.Ext)
	case domain.WallpaperKindVideo:
		kindBadge = "视频"
	}

	isLight := wp.LightID == itemID
	isDark := wp.DarkID == itemID
	slotBadge := ""
	switch {
	case isLight && isDark:
		slotBadge = "浅 · 深"
	case isLight:
		slotBadge = "浅"
	case isDark:
		slotBadge = "深"
	}

	mygoui.Column().Key("wp-card-"+itemID).
		Style(style.Width(160), style.Radius(tok.Metrics.RadiusMD), style.Background(toColor(pal.controlBg)), style.BorderWidth(1), style.BorderColor(toColor(border)), style.Overflow(style.Clip)).
		Style(mp.hoverColors.attr()).
		Children(func() {
			preview := mygoui.Box().Key("wp-card-select-"+itemID).
				Style(style.Width(style.Fill), style.Height(88), style.Background(toColor(pal.artworkBg)), style.Overflow(style.Clip), style.Cursor(style.CursorPointer)).
				Role(mygoui.RoleButton).
				Label("使用壁纸 " + itemName).
				Focusable()
			if item.ThumbFile != "" {
				s.collectionArt.observe(preview, tok.Metrics.SpaceXL, func() {
					s.collectionArt.wallpapers = append(s.collectionArt.wallpapers, item)
				})
			}
			preview.OnClick(func() {
				s.dispatch(domain.Action{Kind: domain.ActionSelectWallpaper, WallpaperSlot: slot, StringValue: itemID})
			})
			preview.Group().Children(func() {
				if thumb != nil {
					img := mygoui.Image(func() mygoui.ImageSource { return thumb }).Fit(mygoui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))

					if !mp.reduced {
						img.Style(style.GroupHover(style.Scale(1.04)), mygoui.Animate(&mygoui.Transition{Pose: true, Animation: mp.hoverPose}))
					}
				} else {
					mygoui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(2)).Children(func() {
						label := strings.ToUpper(item.Ext)
						if item.Kind == domain.WallpaperKindVideo {
							label = "VIDEO · " + label
						}

						mygoui.Text(label).
							Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.textSecondary)))
					})
				}

				if slotBadge != "" {
					mygoui.Box().Key("wp-slot-badge-"+itemID).
						Style(style.Position(style.Absolute), style.Top(6), style.Left(6), style.Padding(2, 7, 2, 7), style.Radius(4), style.Background(toColor(pal.accent.WithAlpha(0.92)))).
						Children(func() {
							mygoui.Text(slotBadge).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(toColor(pal.textOnAccent)))
						})
				}
				if kindBadge != "" {
					mygoui.Box().Key("wp-kind-badge-"+itemID).
						Style(style.Position(style.Absolute), style.Top(6), style.Right(6), style.Padding(2, 7, 2, 7), style.Radius(4), style.Background(toColor(tok.Colors.WindowBg.WithAlpha(0.84)))).
						Children(func() {
							mygoui.Text(kindBadge).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(toColor(pal.textPrimary)))
						})
				}
			})

			mygoui.Row().Key("wp-card-meta-"+itemID).
				Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 6, 0, 8), style.Gap(4), style.Align(style.Center)).
				Children(func() {
					mygoui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
						mygoui.Text(itemName).
							Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)))
					})
					delKey := "wp-card-del-" + itemID
					armed := s.confirmActionKey == delKey && time.Now().Before(s.confirmActionUntil)
					delText := "删"
					delAria := "删除壁纸 " + itemName
					if armed {
						delText = "确认"
						delAria = "再次点击确认删除壁纸 " + itemName
					}
					delBtn := mygoui.Box().Key(delKey).
						Style(style.NoShrink(true), style.Padding(2, 6, 2, 6), style.Radius(4), style.Cursor(style.CursorPointer)).
						Role(mygoui.RoleButton).
						Label(delAria).
						Focusable().
						Disabled(busy)
					delColor := pal.textMuted

					delBtn.Group().Style(pal.feedback)
					if armed {
						delBtn.Style(style.Background(toColor(pal.controlHoverBg)))
						delColor = tok.Colors.Danger
					}
					delBtn.OnClick(func() {
						if busy {
							return
						}
						if s.confirmActionKey == delKey && time.Now().Before(s.confirmActionUntil) {
							s.confirmActionKey = ""
							s.confirmActionUntil = time.Time{}
							s.dispatch(domain.Action{Kind: domain.ActionDeleteWallpaper, StringValue: itemID})
							return
						}
						s.confirmActionKey = delKey
						s.confirmActionUntil = time.Now().Add(confirmActionWindow)
					})
					delBtn.Children(func() {
						mygoui.Text(delText).Style(style.FontSize(11.5), style.TextColor(toColor(delColor)))
					})
				})
		})
}
