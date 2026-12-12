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

func (s *Shell) syncPluginDraft(info domain.PluginInfo) {
	id := info.Manifest.ID
	fields := info.Manifest.Settings
	sigParts := make([]string, 0, len(fields)+1)
	sigParts = append(sigParts, id)
	for _, f := range fields {
		sigParts = append(sigParts, f.Key+"="+info.Settings[f.Key])
	}
	sig := strings.Join(sigParts, "\x00")
	if s.pluginDraftID == id && s.pluginDraftSig == sig && len(s.pluginDraftVals) == len(fields) {
		return
	}
	samePlugin := s.pluginDraftID == id
	prevSecrets := map[string]string{}
	if samePlugin {
		for i, k := range s.pluginDraftKeys {
			if i < len(s.pluginDraftSecs) && s.pluginDraftSecs[i] != "" {
				prevSecrets[k] = s.pluginDraftSecs[i]
			}
		}
	} else {
		s.localHostDraft = ""
	}
	s.pluginDraftID = id
	s.pluginDraftSig = sig
	s.pluginDraftKeys = make([]string, len(fields))
	s.pluginDraftVals = make([]string, len(fields))
	s.pluginDraftSecs = make([]string, len(fields))
	for i, f := range fields {
		s.pluginDraftKeys[i] = f.Key
		if f.Type == domain.SettingSecret {
			s.pluginDraftSecs[i] = prevSecrets[f.Key]
			continue
		}
		if v, ok := info.Settings[f.Key]; ok {
			s.pluginDraftVals[i] = v
		} else {
			s.pluginDraftVals[i] = f.Default
		}
	}
}

// legacyCommunityTab is the retired standalone tab ID still found in snapshots
// created by older builds; it now maps onto the merged market tab.
const legacyCommunityTab domain.PluginsTab = "community"

func (s *Shell) renderPluginsPage(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	activeTab := snap.Market.Tab
	if activeTab == legacyCommunityTab {
		// Community discovery used to be a separate tab; keep legacy snapshots
		// on the merged marketplace tab instead of falling back to "installed".
		activeTab = domain.PluginsTabMarket
	}
	if !activeTab.Valid() {
		activeTab = domain.PluginsTabInstalled
	}
	updateCount := countMarketUpdates(snap)
	installedLabel := fmt.Sprintf("已安装（%d）", len(snap.Plugins))
	if updateCount > 0 {
		installedLabel = fmt.Sprintf("已安装（%d · %d 更新）", len(snap.Plugins), updateCount)
	}
	marketLabel := "插件市场"
	if n := len(snap.Market.Entries) + len(snap.Market.Community.Repos); n > 0 {
		marketLabel = fmt.Sprintf("插件市场（%d）", n)
	}
	sourcesLabel := "订阅源"
	if len(snap.Market.Sources) > 0 {
		sourcesLabel = fmt.Sprintf("订阅源（%d）", len(snap.Market.Sources))
	}

	mygoui.Column(c.Key("plugins-root")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		mygoui.Row(c.Key("plugins-tabs")).FillWidth().Wrap().Gap(6).AlignItems(mygoui.Center).Children(func() {
			s.renderChoiceChip(c, tok, pal, mp, "plugins-tab", "ptab-installed", installedLabel, activeTab == domain.PluginsTabInstalled, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetPluginsTab, PluginsTab: domain.PluginsTabInstalled})
			})
			s.renderChoiceChip(c, tok, pal, mp, "plugins-tab", "ptab-market", marketLabel, activeTab == domain.PluginsTabMarket, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetPluginsTab, PluginsTab: domain.PluginsTabMarket})
			})
			s.renderChoiceChip(c, tok, pal, mp, "plugins-tab", "ptab-sources", sourcesLabel, activeTab == domain.PluginsTabSources, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetPluginsTab, PluginsTab: domain.PluginsTabSources})
			})
		})

		if snap.ImportPreview != nil {
			s.renderImportPreviewCard(c, tok, pal, mp, *snap.ImportPreview)
		}

		switch activeTab {
		case domain.PluginsTabMarket:
			s.renderMarketTab(c, tok, pal, mp, snap)
			return
		case domain.PluginsTabSources:
			s.renderMarketSourcesTab(c, tok, pal, mp, snap)
			return
		}

		mygoui.Row(c.Key("plugins-toolbar")).FillWidth().Wrap().Gap(8).AlignItems(mygoui.Center).Children(func() {
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-import-plugin-folder", "导入文件夹", true, func() {
				s.dispatch(domain.Action{Kind: domain.ActionImportPluginFolder})
			})
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-import-plugin-zip", "导入 ZIP", false, func() {
				s.dispatch(domain.Action{Kind: domain.ActionImportPluginZip})
			})
			s.renderGhostButton(c, tok, pal, mp, "btn-reload-all-plugins", "重新扫描", "重新扫描插件目录", func() {
				s.dispatch(domain.Action{Kind: domain.ActionReloadAllPlugins})
			})
			s.renderGhostButton(c, tok, pal, mp, "btn-open-plugins-dir", "打开插件目录", "在资源管理器打开插件目录", func() {
				s.dispatch(domain.Action{Kind: domain.ActionOpenPluginsDir})
			})
			mygoui.Spacer(c)
			mygoui.Textf(c, "已发现 %d 个", len(snap.Plugins)).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
		})

		if len(snap.Plugins) == 0 {
			card := s.newSurfaceCard(c.Key("plugins-empty-card"), tok, pal, mp)
			card.Children(func() {
				mygoui.Text(c, "PLUGINS · V1 SANDBOX").FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.accent))
				mygoui.Text(c, "尚未安装第三方音源或歌词插件。点击上方“导入文件夹”或“导入 ZIP”，或直接将 .zip 压缩包 / 插件文件夹拖入窗口，安装前会自动校验 plugin.json（含 MyGo Music 兼容转换）并展示权限清单。仓库内附带零抓取的 Mock Catalog 与 Subsonic / Navidrome 插件，可在“插件市场”内置示例源中直接安装体验。").
					FontSize(tok.Metrics.FontBody).
					TextColor(toColor(pal.textSecondary)).
					LineHeight(1.7)
				mygoui.Text(c, "安全边界：每个插件运行在独立 goja JS 沙盒中并受超时中断保护；外部子进程默认永久关闭；网络请求强制命中白名单并拦截内网 SSRF；敏感凭据仅存系统密钥环。").
					FontSize(tok.Metrics.FontXS).
					TextColor(toColor(pal.textMuted)).
					LineHeight(1.6)
			})
			return
		}

		var selected *domain.PluginInfo
		for i := range snap.Plugins {
			if snap.Plugins[i].Manifest.ID == snap.SelectedPluginID {
				selected = &snap.Plugins[i]
				break
			}
		}
		if selected == nil {
			selected = &snap.Plugins[0]
		}

		mygoui.Row(c.Key("plugins-split")).FillWidth().Gap(tok.Metrics.SpaceMD).AlignItems(mygoui.Start).Children(func() {
			mygoui.Column(c.Key("plugins-list")).Width(238).Shrink(0).Gap(8).Children(func() {
				for _, p := range snap.Plugins {
					pid := p.Manifest.ID
					active := pid == selected.Manifest.ID
					item := mygoui.Column(c.Key("plugin-item-"+pid)).
						FillWidth().
						Padding(12, 14, 12, 14).
						Gap(4).
						Radius(tok.Metrics.RadiusMD).
						Cursor(mygoui.CursorPointer).
						Role(mygoui.RoleButton).
						Label("查看插件 " + p.Manifest.Name).
						Focusable()
					bg := pal.cardBg
					border := pal.border
					if active {
						bg = pal.accentSoft
						border = pal.accentBorder
					} else if item.Hovered() {
						bg = pal.controlHoverBg
					}
					item.Background(toColor(bg)).Border(1, toColor(border)).Transition(mp.hoverColors)
					item.OnClick(func() {
						s.dispatch(domain.Action{Kind: domain.ActionSelectPlugin, PluginID: pid})
					})
					item.ClipX().AlignItems(mygoui.Stretch).Children(func() {
						mygoui.Text(c, p.Manifest.Name).
							FillWidth().
							SingleLine().
							FontSize(tok.Metrics.FontSM).
							FontWeight(600).
							TextColor(toColor(pal.textPrimary))
						statusText := "已停用"
						statusCol := pal.textMuted
						switch {
						case p.LastError != "":
							statusText = "加载异常"
							statusCol = tok.Colors.Danger
						case p.Loaded:
							statusText = "运行中"
							statusCol = pal.accent
						}
						metaText := statusText
						if p.Manifest.Version != "" {
							metaText = fmt.Sprintf("v%s · %s", p.Manifest.Version, statusText)
						}
						if upd, hasUpd := findMarketUpdate(snap, pid); hasUpd {
							metaText += " · 可更新 v" + upd.Version
						}
						if p.Manifest.Runtime == domain.PluginRuntimeMyGoMusic {
							metaText += " · MyGo 兼容"
						}
						mygoui.Text(c, metaText).FontSize(tok.Metrics.FontXS).TextColor(toColor(statusCol))
					})
				}
			})

			mygoui.Column(c.Key("plugin-detail-wrap")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				s.renderPluginDetailCard(c, tok, pal, mp, snap, *selected)
			})
		})
	})
}

func (s *Shell) renderImportPreviewCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, prev domain.PluginImportPreview) {
	mf := prev.Manifest
	card := mygoui.Column(c.Key("plugin-import-preview")).
		FillWidth().
		Padding(20, 22, 20, 22).
		Gap(12).
		Background(toColor(tok.Colors.NoticeBg)).
		Border(1, toColor(pal.accentBorder)).
		Radius(tok.Metrics.RadiusLG)
	card.Children(func() {
		kindText := "本地文件夹"
		if prev.IsZip {
			kindText = "ZIP 压缩包"
		}
		mygoui.Row(c).FillWidth().AlignItems(mygoui.Center).Gap(8).Children(func() {
			mygoui.Text(c, "权限预览 · 待确认安装").FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.accent))
			mygoui.Spacer(c)
			mygoui.Textf(c, "%s · %d 个文件 · %s", kindText, prev.FileCount, formatBytes(prev.TotalBytes)).
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted))
		})
		mygoui.Textf(c, "%s（%s · v%s）", mf.Name, mf.ID, mf.Version).
			FontSize(tok.Metrics.FontHeading).
			FontWeight(600).
			TextColor(toColor(pal.textPrimary))
		if mf.Description != "" {
			mygoui.Text(c, mf.Description).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary)).LineHeight(1.55)
		}

		netText := "无公网域名权限"
		if mf.Permissions.AllowAllPublic {
			netText = "允许访问任意公网域名（network: *，仍默认隔离本机与局域网）"
		} else if len(mf.Permissions.Network) > 0 {
			netText = strings.Join(mf.Permissions.Network, "，")
		}
		localText := "禁止"
		if mf.Permissions.LocalNetwork {
			localText = "已声明（仍需安装后逐一授权地址）"
		}
		secretText := "禁止"
		if mf.Permissions.Secrets {
			secretText = "允许访问自身独立密钥环空间"
		}
		procText := "未声明（禁止）"
		if len(mf.Permissions.Process) > 0 {
			procText = "声明白名单：" + strings.Join(mf.Permissions.Process, "，") + "（安装后默认禁用，需手动授权）"
		}
		s.renderPathRow(c, tok, pal, "prev-caps", "声明能力", joinCapabilities(mf.Capabilities))
		if mf.Runtime == domain.PluginRuntimeMyGoMusic {
			s.renderPathRow(c, tok, pal, "prev-runtime", "运行兼容层", "MyGo Music 兼容模式（支持受控子进程白名单、异步定时器与扫码登录）")
		}
		s.renderPathRow(c, tok, pal, "prev-net", "域名白名单", netText)
		s.renderPathRow(c, tok, pal, "prev-local", "自定义主机授权", localText)
		s.renderPathRow(c, tok, pal, "prev-secret", "机密存储", secretText)
		s.renderPathRow(c, tok, pal, "prev-proc", "外部子进程", procText)
		if prev.FromMarket {
			sigText := "未签名（已通过 SHA-256 与索引权限一致性校验）"
			if prev.Signed {
				sigText = "已验证发布者（Ed25519 签名匹配）"
			}
			s.renderPathRow(c, tok, pal, "prev-mk-src", "市场来源", prev.MarketSourceName)
			s.renderPathRow(c, tok, pal, "prev-mk-sha", "SHA-256", shortDigest(prev.SHA256))
			s.renderPathRow(c, tok, pal, "prev-mk-sig", "发布者签名", sigText)
		}
		if len(prev.PermissionEscalations) > 0 {
			mygoui.Column(c.Key("prev-escalations")).
				FillWidth().
				Padding(10, 12, 10, 12).
				Gap(4).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(tok.Colors.Danger.WithAlpha(0.10))).
				Border(1, toColor(tok.Colors.Danger.WithAlpha(0.50))).
				Children(func() {
					mygoui.Text(c, "权限变更警示 · 请仔细确认后再更新").
						FontSize(tok.Metrics.FontXS).
						FontWeight(600).
						TextColor(toColor(tok.Colors.Danger))
					for i, esc := range prev.PermissionEscalations {
						mygoui.Text(c.Key(fmt.Sprintf("prev-esc-%d", i)), "· "+esc).
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textPrimary))
					}
				})
		}

		if prev.PendingHostAuth || len(prev.HostAuthHints) > 0 {
			mygoui.Column(c.Key("prev-host-auth-box")).
				FillWidth().
				Padding(10, 12, 10, 12).
				Gap(4).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(pal.accentSoft)).
				Border(1, toColor(pal.accentBorder)).
				Children(func() {
					mygoui.Text(c, "安装后需授权网络主机").
						FontSize(tok.Metrics.FontXS).
						FontWeight(600).
						TextColor(toColor(pal.accent))
					for i, hint := range prev.HostAuthHints {
						mygoui.Text(c.Key(fmt.Sprintf("prev-host-hint-%d", i)), "· "+hint).
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textPrimary)).
							LineHeight(1.45)
					}
				})
		}

		for i, w := range prev.Warnings {
			mygoui.Text(c.Key(fmt.Sprintf("prev-warn-%d", i)), "· "+w).
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textSecondary))
		}

		mygoui.Row(c.Key("prev-actions")).Gap(8).Wrap().Padding(4, 0, 0, 0).Children(func() {
			if len(mf.Permissions.Process) > 0 {
				grantLabel := "确认安装并授权外部程序"
				if prev.Replacing {
					grantLabel = "确认覆盖并授权外部程序"
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-confirm-plugin-import-grant", grantLabel, true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionConfirmPluginImport, BoolValue: true})
				})
				s.renderGhostButton(c, tok, pal, mp, "btn-confirm-plugin-import", "仅安装（暂不授权程序）", "仅安装插件，稍后手动授权外部程序", func() {
					s.dispatch(domain.Action{Kind: domain.ActionConfirmPluginImport, BoolValue: false})
				})
			} else {
				confirmLabel := "确认安装并启用"
				if prev.Replacing {
					confirmLabel = "确认覆盖安装"
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-confirm-plugin-import", confirmLabel, true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionConfirmPluginImport})
				})
			}
			s.renderGhostButton(c, tok, pal, mp, "btn-cancel-plugin-import", "取消", "取消插件导入", func() {
				s.dispatch(domain.Action{Kind: domain.ActionCancelPluginImport})
			})
		})
	})
}

func (s *Shell) renderPluginDetailCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, info domain.PluginInfo) {
	s.syncPluginDraft(info)
	mf := info.Manifest
	pid := mf.ID
	updEntry, hasUpdate := findMarketUpdate(snap, pid)

	card := s.newSurfaceCard(c.Key("plugin-detail-"+pid), tok, pal, mp)
	card.Children(func() {
		mygoui.Row(c.Key("pd-head-" + pid)).FillWidth().Gap(10).AlignItems(mygoui.Center).Wrap().Children(func() {
			mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				mygoui.Text(c, mf.Name).FontSize(tok.Metrics.FontHeading).FontWeight(600).TextColor(toColor(pal.textPrimary))
				sub := pid
				if mf.Version != "" {
					sub += " · v" + mf.Version
				}
				if mf.Author != "" {
					sub += " · " + mf.Author
				}
				if mf.Runtime == domain.PluginRuntimeMyGoMusic {
					sub += " · MyGo Music 有限兼容"
				}
				mygoui.Text(c, sub).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			})
			toggleLabel := "启用"
			if info.Enabled {
				toggleLabel = "停用"
			}
			nextEnabled := !info.Enabled
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-plugin-toggle-"+pid, toggleLabel, info.Enabled, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetPluginEnabled, PluginID: pid, BoolValue: nextEnabled})
			})
			if hasUpdate {
				updLabel := "更新至 v" + updEntry.Version
				if snap.Market.DownloadingID == pid {
					updLabel = "下载校验中…"
				}
				downloading := snap.Market.DownloadingID != ""
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-plugin-update-"+pid, updLabel, true, func() {
					if !downloading {
						s.dispatch(domain.Action{Kind: domain.ActionInstallMarketPlugin, PluginID: pid})
					}
				})
			}
			s.renderGhostButton(c, tok, pal, mp, "btn-plugin-reload-"+pid, "重载", "重载插件 "+mf.Name, func() {
				s.dispatch(domain.Action{Kind: domain.ActionReloadPlugin, PluginID: pid})
			})
			s.renderConfirmDangerButton(c, tok, pal, mp, "btn-plugin-uninstall-"+pid, "卸载", "确认卸载？", "卸载插件 "+mf.Name, func() {
				s.dispatch(domain.Action{Kind: domain.ActionUninstallPlugin, PluginID: pid})
			})
		})

		if mf.Description != "" {
			mygoui.Text(c, mf.Description).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary)).LineHeight(1.6)
		}
		if info.LastError != "" {
			s.renderInlineError(c, tok, pal, "pd-err-"+pid, info.LastError)
		}

		if len(mf.Capabilities) > 0 {
			s.renderPathRow(c, tok, pal, "pd-caps-"+pid, "能力声明", joinCapabilities(mf.Capabilities))
		}
		netSummary := "仅无外网访问"
		if mf.Permissions.AllowAllPublic {
			netSummary = "任意公网域名（network: *，本机与局域网仍需下方授权）"
		} else if len(mf.Permissions.Network) > 0 {
			netSummary = strings.Join(mf.Permissions.Network, "，")
		}
		s.renderPathRow(c, tok, pal, "pd-net-"+pid, "网络白名单", netSummary)
		if info.Origin != nil {
			sigLabel := "未签名"
			if info.Origin.Signed {
				sigLabel = "已验证发布者"
			}
			origText := fmt.Sprintf("%s · %s · %s", info.Origin.SourceName, sigLabel, shortDigest(info.Origin.SHA256))
			s.renderPathRow(c, tok, pal, "pd-origin-"+pid, "安装来源", origText)
		}

		// Per-source loudness offset control.
		mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
		mygoui.Row(c.Key("pd-gain-" + pid)).FillWidth().AlignItems(mygoui.Center).Gap(8).Children(func() {
			mygoui.Column(c).Grow(1).Gap(2).Children(func() {
				mygoui.Text(c, "音源响度微调").FontSize(tok.Metrics.FontSM).FontWeight(500).TextColor(toColor(pal.textPrimary))
				mygoui.Text(c, "与曲目 ReplayGain 和单曲偏移叠加，用于平衡不同在线插件音量差异。").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			})
			curGain := info.GainDB
			s.renderChoiceChip(c, tok, pal, mp, "", "pg-dec-"+pid, "−", false, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetPluginGainDB, PluginID: pid, FloatValue: curGain - 0.5})
			})
			gainLabel := fmt.Sprintf("%+.1f dB", curGain)
			if math.Abs(curGain) < 0.05 {
				gainLabel = "0.0 dB"
			}
			s.renderGhostButton(c, tok, pal, mp, "pg-reset-"+pid, gainLabel, "重置音源响度偏移", func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetPluginGainDB, PluginID: pid, FloatValue: 0})
			})
			s.renderChoiceChip(c, tok, pal, mp, "", "pg-inc-"+pid, "+", false, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetPluginGainDB, PluginID: pid, FloatValue: curGain + 0.5})
			})
		})

		// Schema-driven settings form.
		if len(mf.Settings) > 0 {
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
			s.renderPluginSettingsForm(c, tok, pal, mp, info)
		}

		// Explicit localNetwork host grants.
		if mf.Permissions.LocalNetwork {
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
			s.renderLocalNetworkGrants(c, tok, pal, mp, info)
		}

		// Explicit controlled subprocess grants (default-deny until approved by the user).
		if len(mf.Permissions.Process) > 0 {
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
			s.renderProcessGrants(c, tok, pal, mp, info)
		}

		// Optional QR / device-code authentication panel.
		if mf.HasCapability(domain.CapAuth) {
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
			s.renderPluginAuthSection(c, tok, pal, mp, info)
		}
	})
}

func (s *Shell) dispatchSavePluginDraft(info domain.PluginInfo) {
	pid := info.Manifest.ID
	fields := info.Manifest.Settings
	if s.pluginDraftID != pid || len(s.pluginDraftVals) != len(fields) {
		return
	}
	pub := make(map[string]string, len(fields))
	sec := make(map[string]string)
	for i, f := range fields {
		if f.Type == domain.SettingSecret {
			if strings.TrimSpace(s.pluginDraftSecs[i]) != "" {
				sec[f.Key] = s.pluginDraftSecs[i]
				s.pluginDraftSecs[i] = ""
			}
			continue
		}
		pub[f.Key] = s.pluginDraftVals[i]
	}
	s.dispatch(domain.Action{
		Kind:        domain.ActionSavePluginConfig,
		PluginID:    pid,
		SettingsMap: pub,
		SecretMap:   sec,
	})
}

func (s *Shell) hasUnsavedPluginDraft(info domain.PluginInfo) bool {
	if s.pluginDraftID != info.Manifest.ID || len(s.pluginDraftVals) != len(info.Manifest.Settings) {
		return false
	}
	for i, f := range info.Manifest.Settings {
		if f.Type == domain.SettingSecret {
			if strings.TrimSpace(s.pluginDraftSecs[i]) != "" {
				return true
			}
			continue
		}
		saved, ok := info.Settings[f.Key]
		if !ok {
			saved = f.Default
		}
		if s.pluginDraftVals[i] != saved {
			return true
		}
	}
	return false
}

func (s *Shell) renderPluginSettingsForm(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, info domain.PluginInfo) {
	pid := info.Manifest.ID
	fields := info.Manifest.Settings
	mygoui.Column(c.Key("pd-settings-" + pid)).FillWidth().Gap(12).Children(func() {
		mygoui.Text(c, "插件配置").FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
		for i, f := range fields {
			idx := i
			field := f
			fieldKey := field.Key
			mygoui.Column(c.Key("pf-" + pid + "-" + fieldKey)).FillWidth().Gap(5).Children(func() {
				labelText := field.Label
				if field.Required {
					labelText += " *"
				}
				if field.Type == domain.SettingSecret && info.SecretSet[fieldKey] {
					labelText += "（密钥环已保存）"
				}
				mygoui.Text(c, labelText).FontSize(tok.Metrics.FontXS).FontWeight(500).TextColor(toColor(pal.textPrimary))
				switch field.Type {
				case domain.SettingSecret:
					ph := field.Placeholder
					if info.SecretSet[fieldKey] {
						ph = "留空保持现有密钥环凭据不变"
					} else if ph == "" {
						ph = "输入敏感凭据（存入系统密钥环）"
					}
					mygoui.Row(c.Key("pf-sec-row-" + pid + "-" + fieldKey)).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
						mygoui.TextInput(c.Key("pf-sec-"+pid+"-"+fieldKey), &s.pluginDraftSecs[idx]).
							Password().
							Grow(1).
							MinWidth(0).
							Placeholder(ph).
							Label(field.Label)
						if info.SecretSet[fieldKey] {
							s.renderGhostButton(c, tok, pal, mp, "pf-sec-clr-"+pid+"-"+fieldKey, "清除凭据", "清除凭据 "+field.Label, func() {
								s.pluginDraftSecs[idx] = ""
								s.dispatch(domain.Action{Kind: domain.ActionClearPluginSecret, PluginID: pid, StringValue: fieldKey})
							})
						}
					})
				case domain.SettingSelect:
					if len(field.Options) <= 4 {
						mygoui.Row(c.Key("pf-sel-" + pid + "-" + fieldKey)).Wrap().Gap(6).Children(func() {
							for _, opt := range field.Options {
								val := opt
								s.renderChoiceChip(c, tok, pal, mp, "pf-"+pid+"-"+fieldKey, "pf-opt-"+pid+"-"+fieldKey+"-"+val, val, s.pluginDraftVals[idx] == val, func() {
									s.pluginDraftVals[idx] = val
								})
							}
						})
					} else {
						mygoui.Select(c.Key("pf-sel-"+pid+"-"+fieldKey), &s.pluginDraftVals[idx], field.Options).Label(field.Label)
					}
				case domain.SettingBool:
					on := strings.EqualFold(s.pluginDraftVals[idx], "true")
					lbl := "已关闭"
					if on {
						lbl = "已开启"
					}
					s.renderChoiceChip(c, tok, pal, mp, "", "pf-bool-"+pid+"-"+fieldKey, lbl, on, func() {
						if on {
							s.pluginDraftVals[idx] = "false"
						} else {
							s.pluginDraftVals[idx] = "true"
						}
					})
				default:
					mygoui.TextInput(c.Key("pf-txt-"+pid+"-"+fieldKey), &s.pluginDraftVals[idx]).
						FillWidth().
						Placeholder(field.Placeholder).
						Label(field.Label)
				}
				if field.Description != "" {
					mygoui.Text(c, field.Description).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted)).LineHeight(1.45)
				}
			})
		}

		mygoui.Row(c.Key("pf-save-row-"+pid)).Padding(2, 0, 0, 0).Children(func() {
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-save-plugin-cfg-"+pid, "保存配置", true, func() {
				s.dispatchSavePluginDraft(info)
			})
		})
	})
}

func (s *Shell) suggestedPluginHosts(info domain.PluginInfo) []string {
	merged := make(map[string]string, len(info.Manifest.Settings))
	for k, v := range info.Settings {
		merged[k] = v
	}
	if s.pluginDraftID == info.Manifest.ID {
		for i, k := range s.pluginDraftKeys {
			if i < len(s.pluginDraftVals) && strings.TrimSpace(s.pluginDraftVals[i]) != "" {
				merged[k] = s.pluginDraftVals[i]
			}
		}
	}
	return domain.SuggestPluginHosts(info.Manifest, merged, info.LocalHosts)
}

func (s *Shell) renderProcessGrants(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, info domain.PluginInfo) {
	pid := info.Manifest.ID
	targets := info.ProcessTargets
	if len(targets) == 0 {
		targets = info.Manifest.Permissions.Process
	}
	grantedSet := make(map[string]bool, len(info.ProcessGrants))
	for _, g := range info.ProcessGrants {
		grantedSet[strings.ToLower(strings.TrimSpace(g))] = true
	}
	allGranted := len(targets) > 0
	for _, t := range targets {
		if !grantedSet[strings.ToLower(strings.TrimSpace(t))] {
			allGranted = false
			break
		}
	}

	mygoui.Column(c.Key("pd-proc-" + pid)).FillWidth().Gap(8).Children(func() {
		mygoui.Row(c.Key("pd-proc-head-" + pid)).FillWidth().AlignItems(mygoui.Center).Gap(8).Wrap().Children(func() {
			mygoui.Text(c, "外部程序授权（受控子进程）").
				FontSize(tok.Metrics.FontSM).
				FontWeight(600).
				TextColor(toColor(pal.textPrimary))
			mygoui.Box(c).Grow(1)
			if !allGranted {
				grantKey := "btn-proc-grant-all-" + pid
				armed := s.confirmActionKey == grantKey && time.Now().Before(s.confirmActionUntil)
				grantLabel := "一键授权全部声明程序"
				if armed {
					grantLabel = "确认授权全部程序？"
				}
				s.renderChoiceChip(c, tok, pal, mp, "", grantKey, grantLabel, armed, func() {
					if s.confirmActionKey == grantKey && time.Now().Before(s.confirmActionUntil) {
						s.confirmActionKey = ""
						s.confirmActionUntil = time.Time{}
						s.dispatch(domain.Action{Kind: domain.ActionGrantPluginProcess, PluginID: pid, StringValue: "*"})
						return
					}
					s.confirmActionKey = grantKey
					s.confirmActionUntil = time.Now().Add(confirmActionWindow)
				})
			} else if len(info.ProcessGrants) > 0 {
				s.renderGhostButton(c, tok, pal, mp, "btn-proc-revoke-all-"+pid, "全部撤销", "撤销该插件的全部外部程序权限", func() {
					s.dispatch(domain.Action{Kind: domain.ActionRevokePluginProcess, PluginID: pid, StringValue: "*"})
				})
			}
		})
		mygoui.Text(c, "仅允许通过参数数组调用 manifest 白名单内的程序（始终禁止 cmd/pwsh/sh 等系统 Shell）。默认关闭，需你明确确认后放行。").
			FontSize(tok.Metrics.FontXS).
			TextColor(toColor(pal.textMuted)).
			LineHeight(1.5)

		for idx, rawTarget := range targets {
			target := rawTarget
			isGranted := grantedSet[strings.ToLower(strings.TrimSpace(target))]
			availKnown := info.ProcessAvailable != nil
			avail := info.ProcessAvailable[target]
			statusText := "未授权"
			if isGranted {
				statusText = "已授权"
			}
			if availKnown {
				if avail {
					statusText += " · 本机已检测到"
				} else {
					statusText += " · 本机 PATH 未检测到（请先安装）"
				}
			}
			mygoui.Row(c.Key(fmt.Sprintf("pd-proc-item-%s-%d", pid, idx))).
				FillWidth().
				AlignItems(mygoui.Center).
				Gap(8).
				Padding(6, 10, 6, 10).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(pal.cardBg)).
				Border(1, toColor(pal.divider)).
				Children(func() {
					mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
						mygoui.Text(c, target).
							FontSize(tok.Metrics.FontSM).
							FontWeight(500).
							TextColor(toColor(pal.textPrimary))
						mygoui.Text(c, statusText).
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textMuted))
					})
					if isGranted {
						s.renderGhostButton(c, tok, pal, mp, fmt.Sprintf("btn-proc-rev-%s-%d", pid, idx), "撤销", "撤销程序权限 "+target, func() {
							s.dispatch(domain.Action{Kind: domain.ActionRevokePluginProcess, PluginID: pid, StringValue: target})
						})
					} else {
						s.renderChoiceChip(c, tok, pal, mp, "", fmt.Sprintf("btn-proc-gr-%s-%d", pid, idx), "允许运行", false, func() {
							s.dispatch(domain.Action{Kind: domain.ActionGrantPluginProcess, PluginID: pid, StringValue: target})
						})
					}
				})
		}
	})
}

func (s *Shell) renderLocalNetworkGrants(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, info domain.PluginInfo) {
	pid := info.Manifest.ID
	suggested := s.suggestedPluginHosts(info)
	grantSubmit := func() {
		val := strings.TrimSpace(s.localHostDraft)
		if val == "" {
			return
		}
		s.localHostDraft = ""
		s.dispatch(domain.Action{Kind: domain.ActionGrantLocalNetwork, PluginID: pid, StringValue: val})
	}
	canGrant := strings.TrimSpace(s.localHostDraft) != ""
	grantHost := grantSubmit
	if !canGrant {
		grantHost = nil
	}
	mygoui.Column(c.Key("pd-local-" + pid)).FillWidth().Gap(8).Children(func() {
		mygoui.Text(c, "自定义主机授权（本机 / 局域网 / 自建服务器）").FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
		mygoui.Text(c, "默认阻止访问回环地址与内网 IP；仅放行下方已显式授权的主机或 host:port。自建 Subsonic / Navidrome 等服务器也需在此逐项放行。").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
		if len(suggested) > 0 {
			mygoui.Column(c.Key("pd-local-suggest-"+pid)).
				FillWidth().
				Padding(10, 12, 10, 12).
				Gap(8).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(pal.accentSoft)).
				Border(1, toColor(pal.accentBorder)).
				Children(func() {
					mygoui.Text(c, "检测到插件配置中的未授权主机，点击即可一键授权：").
						FontSize(tok.Metrics.FontXS).
						FontWeight(500).
						TextColor(toColor(pal.textPrimary))
					mygoui.Row(c.Key("pd-local-suggest-chips-" + pid)).FillWidth().Wrap().Gap(6).Children(func() {
						for i, h := range suggested {
							target := h
							s.renderChoiceChip(c, tok, pal, mp, "", fmt.Sprintf("btn-suggest-grant-%s-%d", pid, i), "一键授权 "+target, true, func() {
								if s.hasUnsavedPluginDraft(info) {
									s.dispatchSavePluginDraft(info)
								}
								s.dispatch(domain.Action{Kind: domain.ActionGrantLocalNetwork, PluginID: pid, StringValue: target})
							})
						}
					})
				})
		}
		if len(info.LocalHosts) > 0 {
			mygoui.Row(c.Key("pd-local-chips-" + pid)).FillWidth().Wrap().Gap(6).Children(func() {
				for i, h := range info.LocalHosts {
					host := h
					mygoui.Row(c.Key(fmt.Sprintf("lg-%s-%d", pid, i))).
						Padding(4, 8, 4, 10).
						Gap(6).
						AlignItems(mygoui.Center).
						Radius(tok.Metrics.RadiusPill).
						Background(toColor(pal.controlBg)).
						Border(1, toColor(pal.controlBorder)).
						Children(func() {
							mygoui.Text(c, host).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textSecondary)).NoWrap()
							rm := mygoui.Box(c.Key(fmt.Sprintf("lg-rm-%s-%d", pid, i))).
								Padding(1, 5, 1, 5).
								Radius(tok.Metrics.RadiusPill).
								Cursor(mygoui.CursorPointer).
								Role(mygoui.RoleButton).
								Label("撤销主机授权 " + host).
								Focusable()
							rm.OnClick(func() {
								s.dispatch(domain.Action{Kind: domain.ActionRevokeLocalNetwork, PluginID: pid, StringValue: host})
							})
							rm.Children(func() {
								mygoui.Text(c, "×").FontSize(12).TextColor(toColor(pal.textMuted))
							})
						})
				}
			})
		}
		mygoui.Row(c.Key("pd-local-add-" + pid)).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
			mygoui.TextInput(c.Key("input-local-grant-"+pid), &s.localHostDraft).
				Grow(1).
				MinWidth(0).
				Placeholder("例如 127.0.0.1:8787、192.168.1.20:4533 或 music.example.com").
				Label("新增授权主机").
				OnSubmit(grantSubmit)
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-grant-local-"+pid, "授权主机", false, grantHost)
		})
	})
}

func (s *Shell) renderPluginAuthSection(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, info domain.PluginInfo) {
	pid := info.Manifest.ID
	auth := info.Auth
	mygoui.Column(c.Key("pd-auth-" + pid)).FillWidth().Gap(10).Children(func() {
		mygoui.Row(c.Key("pd-auth-head-" + pid)).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
			mygoui.Text(c, "账号登录（扫码 / 设备码）").FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
			mygoui.Spacer(c)
			if auth.Status == domain.AuthPending {
				s.renderGhostButton(c, tok, pal, mp, "btn-auth-cancel-"+pid, "取消轮询", "取消登录轮询", func() {
					s.dispatch(domain.Action{Kind: domain.ActionCancelPluginAuth, PluginID: pid})
				})
			} else if info.Loaded {
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-auth-start-"+pid, "扫码 / 设备码登录", false, func() {
					s.dispatch(domain.Action{Kind: domain.ActionStartPluginAuth, PluginID: pid})
				})
			}
			if info.Loaded {
				s.renderGhostButton(c, tok, pal, mp, "btn-auth-logout-"+pid, "退出登录", "退出插件登录", func() {
					s.dispatch(domain.Action{Kind: domain.ActionLogoutPluginAuth, PluginID: pid})
				})
			}
		})
		if !info.Loaded {
			mygoui.Text(c, "启用插件后可在此发起扫码或设备码登录。").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			return
		}
		if auth.Status == domain.AuthIdle {
			return
		}
		mygoui.Row(c.Key("pd-auth-body-"+pid)).FillWidth().Gap(16).AlignItems(mygoui.Center).Padding(12, 14, 12, 14).Radius(tok.Metrics.RadiusMD).Background(toColor(pal.controlBg)).Border(1, toColor(pal.controlBorder)).Children(func() {
			if len(auth.QRMatrix) > 0 && auth.Status == domain.AuthPending {
				renderQRMatrix(c, tok, "qr-"+pid, auth.QRMatrix, 144)
			}
			mygoui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				statusLabel := "等待确认…"
				switch auth.Status {
				case domain.AuthAuthorized:
					statusLabel = "已授权登录"
					if auth.AccountLabel != "" {
						statusLabel += " · " + auth.AccountLabel
					}
				case domain.AuthExpired:
					statusLabel = "二维码已过期"
				case domain.AuthDenied:
					statusLabel = "授权已拒绝"
				case domain.AuthError:
					statusLabel = "登录异常"
				}
				mygoui.Text(c, statusLabel).FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
				if auth.UserCode != "" {
					mygoui.Text(c, "验证码："+auth.UserCode).FontSize(tok.Metrics.FontBody).FontWeight(600).TextColor(toColor(pal.accent))
				}
				if auth.Message != "" {
					mygoui.Text(c, auth.Message).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textSecondary)).LineHeight(1.5)
				}
				if auth.VerificationURL != "" && auth.Status == domain.AuthPending {
					verifyURL := auth.VerificationURL
					mygoui.Row(c).Padding(4, 0, 0, 0).Children(func() {
						s.renderGhostButton(c, tok, pal, mp, "btn-auth-url-"+pid, "在浏览器打开验证页", "打开外部验证链接", func() {
							s.dispatch(domain.Action{Kind: domain.ActionOpenExternalURL, StringValue: verifyURL})
						})
					})
				}
			})
		})
	})
}

func renderQRMatrix(c *mygoui.Context, tok theme.Tokens, key string, matrix [][]bool, size float32) {
	// Keep dark modules on a light quiet zone in both light and dark UI modes so cameras scan reliably.
	lightPreset := theme.WashiLight()
	paperCol := toColor(lightPreset.Colors.Surface)
	inkCol := toColor(lightPreset.Colors.TextPrimary)
	rows := len(matrix)
	mygoui.Box(c.Key(key)).
		Shrink(0).
		Width(size).
		Height(size).
		Radius(tok.Metrics.RadiusSM).
		Clip().
		Draw(func(p *mygoui.Painter, r mygoui.Rect) {
			p.Fill(r, paperCol, tok.Metrics.RadiusSM)
			if rows == 0 {
				return
			}
			cell := min(r.W, r.H) / float32(rows)
			ox := r.X + (r.W-cell*float32(rows))/2
			oy := r.Y + (r.H-cell*float32(rows))/2
			for y, row := range matrix {
				for x, dark := range row {
					if dark {
						p.Fill(mygoui.Rect{
							X: ox + float32(x)*cell,
							Y: oy + float32(y)*cell,
							W: cell + 0.35,
							H: cell + 0.35,
						}, inkCol, 0)
					}
				}
			}
		})
}

func (s *Shell) renderLyricsPriorityRow(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	providers := filterPluginsByCap(snap.Plugins, domain.CapLyrics)
	if len(providers) == 0 {
		return
	}
	byID := make(map[string]domain.PluginInfo, len(providers))
	for _, p := range providers {
		byID[p.Manifest.ID] = p
	}
	ordered := make([]domain.PluginInfo, 0, len(providers))
	seen := map[string]bool{}
	for _, id := range snap.Settings.LyricsSourcePriority {
		if p, ok := byID[id]; ok && !seen[id] {
			seen[id] = true
			ordered = append(ordered, p)
		}
	}
	for _, p := range providers {
		if !seen[p.Manifest.ID] {
			seen[p.Manifest.ID] = true
			ordered = append(ordered, p)
		}
	}

	mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
	mygoui.Column(c.Key("row-lyrics-priority")).FillWidth().Gap(8).Children(func() {
		mygoui.Text(c, "跨插件歌词回退优先级").FontSize(tok.Metrics.FontBody).FontWeight(500).TextColor(toColor(pal.textPrimary))
		mygoui.Text(c, "始终优先匹配本地同名 .lrc 与当前曲目同源插件；未命中时按以下顺序回退并缓存。").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
		for i, p := range ordered {
			idx := i
			pid := p.Manifest.ID
			mygoui.Row(c.Key("lyr-prio-"+pid)).
				FillWidth().
				Padding(6, 10, 6, 12).
				Gap(8).
				AlignItems(mygoui.Center).
				Radius(tok.Metrics.RadiusSM).
				Background(toColor(pal.controlBg)).
				Border(1, toColor(pal.controlBorder)).
				Children(func() {
					mygoui.Textf(c, "%d. %s", idx+1, p.Manifest.Name).Grow(1).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textPrimary))
					if idx > 0 {
						s.renderGhostButton(c, tok, pal, mp, "lyr-up-"+pid, "↑", "上移歌词源 "+p.Manifest.Name, func() {
							s.dispatch(domain.Action{Kind: domain.ActionMoveLyricsSource, PluginID: pid, Index: -1})
						})
					}
					if idx+1 < len(ordered) {
						s.renderGhostButton(c, tok, pal, mp, "lyr-down-"+pid, "↓", "下移歌词源 "+p.Manifest.Name, func() {
							s.dispatch(domain.Action{Kind: domain.ActionMoveLyricsSource, PluginID: pid, Index: 1})
						})
					}
				})
		}
	})
}

func joinCapabilities(caps []domain.PluginCapability) string {
	labels := make([]string, len(caps))
	for i, c := range caps {
		labels[i] = string(c)
	}
	return strings.Join(labels, " · ")
}
