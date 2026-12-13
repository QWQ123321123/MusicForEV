package store

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

type migration struct {
	version    int64
	name       string
	statements []string
}

// migrations is strictly append-only; never alter an applied migration in place.
var migrations = []migration{
	{
		version: 1,
		name:    "initial_schema",
		statements: []string{
			`CREATE TABLE IF NOT EXISTS tracks (
				track_key      TEXT PRIMARY KEY,
				source_id      TEXT NOT NULL,
				item_id        TEXT NOT NULL,
				title          TEXT NOT NULL,
				artist         TEXT NOT NULL DEFAULT '',
				album          TEXT NOT NULL DEFAULT '',
				album_artist   TEXT NOT NULL DEFAULT '',
				duration_ms    INTEGER NOT NULL DEFAULT 0,
				cover_ref      TEXT NOT NULL DEFAULT '',
				replay_gain_db REAL NOT NULL DEFAULT 0,
				extra_json     TEXT NOT NULL DEFAULT '{}',
				available      INTEGER NOT NULL DEFAULT 1,
				updated_at     INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE INDEX IF NOT EXISTS idx_tracks_source ON tracks(source_id)`,
			`CREATE VIRTUAL TABLE IF NOT EXISTS tracks_fts USING fts5(
				track_key UNINDEXED,
				title,
				artist,
				album,
				album_artist,
				content='tracks',
				content_rowid='rowid'
			)`,
			`CREATE TRIGGER IF NOT EXISTS tracks_ai AFTER INSERT ON tracks BEGIN
				INSERT INTO tracks_fts(rowid, track_key, title, artist, album, album_artist)
				VALUES (new.rowid, new.track_key, new.title, new.artist, new.album, new.album_artist);
			END`,
			`CREATE TRIGGER IF NOT EXISTS tracks_ad AFTER DELETE ON tracks BEGIN
				INSERT INTO tracks_fts(tracks_fts, rowid, track_key, title, artist, album, album_artist)
				VALUES ('delete', old.rowid, old.track_key, old.title, old.artist, old.album, old.album_artist);
			END`,
			`CREATE TRIGGER IF NOT EXISTS tracks_au AFTER UPDATE ON tracks BEGIN
				INSERT INTO tracks_fts(tracks_fts, rowid, track_key, title, artist, album, album_artist)
				VALUES ('delete', old.rowid, old.track_key, old.title, old.artist, old.album, old.album_artist);
				INSERT INTO tracks_fts(rowid, track_key, title, artist, album, album_artist)
				VALUES (new.rowid, new.track_key, new.title, new.artist, new.album, new.album_artist);
			END`,
			// User-owned metadata intentionally omits a cascading FK to tracks so plugin removal never deletes personal data.
			`CREATE TABLE IF NOT EXISTS track_user_meta (
				track_key       TEXT PRIMARY KEY,
				in_library      INTEGER NOT NULL DEFAULT 0,
				liked           INTEGER NOT NULL DEFAULT 0,
				rating          INTEGER NOT NULL DEFAULT 0 CHECK (rating >= 0 AND rating <= 5),
				note            TEXT NOT NULL DEFAULT '',
				gain_offset_db  REAL NOT NULL DEFAULT 0,
				lyric_offset_ms INTEGER NOT NULL DEFAULT 0,
				loop_start_ms   INTEGER NOT NULL DEFAULT 0,
				loop_end_ms     INTEGER NOT NULL DEFAULT 0,
				play_count      INTEGER NOT NULL DEFAULT 0,
				skip_count      INTEGER NOT NULL DEFAULT 0,
				total_listen_ms INTEGER NOT NULL DEFAULT 0,
				first_played_at INTEGER,
				last_played_at  INTEGER,
				added_at        INTEGER
			)`,
			`CREATE INDEX IF NOT EXISTS idx_track_user_meta_library ON track_user_meta(in_library, added_at DESC)`,
			`CREATE INDEX IF NOT EXISTS idx_track_user_meta_liked ON track_user_meta(liked)`,
			`CREATE INDEX IF NOT EXISTS idx_track_user_meta_last_played ON track_user_meta(last_played_at DESC)`,
			`CREATE TABLE IF NOT EXISTS tags (
				id         INTEGER PRIMARY KEY AUTOINCREMENT,
				name       TEXT NOT NULL UNIQUE,
				color      TEXT NOT NULL DEFAULT '',
				sort_order INTEGER NOT NULL DEFAULT 0,
				created_at INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE TABLE IF NOT EXISTS track_tags (
				track_key  TEXT NOT NULL,
				tag_id     INTEGER NOT NULL,
				created_at INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (track_key, tag_id),
				FOREIGN KEY (tag_id) REFERENCES tags(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX IF NOT EXISTS idx_track_tags_tag ON track_tags(tag_id, track_key)`,
			`CREATE TABLE IF NOT EXISTS playlists (
				id         INTEGER PRIMARY KEY AUTOINCREMENT,
				name       TEXT NOT NULL,
				note       TEXT NOT NULL DEFAULT '',
				created_at INTEGER NOT NULL DEFAULT 0,
				updated_at INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE TABLE IF NOT EXISTS playlist_items (
				id               INTEGER PRIMARY KEY AUTOINCREMENT,
				playlist_id      INTEGER NOT NULL,
				position         INTEGER NOT NULL,
				track_key        TEXT NOT NULL,
				snap_title       TEXT NOT NULL DEFAULT '',
				snap_artist      TEXT NOT NULL DEFAULT '',
				snap_album       TEXT NOT NULL DEFAULT '',
				snap_duration_ms INTEGER NOT NULL DEFAULT 0,
				added_at         INTEGER NOT NULL DEFAULT 0,
				FOREIGN KEY (playlist_id) REFERENCES playlists(id) ON DELETE CASCADE
			)`,
			`CREATE INDEX IF NOT EXISTS idx_playlist_items_order ON playlist_items(playlist_id, position)`,
			`CREATE INDEX IF NOT EXISTS idx_playlist_items_track ON playlist_items(track_key)`,
			`CREATE TABLE IF NOT EXISTS smart_playlists (
				id          INTEGER PRIMARY KEY AUTOINCREMENT,
				name        TEXT NOT NULL,
				icon        TEXT NOT NULL DEFAULT '',
				rule_json   TEXT NOT NULL,
				sort_by     TEXT NOT NULL DEFAULT 'added_at',
				sort_dir    TEXT NOT NULL DEFAULT 'desc',
				limit_count INTEGER NOT NULL DEFAULT 0,
				created_at  INTEGER NOT NULL DEFAULT 0,
				updated_at  INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE TABLE IF NOT EXISTS play_events (
				id                INTEGER PRIMARY KEY AUTOINCREMENT,
				track_key         TEXT NOT NULL,
				source_id         TEXT NOT NULL,
				started_at        INTEGER NOT NULL,
				ended_at          INTEGER NOT NULL,
				listened_ms       INTEGER NOT NULL,
				track_duration_ms INTEGER NOT NULL DEFAULT 0,
				outcome           TEXT NOT NULL CHECK (outcome IN ('completed', 'skipped', 'partial')),
				context_type      TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE INDEX IF NOT EXISTS idx_play_events_started ON play_events(started_at DESC)`,
			`CREATE INDEX IF NOT EXISTS idx_play_events_track ON play_events(track_key, started_at DESC)`,
			`CREATE INDEX IF NOT EXISTS idx_play_events_source ON play_events(source_id)`,
			`CREATE TABLE IF NOT EXISTS lyrics_cache (
				track_key         TEXT PRIMARY KEY,
				lyric_source_id   TEXT NOT NULL DEFAULT '',
				format            TEXT NOT NULL DEFAULT '',
				content_json      TEXT NOT NULL,
				selected_manually INTEGER NOT NULL DEFAULT 0,
				updated_at        INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE TABLE IF NOT EXISTS kv_settings (
				key        TEXT PRIMARY KEY,
				value      TEXT NOT NULL,
				updated_at INTEGER NOT NULL DEFAULT 0
			)`,
		},
	},
	{
		version: 2,
		name:    "plugin_storage",
		statements: []string{
			// Per-plugin isolated non-secret KV storage governed by an application-enforced byte quota.
			`CREATE TABLE IF NOT EXISTS plugin_kv (
				plugin_id  TEXT NOT NULL,
				key        TEXT NOT NULL,
				value      TEXT NOT NULL,
				size_bytes INTEGER NOT NULL DEFAULT 0,
				updated_at INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (plugin_id, key)
			)`,
			`CREATE INDEX IF NOT EXISTS idx_plugin_kv_plugin ON plugin_kv(plugin_id)`,
			// Non-secret schema-driven plugin configuration values (type="secret" fields live strictly in OS keyring).
			`CREATE TABLE IF NOT EXISTS plugin_settings (
				plugin_id  TEXT NOT NULL,
				key        TEXT NOT NULL,
				value      TEXT NOT NULL,
				updated_at INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (plugin_id, key)
			)`,
		},
	},
	{
		version: 3,
		name:    "plugin_marketplace",
		statements: []string{
			// User-subscribed plugin marketplace feeds (HTTPS indexes or optional offline builtin demo feed).
			`CREATE TABLE IF NOT EXISTS market_sources (
				id              TEXT PRIMARY KEY,
				url             TEXT NOT NULL UNIQUE,
				name            TEXT NOT NULL DEFAULT '',
				homepage        TEXT NOT NULL DEFAULT '',
				enabled         INTEGER NOT NULL DEFAULT 1,
				sort_order      INTEGER NOT NULL DEFAULT 0,
				etag            TEXT NOT NULL DEFAULT '',
				last_modified   TEXT NOT NULL DEFAULT '',
				last_fetched_at INTEGER NOT NULL DEFAULT 0,
				last_error      TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE INDEX IF NOT EXISTS idx_market_sources_order ON market_sources(sort_order ASC, id ASC)`,
			// Provenance metadata for plugins installed via a marketplace source (never stores secrets).
			`CREATE TABLE IF NOT EXISTS plugin_origins (
				plugin_id    TEXT PRIMARY KEY,
				source_id    TEXT NOT NULL DEFAULT '',
				source_name  TEXT NOT NULL DEFAULT '',
				version      TEXT NOT NULL DEFAULT '',
				sha256       TEXT NOT NULL DEFAULT '',
				signed       INTEGER NOT NULL DEFAULT 0,
				installed_at INTEGER NOT NULL DEFAULT 0
			)`,
		},
	},
	{
		version: 4,
		name:    "playlist_item_dedupe",
		statements: []string{
			// Re-adding a track used to append another playlist_items row. Keep the oldest
			// entry per (playlist, track) and remove the redundant copies so existing
			// libraries match the new invariant without touching track metadata.
			`DELETE FROM playlist_items
				WHERE id NOT IN (
					SELECT MIN(id) FROM playlist_items GROUP BY playlist_id, track_key
				)`,
			// Backstop for every current and future insert path (imports included).
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_playlist_items_unique_track
				ON playlist_items(playlist_id, track_key)`,
		},
	},
	{
		version: 5,
		name:    "track_downloads",
		statements: []string{
			// Download state is machine-specific and must survive source removal or
			// plugin uninstall, so it is keyed only by track_key without foreign keys.
			`CREATE TABLE IF NOT EXISTS track_downloads (
				track_key        TEXT PRIMARY KEY,
				source_id        TEXT NOT NULL DEFAULT '',
				item_id          TEXT NOT NULL DEFAULT '',
				title            TEXT NOT NULL DEFAULT '',
				artist           TEXT NOT NULL DEFAULT '',
				album            TEXT NOT NULL DEFAULT '',
				duration_ms      INTEGER NOT NULL DEFAULT 0,
				quality          TEXT NOT NULL DEFAULT '',
				actual_quality   TEXT NOT NULL DEFAULT '',
				format           TEXT NOT NULL DEFAULT '',
				bitrate          INTEGER NOT NULL DEFAULT 0,
				file_path        TEXT NOT NULL DEFAULT '',
				file_size        INTEGER NOT NULL DEFAULT 0,
				downloaded_bytes INTEGER NOT NULL DEFAULT 0,
				total_bytes      INTEGER NOT NULL DEFAULT 0,
				status           TEXT NOT NULL DEFAULT 'completed'
					CHECK (status IN ('queued','downloading','completed','failed')),
				error            TEXT NOT NULL DEFAULT '',
				created_at       INTEGER NOT NULL DEFAULT 0,
				updated_at       INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE INDEX IF NOT EXISTS idx_track_downloads_status
				ON track_downloads(status, updated_at DESC)`,
		},
	},
	{version: 6, name: "personal_artwork", statements: []string{
		`CREATE TABLE IF NOT EXISTS cover_overrides (track_key TEXT PRIMARY KEY, filename TEXT NOT NULL)`,
		`CREATE VIEW IF NOT EXISTS display_tracks AS SELECT t.track_key,t.source_id,t.item_id,t.title,t.artist,t.album,t.album_artist,t.duration_ms,
 COALESCE(o.filename,t.cover_ref) AS cover_ref,t.replay_gain_db,t.extra_json,t.available,t.updated_at
 FROM tracks t LEFT JOIN cover_overrides o ON t.track_key=o.track_key`,
	}},
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.Execute(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("store: ensure schema_migrations: %w", err)
	}
	applied, err := s.appliedVersions(ctx)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		batch := make([]sqlite.Statement, 0, len(m.statements)+1)
		for _, stmt := range m.statements {
			batch = append(batch, sqlite.Statement{SQL: stmt})
		}
		batch = append(batch, sqlite.Statement{
			SQL:  `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
			Args: []any{m.version, m.name, now},
		})
		if _, err := s.db.Transaction(ctx, batch); err != nil {
			return fmt.Errorf("store: apply migration v%d (%s): %w", m.version, m.name, err)
		}
	}
	return nil
}

func (s *Store) appliedVersions(ctx context.Context) (map[int64]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("store: read schema_migrations: %w", err)
	}
	applied := make(map[int64]bool, len(rows.Values))
	for _, row := range rows.Values {
		if len(row) == 0 {
			continue
		}
		v, ok := row[0].(int64)
		if !ok {
			return nil, fmt.Errorf("store: unexpected migration version type %T", row[0])
		}
		applied[v] = true
	}
	return applied, nil
}

// SchemaVersion returns the highest applied migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int64, error) {
	rows, err := s.db.Query(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`)
	if err != nil {
		return 0, fmt.Errorf("store: query schema version: %w", err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	v, ok := rows.Values[0][0].(int64)
	if !ok {
		return 0, fmt.Errorf("store: unexpected schema version type %T", rows.Values[0][0])
	}
	return v, nil
}
