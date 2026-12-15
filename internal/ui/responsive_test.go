package ui

import (
	"testing"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func TestResponsivePlayerAndSettings(t *testing.T) {
	tr := domain.Track{Key: "local:1", Title: "记忆里那片藏在远方的星空 (Acoustic Live Version)", Artist: "长长的歌手名字 / Midnight Orchestra", Available: true}
	state, _, tt := newTestShell(domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings(), Playback: domain.PlaybackSnapshot{Current: &tr, Status: domain.PlaybackPaused, Volume: .8}})
	resize := func(w int) {
		tt.Resize(float32(w), 560)
		tt.Frame()
		settleTransitions(tt)
	}
	for _, w := range []int{860, 1160, 860} {
		resize(w)
		var right float32
		for _, label := range []string{"展开正在播放", "随机播放", "上一首", "播放", "下一首", "切换桌面悬浮歌词", "打开播放页", "切换播放队列", "静音", "音量"} {
			r, ok := tt.Find(label)
			if !ok || r.W <= 0 || r.H <= 0 || r.X < right || r.X+r.W > float32(w) || r.Y+r.H > 560 {
				t.Fatalf("width %d: %q not visible or overlapping: %+v, preceding edge %v", w, label, r, right)
			}
			right = r.X + r.W
		}
		caption, _ := tt.Find("展开正在播放")
		for _, label := range []string{tr.Title, tr.Artist} {
			r, ok := tt.Find(label)
			if !ok || r.W <= 0 || r.X+r.W > caption.X+caption.W {
				t.Fatalf("width %d: caption not contained: %+v in %+v", w, r, caption)
			}
		}
	}
	if err := tt.Click("打开播放页"); err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{860, 1160, 860} {
		resize(w)
		if !state.NowPlayingOpen || tt.HasText("Now Playing") != (w == 1160) {
			t.Fatalf("wrong playback heading at %d", w)
		}
	}
	tt.Key(0, mygoui.KeyEscape)
	settleTransitions(tt)
	tt.Key(mygoui.Ctrl, mygoui.KeyComma)
	settleTransitions(tt)
	selectSettingsTab(t, tt, "播放")
	if !tt.HasText("播放选项") || tt.HasText("外观与氛围") {
		t.Fatal("settings section not replaced")
	}
	before := state.Settings.CrossfadeEnabled
	label := "已关闭"
	if before {
		label = "已开启"
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if before == state.Settings.CrossfadeEnabled {
		t.Fatal("playback toggle did not dispatch")
	}
	selectSettingsTab(t, tt, "下载与缓存")
	if !tt.HasText("在线音质与下载") {
		t.Fatal("missing download controls")
	}
	selectSettingsTab(t, tt, "外观")
	if !tt.HasText("外观与氛围") {
		t.Fatal("appearance did not return")
	}
}

func TestResponsiveLibraryDensityAndActions(t *testing.T) {
	_, _, tt := newTestShell(domain.Snapshot{Section: domain.NavLibrary, Settings: domain.DefaultSettings(), LibraryTracks: []domain.Track{
		{Key: "local:1", Title: "第一首", Artist: "乐队", Available: true},
		{Key: "local:2", Title: "第二首", Artist: "乐队", Available: true},
	}})
	tt.Resize(860, 560)
	tt.Frame()
	rowGap := func() float32 {
		t.Helper()
		first, ok := tt.Find("第一首")
		second, ok2 := tt.Find("第二首")
		if !ok || !ok2 || second.Y <= first.Y {
			t.Fatal("missing track rows")
		}
		return second.Y - first.Y
	}
	normal := rowGap()
	if err := tt.Click("紧凑列表"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if rowGap() >= normal {
		t.Fatal("compact mode did not reduce row height")
	}
	for _, hover := range []bool{true, false, true} {
		if hover {
			r, _ := tt.Find("第一首")
			tt.MoveTo(mygoui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		} else {
			tt.MoveTo(mygoui.Point{X: 20, Y: 20})
		}
		tt.Frame()
		if _, visible := tt.Find("更多操作 第一首"); visible != hover {
			t.Fatalf("row actions visibility mismatch: hover=%v", hover)
		}
	}
	if err := tt.Click("第一首"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(mygoui.Point{X: 20, Y: 20})
	tt.Frame()
	if _, ok := tt.Find("更多操作 第一首"); !ok {
		t.Fatal("focused selection lost its actions")
	}
	if err := tt.Click("宽松列表"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if rowGap() != normal {
		t.Fatal("comfortable row height not restored")
	}
}

func TestEmptyLibrarySourceActions(t *testing.T) {
	for _, loaded := range []bool{false, true} {
		added := 0
		state, _, tt := newTestShellWithMedia(domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings(), Plugins: []domain.PluginInfo{{Loaded: loaded, Manifest: domain.PluginManifest{ID: "demo", Capabilities: []domain.PluginCapability{domain.CapSearch}}}}}, nil, func(a domain.Action) {
			if a.Kind == domain.ActionAddLocalFolder {
				added++
			}
		})
		tt.Resize(860, 560)
		tt.Frame()
		if err := tt.Click("添加本地音乐文件夹"); err != nil {
			t.Fatal(err)
		}
		if added != 1 {
			t.Fatalf("add folder dispatched %d times", added)
		}
		if err := tt.Click("探索在线音源"); err != nil {
			t.Fatal(err)
		}
		want := domain.NavPlugins
		if loaded {
			want = domain.NavDiscover
		}
		if state.Section != want {
			t.Fatalf("loaded=%v: got %s, want %s", loaded, state.Section, want)
		}
	}
}
