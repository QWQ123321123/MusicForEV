package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/sqlite"
	"musicforev/internal/domain"
	"musicforev/internal/smartplaylist"
)

const kvKeySmartPlaylistsSeeded = "smart_playlists_seeded_v1"

// EnsureDefaultSmartPlaylists inserts the built-in Phase 3 preset smart playlists exactly once per database.
func (s *Store) EnsureDefaultSmartPlaylists(ctx context.Context) error {
	val, found, err := s.getKV(ctx, kvKeySmartPlaylistsSeeded)
	if err != nil {
		return err
	}
	if found && val == "1" {
		return nil
	}
	presets := smartplaylist.BuiltinPresets()
	now := time.Now().Unix()
	batch := make([]sqlite.Statement, 0, len(presets)+1)
	for _, p := range presets {
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO smart_playlists (name, icon, rule_json, sort_by, sort_dir, limit_count, created_at, updated_at)
				SELECT ?, ?, ?, ?, ?, ?, ?, ?
				WHERE NOT EXISTS (SELECT 1 FROM smart_playlists WHERE name = ?)`,
			Args: []any{p.Name, p.Icon, p.RuleJSON, p.SortBy, p.SortDir, int64(p.LimitCount), now, now, p.Name},
		})
	}
	batch = append(batch, sqlite.Statement{
		SQL: `INSERT INTO kv_settings (key, value, updated_at) VALUES (?, '1', ?)
			ON CONFLICT(key) DO UPDATE SET value = '1', updated_at = excluded.updated_at`,
		Args: []any{kvKeySmartPlaylistsSeeded, now},
	})
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: seed smart playlists: %w", err)
	}
	return nil
}

// ListSmartPlaylists returns every persisted smart playlist definition.
func (s *Store) ListSmartPlaylists(ctx context.Context) ([]domain.SmartPlaylist, error) {
	rows, err := s.db.Query(ctx, `SELECT
		id, name, icon, rule_json, sort_by, sort_dir, limit_count, created_at, updated_at
		FROM smart_playlists
		ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list smart playlists: %w", err)
	}
	out := make([]domain.SmartPlaylist, 0, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 9 {
			continue
		}
		out = append(out, domain.SmartPlaylist{
			ID:         asInt64(r[0]),
			Name:       asString(r[1]),
			Icon:       asString(r[2]),
			RuleJSON:   asString(r[3]),
			SortBy:     asString(r[4]),
			SortDir:    asString(r[5]),
			LimitCount: int(asInt64(r[6])),
			CreatedAt:  time.Unix(asInt64(r[7]), 0),
			UpdatedAt:  time.Unix(asInt64(r[8]), 0),
		})
	}
	return out, nil
}

// SaveSmartPlaylist validates and inserts (ID <= 0) or updates (ID > 0) a smart playlist.
func (s *Store) SaveSmartPlaylist(ctx context.Context, sp domain.SmartPlaylist) (int64, error) {
	name := strings.TrimSpace(sp.Name)
	if name == "" {
		return 0, errors.New("智能歌单名称不能为空")
	}
	if utf8.RuneCountInString(name) > 80 {
		return 0, errors.New("智能歌单名称不能超过 80 个字符")
	}
	rule, err := smartplaylist.ParseRule(sp.RuleJSON)
	if err != nil {
		return 0, err
	}
	canonicalJSON, err := smartplaylist.EncodeRule(rule)
	if err != nil {
		return 0, err
	}
	sortBy := strings.TrimSpace(sp.SortBy)
	if sortBy == "" {
		sortBy = "added_at"
	}
	sortDir := strings.ToLower(strings.TrimSpace(sp.SortDir))
	if sortDir == "" {
		sortDir = "desc"
	}
	if _, err := smartplaylist.Compile(smartplaylist.Spec{
		Rule:       rule,
		SortBy:     sortBy,
		SortDir:    sortDir,
		LimitCount: sp.LimitCount,
	}, time.Now()); err != nil {
		return 0, err
	}
	now := time.Now().Unix()
	if sp.ID <= 0 {
		res, err := s.db.Execute(ctx, `INSERT INTO smart_playlists (
			name, icon, rule_json, sort_by, sort_dir, limit_count, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			name, strings.TrimSpace(sp.Icon), canonicalJSON, sortBy, sortDir, int64(sp.LimitCount), now, now,
		)
		if err != nil {
			return 0, fmt.Errorf("store: insert smart playlist: %w", err)
		}
		return res.LastInsertID, nil
	}
	if _, err := s.db.Execute(ctx, `UPDATE smart_playlists
		SET name = ?, icon = ?, rule_json = ?, sort_by = ?, sort_dir = ?, limit_count = ?, updated_at = ?
		WHERE id = ?`,
		name, strings.TrimSpace(sp.Icon), canonicalJSON, sortBy, sortDir, int64(sp.LimitCount), now, sp.ID,
	); err != nil {
		return 0, fmt.Errorf("store: update smart playlist: %w", err)
	}
	return sp.ID, nil
}

// DeleteSmartPlaylist deletes a persisted smart playlist by ID.
func (s *Store) DeleteSmartPlaylist(ctx context.Context, id int64) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM smart_playlists WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete smart playlist: %w", err)
	}
	return nil
}

// EvaluateSmartPlaylist compiles sp via the allow-listed AST compiler and returns matching tracks and total hit count.
func (s *Store) EvaluateSmartPlaylist(ctx context.Context, sp domain.SmartPlaylist, now time.Time) ([]domain.Track, int, error) {
	rule, err := smartplaylist.ParseRule(sp.RuleJSON)
	if err != nil {
		return nil, 0, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	compiled, err := smartplaylist.Compile(smartplaylist.Spec{
		Rule:       rule,
		SortBy:     sp.SortBy,
		SortDir:    sp.SortDir,
		LimitCount: sp.LimitCount,
	}, now)
	if err != nil {
		return nil, 0, err
	}
	countRows, err := s.db.Query(ctx, compiled.CountSQL, compiled.CountArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: count smart playlist tracks: %w", err)
	}
	total := 0
	if len(countRows.Values) > 0 && len(countRows.Values[0]) > 0 {
		total = int(asInt64(countRows.Values[0][0]))
	}
	trackRows, err := s.db.Query(ctx, compiled.SelectSQL, compiled.SelectArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: query smart playlist tracks: %w", err)
	}
	return decodeTracks(trackRows.Values), total, nil
}
