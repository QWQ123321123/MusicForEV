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
	"musicforev/internal/theme"
)

const (
	maxCachedCovers      = 160
	initialCoverPrefetch = 96
	// maxPinnedCovers bounds how much of the cache the visible page and the
	// always-visible sidebar may reserve; the rest stays available for the
	// next page and for playback artwork.
	maxPinnedCovers = 136
	// Larger artwork is scaled down once on decode: 384 px still fills the Now
	// Playing art and vinyl platter at common window sizes while keeping dozens
	// of list and playlist covers resident without exhausting GPU memory.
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
	shown    bool
	released bool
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
	win      *mygo.Window
	st       *store.Store
	ctrl     *app.Controller
	cacheMgr *cache.Manager
	local    *source.LocalProvider
	registry *source.Registry
	engine   *player.Engine

	pathsMu sync.RWMutex
	paths   store.Paths

	scanMu     sync.Mutex
	scanGen    uint64
	scanCancel context.CancelFunc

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
	covers               map[string]*cachedCover
	coverOrder           []string
	pinnedCovers         map[string]bool
	sidebarPins          map[string]bool
	playbackPin          string
	coverInFlight        map[string]bool
	coverResolveInFlight map[domain.TrackKey]bool
	coverResolveMisses   map[domain.TrackKey]bool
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
	onOverlayInvalidate  func()
	offNowPlaying        func()
	closed               bool
}

func newAudioHost(win *mygo.Window, st *store.Store, ctrl *app.Controller, paths store.Paths, settings domain.AppSettings, cacheMgr *cache.Manager) *audioHost {
	local := source.NewLocalProvider(player.AACSupported())
	reg := source.NewRegistry()
	reg.Register(local)

	h := &audioHost{
		win:                  win,
		st:                   st,
		ctrl:                 ctrl,
		cacheMgr:             cacheMgr,
		local:                local,
		registry:             reg,
		paths:                paths,
		covers:               map[string]*cachedCover{},
		pinnedCovers:         map[string]bool{},
		sidebarPins:          map[string]bool{},
		coverInFlight:        map[string]bool{},
		coverResolveInFlight: map[domain.TrackKey]bool{},
		coverResolveMisses:   map[domain.TrackKey]bool{},
		coverResolveSem:      make(chan struct{}, 2),
		remoteCoverSem:       make(chan struct{}, 6),
	}

	h.engine = player.New(player.Options{
		Opener:         &qualityOpener{host: h},
		PrefsLookup:    st.GetTrackAudioPrefs,
		InitialSpeed:   settings.PlaybackSpeed,
		PreservesPitch: settings.PreservesPitch,
		CrossfadeOn:    settings.CrossfadeEnabled,
		CrossfadeSec:   settings.CrossfadeSec,
		PluginGains:    settings.PluginGainDB,
		OnChange: func(pb domain.PlaybackSnapshot) {
			h.maybePrewarmNextStream(pb)
			if h.onPlaybackSnapshot != nil {
				h.onPlaybackSnapshot(pb)
			}
			h.win.Update(func() {
				if h.closed {
					return
				}
				h.ctrl.SetPlayback(pb)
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
				if h.onOverlayInvalidate != nil {
					h.onOverlayInvalidate()
				}
			})
		},
		OnError: func(msg string) {
			h.win.Update(func() {
				if !h.closed {
					h.ctrl.SetNotice(msg)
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

// RestoreInitialState hydrates library cover previews and the saved playback session without opening audio output.
// Must be called on the UI main thread.
func (h *audioHost) RestoreInitialState(tracks []domain.Track, byKey map[domain.TrackKey]domain.Track, session domain.PlaybackSession) {
	h.prefetchTrackCovers(tracks, initialCoverPrefetch)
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
	if entry.shown && !entry.released {
		entry.released = true
		entry.bmp.ReleasePixels()
	} else {
		entry.shown = true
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
		tracks := h.ctrl.Snapshot().LibraryTracks
		if action.Index >= 0 && action.Index < len(tracks) {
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
					ctxType = string(h.ctrl.Snapshot().Section)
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
		pb := h.ctrl.Snapshot().Playback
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
				snap := h.ctrl.Snapshot()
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
			Parent:    h.win,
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
	folders := h.ctrl.Snapshot().Settings.LocalFolders
	coversDir := h.currentPaths().CoversCacheDir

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
		res, scanErr := h.local.ScanFolders(ctx, folders, coversDir)
		if scanErr != nil || ctx.Err() != nil {
			h.win.Update(func() {
				if h.closed || !h.isCurrentScan(gen) {
					return
				}
				h.ctrl.SetLibraryBusy(false)
				if scanErr != nil && ctx.Err() == nil {
					h.ctrl.SetNotice("扫描本地曲库失败：" + scanErr.Error())
				}
			})
			return
		}
		syncCtx, syncCancel := context.WithTimeout(ctx, 30*time.Second)
		err := h.st.SyncLocalTracks(syncCtx, res.Tracks)
		var tracks []domain.Track
		if err == nil {
			tracks, err = h.st.ListLibraryTracks(syncCtx)
		}
		syncCancel()

		h.win.Update(func() {
			if h.closed || !h.isCurrentScan(gen) {
				return
			}
			h.ctrl.SetLibraryBusy(false)
			if err != nil {
				h.ctrl.SetNotice("同步本地曲库失败：" + err.Error())
				return
			}
			if h.onLibraryScanned != nil {
				h.onLibraryScanned()
			} else {
				h.ctrl.SetLibraryTracks(tracks)
				h.prefetchTrackCovers(tracks, initialCoverPrefetch)
			}
			if res.SkippedUnok > 0 {
				h.ctrl.SetNotice(fmt.Sprintf("本地扫描完成，共 %d 首可播放曲目（已跳过 %d 个暂不支持或损坏的文件）", len(tracks), res.SkippedUnok))
			}
		})
	}()
}

// PickCacheDir lets the user relocate the audio cache root off the UI thread.
func (h *audioHost) PickCacheDir() {
	go func() {
		selected, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    h.win,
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
			h.ctrl.SetNotice("已清空在线音频缓存")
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

// prefetchTrackCovers schedules artwork loads for tracks and returns the refs it
// collected so callers can pin the visible page against cache eviction.
func (h *audioHost) prefetchTrackCovers(tracks []domain.Track, limit int) []string {
	if h.closed || len(tracks) == 0 {
		return nil
	}
	localRefs := make([]string, 0, min(len(tracks), limit))
	seen := make(map[string]bool, min(len(tracks), limit))
	remoteByPlugin := map[string][]string{}
	allRefs := make([]string, 0, min(len(tracks), limit))
	count := 0
	for _, tr := range tracks {
		if tr.CoverRef == "" || seen[tr.CoverRef] {
			continue
		}
		seen[tr.CoverRef] = true
		if isRemoteCoverURL(tr.CoverRef) {
			if tr.SourceID != "" && tr.SourceID != source.LocalSourceID {
				remoteByPlugin[tr.SourceID] = append(remoteByPlugin[tr.SourceID], tr.CoverRef)
				allRefs = append(allRefs, tr.CoverRef)
				count++
			}
		} else {
			localRefs = append(localRefs, tr.CoverRef)
			allRefs = append(allRefs, tr.CoverRef)
			count++
		}
		if count >= limit {
			break
		}
	}
	if len(localRefs) > 0 {
		h.prefetchCoverRefs(localRefs)
	}
	for pid, urls := range remoteByPlugin {
		h.PrefetchRemoteCovers(pid, urls)
	}
	return allRefs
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

// warmSectionCovers re-warms the artwork of the page the user just opened and
// pins it while that page is on screen. Every cover shares one bounded cache
// with Discover, search and playback, so browsing elsewhere can evict art the
// current page still shows; Cover then answers nil for a miss instead of
// decoding during the frame. Pinning keeps the visible rows resident, and the
// prefetch brings back any art that was already evicted.
func (h *audioHost) warmSectionCovers(section domain.NavSection) {
	if h == nil || h.closed || h.ctrl == nil {
		return
	}
	snap := h.ctrl.Snapshot()
	var refs []string
	switch section {
	case domain.NavLibrary:
		refs = append(refs, h.prefetchTrackCovers(snap.LibraryTracks, initialCoverPrefetch)...)
	case domain.NavHome, domain.NavAlbums, domain.NavArtists:
		tracks := snap.LibraryAllTracks
		if len(tracks) == 0 {
			tracks = snap.LibraryTracks
		}
		refs = append(refs, h.prefetchTrackCovers(tracks, initialCoverPrefetch)...)
	case domain.NavFavorites:
		tracks := snap.LibraryAllTracks
		if len(tracks) == 0 {
			tracks = snap.LibraryTracks
		}
		favorites := make([]domain.Track, 0, min(len(tracks), initialCoverPrefetch))
		for _, tr := range tracks {
			if snap.TrackMeta[tr.Key].Liked {
				favorites = append(favorites, tr)
				if len(favorites) >= initialCoverPrefetch {
					break
				}
			}
		}
		refs = append(refs, h.prefetchTrackCovers(favorites, initialCoverPrefetch)...)
	case domain.NavTags:
		refs = append(refs, h.prefetchTrackCovers(snap.Tags.Tracks, initialCoverPrefetch)...)
	case domain.NavPlaylists:
		h.prefetchPlaylistCovers(snap.Playlists.Items)
		refs = append(refs, h.prefetchTrackCovers(playlistEntryTracks(snap.Playlists.Entries), initialCoverPrefetch)...)
	case domain.NavSmartPlaylists:
		refs = append(refs, h.prefetchTrackCovers(snap.SmartPlaylists.Tracks, initialCoverPrefetch)...)
	case domain.NavSearch:
		refs = append(refs, h.prefetchTrackCovers(snap.Search.Tracks, initialCoverPrefetch)...)
		refs = append(refs, h.prefetchCollectionCovers(snap.Search.SourceID, snap.Search.Collections)...)
	case domain.NavDiscover:
		refs = append(refs, h.prefetchTrackCovers(snap.Discover.Page.Tracks, initialCoverPrefetch)...)
		refs = append(refs, h.prefetchCollectionCovers(snap.Discover.SourceID, snap.Discover.Page.Collections)...)
	}
	h.setPinnedCovers(refs)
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
}

// pinCollectionPage reserves the artwork of an open collection overlay, which
// covers the section page underneath.
func (h *audioHost) pinCollectionPage(collection domain.CatalogCollection, tracks []domain.Track) {
	if h == nil || h.closed {
		return
	}
	refs := h.trackCoverRefs(tracks, initialCoverPrefetch)
	if ref := strings.TrimSpace(collection.CoverURL); ref != "" {
		refs = append(refs, ref)
	}
	h.setPinnedCovers(refs)
}

// pinBrowseCovers reserves the artwork of the search results or Discover page
// that just landed. Results often arrive after the section was pinned (or while
// another query is being shown) and each row is an uncached cover, so without
// this the shared cache may evict artwork that is still on screen.
func (h *audioHost) pinBrowseCovers(collections []domain.CatalogCollection, tracks []domain.Track) {
	if h == nil || h.closed {
		return
	}
	refs := h.trackCoverRefs(tracks, maxPinnedCovers)
	for _, c := range collections {
		if ref := strings.TrimSpace(c.CoverURL); ref != "" {
			refs = append(refs, ref)
		}
	}
	h.setPinnedCovers(refs)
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
	return ref != "" && (ref == h.playbackPin || h.pinnedCovers[ref] || h.sidebarPins[ref])
}

// prefetchCollectionCovers warms plugin collection cards for a page that is
// visible again and returns the refs it collected for pinning. Must be called
// on the UI main thread.
func (h *audioHost) prefetchCollectionCovers(defaultSourceID string, collections []domain.CatalogCollection) []string {
	if h == nil || h.closed || len(collections) == 0 {
		return nil
	}
	byPlugin := map[string][]string{}
	refs := make([]string, 0, len(collections))
	for _, col := range collections {
		ref := strings.TrimSpace(col.CoverURL)
		if ref == "" {
			continue
		}
		pid := col.SourceID
		if pid == "" {
			pid = defaultSourceID
		}
		if pid == "" || pid == source.LocalSourceID {
			continue
		}
		byPlugin[pid] = append(byPlugin[pid], ref)
		refs = append(refs, ref)
	}
	for pid, urls := range byPlugin {
		h.PrefetchRemoteCovers(pid, urls)
	}
	return refs
}

// maxPlaylistCoverPrefetch bounds how many playlist card covers are decoded at
// once; their refs also stay pinned because the sidebar is always visible.
const maxPlaylistCoverPrefetch = 24

// prefetchPlaylistCovers warms playlist card artwork for the sidebar list and the
// selected playlist header, returning the refs it collected for pinning. Must be
// called on the UI main thread.
func (h *audioHost) prefetchPlaylistCovers(items []domain.PlaylistSummary) []string {
	if h == nil || h.closed {
		return nil
	}
	if len(items) == 0 {
		h.sidebarPins = map[string]bool{}
		return nil
	}
	localRefs := make([]string, 0, min(len(items), maxPlaylistCoverPrefetch))
	remoteByPlugin := map[string][]string{}
	refs := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		ref := it.CoverRef
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		if isRemoteCoverURL(ref) {
			if it.CoverSourceID != "" && it.CoverSourceID != source.LocalSourceID {
				remoteByPlugin[it.CoverSourceID] = append(remoteByPlugin[it.CoverSourceID], ref)
				refs = append(refs, ref)
			}
			continue
		}
		localRefs = append(localRefs, ref)
		refs = append(refs, ref)
		if len(localRefs) >= maxPlaylistCoverPrefetch {
			break
		}
	}
	if len(localRefs) > 0 {
		h.prefetchCoverRefs(localRefs)
	}
	for pid, urls := range remoteByPlugin {
		h.PrefetchRemoteCovers(pid, urls)
	}
	// The sidebar list is visible on every page, so its playlist artwork must
	// survive Discover and search prefetch churn too.
	pins := make(map[string]bool, min(len(refs), maxPlaylistCoverPrefetch))
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		pins[ref] = true
		if len(pins) >= maxPlaylistCoverPrefetch {
			break
		}
	}
	h.sidebarPins = pins
	return refs
}

// playlistEntryTracks flattens playable playlist entries for cover prefetching.
func playlistEntryTracks(entries []domain.PlaylistEntry) []domain.Track {
	tracks := make([]domain.Track, 0, len(entries))
	for _, e := range entries {
		if e.Available {
			tracks = append(tracks, e.DisplayTrack())
		}
	}
	return tracks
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
			// load returns the artwork bytes and whether they came from the disk
			// cache, so a corrupt cached file can be dropped and fetched again.
			load := func() ([]byte, bool) {
				if cached, err := os.ReadFile(cachePath); err == nil && len(cached) > 0 {
					return cached, true
				}
				h.remoteCoverSem <- struct{}{}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				fetched, ferr := fetcher(ctx, pid, key)
				cancel()
				<-h.remoteCoverSem
				if ferr != nil || len(fetched) == 0 {
					return nil, false
				}
				return fetched, false
			}
			rawBytes, fromDisk := load()
			var bmp *mygoui.Bitmap
			var ambient domain.AmbientPalette
			decode := func() bool {
				if len(rawBytes) == 0 {
					return false
				}
				b, err := mygoui.DecodeBitmapScaled(rawBytes, coverDecodeMaxSide)
				if err != nil || b == nil {
					return false
				}
				bmp = b
				if pal, palErr := theme.ExtractAmbientPaletteFromBytes(rawBytes); palErr == nil {
					ambient = pal
				}
				return true
			}
			if !decode() {
				// A blank row used to stay blank for the rest of the session after
				// one transient CDN failure or a damaged cache file, so retry once
				// and repair the disk entry before giving up.
				if fromDisk {
					_ = os.Remove(cachePath)
				}
				time.Sleep(350 * time.Millisecond)
				rawBytes, fromDisk = load()
				decode()
			}
			if bmp != nil {
				if _, statErr := os.Stat(cachePath); statErr != nil && coversDir != "" {
					tmpPath := cachePath + ".tmp"
					if werr := os.WriteFile(tmpPath, rawBytes, 0o644); werr == nil {
						_ = os.Rename(tmpPath, cachePath)
					}
				}
			}
			h.win.Update(func() {
				delete(h.coverInFlight, key)
				if h.closed || bmp == nil {
					return
				}
				h.storeCover(key, &cachedCover{bmp: bmp, rawBytes: rawBytes, ambient: ambient})
				pb := h.ctrl.Snapshot().Playback
				if pb.Current != nil && pb.Current.CoverRef == key {
					h.ctrl.SetAmbientPalette(ambient)
					h.syncNowPlaying(pb)
				}
			})
		}()
	}
}

func (h *audioHost) prefetchCoverRefs(refs []string) {
	coversDir := h.currentPaths().CoversCacheDir
	for _, ref := range refs {
		if ref == "" || h.covers[ref] != nil || h.coverInFlight[ref] {
			continue
		}
		fullPath, err := store.ResolveWallpaperFile(coversDir, ref)
		if err != nil {
			continue
		}
		key := ref
		h.coverInFlight[key] = true
		go func() {
			raw, err := os.ReadFile(fullPath)
			var bmp *mygoui.Bitmap
			var ambient domain.AmbientPalette
			if err == nil {
				bmp, err = mygoui.DecodeBitmapScaled(raw, coverDecodeMaxSide)
				if err == nil {
					if pal, palErr := theme.ExtractAmbientPaletteFromBytes(raw); palErr == nil {
						ambient = pal
					}
				}
			}
			h.win.Update(func() {
				delete(h.coverInFlight, key)
				if h.closed || err != nil || bmp == nil {
					return
				}
				h.storeCover(key, &cachedCover{bmp: bmp, rawBytes: raw, ambient: ambient})
				pb := h.ctrl.Snapshot().Playback
				if pb.Current != nil && pb.Current.CoverRef == key {
					h.ctrl.SetAmbientPalette(ambient)
					h.syncNowPlaying(pb)
				}
			})
		}()
	}
}

func (h *audioHost) storeCover(ref string, entry *cachedCover) {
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
		h.playbackPin = ""
		if h.lastNP.hasTrack {
			mygo.NowPlaying.Clear()
			h.lastNP = nowPlayingState{}
		}
		return
	}
	cur := *pb.Current
	h.playbackPin = cur.CoverRef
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
