package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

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

func (s *Shell) renderWallpaperBackdrop(c *mygoui.Context, tok theme.Tokens, mp motionProfile, wp domain.WallpaperSettings, activeID string, media WallpaperMedia, usePlaybackWallpaper bool) {
	mygoui.Box(c.Key("wallpaper-stage")).
		Absolute().
		Top(0).
		Right(0).
		Bottom(0).
		Left(0).
		ZIndex(0).
		IgnoreInput(true).
		Clip().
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
				mygoui.Box(c.Key("wp-layer-" + activeID)).
					Absolute().
					Top(0).
					Right(0).
					Bottom(0).
					Left(0).
					Clip().
					Transition(mp.wallpaperCrossfade).
					Children(func() {
						var elem mygoui.Element
						if media.Video != nil {
							elem = mygoui.Video(c.Key("wp-video-"+activeID), media.Video)
						} else {
							elem = mygoui.Image(c.Key("wp-image-"+activeID), media.Image)
						}
						elem.Absolute().
							Top(-pad).
							Right(-pad).
							Bottom(-pad).
							Left(-pad).
							Fit(fit).
							ObjectPosition(ax, ay)
						if blur > 0.1 {
							elem.Blur(blur)
						}
					})

				// Now Playing applies its own uniform scrim to this same image or video.
				if usePlaybackWallpaper {
					return
				}
				scrim := tok.Colors.WindowBg.WithAlpha(float32(wp.ScrimOpacity))
				mygoui.Box(c.Key("wallpaper-scrim")).
					Absolute().
					Top(0).
					Right(0).
					Bottom(0).
					Left(0).
					Background(toColor(scrim)).
					Transition(mp.surfaceColors)

				// Soft horizontal and bottom directional veils feather sidebar, card column,
				// and player bar straight into the wallpaper with zero hard seams or backdrop blur copies.
				base := tok.Colors.WindowBg
				ha := tok.Colors.VeilHorizontalAlphas
				mygoui.Box(c.Key("wallpaper-veil-h")).
					Absolute().
					Top(0).
					Right(0).
					Bottom(0).
					Left(0).
					LinearGradient(mygoui.LinearGradient{
						Angle: 90,
						Stops: []mygoui.GradientStop{
							{Color: toColor(base.WithAlpha(ha[0])), At: 0.00},
							{Color: toColor(base.WithAlpha(ha[1])), At: 0.19},
							{Color: toColor(base.WithAlpha(ha[2])), At: 0.35},
							{Color: toColor(base.WithAlpha(ha[3])), At: 0.64},
							{Color: toColor(base.WithAlpha(ha[4])), At: 1.00},
						},
					})

				ba := tok.Colors.VeilBottomAlphas
				mygoui.Box(c.Key("wallpaper-veil-b")).
					Absolute().
					Right(0).
					Bottom(0).
					Left(0).
					Height(148).
					LinearGradient(mygoui.LinearGradient{
						Angle: 0,
						Stops: []mygoui.GradientStop{
							{Color: toColor(base.WithAlpha(ba[0])), At: 0.00},
							{Color: toColor(base.WithAlpha(ba[1])), At: 0.52},
							{Color: toColor(base.WithAlpha(ba[2])), At: 1.00},
						},
					})
			}
		})
}

func (s *Shell) renderWallpaperSettingsCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	wp := snap.Settings.Wallpaper
	slot := s.activeEditSlot(tok)
	slotID := wp.IDForSlot(slot)
	currentSlot := domain.WallpaperSlotLight
	if tok.IsDark() {
		currentSlot = domain.WallpaperSlotDark
	}

	s.renderSettingsCard(c, tok, pal, mp, "settings-wallpaper", "自定义壁纸", func() {
		s.renderSettingRow(c, tok, pal, "row-wp-slot", "当前编辑槽位", "和纸浅色与墨韵深色可分别绑定不同壁纸，切换主题时自动平滑交叉过渡。", func() {
			mygoui.Row(c.Key("wp-slot-group")).Gap(6).Children(func() {
				s.renderChoiceChip(c, tok, pal, mp, "wp-slot", "slot-light", "浅色壁纸", slot == domain.WallpaperSlotLight, func() {
					s.editSlot = domain.WallpaperSlotLight
				})
				s.renderChoiceChip(c, tok, pal, mp, "wp-slot", "slot-dark", "深色壁纸", slot == domain.WallpaperSlotDark, func() {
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
			mygoui.Row(c.Key("wp-slot-hint-row")).
				FillWidth().
				Padding(8, 10, 8, 12).
				Gap(10).
				AlignItems(mygoui.Center).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(pal.accentSoft)).
				Border(1, toColor(pal.accentBorder.WithAlpha(0.36))).
				Children(func() {
					mygoui.Text(c.Key("wp-slot-hint"), tip).
						Grow(1).
						FontSize(tok.Metrics.FontXS).
						TextColor(toColor(pal.textPrimary))
					s.renderGhostButton(c, tok, pal, mp, "btn-preview-slot", previewBtn, previewBtn, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetThemeMode, ThemeMode: targetMode})
					})
				})
		}

		s.renderSettingRow(c, tok, pal, "row-wp-actions", "壁纸文件", "支持 PNG / JPG / WebP / BMP、GIF / APNG 动图与 MP4 / MOV / MKV / WebM 静音循环视频（导入后复制到数据目录）。", func() {
			mygoui.Row(c.Key("wp-action-buttons")).Gap(8).AlignItems(mygoui.Center).Children(func() {
				pickLabel := "选择并导入"
				var pickWallpaper func()
				if snap.WallpaperBusy {
					pickLabel = "处理中…"
				} else {
					pickWallpaper = func() {
						s.dispatch(domain.Action{Kind: domain.ActionPickWallpaper, WallpaperSlot: slot})
					}
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-pick-wallpaper", pickLabel, true, pickWallpaper)
				if slotID != "" {
					s.renderGhostButton(c, tok, pal, mp, "btn-sync-both-wallpaper", "双主题共用", "将该壁纸同时用于浅色和深色", func() {
						s.dispatch(domain.Action{Kind: domain.ActionApplyWallpaperBoth, StringValue: slotID})
					})
					s.renderGhostButton(c, tok, pal, mp, "btn-clear-wallpaper", "清除", "清除当前槽位壁纸", func() {
						s.dispatch(domain.Action{Kind: domain.ActionSelectWallpaper, WallpaperSlot: slot, StringValue: ""})
					})
				}
			})
		})

		mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)

		s.renderSettingRow(c, tok, pal, "row-wp-scrim", "遮罩浓度", "自动随浅色/深色叠加和纸暖白或墨韵暗色柔光层（0% 为无遮罩原图，默认 38%）。", func() {
			mygoui.Row(c.Key("wp-scrim-control")).Width(228).Gap(12).AlignItems(mygoui.Center).Children(func() {
				mygoui.Slider(c.Key("slider-wp-scrim"), &s.scrimVal, domain.MinWallpaperScrimOpacity, domain.MaxWallpaperScrimOpacity).
					Step(0.01).
					Grow(1).
					Label("遮罩浓度").
					OnChange(func() {
						val := math.Round(s.scrimVal*100) / 100
						s.lastSnapScrim = val
						s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperScrim, FloatValue: val})
					})
				mygoui.Textf(c, "%d%%", int(math.Round(s.scrimVal*100))).
					Width(44).
					TextAlign(mygoui.End).
					FontSize(tok.Metrics.FontSM).
					TextColor(toColor(pal.textSecondary))
			})
		})

		s.renderSettingRow(c, tok, pal, "row-wp-blur", "高斯模糊", "让壁纸呈现柔和的宣纸质感（0–32 px）。", func() {
			mygoui.Row(c.Key("wp-blur-control")).Width(228).Gap(12).AlignItems(mygoui.Center).Children(func() {
				mygoui.Slider(c.Key("slider-wp-blur"), &s.blurVal, domain.MinWallpaperBlur, domain.MaxWallpaperBlur).
					Step(1).
					Grow(1).
					Label("高斯模糊").
					OnChange(func() {
						val := math.Round(s.blurVal)
						s.lastSnapBlur = val
						s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperBlur, FloatValue: val})
					})
				mygoui.Textf(c, "%d px", int(math.Round(s.blurVal))).
					Width(44).
					TextAlign(mygoui.End).
					FontSize(tok.Metrics.FontSM).
					TextColor(toColor(pal.textSecondary))
			})
		})

		mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)

		s.renderSettingRow(c, tok, pal, "row-wp-fit", "填充方式", "铺满裁剪适合横竖比接近的画面，完整适应保留整幅构图。", func() {
			mygoui.Row(c.Key("wp-fit-group")).Gap(6).Children(func() {
				s.renderChoiceChip(c, tok, pal, mp, "wp-fit", "fit-cover", "铺满裁剪", wp.Fit == domain.WallpaperFitCover, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperFit, WallpaperFit: domain.WallpaperFitCover})
				})
				s.renderChoiceChip(c, tok, pal, mp, "wp-fit", "fit-contain", "完整适应", wp.Fit == domain.WallpaperFitContain, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperFit, WallpaperFit: domain.WallpaperFitContain})
				})
			})
		})

		s.renderSettingRow(c, tok, pal, "row-wp-anchor", "焦点位置", "控制裁剪或留白时的对齐锚点，例如选择“上中”避免裁掉人物头部。", func() {
			mygoui.Row(c.Key("wp-anchor-wrap")).Gap(12).AlignItems(mygoui.Center).Children(func() {
				mygoui.Text(c, anchorLabel(wp.AnchorX, wp.AnchorY)).
					FontSize(tok.Metrics.FontSM).
					TextColor(toColor(pal.textSecondary))
				mygoui.Column(c.Key("wp-anchor-grid")).
					Padding(5, 5, 5, 5).
					Gap(4).
					Radius(tok.Metrics.RadiusSM).
					Background(toColor(pal.controlBg)).
					Border(1, toColor(pal.controlBorder)).
					Children(func() {
						for rIdx, row := range anchorGrid {
							mygoui.Row(c.Key(fmt.Sprintf("anchor-row-%d", rIdx))).Gap(4).Children(func() {
								for _, cell := range row {
									targetX, targetY := cell.x, cell.y
									selected := math.Abs(wp.AnchorX-targetX) < 0.1 && math.Abs(wp.AnchorY-targetY) < 0.1
									dot := mygoui.Box(c.Key("anchor-" + cell.key)).
										Width(19).
										Height(19).
										Radius(4).
										Cursor(mygoui.CursorPointer).
										Role(mygoui.RoleButton).
										Label(cell.label).
										Focusable().
										Center()
									bg := pal.controlBg
									border := pal.controlBorder
									if selected {
										bg = pal.accentSoft
										border = pal.accentBorder
									} else if dot.Hovered() {
										bg = pal.controlHoverBg
										border = pal.borderStrong
									}
									dot.Background(toColor(bg)).Border(1, toColor(border)).Transition(mp.hoverColors)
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
										mygoui.Box(c).Width(pipSize).Height(pipSize).Radius(tok.Metrics.RadiusPill).Background(toColor(pipColor))
									})
								}
							})
						}
					})
			})
		})

		s.renderSettingRow(c, tok, pal, "row-wp-overlay", "同步用于正在播放浮层", "开启后，播放页以壁纸为背景，不叠加主界面或流体效果。", func() {
			label := "仅主界面"
			if wp.ApplyToNowPlaying {
				label = "已同步浮层"
			}
			next := !wp.ApplyToNowPlaying
			s.renderChoiceChip(c, tok, pal, mp, "", "toggle-wp-overlay", label, wp.ApplyToNowPlaying, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetWallpaperOverlay, BoolValue: next})
			})
		})

		mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)

		s.renderWallpaperHistory(c, tok, pal, mp, snap, slot, slotID)
	})
}

func (s *Shell) renderWallpaperHistory(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, slot domain.WallpaperSlot, activeSlotID string) {
	slotName := "浅色壁纸"
	if slot == domain.WallpaperSlotDark {
		slotName = "深色壁纸"
	}
	mygoui.Column(c.Key("wp-history-section")).FillWidth().Gap(10).Children(func() {
		mygoui.Row(c.Key("wp-history-header")).FillWidth().AlignItems(mygoui.Center).Gap(8).Children(func() {
			mygoui.Text(c, "历史壁纸").
				FontSize(tok.Metrics.FontSM).
				FontWeight(600).
				TextColor(toColor(pal.textPrimary))
			mygoui.Text(c, "点击应用到："+slotName).
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.accent))
			mygoui.Spacer(c)
			mygoui.Textf(c, "%d 项", len(snap.Wallpapers)).
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted))
		})

		if len(snap.Wallpapers) == 0 {
			mygoui.Text(c.Key("wp-history-empty"), "尚未导入壁纸。点击上方“选择并导入”添加本地图片、动图或视频。").
				FontSize(tok.Metrics.FontSM).
				TextColor(toColor(pal.textMuted)).
				Padding(4, 0, 2, 0)
			return
		}

		mygoui.Row(c.Key("wp-history-grid")).FillWidth().Wrap().Gap(12).Children(func() {
			for _, item := range snap.Wallpapers {
				s.renderWallpaperCard(c, tok, pal, mp, snap.Settings.Wallpaper, item, slot, item.ID == activeSlotID, snap.WallpaperBusy)
			}
		})
	})
}

func (s *Shell) renderWallpaperCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, wp domain.WallpaperSettings, item domain.WallpaperItem, slot domain.WallpaperSlot, selectedForSlot, busy bool) {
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

	mygoui.Column(c.Key("wp-card-"+itemID)).
		Width(160).
		Radius(tok.Metrics.RadiusMD).
		Background(toColor(pal.controlBg)).
		Border(1, toColor(border)).
		Clip().
		Transition(mp.hoverColors).
		Children(func() {
			preview := mygoui.Box(c.Key("wp-card-select-" + itemID)).
				FillWidth().
				Height(88).
				Background(toColor(pal.artworkBg)).
				Clip().
				Cursor(mygoui.CursorPointer).
				Role(mygoui.RoleButton).
				Label("使用壁纸 " + itemName).
				Focusable()
			preview.OnClick(func() {
				s.dispatch(domain.Action{Kind: domain.ActionSelectWallpaper, WallpaperSlot: slot, StringValue: itemID})
			})
			preview.Children(func() {
				if thumb != nil {
					img := mygoui.Image(c, thumb).Fill().Fit(mygoui.Cover)
					if preview.Hovered() && !mp.reduced {
						img.AnimatePose(mygoui.Pose{Scale: 1.04}, mp.hoverPose)
					} else if !mp.reduced {
						img.AnimatePose(mygoui.Pose{}, mp.hoverPose)
					}
				} else {
					mygoui.Column(c).Fill().Center().Gap(2).Children(func() {
						label := strings.ToUpper(item.Ext)
						if item.Kind == domain.WallpaperKindVideo {
							label = "VIDEO · " + label
						}
						mygoui.Text(c, label).
							FontSize(tok.Metrics.FontXS).
							FontWeight(600).
							TextColor(toColor(pal.textSecondary))
					})
				}

				if slotBadge != "" {
					mygoui.Box(c.Key("wp-slot-badge-"+itemID)).
						Absolute().
						Top(6).
						Left(6).
						Padding(2, 7, 2, 7).
						Radius(4).
						Background(toColor(pal.accent.WithAlpha(0.92))).
						Children(func() {
							mygoui.Text(c, slotBadge).FontSize(11).FontWeight(600).TextColor(toColor(pal.textOnAccent))
						})
				}
				if kindBadge != "" {
					mygoui.Box(c.Key("wp-kind-badge-"+itemID)).
						Absolute().
						Top(6).
						Right(6).
						Padding(2, 7, 2, 7).
						Radius(4).
						Background(toColor(tok.Colors.WindowBg.WithAlpha(0.84))).
						Children(func() {
							mygoui.Text(c, kindBadge).FontSize(11).FontWeight(500).TextColor(toColor(pal.textPrimary))
						})
				}
			})

			mygoui.Row(c.Key("wp-card-meta-"+itemID)).
				FillWidth().
				Height(32).
				Padding(0, 6, 0, 8).
				Gap(4).
				AlignItems(mygoui.Center).
				Children(func() {
					mygoui.Box(c).Grow(1).Shrink(1).MinWidth(0).ClipX().Children(func() {
						mygoui.Text(c, itemName).
							FillWidth().
							SingleLine().
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textSecondary))
					})
					delKey := "wp-card-del-" + itemID
					armed := s.confirmActionKey == delKey && time.Now().Before(s.confirmActionUntil)
					delText := "删"
					delAria := "删除壁纸 " + itemName
					if armed {
						delText = "确认"
						delAria = "再次点击确认删除壁纸 " + itemName
					}
					delBtn := mygoui.Box(c.Key(delKey)).
						Shrink(0).
						Padding(2, 6, 2, 6).
						Radius(4).
						Cursor(mygoui.CursorPointer).
						Role(mygoui.RoleButton).
						Label(delAria).
						Focusable().
						Disabled(busy)
					delColor := pal.textMuted
					if armed || delBtn.Hovered() {
						delBtn.Background(toColor(pal.controlHoverBg))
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
						mygoui.Text(c, delText).FontSize(11.5).TextColor(toColor(delColor))
					})
				})
		})
}
