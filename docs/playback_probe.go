//go:build ignore

// Measure-Playback.ps1 adds this file to a temporary Windows build only.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"strconv"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"golang.org/x/sys/windows"
	"musicforev/internal/domain"
	"musicforev/internal/player"
	"musicforev/internal/store"
)

func playbackProbe(h *audioHost, paths store.Paths) {
	defer mygo.App.Quit()
	if !paths.Portable {
		panic("playback probe requires an isolated portable profile")
	}
	out, err := os.Create(filepath.Join(paths.DataDir, "playback.csv"))
	if err != nil {
		panic(err)
	}
	defer out.Close()
	fmt.Fprintln(out, "phase,heapMiB,liveMiB,totalAllocMiB,goThreads,gc,forcedGC,goroutines,opened,closed,rate,types")
	if err := measurePlayback(h, out, paths.DataDir); err != nil {
		fmt.Fprintln(out, "FAIL:", err)
		return
	}
	fmt.Fprintln(out, "PASS")
}

func measurePlayback(h *audioHost, out *os.File, dataDir string) error {
	// MPEG-1 Layer III, 128 kb/s, 44.1 kHz, stereo. Zero side information
	// and payload give silent audio without disabling manual fade-out.
	frame := make([]byte, 417)
	copy(frame, "\xff\xfb\x90\x00")
	data := bytes.Repeat(frame, 400)
	if len(os.Args) != 6 {
		return fmt.Errorf("expected sampling mode, switch count, handle detail, stop mode and idle mode")
	}
	switches, err := strconv.Atoi(os.Args[2])
	if err != nil || (switches != 100 && switches != 200 && switches != 400) {
		return fmt.Errorf("invalid switch count: %s", os.Args[2])
	}
	tracks := make([]domain.Track, switches+1)
	dir, err := os.MkdirTemp(dataDir, "silent-")
	if err != nil {
		return err
	}
	for i := range tracks {
		id := fmt.Sprintf("silent-%03d", i)
		path := filepath.Join(dir, id+".mp3")
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
		extra, err := json.Marshal(domain.LocalTrackExtra{Path: path, Folder: dir, Decodable: true})
		if err != nil {
			return err
		}
		tracks[i] = domain.Track{Key: domain.TrackKey("local:" + id), SourceID: "local", ItemID: id, Title: id, Available: true, ExtraJSON: string(extra)}
	}
	collect := os.Args[1] == "gc"
	var handles *handleSnapshot
	if os.Args[3] == "types" {
		handles = new(handleSnapshot)
	}
	stats := []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/sched/threads/total:threads"}}
	sample := func(phase string) {
		if collect {
			runtime.GC()
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		metrics.Read(stats)
		fmt.Fprintf(out, "%s,%.2f,%.2f,%.2f,%d,%d,%d,%d,%d,%d,%d,%s\n", phase,
			float64(m.HeapAlloc)/(1<<20), float64(stats[0].Value.Uint64())/(1<<20), float64(m.TotalAlloc)/(1<<20),
			stats[1].Value.Uint64(), m.NumGC, m.NumForcedGC, runtime.NumGoroutine(), player.ProbeOpened.Load(), player.ProbeClosed.Load(), audio.OutputRate(), handles.summary())
		// Let PowerShell sample the same process before the next action.
		time.Sleep(200 * time.Millisecond)
	}
	dispatch := func(a domain.Action) { h.win.Window.Update(func() { h.ctrl.Dispatch(a) }) }
	time.Sleep(3 * time.Second)
	sample("idle")
	for i, track := range tracks {
		if i == 0 {
			dispatch(domain.Action{Kind: domain.ActionPlayTrackList, Tracks: tracks})
		} else {
			dispatch(domain.Action{Kind: domain.ActionNextTrack})
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			pb := h.ctrl.OverlaySnapshot().Playback
			if pb.LoadError != "" {
				return fmt.Errorf("track %d: %s", i, pb.LoadError)
			}
			if err := audio.Err(); err != nil {
				return fmt.Errorf("track %d: system output unavailable: %w", i, err)
			}
			if pb.Current != nil && pb.Current.Key == track.Key && pb.QueueIndex == i &&
				pb.Status == domain.PlaybackPlaying && pb.PositionMS >= 250 && audio.OutputRate() > 0 &&
				player.ProbeOpened.Load() == int64(i+1) && player.ProbeClosed.Load() == int64(i) {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("track %d timed out: index=%d status=%s position=%d opened=%d closed=%d", i, pb.QueueIndex, pb.Status, pb.PositionMS, player.ProbeOpened.Load(), player.ProbeClosed.Load())
			}
			time.Sleep(20 * time.Millisecond)
		}
		if i%10 == 0 {
			sample(fmt.Sprintf("next-%03d", i))
		}
	}
	if collect {
		if err := playbackHeapProfile(dataDir, "playing"); err != nil {
			return err
		}
	}
	expected := int64(len(tracks))
	dispatch(domain.Action{Kind: domain.ActionStop})
	if os.Args[4] == "resume" {
		// Restart before the delay, then play beyond the original deadline.
		time.Sleep(time.Second)
		if h.ctrl.OverlaySnapshot().Playback.Status != domain.PlaybackStopped || player.ProbeClosed.Load() != expected {
			return fmt.Errorf("not stopped before resume")
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		dispatch(domain.Action{Kind: domain.ActionTogglePlayPause})
		expected++
		time.Sleep(7 * time.Second)
		runtime.ReadMemStats(&after)
		pb := h.ctrl.OverlaySnapshot().Playback
		if pb.Status != domain.PlaybackPlaying || pb.QueueIndex != switches ||
			pb.Current == nil || pb.Current.Key != tracks[switches].Key || pb.PositionMS < 6000 ||
			audio.OutputRate() == 0 || audio.Err() != nil || player.ProbeOpened.Load() != expected ||
			after.NumForcedGC != before.NumForcedGC {
			return fmt.Errorf("resume: status=%s position=%d forcedGC=%d -> %d", pb.Status, pb.PositionMS, before.NumForcedGC, after.NumForcedGC)
		}
		sample("resumed")
		dispatch(domain.Action{Kind: domain.ActionStop})
	}
	// MyGo closes an idle device after five seconds. Keep the queue intact.
	time.Sleep(8 * time.Second)
	pb := h.ctrl.ViewSnapshot().Playback
	if len(pb.Queue) != len(tracks) || pb.QueueIndex != switches || pb.Current == nil || pb.Current.Key != tracks[switches].Key {
		return fmt.Errorf("stop changed the queue: length=%d index=%d", len(pb.Queue), pb.QueueIndex)
	}
	if pb.Status != domain.PlaybackStopped || player.ProbeClosed.Load() != expected || audio.OutputRate() != 0 {
		return fmt.Errorf("stop failed: closed=%d rate=%d", player.ProbeClosed.Load(), audio.OutputRate())
	}
	sample("stopped")
	if collect {
		if err := playbackHeapProfile(dataDir, "stopped"); err != nil {
			return err
		}
	}
	if os.Args[5] == "observe" {
		// Observe native thread/handle retirement without starting another track.
		time.Sleep(30 * time.Second)
		if h.ctrl.OverlaySnapshot().Playback.Status != domain.PlaybackStopped || audio.OutputRate() != 0 || player.ProbeOpened.Load() != expected {
			return fmt.Errorf("playback restarted during idle observation")
		}
		sample("idle-after-stop")
	}
	for _, tr := range tracks {
		if err := os.Remove(filepath.Join(dir, tr.ItemID+".mp3")); err != nil {
			return err
		}
	}
	return nil
}

func playbackHeapProfile(dir, phase string) error {
	f, err := os.Create(filepath.Join(dir, phase+".pprof"))
	if err != nil {
		return err
	}
	defer f.Close()
	return pprof.WriteHeapProfile(f)
}

// Bounded PROCESS_HANDLE_SNAPSHOT_INFORMATION for the probe itself. Only
// query type labels, never object names. Unavailable diagnostics are not zero.
type handleSnapshot struct {
	count, reserved uintptr
	entries         [4096]struct {
		handle, refs, pointers                  uintptr
		access, typeIndex, attributes, reserved uint32
	}
}

var queryObject = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtQueryObject")

func (s *handleSnapshot) summary() string {
	if s == nil {
		return "-"
	}
	var size uint32
	err := windows.NtQueryInformationProcess(windows.CurrentProcess(), windows.ProcessHandleInformation, unsafe.Pointer(s), uint32(unsafe.Sizeof(*s)), &size)
	if err != nil || s.count > uintptr(len(s.entries)) || queryObject.Find() != nil {
		return "unavailable"
	}
	names := make(map[uint32]string)
	counts := make(map[string]int)
	var buf [128]uintptr
	for _, entry := range s.entries[:s.count] {
		name := names[entry.typeIndex]
		if name == "" {
			const objectTypeInformation = 2
			status, _, _ := queryObject.Call(entry.handle, objectTypeInformation, uintptr(unsafe.Pointer(&buf)), unsafe.Sizeof(buf), 0)
			if status != 0 {
				counts["unknown"]++
				continue
			}
			name = (*windows.NTUnicodeString)(unsafe.Pointer(&buf)).String()
			names[entry.typeIndex] = name
		}
		counts[name]++
	}
	return fmt.Sprint(counts)
}
