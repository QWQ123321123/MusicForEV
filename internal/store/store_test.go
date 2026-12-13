package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo"
	"musicforev/internal/domain"
)

func TestOpenMigrateIdempotentAndIsolation(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "musicforev.db")

	s, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	ver, err := s.SchemaVersion(ctx)
	if err != nil || ver != 6 {
		t.Fatalf("SchemaVersion = (%d, %v), want (6, nil)", ver, err)
	}

	// Verify foreign keys reject dangling tag references.
	if _, err := s.db.Execute(ctx, `INSERT INTO track_tags (track_key, tag_id, created_at) VALUES (?, ?, ?)`, "mock:1", int64(999), int64(1)); err == nil {
		t.Fatal("expected foreign key error for missing tag_id")
	}

	// Verify FTS5 stays in sync with tracks insert/update/delete.
	if _, err := s.db.Execute(ctx, `INSERT INTO tracks (track_key, source_id, item_id, title, artist, album) VALUES (?, ?, ?, ?, ?, ?)`,
		"mock:1", "mock", "1", "Haruhikage", "MyGO", "Single"); err != nil {
		t.Fatalf("insert track: %v", err)
	}
	if _, err := s.db.Execute(ctx, `INSERT INTO track_user_meta (track_key, in_library, liked, rating) VALUES (?, 1, 1, 5)`, "mock:1"); err != nil {
		t.Fatalf("insert track_user_meta: %v", err)
	}
	rows, err := s.db.Query(ctx, `SELECT track_key FROM tracks_fts WHERE tracks_fts MATCH ?`, "Haruhikage")
	if err != nil || len(rows.Values) != 1 || rows.Values[0][0] != "mock:1" {
		t.Fatalf("fts query mismatch: rows=%+v err=%v", rows.Values, err)
	}

	// Updating cached track metadata updates FTS index.
	if _, err := s.db.Execute(ctx, `UPDATE tracks SET title = ? WHERE track_key = ?`, "Shiori", "mock:1"); err != nil {
		t.Fatalf("update track: %v", err)
	}
	rows, err = s.db.Query(ctx, `SELECT track_key FROM tracks_fts WHERE tracks_fts MATCH ?`, "Shiori")
	if err != nil || len(rows.Values) != 1 {
		t.Fatalf("fts updated query mismatch: rows=%+v err=%v", rows.Values, err)
	}

	// Deleting source-side cached track must NOT cascade-delete personal metadata.
	if _, err := s.db.Execute(ctx, `DELETE FROM tracks WHERE track_key = ?`, "mock:1"); err != nil {
		t.Fatalf("delete track: %v", err)
	}
	metaRows, err := s.db.Query(ctx, `SELECT liked, rating FROM track_user_meta WHERE track_key = ?`, "mock:1")
	if err != nil || len(metaRows.Values) != 1 || metaRows.Values[0][0] != int64(1) || metaRows.Values[0][1] != int64(5) {
		t.Fatalf("personal metadata was lost on track deletion: rows=%+v err=%v", metaRows.Values, err)
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Reopening runs migrations idempotently.
	s2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("re-Open failed: %v", err)
	}
	defer s2.Close()
	if ver2, err := s2.SchemaVersion(ctx); err != nil || ver2 != 6 {
		t.Fatalf("re-Open SchemaVersion = (%d, %v), want (6, nil)", ver2, err)
	}
}

func TestSettingsRoundTripAndCorruptFallback(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()

	def, warnings, err := s.LoadSettings(ctx)
	if err != nil || len(warnings) != 0 || def.ThemeMode != domain.ThemeModeLight {
		t.Fatalf("initial LoadSettings = (%+v, %v, %v)", def, warnings, err)
	}

	want := domain.DefaultSettings()
	want.ThemeMode = domain.ThemeModeDark
	want.CloseAction = domain.CloseActionQuit
	want.FluidInMainWindow = true
	if err := s.SaveSettings(ctx, want); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	got, warnings, err := s.LoadSettings(ctx)
	if err != nil || len(warnings) != 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadSettings round trip = (%+v, %v, %v), want %+v", got, warnings, err, want)
	}

	// Corrupt JSON falls back safely with a warning rather than failing startup.
	if err := s.setKV(ctx, kvKeyAppSettings, "{broken"); err != nil {
		t.Fatalf("seed corrupt json: %v", err)
	}
	recovered, warnings, err := s.LoadSettings(ctx)
	if err != nil || len(warnings) == 0 || recovered.ThemeMode != domain.ThemeModeLight {
		t.Fatalf("corrupt fallback = (%+v, %v, %v)", recovered, warnings, err)
	}

	// Missing schema_version yields a warning and normalizes to current schema.
	if err := s.setKV(ctx, kvKeyAppSettings, `{"theme_mode":"dark"}`); err != nil {
		t.Fatalf("seed legacy json: %v", err)
	}
	legacy, warnings, err := s.LoadSettings(ctx)
	if err != nil || len(warnings) == 0 || legacy.SchemaVersion != domain.SettingsSchemaVersion || legacy.ThemeMode != domain.ThemeModeDark {
		t.Fatalf("legacy fallback = (%+v, %v, %v)", legacy, warnings, err)
	}
}

func TestWindowStateStorePreservesAllFields(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()

	states := map[string]mygo.WindowState{
		"main": {
			X:           120,
			Y:           80,
			Width:       1180,
			Height:      760,
			PixelX:      180,
			PixelY:      120,
			PixelWidth:  1770,
			PixelHeight: 1140,
			Maximized:   false,
		},
	}
	if err := s.SaveWindowStates(states); err != nil {
		t.Fatalf("SaveWindowStates failed: %v", err)
	}
	got, err := s.LoadWindowStates()
	if err != nil {
		t.Fatalf("LoadWindowStates failed: %v", err)
	}
	if !reflect.DeepEqual(got, states) {
		t.Fatalf("LoadWindowStates = %+v, want %+v", got, states)
	}
	if err := s.SaveWindowStates(nil); err != nil {
		t.Fatalf("clear WindowStates failed: %v", err)
	}
	cleared, err := s.LoadWindowStates()
	if err != nil || len(cleared) != 0 {
		t.Fatalf("expected empty cleared states, got (%+v, %v)", cleared, err)
	}
}
