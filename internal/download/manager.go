// Package download owns the offline song queue, file naming and atomic writes.
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

const (
	copyBufferSize    = 256 * 1024
	progressInterval  = 150 * time.Millisecond
	storeWriteTimeout = 5 * time.Second
	maxFileBaseRunes  = 120
)

// Store is the persistence surface required by the download manager.
type Store interface {
	UpsertDownload(ctx context.Context, rec domain.DownloadRecord) error
	UpdateDownloadStatus(ctx context.Context, key domain.TrackKey, status domain.DownloadStatus, downloaded, total int64, errMsg string) error
	ListDownloads(ctx context.Context) ([]domain.DownloadRecord, error)
	DeleteDownload(ctx context.Context, key domain.TrackKey) error
}

// StreamOpener resolves a track to a stream without requiring a source ID.
type StreamOpener interface {
	OpenStream(ctx context.Context, track domain.Track) (*source.StreamHandle, error)
}

// Options configures a Manager.
type Options struct {
	Store   Store
	Opener  StreamOpener
	Dir     func() string
	Quality func() domain.StreamQuality
	// OnRecords is invoked from the worker goroutine; implementations must post
	// to the UI thread themselves.
	OnRecords func([]domain.DownloadRecord)
}

// Manager runs a single-concurrency download queue.
type Manager struct {
	opts Options

	mu           sync.Mutex
	records      map[domain.TrackKey]domain.DownloadRecord
	pending      []domain.TrackKey
	userCanceled bool
	queue        []domain.Track
	activeKey    domain.TrackKey
	cancel       context.CancelFunc
	lastPost     time.Time
	closed       bool

	wake    chan struct{}
	closeCh chan struct{}
	wg      sync.WaitGroup
}

// New creates a manager and starts its worker. Call Load before enqueueing.
func New(opts Options) *Manager {
	m := &Manager{
		opts:    opts,
		records: map[domain.TrackKey]domain.DownloadRecord{},
		wake:    make(chan struct{}, 1),
		closeCh: make(chan struct{}),
	}
	m.wg.Add(1)
	go m.worker()
	return m
}

// Load restores persisted records, deferring interrupted jobs until sources are ready.
func (m *Manager) Load(ctx context.Context) error {
	if m.opts.Store == nil {
		return nil
	}
	records, err := m.opts.Store.ListDownloads(ctx)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, rec := range records {
		if rec.IsActive() || (rec.Status == domain.DownloadFailed && rec.Downloaded > 0 && strings.HasSuffix(rec.FilePath, ".part")) {
			rec.Status = domain.DownloadQueued
			rec.Error = ""
			m.mu.Lock()
			m.pending = append(m.pending, rec.TrackKey)
			m.mu.Unlock()
		} else if rec.Status == domain.DownloadCompleted {
			info, statErr := os.Stat(rec.FilePath)
			if statErr != nil || info.IsDir() {
				rec.Status = domain.DownloadFailed
				rec.Error = "下载文件已不存在，可重新下载"
				rec.UpdatedAt = now
				_ = m.storeUpsert(rec)
			} else {
				rec.FileSize = info.Size()
			}
		}
		m.mu.Lock()
		m.records[rec.TrackKey] = rec
		m.mu.Unlock()
	}
	m.post(true)
	return nil
}

// ResumePending releases restored jobs once, after plugin registration.
func (m *Manager) ResumePending() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || len(m.pending) == 0 {
		return
	}
	for _, k := range m.pending {
		if r, ok := m.records[k]; ok && r.Status == domain.DownloadQueued {
			m.queue = append(m.queue, recordTrack(r))
		}
	}
	m.pending = nil
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Enqueue adds tracks to the queue, skipping local files, duplicates and completed
// downloads, and returns how many tracks were actually queued.
func (m *Manager) Enqueue(_ context.Context, tracks []domain.Track) int {
	now := time.Now().Unix()
	var queued []domain.DownloadRecord
	var pending []domain.Track
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return 0
	}
	seen := make(map[domain.TrackKey]bool, len(tracks))
	for _, track := range tracks {
		if track.Key == "" || track.SourceID == "" || track.SourceID == "local" {
			continue
		}
		if seen[track.Key] {
			continue
		}
		seen[track.Key] = true
		if existing, ok := m.records[track.Key]; ok {
			if existing.IsActive() {
				continue
			}
			if existing.Status == domain.DownloadCompleted {
				if info, err := os.Stat(existing.FilePath); err == nil && !info.IsDir() {
					continue
				}
			}
		}
		quality := domain.DefaultStreamQuality
		if m.opts.Quality != nil {
			if q := m.opts.Quality(); q.Valid() {
				quality = q
			}
		}
		rec := domain.DownloadRecord{
			TrackKey:   track.Key,
			SourceID:   track.SourceID,
			ItemID:     track.ItemID,
			Title:      track.Title,
			Artist:     track.Artist,
			Album:      track.Album,
			DurationMS: track.DurationMS,
			Quality:    quality,
			Status:     domain.DownloadQueued,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		if old := m.records[track.Key]; old.Status == domain.DownloadFailed && strings.HasSuffix(old.FilePath, ".part") {
			rec.FilePath, rec.Downloaded, rec.Total = old.FilePath, old.Downloaded, old.Total
			if old.Quality.Valid() {
				rec.Quality = old.Quality
			}
		}
		m.records[track.Key] = rec
		queued = append(queued, rec)
		pending = append(pending, track)
	}
	m.mu.Unlock()

	// Persist queued rows before the worker can observe them, otherwise a fast
	// start transition could be overwritten by the queued upsert.
	for _, rec := range queued {
		_ = m.storeUpsert(rec)
	}

	m.mu.Lock()
	if !m.closed {
		kept := pending[:0]
		for _, track := range pending {
			if _, ok := m.records[track.Key]; ok {
				kept = append(kept, track)
			}
		}
		m.queue = append(m.queue, kept...)
	}
	m.mu.Unlock()

	m.post(true)
	if len(queued) > 0 {
		select {
		case m.wake <- struct{}{}:
		default:
		}
	}
	return len(queued)
}

// Cancel drops a queued job or interrupts the active one.
func (m *Manager) Cancel(key domain.TrackKey) {
	if key == "" {
		return
	}
	m.mu.Lock()
	if m.activeKey == key && m.records[key].IsActive() {
		m.userCanceled = true
		cancel := m.cancel
		m.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return
	}
	rec, ok := m.records[key]
	delete(m.records, key)
	m.pending = slices.DeleteFunc(m.pending, func(k domain.TrackKey) bool { return k == key })
	m.queue = slices.DeleteFunc(m.queue, func(track domain.Track) bool { return track.Key == key })
	m.mu.Unlock()
	if ok {
		m.discardPart(rec)
		_ = m.storeDelete(key)
	}
	m.post(true)
}

// Retry re-queues a failed record using its persisted metadata.
func (m *Manager) Retry(key domain.TrackKey) {
	m.mu.Lock()
	rec, ok := m.records[key]
	m.mu.Unlock()
	if !ok || rec.Status != domain.DownloadFailed {
		return
	}
	m.Enqueue(context.Background(), []domain.Track{recordTrack(rec)})
}

// Records returns a sorted snapshot of every record.
func (m *Manager) Records() []domain.DownloadRecord {
	m.mu.Lock()
	out := m.snapshotLocked()
	m.mu.Unlock()
	return out
}

// LocalFile returns a completed download path for offline playback when the file exists.
func (m *Manager) LocalFile(key domain.TrackKey) (string, bool) {
	m.mu.Lock()
	rec, ok := m.records[key]
	m.mu.Unlock()
	if !ok || rec.Status != domain.DownloadCompleted || rec.FilePath == "" {
		return "", false
	}
	info, err := os.Stat(rec.FilePath)
	if err != nil || info.IsDir() {
		return "", false
	}
	return rec.FilePath, true
}

// Close stops the worker, cancels the active job and clears the queue.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	cancel := m.cancel
	m.queue = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	close(m.closeCh)
	m.wg.Wait()
}

func (m *Manager) worker() {
	defer m.wg.Done()
	for {
		select {
		case <-m.closeCh:
			return
		case <-m.wake:
		}
		for {
			track, ctx, ok := m.next()
			if !ok {
				break
			}
			m.run(ctx, track)
		}
	}
}

func (m *Manager) next() (domain.Track, context.Context, bool) {
	m.mu.Lock()
	if m.closed || len(m.queue) == 0 {
		m.mu.Unlock()
		return domain.Track{}, nil, false
	}
	track := m.queue[0]
	m.queue = m.queue[1:]
	ctx, cancel := context.WithCancel(context.Background())
	m.userCanceled = false
	m.activeKey = track.Key
	m.cancel = cancel
	if rec, ok := m.records[track.Key]; ok {
		rec.Status = domain.DownloadDownloading
		rec.Error = ""
		rec.UpdatedAt = time.Now().Unix()
		m.records[track.Key] = rec
	}
	m.mu.Unlock()
	m.post(true)
	return track, ctx, true
}

func (m *Manager) run(ctx context.Context, track domain.Track) {
	defer func() {
		m.mu.Lock()
		if m.activeKey == track.Key {
			m.cancel()
			m.activeKey = ""
			m.cancel = nil
		}
		m.mu.Unlock()
	}()

	dir := ""
	if m.opts.Dir != nil {
		dir = strings.TrimSpace(m.opts.Dir())
	}
	if dir == "" {
		m.failOrCancel(track, "下载目录未配置")
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.failOrCancel(track, "无法创建下载目录："+err.Error())
		return
	}
	if m.opts.Opener == nil {
		m.failOrCancel(track, "在线音源未就绪")
		return
	}
	if q, ok := m.requestedQuality(track.Key); ok {
		ctx = source.WithQuality(ctx, q)
	}
	handle, err := m.opts.Opener.OpenStream(ctx, track)
	if err != nil {
		_ = handle.Close()
		m.failOrCancel(track, "无法获取音频流："+err.Error())
		return
	}
	defer handle.Close()
	if handle == nil || handle.Reader == nil {
		m.failOrCancel(track, "音源未提供音频数据")
		return
	}

	total := handle.ContentSize
	ext := normalizeExtension(handle.FormatHint)
	name := BuildFileName(track.Artist, track.Title, ext)

	m.mu.Lock()
	old := m.records[track.Key]
	m.mu.Unlock()
	file, written, err := openPart(dir, ext, old, handle.Reader, total)
	if err != nil {
		m.failOrCancel(track, "无法准备续传文件："+err.Error())
		return
	}
	part := file.Name()
	cleanup := func() { _ = file.Close() }
	// Store the path before copying; the actual length on disk wins after a crash.
	m.mu.Lock()
	rec, hasRec := m.records[track.Key]
	if hasRec {
		rec.Status = domain.DownloadDownloading
		rec.FilePath = part
		rec.Downloaded = written
		rec.Total = total
		rec.UpdatedAt = time.Now().Unix()
		m.records[track.Key] = rec
	}
	m.mu.Unlock()
	if hasRec {
		_ = m.storeUpsert(rec)
	}

	buf := make([]byte, copyBufferSize)

	for {
		if err := ctx.Err(); err != nil {
			cleanup()
			m.failOrCancel(track, "下载中断")
			return
		}
		n, readErr := handle.Reader.Read(buf)
		if n > 0 {
			if total > 0 && int64(n) > total-written {
				cleanup()
				m.failOrCancel(track, "音频长度超出预期，可重试下载")
				return
			}
			if _, err := file.Write(buf[:n]); err != nil {
				cleanup()
				m.failOrCancel(track, "写入下载文件失败："+err.Error())
				return
			}
			written += int64(n)
			m.updateProgress(track.Key, written, total)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			cleanup()
			m.failOrCancel(track, "下载中断："+readErr.Error())
			return
		}
	}
	if written == 0 || (total > 0 && written != total) {
		cleanup()
		m.failOrCancel(track, "音频长度不符，可重试下载")
		return
	}
	if err := file.Sync(); err != nil {
		cleanup()
		m.failOrCancel(track, "写入下载文件失败："+err.Error())
		return
	}
	if err := file.Close(); err != nil {
		m.failOrCancel(track, "写入下载文件失败："+err.Error())
		return
	}
	if ctx.Err() != nil {
		m.failOrCancel(track, "下载中断")
		return
	}
	dest, err := uniquePath(dir, name)
	if err != nil {
		m.failOrCancel(track, err.Error())
		return
	}
	if err := os.Rename(part, dest); err != nil {
		m.failOrCancel(track, "保存下载文件失败："+err.Error())
		return
	}
	m.mu.Lock()
	rec = m.records[track.Key]
	rec.Status = domain.DownloadCompleted
	rec.FilePath = dest
	rec.FileSize, rec.Downloaded, rec.Total = written, written, written
	rec.UpdatedAt = time.Now().Unix()
	m.records[track.Key] = rec
	m.mu.Unlock()
	_ = m.storeUpsert(rec)
	m.post(true)
}

func (m *Manager) requestedQuality(key domain.TrackKey) (domain.StreamQuality, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.records[key]
	if !ok || !rec.Quality.Valid() {
		return "", false
	}
	return rec.Quality, true
}

func (m *Manager) updateProgress(key domain.TrackKey, written, total int64) {
	m.mu.Lock()
	rec, ok := m.records[key]
	if !ok {
		m.mu.Unlock()
		return
	}
	rec.Downloaded = written
	rec.Total = total
	rec.UpdatedAt = time.Now().Unix()
	m.records[key] = rec
	m.mu.Unlock()
	m.post(false)
}

func (m *Manager) failOrCancel(track domain.Track, message string) {
	m.mu.Lock()
	rec, ok := m.records[track.Key]
	canceled := m.userCanceled
	if canceled {
		delete(m.records, track.Key)
	} else if ok {
		rec.Status = domain.DownloadFailed
		rec.Error = truncateMessage(message)
		if m.closed {
			rec.Status = domain.DownloadQueued
			rec.Error = ""
		}
		rec.UpdatedAt = time.Now().Unix()
		m.records[track.Key] = rec
	}
	m.mu.Unlock()
	if canceled {
		m.discardPart(rec)
		_ = m.storeDelete(track.Key)
	} else if ok {
		_ = m.storeUpsert(rec)
	}
	m.post(true)
}

func (m *Manager) snapshotLocked() []domain.DownloadRecord {
	out := make([]domain.DownloadRecord, 0, len(m.records))
	for _, rec := range m.records {
		out = append(out, rec)
	}
	domain.SortDownloadRecords(out)
	return out
}

func (m *Manager) post(force bool) {
	if m.opts.OnRecords == nil {
		return
	}
	m.mu.Lock()
	now := time.Now()
	if !force && now.Sub(m.lastPost) < progressInterval {
		m.mu.Unlock()
		return
	}
	m.lastPost = now
	records := m.snapshotLocked()
	m.mu.Unlock()
	m.opts.OnRecords(records)
}

func (m *Manager) storeUpsert(rec domain.DownloadRecord) error {
	if m.opts.Store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeWriteTimeout)
	defer cancel()
	return m.opts.Store.UpsertDownload(ctx, rec)
}

func (m *Manager) storeDelete(key domain.TrackKey) error {
	if m.opts.Store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeWriteTimeout)
	defer cancel()
	return m.opts.Store.DeleteDownload(ctx, key)
}

func recordTrack(rec domain.DownloadRecord) domain.Track {
	return domain.Track{
		Key:        rec.TrackKey,
		SourceID:   rec.SourceID,
		ItemID:     rec.ItemID,
		Title:      rec.Title,
		Artist:     rec.Artist,
		Album:      rec.Album,
		DurationMS: rec.DurationMS,
	}
}

// BuildFileName produces the visible base name plus normalized extension.
func BuildFileName(artist, title, ext string) string {
	base := strings.TrimSpace(title)
	if base == "" {
		base = "track"
	}
	if artist = strings.TrimSpace(artist); artist != "" {
		base = artist + " - " + base
	}
	base = sanitizeFileComponent(base)
	if base == "" {
		base = "track"
	}
	return base + normalizeExtension(ext)
}

func normalizeExtension(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	ext = strings.TrimPrefix(ext, ".")
	var b strings.Builder
	for _, r := range ext {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	clean := b.String()
	if clean == "" || len(clean) > 5 {
		return ".mp3"
	}
	return "." + clean
}

func sanitizeFileComponent(s string) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return ' '
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, " .")
	for utf8.RuneCountInString(s) > maxFileBaseRunes {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	s = strings.Trim(s, " .")
	if s == "" {
		return ""
	}
	if isReservedWindowsName(s) {
		s = "_" + s
	}
	return s
}

func isReservedWindowsName(name string) bool {
	upper := strings.ToUpper(strings.TrimSuffix(name, filepath.Ext(name)))
	switch upper {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(upper) == 4 {
		switch upper[:3] {
		case "COM", "LPT":
			return upper[3] >= '1' && upper[3] <= '9'
		}
	}
	return false
}

func uniquePath(dir, name string) (string, error) {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	ext := filepath.Ext(name)
	for i := 1; i <= 999; i++ {
		candidateName := name
		if i > 1 {
			candidateName = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		candidate := filepath.Join(dir, candidateName)
		if err := ensureWithinRoot(dir, candidate); err != nil {
			return "", err
		}
		if _, err := os.Stat(candidate); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return candidate, nil
			}
			return "", fmt.Errorf("无法检查下载目录：%w", err)
		}
	}
	return "", errors.New("同名文件过多，无法保存下载")
}

func ensureWithinRoot(root, target string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return errors.New("下载路径超出下载目录")
	}
	return nil
}

func truncateMessage(msg string) string {
	msg = strings.TrimSpace(msg)
	const limit = 240
	if utf8.RuneCountInString(msg) <= limit {
		return msg
	}
	runes := []rune(msg)
	return string(runes[:limit]) + "…"
}
