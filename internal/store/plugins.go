package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"musicforev/internal/domain"
)

// ErrPluginKVQuotaExceeded reports that writing a key would push a plugin over its isolated storage cap.
var ErrPluginKVQuotaExceeded = errors.New("plugin storage quota exceeded")

// GetPluginKV reads a single non-secret KV value scoped strictly to pluginID.
func (s *Store) GetPluginKV(ctx context.Context, pluginID, key string) (string, bool, error) {
	rows, err := s.db.Query(ctx, `SELECT value FROM plugin_kv WHERE plugin_id = ? AND key = ?`, pluginID, key)
	if err != nil {
		return "", false, fmt.Errorf("store: get plugin kv: %w", err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return "", false, nil
	}
	val, ok := rows.Values[0][0].(string)
	if !ok {
		return "", false, fmt.Errorf("store: unexpected plugin kv type %T", rows.Values[0][0])
	}
	return val, true, nil
}

// SetPluginKV persists key/value under pluginID after enforcing quotaBytes across all keys of that plugin.
func (s *Store) SetPluginKV(ctx context.Context, pluginID, key, value string, quotaBytes int) error {
	if pluginID == "" || key == "" {
		return errors.New("store: plugin_id and key are required")
	}
	if quotaBytes <= 0 {
		quotaBytes = domain.DefaultPluginKVQuotaBytes
	}
	entrySize := int64(len(key) + len(value))
	rows, err := s.db.Query(ctx, `SELECT COALESCE(SUM(size_bytes), 0) FROM plugin_kv WHERE plugin_id = ? AND key != ?`, pluginID, key)
	if err != nil {
		return fmt.Errorf("store: measure plugin kv quota: %w", err)
	}
	var otherBytes int64
	if len(rows.Values) > 0 && len(rows.Values[0]) > 0 {
		otherBytes = asInt64(rows.Values[0][0])
	}
	if otherBytes+entrySize > int64(quotaBytes) {
		return fmt.Errorf("%w: limit %d bytes", ErrPluginKVQuotaExceeded, quotaBytes)
	}
	_, err = s.db.Execute(ctx, `INSERT INTO plugin_kv (plugin_id, key, value, size_bytes, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(plugin_id, key) DO UPDATE SET
			value = excluded.value,
			size_bytes = excluded.size_bytes,
			updated_at = excluded.updated_at`,
		pluginID, key, value, entrySize, time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("store: set plugin kv: %w", err)
	}
	return nil
}

// DeletePluginKV removes one key belonging strictly to pluginID.
func (s *Store) DeletePluginKV(ctx context.Context, pluginID, key string) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM plugin_kv WHERE plugin_id = ? AND key = ?`, pluginID, key); err != nil {
		return fmt.Errorf("store: delete plugin kv: %w", err)
	}
	return nil
}

// LoadPluginSettings reads all persisted non-secret configuration values for pluginID.
func (s *Store) LoadPluginSettings(ctx context.Context, pluginID string) (map[string]string, error) {
	rows, err := s.db.Query(ctx, `SELECT key, value FROM plugin_settings WHERE plugin_id = ?`, pluginID)
	if err != nil {
		return nil, fmt.Errorf("store: load plugin settings: %w", err)
	}
	out := make(map[string]string, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 2 {
			continue
		}
		k := asString(r[0])
		if k != "" {
			out[k] = asString(r[1])
		}
	}
	return out, nil
}

// SavePluginSettings atomically writes non-secret settings for pluginID.
// Callers must filter out any field declared with type="secret" before invoking this method.
func (s *Store) SavePluginSettings(ctx context.Context, pluginID string, values map[string]string) error {
	if pluginID == "" {
		return errors.New("store: plugin_id is required")
	}
	now := time.Now().Unix()
	batch := make([]sqlite.Statement, 0, len(values)+1)
	batch = append(batch, sqlite.Statement{
		SQL:  `DELETE FROM plugin_settings WHERE plugin_id = ?`,
		Args: []any{pluginID},
	})
	for k, v := range values {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		batch = append(batch, sqlite.Statement{
			SQL:  `INSERT INTO plugin_settings (plugin_id, key, value, updated_at) VALUES (?, ?, ?, ?)`,
			Args: []any{pluginID, k, v, now},
		})
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: save plugin settings: %w", err)
	}
	return nil
}

// DeletePluginState drops source-local KV and non-secret plugin settings upon uninstall.
// It intentionally leaves track_user_meta, tags, playlists, and play_events completely untouched.
func (s *Store) DeletePluginState(ctx context.Context, pluginID string) error {
	if pluginID == "" {
		return nil
	}
	now := time.Now().Unix()
	batch := []sqlite.Statement{
		{SQL: `DELETE FROM plugin_kv WHERE plugin_id = ?`, Args: []any{pluginID}},
		{SQL: `DELETE FROM plugin_settings WHERE plugin_id = ?`, Args: []any{pluginID}},
		{SQL: `DELETE FROM plugin_origins WHERE plugin_id = ?`, Args: []any{pluginID}},
		{SQL: `UPDATE tracks SET available = 0, updated_at = ? WHERE source_id = ?`, Args: []any{now, pluginID}},
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: delete plugin state: %w", err)
	}
	return nil
}

// UpsertCachedTracks caches source-provided track metadata in tracks without creating or modifying track_user_meta.
// This preserves the "audition does not pollute personal library" contract while keeping playback session restore working.
func (s *Store) UpsertCachedTracks(ctx context.Context, tracks []domain.Track) error {
	if len(tracks) == 0 {
		return nil
	}
	now := time.Now().Unix()
	batch := make([]sqlite.Statement, 0, len(tracks))
	for _, tr := range tracks {
		if tr.Key == "" || tr.SourceID == "" || tr.ItemID == "" {
			continue
		}
		extra := tr.ExtraJSON
		if strings.TrimSpace(extra) == "" {
			extra = "{}"
		}
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO tracks (
				track_key, source_id, item_id, title, artist, album, album_artist,
				duration_ms, cover_ref, replay_gain_db, extra_json, available, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)
			ON CONFLICT(track_key) DO UPDATE SET
				title = excluded.title,
				artist = excluded.artist,
				album = excluded.album,
				album_artist = excluded.album_artist,
				duration_ms = excluded.duration_ms,
				cover_ref = excluded.cover_ref,
				replay_gain_db = excluded.replay_gain_db,
				extra_json = excluded.extra_json,
				available = 1,
				updated_at = excluded.updated_at`,
			Args: []any{
				string(tr.Key), tr.SourceID, tr.ItemID, tr.Title, tr.Artist, tr.Album, tr.AlbumArtist,
				tr.DurationMS, sanitizePersistableCoverRef(tr.CoverRef), tr.ReplayGainDB, extra, now,
			},
		})
	}
	if len(batch) == 0 {
		return nil
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: upsert cached tracks: %w", err)
	}
	return nil
}

// SearchLibraryTracks performs parameterized FTS5/LIKE search over available in-library tracks.
func (s *Store) SearchLibraryTracks(ctx context.Context, query string, limit int) ([]domain.Track, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	// Quote user input so FTS5 operators cannot throw syntax errors or alter query semantics.
	ftsExpr := `"` + strings.ReplaceAll(q, `"`, `""`) + `"*`
	rows, err := s.db.Query(ctx, `SELECT
		t.track_key, t.source_id, t.item_id, t.title, t.artist, t.album, t.album_artist,
		t.duration_ms, t.cover_ref, t.replay_gain_db, t.extra_json, t.available, t.updated_at
		FROM display_tracks t
		INNER JOIN tracks_fts f ON f.rowid = t.rowid
		INNER JOIN track_user_meta m ON m.track_key = t.track_key
		WHERE m.in_library = 1 AND t.available = 1 AND tracks_fts MATCH ?
		LIMIT ?`, ftsExpr, limit)
	if err == nil && len(rows.Values) > 0 {
		return decodeTracks(rows.Values), nil
	}
	// Substring fallback handles CJK substrings where default unicode61 tokenization needs a mid-token match.
	likePattern := "%" + escapeLike(q) + "%"
	rows, err = s.db.Query(ctx, `SELECT
		t.track_key, t.source_id, t.item_id, t.title, t.artist, t.album, t.album_artist,
		t.duration_ms, t.cover_ref, t.replay_gain_db, t.extra_json, t.available, t.updated_at
		FROM display_tracks t
		INNER JOIN track_user_meta m ON m.track_key = t.track_key
		WHERE m.in_library = 1 AND t.available = 1
			AND (t.title LIKE ? ESCAPE '\' OR t.artist LIKE ? ESCAPE '\' OR t.album LIKE ? ESCAPE '\')
		ORDER BY LOWER(t.title) ASC
		LIMIT ?`, likePattern, likePattern, likePattern, limit)
	if err != nil {
		return nil, fmt.Errorf("store: search library tracks: %w", err)
	}
	return decodeTracks(rows.Values), nil
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// GetCachedLyrics fetches a cached normalized LyricDocument for key.
func (s *Store) GetCachedLyrics(ctx context.Context, key domain.TrackKey) (*domain.LyricDocument, bool, error) {
	rows, err := s.db.Query(ctx, `SELECT lyric_source_id, format, content_json, selected_manually
		FROM lyrics_cache WHERE track_key = ?`, string(key))
	if err != nil {
		return nil, false, fmt.Errorf("store: get cached lyrics: %w", err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) < 4 {
		return nil, false, nil
	}
	row := rows.Values[0]
	var doc domain.LyricDocument
	if err := json.Unmarshal([]byte(asString(row[2])), &doc); err != nil {
		return nil, false, nil
	}
	doc.TrackKey = key
	if doc.SourceID == "" {
		doc.SourceID = asString(row[0])
	}
	if doc.Format == "" {
		doc.Format = domain.LyricFormat(asString(row[1]))
	}
	doc.SelectedManually = asInt64(row[3]) != 0
	return &doc, true, nil
}

// SaveCachedLyrics persists a normalized LyricDocument in lyrics_cache.
func (s *Store) SaveCachedLyrics(ctx context.Context, doc domain.LyricDocument) error {
	if doc.TrackKey == "" {
		return errors.New("store: lyric document track_key is required")
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("store: marshal lyrics doc: %w", err)
	}
	manual := int64(0)
	if doc.SelectedManually {
		manual = 1
	}
	_, err = s.db.Execute(ctx, `INSERT INTO lyrics_cache (
			track_key, lyric_source_id, format, content_json, selected_manually, updated_at
		) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(track_key) DO UPDATE SET
			lyric_source_id = excluded.lyric_source_id,
			format = excluded.format,
			content_json = excluded.content_json,
			selected_manually = excluded.selected_manually,
			updated_at = excluded.updated_at`,
		string(doc.TrackKey), doc.SourceID, string(doc.Format), string(raw), manual, time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("store: save cached lyrics: %w", err)
	}
	return nil
}

// DeleteCachedLyrics removes the cached lyric entry for key so the next load refreshes from providers.
func (s *Store) DeleteCachedLyrics(ctx context.Context, key domain.TrackKey) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM lyrics_cache WHERE track_key = ?`, string(key)); err != nil {
		return fmt.Errorf("store: delete cached lyrics: %w", err)
	}
	return nil
}
