package ui

import (
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func newSettingsTestShell(t *testing.T, update domain.UpdateState, onExtra func(domain.Action)) (*domain.Snapshot, *Shell, *mygoui.Tester) {
	t.Helper()
	if err := ensureDisplayFonts(); err != nil {
		t.Fatalf("register embedded display font failed: %v", err)
	}
	state, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavSettings,
		Settings: domain.DefaultSettings(),
		Update:   update,
	}, nil, onExtra)
	tt.SetSize(1120, 3400)
	settleTransitions(tt)
	return state, shell, tt
}

func TestUpdateSettingsCardIdleAndCheck(t *testing.T) {
	var actions []domain.Action
	state, _, tt := newSettingsTestShell(t, domain.UpdateState{CurrentVersion: "0.1.0"}, func(a domain.Action) {
		actions = append(actions, a)
	})

	if !tt.HasText("软件更新") || !tt.HasText("v0.1.0") {
		t.Fatalf("expected update card with current version, texts=%q", tt.Texts())
	}
	if !tt.HasText("检查更新") {
		t.Fatalf("expected check button in idle state, texts=%q", tt.Texts())
	}
	// 尚未检查时说明镜像回退策略，用户才能预期国内网络行为。
	if !tt.HasText("GitHub 直连失败时会自动尝试镜像站，更新包仍需通过签名校验。") {
		t.Fatalf("expected mirror fallback description, texts=%q", tt.Texts())
	}
	if err := tt.Click("检查更新"); err != nil {
		t.Fatalf("check update click failed: %v", err)
	}
	if !state.Update.Checking || !state.Update.Checked {
		t.Fatalf("expected checking state after dispatch, got %+v", state.Update)
	}
	settleTransitions(tt)
	if !tt.HasText("正在检查…") || !tt.HasText("正在连接 GitHub Release 与镜像站获取版本清单…") {
		t.Fatalf("expected checking caption and disabled button, texts=%q", tt.Texts())
	}
	found := false
	for _, a := range actions {
		if a.Kind == domain.ActionCheckUpdate {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected ActionCheckUpdate dispatch, got %+v", actions)
	}
}

func TestUpdateSettingsCardAvailableAndInstall(t *testing.T) {
	var actions []domain.Action
	state, _, tt := newSettingsTestShell(t, domain.UpdateState{
		CurrentVersion: "0.1.0",
		Checked:        true,
		Available: &domain.UpdateInfo{
			Version: "0.2.0",
			Notes:   "新增自动暂停与镜像更新。",
			Date:    "2026-12-12",
		},
	}, func(a domain.Action) {
		actions = append(actions, a)
	})

	if !tt.HasText("发现新版本 v0.2.0 · 2026-12-12") || !tt.HasText("新增自动暂停与镜像更新。") {
		t.Fatalf("expected release title and notes, texts=%q", tt.Texts())
	}
	if !tt.HasText("下载并安装 v0.2.0") {
		t.Fatalf("expected install button, texts=%q", tt.Texts())
	}
	if err := tt.Click("下载并安装 v0.2.0"); err != nil {
		t.Fatalf("install click failed: %v", err)
	}
	if !state.Update.Downloading {
		t.Fatalf("expected downloading state after dispatch, got %+v", state.Update)
	}
	settleTransitions(tt)
	if !tt.HasText("正在下载…") || !tt.HasText("正在下载并校验") {
		t.Fatalf("expected downloading caption, texts=%q", tt.Texts())
	}
	if len(actions) == 0 || actions[len(actions)-1].Kind != domain.ActionInstallUpdate {
		t.Fatalf("expected ActionInstallUpdate dispatch, got %+v", actions)
	}
}

func TestUpdateSettingsCardProgressInstalledAndError(t *testing.T) {
	t.Run("progress", func(t *testing.T) {
		_, _, tt := newSettingsTestShell(t, domain.UpdateState{
			CurrentVersion: "0.1.0",
			Checked:        true,
			Available:      &domain.UpdateInfo{Version: "0.2.0"},
			Downloading:    true,
			Downloaded:     5 * 1024 * 1024,
			Total:          10 * 1024 * 1024,
		}, nil)
		if !tt.HasText("正在下载并校验… 50%（5.0 MB / 10.0 MB）") {
			t.Fatalf("expected percentage caption, texts=%q", tt.Texts())
		}
	})

	t.Run("installed", func(t *testing.T) {
		var actions []domain.Action
		_, _, tt := newSettingsTestShell(t, domain.UpdateState{
			CurrentVersion: "0.1.0",
			Checked:        true,
			Available:      &domain.UpdateInfo{Version: "0.2.0"},
			Installed:      true,
		}, func(a domain.Action) {
			actions = append(actions, a)
		})
		if !tt.HasText("新版本已下载并通过签名校验，重新启动后生效。") {
			t.Fatalf("expected installed hint, texts=%q", tt.Texts())
		}
		if err := tt.Click("重新启动以完成更新"); err != nil {
			t.Fatalf("relaunch click failed: %v", err)
		}
		found := false
		for _, a := range actions {
			if a.Kind == domain.ActionRelaunchUpdate {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected ActionRelaunchUpdate dispatch, got %+v", actions)
		}
	})

	t.Run("error", func(t *testing.T) {
		_, _, tt := newSettingsTestShell(t, domain.UpdateState{
			CurrentVersion: "0.1.0",
			Checked:        true,
			Error:          "检查更新失败：连接更新服务器超时，请检查网络后重试。",
		}, nil)
		if !tt.HasText("检查更新失败：连接更新服务器超时，请检查网络后重试。") {
			t.Fatalf("expected error text, texts=%q", tt.Texts())
		}
		if !tt.HasText("上次检查未完成，可稍后重试。GitHub 直连失败时会自动尝试镜像站。") {
			t.Fatalf("expected retry hint after failure, texts=%q", tt.Texts())
		}
		if !tt.HasText("检查更新") {
			t.Fatalf("expected retry button after failure, texts=%q", tt.Texts())
		}
	})
}

func TestPlaybackSettingsDevicePauseToggle(t *testing.T) {
	var actions []domain.Action
	state, _, tt := newSettingsTestShell(t, domain.UpdateState{}, func(a domain.Action) {
		actions = append(actions, a)
	})

	if !tt.HasText("输出设备断开时自动暂停") || !tt.HasText("已开启") {
		t.Fatalf("expected device pause row enabled by default, texts=%q", tt.Texts())
	}
	if err := tt.Click("已开启"); err != nil {
		t.Fatalf("device pause toggle click failed: %v", err)
	}
	if state.Settings.AutoPauseOnDeviceLost {
		t.Fatal("expected auto pause to be disabled after toggle")
	}
	found := false
	for _, a := range actions {
		if a.Kind == domain.ActionSetAutoPauseOnDeviceLost && !a.BoolValue {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected ActionSetAutoPauseOnDeviceLost(false), got %+v", actions)
	}
}
