package theme

import (
	"math"
	"testing"

	"musicforev/internal/domain"
)

func relLuminance(c Color) float64 {
	linear := func(u uint8) float64 {
		v := float64(u) / 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

func blendOver(fg, bg Color) Color {
	a := float64(fg.A)
	ch := func(f, b uint8) uint8 {
		return uint8(math.Round(float64(f)*a + float64(b)*(1-a)))
	}
	return rgb(ch(fg.R, bg.R), ch(fg.G, bg.G), ch(fg.B, bg.B))
}

func contrastRatio(a, b Color) float64 {
	la, lb := relLuminance(a), relLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestResolveThemePolarityAndFallback(t *testing.T) {
	if got := Resolve("", domain.ThemeModeLight, true); got.ID != domain.DefaultThemeID || got.IsDark() {
		t.Fatalf("expected washi-light in explicit light mode, got %s", got.ID)
	}
	if got := Resolve(domain.DefaultThemeID, domain.ThemeModeDark, false); got.ID != domain.DefaultDarkThemeID || !got.IsDark() {
		t.Fatalf("expected sumi-dark in explicit dark mode, got %s", got.ID)
	}
	if got := Resolve(domain.DefaultThemeID, domain.ThemeModeSystem, true); got.ID != domain.DefaultDarkThemeID {
		t.Fatalf("expected sumi-dark when following dark OS, got %s", got.ID)
	}
	if got := Resolve(domain.DefaultThemeID, domain.ThemeModeSystem, false); got.ID != domain.DefaultThemeID {
		t.Fatalf("expected washi-light when following light OS, got %s", got.ID)
	}
	if got := Resolve("missing-custom-theme", domain.ThemeModeLight, false); got.ID != domain.DefaultThemeID {
		t.Fatalf("expected fallback to washi-light for unknown theme, got %s", got.ID)
	}
	if got := Resolve("missing-custom-theme", "invalid", true); got.ID != domain.DefaultThemeID {
		t.Fatalf("expected fallback to washi-light for invalid mode, got %s", got.ID)
	}
}

func TestThemeTextContrastMeetsReadabilityFloor(t *testing.T) {
	light := WashiLight()
	if r := contrastRatio(light.Colors.TextMuted, light.Colors.Surface); r < 4.8 {
		t.Fatalf("WashiLight TextMuted contrast on Surface too low: %.2f", r)
	}
	if r := contrastRatio(light.Colors.TextMuted, rgb(255, 255, 255)); r < 5.0 {
		t.Fatalf("WashiLight TextMuted contrast on pure white too low: %.2f", r)
	}
	lightVeiled := blendOver(light.Colors.WindowBg.WithAlpha(light.Colors.VeilHorizontalAlphas[2]), rgb(0, 0, 0))
	lightWorstGlass := blendOver(light.Colors.GlassCardBg, lightVeiled)
	if r := contrastRatio(light.Colors.WallpaperTextMuted, lightWorstGlass); r < 4.5 {
		t.Fatalf("WashiLight WallpaperTextMuted contrast on worst-case dark wallpaper card too low: %.2f", r)
	}

	dark := SumiDark()
	if r := contrastRatio(dark.Colors.TextMuted, dark.Colors.Surface); r < 6.0 {
		t.Fatalf("SumiDark TextMuted contrast on Surface too low: %.2f", r)
	}
	darkVeiled := blendOver(dark.Colors.WindowBg.WithAlpha(dark.Colors.VeilHorizontalAlphas[2]), rgb(255, 255, 255))
	darkWorstGlass := blendOver(dark.Colors.GlassCardBg, darkVeiled)
	if r := contrastRatio(dark.Colors.WallpaperTextMuted, darkWorstGlass); r < 4.5 {
		t.Fatalf("SumiDark WallpaperTextMuted contrast on worst-case white wallpaper card too low: %.2f", r)
	}
}
