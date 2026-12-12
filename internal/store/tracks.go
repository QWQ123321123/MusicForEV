package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"musicforev/internal/domain"
)

const kvKeyPlaybackSession = "playback_session"

// SyncLocalTracks upserts scanned local tracks into tracks/track_user_meta inside one transaction,
// marking absent local tracks unavailable without deleting user-owned metadata.
func (s *Store) SyncLocalTracks(ctx context.Context, tracks []domain.Track) error {
	now := time.Now().Unix()
	existingRows, err := s.db.Query(ctx, `SELECT track_key FROM tracks WHERE source_id = ? AND available = 1`, "local")
	if err != nil {
		return fmt.Errorf("store: list existing local tracks: %w", err)
	}
	found := make(map[domain.TrackKey]bool, len(tracks))
	batch := make([]sqlite.Statement, 0, len(tracks)*2+len(existingRows.Values))

	for _, tr := range tracks {
		found[tr.Key] = true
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
					cover_ref = excluded.cover_ref,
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

	for _, row := range existingRows.Values {
		if len(row) == 0 {
			continue
		}
		keyStr, ok := row[0].(string)
		if !ok || found[domain.TrackKey(keyStr)] {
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
		FROM tracks t
		INNER JOIN track_user_meta m ON m.track_key = t.track_key
		WHERE m.in_library = 1 AND t.available = 1
		ORDER BY LOWER(t.artist) ASC, LOWER(t.album) ASC, LOWER(t.title) ASC`)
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
			FROM tracks WHERE track_key IN (` + strings.Join(placeholders, ",") + `) AND available = 1`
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

// LoadPlaybackSession retrieves the last saved playback queue and playhead state, falling back safely on corruption.
func (s *Store) LoadPlaybackSession(ctx context.Context) (domain.PlaybackSession, error) {
	raw, found, err := s.getKV(ctx, kvKeyPlaybackSession)
	if err != nil || !found {
		return domain.DefaultPlaybackSession(), err
	}
	session := domain.DefaultPlaybackSession()
	if err := json.Unmarshal([]byte(raw), &session); err != nil {
		return domain.DefaultPlaybackSession(), nil
	}
	return session.Normalize(), nil
}

// SavePlaybackSession writes normalized playback queue and playhead state to SQLite.
func (s *Store) SavePlaybackSession(ctx context.Context, session domain.PlaybackSession) error {
	norm := session.Normalize()
	payload, err := json.Marshal(norm)
	if err != nil {
		return fmt.Errorf("store: marshal playback session: %w", err)
	}
	return s.setKV(ctx, kvKeyPlaybackSession, string(payload))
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
