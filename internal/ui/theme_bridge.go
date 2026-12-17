package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

// ThemeResolver resolves built-in and hot-reloaded custom JSON theme tokens without exposing file I/O to internal/ui.
type ThemeResolver interface {
	ResolveTheme(themeID string, mode domain.ThemeMode, systemDark bool) theme.Tokens
}

func resolveTokens(resolver ThemeResolver, settings domain.AppSettings, systemDark bool) theme.Tokens {
	if resolver != nil {
		return resolver.ResolveTheme(settings.ThemeID, settings.ThemeMode, systemDark)
	}
	return theme.Resolve(settings.ThemeID, settings.ThemeMode, systemDark)
}

// uiPalette resolves context-sensitive colors for opaque/Mica versus seamless wallpaper-veiled surfaces.
type uiPalette struct {
	feedback       s.Attr
	hasWallpaper   bool
	sidebarBg      theme.Color
	sidebarDivider theme.Color
	paneBg         theme.Color
	cardBg         theme.Color
	playerBarBg    theme.Color
	controlBg      theme.Color
	controlHoverBg theme.Color
	controlBorder  theme.Color
	border         theme.Color
	borderStrong   theme.Color
	divider        theme.Color
	cardShadow     theme.Color
	artworkBg      theme.Color
	trackRail      theme.Color
	trackBuffer    theme.Color
	trackFill      theme.Color
	surfaceHover   theme.Color
	surfaceActive  theme.Color
	drawerBg       theme.Color
	textPrimary    theme.Color
	textSecondary  theme.Color
	textMuted      theme.Color
	textShadow     theme.Color
	accent         theme.Color
	accentSoft     theme.Color
	accentBorder   theme.Color
	textOnAccent   theme.Color
}

func resolvePalette(tok theme.Tokens, hasWallpaper, vibrancy bool) uiPalette {
	p := paletteColors(tok, hasWallpaper, vibrancy)
	// Decode the two states once per palette, not again for every button
	// and each visible row. Theme and wallpaper changes build a fresh pair.
	p.feedback = s.Of(s.Hover(s.Background(toColor(p.surfaceHover))), s.Pressed(s.Background(toColor(p.surfaceActive))))
	return p
}

func paletteColors(tok theme.Tokens, hasWallpaper, vibrancy bool) uiPalette {
	cl := tok.Colors
	if hasWallpaper {
		return uiPalette{
			hasWallpaper:   true,
			sidebarBg:      cl.GlassSidebarBg,
			sidebarDivider: theme.Color{},
			paneBg:         cl.WindowBg.WithAlpha(0),
			cardBg:         cl.GlassCardBg,
			playerBarBg:    cl.GlassPlayerBarBg,
			controlBg:      cl.GlassControlBg,
			controlHoverBg: cl.GlassControlHoverBg,
			controlBorder:  cl.GlassControlBorder,
			border:         cl.GlassBorder,
			borderStrong:   cl.BorderStrong,
			divider:        cl.GlassDivider,
			cardShadow:     cl.GlassShadow,
			artworkBg:      cl.GlassArtworkBg,
			trackRail:      cl.GlassTrackRail,
			trackBuffer:    cl.TrackBuffer,
			trackFill:      cl.TrackFill,
			surfaceHover:   cl.GlassControlHoverBg,
			surfaceActive:  cl.SurfaceActive,
			drawerBg:       cl.OverlayBg.WithAlpha(0.92),
			textPrimary:    cl.TextPrimary,
			textSecondary:  cl.WallpaperTextSecondary,
			textMuted:      cl.WallpaperTextMuted,
			textShadow:     cl.WallpaperTextShadow,
			accent:         cl.Accent,
			accentSoft:     cl.AccentSoft,
			accentBorder:   cl.AccentBorder,
			textOnAccent:   cl.TextOnAccent,
		}
	}
	sideBg := cl.SidebarBg
	if vibrancy {
		sideBg = cl.SidebarVibrancyBg
	}
	return uiPalette{
		hasWallpaper:   false,
		sidebarBg:      sideBg,
		sidebarDivider: cl.BorderSubtle,
		paneBg:         cl.WindowBg,
		cardBg:         cl.Surface,
		playerBarBg:    cl.PlayerBarBg,
		controlBg:      cl.ControlBg,
		controlHoverBg: cl.ControlHoverBg,
		controlBorder:  cl.ControlBorder,
		border:         cl.BorderSubtle,
		borderStrong:   cl.BorderStrong,
		divider:        cl.BorderSubtle,
		artworkBg:      cl.ArtworkPlaceholder,
		trackRail:      cl.TrackRail,
		trackBuffer:    cl.TrackBuffer,
		trackFill:      cl.TrackFill,
		surfaceHover:   cl.SurfaceHover,
		surfaceActive:  cl.SurfaceActive,
		drawerBg:       cl.Surface,
		textPrimary:    cl.TextPrimary,
		textSecondary:  cl.TextSecondary,
		textMuted:      cl.TextMuted,
		accent:         cl.Accent,
		accentSoft:     cl.AccentSoft,
		accentBorder:   cl.AccentBorder,
		textOnAccent:   cl.TextOnAccent,
	}
}

func applyBackdropTextShadow(el mygoui.Element, pal uiPalette, blur float32) mygoui.Element {
	if !pal.hasWallpaper {
		return el
	}

	return el.Style(mygoui.TextShadow(0, 1, blur, toColor(pal.textShadow)))
}

func toColor(c theme.Color) s.Color {
	if c.A >= 1 {
		return s.RGB(c.R, c.G, c.B)
	}
	if c.A <= 0 {
		return s.RGBA(c.R, c.G, c.B, 0)
	}
	return s.RGBA(c.R, c.G, c.B, c.A)
}

func applyUITheme(tok theme.Tokens) {
	c := mygoui.Current()
	var base *mygoui.Theme
	if tok.IsDark() {
		base = mygoui.DarkTheme()
	} else {
		base = mygoui.LightTheme()
	}
	cloned := *base
	cloned.Dark = tok.IsDark()
	cloned.TooltipDelay = 750 * time.Millisecond
	cloned.Background = toColor(tok.Colors.WindowBg)
	cloned.Surface = toColor(tok.Colors.Surface)
	cloned.SurfaceHover = toColor(tok.Colors.SurfaceHover)
	cloned.SurfacePressed = toColor(tok.Colors.SurfaceActive)
	cloned.Border = toColor(tok.Colors.BorderSubtle)
	cloned.Text = toColor(tok.Colors.TextPrimary)
	cloned.TextMuted = toColor(tok.Colors.TextMuted)
	cloned.Accent = toColor(tok.Colors.Accent)
	cloned.AccentHover = toColor(tok.Colors.AccentHover)
	cloned.AccentPressed = toColor(tok.Colors.AccentPressed)
	cloned.AccentText = toColor(tok.Colors.TextOnAccent)
	c.SetTheme(&cloned)
}
