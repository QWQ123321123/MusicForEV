package ui

import (
	mygoui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"musicforev/internal/theme"
)

// frostBackdropShader blurs rendered wallpaper content behind translucent panels and tints it without extra animation frames.
var frostBackdropShader = shader.MustCompile(`package main

var Tint vec4

func Fragment(dst vec4, pos vec2) vec4 {
	b := backdropSample(pos)
	rgb := mix(b.rgb, Tint.rgb, Tint.a)
	return vec4(rgb, 1)
}
`)

// uiPalette resolves context-sensitive colors for opaque/Mica versus custom-wallpaper frosted surfaces.
type uiPalette struct {
	hasWallpaper   bool
	sidebarBg      theme.Color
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
	cl := tok.Colors
	if hasWallpaper {
		return uiPalette{
			hasWallpaper:   true,
			sidebarBg:      cl.GlassSidebarBg,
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
		textPrimary:    cl.TextPrimary,
		textSecondary:  cl.TextSecondary,
		textMuted:      cl.TextMuted,
		accent:         cl.Accent,
		accentSoft:     cl.AccentSoft,
		accentBorder:   cl.AccentBorder,
		textOnAccent:   cl.TextOnAccent,
	}
}

func renderFrostLayer(c *mygoui.Context, key string, tint theme.Color, radius, blur float32) {
	uniformTint := []float32{
		float32(tint.R) / 255,
		float32(tint.G) / 255,
		float32(tint.B) / 255,
		tint.A,
	}
	opts := shader.Options{
		BackdropBlur: blur,
		Radius:       radius,
		Uniforms:     map[string]any{"Tint": uniformTint},
	}
	mygoui.Box(c.Key(key)).
		Absolute().
		Top(0).
		Right(0).
		Bottom(0).
		Left(0).
		ZIndex(-1).
		IgnoreInput(true).
		Draw(func(p *mygoui.Painter, r mygoui.Rect) {
			frostBackdropShader.Draw(p, r, opts)
		})
}

func applyBackdropTextShadow(el mygoui.Element, pal uiPalette, blur float32) mygoui.Element {
	if !pal.hasWallpaper {
		return el
	}
	return el.TextShadow(0, 1, blur, toColor(pal.textShadow))
}

func toColor(c theme.Color) mygoui.Color {
	if c.A >= 1 {
		return mygoui.RGB(c.R, c.G, c.B)
	}
	if c.A <= 0 {
		return mygoui.RGBA(c.R, c.G, c.B, 0)
	}
	return mygoui.RGBA(c.R, c.G, c.B, c.A)
}

func applyUITheme(c *mygoui.Context, tok theme.Tokens) {
	var base *mygoui.Theme
	if tok.IsDark() {
		base = mygoui.DarkTheme()
	} else {
		base = mygoui.LightTheme()
	}
	cloned := *base
	cloned.Dark = tok.IsDark()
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
