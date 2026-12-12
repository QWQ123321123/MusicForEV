package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"musicforev/internal/domain"
)

const (
	// DefaultChunkSize is the fixed 256 KiB disk cache block size.
	DefaultChunkSize int64 = 256 * 1024
	// DefaultMaxEntryBytes caps any single cached remote audio stream at 512 MiB.
	DefaultMaxEntryBytes int64 = 512 * 1024 * 1024
	prefetchAheadChunks        = 2
	indexFileName              = "index.json"
)

var (
	// ErrStreamClosed indicates Read or Seek was called on a closed cache stream.
	ErrStreamClosed = errors.New("cache: stream closed")
	// ErrEntryTooLarge indicates a remote audio resource exceeds the configured byte cap.
	ErrEntryTooLarge = errors.New("cache: remote stream exceeds maximum size")
	// ErrInvalidSeek indicates a seek resolved before offset 0 or past EOF when length is known.
	ErrInvalidSeek = errors.New("cache: invalid seek offset")
	// ErrLengthUnknown indicates SeekEnd was attempted before total length was known.
	ErrLengthUnknown = errors.New("cache: stream length is unknown")
)

// FetchRequest configures opening a cached remote audio resource.
type FetchRequest struct {
	CacheKey   string
	URL        string
	Headers    http.Header
	HTTPClient *http.Client
	MaxBytes   int64
}

type persistedEntry struct {
	KeyHash     string `json:"key_hash"`
	TotalSize   int64  `json:"total_size"`
	ChunkSize   int64  `json:"chunk_size"`
	Chunks      []byte `json:"chunks,omitempty"`
	Complete    bool   `json:"complete"`
	StoredBytes int64  `json:"stored_bytes"`
	LastAccess  int64  `json:"last_access"`
}

type cacheEntry struct {
	meta     persistedEntry
	filePath string
	file     *os.File
	refCount int
	evicted  bool

	mu        sync.Mutex
	notify    chan struct{}
	wantChunk int
	lastErr   error
	workerOn  bool
}

func newCacheEntry(meta persistedEntry, filePath string) *cacheEntry {
	return &cacheEntry{
		meta:     meta,
		filePath: filePath,
		notify:   make(chan struct{}),
	}
}

func (e *cacheEntry) broadcastLocked() {
	close(e.notify)
	e.notify = make(chan struct{})
}

func (e *cacheEntry) hasChunkLocked(idx int) bool {
	if e.meta.Complete {
		return true
	}
	if idx < 0 {
		return false
	}
	byteIdx := idx / 8
	if byteIdx >= len(e.meta.Chunks) {
		return false
	}
	return (e.meta.Chunks[byteIdx] & (1 << uint(idx%8))) != 0
}

func (e *cacheEntry) markChunkLocked(idx int, written int64) {
	if idx < 0 {
		return
	}
	byteIdx := idx / 8
	if byteIdx >= len(e.meta.Chunks) {
		grown := make([]byte, byteIdx+1)
		copy(grown, e.meta.Chunks)
		e.meta.Chunks = grown
	}
	mask := byte(1 << uint(idx%8))
	if e.meta.Chunks[byteIdx]&mask == 0 {
		e.meta.Chunks[byteIdx] |= mask
		e.meta.StoredBytes += written
	}
	if e.meta.TotalSize > 0 {
		totalChunks := int((e.meta.TotalSize + e.meta.ChunkSize - 1) / e.meta.ChunkSize)
		if e.allChunksPresentLocked(totalChunks) {
			e.meta.Complete = true
			e.meta.StoredBytes = e.meta.TotalSize
		}
	}
}

func (e *cacheEntry) allChunksPresentLocked(total int) bool {
	if total <= 0 {
		return false
	}
	fullBytes := total / 8
	if len(e.meta.Chunks) < (total+7)/8 {
		return false
	}
	for i := range fullBytes {
		if e.meta.Chunks[i] != 0xFF {
			return false
		}
	}
	rem := total % 8
	if rem == 0 {
		return true
	}
	mask := byte((1 << uint(rem)) - 1)
	return (e.meta.Chunks[fullBytes] & mask) == mask
}

// Manager maintains chunked HTTP Range cached audio files bounded by an LRU byte cap.
type Manager struct {
	mu        sync.Mutex
	dir       string
	maxBytes  int64
	chunkSize int64
	entries   map[string]*cacheEntry
	clockSeq  int64
}

// NewManager opens (or initializes) an audio cache rooted at dir with maxBytes LRU limit.
func NewManager(dir string, maxBytes int64) (*Manager, error) {
	return NewManagerWithChunkSize(dir, maxBytes, DefaultChunkSize)
}

// NewManagerWithChunkSize constructs a Manager with an explicit chunk size (primarily for tests).
func NewManagerWithChunkSize(dir string, maxBytes, chunkSize int64) (*Manager, error) {
	cleanDir := filepath.Clean(strings.TrimSpace(dir))
	if cleanDir == "" || cleanDir == "." {
		return nil, errors.New("cache: directory is required")
	}
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}
	if maxBytes <= 0 {
		maxBytes = domain.DefaultCacheMaxBytes
	}
	if err := os.MkdirAll(cleanDir, 0o755); err != nil {
		return nil, fmt.Errorf("cache: create directory: %w", err)
	}
	m := &Manager{
		dir:       cleanDir,
		maxBytes:  maxBytes,
		chunkSize: chunkSize,
		entries:   map[string]*cacheEntry{},
	}
	m.loadIndexLocked()
	return m, nil
}

func (m *Manager) nextTimestampLocked() int64 {
	now := time.Now().UnixNano()
	if now <= m.clockSeq {
		now = m.clockSeq + 1
	}
	m.clockSeq = now
	return now
}

func (m *Manager) loadIndexLocked() {
	raw, err := os.ReadFile(filepath.Join(m.dir, indexFileName))
	if err != nil {
		return
	}
	var list []persistedEntry
	if err := json.Unmarshal(raw, &list); err != nil {
		return
	}
	dirty := false
	for _, meta := range list {
		if !isSafeHexHash(meta.KeyHash) || meta.ChunkSize <= 0 {
			dirty = true
			continue
		}
		path := filepath.Join(m.dir, meta.KeyHash+".bin")
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			dirty = true
			continue
		}
		if meta.Complete && meta.TotalSize > 0 && info.Size() < meta.TotalSize {
			meta.Complete = false
			dirty = true
		}
		m.entries[meta.KeyHash] = newCacheEntry(meta, path)
	}
	if dirty {
		_ = m.saveIndexLocked()
	}
}

func (m *Manager) saveIndexLocked() error {
	list := make([]persistedEntry, 0, len(m.entries))
	for _, e := range m.entries {
		if e.evicted {
			continue
		}
		e.mu.Lock()
		cp := e.meta
		if len(cp.Chunks) > 0 {
			cp.Chunks = append([]byte(nil), cp.Chunks...)
		}
		e.mu.Unlock()
		list = append(list, cp)
	}
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(m.dir, ".index-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, filepath.Join(m.dir, indexFileName)); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// Stats returns the current cached byte usage, file count, configured cap, and directory.
func (m *Manager) Stats() domain.CacheStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	var used int64
	for _, e := range m.entries {
		e.mu.Lock()
		used += e.meta.StoredBytes
		e.mu.Unlock()
	}
	return domain.CacheStats{
		Dir:        m.dir,
		UsedBytes:  used,
		MaxBytes:   m.maxBytes,
		EntryCount: len(m.entries),
	}
}

// SetMaxBytes adjusts the LRU cap and evicts idle entries if usage exceeds the new limit.
func (m *Manager) SetMaxBytes(maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = domain.DefaultCacheMaxBytes
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.maxBytes = maxBytes
	m.evictLocked()
	return m.saveIndexLocked()
}

// SetDir switches new operations to dir; already opened streams safely finish against their previous files.
func (m *Manager) SetDir(dir string) error {
	cleanDir := filepath.Clean(strings.TrimSpace(dir))
	if cleanDir == "" || cleanDir == "." {
		return errors.New("cache: directory is required")
	}
	if err := os.MkdirAll(cleanDir, 0o755); err != nil {
		return fmt.Errorf("cache: create directory: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.EqualFold(m.dir, cleanDir) {
		return nil
	}
	for _, e := range m.entries {
		e.evicted = true
	}
	m.dir = cleanDir
	m.entries = map[string]*cacheEntry{}
	m.loadIndexLocked()
	return nil
}

// Clear removes every idle cached file from disk. Active streams remain intact until closed.
func (m *Manager) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var firstErr error
	for hash, e := range m.entries {
		if e.refCount > 0 {
			continue
		}
		e.evicted = true
		if err := os.Remove(e.filePath); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
		delete(m.entries, hash)
	}
	if err := m.saveIndexLocked(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func (m *Manager) evictLocked() {
	type candidate struct {
		hash       string
		entry      *cacheEntry
		lastAccess int64
		stored     int64
	}
	var total int64
	var idle []candidate
	for hash, e := range m.entries {
		e.mu.Lock()
		stored := e.meta.StoredBytes
		lastAccess := e.meta.LastAccess
		e.mu.Unlock()
		total += stored
		if e.refCount == 0 {
			idle = append(idle, candidate{hash: hash, entry: e, lastAccess: lastAccess, stored: stored})
		}
	}
	if total <= m.maxBytes {
		return
	}
	sort.Slice(idle, func(i, j int) bool {
		return idle[i].lastAccess < idle[j].lastAccess
	})
	for _, c := range idle {
		if total <= m.maxBytes {
			break
		}
		c.entry.evicted = true
		_ = os.Remove(c.entry.filePath)
		delete(m.entries, c.hash)
		total -= c.stored
	}
}

// Open returns a blocking seekable stream backed by chunked disk cache.
// Canceling ctx or calling Close immediately unblocks any waiting Read call and terminates prefetching.
func (m *Manager) Open(ctx context.Context, req FetchRequest) (*Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cacheKey := strings.TrimSpace(req.CacheKey)
	if cacheKey == "" {
		cacheKey = sanitizeURLForLog(req.URL)
	}
	if req.URL == "" {
		return nil, errors.New("cache: request URL is required")
	}
	client := req.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxEntryBytes
	}
	req.HTTPClient = client
	req.MaxBytes = maxBytes

	sum := sha256.Sum256([]byte(cacheKey))
	hash := hex.EncodeToString(sum[:])

	m.mu.Lock()
	entry, exists := m.entries[hash]
	if exists {
		entry.mu.Lock()
		staleIncomplete := !entry.meta.Complete && entry.meta.TotalSize <= 0 && !entry.workerOn && entry.refCount == 0
		entry.mu.Unlock()
		if staleIncomplete {
			entry.evicted = true
			if entry.file != nil {
				_ = entry.file.Close()
				entry.file = nil
			}
			_ = os.Remove(entry.filePath)
			delete(m.entries, hash)
			exists = false
		}
	}
	if exists {
		if entry.file == nil {
			f, err := os.OpenFile(entry.filePath, os.O_RDWR|os.O_CREATE, 0o644)
			if err != nil {
				m.mu.Unlock()
				return nil, fmt.Errorf("cache: reopen file: %w", err)
			}
			entry.file = f
		}
		entry.refCount++
		entry.mu.Lock()
		entry.meta.LastAccess = m.nextTimestampLocked()
		entry.lastErr = nil
		complete := entry.meta.Complete
		hasTotal := entry.meta.TotalSize > 0
		needWorker := !complete && !entry.workerOn && hasTotal
		if needWorker {
			entry.workerOn = true
		}
		entry.mu.Unlock()
		m.mu.Unlock()

		stream := newStream(ctx, m, entry, req)
		if needWorker {
			go stream.runRangeWorker(entry.file)
		} else {
			close(stream.workerDone)
		}
		return stream, nil
	}
	m.mu.Unlock()

	// Probe and capture the initial byte range before committing a new entry.
	httpReq, err := buildRangeRequest(ctx, req, 0, m.chunkSize-1)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("cache: fetch %s: %w", sanitizeURLForLog(req.URL), err)
	}

	var (
		totalSize    int64 = -1
		rangeCapable bool
	)
	switch resp.StatusCode {
	case http.StatusPartialContent:
		start, end, total, perr := parseContentRange(resp.Header.Get("Content-Range"))
		if perr != nil || start != 0 || total <= 0 || end < start {
			_ = resp.Body.Close()
			return nil, fmt.Errorf("cache: invalid Content-Range from %s", sanitizeURLForLog(req.URL))
		}
		if total > maxBytes {
			_ = resp.Body.Close()
			return nil, fmt.Errorf("%w (%d > %d)", ErrEntryTooLarge, total, maxBytes)
		}
		totalSize = total
		rangeCapable = true
	case http.StatusOK:
		if resp.ContentLength > maxBytes {
			_ = resp.Body.Close()
			return nil, fmt.Errorf("%w (%d > %d)", ErrEntryTooLarge, resp.ContentLength, maxBytes)
		}
		if resp.ContentLength >= 0 {
			totalSize = resp.ContentLength
		}
		rangeCapable = false
	default:
		code := resp.StatusCode
		_ = resp.Body.Close()
		return nil, fmt.Errorf("cache: unexpected HTTP %d from %s", code, sanitizeURLForLog(req.URL))
	}

	if rangeCapable {
		firstChunk, rerr := readExactLimited(resp.Body, min(m.chunkSize, totalSize))
		_ = resp.Body.Close()
		if rerr != nil {
			return nil, fmt.Errorf("cache: read initial chunk from %s: %w", sanitizeURLForLog(req.URL), rerr)
		}
		entry, file, err := m.attachOrCreateEntry(hash, totalSize, firstChunk, true)
		if err != nil {
			return nil, err
		}
		stream := newStream(ctx, m, entry, req)
		entry.mu.Lock()
		startWorker := !entry.meta.Complete && !entry.workerOn
		if startWorker {
			entry.workerOn = true
		}
		entry.mu.Unlock()
		if startWorker {
			go stream.runRangeWorker(file)
		} else {
			close(stream.workerDone)
		}
		return stream, nil
	}

	// Server ignored Range header; stream sequentially from the open HTTP 200 body.
	entry, file, created, err := m.attachForSequential(hash, totalSize)
	if err != nil {
		_ = resp.Body.Close()
		return nil, err
	}
	stream := newStream(ctx, m, entry, req)
	if created {
		go stream.runSequentialWorker(file, resp.Body, maxBytes)
	} else {
		_ = resp.Body.Close()
		close(stream.workerDone)
	}
	return stream, nil
}

func (m *Manager) attachOrCreateEntry(hash string, totalSize int64, firstChunk []byte, allowTruncate bool) (*cacheEntry, *os.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.entries[hash]; ok {
		if existing.file == nil {
			f, err := os.OpenFile(existing.filePath, os.O_RDWR|os.O_CREATE, 0o644)
			if err != nil {
				return nil, nil, err
			}
			existing.file = f
		}
		existing.refCount++
		existing.mu.Lock()
		existing.meta.LastAccess = m.nextTimestampLocked()
		existing.mu.Unlock()
		return existing, existing.file, nil
	}
	path := filepath.Join(m.dir, hash+".bin")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("cache: create file: %w", err)
	}
	if allowTruncate && totalSize > 0 {
		if err := f.Truncate(totalSize); err != nil {
			_ = f.Close()
			_ = os.Remove(path)
			return nil, nil, fmt.Errorf("cache: allocate file: %w", err)
		}
	}
	if len(firstChunk) > 0 {
		if _, err := f.WriteAt(firstChunk, 0); err != nil {
			_ = f.Close()
			_ = os.Remove(path)
			return nil, nil, fmt.Errorf("cache: write initial chunk: %w", err)
		}
	}
	meta := persistedEntry{
		KeyHash:    hash,
		TotalSize:  totalSize,
		ChunkSize:  m.chunkSize,
		LastAccess: m.nextTimestampLocked(),
	}
	if totalSize == 0 {
		meta.Complete = true
	}
	entry := newCacheEntry(meta, path)
	entry.file = f
	entry.refCount = 1
	if len(firstChunk) > 0 {
		entry.markChunkLocked(0, int64(len(firstChunk)))
	}
	m.entries[hash] = entry
	_ = m.saveIndexLocked()
	return entry, f, nil
}

func (m *Manager) attachForSequential(hash string, totalSize int64) (*cacheEntry, *os.File, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.entries[hash]; ok {
		if existing.file == nil {
			f, err := os.OpenFile(existing.filePath, os.O_RDWR|os.O_CREATE, 0o644)
			if err != nil {
				return nil, nil, false, err
			}
			existing.file = f
		}
		existing.refCount++
		existing.mu.Lock()
		existing.meta.LastAccess = m.nextTimestampLocked()
		existing.mu.Unlock()
		return existing, existing.file, false, nil
	}
	path := filepath.Join(m.dir, hash+".bin")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, nil, false, fmt.Errorf("cache: create file: %w", err)
	}
	entry := newCacheEntry(persistedEntry{
		KeyHash:    hash,
		TotalSize:  totalSize,
		ChunkSize:  m.chunkSize,
		LastAccess: m.nextTimestampLocked(),
	}, path)
	entry.file = f
	entry.refCount = 1
	entry.workerOn = true
	m.entries[hash] = entry
	return entry, f, true, nil
}

func (m *Manager) releaseEntry(entry *cacheEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if entry.refCount > 0 {
		entry.refCount--
	}
	if entry.refCount == 0 && entry.file != nil {
		_ = entry.file.Close()
		entry.file = nil
		if !entry.evicted {
			entry.mu.Lock()
			entry.meta.LastAccess = m.nextTimestampLocked()
			entry.mu.Unlock()
			m.evictLocked()
			_ = m.saveIndexLocked()
		}
	}
}

// Stream presents a cached remote audio entry as a cancellable blocking io.ReadSeeker.
type Stream struct {
	mgr         *Manager
	entry       *cacheEntry
	file        *os.File
	req         FetchRequest
	ctx         context.Context
	fetchCtx    context.Context
	fetchCancel context.CancelFunc
	closed      chan struct{}
	workerDone  chan struct{}
	closeOnce   sync.Once

	mu  sync.Mutex
	pos int64
}

func newStream(ctx context.Context, mgr *Manager, entry *cacheEntry, req FetchRequest) *Stream {
	fetchCtx, fetchCancel := context.WithCancel(ctx)
	return &Stream{
		mgr:         mgr,
		entry:       entry,
		file:        entry.file,
		req:         req,
		ctx:         ctx,
		fetchCtx:    fetchCtx,
		fetchCancel: fetchCancel,
		closed:      make(chan struct{}),
		workerDone:  make(chan struct{}),
	}
}

// TotalSize returns the known total byte size of the audio resource, or -1 if still streaming unknown length.
func (s *Stream) TotalSize() int64 {
	s.entry.mu.Lock()
	defer s.entry.mu.Unlock()
	return s.entry.meta.TotalSize
}

// BufferedRatio reports the fraction of bytes currently materialized on disk in [0, 1].
func (s *Stream) BufferedRatio() float64 {
	s.entry.mu.Lock()
	defer s.entry.mu.Unlock()
	if s.entry.meta.Complete {
		return 1
	}
	if s.entry.meta.TotalSize <= 0 {
		return 0
	}
	r := float64(s.entry.meta.StoredBytes) / float64(s.entry.meta.TotalSize)
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

// Read blocks until bytes at the current stream cursor are cached, returning early on EOF, ctx cancellation, or Close.
func (s *Stream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	select {
	case <-s.closed:
		return 0, ErrStreamClosed
	case <-s.ctx.Done():
		return 0, s.ctx.Err()
	default:
	}

	s.mu.Lock()
	offset := s.pos
	s.mu.Unlock()

	chunkSize := s.entry.meta.ChunkSize
	chunkIdx := int(offset / chunkSize)

	for {
		s.entry.mu.Lock()
		total := s.entry.meta.TotalSize
		if total >= 0 && offset >= total {
			s.entry.mu.Unlock()
			return 0, io.EOF
		}
		if s.entry.hasChunkLocked(chunkIdx) {
			if s.entry.wantChunk != chunkIdx {
				s.entry.wantChunk = chunkIdx
				s.entry.broadcastLocked()
			}
			s.entry.mu.Unlock()
			break
		}
		if s.entry.meta.Complete {
			s.entry.mu.Unlock()
			return 0, io.EOF
		}
		if s.entry.lastErr != nil && !s.entry.workerOn {
			err := s.entry.lastErr
			s.entry.mu.Unlock()
			return 0, err
		}
		s.entry.wantChunk = chunkIdx
		waitCh := s.entry.notify
		s.entry.broadcastLocked()
		// Re-capture after broadcast since broadcastLocked swaps notify.
		waitCh = s.entry.notify
		s.entry.mu.Unlock()

		select {
		case <-waitCh:
		case <-s.closed:
			return 0, ErrStreamClosed
		case <-s.ctx.Done():
			return 0, s.ctx.Err()
		}
	}

	chunkEnd := int64(chunkIdx+1) * chunkSize
	s.entry.mu.Lock()
	if s.entry.meta.TotalSize >= 0 && chunkEnd > s.entry.meta.TotalSize {
		chunkEnd = s.entry.meta.TotalSize
	}
	s.entry.mu.Unlock()

	avail := chunkEnd - offset
	if avail <= 0 {
		return 0, io.EOF
	}
	toRead := int64(len(p))
	if toRead > avail {
		toRead = avail
	}
	n, err := s.file.ReadAt(p[:toRead], offset)
	if n > 0 {
		s.mu.Lock()
		s.pos = offset + int64(n)
		s.mu.Unlock()
	}
	if err == io.EOF && n > 0 {
		return n, nil
	}
	return n, err
}

// Seek moves the stream cursor and reprioritizes the background Range prefetcher around the new position.
func (s *Stream) Seek(offset int64, whence int) (int64, error) {
	select {
	case <-s.closed:
		return 0, ErrStreamClosed
	default:
	}

	s.entry.mu.Lock()
	total := s.entry.meta.TotalSize
	chunkSize := s.entry.meta.ChunkSize
	s.entry.mu.Unlock()

	s.mu.Lock()
	var base int64
	switch whence {
	case io.SeekStart:
		base = 0
	case io.SeekCurrent:
		base = s.pos
	case io.SeekEnd:
		if total < 0 {
			s.mu.Unlock()
			return 0, ErrLengthUnknown
		}
		base = total
	default:
		s.mu.Unlock()
		return 0, ErrInvalidSeek
	}
	next := base + offset
	if next < 0 {
		s.mu.Unlock()
		return 0, ErrInvalidSeek
	}
	s.pos = next
	s.mu.Unlock()

	s.entry.mu.Lock()
	s.entry.wantChunk = int(next / chunkSize)
	s.entry.broadcastLocked()
	s.entry.mu.Unlock()
	return next, nil
}

// Close cancels prefetching owned by this stream, waits for the worker to exit, and releases the entry reference.
func (s *Stream) Close() error {
	s.closeOnce.Do(func() {
		close(s.closed)
		s.fetchCancel()
		<-s.workerDone
		s.mgr.releaseEntry(s.entry)
	})
	return nil
}

func (s *Stream) runRangeWorker(file *os.File) {
	defer func() {
		s.entry.mu.Lock()
		s.entry.workerOn = false
		s.entry.broadcastLocked()
		s.entry.mu.Unlock()
		close(s.workerDone)
	}()

	chunkSize := s.entry.meta.ChunkSize
	for {
		if s.fetchCtx.Err() != nil {
			return
		}
		target, waitCh, done := s.pickNextChunk()
		if done {
			return
		}
		if target < 0 {
			select {
			case <-waitCh:
				continue
			case <-s.fetchCtx.Done():
				return
			}
		}

		s.entry.mu.Lock()
		total := s.entry.meta.TotalSize
		s.entry.mu.Unlock()
		start := int64(target) * chunkSize
		if start >= total {
			continue
		}
		end := min(start+chunkSize-1, total-1)
		data, err := s.fetchRange(start, end)
		if err != nil {
			if s.fetchCtx.Err() != nil {
				return
			}
			s.entry.mu.Lock()
			s.entry.lastErr = err
			s.entry.broadcastLocked()
			s.entry.mu.Unlock()
			return
		}
		if _, err := file.WriteAt(data, start); err != nil {
			s.entry.mu.Lock()
			s.entry.lastErr = fmt.Errorf("cache: write chunk %d: %w", target, err)
			s.entry.broadcastLocked()
			s.entry.mu.Unlock()
			return
		}
		s.entry.mu.Lock()
		s.entry.markChunkLocked(target, int64(len(data)))
		s.entry.lastErr = nil
		s.entry.broadcastLocked()
		s.entry.mu.Unlock()
	}
}

func (s *Stream) pickNextChunk() (int, chan struct{}, bool) {
	s.entry.mu.Lock()
	defer s.entry.mu.Unlock()
	if s.entry.meta.Complete || s.entry.meta.TotalSize <= 0 {
		return -1, nil, true
	}
	totalChunks := int((s.entry.meta.TotalSize + s.entry.meta.ChunkSize - 1) / s.entry.meta.ChunkSize)
	want := max(0, min(s.entry.wantChunk, totalChunks-1))
	limit := min(totalChunks-1, want+prefetchAheadChunks)
	for i := want; i <= limit; i++ {
		if !s.entry.hasChunkLocked(i) {
			return i, nil, false
		}
	}
	return -1, s.entry.notify, false
}

func (s *Stream) fetchRange(start, end int64) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(200 * time.Millisecond)
			select {
			case <-timer.C:
			case <-s.fetchCtx.Done():
				timer.Stop()
				return nil, s.fetchCtx.Err()
			}
		}
		httpReq, err := buildRangeRequest(s.fetchCtx, s.req, start, end)
		if err != nil {
			return nil, err
		}
		resp, err := s.req.HTTPClient.Do(httpReq)
		if err != nil {
			lastErr = fmt.Errorf("cache: fetch range %s: %w", sanitizeURLForLog(s.req.URL), err)
			continue
		}
		if resp.StatusCode != http.StatusPartialContent {
			code := resp.StatusCode
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("cache: expected HTTP 206 for range request to %s, got %d", sanitizeURLForLog(s.req.URL), code)
			if code >= 500 || code == http.StatusTooManyRequests {
				continue
			}
			return nil, lastErr
		}
		wantLen := end - start + 1
		data, rerr := readExactLimited(resp.Body, wantLen)
		_ = resp.Body.Close()
		if rerr != nil {
			lastErr = rerr
			continue
		}
		return data, nil
	}
	return nil, lastErr
}

func (s *Stream) runSequentialWorker(file *os.File, body io.ReadCloser, maxBytes int64) {
	readDone := make(chan struct{})
	closeWatchDone := make(chan struct{})
	go func() {
		defer close(closeWatchDone)
		select {
		case <-readDone:
		case <-s.fetchCtx.Done():
			_ = body.Close()
		}
	}()
	defer func() {
		close(readDone)
		<-closeWatchDone
		_ = body.Close()
		s.entry.mu.Lock()
		s.entry.workerOn = false
		s.entry.broadcastLocked()
		s.entry.mu.Unlock()
		close(s.workerDone)
	}()

	chunkSize := s.entry.meta.ChunkSize
	buf := make([]byte, chunkSize)
	limited := io.LimitReader(body, maxBytes+1)
	var writtenTotal int64
	chunkIdx := 0

	for {
		if s.fetchCtx.Err() != nil {
			return
		}
		n, err := io.ReadFull(limited, buf)
		if n > 0 {
			if writtenTotal+int64(n) > maxBytes {
				s.entry.mu.Lock()
				s.entry.lastErr = ErrEntryTooLarge
				s.entry.broadcastLocked()
				s.entry.mu.Unlock()
				return
			}
			if _, werr := file.WriteAt(buf[:n], writtenTotal); werr != nil {
				s.entry.mu.Lock()
				s.entry.lastErr = fmt.Errorf("cache: write stream chunk: %w", werr)
				s.entry.broadcastLocked()
				s.entry.mu.Unlock()
				return
			}
			writtenTotal += int64(n)
			s.entry.mu.Lock()
			s.entry.markChunkLocked(chunkIdx, int64(n))
			s.entry.broadcastLocked()
			s.entry.mu.Unlock()
			chunkIdx++
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			s.entry.mu.Lock()
			s.entry.meta.TotalSize = writtenTotal
			s.entry.meta.StoredBytes = writtenTotal
			s.entry.meta.Complete = true
			s.entry.lastErr = nil
			s.entry.broadcastLocked()
			s.entry.mu.Unlock()
			return
		}
		if err != nil {
			if s.fetchCtx.Err() != nil {
				return
			}
			s.entry.mu.Lock()
			s.entry.lastErr = fmt.Errorf("cache: read stream %s: %w", sanitizeURLForLog(s.req.URL), err)
			s.entry.broadcastLocked()
			s.entry.mu.Unlock()
			return
		}
	}
}

func buildRangeRequest(ctx context.Context, req FetchRequest, start, end int64) (*http.Request, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("cache: invalid URL %s: %w", sanitizeURLForLog(req.URL), err)
	}
	for k, vals := range req.Headers {
		if strings.EqualFold(k, "Range") {
			continue
		}
		for _, v := range vals {
			httpReq.Header.Add(k, v)
		}
	}
	httpReq.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	return httpReq, nil
}

func readExactLimited(r io.Reader, want int64) ([]byte, error) {
	if want == 0 {
		return nil, nil
	}
	buf := make([]byte, want)
	n, err := io.ReadFull(r, buf)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return buf[:n], nil
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}

func parseContentRange(hdr string) (start, end, total int64, err error) {
	hdr = strings.TrimSpace(hdr)
	if !strings.HasPrefix(hdr, "bytes ") {
		return 0, 0, 0, errors.New("missing bytes prefix")
	}
	spec := strings.TrimPrefix(hdr, "bytes ")
	rangePart, totalPart, ok := strings.Cut(spec, "/")
	if !ok || totalPart == "*" {
		return 0, 0, 0, errors.New("unknown total length")
	}
	startStr, endStr, ok := strings.Cut(rangePart, "-")
	if !ok {
		return 0, 0, 0, errors.New("missing range separator")
	}
	start, err = strconv.ParseInt(strings.TrimSpace(startStr), 10, 64)
	if err != nil {
		return 0, 0, 0, err
	}
	end, err = strconv.ParseInt(strings.TrimSpace(endStr), 10, 64)
	if err != nil {
		return 0, 0, 0, err
	}
	total, err = strconv.ParseInt(strings.TrimSpace(totalPart), 10, 64)
	if err != nil {
		return 0, 0, 0, err
	}
	return start, end, total, nil
}

func sanitizeURLForLog(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid-url>"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func isSafeHexHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
