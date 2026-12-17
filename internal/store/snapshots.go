package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"musicforev/internal/domain"
)

// ExportBackupFile publishes only fully written, size-checked snapshots.
func (s *Store) ExportBackupFile(ctx context.Context, target string) (domain.BackupSummary, error) {
	return s.exportBackupFile(ctx, target, writeBackupJSON)
}

func (s *Store) exportBackupFile(ctx context.Context, target string, encode backupEncoder) (domain.BackupSummary, error) {
	var summary domain.BackupSummary
	f, err := os.CreateTemp(filepath.Dir(target), ".musicforev-*.tmp")
	if err != nil {
		return summary, err
	}
	path := f.Name()
	defer os.Remove(path)
	summary, err = s.exportBackupJSON(ctx, f, encode)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = os.Rename(path, target)
	}
	return summary, err
}

var snapshotName = regexp.MustCompile(`^MusicForEV-[0-9]{8}-[0-9]{6}\.[0-9]{9}-(daily|import|update)\.json$`)

func (s *Store) BackupDir() string { return s.backupDir }

func (s *Store) DailyBackup(ctx context.Context) error {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	return s.snapshot(ctx, "daily", time.Now())
}
func (s *Store) BackupBeforeUpdate(ctx context.Context) error {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	return s.snapshot(ctx, "update", time.Now())
}

// Caller holds backupMu. Never rotate manual exports, directories or links.
func (s *Store) snapshot(ctx context.Context, reason string, now time.Time) error {
	if s.backupDir == "" {
		return errors.New("自动备份目录不可用")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.backupDir, 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.backupDir)
	if err != nil {
		return err
	}
	names := make([]string, 0, 8)
	today := "MusicForEV-" + now.Format("20060102") + "-"
	exists := false
	for _, e := range entries {
		if !e.Type().IsRegular() || !snapshotName.MatchString(e.Name()) {
			continue
		}
		names = append(names, e.Name())
		if strings.HasPrefix(e.Name(), today) && strings.HasSuffix(e.Name(), "-daily.json") {
			exists = true
		}
	}
	if reason != "daily" || !exists {
		name := "MusicForEV-" + now.Format("20060102-150405.000000000") + "-" + reason + ".json"
		if _, err := s.exportBackupFile(ctx, filepath.Join(s.backupDir, name), writeCompactBackupJSON); err != nil {
			return err
		}
		// Always keep the just-published protection copy, even after clock changes.
		names = slices.DeleteFunc(names, func(n string) bool { return n == name })
		slices.Sort(names)
		names = append(names, name)
	}
	for len(names) > 7 {
		if err := os.Remove(filepath.Join(s.backupDir, names[0])); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("清理旧备份失败：%w", err)
		}
		names = names[1:]
	}
	return nil
}

// Read and validate the selected file before rotation can remove it.
func (s *Store) ImportWithProtection(ctx context.Context, path string) (domain.BackupSummary, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	f, err := os.Open(path)
	if err != nil {
		return domain.BackupSummary{}, err
	}
	raw, err := readBackupJSON(f, maxBackupBytes)
	_ = f.Close()
	if err != nil {
		return domain.BackupSummary{}, err
	}
	return s.importBackup(ctx, raw, true)
}
