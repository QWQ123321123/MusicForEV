package ui

import (
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func listeningShell(t *testing.T) (*domain.Snapshot, *Shell, *snapshotTester, *domain.Action) {
	t.Helper()
	a := domain.Track{Key: "plug:1", Title: "测试曲一", Artist: "示例乐队", Available: true, DurationMS: 120000}
	b := a
	b.Key = "plug:2"
	b.Title = "测试曲二"
	var last domain.Action
	state, s, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings(), Playback: domain.PlaybackSnapshot{Current: &a, Queue: []domain.Track{a, b}, Status: domain.PlaybackPaused, PositionMS: 35000, DurationMS: a.DurationMS, BufferedRatio: .75}}, nil, func(a domain.Action) {
		if a.Kind != domain.ActionPrepareTrack && a.Kind != domain.ActionCancelTrackPrepare {
			last = a
		}
	})
	tt.Resize(860, 560)
	tt.Frame()
	settleTransitions(tt)
	return state, s, tt, &last
}

func TestListeningHomeAndSeekPreview(t *testing.T) {
	st, _, tt, last := listeningShell(t)
	if err := tt.Click("继续播放"); err != nil || last.Kind != domain.ActionTogglePlayPause || st.Playback.PositionMS != 35000 {
		t.Fatal(err, last, tt.Texts())
	}
	st.Playback.Status = domain.PlaybackPaused
	st.LibraryTracks = st.Playback.Queue
	st.TrackMeta = map[domain.TrackKey]domain.TrackUserSummary{"plug:2": {Liked: true, InLibrary: true}}
	ev := domain.StatsRecentEvent{Event: domain.PlayEvent{TrackKey: "plug:1"}}
	st.Stats.Recent = []domain.StatsRecentEvent{ev, ev}
	tt.Frame()
	settleTransitions(tt)
	for label, key := range map[string]domain.TrackKey{"最近播放 · 1 首": "plug:1", "红心收藏 · 1 首": "plug:2"} {
		if err := tt.Click(label); err != nil || last.Kind != domain.ActionPlayTrackList || len(last.Tracks) != 1 || last.Tracks[0].Key != key {
			t.Fatal(err, last, tt.Texts())
		}
	}
	r, ok := tt.Find("播放进度")
	if !ok {
		t.Fatal(tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.MoveTo(mygoui.Point{X: x, Y: y})
	tt.Frame()
	if !tt.HasText("01:00  ·  缓存 75%") {
		t.Fatal("preview missing", tt.Texts())
	}
	preview, ok := tt.Find("01:00  ·  缓存 75%")
	play, found := tt.Find("播放")
	if !ok || !found || preview.Y+preview.H > play.Y {
		t.Fatalf("preview %+v overlaps playback controls %+v", preview, play)
	}
	tt.Press(mygoui.Point{X: x, Y: y}, 0)
	tt.MoveTo(mygoui.Point{X: x + r.W/4, Y: y})
	tt.Frame()
	if !tt.HasText("01:30  ·  缓存 75%") {
		t.Fatal(tt.Texts())
	}
	tt.Release(mygoui.Point{X: x + r.W/4, Y: y})
	if last.Kind != domain.ActionSeekMS || last.Int64Value != 90000 {
		t.Fatal(last)
	}
	tt.MoveTo(mygoui.Point{X: 1, Y: 1})
	tt.Frame()
	if tt.HasText("01:30  ·  缓存 75%") {
		t.Fatal("preview stuck")
	}
}

func TestListeningQueueControls(t *testing.T) {
	st, _, tt, last := listeningShell(t)
	st.QueueOpen = true
	tt.Frame()
	settleTransitions(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	click("定位当前曲目")
	click("队列去重")
	if last.Kind != domain.ActionDedupeQueue {
		t.Fatal(last)
	}
	click("调整队列顺序")
	click("下移 测试曲一")
	if last.Kind != domain.ActionMoveQueue || last.SecondaryID != 1 {
		t.Fatal(last)
	}
	click("保存队列为歌单")
	click("队列歌单名称")
	tt.Type("旅行")
	tt.Key(0, mygoui.KeyEnter)
	if last.Kind != domain.ActionCreatePlaylist || last.StringValue != "旅行" || len(last.Tracks) != 2 {
		t.Fatal(last)
	}
	click("睡眠定时器")
	click("最后 30 秒渐弱")
	click("自定义分钟数")
	tt.Type("27")
	click("开始定时")
	if last.Kind != domain.ActionSetSleepTimer || last.Index != 27 || !last.BoolValue {
		t.Fatal(last)
	}
	st.Playback.SleepMode = domain.SleepMinutes
	tt.Frame()
	click("取消定时")
	if last.Kind != domain.ActionSetSleepTimer || last.StringValue != "" {
		t.Fatal(last)
	}
	st.Playback.SleepMode = domain.SleepOff
	click("睡眠定时器")
	click("队列结束")
	if last.StringValue != "queue" {
		t.Fatal(last)
	}
	st.Playback = domain.PlaybackSnapshot{UndoClearID: 9}
	tt.Frame()
	settleTransitions(tt)
	click("撤销")
	if last.Kind != domain.ActionUndoClearQueue || last.Int64Value != 9 {
		t.Fatal(last)
	}
	st.Playback.UndoClearID = 0
	tt.Frame()
	if tt.HasText("撤销") {
		t.Fatal("expired undo")
	}
}

func TestListeningFeedbackAndTray(t *testing.T) {
	st, s, tt, last := listeningShell(t)
	st.Toast = "下载完成"
	st.ToastID = 1
	st.StatusNotice = "请检查配置"
	tt.Frame()
	if !tt.HasText(st.Toast) || !tt.HasText(st.StatusNotice) {
		t.Fatal(tt.Texts())
	}
	tt.Advance(4 * time.Second)
	tt.Frame()
	if tt.HasText(st.Toast) || !tt.HasText(st.StatusNotice) {
		t.Fatal(tt.Texts())
	}
	st.ToastID++
	tt.Frame()
	if !tt.HasText(st.Toast) {
		t.Fatal("repeat toast")
	}
	st.Playback.LoadError = "暂时无法连接"
	st.Playback.LoadErrorID = 12
	st.Playback.Status = domain.PlaybackStopped
	tt.Frame()
	if err := tt.Click("为当前曲目换源"); err != nil || last.Kind != domain.ActionOpenRelink || last.Track.Key != "plug:1" {
		t.Fatal(err, last, tt.Texts())
	}
	if err := tt.Click("重试"); err != nil || last.Kind != domain.ActionTogglePlayPause {
		t.Fatal(err, last)
	}
	if err := tt.Click("关闭播放错误"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("重试") || last.Kind == domain.ActionStop {
		t.Fatal("closing the error must only dismiss this notification")
	}
	st.Playback.LoadErrorID++
	tt.Frame()
	if !tt.HasText("重试") {
		t.Fatal("new failure with identical message was hidden")
	}
	st.Playback.LoadError = ""
	st.QueueOpen = true
	st.NowPlayingOpen = true
	tt.Frame()
	s.OpenUpdateSettings()
	st.Update.Checking = true
	tt.Frame()
	settleTransitions(tt)
	if st.QueueOpen || st.NowPlayingOpen || st.Section != domain.NavSettings || !tt.HasText("正在检查新版本…") {
		t.Fatal(tt.Texts())
	}
}
