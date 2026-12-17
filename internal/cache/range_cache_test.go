package cache

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"musicforev/internal/domain"
)

func makePayload(size int) []byte {
	b := make([]byte, size)
	for i := range b {
		b[i] = byte((i*31 + 17) & 0xFF)
	}
	return b
}

func rangeHandler(payload []byte, hits *atomic.Int64, delaySecondChunk time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		rng := r.Header.Get("Range")
		if !strings.HasPrefix(rng, "bytes=") {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
			return
		}
		parts := strings.Split(strings.TrimPrefix(rng, "bytes="), "-")
		start, _ := strconv.Atoi(parts[0])
		end := len(payload) - 1
		if len(parts) > 1 && parts[1] != "" {
			if parsed, err := strconv.Atoi(parts[1]); err == nil && parsed < end {
				end = parsed
			}
		}
		if start > 0 && delaySecondChunk > 0 {
			select {
			case <-time.After(delaySecondChunk):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start : end+1])
	}
}

func TestRangeCacheSeekReuseAndConcurrentReads(t *testing.T) {
	payload := makePayload(10 * 4096)
	var hits atomic.Int64
	srv := httptest.NewServer(rangeHandler(payload, &hits, 0))
	defer srv.Close()

	dir := t.TempDir()
	mgr, err := NewManagerWithChunkSize(dir, 1024*1024, 4096)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	ctx := context.Background()
	st, err := mgr.Open(ctx, FetchRequest{CacheKey: "track-1", URL: srv.URL + "/song.flac?token=secret", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Jump straight to the tail chunk first, then read from start to verify full cache reconstruction.
	if pos, err := st.Seek(-1234, io.SeekEnd); err != nil || pos != int64(len(payload)-1234) {
		t.Fatalf("Seek end = (%d, %v)", pos, err)
	}
	tail := make([]byte, 1234)
	if _, err := io.ReadFull(st, tail); err != nil {
		t.Fatalf("Read tail: %v", err)
	}
	if !bytes.Equal(tail, payload[len(payload)-1234:]) {
		t.Fatal("tail content mismatch")
	}

	if _, err := st.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("Seek start: %v", err)
	}
	got, err := io.ReadAll(st)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("full payload mismatch")
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Reopening across a fresh Manager instance must serve straight from disk with zero HTTP hits.
	mgr2, err := NewManagerWithChunkSize(dir, 1024*1024, 4096)
	if err != nil {
		t.Fatalf("reopen Manager: %v", err)
	}
	hitsBefore := hits.Load()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			s2, err := mgr2.Open(ctx, FetchRequest{CacheKey: "track-1", URL: srv.URL + "/song.flac", HTTPClient: srv.Client()})
			if err != nil {
				t.Errorf("reopen Open: %v", err)
				return
			}
			defer s2.Close()
			data, err := io.ReadAll(s2)
			if err != nil || !bytes.Equal(data, payload) {
				t.Errorf("cached read mismatch: len=%d err=%v", len(data), err)
			}
		})
	}
	wg.Wait()
	if hits.Load() != hitsBefore {
		t.Fatalf("expected 0 HTTP requests on cached reopen, got %d", hits.Load()-hitsBefore)
	}
}

func TestRangeCacheSequential200Fallback(t *testing.T) {
	payload := makePayload(13000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	mgr, err := NewManagerWithChunkSize(t.TempDir(), 1024*1024, 4096)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	st, err := mgr.Open(context.Background(), FetchRequest{CacheKey: "seq-1", URL: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	got, err := io.ReadAll(st)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("sequential fallback mismatch: len=%d err=%v", len(got), err)
	}
	if st.BufferedRatio() != 1 {
		t.Fatalf("expected BufferedRatio=1, got %v", st.BufferedRatio())
	}
}

func TestRangeCacheReplacesStaleIncompleteUnknownLengthEntry(t *testing.T) {
	payload := makePayload(3 * 4096)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.WriteHeader(http.StatusOK)
		if fl, ok := w.(http.Flusher); ok {
			_, _ = w.Write(payload[:4096])
			fl.Flush()
		}
		if n == 1 {
			// Hold first response until client closes mid-stream to simulate interrupted unknown-length ffmpeg stream.
			<-r.Context().Done()
			return
		}
		_, _ = w.Write(payload[4096:])
	}))
	defer srv.Close()

	mgr, err := NewManagerWithChunkSize(t.TempDir(), 1024*1024, 4096)
	if err != nil {
		t.Fatal(err)
	}
	s1, err := mgr.Open(context.Background(), FetchRequest{CacheKey: "ffmpeg-wav-1", URL: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	first := make([]byte, 4096)
	if _, err := io.ReadFull(s1, first); err != nil {
		t.Fatalf("first read: %v", err)
	}
	_ = s1.Close()

	// Reopening the interrupted unknown-length entry must discard the stale partial file and read the full payload.
	s2, err := mgr.Open(context.Background(), FetchRequest{CacheKey: "ffmpeg-wav-1", URL: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	got, err := io.ReadAll(s2)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("reopen full read mismatch: len=%d want=%d err=%v", len(got), len(payload), err)
	}
}

func TestRangeCacheCancelUnblocksReadPromptly(t *testing.T) {
	payload := makePayload(4 * 4096)
	var hits atomic.Int64
	srv := httptest.NewServer(rangeHandler(payload, &hits, 5*time.Second))
	defer srv.Close()

	mgr, err := NewManagerWithChunkSize(t.TempDir(), 1024*1024, 4096)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	st, err := mgr.Open(ctx, FetchRequest{CacheKey: "slow-1", URL: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	if _, err := st.Seek(4096, io.SeekStart); err != nil {
		t.Fatalf("Seek: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		buf := make([]byte, 512)
		_, rerr := st.Read(buf)
		done <- rerr
	}()

	time.Sleep(40 * time.Millisecond)
	cancel()
	select {
	case rerr := <-done:
		if !errors.Is(rerr, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", rerr)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("Read stayed blocked after context cancellation")
	}
}

func TestRangeCacheServesBytesBeforeFullChunkArrives(t *testing.T) {
	payload := makePayload(64 * 1024)
	const chunkSize = 32 * 1024
	firstSent := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
	defer closeRelease()

	var first atomic.Bool
	first.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil {
			http.Error(w, "range required", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		if start == 0 && first.CompareAndSwap(true, false) {
			// Hold the rest of the first chunk until the reader proves it already got bytes.
			_, _ = w.Write(payload[:partialMarkBytes])
			w.(http.Flusher).Flush()
			close(firstSent)
			<-release
			_, _ = w.Write(payload[partialMarkBytes : end+1])
			return
		}
		_, _ = w.Write(payload[start : end+1])
	}))
	defer srv.Close()

	mgr, err := NewManagerWithChunkSize(t.TempDir(), 1024*1024, chunkSize)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	st, err := mgr.Open(context.Background(), FetchRequest{CacheKey: "partial-1", URL: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	select {
	case <-firstSent:
	case <-time.After(2 * time.Second):
		t.Fatal("server never sent the initial partial chunk")
	}

	head := make([]byte, 1024)
	readDone := make(chan error, 1)
	go func() {
		_, rerr := io.ReadFull(st, head)
		readDone <- rerr
	}()
	select {
	case rerr := <-readDone:
		if rerr != nil {
			t.Fatalf("Read head: %v", rerr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Read blocked waiting for a full 32 KiB chunk instead of the available partial bytes")
	}
	if !bytes.Equal(head, payload[:len(head)]) {
		t.Fatal("partial head content mismatch")
	}

	closeRelease()
	rest, err := io.ReadAll(st)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	got := append(append([]byte{}, head...), rest...)
	if !bytes.Equal(got, payload) {
		t.Fatalf("reconstructed payload mismatch: got %d bytes, want %d", len(got), len(payload))
	}
}

func TestRangeCacheLRUEvictionProtectsOpenStreamAndClear(t *testing.T) {
	payload := makePayload(8192)
	var hits atomic.Int64
	srv := httptest.NewServer(rangeHandler(payload, &hits, 0))
	defer srv.Close()

	mgr, err := NewManagerWithChunkSize(t.TempDir(), 16384, 4096)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	ctx := context.Background()

	openAndFill := func(key string) *Stream {
		st, err := mgr.Open(ctx, FetchRequest{CacheKey: key, URL: srv.URL + "/" + key, HTTPClient: srv.Client()})
		if err != nil {
			t.Fatalf("Open %s: %v", key, err)
		}
		if _, err := io.ReadAll(st); err != nil {
			t.Fatalf("ReadAll %s: %v", key, err)
		}
		return st
	}

	s1 := openAndFill("k1") // keep pinned open
	s2 := openAndFill("k2")
	_ = s2.Close()
	s3 := openAndFill("k3")
	_ = s3.Close()

	stats := mgr.Stats()
	if stats.EntryCount != 2 || stats.UsedBytes != 16384 {
		t.Fatalf("expected k2 evicted while open k1 stays, stats=%+v", stats)
	}
	if err := mgr.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if got := mgr.Stats(); got.EntryCount != 1 {
		t.Fatalf("expected active k1 spared by Clear, stats=%+v", got)
	}
	_ = s1.Close()
	if err := mgr.Clear(); err != nil {
		t.Fatalf("Clear after close: %v", err)
	}
	if got := mgr.Stats(); got.EntryCount != 0 || got.UsedBytes != 0 {
		t.Fatalf("expected empty cache, stats=%+v", got)
	}
}

func TestSanitizeURLStripsCredentialsAndQuery(t *testing.T) {
	got := sanitizeURLForLog("https://user:pass@cdn.example.com/a/b.mp3?sig=secret#frag")
	if got != "https://cdn.example.com/a/b.mp3" {
		t.Fatalf("got %q", got)
	}
}

func TestOpenFailureRetryClassification(t *testing.T) {
	for _, code := range []int{403, 404, 503, 504} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		mgr, err := NewManagerWithChunkSize(t.TempDir(), 1024*1024, 4096)
		if err != nil {
			t.Fatal(err)
		}
		_, err = mgr.Open(context.Background(), FetchRequest{CacheKey: "err", URL: srv.URL + "?token=private", HTTPClient: srv.Client()})
		srv.Close()
		var temporary domain.TemporaryStreamError
		if err == nil || errors.As(err, &temporary) != (code >= 500) || strings.Contains(err.Error(), "private") {
			t.Fatal(code, err)
		}
	}
}

// Each worker must survive a truncated probe, pass the prefetch window and
// deliver a short tail without mixing bytes with the other active track.
func TestRangeWorkerRetryAndTail(t *testing.T) {
	mgr, err := NewManager(t.TempDir(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []byte{1, 2} {
		t.Run(strconv.Itoa(int(id)), func(t *testing.T) {
			t.Parallel()
			const size = int(DefaultChunkSize)
			payload := make([]byte, (prefetchAheadChunks+3)*size+137)
			for i := range payload {
				payload[i] = byte(i/size) + id*64 + byte(i%251)
			}
			var hits atomic.Int64
			serve := rangeHandler(payload, &hits, 0)
			var truncated atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if truncated.CompareAndSwap(false, true) {
					w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", size-1, len(payload)))
					w.Header().Set("Content-Length", strconv.Itoa(size))
					w.WriteHeader(http.StatusPartialContent)
					_, _ = w.Write(payload[:partialMarkBytes+7])
					return
				}
				serve(w, r)
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			st, err := mgr.Open(ctx, FetchRequest{CacheKey: t.Name(), URL: srv.URL, HTTPClient: srv.Client()})
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			got, err := io.ReadAll(st)
			if err != nil || !bytes.Equal(got, payload) || hits.Load() != int64(len(payload)/size+1) {
				t.Fatalf("read=%d, requests after probe=%d, err=%v", len(got), hits.Load(), err)
			}
		})
	}
}

func TestRangeCloseInterruptsProbe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 0-4095/4096")
		w.Header().Set("Content-Length", "4096")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte{1})
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	mgr, err := NewManager(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	st, err := mgr.Open(ctx, FetchRequest{URL: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := io.ReadFull(st, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil || ctx.Err() != nil {
		t.Fatalf("Close did not independently stop probe: %v, ctx=%v", err, ctx.Err())
	}
}

// Replay a cold track through the real HTTP client, worker, and disk cache.
func BenchmarkColdRange4MiB(b *testing.B) {
	payload := makePayload(4 << 20)
	var hits atomic.Int64
	srv := httptest.NewServer(rangeHandler(payload, &hits, 0))
	defer srv.Close()
	mgr, err := NewManager(b.TempDir(), 8<<20)
	if err != nil {
		b.Fatal(err)
	}
	req := FetchRequest{CacheKey: "cold", URL: srv.URL, HTTPClient: srv.Client()}
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	for b.Loop() {
		hits.Store(0)
		st, err := mgr.Open(b.Context(), req)
		if err != nil {
			b.Fatal(err)
		}
		n, err := io.Copy(io.Discard, st)
		st.Close()
		if err != nil || n != int64(len(payload)) || hits.Load() != n/DefaultChunkSize {
			b.Fatalf("read=%d, requests=%d, err=%v", n, hits.Load(), err)
		}
		if err := mgr.Clear(); err != nil {
			b.Fatal(err)
		}
	}
}
