package theme

import "musicforev/internal/domain"

// Color is a UI-agnostic sRGBA color with alpha in [0, 1].
type Color struct {
	R uint8   `json:"r"`
	G uint8   `json:"g"`
	B uint8   `json:"b"`
	A float32 `json:"a"`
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
	WindowBg           Color `json:"window_bg"`
	SidebarBg          Color `json:"sidebar_bg"`
	SidebarVibrancyBg  Color `json:"sidebar_vibrancy_bg"`
	Surface            Color `json:"surface"`
	SurfaceHover       Color `json:"surface_hover"`
	SurfaceActive      Color `json:"surface_active"`
	PlayerBarBg        Color `json:"player_bar_bg"`
	OverlayBg          Color `json:"overlay_bg"`
	OverlayCardBg      Color `json:"overlay_card_bg"`
	TextPrimary        Color `json:"text_primary"`
	TextSecondary      Color `json:"text_secondary"`
	TextMuted          Color `json:"text_muted"`
	TextOnAccent       Color `json:"text_on_accent"`
	BorderSubtle       Color `json:"border_subtle"`
	BorderStrong       Color `json:"border_strong"`
	Accent             Color `json:"accent"`
	AccentHover        Color `json:"accent_hover"`
	AccentPressed      Color `json:"accent_pressed"`
	AccentSoft         Color `json:"accent_soft"`
	NoticeBg           Color `json:"notice_bg"`
	NoticeBorder       Color `json:"notice_border"`
	Danger             Color `json:"danger"`
	TrackRail          Color `json:"track_rail"`
	TrackBuffer        Color `json:"track_buffer"`
	TrackFill          Color `json:"track_fill"`
	ArtworkPlaceholder Color `json:"artwork_placeholder"`
	VinylDisc          Color `json:"vinyl_disc"`
	VinylGroove        Color `json:"vinyl_groove"`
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
	FontBrand         float32 `json:"font_brand"`
	FontHeading       float32 `json:"font_heading"`
	FontTitle         float32 `json:"font_title"`
	SidebarWidth      float32 `json:"sidebar_width"`
	PlayerBarHeight   float32 `json:"player_bar_height"`
	TitleBarMinHeight float32 `json:"title_bar_min_height"`
	ContentMaxWidth   float32 `json:"content_max_width"`
}

// Tokens is the complete visual contract passed into UI rendering.
type Tokens struct {
	SchemaVersion int     `json:"schema_version"`
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Variant       Variant `json:"variant"`
	Colors        Colors  `json:"colors"`
	Metrics       Metrics `json:"metrics"`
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
		RadiusSM:          6,
		RadiusMD:          10,
		RadiusLG:          14,
		RadiusPill:        999,
		FontXS:            11,
		FontSM:            12.5,
		FontBody:          13.5,
		FontBrand:         15,
		FontHeading:       16,
		FontTitle:         26,
		SidebarWidth:      220,
		PlayerBarHeight:   76,
		TitleBarMinHeight: 40,
		ContentMaxWidth:   820,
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
			WindowBg:           rgb(247, 245, 240),
			SidebarBg:          rgb(241, 238, 231),
			SidebarVibrancyBg:  rgba(245, 242, 236, 0.72),
			Surface:            rgb(252, 251, 248),
			SurfaceHover:       rgb(239, 235, 227),
			SurfaceActive:      rgb(231, 226, 216),
			PlayerBarBg:        rgb(244, 241, 234),
			OverlayBg:          rgb(245, 242, 235),
			OverlayCardBg:      rgba(252, 251, 248, 0.86),
			TextPrimary:        rgb(34, 32, 29),
			TextSecondary:      rgb(95, 90, 82),
			TextMuted:          rgb(142, 136, 126),
			TextOnAccent:       rgb(250, 248, 244),
			BorderSubtle:       rgb(228, 223, 213),
			BorderStrong:       rgb(206, 199, 185),
			Accent:             rgb(63, 90, 103),
			AccentHover:        rgb(52, 76, 87),
			AccentPressed:      rgb(42, 62, 71),
			AccentSoft:         rgba(63, 90, 103, 0.10),
			NoticeBg:           rgb(239, 235, 226),
			NoticeBorder:       rgb(214, 206, 191),
			Danger:             rgb(158, 71, 66),
			TrackRail:          rgb(226, 221, 210),
			TrackBuffer:        rgb(207, 200, 185),
			TrackFill:          rgb(63, 90, 103),
			ArtworkPlaceholder: rgb(233, 228, 218),
			VinylDisc:          rgb(36, 34, 31),
			VinylGroove:        rgba(247, 245, 240, 0.08),
		},
		Metrics: defaultMetrics(),
	}
}

// SumiDark is the paired muted ink minimal dark preset.
func SumiDark() Tokens {
	return Tokens{
		SchemaVersion: domain.ThemeSchemaVersion,
		ID:            domain.DefaultDarkThemeID,
		Name:          "墨韵深色",
		Variant:       VariantDark,
		Colors: Colors{
			WindowBg:           rgb(22, 21, 19),
			SidebarBg:          rgb(27, 25, 23),
			SidebarVibrancyBg:  rgba(24, 22, 20, 0.72),
			Surface:            rgb(32, 30, 27),
			SurfaceHover:       rgb(40, 37, 33),
			SurfaceActive:      rgb(49, 45, 40),
			PlayerBarBg:        rgb(25, 24, 21),
			OverlayBg:          rgb(20, 19, 17),
			OverlayCardBg:      rgba(34, 32, 28, 0.86),
			TextPrimary:        rgb(234, 229, 220),
			TextSecondary:      rgb(167, 160, 149),
			TextMuted:          rgb(117, 111, 102),
			TextOnAccent:       rgb(21, 20, 18),
			BorderSubtle:       rgb(44, 41, 36),
			BorderStrong:       rgb(65, 60, 52),
			Accent:             rgb(143, 170, 184),
			AccentHover:        rgb(162, 187, 200),
			AccentPressed:      rgb(123, 151, 166),
			AccentSoft:         rgba(143, 170, 184, 0.14),
			NoticeBg:           rgb(37, 34, 29),
			NoticeBorder:       rgb(62, 56, 47),
			Danger:             rgb(200, 117, 111),
			TrackRail:          rgb(47, 44, 39),
			TrackBuffer:        rgb(72, 67, 59),
			TrackFill:          rgb(143, 170, 184),
			ArtworkPlaceholder: rgb(37, 35, 31),
			VinylDisc:          rgb(14, 13, 12),
			VinylGroove:        rgba(234, 229, 220, 0.08),
		},
		Metrics: defaultMetrics(),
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

	switch themeID {
	case domain.DefaultThemeID, domain.DefaultDarkThemeID, "":
		if wantDark {
			return SumiDark()
		}
		return WashiLight()
	default:
		// Unknown or removed external theme IDs fall back safely to the matching polarity preset.
		if wantDark {
			return SumiDark()
		}
		return WashiLight()
	}
}
