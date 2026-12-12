package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

func findMarketUpdate(snap domain.Snapshot, pluginID string) (domain.MarketEntry, bool) {
	for _, e := range snap.Market.Entries {
		if e.ID == pluginID && e.UpdateAvailable {
			return e, true
		}
	}
	return domain.MarketEntry{}, false
}

func countMarketUpdates(snap domain.Snapshot) int {
	n := 0
	for _, e := range snap.Market.Entries {
		if e.UpdateAvailable {
			n++
		}
	}
	return n
}

func collectMarketTags(entries []domain.MarketEntry) []string {
	seen := map[string]bool{}
	var tags []string
	for _, e := range entries {
		for _, t := range e.Tags {
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			tags = append(tags, t)
		}
	}
	sort.Strings(tags)
	return tags
}

func filterMarketEntries(m domain.MarketState) []domain.MarketEntry {
	q := strings.ToLower(strings.TrimSpace(m.Query))
	out := make([]domain.MarketEntry, 0, len(m.Entries))
	for _, e := range m.Entries {
		if m.CapFilter != "" {
			matchedCap := false
			for _, cap := range e.Capabilities {
				if cap == m.CapFilter {
					matchedCap = true
					break
				}
			}
			if !matchedCap {
				continue
			}
		}
		if m.TagFilter != "" {
			matchedTag := false
			for _, tag := range e.Tags {
				if tag == m.TagFilter {
					matchedTag = true
					break
				}
			}
			if !matchedTag {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(e.Name + " " + e.ID + " " + e.Author + " " + e.Description + " " + strings.Join(e.Tags, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

// renderMarketTab merges the subscription marketplace and GitHub community
// discovery into one 插件市场 tab: marketplace feeds first, then live community
// plugin discovery.
func (s *Shell) renderMarketTab(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	mygoui.Column(c.Key("market-tab-root")).FillWidth().Gap(tok.Metrics.SpaceXL).Children(func() {
		s.renderMarketCatalog(c, tok, pal, mp, snap)
		mygoui.Box(c.Key("market-community-divider")).FillWidth().Height(1).Background(toColor(pal.divider))
		s.renderCommunitySection(c, tok, pal, mp, snap)
	})
}

func (s *Shell) renderMarketCatalog(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	mk := snap.Market
	if len(mk.Sources) == 0 {
		card := s.newSurfaceCard(c.Key("market-empty-sources"), tok, pal, mp)
		card.Children(func() {
			mygoui.Text(c, "插件市场").
				FontSize(tok.Metrics.FontXS).
				FontWeight(600).
				TextColor(toColor(pal.accent))
			mygoui.Text(c, "这里没有预置订阅源。你可以添加社区维护的订阅源，或载入内置的离线示例体验。").
				FontSize(tok.Metrics.FontBody).
				TextColor(toColor(pal.textSecondary)).
				LineHeight(1.7)
			mygoui.Text(c, "尚未添加订阅源时，也可以直接浏览并安装下方列出的社区插件。安装前会显示插件需要的权限。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted)).
				LineHeight(1.6)
			mygoui.Row(c.Key("market-empty-actions")).Wrap().Gap(8).Padding(4, 0, 0, 0).Children(func() {
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-market-load-demo", "载入内置示例", true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionAddDemoMarketSource})
				})
				s.renderGhostButton(c, tok, pal, mp, "btn-market-goto-sources", "前往添加订阅源", "切换到订阅源标签页", func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetPluginsTab, PluginsTab: domain.PluginsTabSources})
				})
			})
		})
		return
	}

	if s.marketQuery != mk.Query && !s.marketQueryEdited {
		s.marketQuery = mk.Query
	}
	s.marketQueryEdited = false

	filtered := filterMarketEntries(mk)
	allTags := collectMarketTags(mk.Entries)

	mygoui.Column(c.Key("market-catalog-root")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		mygoui.Row(c.Key("market-search-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
			mygoui.SearchField(c.Key("market-search-input"), &s.marketQuery).
				Grow(1).
				MinWidth(0).
				Placeholder("按名称、作者、标签筛选已订阅插件…").
				Label("筛选市场插件").
				OnChange(func() {
					s.marketQueryEdited = true
					s.dispatch(domain.Action{Kind: domain.ActionSetMarketQuery, StringValue: s.marketQuery})
				}).
				OnSubmit(func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetMarketQuery, StringValue: s.marketQuery})
				})
			refreshLabel := "刷新市场"
			if mk.Busy {
				refreshLabel = "同步中…"
			}
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-market-refresh", refreshLabel, false, func() {
				if !mk.Busy {
					s.dispatch(domain.Action{Kind: domain.ActionRefreshMarket})
				}
			})
		})

		capSpecs := []struct {
			cap   domain.PluginCapability
			label string
		}{
			{"", "全部"},
			{domain.CapBrowse, "发现"},
			{domain.CapSearch, "搜索"},
			{domain.CapStream, "播放"},
			{domain.CapLyrics, "歌词"},
			{domain.CapAuth, "登录"},
		}
		mygoui.Row(c.Key("market-cap-filters")).FillWidth().Wrap().Gap(6).AlignItems(mygoui.Center).Children(func() {
			for _, cs := range capSpecs {
				target := cs.cap
				keyID := string(target)
				if keyID == "" {
					keyID = "all"
				}
				s.renderChoiceChip(c, tok, pal, mp, "mk-cap", "mk-cap-"+keyID, cs.label, mk.CapFilter == target, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetMarketCapFilter, PluginCap: target})
				})
			}
			mygoui.Spacer(c)
			mygoui.Textf(c, "%d / %d 项", len(filtered), len(mk.Entries)).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
		})

		if len(allTags) > 0 {
			mygoui.Row(c.Key("market-tag-filters")).FillWidth().Wrap().Gap(6).AlignItems(mygoui.Center).Children(func() {
				mygoui.Text(c, "标签").FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
				if mk.TagFilter != "" {
					s.renderGhostButton(c, tok, pal, mp, "mk-tag-clear", "清除", "清除标签筛选", func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetMarketTagFilter, StringValue: ""})
					})
				}
				for _, tag := range allTags {
					t := tag
					active := mk.TagFilter == t
					s.renderChoiceChip(c, tok, pal, mp, "", "mk-tag-"+t, "#"+t, active, func() {
						next := t
						if active {
							next = ""
						}
						s.dispatch(domain.Action{Kind: domain.ActionSetMarketTagFilter, StringValue: next})
					})
				}
			})
		}

		if mk.Error != "" {
			s.renderInlineError(c, tok, pal, "market-error", mk.Error)
		}

		if len(filtered) == 0 {
			msg := "未找到匹配条件的插件。"
			if len(mk.Entries) == 0 && !mk.Busy {
				msg = "当前订阅源还没有内容，点击右上角“刷新市场”获取。"
			}
			mygoui.Text(c.Key("market-no-match"), msg).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
			return
		}

		var selected *domain.MarketEntry
		for i := range filtered {
			if filtered[i].Key == mk.SelectedKey {
				selected = &filtered[i]
				break
			}
		}
		if selected == nil {
			selected = &filtered[0]
		}

		mygoui.Row(c.Key("market-split")).FillWidth().Gap(tok.Metrics.SpaceMD).AlignItems(mygoui.Start).Children(func() {
			mygoui.Column(c.Key("market-list")).Width(262).Shrink(0).Gap(8).Children(func() {
				for _, e := range filtered {
					entry := e
					active := entry.Key == selected.Key
					card := mygoui.Column(c.Key("mk-item-"+entry.Key)).
						FillWidth().
						Padding(12, 14, 12, 14).
						Gap(4).
						Radius(tok.Metrics.RadiusMD).
						Cursor(mygoui.CursorPointer).
						Role(mygoui.RoleButton).
						Label("查看市场插件 " + entry.Name).
						Focusable()
					bg := pal.cardBg
					border := pal.border
					if active {
						bg = pal.accentSoft
						border = pal.accentBorder
					} else if card.Hovered() {
						bg = pal.controlHoverBg
					}
					card.Background(toColor(bg)).Border(1, toColor(border)).Transition(mp.hoverColors)
					card.OnClick(func() {
						s.dispatch(domain.Action{Kind: domain.ActionSelectMarketEntry, StringValue: entry.Key})
					})
					card.ClipX().AlignItems(mygoui.Stretch).Children(func() {
						mygoui.Row(c).FillWidth().Gap(6).AlignItems(mygoui.Center).Children(func() {
							mygoui.Box(c).Grow(1).Shrink(1).MinWidth(0).ClipX().Children(func() {
								mygoui.Text(c, entry.Name).
									FillWidth().
									SingleLine().
									FontSize(tok.Metrics.FontSM).
									FontWeight(600).
									TextColor(toColor(pal.textPrimary))
							})
							statusText := "v" + entry.Version
							statusCol := pal.textMuted
							switch {
							case mk.DownloadingID == entry.ID:
								statusText = "下载中…"
								statusCol = pal.accent
							case entry.UpdateAvailable:
								statusText = "可更新"
								statusCol = pal.accent
							case entry.Installed:
								statusText = "已安装"
								statusCol = pal.textSecondary
							}
							mygoui.Text(c, statusText).Shrink(0).FontSize(11).FontWeight(600).TextColor(toColor(statusCol)).NoWrap()
						})
						sigTag := "未验证"
						if entry.Signature != "" && entry.HasPublisherKeys {
							sigTag = "已验证"
						}
						mygoui.Textf(c, "%s · %s", entry.SourceName, sigTag).
							FillWidth().
							SingleLine().
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textMuted))
						if entry.Description != "" {
							mygoui.Text(c, entry.Description).
								MaxLines(2).
								Ellipsis("…").
								FontSize(tok.Metrics.FontXS).
								TextColor(toColor(pal.textSecondary)).
								LineHeight(1.45)
						}
					})
				}
			})

			mygoui.Column(c.Key("market-detail-wrap")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				s.renderMarketDetailCard(c, tok, pal, mp, *selected, mk.DownloadingID)
			})
		})
	})
}

func (s *Shell) renderMarketDetailCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, e domain.MarketEntry, downloadingID string) {
	card := s.newSurfaceCard(c.Key("mk-detail-"+e.Key), tok, pal, mp)
	card.Children(func() {
		mygoui.Row(c.Key("mkd-head-" + e.ID)).FillWidth().Gap(10).AlignItems(mygoui.Center).Wrap().Children(func() {
			mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				mygoui.Text(c, e.Name).FontSize(tok.Metrics.FontHeading).FontWeight(600).TextColor(toColor(pal.textPrimary))
				meta := "v" + e.Version
				if e.Author != "" {
					meta += " · " + e.Author
				}
				if e.License != "" {
					meta += " · " + e.License
				}
				mygoui.Text(c, meta).FontSize(tok.Metrics.FontXS).TextColor(toColor(pal.textMuted))
			})
			busy := downloadingID != ""
			btnLabel := "安装"
			highlight := true
			switch {
			case downloadingID == e.ID:
				btnLabel = "正在下载…"
			case e.UpdateAvailable:
				btnLabel = "更新至 v" + e.Version
			case e.Installed:
				btnLabel = "重新安装"
				highlight = false
			}
			pluginID := e.ID
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-mk-install-"+e.ID, btnLabel, highlight, func() {
				if !busy {
					s.dispatch(domain.Action{Kind: domain.ActionInstallMarketPlugin, PluginID: pluginID})
				}
			})
		})

		if e.Description != "" {
			mygoui.Text(c, e.Description).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary)).LineHeight(1.65)
		}

		sourceDesc := e.SourceName
		if len(e.AlsoInSources) > 0 {
			sourceDesc += "（亦见于：" + strings.Join(e.AlsoInSources, "、") + "）"
		}
		sigDesc := "未验证（安装时仍会检查文件完整性）"
		if e.Signature != "" && e.HasPublisherKeys {
			sigDesc = "发布者已验证"
		}
		netDesc := "不访问网络"
		if len(e.Permissions.Network) > 0 {
			netDesc = strings.Join(e.Permissions.Network, "，")
		}
		localDesc := "不允许"
		if e.Permissions.LocalNetwork {
			localDesc = "允许（安装后需逐一授权地址）"
		}
		secretDesc := "不允许"
		if e.Permissions.Secrets {
			secretDesc = "可保存登录信息"
		}

		mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
		s.renderPathRow(c, tok, pal, "mkd-src-"+e.ID, "订阅来源", sourceDesc)
		if e.Installed {
			s.renderPathRow(c, tok, pal, "mkd-inst-"+e.ID, "本地版本", "v"+e.InstalledVersion)
		}
		s.renderPathRow(c, tok, pal, "mkd-sig-"+e.ID, "发布者验证", sigDesc)
		s.renderPathRow(c, tok, pal, "mkd-size-"+e.ID, "包体大小", formatBytes(e.Download.Size))
		s.renderPathRow(c, tok, pal, "mkd-caps-"+e.ID, "提供的功能", joinCapabilities(e.Capabilities))
		s.renderPathRow(c, tok, pal, "mkd-net-"+e.ID, "可访问网站", netDesc)
		s.renderPathRow(c, tok, pal, "mkd-local-"+e.ID, "本机/局域网访问", localDesc)
		s.renderPathRow(c, tok, pal, "mkd-sec-"+e.ID, "登录信息", secretDesc)
		if len(e.Tags) > 0 {
			s.renderPathRow(c, tok, pal, "mkd-tags-"+e.ID, "标签", strings.Join(e.Tags, " · "))
		}

		if e.Changelog != "" {
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider))
			mygoui.Column(c.Key("mkd-log-" + e.ID)).FillWidth().Gap(4).Children(func() {
				mygoui.Text(c, "更新日志").FontSize(tok.Metrics.FontXS).FontWeight(600).TextColor(toColor(pal.textPrimary))
				mygoui.Text(c, e.Changelog).FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textSecondary)).LineHeight(1.55)
			})
		}

		if e.Homepage != "" {
			hp := e.Homepage
			mygoui.Row(c.Key("mkd-links-"+e.ID)).Padding(2, 0, 0, 0).Children(func() {
				s.renderGhostButton(c, tok, pal, mp, "btn-mkd-home-"+e.ID, "打开项目主页", "在浏览器打开 "+e.Name+" 主页", func() {
					s.dispatch(domain.Action{Kind: domain.ActionOpenExternalURL, StringValue: hp})
				})
			})
		}
	})
}

func (s *Shell) renderMarketSourcesTab(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	sources := snap.Market.Sources
	submitAdd := func() {
		rawURL := strings.TrimSpace(s.marketURLDraft)
		if rawURL == "" {
			return
		}
		name := strings.TrimSpace(s.marketNameDraft)
		s.marketURLDraft = ""
		s.marketNameDraft = ""
		s.dispatch(domain.Action{
			Kind:          domain.ActionAddMarketSource,
			StringValue:   rawURL,
			SecondaryText: name,
		})
	}
	canAddSource := strings.TrimSpace(s.marketURLDraft) != ""
	addSource := submitAdd
	if !canAddSource {
		// Keep the primary action disabled until there is a URL; previously the
		// button stayed enabled and silently ignored the click.
		addSource = nil
	}
	var refreshAll func()
	if !snap.Market.Busy {
		refreshAll = func() { s.dispatch(domain.Action{Kind: domain.ActionRefreshMarket}) }
	}

	mygoui.Column(c.Key("market-sources-root")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		addCard := s.newSurfaceCard(c.Key("market-add-source-card"), tok, pal, mp)
		addCard.Children(func() {
			mygoui.Text(c, "手动添加订阅源").FontSize(tok.Metrics.FontSM).FontWeight(600).TextColor(toColor(pal.textPrimary))
			mygoui.Text(c, "风险提示：第三方订阅源由社区维护，请确认来源可信。订阅源只会访问公开的 https:// 地址，不会在启动时自动安装插件。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted)).
				LineHeight(1.55)
			mygoui.Row(c.Key("ms-add-inputs")).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
				mygoui.TextInput(c.Key("input-market-url"), &s.marketURLDraft).
					Grow(2).
					MinWidth(240).
					Placeholder("https://example.org/musicforev/market-index.json").
					Label("订阅源地址").
					OnSubmit(submitAdd)
				mygoui.TextInput(c.Key("input-market-name"), &s.marketNameDraft).
					Grow(1).
					MinWidth(140).
					Placeholder("备注名称（可选）").
					Label("订阅源名称").
					OnSubmit(submitAdd)
			})
			mygoui.Row(c.Key("ms-add-actions")).Wrap().Gap(8).AlignItems(mygoui.Center).Children(func() {
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-add-market-source", "添加订阅源", true, addSource)
				s.renderGhostButton(c, tok, pal, mp, "btn-add-demo-source", "载入内置示例", "载入内置离线示例源", func() {
					s.dispatch(domain.Action{Kind: domain.ActionAddDemoMarketSource})
				})
				if len(sources) > 0 {
					mygoui.Spacer(c)
					lbl := "刷新全部"
					if snap.Market.Busy {
						lbl = "同步中…"
					}
					s.renderGhostButton(c, tok, pal, mp, "btn-refresh-all-sources", lbl, "刷新全部已启用订阅源", refreshAll)
				}
			})
		})

		if len(sources) == 0 {
			mygoui.Text(c.Key("ms-empty"), "尚未添加任何订阅源。").FontSize(tok.Metrics.FontSM).TextColor(toColor(pal.textMuted))
			return
		}

		for i, src := range sources {
			idx := i
			item := src
			sid := item.ID
			card := s.newSurfaceCard(c.Key("ms-card-"+sid), tok, pal, mp)
			card.Children(func() {
				mygoui.Row(c.Key("ms-head-" + sid)).FillWidth().Gap(8).AlignItems(mygoui.Center).Wrap().Children(func() {
					mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(2).Children(func() {
						title := item.Name
						if title == "" {
							title = item.ID
						}
						if item.Builtin {
							title += " · 离线内置"
						}
						mygoui.Text(c, title).FillWidth().SingleLine().FontSize(tok.Metrics.FontBody).FontWeight(600).TextColor(toColor(pal.textPrimary))
						mygoui.Text(c, item.URL).
							FillWidth().
							SingleLine().
							FontSize(tok.Metrics.FontXS).
							TextColor(toColor(pal.textMuted))
					})
					toggleLabel := "启用"
					if item.Enabled {
						toggleLabel = "停用"
					}
					nextOn := !item.Enabled
					s.renderChoiceChip(c, tok, pal, mp, "", "ms-toggle-"+sid, toggleLabel, item.Enabled, func() {
						s.dispatch(domain.Action{Kind: domain.ActionToggleMarketSource, StringValue: sid, BoolValue: nextOn})
					})
					if idx > 0 {
						s.renderGhostButton(c, tok, pal, mp, "ms-up-"+sid, "↑", "上移订阅源 "+item.Name, func() {
							s.dispatch(domain.Action{Kind: domain.ActionMoveMarketSource, StringValue: sid, Index: -1})
						})
					}
					if idx+1 < len(sources) {
						s.renderGhostButton(c, tok, pal, mp, "ms-down-"+sid, "↓", "下移订阅源 "+item.Name, func() {
							s.dispatch(domain.Action{Kind: domain.ActionMoveMarketSource, StringValue: sid, Index: 1})
						})
					}
					var refreshOne func()
					if !snap.Market.Busy {
						refreshOne = func() {
							s.dispatch(domain.Action{Kind: domain.ActionRefreshMarket, StringValue: sid})
						}
					}
					s.renderGhostButton(c, tok, pal, mp, "ms-sync-"+sid, "刷新", "刷新订阅源 "+item.Name, refreshOne)
					s.renderConfirmDangerButton(c, tok, pal, mp, "ms-del-"+sid, "删除", "确认删除？", "删除订阅源 "+item.Name, func() {
						s.dispatch(domain.Action{Kind: domain.ActionRemoveMarketSource, StringValue: sid})
					})
				})

				syncText := "尚未同步"
				if item.LastFetchedAt > 0 {
					syncText = "上次同步：" + time.Unix(item.LastFetchedAt, 0).Format("2006-01-02 15:04")
				}
				mygoui.Textf(c, "共 %d 个插件 · %s", item.PluginCount, syncText).
					FontSize(tok.Metrics.FontXS).
					TextColor(toColor(pal.textSecondary))
				if item.LastError != "" {
					s.renderInlineError(c, tok, pal, "ms-err-"+sid, item.LastError)
				}
			})
		}
	})
}

// renderCommunitySection renders GitHub topic discovery and direct repository
// installs. It is embedded at the bottom of the merged 插件市场 tab.
func (s *Shell) renderCommunitySection(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	comm := snap.Market.Community
	submitInstall := func() {
		raw := strings.TrimSpace(s.githubRepoDraft)
		if raw == "" || comm.InstallingRef != "" {
			return
		}
		s.dispatch(domain.Action{Kind: domain.ActionInstallGitHubPlugin, StringValue: raw})
	}
	submitSearch := func() {
		if !comm.Busy {
			s.dispatch(domain.Action{Kind: domain.ActionRefreshCommunityPlugins, StringValue: s.communityQuery})
		}
	}
	canInstall := strings.TrimSpace(s.githubRepoDraft) != "" && comm.InstallingRef == ""
	installBtn := submitInstall
	if !canInstall {
		installBtn = nil
	}
	var refreshCommunity func()
	if !comm.Busy {
		refreshCommunity = submitSearch
	}

	mygoui.Column(c.Key("community-section-root")).FillWidth().Gap(tok.Metrics.SpaceMD).Children(func() {
		mygoui.Column(c.Key("community-section-head")).FillWidth().Gap(3).Children(func() {
			mygoui.Text(c, "社区插件").
				FontSize(tok.Metrics.FontXS).
				FontWeight(600).
				TextColor(toColor(pal.accent))
			mygoui.Text(c, "也可以从公开的社区插件仓库安装，或粘贴插件仓库地址 / 安装链接。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted)).
				LineHeight(1.5)
		})

		// Direct GitHub repository / deep-link paste installer card.
		installCard := s.newSurfaceCard(c.Key("community-install-card"), tok, pal, mp)
		installCard.Children(func() {
			mygoui.Text(c, "从仓库地址或安装链接安装").
				FontSize(tok.Metrics.FontSM).
				FontWeight(600).
				TextColor(toColor(pal.textPrimary))
			mygoui.Text(c, "支持粘贴 GitHub 仓库（如 owner/repo）、仓库地址或安装链接，下载后会先显示权限确认。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted)).
				LineHeight(1.5)
			mygoui.Row(c.Key("community-install-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
				mygoui.TextInput(c.Key("input-github-repo"), &s.githubRepoDraft).
					Grow(1).
					MinWidth(0).
					Placeholder("例如 owner/repo 或插件安装链接").
					Label("插件仓库地址或安装链接").
					OnSubmit(submitInstall)
				btnLabel := "下载并预览"
				if comm.InstallingRef != "" {
					btnLabel = "正在下载…"
				}
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-github-install", btnLabel, true, installBtn)
			})
			mygoui.Text(c, "安装前会显示插件需要的权限，确认后才会继续。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textSecondary)).
				LineHeight(1.45)
		})

		// GitHub topic:mygo-music-plugin live discovery toolbar.
		mygoui.Row(c.Key("community-search-row")).FillWidth().Gap(8).AlignItems(mygoui.Center).Children(func() {
			mygoui.SearchField(c.Key("community-search-input"), &s.communityQuery).
				Grow(1).
				MinWidth(0).
				Placeholder("搜索社区插件…").
				Label("搜索社区插件仓库").
				OnSubmit(submitSearch)
			refLabel := "刷新社区发现"
			if comm.Busy {
				refLabel = "查询中…"
			}
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-community-refresh", refLabel, false, refreshCommunity)
		})

		if comm.Error != "" {
			s.renderInlineError(c, tok, pal, "community-error", comm.Error)
		}

		if len(comm.Repos) == 0 {
			card := s.newSurfaceCard(c.Key("community-empty-card"), tok, pal, mp)
			card.Children(func() {
				if comm.Busy {
					mygoui.Text(c, "正在获取社区插件…").
						FontSize(tok.Metrics.FontBody).
						TextColor(toColor(pal.textSecondary))
				} else {
					mygoui.Text(c, "暂未获取到社区插件。点击「刷新社区发现」重试，或直接粘贴仓库地址安装。").
						FontSize(tok.Metrics.FontBody).
						TextColor(toColor(pal.textSecondary)).
						LineHeight(1.6)
				}
			})
			return
		}

		mygoui.Column(c.Key("community-repo-list")).FillWidth().Gap(10).Children(func() {
			for i, repo := range comm.Repos {
				item := repo
				fullName := item.FullName
				card := s.newSurfaceCard(c.Key(fmt.Sprintf("comm-repo-%d-%s", i, fullName)), tok, pal, mp)
				card.Children(func() {
					mygoui.Row(c.Key("comm-head-" + fullName)).FillWidth().Gap(10).AlignItems(mygoui.Center).Wrap().Children(func() {
						mygoui.Column(c).Grow(1).Shrink(1).MinWidth(0).ClipX().AlignItems(mygoui.Stretch).Gap(3).Children(func() {
							mygoui.Text(c, item.Name).
								FillWidth().
								SingleLine().
								FontSize(tok.Metrics.FontBody).
								FontWeight(600).
								TextColor(toColor(pal.textPrimary))
							meta := fmt.Sprintf("%s · ★ %d", fullName, item.Stars)
							if item.License != "" {
								meta += " · " + item.License
							}
							if item.UpdatedAt != "" {
								meta += " · 更新 " + item.UpdatedAt
							}
							mygoui.Text(c, meta).
								FillWidth().
								SingleLine().
								FontSize(tok.Metrics.FontXS).
								TextColor(toColor(pal.textMuted))
						})

						installingThis := strings.EqualFold(comm.InstallingRef, fullName)
						instLabel := "预览并安装"
						if installingThis {
							instLabel = "正在下载…"
						}
						busy := comm.InstallingRef != ""
						s.renderChoiceChip(c, tok, pal, mp, "", "comm-install-"+fullName, instLabel, true, func() {
							if !busy {
								s.dispatch(domain.Action{Kind: domain.ActionInstallGitHubPlugin, StringValue: fullName})
							}
						})
						if item.HTMLURL != "" {
							urlStr := item.HTMLURL
							s.renderGhostButton(c, tok, pal, mp, "comm-open-"+fullName, "打开主页", "在浏览器打开 "+fullName, func() {
								s.dispatch(domain.Action{Kind: domain.ActionOpenExternalURL, StringValue: urlStr})
							})
						}
					})

					if item.Description != "" {
						mygoui.Text(c, item.Description).
							FontSize(tok.Metrics.FontSM).
							TextColor(toColor(pal.textSecondary)).
							LineHeight(1.55)
					}

					if len(item.Topics) > 0 {
						mygoui.Row(c.Key("comm-topics-" + fullName)).FillWidth().Wrap().Gap(6).Children(func() {
							limit := min(len(item.Topics), 6)
							for ti := range limit {
								topic := item.Topics[ti]
								mygoui.Box(c).
									Padding(2, 8, 2, 8).
									Radius(tok.Metrics.RadiusPill).
									Background(toColor(pal.controlBg)).
									Border(1, toColor(pal.controlBorder)).
									Children(func() {
										mygoui.Text(c, "#"+topic).FontSize(11).TextColor(toColor(pal.textMuted)).NoWrap()
									})
							}
						})
					}
				})
			}
		})
	})
}

func shortDigest(hexStr string) string {
	s := strings.TrimSpace(hexStr)
	if len(s) <= 20 {
		return s
	}
	return s[:16] + "…" + s[len(s)-8:]
}
