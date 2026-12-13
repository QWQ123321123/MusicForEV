package ui

import (
	"fmt"
	"strings"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// OpenUpdateSettings brings both tray and in-app checks to the same feedback surface.
func (s *Shell) OpenUpdateSettings() {
	s.settingsTab = "关于与更新"
	s.confirmActionKey = ""
	s.dispatch(domain.Action{Kind: domain.ActionSetQueueDrawerOpen, BoolValue: false})
	s.dispatch(domain.Action{Kind: domain.ActionNavigate, Section: domain.NavSettings})
}

// Dismissal belongs to this window, not the persisted update preference.
func (s *Shell) renderUpdateReminder(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, inset float32) {
	u := snap.Update
	if snap.Settings.DisableAutoUpdateChecks || u.Available == nil || u.Checking || u.Downloading || u.Installed ||
		(snap.Section == domain.NavSettings && s.settingsTab == "关于与更新") {
		return
	}
	version := strings.TrimSpace(u.Available.Version)
	if version == "" || version == s.dismissedUpdateVersion {
		return
	}
	m := tok.Metrics
	mygoui.Row(c.Key("update-reminder")).
		Shrink(0).
		Margin(0, inset, m.SpaceSM, inset).
		Padding(m.SpaceXS, m.SpaceSM).
		Gap(m.SpaceSM).
		AlignItems(mygoui.Center).
		Background(toColor(tok.Colors.NoticeBg)).
		Border(1, toColor(tok.Colors.NoticeBorder)).
		Radius(m.RadiusSM).
		Transition(mp.notice).
		Children(func() {
			mygoui.Text(c.Key("update-reminder-title"), "发现新版本 "+displayAppVersion(version)).
				Grow(1).MinWidth(0).FontSize(m.FontSM).FontWeight(600).
				TextColor(toColor(pal.textPrimary)).NoWrap().Ellipsis("…")
			s.renderGhostButton(c, tok, pal, mp, "update-later", "稍后再说", "稍后再说", func() {
				s.dismissedUpdateVersion = version
			})
			s.renderChoiceChip(c, tok, pal, mp, "", "update-details", "查看更新", true, func() {
				s.dismissedUpdateVersion = version
				s.OpenUpdateSettings()
			})
		})
}

// renderUpdateSettingsCard draws the signed update flow: check, download and
// relaunch. Network work lives in the host; this card only reads the immutable
// snapshot and dispatches user intent.
func (s *Shell) renderUpdateSettingsCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	u := snap.Update
	version := displayAppVersion(u.CurrentVersion)
	status := "尚未检查更新。"
	switch {
	case u.Checking:
		status = "正在检查新版本…"
	case u.Installed:
		status = "等待重新启动。"
	case u.Downloading:
		status = "正在下载更新…"
	case u.Available != nil:
		status = "有可用更新。"
	case u.Error != "":
		status = "上次检查未完成，可稍后重试。"
	case u.Checked:
		status = "当前已是最新版本。"
	}

	s.renderSettingsCard(c, tok, pal, mp, "settings-update", "软件更新", func() {
		s.renderSettingRow(c, tok, pal, "row-update-version", "当前版本", status, func() {
			mygoui.Text(c.Key("update-current-version"), version).
				FontSize(tok.Metrics.FontSM).
				FontWeight(600).
				TextColor(toColor(pal.textSecondary)).
				NoWrap()
		})

		if u.Available != nil {
			mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
			title := "发现新版本 " + displayAppVersion(u.Available.Version)
			if u.Available.Date != "" {
				title += " · " + u.Available.Date
			}
			mygoui.Text(c.Key("update-available-title"), title).
				FontSize(tok.Metrics.FontSM).
				FontWeight(600).
				TextColor(toColor(pal.textPrimary)).
				LineHeight(1.4)
			if notes := trimUpdateNotes(u.Available.Notes); notes != "" {
				mygoui.Text(c.Key("update-release-notes"), notes).
					FontSize(tok.Metrics.FontXS).
					TextColor(toColor(pal.textMuted)).
					LineHeight(1.55)
			}
		}

		if u.Downloading {
			mygoui.Progress(c.Key("update-progress"), u.Progress()).FillWidth()
			mygoui.Text(c.Key("update-progress-caption"), updateDownloadCaption(u)).
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textSecondary)).
				LineHeight(1.5)
		}

		if u.Installed {
			mygoui.Text(c.Key("update-installed"), "新版本已下载完成，重新启动后生效。").
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.accent)).
				LineHeight(1.5)
		}

		if u.Error != "" && !u.Downloading {
			mygoui.Text(c.Key("update-error"), u.Error).
				FontSize(tok.Metrics.FontXS).
				TextColor(toColor(pal.textMuted)).
				LineHeight(1.55)
		}

		mygoui.Box(c).FillWidth().Height(1).Background(toColor(pal.divider)).Transition(mp.surfaceColors)
		s.renderSettingRow(c, tok, pal, "row-update-action", updateActionTitle(u), updateActionDescription(u), func() {
			switch {
			case u.Installed:
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-relaunch-update", "重新启动以完成更新", true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionRelaunchUpdate})
				})
			case u.Downloading:
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-update-downloading", "正在下载…", false, nil)
			case u.Checking:
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-update-checking", "正在检查…", false, nil)
			case u.Available != nil:
				label := "下载并安装 " + displayAppVersion(u.Available.Version)
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-install-update", label, true, func() {
					s.dispatch(domain.Action{Kind: domain.ActionInstallUpdate})
				})
			default:
				s.renderChoiceChip(c, tok, pal, mp, "", "btn-check-update", "检查更新", false, func() {
					s.dispatch(domain.Action{Kind: domain.ActionCheckUpdate})
				})
			}
		})
		enabled := !snap.Settings.DisableAutoUpdateChecks
		s.renderSettingRow(c, tok, pal, "row-auto-updates", "自动检查更新", "启动后检查一次，之后每 6 小时检查一次。仅提醒，不自动下载。", func() {
			label := "已关闭"
			if enabled {
				label = "已开启"
			}
			s.renderChoiceChip(c, tok, pal, mp, "", "btn-auto-updates", label, enabled, func() {
				s.dispatch(domain.Action{Kind: domain.ActionSetAutoUpdateChecks, BoolValue: !enabled})
			})
		})
	})
}

func displayAppVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "开发版"
	}
	if strings.HasPrefix(v, "v") || strings.HasPrefix(v, "V") {
		return v
	}
	return "v" + v
}

func trimUpdateNotes(notes string) string {
	notes = strings.TrimSpace(strings.ReplaceAll(notes, "\r\n", "\n"))
	if notes == "" {
		return ""
	}
	const limit = 1400
	runes := []rune(notes)
	if len(runes) > limit {
		return string(runes[:limit]) + "\n…"
	}
	return notes
}

func updateActionTitle(u domain.UpdateState) string {
	switch {
	case u.Installed:
		return "应用更新"
	case u.Downloading:
		return "正在下载更新"
	case u.Checking:
		return "正在检查更新"
	case u.Available != nil:
		return "下载并安装"
	default:
		return "手动检查"
	}
}

func updateActionDescription(u domain.UpdateState) string {
	switch {
	case u.Installed:
		return "更新已准备好，重新启动 MusicForEV 后生效。"
	case u.Downloading:
		return "下载完成后会自动安装，重新启动前播放状态保持不变。"
	case u.Available != nil:
		return "下载并安装新版本，完成后重新启动即可生效。"
	default:
		return "检查是否有新版本可用。"
	}
}

func updateDownloadCaption(u domain.UpdateState) string {
	if u.Total > 0 {
		pct := int(u.Progress()*100 + 0.5)
		return fmt.Sprintf("正在下载更新… %d%%（%s / %s）", pct, formatBytes(u.Downloaded), formatBytes(u.Total))
	}
	return fmt.Sprintf("正在准备下载… 已接收 %s", formatBytes(u.Downloaded))
}
