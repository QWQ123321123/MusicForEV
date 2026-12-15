package ui

import (
	"fmt"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

func streamQualityLabel(q domain.StreamQuality) string {
	switch q {
	case domain.StreamQualityStandard:
		return "标准"
	case domain.StreamQualityLossless:
		return "无损"
	default:
		return "较高"
	}
}

func downloadProgressRatio(rec domain.DownloadRecord) float64 {
	if rec.Total <= 0 {
		return 0
	}
	ratio := float64(rec.Downloaded) / float64(rec.Total)
	if ratio < 0 {
		return 0
	}
	if ratio > 1 {
		return 1
	}
	return ratio
}

// The library menu and the inline controls must agree on what a download click does.
func trackDownloadAction(rec domain.DownloadRecord, tr domain.Track) (text, short, label string, action domain.Action) {
	if tr.SourceID == "" || tr.SourceID == "local" {
		return
	}
	switch rec.Status {
	case domain.DownloadQueued:
		return "排队中", "…", "取消下载", domain.Action{Kind: domain.ActionCancelDownload, TrackKey: tr.Key}
	case domain.DownloadDownloading:
		progress := fmt.Sprintf("%d%%", int(downloadProgressRatio(rec)*100))
		return "取消 " + progress, progress, "取消下载", domain.Action{Kind: domain.ActionCancelDownload, TrackKey: tr.Key}
	case domain.DownloadCompleted:
		return "已下载", "✓", "在文件夹中显示", domain.Action{Kind: domain.ActionRevealDownload, TrackKey: tr.Key}
	case domain.DownloadFailed:
		return "重试下载", "重试", "重新下载", domain.Action{Kind: domain.ActionRetryDownload, TrackKey: tr.Key}
	}
	return "下载", "↓", "下载", domain.Action{Kind: domain.ActionDownloadTrack, Track: &tr}
}

func (s *Shell) renderDownloadAction(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, prefix string, tr domain.Track, compact bool) {
	text, short, label, action := trackDownloadAction(snap.DownloadByKey[tr.Key], tr)
	if label == "" {
		return
	}
	if compact {
		text = short
	}
	s.renderGhostButton(tok, pal, mp, fmt.Sprintf("%s-dl-%s", prefix, tr.Key), text, label+" "+trackDisplayTitle(tr), func() { s.dispatch(action) })
}

// renderDownloadSettingsCard exposes the shared online quality, download root
// and live queue state. It only reads the snapshot and dispatches actions.
func (s *Shell) renderDownloadSettingsCard(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot) {
	quality := snap.Settings.StreamQuality
	if !quality.Valid() {
		quality = domain.DefaultStreamQuality
	}

	var active []domain.DownloadRecord
	var failed []domain.DownloadRecord
	queued, completed := 0, 0
	for _, rec := range snap.Downloads {
		switch rec.Status {
		case domain.DownloadQueued:
			queued++
		case domain.DownloadDownloading:
			active = append(active, rec)
		case domain.DownloadFailed:
			failed = append(failed, rec)
		case domain.DownloadCompleted:
			completed++
		}
	}

	s.renderSettingsCard(tok, pal, mp, "settings-downloads", "在线音质与下载", func() {
		s.renderSettingRow(tok, pal, "row-stream-quality", "在线音质", "播放与下载共用；音源不提供所选档位时会自动降级到较高音质。", func() {
			mygoui.Row().Key("stream-quality-group").Style(style.Gap(6)).Children(func() {
				for _, opt := range []domain.StreamQuality{
					domain.StreamQualityStandard,
					domain.StreamQualityHigh,
					domain.StreamQualityLossless,
				} {
					q := opt
					s.renderChoiceChip(tok, pal, mp, "stream-quality", "quality-"+string(q), streamQualityLabel(q), quality == q, func() {
						s.dispatch(domain.Action{Kind: domain.ActionSetStreamQuality, StringValue: string(q)})
					})
				}
			})
		})

		mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())

		s.renderSettingRow(tok, pal, "row-download-dir", "下载目录", snap.Storage.DownloadDir, func() {
			mygoui.Row().Key("download-dir-actions").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				s.renderGhostButton(tok, pal, mp, "btn-download-dir-pick", "更改目录", "更改下载目录", func() {
					s.dispatch(domain.Action{Kind: domain.ActionPickDownloadDir})
				})
				if snap.Settings.DownloadDir != "" {
					s.renderGhostButton(tok, pal, mp, "btn-download-dir-reset", "恢复默认", "恢复默认下载目录", func() {
						s.dispatch(domain.Action{Kind: domain.ActionResetDownloadDir})
					})
				}
				s.renderGhostButton(tok, pal, mp, "btn-download-dir-open", "打开目录", "打开下载目录", func() {
					s.dispatch(domain.Action{Kind: domain.ActionOpenDownloadDir})
				})
			})
		})

		mygoui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(toColor(pal.divider))).Style(mp.surfaceColors.attr())

		summary := fmt.Sprintf("已完成 %d 首", completed)
		if queued > 0 {
			summary += fmt.Sprintf(" · 排队 %d 首", queued)
		}
		if len(active) == 0 && len(failed) == 0 {
			s.renderSettingRow(tok, pal, "row-download-queue", "下载任务", summary+"。在曲目详情、搜索与合集页可随时下载。", func() {
				s.renderGhostButton(tok, pal, mp, "btn-download-open", "打开下载目录", "打开下载目录", func() {
					s.dispatch(domain.Action{Kind: domain.ActionOpenDownloadDir})
				})
			})
			return
		}

		mygoui.Column().Key("download-jobs").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			mygoui.Text(summary).Style(style.FontSize(tok.Metrics.FontXS), style.TextColor(toColor(pal.textMuted)))
			for i, rec := range active {
				job := rec
				mygoui.Row().Key(fmt.Sprintf("download-active-%d", i)).Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
					mygoui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						mygoui.Text(job.Title).Style(style.Width(style.Fill), style.SingleLine(true), style.FontSize(tok.Metrics.FontSM), style.TextColor(toColor(pal.textPrimary)))
						mygoui.ProgressBar(downloadProgressRatio(job)).Key(fmt.Sprintf("download-progress-%d", i)).Style(style.Width(style.Fill))
					})
					s.renderGhostButton(tok, pal, mp, fmt.Sprintf("download-cancel-%d", i), "取消", "取消下载 "+job.Title, func() {
						s.dispatch(domain.Action{Kind: domain.ActionCancelDownload, TrackKey: job.TrackKey})
					})
				})
			}
			for i, rec := range failed {
				job := rec
				desc := job.Error
				if desc == "" {
					desc = "下载失败，可重试。"
				}
				if job.Downloaded > 0 {
					desc = fmt.Sprintf("已保留 %.1f MB · %s", float64(job.Downloaded)/(1024*1024), desc)
				}
				s.renderSettingRow(tok, pal, fmt.Sprintf("download-failed-%d", i), job.Title, desc, func() {
					s.renderGhostButton(tok, pal, mp, fmt.Sprintf("download-retry-%d", i), "重试", "重新下载 "+job.Title, func() {
						s.dispatch(domain.Action{Kind: domain.ActionRetryDownload, TrackKey: job.TrackKey})
					})
					if job.FilePath != "" {
						s.renderGhostButton(tok, pal, mp, fmt.Sprintf("download-discard-%d", i), "取消", "取消下载 "+job.Title, func() { s.dispatch(domain.Action{Kind: domain.ActionCancelDownload, TrackKey: job.TrackKey}) })
					}
				})
			}
		})
	})
}
