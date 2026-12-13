package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"musicforev/internal/domain"
)

func normalizeTrackIdentity(tr domain.Track) (domain.Track, error) {
	if tr.Key == "" {
		k, err := domain.FormatTrackKey(tr.SourceID, tr.ItemID)
		if err != nil {
			return tr, err
		}
		tr.Key = k
	}
	src, item, err := tr.Key.Parse()
	if err != nil {
		return tr, err
	}
	if strings.TrimSpace(tr.SourceID) == "" {
		tr.SourceID = src
	}
	if strings.TrimSpace(tr.ItemID) == "" {
		tr.ItemID = item
	}
	if strings.TrimSpace(tr.ExtraJSON) == "" {
		tr.ExtraJSON = "{}"
	}
	tr.CoverRef = sanitizePersistableCoverRef(tr.CoverRef)
	return tr, nil
}

// sanitizePersistableCoverRef prevents auth-bearing remote cover URLs (such as Subsonic token/salt queries)
// from ever being written to SQLite or exported JSON backups.
func sanitizePersistableCoverRef(raw string) string {
	ref := strings.TrimSpace(raw)
	if ref == "" || strings.HasPrefix(ref, domain.LockedCoverPrefix) {
		return ""
	}
	lower := strings.ToLower(ref)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ref
	}
	u, err := url.Parse(ref)
	if err != nil || u.User != nil {
		return ""
	}
	if u.RawQuery != "" {
		q := u.Query()
		for key := range q {
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "t", "s", "p", "u", "token", "auth", "sig", "signature", "key", "api_key", "apikey", "password", "secret", "cookie", "access_token":
				return ""
			}
		}
	}
	return ref
}

func upsertTrackStmt(tr domain.Track, available int64, now int64) (sqlite.Statement, domain.Track, error) {
	norm, err := normalizeTrackIdentity(tr)
	if err != nil {
		return sqlite.Statement{}, domain.Track{}, err
	}
	updated := now
	if !norm.UpdatedAt.IsZero() {
		updated = norm.UpdatedAt.Unix()
	}
	return sqlite.Statement{
		SQL: `INSERT INTO tracks (
			track_key, source_id, item_id, title, artist, album, album_artist,
			duration_ms, cover_ref, replay_gain_db, extra_json, available, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(track_key) DO UPDATE SET
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE tracks.title END,
			artist = CASE WHEN excluded.artist != '' THEN excluded.artist ELSE tracks.artist END,
			album = CASE WHEN excluded.album != '' THEN excluded.album ELSE tracks.album END,
			album_artist = CASE WHEN excluded.album_artist != '' THEN excluded.album_artist ELSE tracks.album_artist END,
			duration_ms = CASE WHEN excluded.duration_ms > 0 THEN excluded.duration_ms ELSE tracks.duration_ms END,
			cover_ref = CASE WHEN excluded.cover_ref != '' THEN excluded.cover_ref ELSE tracks.cover_ref END,
			replay_gain_db = excluded.replay_gain_db,
			extra_json = CASE WHEN excluded.extra_json != '{}' THEN excluded.extra_json ELSE tracks.extra_json END,
			available = excluded.available,
			updated_at = excluded.updated_at`,
		Args: []any{
			string(norm.Key), norm.SourceID, norm.ItemID, norm.Title, norm.Artist, norm.Album, norm.AlbumArtist,
			norm.DurationMS, norm.CoverRef, norm.ReplayGainDB, norm.ExtraJSON, available, updated,
		},
	}, norm, nil
}

func markInLibraryStmt(key domain.TrackKey, now int64) sqlite.Statement {
	return sqlite.Statement{
		SQL: `INSERT INTO track_user_meta (track_key, in_library, added_at)
			VALUES (?, 1, ?)
			ON CONFLICT(track_key) DO UPDATE SET
				in_library = 1,
				added_at = COALESCE(track_user_meta.added_at, excluded.added_at)`,
		Args: []any{string(key), now},
	}
}

func trackAvailInt(tr domain.Track) int64 {
	if tr.Available || tr.SourceID != "local" {
		return 1
	}
	return 0
}

// CollectTrack ensures track metadata is cached and explicitly enrolls it into the user's personal library.
func (s *Store) CollectTrack(ctx context.Context, track domain.Track) error {
	now := time.Now().Unix()
	upStmt, norm, err := upsertTrackStmt(track, trackAvailInt(track), now)
	if err != nil {
		return fmt.Errorf("store: collect track: %w", err)
	}
	batch := []sqlite.Statement{upStmt, markInLibraryStmt(norm.Key, now)}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: collect track transaction: %w", err)
	}
	return nil
}

// RemoveFromLibrary clears in_library without deleting personal annotations or play_events history.
func (s *Store) RemoveFromLibrary(ctx context.Context, key domain.TrackKey) error {
	if key == "" {
		return domain.ErrInvalidTrackKey
	}
	if _, err := s.db.Execute(ctx, `UPDATE track_user_meta SET in_library = 0 WHERE track_key = ?`, string(key)); err != nil {
		return fmt.Errorf("store: remove track from library: %w", err)
	}
	return nil
}

// SetTrackLiked updates liked status; liking an uncollected track automatically collects it into the library.
func (s *Store) SetTrackLiked(ctx context.Context, track domain.Track, liked bool) error {
	now := time.Now().Unix()
	likedInt := int64(0)
	if liked {
		likedInt = 1
	}
	norm, err := normalizeTrackIdentity(track)
	if err != nil {
		return fmt.Errorf("store: set track liked: %w", err)
	}
	if liked {
		upStmt, _, err := upsertTrackStmt(norm, trackAvailInt(norm), now)
		if err != nil {
			return fmt.Errorf("store: set track liked: %w", err)
		}
		batch := []sqlite.Statement{
			upStmt,
			{
				SQL: `INSERT INTO track_user_meta (track_key, in_library, liked, added_at)
					VALUES (?, 1, 1, ?)
					ON CONFLICT(track_key) DO UPDATE SET
						in_library = 1,
						liked = 1,
						added_at = COALESCE(track_user_meta.added_at, excluded.added_at)`,
				Args: []any{string(norm.Key), now},
			},
		}
		if _, err := s.db.Transaction(ctx, batch); err != nil {
			return fmt.Errorf("store: set track liked: %w", err)
		}
		return nil
	}
	if _, err := s.db.Execute(ctx, `UPDATE track_user_meta SET liked = ? WHERE track_key = ?`, likedInt, string(norm.Key)); err != nil {
		return fmt.Errorf("store: unset track liked: %w", err)
	}
	return nil
}

// SetTrackRating persists a 0..5 star rating; positive ratings automatically collect the track into the library.
func (s *Store) SetTrackRating(ctx context.Context, track domain.Track, rating int) error {
	if rating < 0 {
		rating = 0
	}
	if rating > 5 {
		rating = 5
	}
	now := time.Now().Unix()
	norm, err := normalizeTrackIdentity(track)
	if err != nil {
		return fmt.Errorf("store: set track rating: %w", err)
	}
	if rating > 0 {
		upStmt, _, err := upsertTrackStmt(norm, trackAvailInt(norm), now)
		if err != nil {
			return fmt.Errorf("store: set track rating: %w", err)
		}
		batch := []sqlite.Statement{
			upStmt,
			{
				SQL: `INSERT INTO track_user_meta (track_key, in_library, rating, added_at)
					VALUES (?, 1, ?, ?)
					ON CONFLICT(track_key) DO UPDATE SET
						in_library = 1,
						rating = excluded.rating,
						added_at = COALESCE(track_user_meta.added_at, excluded.added_at)`,
				Args: []any{string(norm.Key), int64(rating), now},
			},
		}
		if _, err := s.db.Transaction(ctx, batch); err != nil {
			return fmt.Errorf("store: set track rating: %w", err)
		}
		return nil
	}
	if _, err := s.db.Execute(ctx, `UPDATE track_user_meta SET rating = 0 WHERE track_key = ?`, string(norm.Key)); err != nil {
		return fmt.Errorf("store: clear track rating: %w", err)
	}
	return nil
}

// SetTrackNote saves a personal note for track; non-empty notes automatically collect the track into the library.
func (s *Store) SetTrackNote(ctx context.Context, track domain.Track, note string) error {
	trimmed := strings.TrimSpace(note)
	if len(trimmed) > 2000 {
		trimmed = trimmed[:2000]
	}
	now := time.Now().Unix()
	norm, err := normalizeTrackIdentity(track)
	if err != nil {
		return fmt.Errorf("store: set track note: %w", err)
	}
	if trimmed != "" {
		upStmt, _, err := upsertTrackStmt(norm, trackAvailInt(norm), now)
		if err != nil {
			return fmt.Errorf("store: set track note: %w", err)
		}
		batch := []sqlite.Statement{
			upStmt,
			{
				SQL: `INSERT INTO track_user_meta (track_key, in_library, note, added_at)
					VALUES (?, 1, ?, ?)
					ON CONFLICT(track_key) DO UPDATE SET
						in_library = 1,
						note = excluded.note,
						added_at = COALESCE(track_user_meta.added_at, excluded.added_at)`,
				Args: []any{string(norm.Key), trimmed, now},
			},
		}
		if _, err := s.db.Transaction(ctx, batch); err != nil {
			return fmt.Errorf("store: set track note: %w", err)
		}
		return nil
	}
	if _, err := s.db.Execute(ctx, `UPDATE track_user_meta SET note = '' WHERE track_key = ?`, string(norm.Key)); err != nil {
		return fmt.Errorf("store: clear track note: %w", err)
	}
	return nil
}

// LoadTrackUserSummaries reads lightweight user-owned flags, notes, play counts, and assigned tag IDs indexed by TrackKey.
func (s *Store) LoadTrackUserSummaries(ctx context.Context) (map[domain.TrackKey]domain.TrackUserSummary, error) {
	rows, err := s.db.Query(ctx, `SELECT track_key, in_library, liked, rating, note, play_count FROM track_user_meta`)
	if err != nil {
		return nil, fmt.Errorf("store: load track user meta: %w", err)
	}
	out := make(map[domain.TrackKey]domain.TrackUserSummary, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 6 {
			continue
		}
		key := domain.TrackKey(asString(r[0]))
		if key == "" {
			continue
		}
		out[key] = domain.TrackUserSummary{
			InLibrary: asInt64(r[1]) != 0,
			Liked:     asInt64(r[2]) != 0,
			Rating:    int(asInt64(r[3])),
			Note:      asString(r[4]),
			PlayCount: asInt64(r[5]),
		}
	}
	tagRows, err := s.db.Query(ctx, `SELECT track_key, tag_id FROM track_tags ORDER BY tag_id ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: load track tags: %w", err)
	}
	for _, r := range tagRows.Values {
		if len(r) < 2 {
			continue
		}
		key := domain.TrackKey(asString(r[0]))
		summary := out[key]
		summary.TagIDs = append(summary.TagIDs, asInt64(r[1]))
		out[key] = summary
	}
	return out, nil
}

// FilterLibraryTracks returns in-library tracks matching strictly parameterized tag (AND/OR/NOT), rating, liked, and keyword predicates.
func (s *Store) FilterLibraryTracks(ctx context.Context, filter domain.LibraryFilter) ([]domain.Track, error) {
	clauses := []string{"m.in_library = 1"}
	var args []any
	switch filter.Issue {
	case domain.IssueMissing:
		clauses = append(clauses, "t.available = 0")
	case domain.IssueIncomplete:
		clauses = append(clauses, "(TRIM(t.title) = '' OR TRIM(t.artist) = '' OR TRIM(t.album) = '')")
	case domain.IssueUntagged:
		clauses = append(clauses, "NOT EXISTS (SELECT 1 FROM track_tags tt WHERE tt.track_key=t.track_key)")
	}
	if !filter.IncludeUnavailable && filter.Issue != domain.IssueMissing {
		clauses = append(clauses, "t.available = 1")
	}
	if filter.LikedOnly {
		clauses = append(clauses, "m.liked = 1")
	}
	if filter.MinRating > 0 {
		minR := filter.MinRating
		if minR > 5 {
			minR = 5
		}
		clauses = append(clauses, "m.rating >= ?")
		args = append(args, int64(minR))
	}
	for _, id := range filter.AllTagIDs {
		clauses = append(clauses, "EXISTS (SELECT 1 FROM track_tags tt WHERE tt.track_key = t.track_key AND tt.tag_id = ?)")
		args = append(args, id)
	}
	if len(filter.AnyTagIDs) > 0 {
		ph, pArgs := int64Placeholders(filter.AnyTagIDs)
		clauses = append(clauses, "EXISTS (SELECT 1 FROM track_tags tt WHERE tt.track_key = t.track_key AND tt.tag_id IN ("+ph+"))")
		args = append(args, pArgs...)
	}
	if len(filter.ExcludeTagIDs) > 0 {
		ph, pArgs := int64Placeholders(filter.ExcludeTagIDs)
		clauses = append(clauses, "NOT EXISTS (SELECT 1 FROM track_tags tt WHERE tt.track_key = t.track_key AND tt.tag_id IN ("+ph+"))")
		args = append(args, pArgs...)
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		pat := "%" + escapeLike(strings.ToLower(q)) + "%"
		clauses = append(clauses, `(LOWER(t.title) LIKE ? ESCAPE '\' OR LOWER(t.artist) LIKE ? ESCAPE '\' OR LOWER(t.album) LIKE ? ESCAPE '\')`)
		args = append(args, pat, pat, pat)
	}
	if album := strings.TrimSpace(filter.Album); album != "" {
		clauses = append(clauses, "LOWER(t.album) = LOWER(?)")
		args = append(args, album)
	}
	if artist := strings.TrimSpace(filter.Artist); artist != "" {
		clauses = append(clauses, "LOWER(t.artist) = LOWER(?)")
		args = append(args, artist)
	}
	order := "LOWER(t.artist), LOWER(t.album), LOWER(t.title)"
	switch filter.Sort {
	case domain.SortTitle:
		order = "LOWER(t.title), LOWER(t.artist)"
	case domain.SortRating:
		order = "m.rating DESC, " + order
	case domain.SortDuration:
		order = "t.duration_ms DESC, " + order
	default:
		if filter.Issue == domain.IssueDuplicate {
			order = "LOWER(TRIM(t.artist)), LOWER(TRIM(t.title)), t.duration_ms"
		}
	}
	query := `SELECT
		t.track_key, t.source_id, t.item_id, t.title, t.artist, t.album, t.album_artist,
		t.duration_ms, t.cover_ref, t.replay_gain_db, t.extra_json, t.available, t.updated_at
		FROM display_tracks t
		INNER JOIN track_user_meta m ON m.track_key = t.track_key
		WHERE ` + strings.Join(clauses, " AND ") + `
		ORDER BY ` + order + `, t.track_key`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: filter library tracks: %w", err)
	}
	tracks := decodeTracks(rows.Values)
	if filter.Issue == domain.IssueDuplicate {
		tracks = duplicateCandidates(tracks)
	}
	return tracks, ctx.Err()
}

// Only flag candidates within the current result. Never merge across sources or
// rewrite user data. Avoid fuzzy matches on unknown artists or durations.
func duplicateCandidates(tracks []domain.Track) []domain.Track {
	type identity struct{ artist, title string }
	groups := make(map[identity][]int)
	for i, tr := range tracks {
		k := identity{strings.ToLower(strings.TrimSpace(tr.Artist)), strings.ToLower(strings.TrimSpace(tr.Title))}
		if k.artist != "" && k.title != "" && tr.DurationMS > 0 {
			groups[k] = append(groups[k], i)
		}
	}
	keep := make([]bool, len(tracks))
	for _, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		slices.SortFunc(ids, func(a, b int) int { return cmp.Compare(tracks[a].DurationMS, tracks[b].DurationMS) })
		for i := 1; i < len(ids); i++ {
			a, b := ids[i-1], ids[i]
			if tracks[b].DurationMS-tracks[a].DurationMS <= 2000 {
				keep[a], keep[b] = true, true
			}
		}
	}
	out := tracks[:0]
	for i, ok := range keep {
		if ok {
			out = append(out, tracks[i])
		}
	}
	clear(tracks[len(out):])
	return out
}

// SearchAvailableTracks returns available cached tracks (excluding excludeKey) as candidates for manual cross-source relinking.
func (s *Store) SearchAvailableTracks(ctx context.Context, query string, excludeKey domain.TrackKey, limit int) ([]domain.Track, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	clauses := []string{"available = 1", "track_key != ?"}
	args := []any{string(excludeKey)}
	if q := strings.TrimSpace(query); q != "" {
		pat := "%" + escapeLike(strings.ToLower(q)) + "%"
		clauses = append(clauses, `(LOWER(title) LIKE ? ESCAPE '\' OR LOWER(artist) LIKE ? ESCAPE '\' OR LOWER(album) LIKE ? ESCAPE '\' OR LOWER(source_id) LIKE ? ESCAPE '\')`)
		args = append(args, pat, pat, pat, pat)
	}
	args = append(args, int64(limit))
	sqlStr := `SELECT
		track_key, source_id, item_id, title, artist, album, album_artist,
		duration_ms, cover_ref, replay_gain_db, extra_json, available, updated_at
		FROM display_tracks
		WHERE ` + strings.Join(clauses, " AND ") + `
		ORDER BY updated_at DESC, LOWER(title) ASC
		LIMIT ?`
	rows, err := s.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, fmt.Errorf("store: search relink candidates: %w", err)
	}
	return decodeTracks(rows.Values), nil
}

// RelinkTrack atomically migrates personal metadata, tags, playlist references, play history track_key
// (preserving historical source_id), and lyrics cache from oldKey onto newTrack in a single SQLite transaction.
func (s *Store) RelinkTrack(ctx context.Context, oldKey domain.TrackKey, newTrack domain.Track) error {
	if strings.TrimSpace(string(oldKey)) == "" {
		return fmt.Errorf("store: relink track: %w", domain.ErrInvalidTrackKey)
	}
	now := time.Now().Unix()
	upStmt, norm, err := upsertTrackStmt(newTrack, 1, now)
	if err != nil {
		return fmt.Errorf("store: relink track: %w", err)
	}
	if oldKey == norm.Key {
		return errors.New("store: relink source and target track_key must differ")
	}
	batch := []sqlite.Statement{
		upStmt,
		{SQL: `INSERT OR REPLACE INTO cover_overrides(track_key,filename) SELECT ?,filename FROM cover_overrides WHERE track_key=?`, Args: []any{string(norm.Key), string(oldKey)}},
		{SQL: `DELETE FROM cover_overrides WHERE track_key=?`, Args: []any{string(oldKey)}},
		{
			SQL: `INSERT INTO track_user_meta (
				track_key, in_library, liked, rating, note, gain_offset_db, lyric_offset_ms,
				loop_start_ms, loop_end_ms, play_count, skip_count, total_listen_ms,
				first_played_at, last_played_at, added_at
			)
			SELECT
				?, in_library, liked, rating, note, gain_offset_db, lyric_offset_ms,
				loop_start_ms, loop_end_ms, play_count, skip_count, total_listen_ms,
				first_played_at, last_played_at, added_at
			FROM track_user_meta
			WHERE track_key = ?
			ON CONFLICT(track_key) DO UPDATE SET
				in_library = MAX(track_user_meta.in_library, excluded.in_library),
				liked = MAX(track_user_meta.liked, excluded.liked),
				rating = CASE WHEN excluded.rating > 0 THEN excluded.rating ELSE track_user_meta.rating END,
				note = CASE
					WHEN track_user_meta.note = '' THEN excluded.note
					WHEN excluded.note = '' OR track_user_meta.note = excluded.note THEN track_user_meta.note
					ELSE track_user_meta.note || char(10) || excluded.note
				END,
				gain_offset_db = CASE WHEN excluded.gain_offset_db != 0 THEN excluded.gain_offset_db ELSE track_user_meta.gain_offset_db END,
				lyric_offset_ms = CASE WHEN excluded.lyric_offset_ms != 0 THEN excluded.lyric_offset_ms ELSE track_user_meta.lyric_offset_ms END,
				loop_start_ms = CASE WHEN excluded.loop_end_ms > excluded.loop_start_ms THEN excluded.loop_start_ms ELSE track_user_meta.loop_start_ms END,
				loop_end_ms = CASE WHEN excluded.loop_end_ms > excluded.loop_start_ms THEN excluded.loop_end_ms ELSE track_user_meta.loop_end_ms END,
				play_count = track_user_meta.play_count + excluded.play_count,
				skip_count = track_user_meta.skip_count + excluded.skip_count,
				total_listen_ms = track_user_meta.total_listen_ms + excluded.total_listen_ms,
				first_played_at = CASE
					WHEN track_user_meta.first_played_at IS NULL THEN excluded.first_played_at
					WHEN excluded.first_played_at IS NULL THEN track_user_meta.first_played_at
					ELSE MIN(track_user_meta.first_played_at, excluded.first_played_at)
				END,
				last_played_at = CASE
					WHEN track_user_meta.last_played_at IS NULL THEN excluded.last_played_at
					WHEN excluded.last_played_at IS NULL THEN track_user_meta.last_played_at
					ELSE MAX(track_user_meta.last_played_at, excluded.last_played_at)
				END,
				added_at = CASE
					WHEN track_user_meta.added_at IS NULL THEN excluded.added_at
					WHEN excluded.added_at IS NULL THEN track_user_meta.added_at
					ELSE MIN(track_user_meta.added_at, excluded.added_at)
				END`,
			Args: []any{string(norm.Key), string(oldKey)},
		},
		{
			SQL:  `DELETE FROM track_user_meta WHERE track_key = ?`,
			Args: []any{string(oldKey)},
		},
		{
			SQL: `INSERT OR IGNORE INTO track_tags (track_key, tag_id, created_at)
				SELECT ?, tag_id, created_at FROM track_tags WHERE track_key = ?`,
			Args: []any{string(norm.Key), string(oldKey)},
		},
		{
			SQL:  `DELETE FROM track_tags WHERE track_key = ?`,
			Args: []any{string(oldKey)},
		},
		{
			SQL: `UPDATE playlist_items
				SET track_key = ?,
					snap_title = CASE WHEN ? != '' THEN ? ELSE snap_title END,
					snap_artist = CASE WHEN ? != '' THEN ? ELSE snap_artist END,
					snap_album = CASE WHEN ? != '' THEN ? ELSE snap_album END,
					snap_duration_ms = CASE WHEN ? > 0 THEN ? ELSE snap_duration_ms END
				WHERE track_key = ?`,
			Args: []any{
				string(norm.Key),
				norm.Title, norm.Title,
				norm.Artist, norm.Artist,
				norm.Album, norm.Album,
				norm.DurationMS, norm.DurationMS,
				string(oldKey),
			},
		},
		{
			// Preserve play_events.source_id so historical source attribution remains accurate.
			SQL:  `UPDATE play_events SET track_key = ? WHERE track_key = ?`,
			Args: []any{string(norm.Key), string(oldKey)},
		},
		{
			SQL: `INSERT INTO lyrics_cache (track_key, lyric_source_id, format, content_json, selected_manually, updated_at)
				SELECT ?, lyric_source_id, format, content_json, selected_manually, updated_at
				FROM lyrics_cache WHERE track_key = ?
				ON CONFLICT(track_key) DO UPDATE SET
					lyric_source_id = excluded.lyric_source_id,
					format = excluded.format,
					content_json = excluded.content_json,
					selected_manually = excluded.selected_manually,
					updated_at = excluded.updated_at
				WHERE excluded.selected_manually = 1 AND lyrics_cache.selected_manually = 0`,
			Args: []any{string(norm.Key), string(oldKey)},
		},
		{
			SQL:  `DELETE FROM lyrics_cache WHERE track_key = ?`,
			Args: []any{string(oldKey)},
		},
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: relink track transaction: %w", err)
	}
	return nil
}

func int64Placeholders(ids []int64) (string, []any) {
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	return strings.Join(ph, ","), args
}

func asNullableInt64(v any) *int64 {
	if v == nil {
		return nil
	}
	n := asInt64(v)
	return &n
}
