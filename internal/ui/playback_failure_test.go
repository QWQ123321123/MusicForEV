package ui

import (
	"testing"

	"musicforev/internal/domain"
)

func TestPlaybackFailureReason(t *testing.T) {
	const ambiguous = "可能需要 VIP，或该音源暂无版权。请在原平台确认，或尝试换源。"
	for _, tc := range []struct{ raw, want string }{
		{"插件 kugou-lite.stream 失败：unavailable: 酷狗不给播放这首：需要 VIP 或没有版权", ambiguous},
		{"插件 kugou-lite.stream 失败：unavailable: Kugou won't play this one: VIP or copyright", ambiguous},
		{"插件 demo.resolveStream 失败：Error: 暂无版权", "该音源暂无这首歌的播放版权，请尝试换源。"},
		{"插件 demo.stream 失败：unavailable: 登录后才能播放这首", "请先登录该音源，再重试播放。"},
		{"插件 demo.stream 失败：signIn: 酷狗登录已失效，请重新登录", "登录已失效，请重新登录该音源后重试。"},
		{"插件 demo.stream 失败：unavailable: 此账号只能试听这首歌", "此账号只能试听这首歌"},
		{"插件 demo.stream 失败：unavailable: unavailable", "音源未提供可播放的音频，请稍后重试或换源。"},
		{"插件 demo.stream 失败：无法查询版权信息（HTTP 403）", "无法查询版权信息（HTTP 403）"},
		{"无法解码《暂无版权》", "无法解码《暂无版权》"},
	} {
		if got := playbackFailureReason(tc.raw); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestPlaybackFailureReasonHasOwnRow(t *testing.T) {
	st, _, tt, _ := listeningShell(t)
	st.Playback.Current.SourceID = "plug"
	st.Plugins = []domain.PluginInfo{{Manifest: domain.PluginManifest{ID: "plug", Name: "示例音源"}}}
	st.Playback.Status = domain.PlaybackStopped
	st.Playback.LoadErrorID = 1
	st.Playback.LoadError = "插件 plug.stream 失败：unavailable: 需要 VIP 或没有版权"
	tt.Frame()
	settleTransitions(tt)
	reason, ok := tt.Find(playbackFailureReason(st.Playback.LoadError))
	if !ok || !tt.HasText("播放失败 · 示例音源") || tt.HasText("plug.stream") {
		t.Fatal(tt.Texts())
	}
	for _, label := range []string{"重试", "为当前曲目换源", "关闭播放错误"} {
		btn, ok := tt.Find(label)
		if !ok || reason.Y < btn.Y+btn.H || reason.X+reason.W < btn.X+btn.W-1 {
			t.Fatalf("reason %+v should span the row below %s %+v", reason, label, btn)
		}
	}
	st.Playback.LoadError = ""
	tt.Frame()
	if tt.HasText("可能需要 VIP") {
		t.Fatal("stale playback reason")
	}
	st.Playback.LoadErrorID++
	st.Playback.LoadError = "插件 plug.stream 失败：unavailable: Sign in to play this"
	tt.Frame()
	if !tt.HasText("请先登录该音源") || tt.HasText("可能需要 VIP") {
		t.Fatal(tt.Texts())
	}
}

func TestPlaybackFailureSkipOnlyWhenAvailable(t *testing.T) {
	st, _, tt, last := listeningShell(t)
	st.Playback.Status = domain.PlaybackStopped
	st.Playback.LoadErrorID, st.Playback.LoadError = 9, "音源暂时不可用"
	st.Playback.CanSkip = true
	tt.Frame()
	const label = "跳过播放失败的歌曲"
	if err := tt.Click(label); err != nil || last.Kind != domain.ActionNextTrack {
		t.Fatalf("skip: %v, action=%v", err, last.Kind)
	}
	st.Playback.LoadError = ""
	tt.Frame()
	tt.Frame()
	st.Playback.CanSkip = false
	st.Playback.LoadErrorID++
	st.Playback.LoadError = "队尾曲目无法播放"
	tt.Frame()
	if _, ok := tt.Find(label); ok || !tt.HasText("重试") || !tt.HasText("换源") {
		t.Fatalf("wrong end-of-queue actions: %v", tt.Texts())
	}
}
