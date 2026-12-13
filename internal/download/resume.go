package download

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"musicforev/internal/domain"
)

func regularPart(dir, path string) (os.FileInfo, bool) {
	if dir == "" || filepath.Clean(dir) != filepath.Dir(path) || !strings.HasSuffix(path, ".part") {
		return nil, false
	}
	info, err := os.Lstat(path)
	return info, err == nil && info.Mode().IsRegular()
}

func (m *Manager) discardPart(r domain.DownloadRecord) {
	if m.opts.Dir == nil || r.Status == domain.DownloadCompleted {
		return
	}
	if _, ok := regularPart(m.opts.Dir(), r.FilePath); ok {
		_ = os.Remove(r.FilePath)
	}
}

// Check both ends of the saved prefix before seeking. A signed URL may
// resolve to a different encoding even with the same requested quality.
func openPart(dir, ext string, rec domain.DownloadRecord, stream io.ReadSeeker, total int64) (*os.File, int64, error) {
	info, exists := regularPart(dir, rec.FilePath)
	if exists && total > 0 && rec.Total == total && info.Size() > 0 && info.Size() <= total && strings.HasSuffix(rec.FilePath, ext+".part") {
		f, err := os.OpenFile(rec.FilePath, os.O_RDWR, 0)
		if err != nil {
			return nil, 0, err
		}
		size := info.Size()
		match, err := checkPrefix(f, stream, size)
		if err == nil && match {
			err = seekExact(stream, size)
			if err == nil {
				err = seekExact(f, size)
			}
			if err == nil {
				return f, size, nil
			}
		}
		_ = f.Close()
		if err != nil {
			return nil, 0, err
		}
		if err = seekExact(stream, 0); err != nil {
			return nil, 0, err
		}
	}
	f, err := os.CreateTemp(dir, ".musicforev-*"+ext+".part")
	if err == nil && exists {
		_ = os.Remove(rec.FilePath)
	}
	return f, 0, err
}

func seekExact(s io.Seeker, pos int64) error {
	got, err := s.Seek(pos, io.SeekStart)
	if err == nil && got != pos {
		return errors.New("无法定位到续传位置")
	}
	return err
}

func checkPrefix(f *os.File, stream io.ReadSeeker, size int64) (bool, error) {
	n := min(size, 4096)
	local, remote := make([]byte, n), make([]byte, n)
	for _, pos := range []int64{0, size - n} {
		if _, err := f.ReadAt(local, pos); err != nil {
			return false, err
		}
		if err := seekExact(stream, pos); err != nil {
			return false, err
		}
		if _, err := io.ReadFull(stream, remote); err != nil {
			return false, err
		}
		if !bytes.Equal(local, remote) {
			return false, nil
		}
		if size == n {
			break
		}
	}
	return true, nil
}
