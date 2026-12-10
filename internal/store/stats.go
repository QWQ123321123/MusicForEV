package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"musicforev/internal/domain"
)

func validPlayOutcome(o domain.PlayOutcome) bool {
	return o == domain.PlayOutcomeCompleted || o == domain.PlayOutcomeSkipped || o == domain.PlayOutcomePartial
}

// RecordPlayEvent inserts an immutable play_events record and updates aggregate counters on track_user_meta
// inside one transaction without flipping in_library = 1 for uncollected auditions.
func (s *Store) RecordPlayEvent(ctx context.Context, ev domain.PlayEvent) error {
	if strings.TrimSpace(string(ev.TrackKey)) == "" {
		return domain.ErrInvalidTrackKey
	}
	src := strings.TrimSpace(ev.SourceID)
	if src == "" {
		parsed, _, err := ev.TrackKey.Parse()
		if err != nil {
			return err
		}
		src = parsed
	}
	if !validPlayOutcome(ev.Outcome) {
		return fmt.Errorf("store: invalid play outcome %q", ev.Outcome)
	}
	listened := ev.ListenedMS
	if listened < 0 {
		listened = 0
	}
	started := ev.StartedAt.Unix()
	ended := ev.EndedAt.Unix()
	if ev.StartedAt.IsZero() {
		started = time.Now().Unix()
	}
	if ev.EndedAt.IsZero() || ended < started {
		ended = started
	}
	playInc := int64(1)
	skipInc := int64(0)
	if ev.Outcome == domain.PlayOutcomeSkipped {
		playInc = 0
		skipInc = 1
	}
	batch := []sqlite.Statement{
		{
			SQL: `INSERT INTO play_events (
				track_key, source_id, started_at, ended_at, listened_ms, track_duration_ms, outcome, context_type
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: []any{
				string(ev.TrackKey), src, started, ended, listened, ev.TrackDurationMS, string(ev.Outcome), strings.TrimSpace(ev.ContextType),
			},
		},
		{
			SQL: `INSERT INTO track_user_meta (
				track_key, in_library, play_count, skip_count, total_listen_ms, first_played_at, last_played_at
			) VALUES (?, 0, ?, ?, ?, ?, ?)
			ON CONFLICT(track_key) DO UPDATE SET
				play_count = track_user_meta.play_count + excluded.play_count,
				skip_count = track_user_meta.skip_count + excluded.skip_count,
				total_listen_ms = track_user_meta.total_listen_ms + excluded.total_listen_ms,
				first_played_at = CASE
					WHEN track_user_meta.first_played_at IS NULL THEN excluded.first_played_at
					ELSE MIN(track_user_meta.first_played_at, excluded.first_played_at)
				END,
				last_played_at = CASE
					WHEN track_user_meta.last_played_at IS NULL THEN excluded.last_played_at
					ELSE MAX(track_user_meta.last_played_at, excluded.last_played_at)
				END`,
			Args: []any{string(ev.TrackKey), playInc, skipInc, listened, started, ended},
		},
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: record play event: %w", err)
	}
	return nil
}

// QueryStatsReport aggregates listening totals, local 24-hour histogram, top tracks/artists/tags, and recent events.
func (s *Store) QueryStatsReport(ctx context.Context, window domain.StatsWindow, now time.Time) (domain.StatsReport, error) {
	if !window.Valid() {
		window = domain.StatsWindow7Days
	}
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	whereSQL := ""
	var args []any
	switch window {
	case domain.StatsWindow7Days:
		whereSQL = " WHERE pe.started_at >= ?"
		args = append(args, now.Add(-7*24*time.Hour).Unix())
	case domain.StatsWindow30Days:
		whereSQL = " WHERE pe.started_at >= ?"
		args = append(args, now.Add(-30*24*time.Hour).Unix())
	case domain.StatsWindowYear:
		yearStart := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, loc)
		whereSQL = " WHERE pe.started_at >= ?"
		args = append(args, yearStart.Unix())
	}

	report := domain.StatsReport{Window: window}

	sumRows, err := s.db.Query(ctx, `SELECT
		COALESCE(SUM(pe.listened_ms), 0),
		COUNT(*),
		COALESCE(SUM(CASE WHEN pe.outcome = 'completed' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN pe.outcome = 'skipped' THEN 1 ELSE 0 END), 0),
		COUNT(DISTINCT pe.track_key)
		FROM play_events pe`+whereSQL, args...)
	if err != nil {
		return report, fmt.Errorf("store: aggregate play stats: %w", err)
	}
	if len(sumRows.Values) > 0 && len(sumRows.Values[0]) >= 5 {
		r := sumRows.Values[0]
		report.TotalListenMS = asInt64(r[0])
		report.TotalEvents = asInt64(r[1])
		report.CompletedCount = asInt64(r[2])
		report.SkippedCount = asInt64(r[3])
		report.UniqueTracks = asInt64(r[4])
	}

	hourRows, err := s.db.Query(ctx, `SELECT pe.started_at, pe.listened_ms FROM play_events pe`+whereSQL, args...)
	if err != nil {
		return report, fmt.Errorf("store: query hourly stats: %w", err)
	}
	for _, r := range hourRows.Values {
		if len(r) < 2 {
			continue
		}
		h := time.Unix(asInt64(r[0]), 0).In(loc).Hour()
		if h >= 0 && h < 24 {
			report.HourlyMS[h] += asInt64(r[1])
		}
	}

	topTrackRows, err := s.db.Query(ctx, `SELECT
		pe.track_key,
		COALESCE(NULLIF(t.title, ''), pe.track_key),
		COALESCE(t.artist, ''),
		COALESCE(SUM(CASE WHEN pe.outcome != 'skipped' THEN 1 ELSE 0 END), 0) AS plays,
		COALESCE(SUM(pe.listened_ms), 0) AS listen_ms
		FROM play_events pe
		LEFT JOIN tracks t ON t.track_key = pe.track_key`+whereSQL+`
		GROUP BY pe.track_key
		ORDER BY listen_ms DESC, plays DESC
		LIMIT 10`, args...)
	if err != nil {
		return report, fmt.Errorf("store: query top tracks: %w", err)
	}
	report.TopTracks = decodeRankItems(topTrackRows.Values, true)

	topArtistRows, err := s.db.Query(ctx, `SELECT
		COALESCE(NULLIF(TRIM(t.artist), ''), '未知艺人') AS artist_name,
		COALESCE(NULLIF(TRIM(t.artist), ''), '未知艺人'),
		'',
		COALESCE(SUM(CASE WHEN pe.outcome != 'skipped' THEN 1 ELSE 0 END), 0) AS plays,
		COALESCE(SUM(pe.listened_ms), 0) AS listen_ms
		FROM play_events pe
		LEFT JOIN tracks t ON t.track_key = pe.track_key`+whereSQL+`
		GROUP BY artist_name
		ORDER BY listen_ms DESC, plays DESC
		LIMIT 10`, args...)
	if err != nil {
		return report, fmt.Errorf("store: query top artists: %w", err)
	}
	report.TopArtists = decodeRankItems(topArtistRows.Values, false)

	topTagRows, err := s.db.Query(ctx, `SELECT
		tg.name,
		tg.name,
		'',
		COALESCE(SUM(CASE WHEN pe.outcome != 'skipped' THEN 1 ELSE 0 END), 0) AS plays,
		COALESCE(SUM(pe.listened_ms), 0) AS listen_ms
		FROM play_events pe
		INNER JOIN track_tags tt ON tt.track_key = pe.track_key
		INNER JOIN tags tg ON tg.id = tt.tag_id`+whereSQL+`
		GROUP BY tg.id
		ORDER BY listen_ms DESC, plays DESC
		LIMIT 10`, args...)
	if err != nil {
		return report, fmt.Errorf("store: query top tags: %w", err)
	}
	report.TopTags = decodeRankItems(topTagRows.Values, false)

	recentRows, err := s.db.Query(ctx, `SELECT
		pe.id, pe.track_key, pe.source_id, pe.started_at, pe.ended_at,
		pe.listened_ms, pe.track_duration_ms, pe.outcome, pe.context_type,
		COALESCE(NULLIF(t.title, ''), pe.track_key),
		COALESCE(t.artist, '')
		FROM play_events pe
		LEFT JOIN tracks t ON t.track_key = pe.track_key`+whereSQL+`
		ORDER BY pe.started_at DESC, pe.id DESC
		LIMIT 20`, args...)
	if err != nil {
		return report, fmt.Errorf("store: query recent play events: %w", err)
	}
	report.Recent = make([]domain.StatsRecentEvent, 0, len(recentRows.Values))
	for _, r := range recentRows.Values {
		if len(r) < 11 {
			continue
		}
		report.Recent = append(report.Recent, domain.StatsRecentEvent{
			Event: domain.PlayEvent{
				ID:              asInt64(r[0]),
				TrackKey:        domain.TrackKey(asString(r[1])),
				SourceID:        asString(r[2]),
				StartedAt:       time.Unix(asInt64(r[3]), 0),
				EndedAt:         time.Unix(asInt64(r[4]), 0),
				ListenedMS:      asInt64(r[5]),
				TrackDurationMS: asInt64(r[6]),
				Outcome:         domain.PlayOutcome(asString(r[7])),
				ContextType:     asString(r[8]),
			},
			Title:  asString(r[9]),
			Artist: asString(r[10]),
		})
	}
	return report, nil
}

func decodeRankItems(rows [][]any, includeSubtitle bool) []domain.StatsRankItem {
	items := make([]domain.StatsRankItem, 0, len(rows))
	for _, r := range rows {
		if len(r) < 5 {
			continue
		}
		sub := ""
		if includeSubtitle {
			sub = asString(r[2])
		}
		items = append(items, domain.StatsRankItem{
			Key:       asString(r[0]),
			Title:     asString(r[1]),
			Subtitle:  sub,
			PlayCount: asInt64(r[3]),
			ListenMS:  asInt64(r[4]),
		})
	}
	return items
}
