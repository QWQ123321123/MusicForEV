package theme

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"musicforev/internal/domain"
)

func TestBuiltinPresetsAndResolve(t *testing.T) {
	if got := Resolve(domain.DefaultThemeID, domain.ThemeModeLight, true); got.ID != domain.DefaultThemeID || got.IsDark() {
		t.Fatalf("expected WashiLight, got id=%q dark=%v", got.ID, got.IsDark())
	}
	if got := Resolve(domain.DefaultThemeID, domain.ThemeModeSystem, true); got.ID != domain.DefaultDarkThemeID || !got.IsDark() {
		t.Fatalf("expected SumiDark in system dark mode, got id=%q dark=%v", got.ID, got.IsDark())
	}
	if got := Resolve(domain.WarmVinylThemeID, domain.ThemeModeLight, false); got.ID != domain.WarmVinylThemeID || !got.IsDark() {
		t.Fatalf("expected WarmVinyl preset, got id=%q dark=%v", got.ID, got.IsDark())
	}
}

func TestRegistryHotReloadPartialInheritanceAndFallbacks(t *testing.T) {
	dir := t.TempDir()

	// Valid partial user theme using hex strings and inheriting from warm-vinyl.
	validJSON := `{
  "schema_version": 1,
  "id": "kyoto-dusk",
  "name": "京都暮色",
  "variant": "dark",
  "extends": "warm-vinyl",
  "colors": {
    "accent": "#D98A6C",
    "window_bg": "#1B1821"
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "kyoto-dusk.json"), []byte(validJSON), 0o644); err != nil {
		t.Fatalf("write valid theme: %v", err)
	}
	// Invalid schema_version theme should produce a warning and be skipped without crashing.
	badSchema := `{"schema_version": 99, "id": "future", "name": "Future"}`
	if err := os.WriteFile(filepath.Join(dir, "future.json"), []byte(badSchema), 0o644); err != nil {
		t.Fatalf("write bad schema theme: %v", err)
	}
	// Broken JSON syntax should also produce a warning cleanly.
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not-json"), 0o644); err != nil {
		t.Fatalf("write broken theme: %v", err)
	}

	reg := NewRegistry()
	warnings := reg.LoadDir(dir)
	if len(warnings) != 2 {
		t.Fatalf("expected 2 non-fatal warnings, got %d: %v", len(warnings), warnings)
	}

	opts := reg.Options()
	foundCustom := false
	for _, opt := range opts {
		if opt.ID == "kyoto-dusk" && opt.Custom && opt.Name == "京都暮色" {
			foundCustom = true
		}
	}
	if !foundCustom {
		t.Fatalf("expected kyoto-dusk custom theme in options, got %+v", opts)
	}

	tok := reg.Resolve("kyoto-dusk", domain.ThemeModeDark, false)
	if tok.ID != "kyoto-dusk" || !tok.IsDark() {
		t.Fatalf("expected resolved kyoto-dusk dark tokens, got %+v", tok)
	}
	if tok.Colors.Accent.R != 0xD9 || tok.Colors.Accent.G != 0x8A || tok.Colors.Accent.B != 0x6C {
		t.Fatalf("expected hex accent #D98A6C, got %+v", tok.Colors.Accent)
	}
	// Omitted fields must inherit from warm-vinyl base preset.
	if tok.Colors.TextPrimary != WarmVinyl().Colors.TextPrimary {
		t.Fatalf("expected inherited TextPrimary from warm-vinyl, got %+v", tok.Colors.TextPrimary)
	}

	// Simulate hot-reload edit changing the accent color.
	updatedJSON := strings.ReplaceAll(validJSON, "#D98A6C", "#7FB7BE")
	if err := os.WriteFile(filepath.Join(dir, "kyoto-dusk.json"), []byte(updatedJSON), 0o644); err != nil {
		t.Fatalf("update theme file: %v", err)
	}
	_ = reg.LoadDir(dir)
	tok2 := reg.Resolve("kyoto-dusk", domain.ThemeModeDark, false)
	if tok2.Colors.Accent.R != 0x7F || tok2.Colors.Accent.G != 0xB7 || tok2.Colors.Accent.B != 0xBE {
		t.Fatalf("expected hot-reloaded accent #7FB7BE, got %+v", tok2.Colors.Accent)
	}
}

func TestExtractAmbientPaletteContrastSafeBounds(t *testing.T) {
	// Four vivid quadrant colors (red, green, blue, yellow) to verify desaturation & lightness safety.
	img := image.NewRGBA(image.Rect(0, 0, 48, 48))
	for y := range 48 {
		for x := range 48 {
			var c color.RGBA
			switch {
			case x < 24 && y < 24:
				c = color.RGBA{R: 230, G: 30, B: 40, A: 255}
			case x >= 24 && y < 24:
				c = color.RGBA{R: 25, G: 185, B: 80, A: 255}
			case x < 24 && y >= 24:
				c = color.RGBA{R: 35, G: 90, B: 235, A: 255}
			default:
				c = color.RGBA{R: 245, G: 205, B: 25, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	pal, err := ExtractAmbientPaletteFromBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("ExtractAmbientPaletteFromBytes failed: %v", err)
	}
	if !pal.Valid {
		t.Fatal("expected valid ambient palette")
	}

	for i, c := range pal.Light {
		avg := (int(c.R) + int(c.G) + int(c.B)) / 3
		if avg < 185 {
			t.Fatalf("light ambient stop %d too dark for washi ink text: %+v (avg=%d)", i, c, avg)
		}
	}
	for i, c := range pal.Dark {
		avg := (int(c.R) + int(c.G) + int(c.B)) / 3
		if avg > 92 {
			t.Fatalf("dark ambient stop %d too bright for ivory text: %+v (avg=%d)", i, c, avg)
		}
	}

	// Deterministic extraction check.
	pal2 := ExtractAmbientPalette(img)
	if pal != pal2 {
		t.Fatalf("expected deterministic palette extraction, got %+v != %+v", pal, pal2)
	}
}
