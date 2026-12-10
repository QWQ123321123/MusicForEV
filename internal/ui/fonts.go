package ui

import (
	_ "embed"
	"log"
	"sync"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/theme"
)

//go:embed assets/UnifrakturMaguntia-Book.ttf
var unifrakturMaguntiaTTF []byte

var (
	displayFontsOnce sync.Once
	displayFontsErr  error
)

func ensureDisplayFonts() error {
	displayFontsOnce.Do(func() {
		displayFontsErr = mygoui.RegisterFont(unifrakturMaguntiaTTF, theme.DisplayFontName)
		if displayFontsErr != nil {
			log.Printf("register display font %q: %v", theme.DisplayFontName, displayFontsErr)
		}
	})
	return displayFontsErr
}
