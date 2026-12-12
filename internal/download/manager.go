// Package download owns the offline song queue, file naming and atomic writes.
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

	mu        sync.Mutex
	records   map[domain.TrackKey]domain.DownloadRecord
	queue     []domain.Track
	activeKey domain.TrackKey
	cancel    context.CancelFunc
	lastPost  time.Time
	closed    bool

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

// Load restores persisted records, fails interrupted jobs and drops stale part files.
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
		if rec.IsActive() {
			if strings.HasSuffix(strings.ToLower(rec.FilePath), ".part") {
				_ = os.Remove(rec.FilePath)
			}
			rec.Status = domain.DownloadFailed
			rec.Error = "上次下载被中断，可重新下载"
			rec.FilePath = ""
			rec.Downloaded = 0
			rec.UpdatedAt = now
			_ = m.storeUpsert(rec)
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
	if m.activeKey == key {
		cancel := m.cancel
		m.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return
	}
	removed := false
	if _, ok := m.records[key]; ok {
		delete(m.records, key)
		removed = true
	}
	if len(m.queue) > 0 {
		kept := m.queue[:0]
		for _, track := range m.queue {
			if track.Key == key {
				removed = true
				continue
			}
			kept = append(kept, track)
		}
		m.queue = kept
	}
	m.mu.Unlock()
	if removed {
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
	m.activeKey = track.Key
	m.cancel = cancel
	if rec, ok := m.records[track.Key]; ok {
		rec.Status = domain.DownloadDownloading
		rec.Error = ""
		rec.Downloaded = 0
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
			m.activeKey = ""
			m.cancel = nil
		}
		m.mu.Unlock()
	}()

	finish := func(status domain.DownloadStatus, errMsg, finalPath string, size, total int64) {
		m.mu.Lock()
		rec, ok := m.records[track.Key]
		if ok {
			rec.Status = status
			rec.Error = errMsg
			rec.FilePath = finalPath
			rec.FileSize = size
			rec.Downloaded = size
			if total > 0 {
				rec.Total = total
			} else if size > 0 {
				rec.Total = size
			}
			rec.UpdatedAt = time.Now().Unix()
			m.records[track.Key] = rec
		}
		m.mu.Unlock()
		if ok {
			_ = m.storeUpsert(rec)
		}
		m.post(true)
	}

	dir := ""
	if m.opts.Dir != nil {
		dir = strings.TrimSpace(m.opts.Dir())
	}
	if dir == "" {
		finish(domain.DownloadFailed, "下载目录未配置", "", 0, 0)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		finish(domain.DownloadFailed, "无法创建下载目录："+err.Error(), "", 0, 0)
		return
	}
	if m.opts.Opener == nil {
		finish(domain.DownloadFailed, "在线音源未就绪", "", 0, 0)
		return
	}
	if q, ok := m.requestedQuality(track.Key); ok {
		ctx = source.WithQuality(ctx, q)
	}
	handle, err := m.opts.Opener.OpenStream(ctx, track)
	if err != nil {
		m.failOrCancel(ctx, track, "无法获取音频流："+err.Error())
		return
	}
	defer handle.Close()

	total := handle.ContentSize
	ext := normalizeExtension(handle.FormatHint)
	name := BuildFileName(track.Artist, track.Title, ext)
	dest, err := uniquePath(dir, name)
	if err != nil {
		finish(domain.DownloadFailed, err.Error(), "", 0, 0)
		return
	}
	part := dest + ".part"
	file, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		finish(domain.DownloadFailed, "无法写入下载文件："+err.Error(), "", 0, 0)
		return
	}
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(part)
	}

	// Persist the part path so a crash cleanup can find it on the next start.
	m.mu.Lock()
	rec, hasRec := m.records[track.Key]
	if hasRec {
		rec.Status = domain.DownloadDownloading
		rec.FilePath = part
		rec.Total = total
		rec.UpdatedAt = time.Now().Unix()
		m.records[track.Key] = rec
	}
	m.mu.Unlock()
	if hasRec {
		_ = m.storeUpsert(rec)
	}

	buf := make([]byte, copyBufferSize)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			cleanup()
			m.cancelRecord(track.Key, part)
			return
		}
		n, readErr := handle.Reader.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				cleanup()
				m.failOrCancel(ctx, track, "写入下载文件失败："+err.Error())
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
			m.failOrCancel(ctx, track, "下载中断："+readErr.Error())
			return
		}
	}
	if err := file.Sync(); err != nil {
		cleanup()
		m.failOrCancel(ctx, track, "写入下载文件失败："+err.Error())
		return
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(part)
		m.failOrCancel(ctx, track, "写入下载文件失败："+err.Error())
		return
	}
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(part)
		m.failOrCancel(ctx, track, "保存下载文件失败："+err.Error())
		return
	}
	finish(domain.DownloadCompleted, "", dest, written, total)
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

func (m *Manager) cancelRecord(key domain.TrackKey, part string) {
	if part != "" {
		_ = os.Remove(part)
	}
	m.mu.Lock()
	delete(m.records, key)
	m.mu.Unlock()
	_ = m.storeDelete(key)
	m.post(true)
}

func (m *Manager) failOrCancel(ctx context.Context, track domain.Track, message string) {
	if ctx.Err() != nil {
		m.cancelRecord(track.Key, "")
		return
	}
	m.mu.Lock()
	rec, ok := m.records[track.Key]
	if ok {
		rec.Status = domain.DownloadFailed
		rec.Error = truncateMessage(message)
		rec.Downloaded = 0
		if strings.HasSuffix(strings.ToLower(rec.FilePath), ".part") {
			rec.FilePath = ""
		}
		rec.UpdatedAt = time.Now().Unix()
		m.records[track.Key] = rec
	}
	m.mu.Unlock()
	if ok {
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
