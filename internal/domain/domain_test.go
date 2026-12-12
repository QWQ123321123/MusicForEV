package domain

import (
	"errors"
	"math"
	"testing"
)

func TestTrackKeyRoundTrip(t *testing.T) {
	key, err := FormatTrackKey("mock-source", "track:001")
	if err != nil {
		t.Fatalf("FormatTrackKey failed: %v", err)
	}
	if key != "mock-source:track:001" {
		t.Fatalf("unexpected key %q", key)
	}
	src, item, err := key.Parse()
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if src != "mock-source" || item != "track:001" {
		t.Fatalf("got (%q, %q)", src, item)
	}
}

func TestTrackKeyRejectsMalformed(t *testing.T) {
	if _, err := FormatTrackKey("bad:src", "1"); !errors.Is(err, ErrInvalidTrackKey) {
		t.Fatalf("expected ErrInvalidTrackKey for colon in source, got %v", err)
	}
	for _, raw := range []TrackKey{"", "nocolon", ":item", "src:", " :item", "src: "} {
		if _, _, err := raw.Parse(); !errors.Is(err, ErrInvalidTrackKey) {
			t.Fatalf("expected ErrInvalidTrackKey for %q, got %v", raw, err)
		}
	}
}

func TestSettingsNormalizeMigratesAutoPauseDefault(t *testing.T) {
	legacy := DefaultSettings()
	legacy.SchemaVersion = 1
	legacy.AutoPauseOnDeviceLost = false
	got, _ := legacy.Normalize()
	if !got.AutoPauseOnDeviceLost {
		t.Fatal("schema 1 settings should migrate to auto pause enabled")
	}
	if got.SchemaVersion != SettingsSchemaVersion {
		t.Fatalf("schema version = %d", got.SchemaVersion)
	}

	current := DefaultSettings()
	current.AutoPauseOnDeviceLost = false
	got, _ = current.Normalize()
	if got.AutoPauseOnDeviceLost {
		t.Fatal("an explicit opt-out in the current schema must survive normalization")
	}
}

func TestSettingsNormalizeFallsBackSafely(t *testing.T) {
	in := AppSettings{
		SchemaVersion: 0,
		ThemeID:       "",
		ThemeMode:     "neon",
		CloseAction:   "explode",
		CacheMaxBytes: 12,
		CrossfadeSec:  math.NaN(),
		PlaybackSpeed: 99,
		PluginGainDB: map[string]float64{
			"loud": 40,
			"soft": -40,
			"nan":  math.Inf(1),
		},
	}
	got, warnings := in.Normalize()
	if len(warnings) == 0 {
		t.Fatal("expected normalization warnings")
	}
	if got.SchemaVersion != SettingsSchemaVersion {
		t.Fatalf("schema version = %d", got.SchemaVersion)
	}
	if got.ThemeID != DefaultThemeID || got.ThemeMode != ThemeModeLight {
		t.Fatalf("unexpected theme defaults: %+v", got)
	}
	if got.CloseAction != CloseActionTray {
		t.Fatalf("close action = %q", got.CloseAction)
	}
	if got.CacheMaxBytes != DefaultCacheMaxBytes {
		t.Fatalf("cache max = %d", got.CacheMaxBytes)
	}
	if got.PlaybackSpeed != 1.0 || got.CrossfadeSec != 2.5 {
		t.Fatalf("unexpected playback defaults: speed=%v crossfade=%v", got.PlaybackSpeed, got.CrossfadeSec)
	}
	if got.PluginGainDB["loud"] != 24 || got.PluginGainDB["soft"] != -24 || got.PluginGainDB["nan"] != 0 {
		t.Fatalf("unexpected clamped plugin gains: %+v", got.PluginGainDB)
	}
}

func TestWallpaperSettingsNormalize(t *testing.T) {
	in := WallpaperSettings{
		LightID:      "../escape.png",
		DarkID:       "ok_dark.mp4",
		Fit:          "stretch",
		AnchorX:      0.1,
		AnchorY:      0.9,
		ScrimOpacity: 2.0,
		Blur:         64,
	}
	got := in.Normalize()
	if got.LightID != "" || got.DarkID != "ok_dark.mp4" {
		t.Fatalf("unexpected sanitized IDs: %+v", got)
	}
	if got.Fit != WallpaperFitCover || got.AnchorX != 0 || got.AnchorY != 1 {
		t.Fatalf("unexpected fit/anchor: %+v", got)
	}
	if got.ScrimOpacity != MaxWallpaperScrimOpacity || got.Blur != MaxWallpaperBlur {
		t.Fatalf("unexpected scrim/blur clamp: %+v", got)
	}
	zero := (WallpaperSettings{ScrimOpacity: -0.2, AnchorX: math.NaN(), AnchorY: math.NaN()}).Normalize()
	if zero.ScrimOpacity != DefaultWallpaperScrimOpacity || zero.AnchorX != 0.5 || zero.AnchorY != 0.5 {
		t.Fatalf("unexpected fallback defaults: %+v", zero)
	}
	clearScrim := (WallpaperSettings{ScrimOpacity: 0, AnchorX: 0, AnchorY: 0}).Normalize()
	if clearScrim.ScrimOpacity != 0 || clearScrim.AnchorX != 0 || clearScrim.AnchorY != 0 {
		t.Fatalf("expected valid zero scrim and top-left anchor preserved, got %+v", clearScrim)
	}
}
