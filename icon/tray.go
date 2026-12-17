//go:build ignore

// Generate the embedded tray PNG without shrinking the original app icon.
package main

import (
	"image"
	"image/png"
	"log"
	"os"

	"golang.org/x/image/draw"
)

func main() {
	f, err := os.Open("resources/icon.png")
	if err != nil {
		log.Fatal(err)
	}
	src, err := png.Decode(f)
	f.Close()
	if err != nil {
		log.Fatal(err)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	out, err := os.Create("icon/tray.png")
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(out, dst); err != nil {
		log.Fatal(err)
	}
	if err := out.Close(); err != nil {
		log.Fatal(err)
	}
}
