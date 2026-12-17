package ui

import (
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// All results refer to one immutable catalog. A zero revision denotes an
// unversioned snapshot (e.g. a preview) and is never reused across frames.
type catalogView struct {
	revision      uint64
	byKey         map[domain.TrackKey]int
	albums        []albumGroup
	artists       []artistGroup
	detailRows    []int
	detailTracks  []domain.Track
	liked         []domain.Track
	likedDuration int64
	day           uint64
	daily         []domain.Track
}

func (s *Shell) catalog(snap domain.Snapshot) *catalogView {
	v := &s.catalogCache
	if v.revision == 0 || v.revision != snap.CatalogRevision {
		*v = catalogView{revision: snap.CatalogRevision}
	}
	return v
}

func (v *catalogView) albumGroups(tracks []domain.Track) []albumGroup {
	if v.albums == nil {
		v.albums = groupLibraryAlbums(tracks)
	}
	return v.albums
}
func (v *catalogView) artistGroups(tracks []domain.Track) []artistGroup {
	if v.artists == nil {
		v.artists = groupLibraryArtists(tracks)
	}
	return v.artists
}

// Group rows are strictly increasing. Most albums and artists are contiguous
// in the store's default order. Only gather scattered rows for the open detail.
func (v *catalogView) groupTracks(tracks []domain.Track, rows []int) []domain.Track {
	if len(rows) == 0 {
		return nil
	}
	start, end := rows[0], rows[len(rows)-1]+1
	if end-start == len(rows) {
		v.detailRows, v.detailTracks = nil, nil
		return tracks[start:end:end]
	}
	if len(v.detailRows) == len(rows) && &v.detailRows[0] == &rows[0] {
		return v.detailTracks
	}
	list := make([]domain.Track, len(rows))
	for i, row := range rows {
		list[i] = tracks[row]
	}
	v.detailRows, v.detailTracks = rows, list
	return list
}

func (v *catalogView) index(tracks []domain.Track, meta map[domain.TrackKey]domain.TrackUserSummary) {
	if v.byKey != nil {
		return
	}
	v.byKey = make(map[domain.TrackKey]int, len(tracks))
	for i, tr := range tracks {
		if !tr.Available {
			continue
		}
		v.byKey[tr.Key] = i
		if meta[tr.Key].Liked {
			v.liked = append(v.liked, tr)
			v.likedDuration += tr.DurationMS
		}
	}
}

// Draw a bounded sample from each pool without shuffling or copying the library.
// Prefer up to half favorites/4+ stars; borrow spare slots from either pool.
func (v *catalogView) dailyMix(now time.Time, tracks []domain.Track, meta map[domain.TrackKey]domain.TrackUserSummary) []domain.Track {
	day := uint64(now.Year()*1000 + now.YearDay())
	if v.day == day {
		return v.daily
	}
	rng := rand.New(rand.NewPCG(day, 17))
	const size = 30
	var pools [2][size]int
	var counts [2]int
	for i, tr := range tracks {
		if !tr.Available {
			continue
		}
		pool := 0
		if m := meta[tr.Key]; m.Liked || m.Rating >= 4 {
			pool = 1
		}
		j := counts[pool]
		counts[pool]++
		if j >= size {
			j = rng.IntN(j + 1)
		}
		if j < size {
			pools[pool][j] = i
		}
	}
	out := make([]domain.Track, 0, min(size, counts[0]+counts[1]))
	for pool, n := range counts {
		ids := pools[pool][:min(n, size)]
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		take := min(len(ids), max(size/2, size-counts[1-pool]))
		for _, i := range ids[:take] {
			out = append(out, tracks[i])
		}
	}
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	v.day, v.daily = day, out
	return out
}

func (s *Shell) renderHomeOptions(tok theme.Tokens, pal uiPalette, mp motionProfile, prefs domain.HomePreferences) {
	m := tok.Metrics

	mygoui.Row().Key("home-options").Style(style.Width(style.Fill), style.Gap(m.SpaceXS), style.Wrap(true)).Children(func() {
		for _, item := range []struct {
			title  string
			hidden *bool
		}{
			{"今日精选", &prefs.HideDaily}, {"最近播放", &prefs.HideRecent}, {"红心收藏", &prefs.HideLiked}, {"专辑封面墙", &prefs.HideAlbums}, {"听歌小记", &prefs.HideDigest}, {"插件发现", &prefs.HideDiscover},
		} {
			s.renderChoiceChip(tok, pal, mp, "", "home-toggle-"+item.title, item.title, !*item.hidden, func() {
				*item.hidden = !*item.hidden
				s.dispatch(domain.Action{Kind: domain.ActionSetHomePreferences, Home: prefs})
			})
		}
		s.renderGhostButton(tok, pal, mp, "home-reset", "恢复默认", "恢复首页默认布局", func() { s.dispatch(domain.Action{Kind: domain.ActionSetHomePreferences}) })
	})
}

func (s *Shell) renderHomeShortcuts(tok theme.Tokens, pal uiPalette, mp motionProfile, snap domain.Snapshot, tracks []domain.Track, v *catalogView, now time.Time) {
	prefs := snap.Settings.Home
	var daily, recent, liked []domain.Track
	if !prefs.HideDaily {
		daily = v.dailyMix(now, tracks, snap.TrackMeta)
	}
	if !prefs.HideLiked {
		liked = v.liked
	}
	if !prefs.HideRecent {
		seen := make(map[domain.TrackKey]bool, len(snap.Stats.Recent))
		for _, ev := range snap.Stats.Recent {
			key := ev.Event.TrackKey
			if i, ok := v.byKey[key]; ok && !seen[key] {
				recent = append(recent, tracks[i])
				seen[key] = true
			}
		}
	}
	if len(daily)+len(recent)+len(liked) == 0 {
		return
	}

	mygoui.Row().Key("home-personal").Style(style.Width(style.Fill), style.Gap(tok.Metrics.SpaceSM), style.Wrap(true)).Children(func() {
		for _, set := range []struct {
			key, label string
			list       []domain.Track
		}{{"daily", "今日精选", daily}, {"recent", "最近播放", recent}, {"liked", "红心收藏", liked}} {
			if len(set.list) == 0 {
				continue
			}
			s.renderChoiceChip(tok, pal, mp, "", "home-play-"+set.key, fmt.Sprintf("%s · %d 首", set.label, len(set.list)), false, func() {
				s.dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: set.list, SecondaryText: set.key})
			})
		}
	})
}
