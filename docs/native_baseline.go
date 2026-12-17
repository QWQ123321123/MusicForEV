//go:build ignore

// Minimal native rendering control for Measure-Desktop.ps1. Do not start any
// player services or read user settings. Match the main window's default size.
package main

import (
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The shell probe supplies a view factory without linking the app UI into the blank control.
var makeView = func() func() { return func() {} }

func main() {
	mygo.App.WhenReady(func() {
		material := mygo.VibrancyMica
		if len(os.Args) == 2 && os.Args[1] == "native-opaque" {
			material = mygo.VibrancyNone
		}
		mygo.NewWindow(mygo.WindowOptions{
			Title: "MusicForEV", Width: 1160, Height: 760,
			MinWidth: 860, MinHeight: 560,
			TitleBarStyle: mygo.TitleBarHidden,
			Vibrancy:      material,
			Content:       ui.View(makeView()),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
