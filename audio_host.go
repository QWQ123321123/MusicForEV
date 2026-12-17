package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/app"
	"musicforev/internal/audiodevice"
	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/player"
	"musicforev/internal/source"
	"musicforev/internal/store"
)

const (
	maxCachedCovers          = 160
	startupMissingCoverLimit = 24
	// maxPinnedCovers bounds how much of the cache the visible page and the
	// always-visible sidebar may reserve; the rest stays available for the
	// next page and for playback artwork.
	maxPinnedCovers = 136
	// Keep the 160-entry cache at 22.5 MiB of base RGBA pixels. Only the
	// playing track gets a second, larger bitmap for Now Playing and vinyl.
	coverThumbMaxSide      = 192
	coverDecodeMaxSide     = 384
	nowPlayingDriftMS      = 1500
	nowPlayingSupportedCmd = mygo.MediaPlay | mygo.MediaPause | mygo.MediaStop | mygo.MediaNext | mygo.MediaPrevious | mygo.MediaSeek

	// prewarmNextBytes fills several cache chunks of the upcoming remote track as soon as
	// the current one starts, so skipping ahead decodes from disk instead of waiting for a
	// fresh resolve and CDN first byte.
	prewarmNextBytes = 512 * 1024
	prewarmNextDelay = 300 * time.Millisecond
	prewarmTimeout   = 10 * time.Second

	// hoverPrepare* tune the speculative warm-up armed when the pointer rests on a track
	// row. The delay separates intent from a pointer merely passing over the list.
	hoverPrepareDelay   = 250 * time.Millisecond
	hoverPrepareBytes   = 256 * 1024
	hoverPrepareTimeout = 8 * time.Second
)

// qualityOpener resolves playback streams through the registry with the current
// online quality preference and prefers a completed download when one exists.
type qualityOpener struct {
	host *audioHost
}

func (o *qualityOpener) OpenStream(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
	if o == nil || o.host == nil {
		return nil, errors.New("音频宿主尚未初始化")
	}
	return o.host.openStream(ctx, track)
}

type cachedCover struct {
	bmp      *mygoui.Bitmap
	full     *mygoui.Bitmap // playback pin only
	shown    bool
	rawBytes []byte
	ambient  domain.AmbientPalette
}

type nowPlayingState struct {
	hasTrack bool
	key      domain.TrackKey
	title    string
	artist   string
	album    string
	durMS    int64
	coverRef string
	hasArt   bool
	rate     float64
	state    mygo.PlaybackState
	posMS    int64
	posAt    time.Time
}

// hoverPrepareTask is one delayed, cancelable warm-up of a hovered track's stream.
type hoverPrepareTask struct {
	key    domain.TrackKey
	cancel context.CancelFunc
}

// audioHost owns the audio engine, Range cache manager, local scanner lifecycle,
// OS media session sync (mygo.NowPlaying), and bounded off-thread decoded track covers.
type audioHost struct {
	win      *mainWindow
	st       *store.Store
	ctrl     *app.Controller
	cacheMgr *cache.Manager
	local    *source.LocalProvider
	registry *source.Registry
	engine   *player.Engine

	pathsMu sync.RWMutex
	paths   store.Paths

	watchCancel             context.CancelFunc
	watchGen                uint64
	watched                 []string
	scanRunning, scanQueued bool
	scanMu                  sync.Mutex
	scanGen                 uint64
	scanCancel              context.CancelFunc

	deviceMu     sync.Mutex
	deviceCancel context.CancelFunc

	// prewarmMu guards the best-effort warm-up of the next queue track's first cache chunks.
	prewarmMu     sync.Mutex
	prewarmCancel context.CancelFunc
	prewarmKey    domain.TrackKey

	// hoverMu guards the speculative prepare armed by resting the pointer on a track row.
	hoverMu   sync.Mutex
	hoverPrep *hoverPrepareTask

	// downloadMu guards the resolver installed after the download host is constructed.
	downloadMu       sync.RWMutex
	downloadResolver func(domain.TrackKey) (string, bool)

	// Cover map and nowPlaying diff state are read/written exclusively on the UI main thread.
	// pinnedCovers holds the artwork of the page currently on screen and playbackPin the
	// track in the Now Playing bar; the bounded cache must never evict those for
	// ahead-of-time Discover or search artwork.
	viewportTimer        *time.Timer
	viewportGen          uint64
	viewportQueue        []domain.Track
	viewportMissing      []domain.Track
	decodeSem            chan struct{}
	coverJobs            context.Context
	stopCoverJobs        context.CancelFunc
	covers               map[string]*cachedCover
	coverOrder           []string
	coverCacheHidden     bool
	pinnedCovers         map[string]bool
	playbackPin          string
	mediaArtGen          uint64
	mediaArtCancel       context.CancelFunc
	coverInFlight        map[string]bool
	coverResolveInFlight map[domain.TrackKey]bool
	coverResolveMisses   map[domain.TrackKey]time.Time
	coverResolveCtx      context.Context
	coverResolveCancel   context.CancelFunc
	coverResolveGen      uint64
	coverResolveSem      chan struct{}
	coverProviders       func() []source.SearchProvider
	remoteCoverSem       chan struct{}
	remoteCoverFetcher   func(ctx context.Context, pluginID, rawURL string) ([]byte, error)
	lastNP               nowPlayingState
	lastTrackKey         domain.TrackKey
	lyricOffsetGen       uint64
	onTrackChanged       func(*domain.Track)
	onPlaybackSnapshot   func(domain.PlaybackSnapshot)
	onPlaybackContext    func(string)
	onLibraryScanned     func()
	onWindowPlayback     func(domain.PlaybackSnapshot)
	onPlaybackCoverReady func()
	offNowPlaying        func()
	closed               bool
}

func newAudioHost(win *mainWindow, st *store.Store, ctrl *app.Controller, paths store.Paths, settings domain.AppSettings, cacheMgr *cache.Manager) *audioHost {
	local := source.NewLocalProvider(player.AACSupported())
	reg := source.NewRegistry()
	reg.Register(local)

	coverJobs, stopJobs := context.WithCancel(context.Background())
	h := &audioHost{coverJobs: coverJobs, stopCoverJobs: stopJobs, decodeSem: make(chan struct{}, 2),
		win:                  win,
		st:                   st,
		ctrl:                 ctrl,
		cacheMgr:             cacheMgr,
		local:                local,
		registry:             reg,
		paths:                paths,
		covers:               map[string]*cachedCover{},
		pinnedCovers:         map[string]bool{},
		coverInFlight:        map[string]bool{},
		coverResolveInFlight: map[domain.TrackKey]bool{},
		coverResolveMisses:   map[domain.TrackKey]time.Time{},
		coverResolveSem:      make(chan struct{}, 2),
		remoteCoverSem:       make(chan struct{}, 6),
	}

	h.engine = player.New(player.Options{
		Opener:         &qualityOpener{host: h},
		PrefsLookup:    st.GetTrackAudioPrefs,
		InitialSpeed:   settings.PlaybackSpeed,
		Sound:          settings.Sound,
		PreservesPitch: settings.PreservesPitch,
		CrossfadeOn:    settings.CrossfadeEnabled,
		CrossfadeSec:   settings.CrossfadeSec,
		PluginGains:    settings.PluginGainDB,
		OnChange: func(pb domain.PlaybackSnapshot) {
			h.maybePrewarmNextStream(pb)
			if h.onPlaybackSnapshot != nil {
				h.onPlaybackSnapshot(pb)
			}
			h.win.Window.Update(func() {
				if h.closed {
					return
				}
				h.ctrl.SetPlaybackView(pb)
				h.win.shell.PlaybackChanged(pb)
				if pb.Current != nil {
					if pb.Current.CoverRef != "" {
						h.prefetchTrackCoverRef(pb.Current.SourceID, pb.Current.CoverRef)
					} else {
						h.ensureLocalCover(*pb.Current)
					}
				}
				h.syncNowPlaying(pb)
				var curKey domain.TrackKey
				if pb.Current != nil {
					curKey = pb.Current.Key
				}
				if curKey != h.lastTrackKey {
					h.lastTrackKey = curKey
					h.syncAmbientForTrack(pb.Current)
					h.loadLyricOffsetAsync(curKey)
					if h.onTrackChanged != nil {
						var cp *domain.Track
						if pb.Current != nil {
							t := *pb.Current
							cp = &t
						}
						h.onTrackChanged(cp)
					}
				}
				if h.onWindowPlayback != nil {
					h.onWindowPlayback(pb)
				}
			})
		},

		OnPrefsChanged: func(key domain.TrackKey, prefs domain.TrackAudioPrefs) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := h.st.UpdateTrackAudioPrefs(ctx, key, prefs); err != nil {
					log.Printf("save track audio prefs: %v", err)
				}
			}()
		},
	})

	h.offNowPlaying = mygo.NowPlaying.OnCommand(func(cmd mygo.MediaCommand, pos time.Duration) {
		switch cmd {
		case mygo.MediaPlay:
			h.engine.Play()
		case mygo.MediaPause:
			h.engine.Pause()
		case mygo.MediaStop:
			h.engine.Stop()
		case mygo.MediaNext:
			h.engine.Next()
		case mygo.MediaPrevious:
			h.engine.Prev()
		case mygo.MediaSeek:
			h.engine.SeekMS(pos.Milliseconds())
		}
	})
	return h
}

// RestoreInitialState hydrates the saved playback session without opening audio output.
// Must be called on the UI main thread.
func (h *audioHost) RestoreInitialState(byKey map[domain.TrackKey]domain.Track, session domain.PlaybackSession) {
	h.engine.RestoreSession(byKey, session)
	pb := h.engine.Snapshot()
	h.ctrl.SetPlayback(pb)
	if pb.Current != nil {
		if pb.Current.CoverRef != "" {
			h.prefetchTrackCoverRef(pb.Current.SourceID, pb.Current.CoverRef)
		} else {
			h.ensureLocalCover(*pb.Current)
		}
	}
	h.syncNowPlaying(pb)
	if pb.Current != nil {
		h.lastTrackKey = pb.Current.Key
		h.syncAmbientForTrack(pb.Current)
		h.loadLyricOffsetAsync(pb.Current.Key)
		if h.onTrackChanged != nil {
			cp := *pb.Current
			h.onTrackChanged(&cp)
		}
	}
}

// SetPluginGains refreshes per-source loudness offsets on the live player engine.
func (h *audioHost) SetPluginGains(gains map[string]float64) {
	if h != nil && h.engine != nil {
		h.engine.SetPluginGains(gains)
	}
}

func (h *audioHost) cacheRemoteTracksAsync(tracks []domain.Track) {
	remote := make([]domain.Track, 0, len(tracks))
	for _, tr := range tracks {
		if tr.SourceID != "" && tr.SourceID != source.LocalSourceID {
			remote = append(remote, tr)
		}
	}
	if len(remote) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.st.UpsertCachedTracks(ctx, remote); err != nil {
			log.Printf("cache audition tracks: %v", err)
		}
	}()
}

// SetDownloadResolver installs the lookup used to play completed downloads offline.
// It must be called before playback starts, on the UI main thread.
func (h *audioHost) SetDownloadResolver(resolver func(domain.TrackKey) (string, bool)) {
	h.downloadMu.Lock()
	h.downloadResolver = resolver
	h.downloadMu.Unlock()
}

// openStream prefers a completed download, then asks the registry for the track's
// source while carrying the current quality preference in the context.
func (h *audioHost) openStream(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
	if h == nil || h.registry == nil {
		return nil, errors.New("音源注册表尚未初始化")
	}
	h.downloadMu.RLock()
	resolver := h.downloadResolver
	h.downloadMu.RUnlock()
	if resolver != nil {
		if path, ok := resolver(track.Key); ok {
			if stream, err := openDownloadedStream(path); err == nil {
				return stream, nil
			}
		}
	}
	quality := domain.DefaultStreamQuality
	if h.ctrl != nil {
		quality = h.ctrl.StreamQuality()
	}
	return h.registry.OpenStream(source.WithQuality(ctx, quality), track)
}

// openDownloadedStream opens a completed download exactly like a local file so
// seeking and duration reporting stay consistent with library playback.
func openDownloadedStream(path string) (*source.StreamHandle, error) {
	cleanPath := filepath.Clean(path)
	f, err := os.Open(cleanPath)
	if err != nil {
		return nil, err
	}
	var size int64 = -1
	if info, statErr := f.Stat(); statErr == nil {
		if info.IsDir() {
			_ = f.Close()
			return nil, errors.New("下载路径不是文件")
		}
		size = info.Size()
	}
	ext := strings.ToLower(filepath.Ext(cleanPath))
	return &source.StreamHandle{
		Reader:        f,
		Closer:        f,
		BufferedRatio: func() float64 { return 1 },
		FormatHint:    strings.TrimPrefix(ext, "."),
		ContentSize:   size,
	}, nil
}

// maybePrewarmNextStream warms the first cache chunks of the next remote queue track while
// the current one plays. It runs off the UI thread and is a no-op for local files, paused
// playback, repeat-one, and shuffled cycle boundaries where the next order is unknown.
func (h *audioHost) maybePrewarmNextStream(pb domain.PlaybackSnapshot) {
	if h == nil || h.registry == nil {
		return
	}
	if pb.Status != domain.PlaybackPlaying || pb.Current == nil || pb.NextTrack == nil {
		h.cancelPrewarm()
		return
	}
	next := *pb.NextTrack
	if next.Key == "" || next.Key == pb.Current.Key || next.SourceID == "" || next.SourceID == source.LocalSourceID {
		h.cancelPrewarm()
		return
	}

	h.prewarmMu.Lock()
	if h.prewarmKey == next.Key {
		h.prewarmMu.Unlock()
		return
	}
	if h.prewarmCancel != nil {
		h.prewarmCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), prewarmTimeout)
	h.prewarmKey = next.Key
	h.prewarmCancel = cancel
	h.prewarmMu.Unlock()

	go func() {
		defer cancel()
		timer := time.NewTimer(prewarmNextDelay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return
		}
		stream, err := h.openStream(ctx, next)
		if err != nil {
			return
		}
		// Reading through the cache stream also keeps its worker fetching ahead of the
		// current want chunk; Close then stops the worker, leaving the warm bytes on disk.
		_, _ = io.CopyN(io.Discard, stream.Reader, prewarmNextBytes)
		_ = stream.Close()
	}()
}

func (h *audioHost) cancelPrewarm() {
	h.prewarmMu.Lock()
	if h.prewarmCancel != nil {
		h.prewarmCancel()
		h.prewarmCancel = nil
	}
	h.prewarmKey = ""
	h.prewarmMu.Unlock()
}

// Cover performs a pure main-thread lookup for a previously prefetched album cover bitmap.
func (h *audioHost) Cover(ref string) mygoui.ImageSource {
	if h.closed || ref == "" {
		return nil
	}
	entry := h.covers[ref]
	if entry == nil || entry.bmp == nil {
		return nil
	}
	h.touchCover(ref)
	entry.shown = true
	if entry.full != nil {
		return entry.full
	}
	return entry.bmp
}

// HandlePlaybackAction maps UI playback commands onto player.Engine off the main lock.
func (h *audioHost) HandlePlaybackAction(action domain.Action) {
	if h.closed {
		return
	}
	switch action.Kind {
	case domain.ActionPrepareTrack:
		h.armTrackPrepare(action.Track)
		return
	case domain.ActionCancelTrackPrepare:
		h.cancelTrackPrepare()
		return
	}
	switch action.Kind {
	case domain.ActionPlayLibraryIndex,
		domain.ActionPlayTrackList,
		domain.ActionPlayQueueIndex,
		domain.ActionTogglePlayPause,
		domain.ActionStop,
		domain.ActionNextTrack,
		domain.ActionPrevTrack:
		// Real playback supersedes a speculative hover warm-up.
		h.cancelTrackPrepare()
	}
	switch action.Kind {
	case domain.ActionPlayLibraryIndex:
		view := h.ctrl.ViewSnapshot()
		tracks := view.LibraryTracks
		if action.Index >= 0 && action.Index < len(tracks) {
			if view.LibraryFilter.IncludeUnavailable || view.LibraryFilter.Issue == domain.IssueMissing {
				playable := make([]domain.Track, 0, len(tracks))
				index := 0
				for i, tr := range tracks {
					if i == action.Index {
						index = len(playable)
					}
					if tr.Available {
						playable = append(playable, tr)
					}
				}
				if index >= len(playable) {
					return
				}
				tracks, action.Index = playable, index
			}
			if h.onPlaybackContext != nil {
				h.onPlaybackContext("library")
			}
			h.engine.PlayTracks(tracks, action.Index)
		}
	case domain.ActionPlayTrackList:
		if len(action.Tracks) > 0 {
			if h.onPlaybackContext != nil {
				ctxType := action.SecondaryText
				if ctxType == "" {
					ctxType = string(h.ctrl.ViewSnapshot().Section)
				}
				h.onPlaybackContext(ctxType)
			}
			h.cacheRemoteTracksAsync(action.Tracks)
			h.engine.PlayTracks(action.Tracks, action.Index)
		}
	case domain.ActionPlayQueueIndex:
		h.engine.PlayQueueIndex(action.Index)
	case domain.ActionPlayNext:
		if action.Track != nil {
			h.cacheRemoteTracksAsync([]domain.Track{*action.Track})
			h.engine.PlayNext(*action.Track)
		}
	case domain.ActionEnqueueTrack:
		if action.Track != nil {
			h.cacheRemoteTracksAsync([]domain.Track{*action.Track})
			h.engine.Enqueue(*action.Track)
		}
	case domain.ActionRemoveQueueIndex:
		h.engine.RemoveQueueIndex(action.Index)
	case domain.ActionSetSleepTimer:
		h.engine.SetSleepTimer(domain.SleepMode(action.StringValue), action.Index, action.BoolValue)
	case domain.ActionDedupeQueue:
		n := h.engine.DedupeQueue()
		if n == 0 {
			h.ctrl.SetToast("队列中没有重复曲目")
		} else {
			h.ctrl.SetToast(fmt.Sprintf("已移除 %d 首重复曲目", n))
		}
	case domain.ActionMoveQueue:
		h.engine.MoveQueue(action.Index, int(action.SecondaryID), action.TrackKey)
	case domain.ActionUndoClearQueue:
		h.engine.UndoClear(uint64(action.Int64Value))
	case domain.ActionClearQueue:
		h.engine.ClearQueue()
	case domain.ActionTogglePlayPause:
		h.engine.TogglePlayPause()
	case domain.ActionStop:
		h.engine.Stop()
	case domain.ActionNextTrack:
		h.engine.Next()
	case domain.ActionPrevTrack:
		h.engine.Prev()
	case domain.ActionSeekMS:
		h.engine.SeekMS(action.Int64Value)
	case domain.ActionSetVolume:
		h.engine.SetVolume(action.FloatValue)
	case domain.ActionToggleMute:
		h.engine.ToggleMute()
	case domain.ActionCycleRepeat:
		h.engine.CycleRepeat()
	case domain.ActionToggleShuffle:
		h.engine.ToggleShuffle()
	case domain.ActionSetPlaybackSpeed:
		h.engine.SetSpeed(action.FloatValue)
	case domain.ActionSetSound:
		h.engine.SetSound(action.Sound)
	case domain.ActionTogglePreservesPitch:
		h.engine.SetPreservesPitch(action.BoolValue)
	case domain.ActionSetCrossfadeEnabled, domain.ActionSetCrossfadeSec:
		h.engine.SetCrossfade(action.BoolValue, action.FloatValue)
	case domain.ActionSetTrackGainDB:
		h.engine.SetTrackGainDB(action.FloatValue)
	case domain.ActionSetLoopPointA:
		h.engine.SetLoopPointA()
	case domain.ActionSetLoopPointB:
		h.engine.SetLoopPointB()
	case domain.ActionClearLoopRange:
		h.engine.ClearLoopRange()
	}
}

// armTrackPrepare arms a short delay before resolving a hovered remote track and reading
// its first cache chunks. Moving to another row, leaving the list, or starting playback
// cancels it, so a pointer sweeping the list never downloads a row it merely passed over.
func (h *audioHost) armTrackPrepare(track *domain.Track) {
	if h == nil || h.closed || h.registry == nil || track == nil {
		return
	}
	tr := *track
	if tr.Key == "" || tr.ItemID == "" || tr.SourceID == "" || tr.SourceID == source.LocalSourceID {
		h.cancelTrackPrepare()
		return
	}
	if h.ctrl != nil {
		pb := h.ctrl.ViewSnapshot().Playback
		if pb.Current != nil && pb.Current.Key == tr.Key &&
			(pb.Status == domain.PlaybackPlaying || pb.Status == domain.PlaybackLoading) {
			h.cancelTrackPrepare()
			return
		}
	}

	h.hoverMu.Lock()
	if h.hoverPrep != nil && h.hoverPrep.key == tr.Key {
		h.hoverMu.Unlock()
		return
	}
	if h.hoverPrep != nil {
		h.hoverPrep.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), hoverPrepareTimeout)
	task := &hoverPrepareTask{key: tr.Key, cancel: cancel}
	h.hoverPrep = task
	h.hoverMu.Unlock()

	go func() {
		defer func() {
			h.hoverMu.Lock()
			if h.hoverPrep == task {
				h.hoverPrep = nil
			}
			h.hoverMu.Unlock()
			cancel()
		}()
		timer := time.NewTimer(hoverPrepareDelay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return
		}
		stream, err := h.openStream(ctx, tr)
		if err != nil {
			return
		}
		// Reading through the cache stream keeps its fetch worker filling the read-ahead
		// window; Close then leaves the fetched chunks on disk for the real playback.
		_, _ = io.CopyN(io.Discard, stream.Reader, hoverPrepareBytes)
		_ = stream.Close()
	}()
}

// cancelTrackPrepare stops the pending hover warm-up, if any, without waiting for it.
func (h *audioHost) cancelTrackPrepare() {
	if h == nil {
		return
	}
	h.hoverMu.Lock()
	if h.hoverPrep != nil {
		h.hoverPrep.cancel()
		h.hoverPrep = nil
	}
	h.hoverMu.Unlock()
}

// StartDeviceWatch begins polling active render endpoints. When the previous
// default output disappears (Bluetooth headphones disconnect, wired headphones
// are unplugged), playback pauses instead of silently continuing on another
// speaker. Manual switches to a still-active device do not pause.
func (h *audioHost) StartDeviceWatch() {
	if h == nil || h.closed {
		return
	}
	h.deviceMu.Lock()
	if h.deviceCancel != nil {
		h.deviceMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.deviceCancel = cancel
	h.deviceMu.Unlock()

	go audiodevice.Watch(ctx, audiodevice.Options{
		Interval: 2 * time.Second,
		OnDeviceLost: func(string) {
			h.win.Update(func() {
				if h.closed {
					return
				}
				snap := h.ctrl.ViewSnapshot()
				if !snap.Settings.AutoPauseOnDeviceLost {
					return
				}
				if snap.Playback.Status != domain.PlaybackPlaying && snap.Playback.Status != domain.PlaybackLoading {
					return
				}
				h.engine.Pause()
				h.ctrl.SetNotice("输出设备已断开，已自动暂停播放")
			})
		},
		OnError: func(err error) {
			if errors.Is(err, audiodevice.ErrUnsupported) {
				return
			}
			log.Printf("audio device watcher: %v", err)
		},
	})
}

// PickLocalFolder opens the native directory chooser off the UI thread and kicks off a rescan when confirmed.
func (h *audioHost) PickLocalFolder() {
	go func() {
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    h.win.Window,
			Title:     "选择本地音乐文件夹",
			Directory: true,
		})
		if err != nil {
			h.win.Update(func() {
				if !h.closed {
					h.ctrl.SetNotice("打开文件夹选择器失败：" + err.Error())
				}
			})
			return
		}
		if len(selected) == 0 {
			return
		}
		h.win.Update(func() {
			if h.closed {
				return
			}
			added := h.ctrl.AddLocalFolder(selected[0])
			if !added {
				h.ctrl.SetNotice("该本地文件夹已在曲库列表中，已重新扫描")
			}
			h.RescanLocal()
		})
	}()
}

// RescanLocal cancels any in-flight local folder scan and refreshes SQLite tracks on a worker goroutine.
func (h *audioHost) RescanLocal() {
	if h.closed {
		return
	}
	folders := h.ctrl.ViewSnapshot().Settings.LocalFolders
	coversDir := h.currentPaths().CoversCacheDir

	h.watchFolders(folders)
	h.scanRunning = true
	h.scanQueued = false
	h.scanMu.Lock()
	if h.scanCancel != nil {
		h.scanCancel()
	}
	h.scanGen++
	gen := h.scanGen
	ctx, cancel := context.WithCancel(context.Background())
	h.scanCancel = cancel
	h.scanMu.Unlock()

	h.ctrl.SetLibraryBusy(true)
	go func() {
		defer cancel()
		prior, scanErr := h.st.LocalScanIndex(ctx)
		var res source.ScanResult
		if scanErr == nil {
			res, scanErr = h.local.ScanIncremental(ctx, folders, coversDir, prior)
		}
		if scanErr != nil || ctx.Err() != nil {
			h.win.Update(func() {
				if h.closed || !h.isCurrentScan(gen) {
					return
				}
				defer h.finishScan()
				if scanErr != nil {
					h.ctrl.SetNotice("扫描本地曲库失败：" + scanErr.Error())
				}
			})
			return
		}
		syncCtx, syncCancel := context.WithTimeout(ctx, 30*time.Second)
		unchanged := len(prior) == len(res.Reused) && len(res.Reused) == len(res.Tracks)
		var err error
		if !unchanged {
			err = h.st.SyncIncremental(syncCtx, res.Tracks, coversDir, res.Reused)
		}
		var tracks []domain.Track
		if !unchanged && err == nil && h.onLibraryScanned == nil {
			tracks, err = h.st.ListLibraryTracks(syncCtx)
		}
		syncCancel()

		h.win.Update(func() {
			if h.closed || !h.isCurrentScan(gen) {
				return
			}
			defer h.finishScan()
			if err != nil {
				h.ctrl.SetNotice("同步本地曲库失败：" + err.Error())
				return
			}
			if unchanged {
				return
			}
			h.clearCoverMisses()
			if h.onLibraryScanned != nil {
				h.onLibraryScanned()
			} else {
				h.ctrl.SetLibraryTracks(tracks)
				h.RequestMissingLocalCovers(tracks, maxMissingCoverResolve)
			}
			if res.SkippedUnok > 0 {
				h.ctrl.SetNotice(fmt.Sprintf("本地扫描完成，共 %d 首可播放曲目（已跳过 %d 个暂不支持或损坏的文件）", len(res.Tracks), res.SkippedUnok))
			}
		})
	}()
}

// PickCacheDir lets the user relocate the audio cache root off the UI thread.
func (h *audioHost) PickCacheDir() {
	go func() {
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    h.win.Window,
			Title:     "选择音频缓存目录",
			Directory: true,
		})
		if err != nil {
			h.win.Update(func() {
				if !h.closed {
					h.ctrl.SetNotice("打开缓存目录选择器失败：" + err.Error())
				}
			})
			return
		}
		if len(selected) == 0 {
			return
		}
		h.applyCacheRootAsync(selected[0])
	}()
}

// ResetCacheDir switches the audio cache root back to the resolved system or portable default path.
func (h *audioHost) ResetCacheDir() {
	go h.applyCacheRootAsync("")
}

func (h *audioHost) applyCacheRootAsync(customDir string) {
	nextPaths := h.currentPaths().WithCacheDir(customDir)
	if err := nextPaths.EnsureDirs(); err != nil {
		h.win.Update(func() {
			if !h.closed {
				h.ctrl.SetNotice("无法创建缓存目录：" + err.Error())
			}
		})
		return
	}
	if err := h.cacheMgr.SetDir(nextPaths.AudioCacheDir); err != nil {
		h.win.Update(func() {
			if !h.closed {
				h.ctrl.SetNotice("切换音频缓存目录失败：" + err.Error())
			}
		})
		return
	}
	h.pathsMu.Lock()
	h.paths = nextPaths
	h.pathsMu.Unlock()

	stats := h.cacheMgr.Stats()
	h.win.Update(func() {
		if !h.closed {
			h.ctrl.ApplyCacheDir(customDir, nextPaths.StorageInfo(), stats)
		}
	})
}

// SetCacheMaxBytes updates the audio LRU disk cache byte cap on a background goroutine.
func (h *audioHost) SetCacheMaxBytes(maxBytes int64) {
	go func() {
		err := h.cacheMgr.SetMaxBytes(maxBytes)
		stats := h.cacheMgr.Stats()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetCacheStats(stats)
			if err != nil {
				h.ctrl.SetNotice("更新缓存上限失败：" + err.Error())
			}
		})
	}()
}

// ClearAudioCache purges idle cached chunks on disk off the UI thread.
func (h *audioHost) ClearAudioCache() {
	go func() {
		err := h.cacheMgr.Clear()
		stats := h.cacheMgr.Stats()
		h.win.Update(func() {
			if h.closed {
				return
			}
			h.ctrl.SetCacheStats(stats)
			if err != nil {
				h.ctrl.SetNotice("清空音频缓存失败：" + err.Error())
				return
			}
			h.ctrl.SetToast("已清空在线音频缓存")
		})
	}()
}

// SaveSession snapshots the active queue and playhead into SQLite during shutdown.
func (h *audioHost) SaveSession() {
	if h == nil || h.engine == nil || h.st == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.st.SavePlaybackSession(ctx, h.engine.Session()); err != nil {
		log.Printf("save playback session: %v", err)
	}
}

// Close releases OS media hooks, cancels running scans, and shuts down player.Engine cleanly.
func (h *audioHost) Close() {
	if h == nil || h.closed {
		return
	}
	h.closed = true
	h.setPlaybackPin("")
	h.resetViewport()
	if h.stopCoverJobs != nil {
		h.stopCoverJobs()
	}
	if h.watchCancel != nil {
		h.watchCancel()
	}
	h.clearCoverMisses()
	if h.offNowPlaying != nil {
		h.offNowPlaying()
		h.offNowPlaying = nil
	}
	mygo.NowPlaying.Clear()

	h.scanMu.Lock()
	if h.scanCancel != nil {
		h.scanCancel()
		h.scanCancel = nil
	}
	h.scanMu.Unlock()

	h.deviceMu.Lock()
	if h.deviceCancel != nil {
		h.deviceCancel()
		h.deviceCancel = nil
	}
	h.deviceMu.Unlock()

	h.cancelPrewarm()
	h.cancelTrackPrepare()

	if h.engine != nil {
		h.engine.Close()
	}
	h.covers = nil
	h.coverOrder = nil
	h.coverInFlight = nil
}

func (h *audioHost) currentPaths() store.Paths {
	h.pathsMu.RLock()
	defer h.pathsMu.RUnlock()
	return h.paths
}

func (h *audioHost) isCurrentScan(gen uint64) bool {
	h.scanMu.Lock()
	defer h.scanMu.Unlock()
	return h.scanGen == gen
}

func (h *audioHost) prefetchTrackCoverRef(sourceID, ref string) {
	if ref == "" {
		return
	}
	if isRemoteCoverURL(ref) {
		if sourceID != "" && sourceID != source.LocalSourceID {
			h.PrefetchRemoteCovers(sourceID, []string{ref})
		}
		return
	}
	h.prefetchCoverRefs([]string{ref})
}

// setPinnedCovers replaces the refs the visible page needs. Must be called on
// the UI main thread. The set is capped so ahead-of-time artwork still has room
// in the shared cache.
func (h *audioHost) setPinnedCovers(refs []string) {
	pins := make(map[string]bool, min(len(refs), maxPinnedCovers))
	for _, ref := range refs {
		if ref == "" || pins[ref] {
			continue
		}
		pins[ref] = true
		if len(pins) >= maxPinnedCovers {
			break
		}
	}
	h.pinnedCovers = pins
	h.trimBackgroundCovers()
}

// The active page and playback (including the mini player and SMTC) own their
// pins independently. Retire only browsing history, never the disk cache.
func (h *audioHost) setCoverCacheHidden(hidden bool) {
	if h.closed || h.coverCacheHidden == hidden {
		return
	}
	h.coverCacheHidden = hidden
	if hidden {
		h.trimBackgroundCovers()
		return
	}
	// The UI does not resend an unchanged viewport after restore. Resume only
	// the latest batch; navigation invalidates both queues via resetViewport.
	h.pumpViewport()
	h.pumpMissingViewport()
}

// A debounced viewport or a track change can release pins after minimization.
func (h *audioHost) trimBackgroundCovers() {
	if !h.coverCacheHidden {
		return
	}
	h.coverOrder = slices.DeleteFunc(h.coverOrder, func(ref string) bool {
		if h.coverPinned(ref) {
			return false
		}
		delete(h.covers, ref)
		return true
	})
}

// trackCoverRefs collects unique cover refs for pinning without scheduling loads.
func (h *audioHost) trackCoverRefs(tracks []domain.Track, limit int) []string {
	refs := make([]string, 0, min(len(tracks), limit))
	seen := make(map[string]bool, min(len(tracks), limit))
	for _, tr := range tracks {
		if tr.CoverRef == "" || seen[tr.CoverRef] {
			continue
		}
		seen[tr.CoverRef] = true
		refs = append(refs, tr.CoverRef)
		if len(refs) >= limit {
			break
		}
	}
	return refs
}

// coverPinned reports whether ref belongs to a visible surface and therefore
// must not be evicted by prefetch churn.
func (h *audioHost) coverPinned(ref string) bool {
	return ref != "" && (ref == h.playbackPin || h.pinnedCovers[ref])
}

func isRemoteCoverURL(ref string) bool {
	lower := strings.ToLower(strings.TrimSpace(ref))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// remoteCoverDiskFilename derives a credential-free stable cache filename for a plugin remote cover URL.
// Volatile query params such as Subsonic auth tokens/salts are stripped so repeat launches hit disk cache.
func remoteCoverDiskFilename(pluginID, rawURL string) string {
	canonical := strings.TrimSpace(rawURL)
	if u, err := url.Parse(canonical); err == nil && u.Host != "" {
		u.User = nil
		u.Fragment = ""
		if u.RawQuery != "" {
			q := u.Query()
			for _, volatile := range []string{"t", "s", "p", "u", "token", "auth", "sig", "signature", "expires", "x-amz-signature"} {
				q.Del(volatile)
			}
			keys := make([]string, 0, len(q))
			for k := range q {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				vals := append([]string(nil), q[k]...)
				sort.Strings(vals)
				for _, v := range vals {
					parts = append(parts, k+"="+v)
				}
			}
			u.RawQuery = strings.Join(parts, "&")
		}
		canonical = u.String()
	}
	sum := sha256.Sum256([]byte(pluginID + "\x00" + canonical))
	return "remote-" + hex.EncodeToString(sum[:16]) + ".img"
}

// PrefetchRemoteCovers fetches and caches remote plugin cover URLs off the UI thread through the plugin's NetGuard.
// Must be called on the UI main thread.
func (h *audioHost) PrefetchRemoteCovers(pluginID string, rawURLs []string) {
	if h == nil || h.closed || pluginID == "" || h.remoteCoverFetcher == nil || len(rawURLs) == 0 {
		return
	}
	// One search or Discover page can hold a whole source page of results (up to
	// fifty tracks plus collections). The per-call cap only bounds one burst;
	// remoteCoverSem bounds the simultaneous work.
	const maxPerBatch = 100
	coversDir := h.currentPaths().CoversCacheDir
	fetcher := h.remoteCoverFetcher
	scheduled := 0
	for _, raw := range rawURLs {
		if scheduled >= maxPerBatch {
			break
		}
		ref := strings.TrimSpace(raw)
		if !isRemoteCoverURL(ref) || h.covers[ref] != nil || h.coverInFlight[ref] {
			continue
		}
		h.coverInFlight[ref] = true
		scheduled++
		diskName := remoteCoverDiskFilename(pluginID, ref)
		cachePath := filepath.Join(coversDir, diskName)
		key := ref
		pid := pluginID
		go func() {
			select {
			case h.remoteCoverSem <- struct{}{}:
				defer func() { <-h.remoteCoverSem }()
			case <-h.coverJobs.Done():
				return
			}
			// load returns the artwork bytes and whether they came from the disk
			// cache, so a corrupt cached file can be dropped and fetched again.
			load := func() ([]byte, bool) {
				if cached, err := readCoverFile(cachePath); err == nil && len(cached) > 0 {
					return cached, true
				}
				ctx, cancel := context.WithTimeout(h.coverJobs, 10*time.Second)
				fetched, ferr := fetcher(ctx, pid, key)
				cancel()
				if ferr != nil || len(fetched) == 0 {
					return nil, false
				}
				return fetched, false
			}
			rawBytes, fromDisk := load()
			var bmp *mygoui.Bitmap
			decode := func() bool {
				if !validCoverSize(rawBytes) || !h.acquireCoverSlot(h.coverJobs) {
					return false
				}
				defer func() { <-h.decodeSem }()
				bmp, _ = decodeCoverThumbnail(rawBytes)
				return bmp != nil
			}
			if !decode() {
				if h.coverJobs.Err() != nil {
					return
				}
				// A blank row used to stay blank for the rest of the session after
				// one transient CDN failure or a damaged cache file, so retry once
				// and repair the disk entry before giving up.
				if fromDisk {
					_ = os.Remove(cachePath)
				}
				rawBytes = nil
				select {
				case <-h.coverJobs.Done():
					return
				case <-time.After(350 * time.Millisecond):
				}
				rawBytes, fromDisk = load()
				decode()
			}
			if bmp != nil && !fromDisk && coversDir != "" {
				tmpPath := cachePath + ".tmp"
				if err := os.WriteFile(tmpPath, rawBytes, 0o644); err == nil {
					fromDisk = os.Rename(tmpPath, cachePath) == nil
				}
			}
			// Avoid retaining original files in the window's pending update queue.
			// If the cache write failed, the media session still needs these bytes.
			if fromDisk || bmp == nil {
				rawBytes = nil
			}
			h.finishCover(key, bmp, rawBytes)
		}()
	}
}

func (h *audioHost) prefetchCoverRefs(refs []string) {
	paths := h.currentPaths()
	for _, ref := range refs {
		if ref == "" || h.covers[ref] != nil || h.coverInFlight[ref] {
			continue
		}
		key := ref
		h.coverInFlight[key] = true
		go func() {
			if !h.acquireCoverSlot(h.coverJobs) {
				return
			}
			defer func() { <-h.decodeSem }()
			raw, err := readArtwork(paths, key)
			var bmp *mygoui.Bitmap
			if err == nil {
				bmp, _ = decodeCoverThumbnail(raw)
			}
			h.finishCover(key, bmp, nil)
		}()
	}
}

// finishCover runs after a thumbnail load. Check the pin at delivery time:
// playback may have selected this cover while the page was prefetching it.
func (h *audioHost) finishCover(key string, bmp *mygoui.Bitmap, fallback []byte) {
	h.win.Window.Update(func() {
		delete(h.coverInFlight, key)
		defer h.pumpViewport()
		if h.closed || bmp == nil {
			return
		}
		h.storeCover(key, &cachedCover{bmp: bmp})
		h.win.shell.Refresh()
		if key != h.playbackPin {
			return
		}
		pb := h.ctrl.OverlaySnapshot().Playback
		if pb.Current == nil || pb.Current.CoverRef != key {
			return
		}
		h.loadMediaArt(*pb.Current, fallback)
		if h.onPlaybackCoverReady != nil {
			h.onPlaybackCoverReady()
		}
	})
}

func (h *audioHost) storeCover(ref string, entry *cachedCover) {
	// A late prefetch must not refill the cache after the window hid.
	if h.coverCacheHidden && !h.coverPinned(ref) {
		return
	}
	// Only the playing track may retain a large bitmap or encoded artwork.
	if ref != h.playbackPin {
		entry.rawBytes = nil
		entry.full = nil
	}
	if _, exists := h.covers[ref]; exists {
		h.covers[ref] = entry
		h.touchCover(ref)
		return
	}
	for len(h.coverOrder) >= maxCachedCovers {
		// Prefer evicting artwork no frame has displayed yet: prefetch queues
		// dozens of off-screen covers, and the rows the user can actually see
		// must never be pushed out by that ahead-of-time work. Never evict the
		// page currently on screen or the playing track, so browsing Discover
		// cannot blank the library that is still visible behind it.
		victim := -1
		for i, candidate := range h.coverOrder {
			if h.coverPinned(candidate) {
				continue
			}
			if cur := h.covers[candidate]; cur == nil || !cur.shown {
				victim = i
				break
			}
		}
		if victim < 0 {
			for i, candidate := range h.coverOrder {
				if !h.coverPinned(candidate) {
					victim = i
					break
				}
			}
		}
		if victim < 0 {
			// Every entry is pinned (only possible while the pin cap equals the
			// cache size): stay bounded and fall back to the least recently used.
			victim = 0
		}
		oldest := h.coverOrder[victim]
		h.coverOrder = append(h.coverOrder[:victim], h.coverOrder[victim+1:]...)
		delete(h.covers, oldest)
	}
	h.covers[ref] = entry
	h.coverOrder = append(h.coverOrder, ref)
}

// touchCover marks ref as most recently used. Both rendered and prefetched
// entries participate so the eviction policy tracks real access order.
func (h *audioHost) touchCover(ref string) {
	for i, r := range h.coverOrder {
		if r != ref {
			continue
		}
		if i == len(h.coverOrder)-1 {
			return
		}
		copy(h.coverOrder[i:], h.coverOrder[i+1:])
		h.coverOrder[len(h.coverOrder)-1] = ref
		return
	}
}

func (h *audioHost) syncAmbientForTrack(tr *domain.Track) {
	if tr == nil || tr.CoverRef == "" {
		h.ctrl.SetAmbientPalette(domain.AmbientPalette{})
		return
	}
	if entry := h.covers[tr.CoverRef]; entry != nil && entry.ambient.Valid {
		h.ctrl.SetAmbientPalette(entry.ambient)
		return
	}
	h.ctrl.SetAmbientPalette(domain.AmbientPalette{})
}

func (h *audioHost) loadLyricOffsetAsync(key domain.TrackKey) {
	h.lyricOffsetGen++
	gen := h.lyricOffsetGen
	h.ctrl.SetLyricOffsetMS(0)
	if key == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		offset, err := h.st.GetTrackLyricOffsetMS(ctx, key)
		if err != nil {
			return
		}
		h.win.Update(func() {
			if h.closed || h.lyricOffsetGen != gen {
				return
			}
			h.ctrl.SetLyricOffsetMS(offset)
		})
	}()
}

// SaveLyricOffsetAsync persists a user-adjusted per-track lyric time offset off the UI thread.
func (h *audioHost) SaveLyricOffsetAsync(key domain.TrackKey, offsetMS int64) {
	if h == nil || h.closed || key == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := h.st.UpdateTrackLyricOffsetMS(ctx, key, offsetMS); err != nil {
			log.Printf("save lyric offset: %v", err)
		}
	}()
}

func toNowPlayingState(status domain.PlaybackStatus) mygo.PlaybackState {
	switch status {
	case domain.PlaybackPlaying:
		return mygo.PlaybackPlaying
	case domain.PlaybackPaused:
		return mygo.PlaybackPaused
	default:
		return mygo.PlaybackStopped
	}
}

func (h *audioHost) syncNowPlaying(pb domain.PlaybackSnapshot) {
	if pb.Current == nil {
		h.setPlaybackPin("")
		if h.lastNP.hasTrack {
			mygo.NowPlaying.Clear()
			h.lastNP = nowPlayingState{}
		}
		return
	}
	cur := *pb.Current
	if h.setPlaybackPin(cur.CoverRef) {
		h.syncAmbientForTrack(&cur)
		if h.covers[cur.CoverRef] != nil {
			h.loadMediaArt(cur, nil)
		}
	}
	state := toNowPlayingState(pb.Status)
	var artwork []byte
	if entry := h.covers[cur.CoverRef]; entry != nil && len(entry.rawBytes) > 0 {
		artwork = entry.rawBytes
	}
	rate := pb.Speed
	if rate <= 0 {
		rate = 1
	}
	now := time.Now()
	metaChanged := !h.lastNP.hasTrack ||
		h.lastNP.key != cur.Key ||
		h.lastNP.title != cur.Title ||
		h.lastNP.artist != cur.Artist ||
		h.lastNP.album != cur.Album ||
		h.lastNP.durMS != pb.DurationMS ||
		h.lastNP.coverRef != cur.CoverRef ||
		h.lastNP.hasArt != (len(artwork) > 0) ||
		math.Abs(h.lastNP.rate-rate) > 1e-4

	if metaChanged {
		mygo.NowPlaying.Set(mygo.NowPlayingInfo{
			Title:    cur.Title,
			Artist:   cur.Artist,
			Album:    cur.Album,
			Artwork:  artwork,
			Duration: time.Duration(max(pb.DurationMS, 0)) * time.Millisecond,
			Position: time.Duration(max(pb.PositionMS, 0)) * time.Millisecond,
			Rate:     rate,
			State:    state,
			Commands: nowPlayingSupportedCmd,
		})
		h.lastNP = nowPlayingState{
			hasTrack: true,
			key:      cur.Key,
			title:    cur.Title,
			artist:   cur.Artist,
			album:    cur.Album,
			durMS:    pb.DurationMS,
			coverRef: cur.CoverRef,
			hasArt:   len(artwork) > 0,
			rate:     rate,
			state:    state,
			posMS:    pb.PositionMS,
			posAt:    now,
		}
		return
	}

	expectedMS := h.lastNP.posMS
	if h.lastNP.state == mygo.PlaybackPlaying {
		expectedMS += int64(float64(now.Sub(h.lastNP.posAt).Milliseconds()) * rate)
	}
	drift := pb.PositionMS - expectedMS
	if drift < 0 {
		drift = -drift
	}
	if h.lastNP.state != state || drift >= nowPlayingDriftMS {
		mygo.NowPlaying.SetPlayback(state, time.Duration(max(pb.PositionMS, 0))*time.Millisecond)
		h.lastNP.state = state
		h.lastNP.posMS = pb.PositionMS
		h.lastNP.posAt = now
	}
}
