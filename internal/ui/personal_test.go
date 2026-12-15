package ui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
)

func TestPersonalSoundControls(t *testing.T) {
	st, _, tt, _ := listeningShell(t)
	tt.Key(mygoui.Ctrl, mygoui.KeyComma)
	settleTransitions(tt)
	selectSettingsTab(t, tt, "音效")
	if err := tt.Click("低音增强"); err != nil || !st.Settings.Sound.Enabled || st.Settings.Sound.Preamp != -5 {
		t.Fatal(err, st.Settings.Sound, tt.Texts())
	}
	tt.Scroll(mygoui.Point{X: 550, Y: 350}, 0, 500)
	tt.Frame()
	settleTransitions(tt)
	if r, ok := tt.Find("调节左右平衡"); !ok || r.Y+r.H > 478 || r.Y < 135 {
		t.Fatalf("balance unreachable in small window: %+v", r)
	}
	tt.Scroll(mygoui.Point{X: 550, Y: 350}, 0, -500)
	tt.Resize(1120, 900)
	tt.Frame()
	settleTransitions(tt)
	if err := tt.Click("调节1 kHz"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	before := st.Settings.Sound.Bands[2]
	tt.Key(0, mygoui.KeyRight)
	tt.Frame()
	if st.Settings.Sound.Bands[2] != before+1 {
		t.Fatal("keyboard edit lost", before, st.Settings.Sound)
	}
	selectSettingsTab(t, tt, "播放")
	tt.Frame()
	tt.Frame()
	selectSettingsTab(t, tt, "音效")
	if err := tt.Click("单声道"); err != nil || !st.Settings.Sound.Mono || st.Settings.Sound.Bands[2] != before+1 {
		t.Fatal(err, st.Settings.Sound)
	}
	if err := tt.Click("关闭音效"); err != nil || st.Settings.Sound.Enabled || st.Settings.Sound.Preamp != -5 {
		t.Fatal(err, st.Settings.Sound)
	}
	if err := tt.Click("重置全部音效"); err != nil || st.Settings.Sound != (domain.SoundSettings{}) {
		t.Fatal(err, st.Settings.Sound)
	}
}

func TestPersonalLibraryOrganizer(t *testing.T) {
	st, _, tt, last := listeningShell(t)
	st.Section = domain.NavLibrary
	st.LibraryTracks = st.Playback.Queue
	tt.Frame()
	settleTransitions(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("曲库整理")
	click("疑似重复")
	if last.LibraryFilter == nil || last.LibraryFilter.Issue != domain.IssueDuplicate {
		t.Fatal(last)
	}
	st.LibraryFilter = *last.LibraryFilter
	tt.Frame()
	click("高分优先")
	if last.LibraryFilter == nil || last.LibraryFilter.Sort != domain.SortRating || last.LibraryFilter.Issue != domain.IssueDuplicate {
		t.Fatal(last)
	}
	click("整理歌单名称")
	tt.Type(" 夜晚 ")
	tt.Key(0, mygoui.KeyEnter)
	if last.Kind != domain.ActionCreatePlaylist || last.StringValue != "夜晚" || !slices.Equal(last.Tracks, st.LibraryTracks) {
		t.Fatal(last)
	}
	st.LibraryFilter.IncludeUnavailable = true
	st.LibraryTracks = slices.Clone(st.Playback.Queue)
	st.LibraryTracks[0].Available = false
	tt.refresh()
	tt.Frame()
	click("整理歌单名称")
	tt.Type("可播放")
	click("仅保存可用歌曲")
	if last.Kind != domain.ActionCreatePlaylist || last.StringValue != "可播放" || !slices.Equal(last.Tracks, st.LibraryTracks[1:]) {
		t.Fatal(last)
	}
	st.LibraryTracks[1].Available = false
	tt.refresh()
	tt.Frame()
	if tt.HasText("仅保存可用歌曲") || tt.HasText("全部播放") {
		t.Fatal("all entries missing", tt.Texts())
	}
	st.LibraryTracks = st.Playback.Queue
	tt.Frame()
	click("整理中")
	tt.Frame()
	tt.Frame()
	click("整理中")
	click("仅缺源")
	st.LibraryFilter = *last.LibraryFilter
	tt.Frame()
	if _, ok := tt.Find("整理歌单名称"); ok {
		t.Fatal("missing-only save control visible")
	}
	click("重置排序和筛选")
	if last.LibraryFilter == nil || last.LibraryFilter.Active() {
		t.Fatal(last)
	}
}

func TestPersonalHomeControls(t *testing.T) {
	st, _, tt, last := listeningShell(t)
	st.LibraryTracks = st.Playback.Queue
	st.CatalogRevision = 1
	tt.Frame()
	settleTransitions(tt)
	if err := tt.Click("今日精选 · 2 首"); err != nil || last.Kind != domain.ActionPlayTrackList || last.SecondaryText != "daily" || len(last.Tracks) != 2 {
		t.Fatal(err, last, tt.Texts())
	}
	for _, label := range []string{"定制首页", "今日精选", "专辑封面墙", "定制首页"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	tt.Frame()
	if !st.Settings.Home.HideDaily || tt.HasText("今日精选 · 2 首") || tt.HasText("专辑封面墙") || tt.HasText("查看全部") {
		t.Fatal(st.Settings.Home, tt.Texts())
	}
	if err := tt.Click("定制首页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("恢复首页默认布局"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("今日精选 · 2 首") || st.Settings.Home.HideAlbums {
		t.Fatal(tt.Texts())
	}
}

func TestDailyMixAndCatalogInvalidation(t *testing.T) {
	var shell Shell
	snap := domain.Snapshot{CatalogRevision: 1, TrackMeta: map[domain.TrackKey]domain.TrackUserSummary{}}
	for i := range 100 {
		k := domain.TrackKey(fmt.Sprintf("local:%d", i))
		snap.LibraryAllTracks = append(snap.LibraryAllTracks, domain.Track{Key: k, Available: i%7 != 0})
		if i%2 == 0 {
			snap.TrackMeta[k] = domain.TrackUserSummary{Rating: 4}
		}
	}
	tracks := snap.LibraryAllTracks
	v := shell.catalog(snap)
	day := time.Date(2026, 12, 13, 23, 58, 0, 0, time.Local)
	a := v.dailyMix(day, tracks, snap.TrackMeta)
	var other catalogView
	if len(a) != 30 || !slices.Equal(a, other.dailyMix(day, tracks, snap.TrackMeta)) || slices.Equal(a, v.dailyMix(day.Add(3*time.Minute), tracks, snap.TrackMeta)) {
		t.Fatal("wrong daily rotation")
	}
	seen := map[domain.TrackKey]bool{}
	preferred := 0
	for _, tr := range a {
		if !tr.Available || seen[tr.Key] {
			t.Fatal(tr)
		}
		seen[tr.Key] = true
		if snap.TrackMeta[tr.Key].Rating >= 4 {
			preferred++
		}
	}
	if preferred != 15 {
		t.Fatal(preferred)
	}
	v.index(tracks, snap.TrackMeta)
	snap.CatalogRevision++
	snap.TrackMeta[tracks[1].Key] = domain.TrackUserSummary{Liked: true}
	v = shell.catalog(snap)
	v.index(tracks, snap.TrackMeta)
	if len(v.liked) != 1 || v.daily != nil {
		t.Fatal("stale projection")
	}
}
