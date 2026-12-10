package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"musicforev/internal/domain"
)

// ListMarketSources returns all configured marketplace subscription sources in user display order.
func (s *Store) ListMarketSources(ctx context.Context) ([]domain.MarketSource, error) {
	rows, err := s.db.Query(ctx, `SELECT
		id, url, name, homepage, enabled, sort_order, etag, last_modified, last_fetched_at, last_error
		FROM market_sources
		ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list market sources: %w", err)
	}
	out := make([]domain.MarketSource, 0, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 10 {
			continue
		}
		rawURL := asString(r[1])
		out = append(out, domain.MarketSource{
			ID:            asString(r[0]),
			URL:           rawURL,
			Name:          asString(r[2]),
			Homepage:      asString(r[3]),
			Enabled:       asInt64(r[4]) != 0,
			SortOrder:     int(asInt64(r[5])),
			ETag:          asString(r[6]),
			LastModified:  asString(r[7]),
			LastFetchedAt: asInt64(r[8]),
			LastError:     asString(r[9]),
			Builtin:       rawURL == domain.BuiltinDemoMarketURL,
		})
	}
	return out, nil
}

// UpsertMarketSource inserts or updates a marketplace feed metadata record.
func (s *Store) UpsertMarketSource(ctx context.Context, src domain.MarketSource) error {
	if strings.TrimSpace(src.ID) == "" || strings.TrimSpace(src.URL) == "" {
		return errors.New("store: market source id and url are required")
	}
	enabled := int64(0)
	if src.Enabled {
		enabled = 1
	}
	_, err := s.db.Execute(ctx, `INSERT INTO market_sources (
			id, url, name, homepage, enabled, sort_order, etag, last_modified, last_fetched_at, last_error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			url = excluded.url,
			name = excluded.name,
			homepage = excluded.homepage,
			enabled = excluded.enabled,
			sort_order = excluded.sort_order,
			etag = excluded.etag,
			last_modified = excluded.last_modified,
			last_fetched_at = excluded.last_fetched_at,
			last_error = excluded.last_error`,
		src.ID, src.URL, src.Name, src.Homepage, enabled, int64(src.SortOrder),
		src.ETag, src.LastModified, src.LastFetchedAt, src.LastError,
	)
	if err != nil {
		return fmt.Errorf("store: upsert market source: %w", err)
	}
	return nil
}

// UpdateMarketSourceFetchStatus persists HTTP caching validators, fetched title/homepage, timestamp, and sanitized error.
func (s *Store) UpdateMarketSourceFetchStatus(ctx context.Context, id, name, homepage, etag, lastModified string, fetchedAt int64, lastErr string) error {
	_, err := s.db.Execute(ctx, `UPDATE market_sources
		SET name = CASE WHEN ? != '' THEN ? ELSE name END,
			homepage = CASE WHEN ? != '' THEN ? ELSE homepage END,
			etag = ?,
			last_modified = ?,
			last_fetched_at = ?,
			last_error = ?
		WHERE id = ?`,
		name, name, homepage, homepage, etag, lastModified, fetchedAt, lastErr, id,
	)
	if err != nil {
		return fmt.Errorf("store: update market source status: %w", err)
	}
	return nil
}

// ReorderMarketSources assigns dense sequential sort_order indexes matching orderedIDs inside one transaction.
func (s *Store) ReorderMarketSources(ctx context.Context, orderedIDs []string) error {
	if len(orderedIDs) == 0 {
		return nil
	}
	batch := make([]sqlite.Statement, 0, len(orderedIDs))
	for i, id := range orderedIDs {
		batch = append(batch, sqlite.Statement{
			SQL:  `UPDATE market_sources SET sort_order = ? WHERE id = ?`,
			Args: []any{int64(i), id},
		})
	}
	if _, err := s.db.Transaction(ctx, batch); err != nil {
		return fmt.Errorf("store: reorder market sources: %w", err)
	}
	return nil
}

// DeleteMarketSource removes a marketplace subscription record without touching installed plugins or user data.
func (s *Store) DeleteMarketSource(ctx context.Context, id string) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM market_sources WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete market source: %w", err)
	}
	return nil
}

// ListPluginOrigins returns saved install provenance keyed by plugin_id.
func (s *Store) ListPluginOrigins(ctx context.Context) (map[string]domain.PluginOrigin, error) {
	rows, err := s.db.Query(ctx, `SELECT
		plugin_id, source_id, source_name, version, sha256, signed, installed_at
		FROM plugin_origins`)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin origins: %w", err)
	}
	out := make(map[string]domain.PluginOrigin, len(rows.Values))
	for _, r := range rows.Values {
		if len(r) < 7 {
			continue
		}
		pid := asString(r[0])
		if pid == "" {
			continue
		}
		out[pid] = domain.PluginOrigin{
			PluginID:    pid,
			SourceID:    asString(r[1]),
			SourceName:  asString(r[2]),
			Version:     asString(r[3]),
			SHA256:      asString(r[4]),
			Signed:      asInt64(r[5]) != 0,
			InstalledAt: asInt64(r[6]),
		}
	}
	return out, nil
}

// SavePluginOrigin records or replaces marketplace provenance for an installed plugin.
func (s *Store) SavePluginOrigin(ctx context.Context, origin domain.PluginOrigin) error {
	if strings.TrimSpace(origin.PluginID) == "" {
		return errors.New("store: plugin_id is required")
	}
	signed := int64(0)
	if origin.Signed {
		signed = 1
	}
	installedAt := origin.InstalledAt
	if installedAt <= 0 {
		installedAt = time.Now().Unix()
	}
	_, err := s.db.Execute(ctx, `INSERT INTO plugin_origins (
			plugin_id, source_id, source_name, version, sha256, signed, installed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(plugin_id) DO UPDATE SET
			source_id = excluded.source_id,
			source_name = excluded.source_name,
			version = excluded.version,
			sha256 = excluded.sha256,
			signed = excluded.signed,
			installed_at = excluded.installed_at`,
		origin.PluginID, origin.SourceID, origin.SourceName, origin.Version, origin.SHA256, signed, installedAt,
	)
	if err != nil {
		return fmt.Errorf("store: save plugin origin: %w", err)
	}
	return nil
}
