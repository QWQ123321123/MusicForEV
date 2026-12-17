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

func TestCatalogGroupDetailRefresh(t *testing.T) {
	tracks := []domain.Track{
		{Key: "local:1", Title: "First", Album: "A", Artist: "X", Available: true},
		{Key: "local:2", Title: "Other", Album: "B", Artist: "Y", Available: true},
		{Key: "local:3", Title: "Last", Album: "A", Artist: "X", Available: true, CoverRef: "last.jpg"},
	}
	var played []domain.Track
	snap, shell, tt := newTestShellWithMedia(domain.Snapshot{
		Section: domain.NavAlbums, Settings: domain.DefaultSettings(), CatalogRevision: 1, LibraryAllTracks: tracks,
	}, nil, func(a domain.Action) {
		if a.Kind == domain.ActionPlayTrackList {
			played = a.Tracks
		}
	})
	defer tt.Close()
	defer checkViewBindings(t, tt.Tester)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		settleTransitions(tt)
	}
	settleTransitions(tt)
	cache := &shell.catalogCache
	for _, group := range []string{"专辑 A", "歌手 X"} {
		click("打开" + group)
		rows := cache.detailTracks
		if !slices.Equal(rows, []domain.Track{tracks[0], tracks[2]}) {
			t.Fatal(group, rows)
		}
		shell.Refresh()
		tt.Frame()
		played = nil
		click("播放" + group)
		if !slices.Equal(played, rows) || &played[0] != &rows[0] {
			t.Fatal("lost detail order or rebuilt the same group", played)
		}
		if snap.Section == domain.NavAlbums {
			click("返回专辑列表")
			if cache.detailTracks != nil || cache.detailRows != nil {
				t.Fatal("closed album retained detail rows")
			}
			snap.Section = domain.NavArtists
			settleTransitions(tt)
		}
	}
	// The same artist is now contiguous and in reverse order. Borrow exactly
	// the two matching rows without retaining or overwriting the old detail.
	old := played
	snap.LibraryAllTracks = []domain.Track{tracks[2], tracks[0], tracks[1]}
	snap.CatalogRevision++
	settleTransitions(tt)
	click("播放歌手 X")
	if !slices.Equal(played, snap.LibraryAllTracks[:2]) || cap(played) != 2 || &played[0] != &snap.LibraryAllTracks[0] || cache.detailTracks != nil || old[0] != tracks[0] {
		t.Fatal("stale or copied artist rows", played)
	}
	snap.LibraryAllTracks = nil
	snap.CatalogRevision++
	tt.Frame()
	if cache.albums != nil || cache.artists != nil || cache.detailTracks != nil {
		t.Fatal("empty library retained old groups")
	}
}

func BenchmarkCatalogGroups10K(b *testing.B) {
	tracks := make([]domain.Track, 10000)
	for i := range tracks {
		tracks[i] = domain.Track{Artist: fmt.Sprintf("Artist %03d", i/100), Album: fmt.Sprintf("Album %03d", i/10)}
	}
	b.ReportAllocs()
	for b.Loop() {
		var view catalogView
		if len(view.albumGroups(tracks)) != 1000 || len(view.artistGroups(tracks)) != 100 {
			b.Fatal("wrong group count")
		}
	}
}
