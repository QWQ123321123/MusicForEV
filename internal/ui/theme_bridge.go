package ui

import (
	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/theme"
)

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
