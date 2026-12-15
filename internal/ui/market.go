package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
func (s *Shell) renderMarketTab(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	mygoui.Column().Key("market-tab-root").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceXL)).Children(func() {
		s.renderMarketCatalog(tok, pal, mp, snap)

		mygoui.Box().Key("market-community-divider").Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))
		s.renderCommunitySection(tok, pal, mp, snap)
	})
}

func (s *Shell) renderMarketCatalog(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	mk := snap.Market
	if len(mk.Sources) == 0 {
		card := s.newSurfaceCard(tok, pal, mp)
		card.Children(func() {
			mygoui.Text("插件市场").
				Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.accent)))

			mygoui.Text("这里没有预置订阅源。你可以添加社区维护的订阅源，或载入内置的离线示例体验。").
				Style(style.FontSize(tok.Metrics.FontBody), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.7))

			mygoui.Text("尚未添加订阅源时，也可以直接浏览并安装下方列出的社区插件。安装前会显示插件需要的权限。").
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.6))
			mygoui.Row().Key("market-empty-actions").Style(style.Wrap(true), style.Gap(8), style.Padding(4, 0, 0, 0)).Children(func() {
				s.renderChoiceChip(tok, pal, mp, "", "btn-market-load-demo", "载入内置示例", true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionAddDemoMarketSource})
				})
				s.renderGhostButton(tok, pal, mp, "btn-market-goto-sources", "前往添加订阅源", "切换到订阅源标签页", func() {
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

	mygoui.Column().Key("market-catalog-root").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		mygoui.Row().Key("market-search-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			s.draftInput(&s.marketQuery, mygoui.SearchField).
				Placeholder("按名称、作者、标签筛选已订阅插件…").
				OnSubmit(func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetMarketQuery, StringValue: s.marketQuery})
				}).Key("market-search-input").
				Style(style.Grow(1), style.MinWidth(0)).
				Label("筛选市场插件").
				OnChange(func() {
					s.marketQueryEdited = true
					s.dispatch(domain.Action{Kind: domain.ActionSetMarketQuery, StringValue: s.marketQuery})
				})

			refreshLabel := "刷新市场"
			if mk.Busy {
				refreshLabel = "同步中…"
			}
			s.renderChoiceChip(tok, pal, mp, "", "btn-market-refresh", refreshLabel, false, func() {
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
		mygoui.Row().Key("market-cap-filters").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			for _, cs := range capSpecs {
				target := cs.cap
				keyID := string(target)
				if keyID == "" {
					keyID = "all"
				}
				s.renderChoiceChip(tok, pal, mp, "mk-cap", "mk-cap-"+keyID, cs.label, mk.CapFilter == target, func() {
					s.dispatch(domain.Action{Kind: domain.ActionSetMarketCapFilter, PluginCap: target})
				})
			}
			mygoui.Spacer()

			mygoui.Textf("%d / %d 项", len(filtered), len(mk.Entries)).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
		})

		if len(allTags) > 0 {
			mygoui.Row().Key("market-tag-filters").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				mygoui.Text("标签").Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
				if mk.TagFilter != "" {
					s.renderGhostButton(tok, pal, mp, "mk-tag-clear", "清除", "清除标签筛选", func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetMarketTagFilter, StringValue: ""})
					})
				}
				for _, tag := range allTags {
					t := tag
					active := mk.TagFilter == t
					s.renderChoiceChip(tok, pal, mp, "", "mk-tag-"+t, "#"+t, active, func() {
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
			s.renderInlineError(tok, pal, "market-error", mk.Error)
		}

		if len(filtered) == 0 {
			msg := "未找到匹配条件的插件。"
			if len(mk.Entries) == 0 && !mk.Busy {
				msg = "当前订阅源还没有内容，点击右上角“刷新市场”获取。"
			}

			mygoui.Text(msg).Key("market-no-match").Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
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

		mygoui.Row().Key("market-split").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD), style.Align(style.Start)).Children(func() {
			mygoui.Column().Key("market-list").Style(style.Width(262), style.NoShrink(true), style.Gap(8)).Children(func() {
				for _, e := range filtered {
					entry := e
					active := entry.Key == selected.Key

					card := mygoui.Column().Key("mk-item-"+entry.Key).
						Style(style.Width(style.Fill), style.Padding(12, 14, 12, 14), style.Gap(4), style.Radius(tok.Metrics.RadiusMD), style.Cursor(style.CursorPointer)).
						Role(mygoui.RoleButton).
						Label("查看市场插件 " + entry.Name).
						Focusable()
					bg := pal.cardBg
					border := pal.border

					if active {
						bg = pal.accentSoft
						border = pal.accentBorder
					} else {
						card.Style(controlFeedback(pal))
					}

					card.Style(style.Background(toColor(bg)), style.BorderWidth(1), style.BorderColor(toColor(border))).Style(mp.hoverColors.attr())
					card.OnClick(func() {
						s.dispatch(domain.Action{Kind: domain.ActionSelectMarketEntry, StringValue: entry.Key})
					})

					card.Style(style.Overflow(style.ClipX), style.Align(style.Stretch)).Children(func() {
						mygoui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
							mygoui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
								mygoui.Text(entry.Name).
									Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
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

							mygoui.Text(statusText).Style(style.NoShrink(true), style.FontSize(11), style.FontWeight(600), style.TextColor(toColor(statusCol)), style.NoWrap(true))
						})
						sigTag := "未验证"
						if entry.Signature != "" && entry.HasPublisherKeys {
							sigTag = "已验证"
						}

						mygoui.Textf("%s · %s", entry.SourceName, sigTag).
							Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
						if entry.Description != "" {
							mygoui.Text(entry.Description).
								Style(style.MaxLines(2), style.Ellipsis("…"), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.45))
						}
					})
				}
			})

			mygoui.Column().Key("market-detail-wrap").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
				s.renderMarketDetailCard(tok, pal, mp, *selected, mk.DownloadingID)
			})
		})
	})
}

func (s *Shell) renderMarketDetailCard(tok theme.Tokens, pal uiPalette, mp motionProfile, e domain.MarketEntry, downloadingID string) {
	card := s.newSurfaceCard(tok, pal, mp)
	card.Children(func() {
		mygoui.Row().Key("mkd-head-"+e.ID).Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
			mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				mygoui.Text(e.Name).Style(style.FontSize(tok.Metrics.FontHeading), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
				meta := "v" + e.Version
				if e.Author != "" {
					meta += " · " + e.Author
				}
				if e.License != "" {
					meta += " · " + e.License
				}

				mygoui.Text(meta).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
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
			s.renderChoiceChip(tok, pal, mp, "", "btn-mk-install-"+e.ID, btnLabel, highlight, func() {
				if !busy {
					s.dispatch(domain.Action{Kind: domain.ActionInstallMarketPlugin, PluginID: pluginID})
				}
			})
		})

		if e.Description != "" {
			mygoui.Text(e.Description).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.65))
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

		mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))
		s.renderPathRow(tok, pal, "mkd-src-"+e.ID, "订阅来源", sourceDesc)
		if e.Installed {
			s.renderPathRow(tok, pal, "mkd-inst-"+e.ID, "本地版本", "v"+e.InstalledVersion)
		}
		s.renderPathRow(tok, pal, "mkd-sig-"+e.ID, "发布者验证", sigDesc)
		s.renderPathRow(tok, pal, "mkd-size-"+e.ID, "包体大小", formatBytes(e.Download.Size))
		s.renderPathRow(tok, pal, "mkd-caps-"+e.ID, "提供的功能", joinCapabilities(e.Capabilities))
		s.renderPathRow(tok, pal, "mkd-net-"+e.ID, "可访问网站", netDesc)
		s.renderPathRow(tok, pal, "mkd-local-"+e.ID, "本机/局域网访问", localDesc)
		s.renderPathRow(tok, pal, "mkd-sec-"+e.ID, "登录信息", secretDesc)
		if len(e.Tags) > 0 {
			s.renderPathRow(tok, pal, "mkd-tags-"+e.ID, "标签", strings.Join(e.Tags, " · "))
		}

		if e.Changelog != "" {
			mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider)))
			mygoui.Column().Key("mkd-log-"+e.ID).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				mygoui.Text("更新日志").Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

				mygoui.Text(e.Changelog).Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.55))
			})
		}

		if e.Homepage != "" {
			hp := e.Homepage
			mygoui.Row().Key("mkd-links-" + e.ID).Style(style.Padding(2, 0, 0, 0)).Children(func() {
				s.renderGhostButton(tok, pal, mp, "btn-mkd-home-"+e.ID, "打开项目主页", "在浏览器打开 "+e.Name+" 主页", func() {
					s.dispatch(domain.Action{Kind: domain.ActionOpenExternalURL, StringValue: hp})
				})
			})
		}
	})
}

func (s *Shell) renderMarketSourcesTab(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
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

	mygoui.Column().Key("market-sources-root").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		addCard := s.newSurfaceCard(tok, pal, mp)
		addCard.Children(func() {
			mygoui.Text("手动添加订阅源").Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

			mygoui.Text("风险提示：第三方订阅源由社区维护，请确认来源可信。订阅源只会访问公开的 https:// 地址，不会在启动时自动安装插件。").
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.55))
			mygoui.Row().Key("ms-add-inputs").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				s.draftInput(&s.marketURLDraft, mygoui.TextInput).
					Placeholder("https://example.org/musicforev/market-index.json").
					OnSubmit(submitAdd).Key("input-market-url").
					Style(style.Grow(2), style.MinWidth(240)).
					Label("订阅源地址")

				s.draftInput(&s.marketNameDraft, mygoui.TextInput).
					Placeholder("备注名称（可选）").
					OnSubmit(submitAdd).Key("input-market-name").
					Style(style.Grow(1), style.MinWidth(140)).
					Label("订阅源名称")

			})
			mygoui.Row().Key("ms-add-actions").Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				s.renderChoiceChip(tok, pal, mp, "", "btn-add-market-source", "添加订阅源", true, addSource)
				s.renderGhostButton(tok, pal, mp, "btn-add-demo-source", "载入内置示例", "载入内置离线示例源", func() {
					s.dispatch(domain.Action{Kind: domain.ActionAddDemoMarketSource})
				})
				if len(sources) > 0 {
					mygoui.Spacer()
					lbl := "刷新全部"
					if snap.Market.Busy {
						lbl = "同步中…"
					}
					s.renderGhostButton(tok, pal, mp, "btn-refresh-all-sources", lbl, "刷新全部已启用订阅源", refreshAll)
				}
			})
		})

		if len(sources) == 0 {
			mygoui.Text("尚未添加任何订阅源。").Key("ms-empty").Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textMuted)))
			return
		}

		for i, src := range sources {
			idx := i
			item := src
			sid := item.ID

			card := s.newSurfaceCard(tok, pal, mp)
			card.Children(func() {
				mygoui.Row().Key("ms-head-"+sid).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(2)).Children(func() {
						title := item.Name
						if title == "" {
							title = item.ID
						}
						if item.Builtin {
							title += " · 离线内置"
						}

						mygoui.Text(title).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontBody), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

						mygoui.Text(item.URL).
							Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
					})
					toggleLabel := "启用"
					if item.Enabled {
						toggleLabel = "停用"
					}
					nextOn := !item.Enabled
					s.renderChoiceChip(tok, pal, mp, "", "ms-toggle-"+sid, toggleLabel, item.Enabled, func() {
						s.dispatch(domain.Action{Kind: domain.ActionToggleMarketSource, StringValue: sid, BoolValue: nextOn})
					})
					if idx > 0 {
						s.renderGhostButton(tok, pal, mp, "ms-up-"+sid, "↑", "上移订阅源 "+item.Name, func() {
							s.dispatch(domain.Action{Kind: domain.ActionMoveMarketSource, StringValue: sid, Index: -1})
						})
					}
					if idx+1 < len(sources) {
						s.renderGhostButton(tok, pal, mp, "ms-down-"+sid, "↓", "下移订阅源 "+item.Name, func() {
							s.dispatch(domain.Action{Kind: domain.ActionMoveMarketSource, StringValue: sid, Index: 1})
						})
					}
					var refreshOne func()
					if !snap.Market.Busy {
						refreshOne = func() {
							s.dispatch(domain.Action{Kind: domain.ActionRefreshMarket, StringValue: sid})
						}
					}
					s.renderGhostButton(tok, pal, mp, "ms-sync-"+sid, "刷新", "刷新订阅源 "+item.Name, refreshOne)
					s.renderConfirmDangerButton(tok, pal, mp, "ms-del-"+sid, "删除", "确认删除？", "删除订阅源 "+item.Name, func() {
						s.dispatch(domain.Action{Kind: domain.ActionRemoveMarketSource, StringValue: sid})
					})
				})

				syncText := "尚未同步"
				if item.LastFetchedAt > 0 {
					syncText = "上次同步：" + time.Unix(item.LastFetchedAt, 0).Format("2006-01-02 15:04")
				}

				mygoui.Textf("共 %d 个插件 · %s", item.PluginCount, syncText).
					Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)))
				if item.LastError != "" {
					s.renderInlineError(tok, pal, "ms-err-"+sid, item.LastError)
				}
			})
		}
	})
}

// renderCommunitySection renders GitHub topic discovery and direct repository
// installs. It is embedded at the bottom of the merged 插件市场 tab.
func (s *Shell) renderCommunitySection(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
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

	mygoui.Column().Key("community-section-root").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceMD)).Children(func() {
		mygoui.Column().Key("community-section-head").Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
			mygoui.Text("社区插件").
				Style(style.FontSize(tok.Metrics.FontXS), style.FontWeight(600), style.TextColor(toColor(pal.accent)))

			mygoui.Text("也可以从公开的社区插件仓库安装，或粘贴插件仓库地址 / 安装链接。").
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.5))
		})

		// Direct GitHub repository / deep-link paste installer card.

		installCard := s.newSurfaceCard(tok, pal, mp)
		installCard.Children(func() {
			mygoui.Text("从仓库地址或安装链接安装").
				Style(style.FontSize(tok.Metrics.FontSM), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))

			mygoui.Text("支持粘贴 GitHub 仓库（如 owner/repo）、仓库地址或安装链接，下载后会先显示权限确认。").
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)), style.LineHeight(1.5))
			mygoui.Row().Key("community-install-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				s.draftInput(&s.githubRepoDraft, mygoui.TextInput).
					Placeholder("例如 owner/repo 或插件安装链接").
					OnSubmit(submitInstall).Key("input-github-repo").
					Style(style.Grow(1), style.MinWidth(0)).
					Label("插件仓库地址或安装链接")

				btnLabel := "下载并预览"
				if comm.InstallingRef != "" {
					btnLabel = "正在下载…"
				}
				s.renderChoiceChip(tok, pal, mp, "", "btn-github-install", btnLabel, true, installBtn)
			})

			mygoui.Text("安装前会显示插件需要的权限，确认后才会继续。").
				Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.45))
		})

		// GitHub topic:mygo-music-plugin live discovery toolbar.
		mygoui.Row().Key("community-search-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			s.draftInput(&s.communityQuery, mygoui.SearchField).
				Placeholder("搜索社区插件…").
				OnSubmit(submitSearch).Key("community-search-input").
				Style(style.Grow(1), style.MinWidth(0)).
				Label("搜索社区插件仓库")

			refLabel := "刷新社区发现"
			if comm.Busy {
				refLabel = "查询中…"
			}
			s.renderChoiceChip(tok, pal, mp, "", "btn-community-refresh", refLabel, false, refreshCommunity)
		})

		if comm.Error != "" {
			s.renderInlineError(tok, pal, "community-error", comm.Error)
		}

		if len(comm.Repos) == 0 {
			card := s.newSurfaceCard(tok, pal, mp)
			card.Children(func() {
				if comm.Busy {
					mygoui.Text("正在获取社区插件…").
						Style(style.FontSize(tok.Metrics.FontBody), style.TextColor(toColor(pal.textSecondary)))
				} else {
					mygoui.Text("暂未获取到社区插件。点击「刷新社区发现」重试，或直接粘贴仓库地址安装。").
						Style(style.FontSize(tok.Metrics.FontBody), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.6))
				}
			})
			return
		}

		mygoui.Column().Key("community-repo-list").Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
			for _, repo := range comm.Repos {
				item := repo
				fullName := item.FullName

				card := s.newSurfaceCard(tok, pal, mp)
				card.Children(func() {
					mygoui.Row().Key("comm-head-"+fullName).Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
						mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Overflow(style.ClipX), style.Align(style.Stretch), style.Gap(3)).Children(func() {
							mygoui.Text(item.Name).
								Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontBody), style.FontWeight(600), style.TextColor(toColor(pal.textPrimary)))
							meta := fmt.Sprintf("%s · ★ %d", fullName, item.Stars)
							if item.License != "" {
								meta += " · " + item.License
							}
							if item.UpdatedAt != "" {
								meta += " · 更新 " + item.UpdatedAt
							}

							mygoui.Text(meta).
								Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
						})

						installingThis := strings.EqualFold(comm.InstallingRef, fullName)
						instLabel := "预览并安装"
						if installingThis {
							instLabel = "正在下载…"
						}
						busy := comm.InstallingRef != ""
						s.renderChoiceChip(tok, pal, mp, "", "comm-install-"+fullName, instLabel, true, func() {
							if !busy {
								s.dispatch(domain.Action{Kind: domain.ActionInstallGitHubPlugin, StringValue: fullName})
							}
						})
						if item.HTMLURL != "" {
							urlStr := item.HTMLURL
							s.renderGhostButton(tok, pal, mp, "comm-open-"+fullName, "打开主页", "在浏览器打开 "+fullName, func() {
								s.dispatch(domain.Action{Kind: domain.ActionOpenExternalURL, StringValue: urlStr})
							})
						}
					})

					if item.Description != "" {
						mygoui.Text(item.Description).
							Style(style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textSecondary)), style.LineHeight(1.55))
					}

					if len(item.Topics) > 0 {
						mygoui.Row().Key("comm-topics-"+fullName).Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
							limit := min(len(item.Topics), 6)
							for ti := range limit {
								topic := item.Topics[ti]

								mygoui.Box().
									Style(style.Padding(2, 8, 2, 8), style.Radius(tok.Metrics.RadiusPill), style.Background(toColor(pal.controlBg)), style.BorderWidth(1), style.BorderColor(toColor(pal.controlBorder))).
									Children(func() {
										mygoui.Text("#"+topic).Style(style.FontSize(11), style.TextColor(toColor(pal.textMuted)), style.NoWrap(true))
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
