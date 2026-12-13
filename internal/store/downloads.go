package store

import (
	"context"
	"fmt"
	"time"

	"musicforev/internal/domain"
)

const downloadColumns = `track_key, source_id, item_id, title, artist, album,
	duration_ms, quality, actual_quality, format, bitrate, file_path, file_size,
	downloaded_bytes, total_bytes, status, error, created_at, updated_at`

// UpsertDownload inserts or fully replaces one download record.
func (s *Store) UpsertDownload(ctx context.Context, rec domain.DownloadRecord) error {
	if rec.TrackKey == "" {
		return fmt.Errorf("store: download track key is required")
	}
	status := rec.Status
	if !status.Valid() {
		status = domain.DownloadFailed
	}
	now := time.Now().Unix()
	if rec.CreatedAt <= 0 {
		rec.CreatedAt = now
	}
	if rec.UpdatedAt <= 0 {
		rec.UpdatedAt = now
	}
	_, err := s.db.Execute(ctx, `INSERT INTO track_downloads (`+downloadColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(track_key) DO UPDATE SET
			source_id = excluded.source_id,
			item_id = excluded.item_id,
			title = excluded.title,
			artist = excluded.artist,
			album = excluded.album,
			duration_ms = excluded.duration_ms,
			quality = excluded.quality,
			actual_quality = excluded.actual_quality,
			format = excluded.format,
			bitrate = excluded.bitrate,
			file_path = excluded.file_path,
			file_size = excluded.file_size,
			downloaded_bytes = excluded.downloaded_bytes,
			total_bytes = excluded.total_bytes,
			status = excluded.status,
			error = excluded.error,
			created_at = excluded.created_at,
			updated_at = excluded.updated_at`,
		string(rec.TrackKey), rec.SourceID, rec.ItemID, rec.Title, rec.Artist, rec.Album,
		rec.DurationMS, string(rec.Quality), rec.ActualQuality, rec.Format, int64(rec.Bitrate),
		rec.FilePath, rec.FileSize, rec.Downloaded, rec.Total, string(status), rec.Error,
		rec.CreatedAt, rec.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert download: %w", err)
	}
	return nil
}

// UpdateDownloadStatus persists a lifecycle transition without touching metadata.
func (s *Store) UpdateDownloadStatus(ctx context.Context, key domain.TrackKey, status domain.DownloadStatus, downloaded, total int64, errMsg string) error {
	if key == "" {
		return fmt.Errorf("store: download track key is required")
	}
	if !status.Valid() {
		return fmt.Errorf("store: invalid download status %q", status)
	}
	_, err := s.db.Execute(ctx, `UPDATE track_downloads
		SET status = ?, downloaded_bytes = ?, total_bytes = ?, error = ?, updated_at = ?
		WHERE track_key = ?`,
		string(status), downloaded, total, errMsg, time.Now().Unix(), string(key))
	if err != nil {
		return fmt.Errorf("store: update download status: %w", err)
	}
	return nil
}

// DownloadCover returns the original artwork for a completed download that was
// scanned back into the local library. A reused path alone is not a match.
func (s *Store) DownloadCover(ctx context.Context, path string, size int64) (sourceID, ref string, err error) {
	if path == "" || size <= 0 {
		return "", "", nil
	}
	rows, err := s.db.Query(ctx, `SELECT t.source_id, t.cover_ref
		FROM track_downloads d JOIN tracks t ON t.track_key = d.track_key
		WHERE d.file_path = ? AND d.file_size = ? AND d.status = ? AND t.cover_ref != ''
		ORDER BY d.updated_at DESC LIMIT 1`, path, size, string(domain.DownloadCompleted))
	if err != nil || len(rows.Values) == 0 {
		return "", "", err
	}
	return asString(rows.Values[0][0]), asString(rows.Values[0][1]), nil
}

// GetDownload loads one record; found is false when no row exists.
func (s *Store) GetDownload(ctx context.Context, key domain.TrackKey) (domain.DownloadRecord, bool, error) {
	if key == "" {
		return domain.DownloadRecord{}, false, nil
	}
	rows, err := s.db.Query(ctx, `SELECT `+downloadColumns+` FROM track_downloads WHERE track_key = ?`, string(key))
	if err != nil {
		return domain.DownloadRecord{}, false, fmt.Errorf("store: get download: %w", err)
	}
	records := decodeDownloads(rows.Values)
	if len(records) == 0 {
		return domain.DownloadRecord{}, false, nil
	}
	return records[0], true, nil
}

// ListDownloads returns every persisted download record ordered for display.
func (s *Store) ListDownloads(ctx context.Context) ([]domain.DownloadRecord, error) {
	rows, err := s.db.Query(ctx, `SELECT `+downloadColumns+` FROM track_downloads
		ORDER BY CASE status WHEN 'downloading' THEN 0 WHEN 'queued' THEN 1 ELSE 2 END,
			updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list downloads: %w", err)
	}
	return decodeDownloads(rows.Values), nil
}

// DeleteDownload removes one download record; the audio file is managed by the caller.
func (s *Store) DeleteDownload(ctx context.Context, key domain.TrackKey) error {
	if key == "" {
		return nil
	}
	if _, err := s.db.Execute(ctx, `DELETE FROM track_downloads WHERE track_key = ?`, string(key)); err != nil {
		return fmt.Errorf("store: delete download: %w", err)
	}
	return nil
}

func decodeDownloads(rows [][]any) []domain.DownloadRecord {
	records := make([]domain.DownloadRecord, 0, len(rows))
	for _, r := range rows {
		if len(r) < 19 {
			continue
		}
		records = append(records, domain.DownloadRecord{
			TrackKey:      domain.TrackKey(asString(r[0])),
			SourceID:      asString(r[1]),
			ItemID:        asString(r[2]),
			Title:         asString(r[3]),
			Artist:        asString(r[4]),
			Album:         asString(r[5]),
			DurationMS:    asInt64(r[6]),
			Quality:       domain.StreamQuality(asString(r[7])),
			ActualQuality: asString(r[8]),
			Format:        asString(r[9]),
			Bitrate:       int(asInt64(r[10])),
			FilePath:      asString(r[11]),
			FileSize:      asInt64(r[12]),
			Downloaded:    asInt64(r[13]),
			Total:         asInt64(r[14]),
			Status:        domain.DownloadStatus(asString(r[15])),
			Error:         asString(r[16]),
			CreatedAt:     asInt64(r[17]),
			UpdatedAt:     asInt64(r[18]),
		})
	}
	return records
}
