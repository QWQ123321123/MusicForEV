package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/sqlite"
	"musicforev/internal/domain"
	"musicforev/internal/smartplaylist"
)

const maxBackupBytes = 64 << 20 // Inclusive limit on the full JSON file, in both directions.

var errBackupTooLarge = fmt.Errorf("备份文件超过大小上限（最大 %d MiB）", maxBackupBytes>>20)

type backupDocument struct {
	SchemaVersion  int                   `json:"schema_version"`
	App            string                `json:"app"`
	ExportedAt     int64                 `json:"exported_at"`
	Tracks         []backupTrack         `json:"tracks"`
	TrackUserMeta  []backupUserMeta      `json:"track_user_meta"`
	Tags           []backupTag           `json:"tags"`
	TrackTags      []backupTrackTag      `json:"track_tags"`
	Playlists      []backupPlaylist      `json:"playlists"`
	SmartPlaylists []backupSmartPlaylist `json:"smart_playlists"`
	ManualLyrics   []backupLyric         `json:"manual_lyrics"`
	PlayEvents     []backupPlayEvent     `json:"play_events"`
}

type backupTrack struct {
	LockedCover  string  `json:"locked_cover,omitempty"`
	TrackKey     string  `json:"track_key"`
	SourceID     string  `json:"source_id"`
	ItemID       string  `json:"item_id"`
	Title        string  `json:"title"`
	Artist       string  `json:"artist,omitempty"`
	Album        string  `json:"album,omitempty"`
	AlbumArtist  string  `json:"album_artist,omitempty"`
	DurationMS   int64   `json:"duration_ms,omitempty"`
	CoverRef     string  `json:"cover_ref,omitempty"`
	ReplayGainDB float64 `json:"replay_gain_db,omitempty"`
	ExtraJSON    string  `json:"extra_json,omitempty"`
	Available    bool    `json:"available"`
	UpdatedAt    int64   `json:"updated_at,omitempty"`
}

type backupUserMeta struct {
	TrackKey      string  `json:"track_key"`
	InLibrary     bool    `json:"in_library"`
	Liked         bool    `json:"liked,omitempty"`
	Rating        int     `json:"rating,omitempty"`
	Note          string  `json:"note,omitempty"`
	GainOffsetDB  float64 `json:"gain_offset_db,omitempty"`
	LyricOffsetMS int64   `json:"lyric_offset_ms,omitempty"`
	LoopStartMS   int64   `json:"loop_start_ms,omitempty"`
	LoopEndMS     int64   `json:"loop_end_ms,omitempty"`
	PlayCount     int64   `json:"play_count,omitempty"`
	SkipCount     int64   `json:"skip_count,omitempty"`
	TotalListenMS int64   `json:"total_listen_ms,omitempty"`
	FirstPlayedAt *int64  `json:"first_played_at,omitempty"`
	LastPlayedAt  *int64  `json:"last_played_at,omitempty"`
	AddedAt       *int64  `json:"added_at,omitempty"`
}

type backupTag struct {
	Name      string `json:"name"`
	Color     string `json:"color,omitempty"`
	SortOrder int    `json:"sort_order,omitempty"`
	CreatedAt int64  `json:"created_at,omitempty"`
}

type backupTrackTag struct {
	TrackKey  string `json:"track_key"`
	TagName   string `json:"tag_name"`
	CreatedAt int64  `json:"created_at,omitempty"`
}

type backupPlaylist struct {
	Name      string               `json:"name"`
	Note      string               `json:"note,omitempty"`
	CreatedAt int64                `json:"created_at"`
	UpdatedAt int64                `json:"updated_at"`
	Items     []backupPlaylistItem `json:"items"`
}

type backupPlaylistItem struct {
	Position       int    `json:"position"`
	TrackKey       string `json:"track_key"`
	SnapTitle      string `json:"snap_title,omitempty"`
	SnapArtist     string `json:"snap_artist,omitempty"`
	SnapAlbum      string `json:"snap_album,omitempty"`
	SnapDurationMS int64  `json:"snap_duration_ms,omitempty"`
	AddedAt        int64  `json:"added_at"`
}

type backupSmartPlaylist struct {
	Name       string `json:"name"`
	Icon       string `json:"icon,omitempty"`
	RuleJSON   string `json:"rule_json"`
	SortBy     string `json:"sort_by"`
	SortDir    string `json:"sort_dir"`
	LimitCount int    `json:"limit_count,omitempty"`
	CreatedAt  int64  `json:"created_at,omitempty"`
	UpdatedAt  int64  `json:"updated_at,omitempty"`
}

type backupLyric struct {
	TrackKey      string `json:"track_key"`
	LyricSourceID string `json:"lyric_source_id,omitempty"`
	Format        string `json:"format,omitempty"`
	ContentJSON   string `json:"content_json"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
}

type backupPlayEvent struct {
	TrackKey        string `json:"track_key"`
	SourceID        string `json:"source_id"`
	StartedAt       int64  `json:"started_at"`
	EndedAt         int64  `json:"ended_at"`
	ListenedMS      int64  `json:"listened_ms"`
	TrackDurationMS int64  `json:"track_duration_ms,omitempty"`
	Outcome         string `json:"outcome"`
	ContextType     string `json:"context_type,omitempty"`
}

// ExportBackupJSON writes a versioned, sanitized JSON snapshot of personal library state to w.
// It deliberately excludes plugin_kv, plugin_settings, kv_settings, market_sources, plugin_origins, and OS keyring secrets.
func (s *Store) ExportBackupJSON(ctx context.Context, w io.Writer) (domain.BackupSummary, error) {
	return s.exportBackupJSON(ctx, w, writeBackupJSON)
}

type backupEncoder func(io.Writer, *backupDocument, int) error

func (s *Store) exportBackupJSON(ctx context.Context, w io.Writer, encode backupEncoder) (domain.BackupSummary, error) {
	doc := backupDocument{
		SchemaVersion: domain.BackupSchemaVersion,
		App:           domain.AppName,
		ExportedAt:    time.Now().Unix(),
	}
	var summary domain.BackupSummary

	trackRows, err := s.db.Query(ctx, `SELECT
		track_key, source_id, item_id, title, artist, album, album_artist,
		duration_ms, cover_ref, replay_gain_db, extra_json, available, updated_at
		 ,COALESCE((SELECT filename FROM cover_overrides o WHERE o.track_key=tracks.track_key),'') FROM tracks ORDER BY track_key ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export tracks: %w", err)
	}
	// Query already materializes the rows. Reserve each array once, keeping
	// empty sections as [] rather than null in the v1 backup format.
	doc.Tracks = make([]backupTrack, 0, len(trackRows.Values))
	for _, r := range trackRows.Values {
		if len(r) < 14 {
			continue
		}
		doc.Tracks = append(doc.Tracks, backupTrack{
			LockedCover:  asString(r[13]),
			TrackKey:     asString(r[0]),
			SourceID:     asString(r[1]),
			ItemID:       asString(r[2]),
			Title:        asString(r[3]),
			Artist:       asString(r[4]),
			Album:        asString(r[5]),
			AlbumArtist:  asString(r[6]),
			DurationMS:   asInt64(r[7]),
			CoverRef:     sanitizePersistableCoverRef(asString(r[8])),
			ReplayGainDB: asFloat64(r[9]),
			ExtraJSON:    domain.Track{SourceID: asString(r[1]), ExtraJSON: asString(r[10])}.BackupExtraJSON(),
			Available:    asInt64(r[11]) != 0,
			UpdatedAt:    asInt64(r[12]),
		})
	}

	metaRows, err := s.db.Query(ctx, `SELECT
		track_key, in_library, liked, rating, note, gain_offset_db, lyric_offset_ms,
		loop_start_ms, loop_end_ms, play_count, skip_count, total_listen_ms,
		first_played_at, last_played_at, added_at
		FROM track_user_meta ORDER BY track_key ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export track_user_meta: %w", err)
	}
	doc.TrackUserMeta = make([]backupUserMeta, 0, len(metaRows.Values))
	for _, r := range metaRows.Values {
		if len(r) < 15 {
			continue
		}
		doc.TrackUserMeta = append(doc.TrackUserMeta, backupUserMeta{
			TrackKey:      asString(r[0]),
			InLibrary:     asInt64(r[1]) != 0,
			Liked:         asInt64(r[2]) != 0,
			Rating:        int(asInt64(r[3])),
			Note:          asString(r[4]),
			GainOffsetDB:  asFloat64(r[5]),
			LyricOffsetMS: asInt64(r[6]),
			LoopStartMS:   asInt64(r[7]),
			LoopEndMS:     asInt64(r[8]),
			PlayCount:     asInt64(r[9]),
			SkipCount:     asInt64(r[10]),
			TotalListenMS: asInt64(r[11]),
			FirstPlayedAt: asNullableInt64(r[12]),
			LastPlayedAt:  asNullableInt64(r[13]),
			AddedAt:       asNullableInt64(r[14]),
		})
	}

	tagRows, err := s.db.Query(ctx, `SELECT name, color, sort_order, created_at FROM tags ORDER BY sort_order ASC, LOWER(name) ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export tags: %w", err)
	}
	doc.Tags = make([]backupTag, 0, len(tagRows.Values))
	for _, r := range tagRows.Values {
		if len(r) < 4 {
			continue
		}
		doc.Tags = append(doc.Tags, backupTag{
			Name:      asString(r[0]),
			Color:     asString(r[1]),
			SortOrder: int(asInt64(r[2])),
			CreatedAt: asInt64(r[3]),
		})
	}

	ttRows, err := s.db.Query(ctx, `SELECT tt.track_key, tg.name, tt.created_at
		FROM track_tags tt INNER JOIN tags tg ON tg.id = tt.tag_id
		ORDER BY tt.track_key ASC, LOWER(tg.name) ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export track_tags: %w", err)
	}
	doc.TrackTags = make([]backupTrackTag, 0, len(ttRows.Values))
	for _, r := range ttRows.Values {
		if len(r) < 3 {
			continue
		}
		doc.TrackTags = append(doc.TrackTags, backupTrackTag{
			TrackKey:  asString(r[0]),
			TagName:   asString(r[1]),
			CreatedAt: asInt64(r[2]),
		})
	}

	plRows, err := s.db.Query(ctx, `SELECT id, name, note, created_at, updated_at FROM playlists ORDER BY id ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export playlists: %w", err)
	}
	itemRows, err := s.db.Query(ctx, `SELECT playlist_id, position, track_key, snap_title, snap_artist, snap_album, snap_duration_ms, added_at
		FROM playlist_items ORDER BY playlist_id ASC, position ASC, id ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export playlist_items: %w", err)
	}
	itemsByPL := make(map[int64][]backupPlaylistItem)
	for _, r := range itemRows.Values {
		if len(r) < 8 {
			continue
		}
		pid := asInt64(r[0])
		itemsByPL[pid] = append(itemsByPL[pid], backupPlaylistItem{
			Position:       int(asInt64(r[1])),
			TrackKey:       asString(r[2]),
			SnapTitle:      asString(r[3]),
			SnapArtist:     asString(r[4]),
			SnapAlbum:      asString(r[5]),
			SnapDurationMS: asInt64(r[6]),
			AddedAt:        asInt64(r[7]),
		})
		summary.PlaylistItems++
	}
	doc.Playlists = make([]backupPlaylist, 0, len(plRows.Values))
	for _, r := range plRows.Values {
		if len(r) < 5 {
			continue
		}
		id := asInt64(r[0])
		items := itemsByPL[id]
		if items == nil {
			items = []backupPlaylistItem{}
		}
		doc.Playlists = append(doc.Playlists, backupPlaylist{
			Name:      asString(r[1]),
			Note:      asString(r[2]),
			CreatedAt: asInt64(r[3]),
			UpdatedAt: asInt64(r[4]),
			Items:     items,
		})
	}

	spRows, err := s.db.Query(ctx, `SELECT name, icon, rule_json, sort_by, sort_dir, limit_count, created_at, updated_at
		FROM smart_playlists ORDER BY id ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export smart_playlists: %w", err)
	}
	doc.SmartPlaylists = make([]backupSmartPlaylist, 0, len(spRows.Values))
	for _, r := range spRows.Values {
		if len(r) < 8 {
			continue
		}
		doc.SmartPlaylists = append(doc.SmartPlaylists, backupSmartPlaylist{
			Name:       asString(r[0]),
			Icon:       asString(r[1]),
			RuleJSON:   asString(r[2]),
			SortBy:     asString(r[3]),
			SortDir:    asString(r[4]),
			LimitCount: int(asInt64(r[5])),
			CreatedAt:  asInt64(r[6]),
			UpdatedAt:  asInt64(r[7]),
		})
	}

	lyrRows, err := s.db.Query(ctx, `SELECT track_key, lyric_source_id, format, content_json, updated_at
		FROM lyrics_cache WHERE selected_manually = 1 ORDER BY track_key ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export manual lyrics: %w", err)
	}
	doc.ManualLyrics = make([]backupLyric, 0, len(lyrRows.Values))
	for _, r := range lyrRows.Values {
		if len(r) < 5 {
			continue
		}
		doc.ManualLyrics = append(doc.ManualLyrics, backupLyric{
			TrackKey:      asString(r[0]),
			LyricSourceID: asString(r[1]),
			Format:        asString(r[2]),
			ContentJSON:   asString(r[3]),
			UpdatedAt:     asInt64(r[4]),
		})
	}

	evRows, err := s.db.Query(ctx, `SELECT track_key, source_id, started_at, ended_at, listened_ms, track_duration_ms, outcome, context_type
		FROM play_events ORDER BY started_at ASC, id ASC`)
	if err != nil {
		return summary, fmt.Errorf("store: export play_events: %w", err)
	}
	doc.PlayEvents = make([]backupPlayEvent, 0, len(evRows.Values))
	for _, r := range evRows.Values {
		if len(r) < 8 {
			continue
		}
		doc.PlayEvents = append(doc.PlayEvents, backupPlayEvent{
			TrackKey:        asString(r[0]),
			SourceID:        asString(r[1]),
			StartedAt:       asInt64(r[2]),
			EndedAt:         asInt64(r[3]),
			ListenedMS:      asInt64(r[4]),
			TrackDurationMS: asInt64(r[5]),
			Outcome:         asString(r[6]),
			ContextType:     asString(r[7]),
		})
	}

	if err := encode(w, &doc, maxBackupBytes); err != nil {
		return summary, err
	}
	summary.Tracks = len(doc.Tracks)
	summary.UserMeta = len(doc.TrackUserMeta)
	summary.Tags = len(doc.Tags)
	summary.TrackTags = len(doc.TrackTags)
	summary.Playlists = len(doc.Playlists)
	summary.SmartPlaylists = len(doc.SmartPlaylists)
	summary.ManualLyrics = len(doc.ManualLyrics)
	summary.PlayEvents = len(doc.PlayEvents)
	return summary, nil
}

// Automatic snapshots use the same sanitized v1 document without the second,
// indented copy. The temporary file is only published after a successful encode.
func writeCompactBackupJSON(w io.Writer, doc *backupDocument, limit int) error {
	return json.NewEncoder(&backupWriter{dst: w, remaining: limit}).Encode(doc)
}

type backupWriter struct {
	dst       io.Writer
	remaining int
}

func (w *backupWriter) Write(p []byte) (int, error) {
	if len(p) > w.remaining {
		return 0, errBackupTooLarge
	}
	n, err := w.dst.Write(p)
	w.remaining -= n
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}

func writeBackupJSON(w io.Writer, doc *backupDocument, limit int) error {
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode backup json: %w", err)
	}
	// Include the trailing newline used by the original JSON encoder.
	dst := backupWriter{dst: w, remaining: limit}
	_, err = dst.Write(append(raw, '\n'))
	return err
}

func readBackupJSON(r io.Reader, limit int) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("store: read backup json: %w", err)
	}
	if len(raw) > limit {
		return nil, errBackupTooLarge
	}
	return raw, nil
}

// ImportBackupJSON validates and idempotently merges a schema_version=1 sanitized backup JSON inside a single transaction.
func (s *Store) ImportBackupJSON(ctx context.Context, r io.Reader) (domain.BackupSummary, error) {
	var summary domain.BackupSummary
	raw, err := readBackupJSON(r, maxBackupBytes)
	if err != nil {
		return summary, err
	}
	return s.importBackup(ctx, raw, false)
}
func (s *Store) importBackup(ctx context.Context, raw []byte, protect bool) (domain.BackupSummary, error) {
	var summary domain.BackupSummary
	var doc backupDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return summary, errors.New("备份文件无法解析")
	}
	if doc.SchemaVersion != domain.BackupSchemaVersion {
		return summary, errors.New("备份文件版本不受支持")
	}

	now := time.Now().Unix()
	var batch []sqlite.Statement

	for _, t := range doc.Tracks {
		tr := domain.Track{
			Key:          domain.TrackKey(t.TrackKey),
			SourceID:     t.SourceID,
			ItemID:       t.ItemID,
			Title:        t.Title,
			Artist:       t.Artist,
			Album:        t.Album,
			AlbumArtist:  t.AlbumArtist,
			DurationMS:   t.DurationMS,
			CoverRef:     t.CoverRef,
			ReplayGainDB: t.ReplayGainDB,
			ExtraJSON:    domain.Track{SourceID: t.SourceID, ExtraJSON: t.ExtraJSON}.BackupExtraJSON(),
			Available:    t.Available,
		}
		if t.UpdatedAt > 0 {
			tr.UpdatedAt = time.Unix(t.UpdatedAt, 0)
		}
		avail := int64(0)
		if t.Available {
			avail = 1
		}
		stmt, _, err := upsertTrackStmt(tr, avail, now)
		if err != nil {
			continue
		}
		batch = append(batch, stmt)
		if s.hasArtwork(t.LockedCover) {
			batch = append(batch, sqlite.Statement{SQL: `INSERT OR IGNORE INTO cover_overrides(track_key,filename) VALUES (?,?)`, Args: []any{t.TrackKey, t.LockedCover}})
		}
		summary.Tracks++
	}

	for _, m := range doc.TrackUserMeta {
		if _, _, err := domain.TrackKey(m.TrackKey).Parse(); err != nil {
			continue
		}
		inLib := boolToInt64(m.InLibrary)
		liked := boolToInt64(m.Liked)
		rating := m.Rating
		if rating < 0 {
			rating = 0
		}
		if rating > 5 {
			rating = 5
		}
		var firstAt, lastAt, addedAt any
		if m.FirstPlayedAt != nil {
			firstAt = *m.FirstPlayedAt
		}
		if m.LastPlayedAt != nil {
			lastAt = *m.LastPlayedAt
		}
		if m.AddedAt != nil {
			addedAt = *m.AddedAt
		}
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO track_user_meta (
				track_key, in_library, liked, rating, note, gain_offset_db, lyric_offset_ms,
				loop_start_ms, loop_end_ms, play_count, skip_count, total_listen_ms,
				first_played_at, last_played_at, added_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(track_key) DO UPDATE SET
				in_library = MAX(track_user_meta.in_library, excluded.in_library),
				liked = MAX(track_user_meta.liked, excluded.liked),
				rating = MAX(track_user_meta.rating, excluded.rating),
				note = CASE WHEN track_user_meta.note = '' THEN excluded.note ELSE track_user_meta.note END,
				gain_offset_db = CASE WHEN track_user_meta.gain_offset_db = 0 THEN excluded.gain_offset_db ELSE track_user_meta.gain_offset_db END,
				lyric_offset_ms = CASE WHEN track_user_meta.lyric_offset_ms = 0 THEN excluded.lyric_offset_ms ELSE track_user_meta.lyric_offset_ms END,
				loop_start_ms = CASE WHEN track_user_meta.loop_end_ms <= track_user_meta.loop_start_ms THEN excluded.loop_start_ms ELSE track_user_meta.loop_start_ms END,
				loop_end_ms = CASE WHEN track_user_meta.loop_end_ms <= track_user_meta.loop_start_ms THEN excluded.loop_end_ms ELSE track_user_meta.loop_end_ms END,
				play_count = MAX(track_user_meta.play_count, excluded.play_count),
				skip_count = MAX(track_user_meta.skip_count, excluded.skip_count),
				total_listen_ms = MAX(track_user_meta.total_listen_ms, excluded.total_listen_ms),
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
			Args: []any{
				m.TrackKey, inLib, liked, int64(rating), m.Note, m.GainOffsetDB, m.LyricOffsetMS,
				m.LoopStartMS, m.LoopEndMS, max(0, m.PlayCount), max(0, m.SkipCount), max(0, m.TotalListenMS),
				firstAt, lastAt, addedAt,
			},
		})
		summary.UserMeta++
	}

	for _, tg := range doc.Tags {
		name := strings.TrimSpace(tg.Name)
		if name == "" || utf8.RuneCountInString(name) > 64 {
			continue
		}
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO tags (name, color, sort_order, created_at)
				SELECT ?, ?, ?, ?
				WHERE NOT EXISTS (SELECT 1 FROM tags WHERE LOWER(name) = LOWER(?))`,
			Args: []any{name, strings.TrimSpace(tg.Color), int64(tg.SortOrder), tg.CreatedAt, name},
		})
		summary.Tags++
	}

	for _, tt := range doc.TrackTags {
		tagName := strings.TrimSpace(tt.TagName)
		if tt.TrackKey == "" || tagName == "" {
			continue
		}
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT OR IGNORE INTO track_tags (track_key, tag_id, created_at)
				SELECT ?, id, ? FROM tags WHERE LOWER(name) = LOWER(?) LIMIT 1`,
			Args: []any{tt.TrackKey, tt.CreatedAt, tagName},
		})
		summary.TrackTags++
	}

	for _, pl := range doc.Playlists {
		name := strings.TrimSpace(pl.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 {
			continue
		}
		updated := pl.UpdatedAt
		if updated == 0 {
			updated = now
		}
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO playlists (name, note, created_at, updated_at)
				SELECT ?, ?, ?, ?
				WHERE NOT EXISTS (SELECT 1 FROM playlists WHERE name = ? AND created_at = ?)`,
			Args: []any{name, pl.Note, pl.CreatedAt, updated, name, pl.CreatedAt},
		})
		summary.Playlists++
		for _, it := range pl.Items {
			if it.TrackKey == "" {
				continue
			}
			batch = append(batch, sqlite.Statement{
				SQL: `INSERT INTO playlist_items (
					playlist_id, position, track_key, snap_title, snap_artist, snap_album, snap_duration_ms, added_at
				)
				SELECT p.id, ?, ?, ?, ?, ?, ?, ?
				FROM playlists p
				WHERE p.name = ? AND p.created_at = ?
					AND NOT EXISTS (
						SELECT 1 FROM playlist_items pi
						WHERE pi.playlist_id = p.id AND pi.track_key = ?
					)
				LIMIT 1`,
				Args: []any{
					int64(it.Position), it.TrackKey, it.SnapTitle, it.SnapArtist, it.SnapAlbum, it.SnapDurationMS, it.AddedAt,
					name, pl.CreatedAt, it.TrackKey,
				},
			})
			summary.PlaylistItems++
		}
	}

	for _, sp := range doc.SmartPlaylists {
		name := strings.TrimSpace(sp.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 {
			continue
		}
		rule, err := smartplaylist.ParseRule(sp.RuleJSON)
		if err != nil {
			return domain.BackupSummary{}, fmt.Errorf("备份中的智能歌单“%s”无效：%w", name, err)
		}
		canonical, err := smartplaylist.EncodeRule(rule)
		if err != nil {
			return domain.BackupSummary{}, err
		}
		if _, err := smartplaylist.Compile(smartplaylist.Spec{
			Rule:       rule,
			SortBy:     sp.SortBy,
			SortDir:    sp.SortDir,
			LimitCount: sp.LimitCount,
		}, time.Now()); err != nil {
			return domain.BackupSummary{}, fmt.Errorf("备份中的智能歌单“%s”排序或上限无效：%w", name, err)
		}
		sortBy := strings.TrimSpace(sp.SortBy)
		if sortBy == "" {
			sortBy = "added_at"
		}
		sortDir := strings.ToLower(strings.TrimSpace(sp.SortDir))
		if sortDir == "" {
			sortDir = "desc"
		}
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO smart_playlists (name, icon, rule_json, sort_by, sort_dir, limit_count, created_at, updated_at)
				SELECT ?, ?, ?, ?, ?, ?, ?, ?
				WHERE NOT EXISTS (SELECT 1 FROM smart_playlists WHERE name = ? AND rule_json = ?)`,
			Args: []any{name, sp.Icon, canonical, sortBy, sortDir, int64(sp.LimitCount), sp.CreatedAt, sp.UpdatedAt, name, canonical},
		})
		summary.SmartPlaylists++
	}

	for _, lyr := range doc.ManualLyrics {
		if lyr.TrackKey == "" || strings.TrimSpace(lyr.ContentJSON) == "" {
			continue
		}
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO lyrics_cache (track_key, lyric_source_id, format, content_json, selected_manually, updated_at)
				VALUES (?, ?, ?, ?, 1, ?)
				ON CONFLICT(track_key) DO UPDATE SET
					lyric_source_id = excluded.lyric_source_id,
					format = excluded.format,
					content_json = excluded.content_json,
					selected_manually = 1,
					updated_at = excluded.updated_at
				WHERE lyrics_cache.selected_manually = 0 OR excluded.updated_at >= lyrics_cache.updated_at`,
			Args: []any{lyr.TrackKey, lyr.LyricSourceID, lyr.Format, lyr.ContentJSON, lyr.UpdatedAt},
		})
		summary.ManualLyrics++
	}

	for _, ev := range doc.PlayEvents {
		if ev.TrackKey == "" || ev.SourceID == "" || !validPlayOutcome(domain.PlayOutcome(ev.Outcome)) {
			continue
		}
		batch = append(batch, sqlite.Statement{
			SQL: `INSERT INTO play_events (
				track_key, source_id, started_at, ended_at, listened_ms, track_duration_ms, outcome, context_type
			)
			SELECT ?, ?, ?, ?, ?, ?, ?, ?
			WHERE NOT EXISTS (
				SELECT 1 FROM play_events pe
				WHERE pe.track_key = ? AND pe.source_id = ? AND pe.started_at = ? AND pe.ended_at = ? AND pe.listened_ms = ?
			)`,
			Args: []any{
				ev.TrackKey, ev.SourceID, ev.StartedAt, ev.EndedAt, max(0, ev.ListenedMS), max(0, ev.TrackDurationMS), ev.Outcome, ev.ContextType,
				ev.TrackKey, ev.SourceID, ev.StartedAt, ev.EndedAt, max(0, ev.ListenedMS),
			},
		})
		summary.PlayEvents++
	}

	if len(batch) == 0 {
		return summary, errors.New("备份文件中没有可导入的有效记录")
	}
	if protect {
		if err := s.snapshot(ctx, "import", time.Now()); err != nil {
			return domain.BackupSummary{}, fmt.Errorf("未能创建导入前保护备份，已取消导入：%w", err)
		}
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return domain.BackupSummary{}, fmt.Errorf("store: import backup transaction: %w", err)
	}
	return summary, nil
}

func boolToInt64(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
