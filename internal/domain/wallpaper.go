package domain

import (
	"math"
	"strings"
)

// WallpaperKind identifies how a stored wallpaper asset should be decoded and rendered.
type WallpaperKind string

const (
	WallpaperKindImage    WallpaperKind = "image"
	WallpaperKindAnimated WallpaperKind = "animated"
	WallpaperKindVideo    WallpaperKind = "video"
)

// WallpaperFit determines how a wallpaper is scaled within the window frame.
type WallpaperFit string

const (
	WallpaperFitCover   WallpaperFit = "cover"
	WallpaperFitContain WallpaperFit = "contain"
)

// Valid reports whether f is a supported wallpaper fit mode.
func (f WallpaperFit) Valid() bool {
	return f == WallpaperFitCover || f == WallpaperFitContain
}

// WallpaperSlot targets either the light or dark appearance binding independently.
type WallpaperSlot string

const (
	WallpaperSlotLight WallpaperSlot = "light"
	WallpaperSlotDark  WallpaperSlot = "dark"
)

// Valid reports whether s refers to the light or dark wallpaper binding slot.
func (s WallpaperSlot) Valid() bool {
	return s == WallpaperSlotLight || s == WallpaperSlotDark
}

const (
	DefaultWallpaperScrimOpacity = 0.58
	MinWallpaperScrimOpacity     = 0.15
	MaxWallpaperScrimOpacity     = 0.92
	MinWallpaperBlur             = 0.0
	MaxWallpaperBlur             = 32.0
	// MaxWallpaperImageBytes caps imported static and animated image files at 64 MiB.
	MaxWallpaperImageBytes int64 = 64 * 1024 * 1024
	// MaxWallpaperVideoBytes caps imported local video files at 512 MiB.
	MaxWallpaperVideoBytes int64 = 512 * 1024 * 1024
)

// WallpaperItem describes a single wallpaper managed inside <data>/wallpapers/.
type WallpaperItem struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Kind      WallpaperKind `json:"kind"`
	Ext       string        `json:"ext"`
	SizeBytes int64         `json:"size_bytes"`
	AddedAt   int64         `json:"added_at"`
	ThumbFile string        `json:"thumb_file,omitempty"`
}

// WallpaperSettings stores per-polarity bindings and display adjustments.
type WallpaperSettings struct {
	LightID           string       `json:"light_id,omitempty"`
	DarkID            string       `json:"dark_id,omitempty"`
	Fit               WallpaperFit `json:"fit"`
	AnchorX           float64      `json:"anchor_x"`
	AnchorY           float64      `json:"anchor_y"`
	ScrimOpacity      float64      `json:"scrim_opacity"`
	Blur              float64      `json:"blur"`
	ApplyToNowPlaying bool         `json:"apply_to_now_playing"`
}

// DefaultWallpaperSettings returns calm defaults suited to the warm-paper minimal aesthetic.
func DefaultWallpaperSettings() WallpaperSettings {
	return WallpaperSettings{
		Fit:               WallpaperFitCover,
		AnchorX:           0.5,
		AnchorY:           0.5,
		ScrimOpacity:      DefaultWallpaperScrimOpacity,
		Blur:              0,
		ApplyToNowPlaying: false,
	}
}

// IDFor returns the wallpaper ID bound to the given appearance polarity.
func (w WallpaperSettings) IDFor(dark bool) string {
	if dark {
		return w.DarkID
	}
	return w.LightID
}

// IDForSlot returns the wallpaper ID bound to slot.
func (w WallpaperSettings) IDForSlot(slot WallpaperSlot) string {
	if slot == WallpaperSlotDark {
		return w.DarkID
	}
	return w.LightID
}

// Normalize clamps out-of-range fields and replaces unsupported values with safe defaults.
func (w WallpaperSettings) Normalize() WallpaperSettings {
	def := DefaultWallpaperSettings()
	out := w
	out.LightID = sanitizeSingleSegment(out.LightID)
	out.DarkID = sanitizeSingleSegment(out.DarkID)
	if !out.Fit.Valid() {
		out.Fit = def.Fit
	}
	out.AnchorX = snapAnchor(out.AnchorX, def.AnchorX)
	out.AnchorY = snapAnchor(out.AnchorY, def.AnchorY)
	if math.IsNaN(out.ScrimOpacity) || math.IsInf(out.ScrimOpacity, 0) || out.ScrimOpacity == 0 {
		out.ScrimOpacity = def.ScrimOpacity
	} else {
		out.ScrimOpacity = clampFloat(out.ScrimOpacity, MinWallpaperScrimOpacity, MaxWallpaperScrimOpacity)
	}
	if math.IsNaN(out.Blur) || math.IsInf(out.Blur, 0) {
		out.Blur = def.Blur
	} else {
		out.Blur = clampFloat(out.Blur, MinWallpaperBlur, MaxWallpaperBlur)
	}
	return out
}

func snapAnchor(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	switch {
	case v < 0.25:
		return 0
	case v > 0.75:
		return 1
	default:
		return 0.5
	}
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sanitizeSingleSegment(id string) string {
	id = strings.TrimSpace(id)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return ""
	}
	return id
}
