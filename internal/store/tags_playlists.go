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
)

// ListTags returns all tags paired with their count of in-library tracks, sorted alphabetically.
func (s *Store) ListTags(ctx context.Context) ([]domain.TagWithCount, error) {
	rows, err := s.db.Query(ctx, `SELECT
		tg.id, tg.name, tg.color, tg.sort_order, tg.created_at,
		COUNT(CASE WHEN m.in_library = 1 THEN 1 END) AS track_count
		FROM tags tg
		LEFT JOIN track_tags tt ON tt.tag_id = tg.id
		LEFT JOIN track_user_meta m ON m.track_key = tt.track_key
		GROUP BY tg.id
		ORDER BY tg.sort_order ASC, LOWER(tg.name) ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list tags: %w", err)
	}
	out := make([]domain.TagWithCount, 0, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 6 {
			continue
		}
		name := asString(r[1])
		ns, short := domain.SplitTagNamespace(name)
		out = append(out, domain.TagWithCount{
			Tag: domain.Tag{
				ID:        asInt64(r[0]),
				Name:      name,
				Color:     asString(r[2]),
				SortOrder: int(asInt64(r[3])),
				CreatedAt: time.Unix(asInt64(r[4]), 0),
			},
			Namespace:  ns,
			ShortName:  short,
			TrackCount: int(asInt64(r[5])),
		})
	}
	return out, nil
}

// CreateTag creates a new tag (case-insensitively deduplicated, returning the existing record if already present).
func (s *Store) CreateTag(ctx context.Context, name, color string) (domain.Tag, error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return domain.Tag{}, errors.New("标签名称不能为空")
	}
	if utf8.RuneCountInString(clean) > 64 {
		return domain.Tag{}, errors.New("标签名称不能超过 64 个字符")
	}
	existing, err := s.db.Query(ctx, `SELECT id, name, color, sort_order, created_at FROM tags WHERE LOWER(name) = LOWER(?) LIMIT 1`, clean)
	if err != nil {
		return domain.Tag{}, fmt.Errorf("store: lookup existing tag: %w", err)
	}
	if len(existing.Values) > 0 && len(existing.Values[0]) >= 5 {
		r := existing.Values[0]
		return domain.Tag{
			ID:        asInt64(r[0]),
			Name:      asString(r[1]),
			Color:     asString(r[2]),
			SortOrder: int(asInt64(r[3])),
			CreatedAt: time.Unix(asInt64(r[4]), 0),
		}, nil
	}
	now := time.Now().Unix()
	res, err := s.db.Execute(ctx, `INSERT INTO tags (name, color, sort_order, created_at) VALUES (?, ?, 0, ?)`, clean, strings.TrimSpace(color), now)
	if err != nil {
		return domain.Tag{}, fmt.Errorf("store: create tag: %w", err)
	}
	return domain.Tag{
		ID:        res.LastInsertID,
		Name:      clean,
		Color:     strings.TrimSpace(color),
		CreatedAt: time.Unix(now, 0),
	}, nil
}

// RenameTag renames an existing tag after checking length and case-insensitive uniqueness.
func (s *Store) RenameTag(ctx context.Context, id int64, name string) error {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return errors.New("标签名称不能为空")
	}
	if utf8.RuneCountInString(clean) > 64 {
		return errors.New("标签名称不能超过 64 个字符")
	}
	dup, err := s.db.Query(ctx, `SELECT id FROM tags WHERE LOWER(name) = LOWER(?) AND id != ? LIMIT 1`, clean, id)
	if err != nil {
		return fmt.Errorf("store: check duplicate tag: %w", err)
	}
	if len(dup.Values) > 0 {
		return errors.New("已存在同名标签")
	}
	if _, err := s.db.Execute(ctx, `UPDATE tags SET name = ? WHERE id = ?`, clean, id); err != nil {
		return fmt.Errorf("store: rename tag: %w", err)
	}
	return nil
}

// DeleteTag removes a tag definition and cascades its track_tags bindings without deleting tracks.
func (s *Store) DeleteTag(ctx context.Context, id int64) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM tags WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete tag: %w", err)
	}
	return nil
}

// ToggleTrackTag attaches or detaches tagID on track; attaching also collects track into the user's library.
func (s *Store) ToggleTrackTag(ctx context.Context, track domain.Track, tagID int64) (bool, error) {
	if tagID <= 0 {
		return false, domain.ErrNotFound
	}
	norm, err := normalizeTrackIdentity(track)
	if err != nil {
		return false, fmt.Errorf("store: toggle track tag: %w", err)
	}
	rows, err := s.db.Query(ctx, `SELECT 1 FROM track_tags WHERE track_key = ? AND tag_id = ? LIMIT 1`, string(norm.Key), tagID)
	if err != nil {
		return false, fmt.Errorf("store: check track tag: %w", err)
	}
	if len(rows.Values) > 0 {
		if _, err := s.db.Execute(ctx, `DELETE FROM track_tags WHERE track_key = ? AND tag_id = ?`, string(norm.Key), tagID); err != nil {
			return false, fmt.Errorf("store: remove track tag: %w", err)
		}
		return false, nil
	}
	now := time.Now().Unix()
	upStmt, _, err := upsertTrackStmt(norm, trackAvailInt(norm), now)
	if err != nil {
		return false, fmt.Errorf("store: toggle track tag: %w", err)
	}
	batch := []sqlite.Statement{
		upStmt,
		markInLibraryStmt(norm.Key, now),
		{
			SQL:  `INSERT OR IGNORE INTO track_tags (track_key, tag_id, created_at) VALUES (?, ?, ?)`,
			Args: []any{string(norm.Key), tagID, now},
		},
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return false, fmt.Errorf("store: add track tag: %w", err)
	}
	return true, nil
}

// BatchApplyTag attaches (add=true) or removes (add=false) tagID across tracks inside a single SQLite transaction.
func (s *Store) BatchApplyTag(ctx context.Context, tracks []domain.Track, tagID int64, add bool) error {
	if len(tracks) == 0 || tagID <= 0 {
		return nil
	}
	now := time.Now().Unix()
	batch := make([]sqlite.Statement, 0, len(tracks)*3)
	for _, tr := range tracks {
		norm, err := normalizeTrackIdentity(tr)
		if err != nil {
			continue
		}
		if add {
			upStmt, _, err := upsertTrackStmt(norm, trackAvailInt(norm), now)
			if err != nil {
				continue
			}
			batch = append(batch,
				upStmt,
				markInLibraryStmt(norm.Key, now),
				sqlite.Statement{
					SQL:  `INSERT OR IGNORE INTO track_tags (track_key, tag_id, created_at) VALUES (?, ?, ?)`,
					Args: []any{string(norm.Key), tagID, now},
				},
			)
		} else {
			batch = append(batch, sqlite.Statement{
				SQL:  `DELETE FROM track_tags WHERE track_key = ? AND tag_id = ?`,
				Args: []any{string(norm.Key), tagID},
			})
		}
	}
	if len(batch) == 0 {
		return nil
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: batch apply tag: %w", err)
	}
	return nil
}

// ListPlaylists returns every cross-source standard playlist along with its track count,
// total duration, and the artwork of the first item that has a cached cover.
func (s *Store) ListPlaylists(ctx context.Context) ([]domain.PlaylistSummary, error) {
	rows, err := s.db.Query(ctx, `SELECT
		p.id, p.name, p.note, p.created_at, p.updated_at,
		COUNT(pi.id) AS track_count,
		COALESCE(SUM(COALESCE(NULLIF(t.duration_ms, 0), pi.snap_duration_ms)), 0) AS total_ms,
		COALESCE((SELECT t2.cover_ref
			FROM playlist_items pi2
			JOIN display_tracks t2 ON t2.track_key = pi2.track_key
			WHERE pi2.playlist_id = p.id AND t2.cover_ref != ''
			ORDER BY pi2.position ASC, pi2.id ASC LIMIT 1), '') AS cover_ref,
		COALESCE((SELECT t2.source_id
			FROM playlist_items pi2
			JOIN display_tracks t2 ON t2.track_key = pi2.track_key
			WHERE pi2.playlist_id = p.id AND t2.cover_ref != ''
			ORDER BY pi2.position ASC, pi2.id ASC LIMIT 1), '') AS cover_source_id
		FROM playlists p
		LEFT JOIN playlist_items pi ON pi.playlist_id = p.id
		LEFT JOIN display_tracks t ON t.track_key = pi.track_key
		GROUP BY p.id
		ORDER BY p.updated_at DESC, p.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list playlists: %w", err)
	}
	out := make([]domain.PlaylistSummary, 0, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 9 {
			continue
		}
		out = append(out, domain.PlaylistSummary{
			Playlist: domain.Playlist{
				ID:        asInt64(r[0]),
				Name:      asString(r[1]),
				Note:      asString(r[2]),
				CreatedAt: time.Unix(asInt64(r[3]), 0),
				UpdatedAt: time.Unix(asInt64(r[4]), 0),
			},
			TrackCount:      int(asInt64(r[5])),
			TotalDurationMS: asInt64(r[6]),
			CoverRef:        asString(r[7]),
			CoverSourceID:   asString(r[8]),
		})
	}
	return out, nil
}

// CreatePlaylist creates a new standard playlist.
func (s *Store) CreatePlaylist(ctx context.Context, name, note string) (domain.Playlist, error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return domain.Playlist{}, errors.New("歌单名称不能为空")
	}
	if utf8.RuneCountInString(clean) > 80 {
		return domain.Playlist{}, errors.New("歌单名称不能超过 80 个字符")
	}
	now := time.Now().Unix()
	res, err := s.db.Execute(ctx, `INSERT INTO playlists (name, note, created_at, updated_at) VALUES (?, ?, ?, ?)`, clean, strings.TrimSpace(note), now, now)
	if err != nil {
		return domain.Playlist{}, fmt.Errorf("store: create playlist: %w", err)
	}
	ts := time.Unix(now, 0)
	return domain.Playlist{
		ID:        res.LastInsertID,
		Name:      clean,
		Note:      strings.TrimSpace(note),
		CreatedAt: ts,
		UpdatedAt: ts,
	}, nil
}

// RenamePlaylist updates a playlist's display title and timestamp.
func (s *Store) RenamePlaylist(ctx context.Context, id int64, name string) error {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return errors.New("歌单名称不能为空")
	}
	if utf8.RuneCountInString(clean) > 80 {
		return errors.New("歌单名称不能超过 80 个字符")
	}
	if _, err := s.db.Execute(ctx, `UPDATE playlists SET name = ?, updated_at = ? WHERE id = ?`, clean, time.Now().Unix(), id); err != nil {
		return fmt.Errorf("store: rename playlist: %w", err)
	}
	return nil
}

// DeletePlaylist removes a playlist and its item rows without touching track_user_meta or play_events.
func (s *Store) DeletePlaylist(ctx context.Context, id int64) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM playlists WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete playlist: %w", err)
	}
	return nil
}

// ListPlaylistItems loads ordered entries for playlistID, preserving snapshot placeholders when source tracks are unavailable.
func (s *Store) ListPlaylistItems(ctx context.Context, playlistID int64) ([]domain.PlaylistEntry, error) {
	rows, err := s.db.Query(ctx, `SELECT
		pi.id, pi.playlist_id, pi.position, pi.track_key,
		pi.snap_title, pi.snap_artist, pi.snap_album, pi.snap_duration_ms, pi.added_at,
		t.track_key, t.source_id, t.item_id, t.title, t.artist, t.album, t.album_artist,
		t.duration_ms, t.cover_ref, t.replay_gain_db, t.extra_json, t.available, t.updated_at
		FROM playlist_items pi
		LEFT JOIN display_tracks t ON t.track_key = pi.track_key
		WHERE pi.playlist_id = ?
		ORDER BY pi.position ASC, pi.id ASC`, playlistID)
	if err != nil {
		return nil, fmt.Errorf("store: list playlist items: %w", err)
	}
	out := make([]domain.PlaylistEntry, 0, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 22 {
			continue
		}
		entry := domain.PlaylistEntry{
			Item: domain.PlaylistItem{
				ID:             asInt64(r[0]),
				PlaylistID:     asInt64(r[1]),
				Position:       int(asInt64(r[2])),
				TrackKey:       domain.TrackKey(asString(r[3])),
				SnapTitle:      asString(r[4]),
				SnapArtist:     asString(r[5]),
				SnapAlbum:      asString(r[6]),
				SnapDurationMS: asInt64(r[7]),
				AddedAt:        time.Unix(asInt64(r[8]), 0),
			},
		}
		if r[9] != nil {
			tr := domain.Track{
				Key:          domain.TrackKey(asString(r[9])),
				SourceID:     asString(r[10]),
				ItemID:       asString(r[11]),
				Title:        asString(r[12]),
				Artist:       asString(r[13]),
				Album:        asString(r[14]),
				AlbumArtist:  asString(r[15]),
				DurationMS:   asInt64(r[16]),
				CoverRef:     asString(r[17]),
				ReplayGainDB: asFloat64(r[18]),
				ExtraJSON:    asString(r[19]),
				Available:    asInt64(r[20]) != 0,
				UpdatedAt:    time.Unix(asInt64(r[21]), 0),
			}
			entry.Track = &tr
			entry.Available = tr.Available
		}
		out = append(out, entry)
	}
	return out, nil
}

// AddTracksToPlaylist appends tracks (with snapshot copies) that playlistID does not already contain,
// enrolls every supplied track into in_library = 1, and returns how many new playlist entries were created.
// Re-adding an existing track is a no-op for the entry, so one playlist can never show the same track twice.
func (s *Store) AddTracksToPlaylist(ctx context.Context, playlistID int64, tracks []domain.Track) (int, error) {
	if playlistID <= 0 || len(tracks) == 0 {
		return 0, nil
	}
	posRows, err := s.db.Query(ctx, `SELECT COALESCE(MAX(position), -1) FROM playlist_items WHERE playlist_id = ?`, playlistID)
	if err != nil {
		return 0, fmt.Errorf("store: query playlist tail position: %w", err)
	}
	nextPos := int64(0)
	if len(posRows.Values) > 0 && len(posRows.Values[0]) > 0 {
		nextPos = asInt64(posRows.Values[0][0]) + 1
	}
	now := time.Now().Unix()
	batch := make([]sqlite.Statement, 0, len(tracks)*3+1)
	insertResults := make([]int, 0, len(tracks))
	for _, tr := range tracks {
		upStmt, norm, err := upsertTrackStmt(tr, trackAvailInt(tr), now)
		if err != nil {
			continue
		}
		insertResults = append(insertResults, len(batch)+2)
		batch = append(batch,
			upStmt,
			markInLibraryStmt(norm.Key, now),
			sqlite.Statement{
				SQL: `INSERT INTO playlist_items (
					playlist_id, position, track_key, snap_title, snap_artist, snap_album, snap_duration_ms, added_at
				)
				SELECT ?, ?, ?, ?, ?, ?, ?, ?
				WHERE NOT EXISTS (
					SELECT 1 FROM playlist_items WHERE playlist_id = ? AND track_key = ?
				)`,
				Args: []any{playlistID, nextPos, string(norm.Key), norm.Title, norm.Artist, norm.Album, norm.DurationMS, now, playlistID, string(norm.Key)},
			},
		)
		nextPos++
	}
	if len(batch) == 0 {
		return 0, nil
	}
	batch = append(batch, sqlite.Statement{
		SQL:  `UPDATE playlists SET updated_at = ? WHERE id = ?`,
		Args: []any{now, playlistID},
	})
	results, err := s.db.Transaction(ctx, batch)
	if err != nil {
		return 0, fmt.Errorf("store: add tracks to playlist: %w", err)
	}
	added := 0
	for _, idx := range insertResults {
		if idx < len(results) {
			added += int(results[idx].Changes)
		}
	}
	return added, nil
}

// RemovePlaylistItem deletes one entry from playlistID and touches playlists.updated_at.
func (s *Store) RemovePlaylistItem(ctx context.Context, playlistID, itemID int64) error {
	batch := []sqlite.Statement{
		{SQL: `DELETE FROM playlist_items WHERE playlist_id = ? AND id = ?`, Args: []any{playlistID, itemID}},
		{SQL: `UPDATE playlists SET updated_at = ? WHERE id = ?`, Args: []any{time.Now().Unix(), playlistID}},
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: remove playlist item: %w", err)
	}
	return nil
}

// MovePlaylistItem shifts itemID by delta (-1 up, +1 down) within playlistID by swapping canonical slice positions in one transaction.
func (s *Store) MovePlaylistItem(ctx context.Context, playlistID, itemID int64, delta int) error {
	if delta == 0 {
		return nil
	}
	rows, err := s.db.Query(ctx, `SELECT id FROM playlist_items WHERE playlist_id = ? ORDER BY position ASC, id ASC`, playlistID)
	if err != nil {
		return fmt.Errorf("store: load playlist order: %w", err)
	}
	ids := make([]int64, 0, len(rows.Values))
	idx := -1
	for i, r := range rows.Values {
		if len(r) == 0 {
			continue
		}
		id := asInt64(r[0])
		ids = append(ids, id)
		if id == itemID {
			idx = i
		}
	}
	if idx < 0 {
		return nil
	}
	target := idx + delta
	if target < 0 {
		target = 0
	}
	if target >= len(ids) {
		target = len(ids) - 1
	}
	if target == idx {
		return nil
	}
	ids[idx], ids[target] = ids[target], ids[idx]
	batch := make([]sqlite.Statement, 0, len(ids)+1)
	for pos, id := range ids {
		batch = append(batch, sqlite.Statement{
			SQL:  `UPDATE playlist_items SET position = ? WHERE id = ? AND playlist_id = ?`,
			Args: []any{int64(pos), id, playlistID},
		})
	}
	batch = append(batch, sqlite.Statement{
		SQL:  `UPDATE playlists SET updated_at = ? WHERE id = ?`,
		Args: []any{time.Now().Unix(), playlistID},
	})
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: reorder playlist items: %w", err)
	}
	return nil
}
