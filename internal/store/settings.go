package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"musicforev/internal/domain"
)

const (
	kvKeyAppSettings  = "app_settings"
	kvKeyWindowStates = "window_states"
)

// LoadSettings reads persisted AppSettings, falling back safely to defaults on missing or invalid data.
func (s *Store) LoadSettings(ctx context.Context) (domain.AppSettings, []string, error) {
	raw, found, err := s.getKV(ctx, kvKeyAppSettings)
	if err != nil {
		return domain.DefaultSettings(), nil, err
	}
	if !found {
		return domain.DefaultSettings(), nil, nil
	}
	settings := domain.DefaultSettings()
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return domain.DefaultSettings(), []string{"配置文件损坏，已回退为默认设置"}, nil
	}
	var probe struct {
		SchemaVersion *int `json:"schema_version"`
	}
	_ = json.Unmarshal([]byte(raw), &probe)
	if probe.SchemaVersion == nil {
		settings.SchemaVersion = 0
	}
	normalized, warnings := settings.Normalize()
	return normalized, warnings, nil
}

// SaveSettings validates and persists normalized AppSettings in SQLite.
func (s *Store) SaveSettings(ctx context.Context, settings domain.AppSettings) error {
	normalized, _ := settings.Normalize()
	payload, err := json.Marshal(normalized)
	if err != nil {
		return fmt.Errorf("store: marshal settings: %w", err)
	}
	return s.setKV(ctx, kvKeyAppSettings, string(payload))
}

// LoadWindowStates implements mygo.WindowStateStore preserving all WindowState fields as JSON.
func (s *Store) LoadWindowStates() (map[string]mygo.WindowState, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, found, err := s.getKV(ctx, kvKeyWindowStates)
	if err != nil || !found {
		return nil, err
	}
	var states map[string]mygo.WindowState
	if err := json.Unmarshal([]byte(raw), &states); err != nil {
		return nil, fmt.Errorf("store: decode window states: %w", err)
	}
	return states, nil
}

// SaveWindowStates implements mygo.WindowStateStore replacing the stored state snapshot atomically.
func (s *Store) SaveWindowStates(states map[string]mygo.WindowState) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if len(states) == 0 {
		states = map[string]mygo.WindowState{}
	}
	payload, err := json.Marshal(states)
	if err != nil {
		return fmt.Errorf("store: encode window states: %w", err)
	}
	return s.setKV(ctx, kvKeyWindowStates, string(payload))
}

func (s *Store) getKV(ctx context.Context, key string) (string, bool, error) {
	rows, err := s.db.Query(ctx, `SELECT value FROM kv_settings WHERE key = ?`, key)
	if err != nil {
		return "", false, fmt.Errorf("store: read kv %q: %w", key, err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return "", false, nil
	}
	val, ok := rows.Values[0][0].(string)
	if !ok {
		return "", false, fmt.Errorf("store: kv %q has unexpected type %T", key, rows.Values[0][0])
	}
	return val, true, nil
}

func (s *Store) setKV(ctx context.Context, key, value string) error {
	_, err := s.db.Execute(ctx, `INSERT INTO kv_settings (key, value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("store: write kv %q: %w", key, err)
	}
	return nil
}

var _ mygo.WindowStateStore = (*Store)(nil)
