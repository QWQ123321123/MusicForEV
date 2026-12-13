package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

// Store owns the application's SQLite connection and persistence operations.
type Store struct {
	db         *sqlite.DB
	artworkDir string
	backupDir  string
	backupMu   sync.Mutex
}

// Open opens (or creates) the SQLite database at dbPath (or ":memory:") and applies pending migrations.
func Open(ctx context.Context, dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("store: prepare database directory: %w", err)
		}
	}
	db, err := sqlite.Open(ctx, dbPath, sqlite.OpenOptions{
		BusyTimeout: 5 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("store: open sqlite: %w", err)
	}
	if dbPath != ":memory:" {
		if _, err := db.Query(ctx, `PRAGMA journal_mode = WAL`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("store: enable WAL: %w", err)
		}
		if _, err := db.Execute(ctx, `PRAGMA synchronous = NORMAL`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("store: configure synchronous mode: %w", err)
		}
	}
	if _, err := db.Execute(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: enable foreign keys: %w", err)
	}
	s := &Store{db: db}
	if dbPath != ":memory:" {
		s.backupDir = filepath.Join(filepath.Dir(dbPath), "backups")
		s.artworkDir = ArtworkDir(filepath.Dir(dbPath))
	}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close cancels in-flight SQLite queries and closes the underlying connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}
