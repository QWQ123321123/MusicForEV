package theme

import (
	"testing"

	"musicforev/internal/domain"
)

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
