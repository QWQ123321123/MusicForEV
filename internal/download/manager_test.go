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

func TestManagerLoadFailsInterruptedAndRemovesPart(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "interrupted.part")
	if err := os.WriteFile(part, []byte("partial"), 0o644); err != nil {
		t.Fatalf("write part file: %v", err)
	}
	st := newFakeStore()
	key := domain.TrackKey("plug:interrupted")
	st.put(domain.DownloadRecord{
		TrackKey: key,
		SourceID: "plug",
		ItemID:   "interrupted",
		Title:    "Interrupted",
		Quality:  domain.StreamQualityHigh,
		Status:   domain.DownloadDownloading,
		FilePath: part,
	})
	m := New(Options{Store: st, Dir: func() string { return dir }})
	defer m.Close()

	if err := m.Load(context.Background()); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	rec, ok := st.get(key)
	if !ok || rec.Status != domain.DownloadFailed {
		t.Fatalf("interrupted record = %+v (ok=%v), want failed", rec, ok)
	}
	if rec.FilePath != "" || rec.Downloaded != 0 {
		t.Fatalf("interrupted record kept part state: %+v", rec)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatalf("part file still exists: %v", err)
	}
}
