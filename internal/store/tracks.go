package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"musicforev/internal/domain"
)

const kvKeyPlaybackSession = "playback_session"

// SyncLocalTracks upserts scanned local tracks into tracks/track_user_meta inside one transaction,
// marking absent local tracks unavailable without deleting user-owned metadata.
func (s *Store) SyncLocalTracks(ctx context.Context, tracks []domain.Track) error {
	return s.SyncLocalTracksWithCovers(ctx, tracks, "")
}

// SyncLocalTracksWithCovers also checks retained artwork against the active cache.
func (s *Store) SyncLocalTracksWithCovers(ctx context.Context, tracks []domain.Track, coversDir string) error {
	return s.SyncIncremental(ctx, tracks, coversDir, nil)
}

// LocalScanIndex reads source artwork, not personal overrides.
func (s *Store) LocalScanIndex(ctx context.Context) (map[domain.TrackKey]domain.Track, error) {
	rows, err := s.db.Query(ctx, `SELECT track_key,source_id,item_id,title,artist,album,album_artist,duration_ms,cover_ref,replay_gain_db,extra_json,available,updated_at FROM tracks WHERE source_id='local' AND available=1`)
	if err != nil {
		return nil, err
	}
	out := make(map[domain.TrackKey]domain.Track, len(rows.Values))
	for _, tr := range decodeTracks(rows.Values) {
		out[tr.Key] = tr
	}
	return out, nil
}

func (s *Store) SyncIncremental(ctx context.Context, tracks []domain.Track, coversDir string, reused map[domain.TrackKey]bool) error {
	now := time.Now().Unix()
	existingRows, err := s.db.Query(ctx, `SELECT track_key, cover_ref, available FROM tracks WHERE source_id = ?`, "local")
	if err != nil {
		return fmt.Errorf("store: list existing local tracks: %w", err)
	}
	scannedCovers := make(map[domain.TrackKey]string, len(tracks))
	batch := make([]sqlite.Statement, 0, max(0, len(tracks)-len(reused))*2)

	for _, tr := range tracks {
		scannedCovers[tr.Key] = tr.CoverRef
		if reused[tr.Key] {
			continue
		}
		extra := tr.ExtraJSON
		if strings.TrimSpace(extra) == "" {
			extra = "{}"
		}
		avail := int64(0)
		if tr.Available {
			avail = 1
		}
		updated := tr.UpdatedAt.Unix()
		if tr.UpdatedAt.IsZero() {
			updated = now
		}
		batch = append(batch,
			sqlite.Statement{
				SQL: `INSERT INTO tracks (
					track_key, source_id, item_id, title, artist, album, album_artist,
					duration_ms, cover_ref, replay_gain_db, extra_json, available, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(track_key) DO UPDATE SET
					title = excluded.title,
					artist = excluded.artist,
					album = excluded.album,
					album_artist = excluded.album_artist,
					duration_ms = excluded.duration_ms,
					cover_ref = CASE
						WHEN excluded.cover_ref != '' THEN excluded.cover_ref
						WHEN tracks.title = excluded.title AND tracks.artist = excluded.artist
							AND tracks.album = excluded.album AND tracks.duration_ms = excluded.duration_ms
							THEN tracks.cover_ref
						ELSE '' END,
					replay_gain_db = excluded.replay_gain_db,
					extra_json = excluded.extra_json,
					available = excluded.available,
					updated_at = excluded.updated_at`,
				Args: []any{
					string(tr.Key), tr.SourceID, tr.ItemID, tr.Title, tr.Artist, tr.Album, tr.AlbumArtist,
					tr.DurationMS, tr.CoverRef, tr.ReplayGainDB, extra, avail, updated,
				},
			},
			sqlite.Statement{
				SQL: `INSERT INTO track_user_meta (track_key, in_library, added_at)
					VALUES (?, 1, ?)
					ON CONFLICT(track_key) DO UPDATE SET
						in_library = 1,
						added_at = COALESCE(track_user_meta.added_at, excluded.added_at)`,
				Args: []any{string(tr.Key), now},
			},
		)
	}

	missing := make(map[string]bool)
	for _, row := range existingRows.Values {
		keyStr, oldRef := asString(row[0]), asString(row[1])
		if ref, found := scannedCovers[domain.TrackKey(keyStr)]; found {
			if coversDir == "" || ref != "" || oldRef == "" {
				continue
			}
			if _, checked := missing[oldRef]; !checked {
				if err := ctx.Err(); err != nil {
					return err
				}
				path, err := ResolveWallpaperFile(coversDir, oldRef)
				info, statErr := os.Stat(path)
				missing[oldRef] = err != nil || os.IsNotExist(statErr) || (statErr == nil && (!info.Mode().IsRegular() || info.Size() == 0))
			}
			if missing[oldRef] {
				batch = append(batch, sqlite.Statement{
					SQL:  `UPDATE tracks SET cover_ref = '' WHERE track_key = ? AND cover_ref = ?`,
					Args: []any{keyStr, oldRef},
				})
			}
			continue
		}
		if asInt64(row[2]) == 0 {
			continue
		}
		batch = append(batch, sqlite.Statement{
			SQL:  `UPDATE tracks SET available = 0, updated_at = ? WHERE track_key = ?`,
			Args: []any{now, keyStr},
		})
	}
	if len(batch) == 0 {
		return nil
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: sync local tracks: %w", err)
	}
	return nil
}

// ListLibraryTracks returns available tracks that belong to the user's library.
func (s *Store) ListLibraryTracks(ctx context.Context) ([]domain.Track, error) {
	rows, err := s.db.Query(ctx, `SELECT
		t.track_key, t.source_id, t.item_id, t.title, t.artist, t.album, t.album_artist,
		t.duration_ms, t.cover_ref, t.replay_gain_db, t.extra_json, t.available, t.updated_at
		FROM display_tracks t
		INNER JOIN track_user_meta m ON m.track_key = t.track_key
		WHERE m.in_library = 1 AND t.available = 1
		ORDER BY LOWER(t.artist) ASC, LOWER(t.album) ASC, LOWER(t.title) ASC,t.track_key ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list library tracks: %w", err)
	}
	return decodeTracks(rows.Values), nil
}

// GetTracksByKeys returns tracks indexed by TrackKey using parameterized placeholders.
func (s *Store) GetTracksByKeys(ctx context.Context, keys []domain.TrackKey) (map[domain.TrackKey]domain.Track, error) {
	out := make(map[domain.TrackKey]domain.Track, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	const chunkSize = 200
	for start := 0; start < len(keys); start += chunkSize {
		end := min(start+chunkSize, len(keys))
		slice := keys[start:end]
		placeholders := make([]string, len(slice))
		args := make([]any, len(slice))
		for i, k := range slice {
			placeholders[i] = "?"
			args[i] = string(k)
		}
		query := `SELECT
			track_key, source_id, item_id, title, artist, album, album_artist,
			duration_ms, cover_ref, replay_gain_db, extra_json, available, updated_at
			FROM display_tracks WHERE track_key IN (` + strings.Join(placeholders, ",") + `) AND available = 1`
		rows, err := s.db.Query(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("store: get tracks by keys: %w", err)
		}
		for _, tr := range decodeTracks(rows.Values) {
			out[tr.Key] = tr
		}
	}
	return out, nil
}

// GetTrackAudioPrefs loads user-owned loudness offset and A-B loop bookmarks for key.
func (s *Store) GetTrackAudioPrefs(ctx context.Context, key domain.TrackKey) (domain.TrackAudioPrefs, error) {
	rows, err := s.db.Query(ctx, `SELECT gain_offset_db, loop_start_ms, loop_end_ms
		FROM track_user_meta WHERE track_key = ?`, string(key))
	if err != nil {
		return domain.TrackAudioPrefs{}, fmt.Errorf("store: read track audio prefs: %w", err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) < 3 {
		return domain.TrackAudioPrefs{}, nil
	}
	row := rows.Values[0]
	prefs := domain.TrackAudioPrefs{
		GainOffsetDB: asFloat64(row[0]),
		LoopStartMS:  asInt64(row[1]),
		LoopEndMS:    asInt64(row[2]),
	}
	return prefs.Normalize(), nil
}

// UpdateTrackAudioPrefs upserts per-track loudness offset and A-B loop bookmarks without altering in_library unless creating a record.
func (s *Store) UpdateTrackAudioPrefs(ctx context.Context, key domain.TrackKey, prefs domain.TrackAudioPrefs) error {
	norm := prefs.Normalize()
	_, err := s.db.Execute(ctx, `INSERT INTO track_user_meta (track_key, gain_offset_db, loop_start_ms, loop_end_ms)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(track_key) DO UPDATE SET
			gain_offset_db = excluded.gain_offset_db,
			loop_start_ms = excluded.loop_start_ms,
			loop_end_ms = excluded.loop_end_ms`,
		string(key), norm.GainOffsetDB, norm.LoopStartMS, norm.LoopEndMS,
	)
	if err != nil {
		return fmt.Errorf("store: save track audio prefs: %w", err)
	}
	return nil
}

// FillLocalCover commits only while the original song still lacks artwork.
// A late search must not overwrite a newer scan or a replacement at the same path.
func (s *Store) FillLocalCover(ctx context.Context, tr domain.Track, name string) (bool, error) {
	if name == "" || tr.Key == "" || tr.SourceID != "local" || strings.ContainsAny(name, `/\:`) {
		return false, nil
	}
	r, err := s.db.Execute(ctx, `UPDATE tracks SET cover_ref = ?
		WHERE track_key = ? AND source_id = 'local' AND available = 1 AND cover_ref = '' AND NOT EXISTS (SELECT 1 FROM cover_overrides WHERE track_key=tracks.track_key)
			AND title = ? AND artist = ? AND album = ? AND duration_ms = ?`,
		name, string(tr.Key), tr.Title, tr.Artist, tr.Album, tr.DurationMS)
	return r.Changes > 0, err
}

// UpdateTrackCoverRef persists a resolved local cover cache filename for track key.
// Empty refs are ignored so a failed lookup never clears existing artwork.
func (s *Store) UpdateTrackCoverRef(ctx context.Context, key domain.TrackKey, coverRef string) error {
	ref := sanitizePersistableCoverRef(coverRef)
	if key == "" || ref == "" {
		return nil
	}
	_, err := s.db.Execute(ctx, `UPDATE tracks SET cover_ref = ? WHERE track_key = ?`, ref, string(key))
	if err != nil {
		return fmt.Errorf("store: update track cover: %w", err)
	}
	return nil
}

// GetTrackLyricOffsetMS loads the user-owned per-track lyric time offset (milliseconds).
func (s *Store) GetTrackLyricOffsetMS(ctx context.Context, key domain.TrackKey) (int64, error) {
	if key == "" {
		return 0, nil
	}
	rows, err := s.db.Query(ctx, `SELECT lyric_offset_ms FROM track_user_meta WHERE track_key = ?`, string(key))
	if err != nil {
		return 0, fmt.Errorf("store: read lyric offset: %w", err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) < 1 {
		return 0, nil
	}
	return clampLyricOffsetMS(asInt64(rows.Values[0][0])), nil
}

// UpdateTrackLyricOffsetMS persists a user-owned per-track lyric time offset without deleting or altering in_library.
func (s *Store) UpdateTrackLyricOffsetMS(ctx context.Context, key domain.TrackKey, offsetMS int64) error {
	if key == "" {
		return nil
	}
	clamped := clampLyricOffsetMS(offsetMS)
	_, err := s.db.Execute(ctx, `INSERT INTO track_user_meta (track_key, lyric_offset_ms)
		VALUES (?, ?)
		ON CONFLICT(track_key) DO UPDATE SET
			lyric_offset_ms = excluded.lyric_offset_ms`,
		string(key), clamped,
	)
	if err != nil {
		return fmt.Errorf("store: save lyric offset: %w", err)
	}
	return nil
}

func clampLyricOffsetMS(ms int64) int64 {
	if ms < domain.MinLyricOffsetMS {
		return domain.MinLyricOffsetMS
	}
	if ms > domain.MaxLyricOffsetMS {
		return domain.MaxLyricOffsetMS
	}
	return ms
}

const checkpointKey = "playback_checkpoint"

func (s *Store) LoadPlaybackSession(ctx context.Context) (domain.PlaybackSession, error) {
	session, _, err := s.LoadRecoverableSession(ctx)
	return session, err
}

func (s *Store) LoadRecoverableSession(ctx context.Context) (domain.PlaybackSession, bool, error) {
	for _, key := range []string{checkpointKey, kvKeyPlaybackSession} {
		raw, found, err := s.getKV(ctx, key)
		if err != nil {
			return domain.DefaultPlaybackSession(), false, err
		}
		if !found {
			continue
		}
		session := domain.DefaultPlaybackSession()
		session.SchemaVersion = 0
		if json.Unmarshal([]byte(raw), &session) != nil {
			continue
		}
		if key == checkpointKey && (session.SchemaVersion != domain.SessionSchemaVersion || len(session.QueueKeys) == 0 || session.CurrentIndex < 0 || session.CurrentIndex >= len(session.QueueKeys)) {
			continue
		}
		return session.Normalize(), key == checkpointKey, nil
	}
	return domain.DefaultPlaybackSession(), false, nil
}

func (s *Store) SaveCheckpoint(ctx context.Context, session domain.PlaybackSession) error {
	if len(session.QueueKeys) == 0 {
		// Simply deleting the checkpoint would resurrect the previous queue on restart.
		return s.SavePlaybackSession(ctx, session)
	}
	raw, err := json.Marshal(session.Normalize())
	if err != nil {
		return err
	}
	return s.setKV(ctx, checkpointKey, string(raw))
}

// On clean exit, commit the final queue and retire the checkpoint atomically.
func (s *Store) SavePlaybackSession(ctx context.Context, session domain.PlaybackSession) error {
	raw, err := json.Marshal(session.Normalize())
	if err != nil {
		return err
	}
	_, err = s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `INSERT OR REPLACE INTO kv_settings(key,value,updated_at) VALUES (?,?,?)`, Args: []any{kvKeyPlaybackSession, string(raw), time.Now().Unix()}},
		{SQL: `DELETE FROM kv_settings WHERE key=?`, Args: []any{checkpointKey}},
	})
	return err
}

func decodeTracks(rows [][]any) []domain.Track {
	tracks := make([]domain.Track, 0, len(rows))
	for _, r := range rows {
		if len(r) < 13 {
			continue
		}
		tracks = append(tracks, domain.Track{
			Key:          domain.TrackKey(asString(r[0])),
			SourceID:     asString(r[1]),
			ItemID:       asString(r[2]),
			Title:        asString(r[3]),
			Artist:       asString(r[4]),
			Album:        asString(r[5]),
			AlbumArtist:  asString(r[6]),
			DurationMS:   asInt64(r[7]),
			CoverRef:     asString(r[8]),
			ReplayGainDB: asFloat64(r[9]),
			ExtraJSON:    asString(r[10]),
			Available:    asInt64(r[11]) != 0,
			UpdatedAt:    time.Unix(asInt64(r[12]), 0),
		})
	}
	return tracks
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	default:
		return 0
	}
}

func asFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	default:
		return 0
	}
}
