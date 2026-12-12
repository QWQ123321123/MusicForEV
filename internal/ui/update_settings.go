package ui

import (
	"fmt"
	"strings"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// renderUpdateSettingsCard draws the signed update flow: check, download and
// relaunch. Network work lives in the host; this card only reads the immutable
// snapshot and dispatches user intent.
func (s *Shell) renderUpdateSettingsCard(c *mygoui.Context, tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	u := snap.Update
	version := displayAppVersion(u.CurrentVersion)
	status := "尚未检查更新。GitHub 直连失败时会自动尝试镜像站，更新包仍需通过签名校验。"
	if u.Error != "" && !u.Checking && !u.Downloading {
		status = "上次检查未完成，可稍后重试。GitHub 直连失败时会自动尝试镜像站。"
	}
	if u.Checked && u.Available == nil && !u.Checking && u.Error == "" {
		status = "当前已是最新版本。更新包通过 GitHub Release 分发，并经 Ed25519 签名校验。"
	}
	if u.Checking {
		status = "正在连接 GitHub Release 与镜像站获取版本清单…"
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
			mygoui.Text(c.Key("update-installed"), "新版本已下载并通过签名校验，重新启动后生效。").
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
		return "正在下载并校验"
	case u.Checking:
		return "正在检查版本"
	case u.Available != nil:
		return "下载并安装"
	default:
		return "手动检查"
	}
}

func updateActionDescription(u domain.UpdateState) string {
	switch {
	case u.Installed:
		return "更新已暂存到安装目录，重新启动 MusicForEV 后切换为新版本。"
	case u.Downloading:
		return "下载完成后会原地替换程序文件，播放状态在重启前保持不变。"
	case u.Available != nil:
		return "下载经过 Ed25519 签名校验的安装包并原地更新，重启后生效。"
	default:
		return "通过 GitHub Release 检查新版本；国内网络无法直连时会自动切换镜像站。"
	}
}

func updateDownloadCaption(u domain.UpdateState) string {
	if u.Total > 0 {
		pct := int(u.Progress()*100 + 0.5)
		return fmt.Sprintf("正在下载并校验… %d%%（%s / %s）", pct, formatBytes(u.Downloaded), formatBytes(u.Total))
	}
	return fmt.Sprintf("正在准备下载… 已接收 %s", formatBytes(u.Downloaded))
}
