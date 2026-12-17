package main

import (
	"context"
	"fmt"
	"log"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/app"
	"musicforev/internal/domain"
	"musicforev/internal/stats"
	"musicforev/internal/store"
)

// libraryHost executes Phase 3 SQLite workflows (hybrid collection, multi-tag filters,
// cross-source playlists, smart playlist compilation, transactional relink, incremental listening
// statistics, and sanitized JSON backup import/export) off the UI main thread.
type libraryHost struct {
	win            *mainWindow
	st             *store.Store
	ctrl           *app.Controller
	audHost        *audioHost
	tracker        *stats.Tracker
	onCatalogReady func()

	artGates     map[domain.TrackKey]*genGate
	batchGate    genGate
	refreshGate  genGate
	libraryGate  genGate
	tagsGate     genGate
	playlistGate genGate
	smartGate    genGate
	relinkGate   genGate
	statsGate    genGate

	mu       sync.Mutex
	closed   bool
	stopJobs context.CancelFunc
	jobs     sync.WaitGroup
}

func newLibraryHost(win *mainWindow, st *store.Store, ctrl *app.Controller, audHost *audioHost) *libraryHost {
	return &libraryHost{
		win:     win,
		st:      st,
		ctrl:    ctrl,
		audHost: audHost,
		tracker: stats.NewTracker(nil),
	}
}

func (h *libraryHost) isClosed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closed
}

// Start seeds default built-in smart playlists once and loads initial collection and statistics snapshots.
func (h *libraryHost) Start() {
	jobs, cancelJobs := context.WithCancel(context.Background())
	h.stopJobs = cancelJobs
	h.jobs.Go(func() { h.dailyBackups(jobs) })
	h.jobs.Go(func() { h.checkpointPlayback(jobs) })
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := h.st.EnsureDefaultSmartPlaylists(ctx); err != nil {
			log.Printf("seed default smart playlists: %v", err)
		}
		cancel()
		h.RefreshAll()
	}()
}

func (h *libraryHost) dailyBackups(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		attempt, stop := context.WithTimeout(ctx, 45*time.Second)
		err := h.st.DailyBackup(attempt)
		stop()
		if err != nil && ctx.Err() == nil {
			h.postNotice("自动备份未完成：" + err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *libraryHost) checkpointPlayback(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	var previous domain.PlaybackSession
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		session := h.audHost.engine.Session()
		if reflect.DeepEqual(previous, session) {
			continue
		}
		attempt, stop := context.WithTimeout(ctx, 3*time.Second)
		err := h.st.SaveCheckpoint(attempt, session)
		stop()
		if err == nil {
			previous = session
		} else if ctx.Err() == nil {
			log.Printf("playback checkpoint: %v", err)
		}
	}
}

// Stop periodic writes before the final session is committed.
func (h *libraryHost) stopPeriodicJobs() {
	if h.stopJobs != nil {
		h.stopJobs()
		h.jobs.Wait()
		h.stopJobs = nil
	}
}

// SetPlaybackContext records which workspace initiated the current playback queue for listening stats.
func (h *libraryHost) SetPlaybackContext(ctxType string) {
	if h == nil || h.isClosed() {
		return
	}
	h.tracker.SetContext(strings.TrimSpace(ctxType))
}

// OnPlaybackSnapshot feeds live playback ticks into the incremental stats tracker (safe off the UI thread).
func (h *libraryHost) OnPlaybackSnapshot(pb domain.PlaybackSnapshot) {
	if h == nil || h.isClosed() {
		return
	}
	if ev := h.tracker.OnSnapshot(pb, time.Now()); ev != nil {
		h.recordPlayEventAsync(*ev)
	}
}

func (h *libraryHost) recordPlayEventAsync(ev domain.PlayEvent) {
	go func() {
		if h.isClosed() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := h.st.RecordPlayEvent(ctx, ev)
		cancel()
		if err != nil {
			log.Printf("record play event: %v", err)
			return
		}
		h.refreshMetaAndStats()
	}()
}

// FlushStats synchronously commits any active in-flight listening session before the database closes.
func (h *libraryHost) FlushStats() {
	if h == nil {
		return
	}
	ev := h.tracker.Flush(time.Now())
	if ev == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.st.RecordPlayEvent(ctx, *ev); err != nil {
		log.Printf("flush play event on quit: %v", err)
	}
}

// Close cancels all outstanding background library queries.
func (h *libraryHost) Close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	h.stopPeriodicJobs()
	for _, gate := range h.artGates {
		gate.cancelCurrent()
	}
	clear(h.artGates)
	h.batchGate.cancelCurrent()
	h.refreshGate.cancelCurrent()
	h.libraryGate.cancelCurrent()
	h.tagsGate.cancelCurrent()
	h.playlistGate.cancelCurrent()
	h.smartGate.cancelCurrent()
	h.relinkGate.cancelCurrent()
	h.statsGate.cancelCurrent()
}

// RefreshAll reloads filtered library rows, user summaries, tags, playlists, smart playlists, and listening stats.
func (h *libraryHost) RefreshAll() {
	if h == nil || h.isClosed() {
		return
	}
	gen, ctx, cancel := h.refreshGate.next(context.Background(), 8*time.Second)
	// Don't cancel a pending filter until the full refresh actually succeeds.
	filterGen := h.libraryGate.generation()
	snap := h.ctrl.ViewSnapshot()
	go func() {
		defer cancel()
		// A superseding refresh owns the placeholder, including its error path.
		committed := false
		defer func() {
			if snap.LibraryLoading && !committed && h.refreshGate.isCurrent(gen) {
				h.win.Update(func() {
					if !h.isClosed() && h.refreshGate.isCurrent(gen) {
						h.ctrl.FailLibraryLoad()
					}
				})
			}
		}()
		libTracks, err := h.st.FilterLibraryTracks(ctx, snap.LibraryFilter)
		if err != nil {
			log.Printf("refresh library tracks: %v", err)
			return
		}
		allLibTracks := libTracks
		if snap.LibraryFilter.Active() {
			allLibTracks, err = h.st.FilterLibraryTracks(ctx, domain.LibraryFilter{})
			if err != nil {
				log.Printf("refresh unfiltered library tracks: %v", err)
				return
			}
		}
		// Only retain artwork for queued tracks; avoid a full catalog map on the window thread.
		var queueRefs map[domain.TrackKey]string
		if len(snap.Playback.Queue) > 0 {
			queued := make(map[domain.TrackKey]bool, len(snap.Playback.Queue))
			for _, tr := range snap.Playback.Queue {
				queued[tr.Key] = true
			}
			queueRefs = make(map[domain.TrackKey]string, len(queued))
			for _, tr := range allLibTracks {
				if queued[tr.Key] {
					queueRefs[tr.Key] = tr.CoverRef
				}
			}
		}
		meta, err := h.st.LoadTrackUserSummaries(ctx)
		if err != nil {
			log.Printf("refresh track meta: %v", err)
			return
		}
		allTags, err := h.st.ListTags(ctx)
		if err != nil {
			log.Printf("refresh tags: %v", err)
			return
		}
		tagFilter := pruneDeletedTagIDs(snap.Tags.Filter, allTags)
		tagTracks := allLibTracks
		if tagFilter.Active() {
			tagTracks, err = h.st.FilterLibraryTracks(ctx, tagFilter)
			if err != nil {
				log.Printf("refresh tag tracks: %v", err)
				return
			}
		}
		playlists, err := h.st.ListPlaylists(ctx)
		if err != nil {
			log.Printf("refresh playlists: %v", err)
			return
		}
		selPL := resolvePlaylistID(playlists, snap.Playlists.SelectedID)
		var plEntries []domain.PlaylistEntry
		if selPL > 0 {
			plEntries, err = h.st.ListPlaylistItems(ctx, selPL)
			if err != nil {
				log.Printf("refresh playlist entries: %v", err)
			}
		}
		smartList, err := h.st.ListSmartPlaylists(ctx)
		if err != nil {
			log.Printf("refresh smart playlists: %v", err)
			return
		}
		selSmart := resolveSmartID(smartList, snap.SmartPlaylists.SelectedID)
		smartState := domain.SmartPlaylistsState{
			Items:      smartList,
			SelectedID: selSmart,
		}
		if selSmart > 0 {
			for _, sp := range smartList {
				if sp.ID == selSmart {
					tracks, count, evalErr := h.st.EvaluateSmartPlaylist(ctx, sp, time.Now())
					if evalErr != nil {
						smartState.PreviewError = evalErr.Error()
					} else {
						smartState.Tracks = tracks
						smartState.PreviewCount = count
					}
					break
				}
			}
		}
		report, err := h.st.QueryStatsReport(ctx, snap.Stats.Window, time.Now())
		if err != nil {
			log.Printf("refresh stats report: %v", err)
		}

		committed = true
		h.win.Update(func() {
			if h.isClosed() || !h.refreshGate.isCurrent(gen) {
				return
			}
			// Filter dispatch and this commit are serialized on the window thread.
			currentFilter := h.libraryGate.isCurrent(filterGen)
			if currentFilter {
				h.libraryGate.cancelCurrent()
			}
			h.ctrl.SetLibraryCatalog(allLibTracks, libTracks, currentFilter, domain.TagsState{
				All: allTags, Filter: tagFilter, Tracks: tagTracks,
			})
			h.ctrl.SetTrackMeta(meta)
			h.ctrl.SetPlaylists(playlists, selPL, plEntries)
			h.ctrl.SetSmartPlaylists(smartState)
			h.ctrl.SetStats(report)
			if h.audHost != nil {
				if h.audHost.engine != nil {
					h.audHost.engine.RefreshQueueCovers(queueRefs)
				}
				h.requestStartupCovers(h.ctrl.ViewSnapshot())
			}
			if h.onCatalogReady != nil {
				h.onCatalogReady()
			}
		})
	}()
}

func (h *libraryHost) requestStartupCovers(snap domain.Snapshot) {
	if snap.Section != domain.NavLibrary {
		tracks := snap.LibraryAllTracks
		h.audHost.RequestMissingLocalCovers(tracks[:min(len(tracks), startupMissingCoverLimit)], maxMissingCoverResolve)
	}
}

func (h *libraryHost) refreshMetaAndStats() {
	snap := h.ctrl.ViewSnapshot()
	gen, ctx, cancel := h.statsGate.next(context.Background(), 5*time.Second)
	go func() {
		defer cancel()
		meta, metaErr := h.st.LoadTrackUserSummaries(ctx)
		report, statErr := h.st.QueryStatsReport(ctx, snap.Stats.Window, time.Now())
		h.win.Update(func() {
			if h.isClosed() || !h.statsGate.isCurrent(gen) {
				return
			}
			if metaErr == nil {
				h.ctrl.SetTrackMeta(meta)
			}
			if statErr == nil {
				h.ctrl.SetStats(report)
			}
		})
	}()
}

func (h *libraryHost) reloadFilteredLibrary(filter domain.LibraryFilter) {
	gen, ctx, cancel := h.libraryGate.next(context.Background(), 5*time.Second)
	go func() {
		defer cancel()
		tracks, err := h.st.FilterLibraryTracks(ctx, filter)
		h.win.Update(func() {
			if h.isClosed() || !h.libraryGate.isCurrent(gen) {
				return
			}
			if err != nil {
				h.ctrl.SetLibraryTracks(nil)
				h.ctrl.SetNotice("筛选曲库失败：" + err.Error())
				return
			}
			h.ctrl.SetLibraryTracks(tracks)

		})
	}()
}

func (h *libraryHost) reloadTagTracks(filter domain.LibraryFilter) {
	gen, ctx, cancel := h.tagsGate.next(context.Background(), 5*time.Second)
	go func() {
		defer cancel()
		allTags, err := h.st.ListTags(ctx)
		if err != nil {
			h.postNotice("读取标签失败：" + err.Error())
			return
		}
		clean := pruneDeletedTagIDs(filter, allTags)
		tracks, err := h.st.FilterLibraryTracks(ctx, clean)
		if err != nil {
			h.postNotice("按标签筛选失败：" + err.Error())
			return
		}
		h.win.Update(func() {
			if h.isClosed() || !h.tagsGate.isCurrent(gen) {
				return
			}
			h.ctrl.SetTagsState(allTags, clean, tracks)
		})
	}()
}

func (h *libraryHost) reloadPlaylistItems(playlistID int64) {
	gen, ctx, cancel := h.playlistGate.next(context.Background(), 5*time.Second)
	go func() {
		defer cancel()
		playlists, err := h.st.ListPlaylists(ctx)
		if err != nil {
			h.postNotice("读取歌单失败：" + err.Error())
			return
		}
		sel := resolvePlaylistID(playlists, playlistID)
		var entries []domain.PlaylistEntry
		if sel > 0 {
			entries, err = h.st.ListPlaylistItems(ctx, sel)
			if err != nil {
				h.postNotice("读取歌单曲目失败：" + err.Error())
				return
			}
		}
		h.win.Update(func() {
			if h.isClosed() || !h.playlistGate.isCurrent(gen) {
				return
			}
			h.ctrl.SetPlaylists(playlists, sel, entries)
		})
	}()
}

func (h *libraryHost) evaluateSmartDraft(sp domain.SmartPlaylist) {
	gen, ctx, cancel := h.smartGate.next(context.Background(), 5*time.Second)
	go func() {
		defer cancel()
		tracks, count, err := h.st.EvaluateSmartPlaylist(ctx, sp, time.Now())
		h.win.Update(func() {
			if h.isClosed() || !h.smartGate.isCurrent(gen) {
				return
			}
			if err != nil {
				h.ctrl.SetSmartPreview(0, err.Error(), nil)
				return
			}
			h.ctrl.SetSmartPreview(count, "", tracks)
		})
	}()
}

func (h *libraryHost) searchRelinkCandidates(oldTrack domain.Track, query string) {
	gen, ctx, cancel := h.relinkGate.next(context.Background(), 5*time.Second)
	go func() {
		defer cancel()
		candidates, err := h.st.SearchAvailableTracks(ctx, query, oldTrack.Key, 40)
		if err != nil {
			h.postNotice("搜索替换音源失败：" + err.Error())
			return
		}
		h.win.Update(func() {
			if h.isClosed() || !h.relinkGate.isCurrent(gen) {
				return
			}
			cur := h.ctrl.ViewSnapshot().Relink
			if cur == nil || cur.OldTrack.Key != oldTrack.Key {
				return
			}
			next := cur.Clone()
			next.Candidates = candidates
			h.ctrl.SetRelink(next)
		})
	}()
}

// HandleAction dispatches asynchronous Phase 3 domain actions from Controller.Hooks.OnLibraryAction.
func (h *libraryHost) HandleAction(action domain.Action) {
	if h == nil || h.isClosed() {
		return
	}
	switch action.Kind {
	case domain.ActionReplaceCover, domain.ActionLockCover, domain.ActionUnlockCover:
		if action.Track != nil {
			h.editArtwork(*action.Track, action.Kind)
		}
	case domain.ActionCoverBatch:
		h.coverBatch(action.BoolValue)
	case domain.ActionSetLibraryFilter:
		if action.LibraryFilter != nil {
			h.reloadFilteredLibrary(*action.LibraryFilter)
		}
	case domain.ActionCollectTrack:
		if action.Track == nil {
			return
		}
		tr := *action.Track
		h.runMutation(func(ctx context.Context) (string, error) {
			if err := h.st.CollectTrack(ctx, tr); err != nil {
				return "", err
			}
			return fmt.Sprintf("已收藏“%s”至曲库", tr.Title), nil
		})
	case domain.ActionRemoveFromLibrary:
		key := action.TrackKey
		h.runMutation(func(ctx context.Context) (string, error) {
			if err := h.st.RemoveFromLibrary(ctx, key); err != nil {
				return "", err
			}
			return "已移出个人曲库（播放记录已保留）", nil
		})
	case domain.ActionSetTrackLiked:
		if action.Track == nil {
			return
		}
		tr := *action.Track
		liked := action.BoolValue
		h.runMutation(func(ctx context.Context) (string, error) {
			return "", h.st.SetTrackLiked(ctx, tr, liked)
		})
	case domain.ActionSetTrackRating:
		if action.Track == nil {
			return
		}
		tr := *action.Track
		rating := action.Index
		h.runMutation(func(ctx context.Context) (string, error) {
			return "", h.st.SetTrackRating(ctx, tr, rating)
		})
	case domain.ActionSetTrackNote:
		if action.Track == nil {
			return
		}
		tr := *action.Track
		note := action.StringValue
		h.runMutation(func(ctx context.Context) (string, error) {
			if err := h.st.SetTrackNote(ctx, tr, note); err != nil {
				return "", err
			}
			return "已保存曲目备注", nil
		})
	case domain.ActionCreateTag:
		name := action.StringValue
		h.runMutation(func(ctx context.Context) (string, error) {
			tg, err := h.st.CreateTag(ctx, name, "")
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("已准备标签 #%s", tg.Name), nil
		})
	case domain.ActionDeleteTag:
		id := action.Int64Value
		h.runMutation(func(ctx context.Context) (string, error) {
			if err := h.st.DeleteTag(ctx, id); err != nil {
				return "", err
			}
			return "已删除标签", nil
		})
	case domain.ActionToggleTrackTag:
		if action.Track == nil {
			return
		}
		tr := *action.Track
		tagID := action.Int64Value
		h.runMutation(func(ctx context.Context) (string, error) {
			_, err := h.st.ToggleTrackTag(ctx, tr, tagID)
			return "", err
		})
	case domain.ActionBatchApplyTag:
		tracks := slices.Clone(action.Tracks)
		tagID := action.Int64Value
		add := action.BoolValue
		if len(tracks) == 0 {
			return
		}
		h.runMutation(func(ctx context.Context) (string, error) {
			if err := h.st.BatchApplyTag(ctx, tracks, tagID, add); err != nil {
				return "", err
			}
			if add {
				return fmt.Sprintf("已为 %d 首曲目批量添加标签", len(tracks)), nil
			}
			return fmt.Sprintf("已从 %d 首曲目批量移除标签", len(tracks)), nil
		})
	case domain.ActionCycleTagFilter:
		if action.LibraryFilter != nil {
			h.reloadTagTracks(*action.LibraryFilter)
		}
	case domain.ActionClearTagFilter:
		h.reloadTagTracks(domain.LibraryFilter{})
	case domain.ActionCreatePlaylist:
		name := action.StringValue
		tracks := slices.Clone(action.Tracks)
		if action.Track != nil {
			tracks = append(tracks, *action.Track)
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			pl, err := h.st.CreatePlaylist(ctx, name, "")
			if err != nil {
				h.postNotice("创建歌单失败：" + err.Error())
				return
			}
			msg := fmt.Sprintf("已创建歌单“%s”", pl.Name)
			partial := false
			if len(tracks) > 0 {
				if n, err := h.st.AddTracksToPlaylist(ctx, pl.ID, tracks); err != nil {
					partial = true
					msg = fmt.Sprintf("已创建歌单“%s”，但加入曲目失败：%v", pl.Name, err)
				} else {
					msg = fmt.Sprintf("已创建歌单“%s”并加入 %d 首曲目", pl.Name, n)
				}
			}
			h.win.Update(func() {
				if h.isClosed() {
					return
				}
				h.ctrl.SetPlaylists(h.ctrl.ViewSnapshot().Playlists.Items, pl.ID, nil)
				if partial {
					h.ctrl.SetNotice(msg)
				} else {
					h.ctrl.SetToast(msg)
				}
			})
			h.reloadPlaylistItems(pl.ID)
		}()
	case domain.ActionRenamePlaylist:
		id := action.Int64Value
		name := action.StringValue
		h.runMutation(func(ctx context.Context) (string, error) {
			if err := h.st.RenamePlaylist(ctx, id, name); err != nil {
				return "", err
			}
			return "已重命名歌单", nil
		})
	case domain.ActionDeletePlaylist:
		id := action.Int64Value
		h.runMutation(func(ctx context.Context) (string, error) {
			if err := h.st.DeletePlaylist(ctx, id); err != nil {
				return "", err
			}
			return "已删除歌单（个人收藏与听歌记录保留）", nil
		})
	case domain.ActionSelectPlaylist:
		h.reloadPlaylistItems(action.Int64Value)
	case domain.ActionAddTrackToPlaylist:
		playlistID := action.Int64Value
		var tracks []domain.Track
		if action.Track != nil {
			tracks = []domain.Track{*action.Track}
		} else if len(action.Tracks) > 0 {
			tracks = slices.Clone(action.Tracks)
		}
		if playlistID <= 0 || len(tracks) == 0 {
			return
		}
		h.runMutation(func(ctx context.Context) (string, error) {
			added, err := h.st.AddTracksToPlaylist(ctx, playlistID, tracks)
			if err != nil {
				return "", err
			}
			switch {
			case added == 0:
				return "曲目已在歌单中", nil
			case added < len(tracks):
				return fmt.Sprintf("已加入歌单（新增 %d 首，%d 首已在歌单中）", added, len(tracks)-added), nil
			default:
				return fmt.Sprintf("已加入歌单（%d 首）", added), nil
			}
		})
	case domain.ActionRemovePlaylistItem:
		playlistID := action.Int64Value
		itemID := action.SecondaryID
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := h.st.RemovePlaylistItem(ctx, playlistID, itemID)
			cancel()
			if err != nil {
				h.postNotice("移除歌单曲目失败：" + err.Error())
				return
			}
			h.reloadPlaylistItems(playlistID)
		}()
	case domain.ActionMovePlaylistItem:
		playlistID := action.Int64Value
		itemID := action.SecondaryID
		delta := action.Index
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := h.st.MovePlaylistItem(ctx, playlistID, itemID, delta)
			cancel()
			if err != nil {
				h.postNotice("调整歌单排序失败：" + err.Error())
				return
			}
			h.reloadPlaylistItems(playlistID)
		}()
	case domain.ActionSelectSmartPlaylist:
		id := action.Int64Value
		snap := h.ctrl.ViewSnapshot()
		for _, sp := range snap.SmartPlaylists.Items {
			if sp.ID == id {
				h.evaluateSmartDraft(sp)
				return
			}
		}
		h.ctrl.SetSmartPreview(0, "", nil)
	case domain.ActionPreviewSmartPlaylist:
		if action.SmartPlaylist != nil {
			h.evaluateSmartDraft(*action.SmartPlaylist)
		}
	case domain.ActionSaveSmartPlaylist:
		if action.SmartPlaylist == nil {
			return
		}
		sp := *action.SmartPlaylist
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			id, err := h.st.SaveSmartPlaylist(ctx, sp)
			cancel()
			if err != nil {
				h.win.Update(func() {
					if !h.isClosed() {
						h.ctrl.SetSmartPreview(0, err.Error(), nil)
						h.ctrl.SetNotice("保存智能歌单失败：" + err.Error())
					}
				})
				return
			}
			h.win.Update(func() {
				if h.isClosed() {
					return
				}
				cur := h.ctrl.ViewSnapshot().SmartPlaylists
				cur.SelectedID = id
				h.ctrl.SetSmartPlaylists(cur)
				h.ctrl.SetToast(fmt.Sprintf("已保存智能歌单“%s”", strings.TrimSpace(sp.Name)))
			})
			h.RefreshAll()
		}()
	case domain.ActionDeleteSmartPlaylist:
		id := action.Int64Value
		h.runMutation(func(ctx context.Context) (string, error) {
			if err := h.st.DeleteSmartPlaylist(ctx, id); err != nil {
				return "", err
			}
			return "已删除智能歌单", nil
		})
	case domain.ActionOpenRelink, domain.ActionSearchRelink:
		if action.Track != nil {
			h.searchRelinkCandidates(*action.Track, action.StringValue)
		}
	case domain.ActionCloseRelink:
		h.relinkGate.cancelCurrent()
	case domain.ActionConfirmRelink:
		if action.Track == nil || action.TrackKey == "" {
			return
		}
		oldKey := action.TrackKey
		newTrack := *action.Track
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			err := h.st.RelinkTrack(ctx, oldKey, newTrack)
			cancel()
			if err != nil {
				h.postNotice("换源失败：" + err.Error())
				return
			}
			h.win.Update(func() {
				if h.isClosed() {
					return
				}
				h.ctrl.SetRelink(nil)
				if h.audHost != nil && h.audHost.engine != nil {
					h.audHost.engine.RelinkFailedTrack(oldKey, newTrack)
				}
				if h.ctrl.ViewSnapshot().InspectedKey == oldKey {
					h.ctrl.SetInspectedKey(newTrack.Key)
				}
				h.ctrl.SetNotice(fmt.Sprintf("已换源至“%s”（%s），个人数据与听歌记录已合并迁移", newTrack.Title, newTrack.SourceID))
			})
			h.RefreshAll()
		}()
	case domain.ActionSetStatsWindow, domain.ActionRefreshStats:
		h.refreshMetaAndStats()
	case domain.ActionExportBackup:
		h.exportBackup()
	case domain.ActionImportBackup, domain.ActionRestoreBackup:
		h.importBackup(action.Kind == domain.ActionRestoreBackup)
	}
}

func (h *libraryHost) runMutation(fn func(ctx context.Context) (string, error)) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		notice, err := fn(ctx)
		cancel()
		if err != nil {
			h.postNotice("操作失败：" + err.Error())
			return
		}
		if notice != "" {
			h.win.Update(func() {
				if !h.isClosed() {
					h.ctrl.SetToast(notice)
				}
			})
		}
		h.RefreshAll()
	}()
}

func (h *libraryHost) exportBackup() {
	go func() {
		defaultName := fmt.Sprintf("MusicForEV-backup-%s.json", time.Now().Format("20060102"))
		target, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      h.win.Window,
			Title:       "导出曲库备份",
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: "备份文件", Extensions: []string{"json"}}},
		})
		if err != nil {
			h.postNotice("打开保存对话框失败：" + err.Error())
			return
		}
		target = strings.TrimSpace(target)
		if target == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		summary, err := h.st.ExportBackupFile(ctx, target)
		cancel()
		if err != nil {
			h.postNotice("导出备份失败：" + err.Error())
			return
		}
		h.postNotice(fmt.Sprintf("已导出备份：%d 首曲目、%d 个标签、%d 个歌单、%d 个智能歌单、%d 条听歌记录（不含插件账号与密码）",
			summary.Tracks, summary.Tags, summary.Playlists, summary.SmartPlaylists, summary.PlayEvents))
	}()
}

func (h *libraryHost) importBackup(restore bool) {
	go func() {
		title, path := "导入 MusicForEV 备份", ""
		if restore {
			title = "选择自动备份并合并恢复"
			path = h.st.BackupDir()
		}
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: h.win.Window,
			Title:  title, DefaultPath: path,
			Filters: []mygo.FileFilter{{Name: "备份文件", Extensions: []string{"json"}}},
		})
		if err != nil {
			h.postNotice("打开文件对话框失败：" + err.Error())
			return
		}
		if len(selected) == 0 || strings.TrimSpace(selected[0]) == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		summary, impErr := h.st.ImportWithProtection(ctx, selected[0])
		cancel()
		if impErr != nil {
			h.postNotice("导入备份失败：" + impErr.Error())
			return
		}
		h.postNotice(fmt.Sprintf("已合并导入备份：%d 首曲目、%d 个标签、%d 个歌单、%d 个智能歌单、%d 条听歌记录",
			summary.Tracks, summary.Tags, summary.Playlists, summary.SmartPlaylists, summary.PlayEvents))
		h.RefreshAll()
	}()
}

func (h *libraryHost) postNotice(msg string) {
	h.win.Update(func() {
		if !h.isClosed() {
			h.ctrl.SetNotice(msg)
		}
	})
}

func resolvePlaylistID(items []domain.PlaylistSummary, preferred int64) int64 {
	for _, it := range items {
		if it.Playlist.ID == preferred {
			return preferred
		}
	}
	if len(items) > 0 {
		return items[0].Playlist.ID
	}
	return 0
}

func resolveSmartID(items []domain.SmartPlaylist, preferred int64) int64 {
	if preferred < 0 {
		return 0
	}
	for _, it := range items {
		if it.ID == preferred {
			return preferred
		}
	}
	if len(items) > 0 {
		return items[0].ID
	}
	return 0
}

func pruneDeletedTagIDs(filter domain.LibraryFilter, all []domain.TagWithCount) domain.LibraryFilter {
	valid := make(map[int64]bool, len(all))
	for _, t := range all {
		valid[t.Tag.ID] = true
	}
	keep := func(ids []int64) []int64 {
		if len(ids) == 0 {
			return nil
		}
		out := make([]int64, 0, len(ids))
		for _, id := range ids {
			if valid[id] {
				out = append(out, id)
			}
		}
		return out
	}
	out := filter.Clone()
	out.AllTagIDs = keep(out.AllTagIDs)
	out.AnyTagIDs = keep(out.AnyTagIDs)
	out.ExcludeTagIDs = keep(out.ExcludeTagIDs)
	return out
}
