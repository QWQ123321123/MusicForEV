package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"musicforev/internal/domain"
)

var artworkName = regexp.MustCompile(`^locked-[0-9a-f]{16}\.(jpg|png)$`)

func ArtworkDir(dataDir string) string { return filepath.Join(dataDir, "artwork") }
func (s *Store) hasArtwork(ref string) bool {
	if s.artworkDir == "" || !artworkName.MatchString(ref) {
		return false
	}
	info, err := os.Lstat(filepath.Join(s.artworkDir, strings.TrimPrefix(ref, domain.LockedCoverPrefix)))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= 16<<20
}
func (s *Store) SetArtwork(ctx context.Context, key domain.TrackKey, ref string) error {
	if ref == "" {
		_, err := s.db.Execute(ctx, `DELETE FROM cover_overrides WHERE track_key=?`, string(key))
		return err
	}
	if !s.hasArtwork(ref) {
		return errors.New("封面文件不可用")
	}
	r, err := s.db.Execute(ctx, `INSERT OR REPLACE INTO cover_overrides(track_key,filename) SELECT track_key,? FROM tracks WHERE track_key=? AND available=1`, ref, string(key))
	if err == nil && r.Changes == 0 {
		return errors.New("歌曲已不可用")
	}
	return err
}
