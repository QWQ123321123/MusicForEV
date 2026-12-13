package download

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

type fakeStore struct {
	mu      sync.Mutex
	records map[domain.TrackKey]domain.DownloadRecord
}

func newFakeStore() *fakeStore {
	return &fakeStore{records: map[domain.TrackKey]domain.DownloadRecord{}}
}

func (s *fakeStore) UpsertDownload(_ context.Context, rec domain.DownloadRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[rec.TrackKey] = rec
	return nil
}

func (s *fakeStore) UpdateDownloadStatus(_ context.Context, key domain.TrackKey, status domain.DownloadStatus, downloaded, total int64, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[key]
	if !ok {
		return nil
	}
	rec.Status = status
	rec.Downloaded = downloaded
	rec.Total = total
	rec.Error = errMsg
	s.records[key] = rec
	return nil
}

func (s *fakeStore) ListDownloads(_ context.Context) ([]domain.DownloadRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.DownloadRecord, 0, len(s.records))
	for _, rec := range s.records {
		out = append(out, rec)
	}
	return out, nil
}

func (s *fakeStore) DeleteDownload(_ context.Context, key domain.TrackKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.records, key)
	return nil
}

func (s *fakeStore) get(key domain.TrackKey) (domain.DownloadRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[key]
	return rec, ok
}

func (s *fakeStore) put(rec domain.DownloadRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[rec.TrackKey] = rec
}

type fakeOpener struct {
	open func(ctx context.Context, track domain.Track) (*source.StreamHandle, error)
}

func (o *fakeOpener) OpenStream(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
	return o.open(ctx, track)
}

var testTrack = domain.Track{
	Key:        "plug:1",
	SourceID:   "plug",
	ItemID:     "1",
	Title:      "Song/One",
	Artist:     "Aoi",
	Album:      "Quiet",
	DurationMS: 180_000,
}

func waitForRecord(t *testing.T, st *fakeStore, key domain.TrackKey, want domain.DownloadStatus) domain.DownloadRecord {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if rec, ok := st.get(key); ok && rec.Status == want {
			return rec
		}
		time.Sleep(10 * time.Millisecond)
	}
	rec, _ := st.get(key)
	t.Fatalf("download %q status = %q, want %q (record %+v)", key, rec.Status, want, rec)
	return domain.DownloadRecord{}
}

func TestBuildFileNameSanitizesAndNormalizesExtension(t *testing.T) {
	got := BuildFileName(`A/B:C*?"<>|`, `  hello.  `, ".flac")
	if strings.ContainsAny(got, `<>:"/\|?*`) {
		t.Fatalf("filename kept invalid characters: %q", got)
	}
	if !strings.HasSuffix(got, ".flac") {
		t.Fatalf("filename lost extension: %q", got)
	}
	if strings.HasPrefix(got, ".") || strings.Contains(got, "  ") {
		t.Fatalf("filename not normalized: %q", got)
	}

	if got := BuildFileName("Aoi", "Track", "mp3"); !strings.HasSuffix(got, ".mp3") {
		t.Fatalf("bare extension not normalized: %q", got)
	}
	if got := BuildFileName("", "", "not-a-real-extension"); !strings.HasSuffix(got, ".mp3") {
		t.Fatalf("fallback extension missing: %q", got)
	}
}

func TestManagerDownloadsInOrderAndDeduplicates(t *testing.T) {
	dir := t.TempDir()
	st := newFakeStore()
	content := []byte("0123456789abcdef")
	opener := &fakeOpener{open: func(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
		return &source.StreamHandle{
			Reader:        bytes.NewReader(content),
			Closer:        io.NopCloser(bytes.NewReader(nil)),
			BufferedRatio: func() float64 { return 1 },
			FormatHint:    "mp3",
			ContentSize:   int64(len(content)),
		}, nil
	}}
	m := New(Options{
		Store:   st,
		Opener:  opener,
		Dir:     func() string { return dir },
		Quality: func() domain.StreamQuality { return domain.StreamQualityLossless },
	})
	defer m.Close()

	if added := m.Enqueue(context.Background(), []domain.Track{testTrack}); added != 1 {
		t.Fatalf("Enqueue added = %d, want 1", added)
	}
	if added := m.Enqueue(context.Background(), []domain.Track{testTrack}); added != 0 {
		t.Fatalf("duplicate Enqueue added = %d, want 0", added)
	}

	rec := waitForRecord(t, st, testTrack.Key, domain.DownloadCompleted)
	if rec.FilePath == "" {
		t.Fatal("completed record has no file path")
	}
	if !strings.HasPrefix(filepath.Base(rec.FilePath), "Aoi - Song One") {
		t.Fatalf("unexpected file name %q", rec.FilePath)
	}
	data, err := os.ReadFile(rec.FilePath)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if !bytes.Equal(data, content) {
		t.Fatalf("downloaded bytes = %q, want %q", data, content)
	}
	if rec.Quality != domain.StreamQualityLossless {
		t.Fatalf("requested quality = %q, want lossless", rec.Quality)
	}
	if path, ok := m.LocalFile(testTrack.Key); !ok || path != rec.FilePath {
		t.Fatalf("LocalFile = (%q, %v), want %q, true", path, ok, rec.FilePath)
	}

	// A missing completed file must not block a fresh enqueue.
	if err := os.Remove(rec.FilePath); err != nil {
		t.Fatalf("remove downloaded file: %v", err)
	}
	if added := m.Enqueue(context.Background(), []domain.Track{testTrack}); added != 1 {
		t.Fatalf("re-download Enqueue added = %d, want 1", added)
	}
	waitForRecord(t, st, testTrack.Key, domain.DownloadCompleted)
}

func TestManagerCancelQueuedJobDeletesRecord(t *testing.T) {
	dir := t.TempDir()
	st := newFakeStore()
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	trackA := testTrack
	trackA.Key = "plug:a"
	trackB := testTrack
	trackB.Key = "plug:b"
	trackB.Title = "Second"

	opener := &fakeOpener{open: func(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
		if track.Key == trackA.Key {
			select {
			case started <- struct{}{}:
			default:
			}
			<-release
		}
		return &source.StreamHandle{
			Reader:        bytes.NewReader([]byte("data")),
			Closer:        io.NopCloser(bytes.NewReader(nil)),
			BufferedRatio: func() float64 { return 1 },
			FormatHint:    "mp3",
			ContentSize:   4,
		}, nil
	}}
	m := New(Options{Store: st, Opener: opener, Dir: func() string { return dir }})
	defer func() {
		close(release)
		m.Close()
	}()

	m.Enqueue(context.Background(), []domain.Track{trackA, trackB})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first download never started")
	}
	m.Cancel(trackB.Key)
	if _, ok := st.get(trackB.Key); ok {
		t.Fatal("cancelled queued record still persisted")
	}
	release <- struct{}{}
	waitForRecord(t, st, trackA.Key, domain.DownloadCompleted)
}

type countedReader struct {
	*bytes.Reader
	read int
}

func (r *countedReader) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	r.read += n
	return n, err
}

func TestResumeAfterShortRead(t *testing.T) {
	for _, mode := range []string{"resume", "changed", "cancel", "retry"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			st := newFakeStore()
			data := bytes.Repeat([]byte("abcd"), 10000)
			reader := &countedReader{Reader: bytes.NewReader(data)}
			calls := 0
			opts := Options{Store: st, Dir: func() string { return dir }, Opener: &fakeOpener{open: func(context.Context, domain.Track) (*source.StreamHandle, error) {
				calls++
				var r io.ReadSeeker = reader
				if calls == 1 {
					r = bytes.NewReader(data[:30000])
				}
				return &source.StreamHandle{Reader: r, ContentSize: int64(len(data)), FormatHint: "mp3"}, nil
			}}}
			m := New(opts)
			m.Enqueue(context.Background(), []domain.Track{testTrack})
			rec := waitForRecord(t, st, testTrack.Key, domain.DownloadFailed)
			if rec.Downloaded != 30000 || rec.FilePath == "" {
				t.Fatal(rec)
			}
			if mode == "retry" {
				m.Retry(testTrack.Key)
			} else {
				m.Close()
				if mode == "changed" {
					data[0] = 'x'
				}
				m = New(opts)
				if err := m.Load(context.Background()); err != nil {
					t.Fatal(err)
				}
				if mode == "cancel" {
					m.Cancel(testTrack.Key)
					m.ResumePending()
					m.Close()
					if _, err := os.Stat(rec.FilePath); !os.IsNotExist(err) || calls != 1 {
						t.Fatal(err, calls)
					}
					return
				}
				m.ResumePending()
				m.ResumePending()
			}
			defer m.Close()
			done := waitForRecord(t, st, testTrack.Key, domain.DownloadCompleted)
			got, err := os.ReadFile(done.FilePath)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatal("corrupt download", err)
			}
			if mode != "changed" && reader.read >= len(data) {
				t.Fatal("re-downloaded prefix")
			}
		})
	}
}

type interruptedReader struct {
	*bytes.Reader
	ctx     context.Context
	blocked chan struct{}
}

func (r *interruptedReader) Read(buf []byte) (int, error) {
	if r.Len() != 0 {
		return r.Reader.Read(buf)
	}
	close(r.blocked)
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func TestActiveDownloadCloseVersusCancel(t *testing.T) {
	for _, action := range []string{"close", "cancel"} {
		t.Run(action, func(t *testing.T) {
			dir, st := t.TempDir(), newFakeStore()
			blocked := make(chan struct{})
			opts := Options{Store: st, Dir: func() string { return dir }, Opener: &fakeOpener{open: func(ctx context.Context, _ domain.Track) (*source.StreamHandle, error) {
				return &source.StreamHandle{Reader: &interruptedReader{bytes.NewReader([]byte("first")), ctx, blocked}, ContentSize: 10, FormatHint: "mp3"}, nil
			}}}
			m := New(opts)
			defer m.Close()
			m.Enqueue(context.Background(), []domain.Track{testTrack})
			select {
			case <-blocked:
			case <-time.After(3 * time.Second):
				t.Fatal("worker did not reach second read")
			}
			partial := m.Records()[0]
			if action == "cancel" {
				m.Cancel(testTrack.Key)
			}
			m.Close()
			r, ok := st.get(testTrack.Key)
			if action == "cancel" {
				if _, err := os.Stat(partial.FilePath); ok || !os.IsNotExist(err) {
					t.Fatal("canceled download was retained", r, err)
				}
				return
			}
			if !ok || r.Status != domain.DownloadQueued || r.Downloaded != 5 {
				t.Fatal(r)
			}
			if got, err := os.ReadFile(r.FilePath); err != nil || string(got) != "first" {
				t.Fatal(string(got), err)
			}
			opts.Opener = &fakeOpener{open: func(context.Context, domain.Track) (*source.StreamHandle, error) {
				return &source.StreamHandle{Reader: bytes.NewReader([]byte("first-last")), ContentSize: 10, FormatHint: "mp3"}, nil
			}}
			resumed := New(opts)
			defer resumed.Close()
			if err := resumed.Load(context.Background()); err != nil {
				t.Fatal(err)
			}
			resumed.ResumePending()
			done := waitForRecord(t, st, testTrack.Key, domain.DownloadCompleted)
			if got, err := os.ReadFile(done.FilePath); err != nil || string(got) != "first-last" {
				t.Fatal(string(got), err)
			}
		})
	}
}
