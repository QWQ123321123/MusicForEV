package theme

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"musicforev/internal/domain"
)

// Color is a UI-agnostic sRGBA color with alpha in [0, 1].
type Color struct {
	R uint8   `json:"r"`
	G uint8   `json:"g"`
	B uint8   `json:"b"`
	A float32 `json:"a"`
}

// UnmarshalJSON accepts either a hex string ("#RRGGBB" / "#RRGGBBAA") or an {r, g, b, a} object.
func (c *Color) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var hexStr string
		if err := json.Unmarshal(data, &hexStr); err != nil {
			return err
		}
		parsed, err := ParseHexColor(hexStr)
		if err != nil {
			return err
		}
		*c = parsed
		return nil
	}
	type rawColor struct {
		R uint8    `json:"r"`
		G uint8    `json:"g"`
		B uint8    `json:"b"`
		A *float32 `json:"a"`
	}
	var rc rawColor
	if err := json.Unmarshal(data, &rc); err != nil {
		return err
	}
	alpha := float32(1)
	if rc.A != nil {
		alpha = *rc.A
	}
	*c = rgba(rc.R, rc.G, rc.B, alpha).WithAlpha(alpha)
	return nil
}

// ParseHexColor parses "#RGB", "#RRGGBB", or "#RRGGBBAA" into a theme Color.
func ParseHexColor(raw string) (Color, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "#")
	switch len(s) {
	case 3:
		r, err1 := strconv.ParseUint(strings.Repeat(s[0:1], 2), 16, 8)
		g, err2 := strconv.ParseUint(strings.Repeat(s[1:2], 2), 16, 8)
		b, err3 := strconv.ParseUint(strings.Repeat(s[2:3], 2), 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return Color{}, fmt.Errorf("invalid hex color %q", raw)
		}
		return rgb(uint8(r), uint8(g), uint8(b)), nil
	case 6:
		r, err1 := strconv.ParseUint(s[0:2], 16, 8)
		g, err2 := strconv.ParseUint(s[2:4], 16, 8)
		b, err3 := strconv.ParseUint(s[4:6], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return Color{}, fmt.Errorf("invalid hex color %q", raw)
		}
		return rgb(uint8(r), uint8(g), uint8(b)), nil
	case 8:
		r, err1 := strconv.ParseUint(s[0:2], 16, 8)
		g, err2 := strconv.ParseUint(s[2:4], 16, 8)
		b, err3 := strconv.ParseUint(s[4:6], 16, 8)
		a, err4 := strconv.ParseUint(s[6:8], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			return Color{}, fmt.Errorf("invalid hex color %q", raw)
		}
		return rgba(uint8(r), uint8(g), uint8(b), float32(a)/255.0), nil
	default:
		return Color{}, fmt.Errorf("invalid hex color %q", raw)
	}
}

func rgb(r, g, b uint8) Color {
	return Color{R: r, G: g, B: b, A: 1}
}

func rgba(r, g, b uint8, a float32) Color {
	return Color{R: r, G: g, B: b, A: a}
}

// WithAlpha returns a copy of c with alpha clamped to [0, 1].
func (c Color) WithAlpha(a float32) Color {
	if a < 0 {
		a = 0
	} else if a > 1 {
		a = 1
	}
	c.A = a
	return c
}

// Variant classifies whether a theme uses a light or dark surface polarity.
type Variant string

const (
	VariantLight Variant = "light"
	VariantDark  Variant = "dark"
)

// Colors gathers every semantic color consumed by internal/ui.
type Colors struct {
	WindowBg               Color      `json:"window_bg"`
	SidebarBg              Color      `json:"sidebar_bg"`
	SidebarVibrancyBg      Color      `json:"sidebar_vibrancy_bg"`
	Surface                Color      `json:"surface"`
	SurfaceHover           Color      `json:"surface_hover"`
	SurfaceActive          Color      `json:"surface_active"`
	ControlBg              Color      `json:"control_bg"`
	ControlHoverBg         Color      `json:"control_hover_bg"`
	ControlBorder          Color      `json:"control_border"`
	PlayerBarBg            Color      `json:"player_bar_bg"`
	OverlayBg              Color      `json:"overlay_bg"`
	OverlayCardBg          Color      `json:"overlay_card_bg"`
	GlassSidebarBg         Color      `json:"glass_sidebar_bg"`
	GlassCardBg            Color      `json:"glass_card_bg"`
	GlassPlayerBarBg       Color      `json:"glass_player_bar_bg"`
	GlassControlBg         Color      `json:"glass_control_bg"`
	GlassControlHoverBg    Color      `json:"glass_control_hover_bg"`
	GlassControlBorder     Color      `json:"glass_control_border"`
	GlassBorder            Color      `json:"glass_border"`
	GlassDivider           Color      `json:"glass_divider"`
	GlassShadow            Color      `json:"glass_shadow"`
	GlassArtworkBg         Color      `json:"glass_artwork_bg"`
	GlassTrackRail         Color      `json:"glass_track_rail"`
	VeilHorizontalAlphas   [5]float32 `json:"veil_horizontal_alphas"`
	VeilBottomAlphas       [3]float32 `json:"veil_bottom_alphas"`
	TextPrimary            Color      `json:"text_primary"`
	TextSecondary          Color      `json:"text_secondary"`
	TextMuted              Color      `json:"text_muted"`
	WallpaperTextSecondary Color      `json:"wallpaper_text_secondary"`
	WallpaperTextMuted     Color      `json:"wallpaper_text_muted"`
	WallpaperTextShadow    Color      `json:"wallpaper_text_shadow"`
	TextOnAccent           Color      `json:"text_on_accent"`
	BorderSubtle           Color      `json:"border_subtle"`
	BorderStrong           Color      `json:"border_strong"`
	Accent                 Color      `json:"accent"`
	AccentHover            Color      `json:"accent_hover"`
	AccentPressed          Color      `json:"accent_pressed"`
	AccentSoft             Color      `json:"accent_soft"`
	AccentBorder           Color      `json:"accent_border"`
	NoticeBg               Color      `json:"notice_bg"`
	NoticeBorder           Color      `json:"notice_border"`
	Danger                 Color      `json:"danger"`
	TrackRail              Color      `json:"track_rail"`
	TrackBuffer            Color      `json:"track_buffer"`
	TrackFill              Color      `json:"track_fill"`
	ArtworkPlaceholder     Color      `json:"artwork_placeholder"`
	VinylDisc              Color      `json:"vinyl_disc"`
	VinylGroove            Color      `json:"vinyl_groove"`
}

// Metrics defines spacing, corner radius, typography scale, and shell dimensions.
type Metrics struct {
	SpaceXS           float32 `json:"space_xs"`
	SpaceSM           float32 `json:"space_sm"`
	SpaceMD           float32 `json:"space_md"`
	SpaceLG           float32 `json:"space_lg"`
	SpaceXL           float32 `json:"space_xl"`
	RadiusSM          float32 `json:"radius_sm"`
	RadiusMD          float32 `json:"radius_md"`
	RadiusLG          float32 `json:"radius_lg"`
	RadiusPill        float32 `json:"radius_pill"`
	FontXS            float32 `json:"font_xs"`
	FontSM            float32 `json:"font_sm"`
	FontBody          float32 `json:"font_body"`
	FontEyebrow       float32 `json:"font_eyebrow"`
	FontBrand         float32 `json:"font_brand"`
	FontHeading       float32 `json:"font_heading"`
	FontTitle         float32 `json:"font_title"`
	SidebarWidth      float32 `json:"sidebar_width"`
	PlayerBarHeight   float32 `json:"player_bar_height"`
	TitleBarMinHeight float32 `json:"title_bar_min_height"`
	ContentMaxWidth   float32 `json:"content_max_width"`
}

const (
	// DisplayFontName is the registered family name of the bundled SIL OFL gothic display face.
	DisplayFontName = "UnifrakturMaguntia"
	// DisplayFontStack resolves decorative English headings with graceful serif fallback.
	DisplayFontStack = "UnifrakturMaguntia, Georgia, serif"
	// EditorialFontStack pairs airy italic serif captions beneath the blackletter display mark.
	EditorialFontStack = "Georgia, Times New Roman, serif"
)

// Fonts defines named font-family stacks referenced by internal/ui.
type Fonts struct {
	Display   string `json:"display"`
	Editorial string `json:"editorial"`
}

func defaultFonts() Fonts {
	return Fonts{
		Display:   DisplayFontStack,
		Editorial: EditorialFontStack,
	}
}

// Tokens is the complete visual contract passed into UI rendering.
type Tokens struct {
	SchemaVersion int     `json:"schema_version"`
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Variant       Variant `json:"variant"`
	Colors        Colors  `json:"colors"`
	Metrics       Metrics `json:"metrics"`
	Fonts         Fonts   `json:"fonts"`
}

// IsDark reports whether this token set represents a dark palette.
func (t Tokens) IsDark() bool {
	return t.Variant == VariantDark
}

func defaultMetrics() Metrics {
	return Metrics{
		SpaceXS:           6,
		SpaceSM:           12,
		SpaceMD:           20,
		SpaceLG:           32,
		SpaceXL:           48,
		RadiusSM:          8,
		RadiusMD:          11,
		RadiusLG:          14,
		RadiusPill:        999,
		FontXS:            12,
		FontSM:            13,
		FontBody:          14,
		FontEyebrow:       18,
		FontBrand:         23,
		FontHeading:       18,
		FontTitle:         28,
		SidebarWidth:      232,
		PlayerBarHeight:   82,
		TitleBarMinHeight: 40,
		ContentMaxWidth:   980,
	}
}

// WashiLight is the default Japanese warm-paper minimal light preset.
func WashiLight() Tokens {
	return Tokens{
		SchemaVersion: domain.ThemeSchemaVersion,
		ID:            domain.DefaultThemeID,
		Name:          "和纸浅色",
		Variant:       VariantLight,
		Colors: Colors{
			WindowBg:               rgb(247, 245, 240),
			SidebarBg:              rgb(241, 238, 231),
			SidebarVibrancyBg:      rgba(246, 243, 237, 0.74),
			Surface:                rgb(252, 251, 248),
			SurfaceHover:           rgba(36, 32, 26, 0.06),
			SurfaceActive:          rgba(36, 32, 26, 0.11),
			ControlBg:              rgb(243, 240, 233),
			ControlHoverBg:         rgb(235, 231, 222),
			ControlBorder:          rgba(36, 32, 26, 0.14),
			PlayerBarBg:            rgb(243, 240, 233),
			OverlayBg:              rgb(245, 242, 235),
			OverlayCardBg:          rgba(252, 251, 248, 0.88),
			GlassSidebarBg:         rgba(247, 245, 240, 0),
			GlassCardBg:            rgba(252, 250, 246, 0.76),
			GlassPlayerBarBg:       rgba(247, 245, 240, 0),
			GlassControlBg:         rgba(255, 254, 251, 0.62),
			GlassControlHoverBg:    rgba(255, 255, 255, 0.86),
			GlassControlBorder:     rgba(36, 32, 26, 0.14),
			GlassBorder:            rgba(255, 254, 251, 0.48),
			GlassDivider:           rgba(34, 31, 26, 0.10),
			GlassShadow:            rgba(28, 24, 18, 0.04),
			GlassArtworkBg:         rgba(232, 227, 217, 0.72),
			GlassTrackRail:         rgba(34, 31, 26, 0.12),
			VeilHorizontalAlphas:   [5]float32{0.62, 0.50, 0.28, 0.11, 0.02},
			VeilBottomAlphas:       [3]float32{0.70, 0.36, 0},
			TextPrimary:            rgb(26, 24, 21),
			TextSecondary:          rgb(64, 59, 52),
			TextMuted:              rgb(96, 90, 81),
			WallpaperTextSecondary: rgb(42, 38, 33),
			WallpaperTextMuted:     rgb(68, 63, 56),
			WallpaperTextShadow:    rgba(252, 250, 246, 0.90),
			TextOnAccent:           rgb(250, 248, 244),
			BorderSubtle:           rgba(36, 32, 26, 0.11),
			BorderStrong:           rgba(36, 32, 26, 0.24),
			Accent:                 rgb(41, 72, 87),
			AccentHover:            rgb(33, 59, 72),
			AccentPressed:          rgb(26, 47, 58),
			AccentSoft:             rgba(41, 72, 87, 0.13),
			AccentBorder:           rgba(41, 72, 87, 0.56),
			NoticeBg:               rgba(244, 240, 231, 0.92),
			NoticeBorder:           rgba(36, 32, 26, 0.16),
			Danger:                 rgb(158, 62, 57),
			TrackRail:              rgb(224, 219, 208),
			TrackBuffer:            rgb(202, 195, 181),
			TrackFill:              rgb(41, 72, 87),
			ArtworkPlaceholder:     rgb(233, 228, 218),
			VinylDisc:              rgb(36, 34, 31),
			VinylGroove:            rgba(247, 245, 240, 0.08),
		},
		Metrics: defaultMetrics(),
		Fonts:   defaultFonts(),
	}
}

// SumiDark is the paired muted ink minimal dark preset with soft luminous hairlines for layered surfaces.
func SumiDark() Tokens {
	return Tokens{
		SchemaVersion: domain.ThemeSchemaVersion,
		ID:            domain.DefaultDarkThemeID,
		Name:          "墨韵深色",
		Variant:       VariantDark,
		Colors: Colors{
			WindowBg:               rgb(20, 20, 22),
			SidebarBg:              rgb(26, 26, 29),
			SidebarVibrancyBg:      rgba(24, 24, 27, 0.72),
			Surface:                rgb(33, 33, 37),
			SurfaceHover:           rgba(255, 255, 255, 0.08),
			SurfaceActive:          rgba(255, 255, 255, 0.14),
			ControlBg:              rgba(255, 255, 255, 0.07),
			ControlHoverBg:         rgba(255, 255, 255, 0.14),
			ControlBorder:          rgba(255, 255, 255, 0.14),
			PlayerBarBg:            rgb(24, 24, 27),
			OverlayBg:              rgb(18, 18, 20),
			OverlayCardBg:          rgba(30, 30, 34, 0.88),
			GlassSidebarBg:         rgba(20, 20, 22, 0),
			GlassCardBg:            rgba(18, 18, 22, 0.76),
			GlassPlayerBarBg:       rgba(20, 20, 22, 0),
			GlassControlBg:         rgba(255, 255, 255, 0.10),
			GlassControlHoverBg:    rgba(255, 255, 255, 0.18),
			GlassControlBorder:     rgba(255, 255, 255, 0.16),
			GlassBorder:            rgba(255, 255, 255, 0.11),
			GlassDivider:           rgba(255, 255, 255, 0.09),
			GlassShadow:            rgba(0, 0, 0, 0.18),
			GlassArtworkBg:         rgba(255, 255, 255, 0.10),
			GlassTrackRail:         rgba(255, 255, 255, 0.14),
			VeilHorizontalAlphas:   [5]float32{0.68, 0.56, 0.32, 0.14, 0.04},
			VeilBottomAlphas:       [3]float32{0.76, 0.40, 0},
			TextPrimary:            rgb(245, 243, 239),
			TextSecondary:          rgb(214, 210, 204),
			TextMuted:              rgb(182, 177, 170),
			WallpaperTextSecondary: rgb(232, 229, 224),
			WallpaperTextMuted:     rgb(204, 200, 194),
			WallpaperTextShadow:    rgba(8, 8, 11, 0.82),
			TextOnAccent:           rgb(19, 21, 24),
			BorderSubtle:           rgba(255, 255, 255, 0.10),
			BorderStrong:           rgba(255, 255, 255, 0.24),
			Accent:                 rgb(164, 198, 216),
			AccentHover:            rgb(184, 214, 230),
			AccentPressed:          rgb(142, 179, 199),
			AccentSoft:             rgba(164, 198, 216, 0.22),
			AccentBorder:           rgba(164, 198, 216, 0.64),
			NoticeBg:               rgba(34, 34, 40, 0.90),
			NoticeBorder:           rgba(255, 255, 255, 0.16),
			Danger:                 rgb(228, 126, 120),
			TrackRail:              rgba(255, 255, 255, 0.14),
			TrackBuffer:            rgba(255, 255, 255, 0.26),
			TrackFill:              rgb(164, 198, 216),
			ArtworkPlaceholder:     rgba(255, 255, 255, 0.08),
			VinylDisc:              rgb(14, 14, 16),
			VinylGroove:            rgba(245, 243, 239, 0.09),
		},
		Metrics: defaultMetrics(),
		Fonts:   defaultFonts(),
	}
}

// WarmVinyl is the built-in warm espresso-and-brass vintage vinyl listening theme.
func WarmVinyl() Tokens {
	return Tokens{
		SchemaVersion: domain.ThemeSchemaVersion,
		ID:            domain.WarmVinylThemeID,
		Name:          "暖调黑胶",
		Variant:       VariantDark,
		Colors: Colors{
			WindowBg:               rgb(26, 22, 19),
			SidebarBg:              rgb(33, 28, 24),
			SidebarVibrancyBg:      rgba(31, 26, 22, 0.76),
			Surface:                rgb(42, 36, 30),
			SurfaceHover:           rgba(246, 228, 200, 0.08),
			SurfaceActive:          rgba(246, 228, 200, 0.14),
			ControlBg:              rgba(246, 228, 200, 0.08),
			ControlHoverBg:         rgba(246, 228, 200, 0.15),
			ControlBorder:          rgba(232, 204, 166, 0.17),
			PlayerBarBg:            rgb(30, 25, 21),
			OverlayBg:              rgb(23, 19, 16),
			OverlayCardBg:          rgba(38, 32, 27, 0.88),
			GlassSidebarBg:         rgba(26, 22, 19, 0),
			GlassCardBg:            rgba(28, 23, 19, 0.78),
			GlassPlayerBarBg:       rgba(26, 22, 19, 0),
			GlassControlBg:         rgba(246, 228, 200, 0.10),
			GlassControlHoverBg:    rgba(246, 228, 200, 0.18),
			GlassControlBorder:     rgba(232, 204, 166, 0.18),
			GlassBorder:            rgba(238, 214, 180, 0.13),
			GlassDivider:           rgba(238, 214, 180, 0.10),
			GlassShadow:            rgba(8, 5, 3, 0.24),
			GlassArtworkBg:         rgba(246, 228, 200, 0.10),
			GlassTrackRail:         rgba(246, 228, 200, 0.16),
			VeilHorizontalAlphas:   [5]float32{0.70, 0.56, 0.34, 0.15, 0.04},
			VeilBottomAlphas:       [3]float32{0.78, 0.42, 0},
			TextPrimary:            rgb(246, 237, 223),
			TextSecondary:          rgb(214, 199, 179),
			TextMuted:              rgb(174, 157, 137),
			WallpaperTextSecondary: rgb(234, 221, 203),
			WallpaperTextMuted:     rgb(204, 189, 169),
			WallpaperTextShadow:    rgba(12, 8, 5, 0.84),
			TextOnAccent:           rgb(28, 22, 17),
			BorderSubtle:           rgba(238, 214, 180, 0.11),
			BorderStrong:           rgba(238, 214, 180, 0.26),
			Accent:                 rgb(216, 164, 102),
			AccentHover:            rgb(228, 181, 122),
			AccentPressed:          rgb(194, 143, 84),
			AccentSoft:             rgba(216, 164, 102, 0.22),
			AccentBorder:           rgba(216, 164, 102, 0.64),
			NoticeBg:               rgba(44, 37, 31, 0.92),
			NoticeBorder:           rgba(232, 204, 166, 0.20),
			Danger:                 rgb(228, 122, 108),
			TrackRail:              rgba(246, 228, 200, 0.15),
			TrackBuffer:            rgba(246, 228, 200, 0.28),
			TrackFill:              rgb(216, 164, 102),
			ArtworkPlaceholder:     rgba(246, 228, 200, 0.09),
			VinylDisc:              rgb(18, 15, 13),
			VinylGroove:            rgba(242, 224, 194, 0.10),
		},
		Metrics: defaultMetrics(),
		Fonts:   defaultFonts(),
	}
}

// Resolve picks the active built-in token set for the selected theme ID, polarity mode, and OS dark state.
func Resolve(themeID string, mode domain.ThemeMode, systemDark bool) Tokens {
	wantDark := false
	switch mode {
	case domain.ThemeModeDark:
		wantDark = true
	case domain.ThemeModeLight:
		wantDark = false
	case domain.ThemeModeSystem:
		wantDark = systemDark
	default:
		wantDark = false
	}

	switch strings.TrimSpace(themeID) {
	case domain.WarmVinylThemeID:
		return WarmVinyl()
	case domain.DefaultThemeID, domain.DefaultDarkThemeID, "":
		if wantDark {
			return SumiDark()
		}
		return WashiLight()
	default:
		if wantDark {
			return SumiDark()
		}
		return WashiLight()
	}
}
