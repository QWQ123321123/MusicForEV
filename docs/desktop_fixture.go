//go:build ignore

// Generate a new, isolated portable profile for Measure-Desktop.ps1.
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"

	"musicforev/internal/domain"
	"musicforev/internal/store"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	tray := flag.Bool("tray", false, "close to tray instead of quitting")
	flag.Parse()
	args := flag.Args()
	mock := len(args) == 3 && (args[1] == "mock" || args[1] == "library10k-mock")
	if !mock && (len(args) != 2 || (args[1] != "empty" && args[1] != "4k" && args[1] != "library10k")) {
		panic("usage: fixture [-tray] NEW_DIRECTORY empty|4k|library10k OR mock|library10k-mock SCRIPT")
	}
	dir, err := filepath.Abs(args[0])
	must(err)
	must(os.Mkdir(dir, 0700)) // Never overwrite an existing profile.
	must(os.WriteFile(filepath.Join(dir, domain.PortableFlagFile), nil, 0600))
	paths, err := store.ResolvePaths(store.PathOptions{ExecutablePath: filepath.Join(dir, "MusicForEV.exe")})
	must(err)
	if !paths.Portable || paths.DataDir != filepath.Join(dir, "data") {
		panic("expected isolated portable profile")
	}
	must(paths.EnsureDirs())
	ctx := context.Background()
	db, err := store.Open(ctx, paths.DBPath)
	must(err)
	defer db.Close()
	cfg := domain.DefaultSettings()
	cfg.DisableAutoUpdateChecks = true
	cfg.CloseAction = domain.CloseActionQuit
	if *tray {
		cfg.CloseAction = domain.CloseActionTray
	}
	if mock {
		// Keep the offline catalog but omit its optional credential and network permissions.
		pluginDir := filepath.Join(paths.PluginsDir, "bench-mock")
		must(os.Mkdir(pluginDir, 0700))
		script, err := os.ReadFile(args[2])
		must(err)
		must(os.WriteFile(filepath.Join(pluginDir, "index.js"), script, 0600))
		const manifest = `{"schemaVersion":1,"id":"bench-mock","name":"Offline benchmark","version":"1.0.0","main":"index.js","capabilities":["browse","search"],"permissions":{"network":[]}}`
		must(os.WriteFile(filepath.Join(pluginDir, "plugin.json"), []byte(manifest), 0600))
		cfg.EnabledPlugins["bench-mock"] = true
	}
	if args[1] == "library10k" || args[1] == "library10k-mock" {
		tracks := make([]domain.Track, 10000)
		for i := range tracks {
			id := fmt.Sprintf("track-%05d", i)
			tracks[i] = domain.Track{
				Key: domain.TrackKey("local:" + id), SourceID: "local", ItemID: id,
				Title: id, Artist: fmt.Sprintf("Artist %03d", i/100), Album: fmt.Sprintf("Album %03d", i/10),
				DurationMS: 180000, Available: true,
			}
		}
		must(db.SyncLocalTracks(ctx, tracks))
	}
	if args[1] == "4k" {
		file := filepath.Join(dir, "sample.jpg")
		for i := 0; i < 12; i++ {
			w, h := 640, 360
			if i == 0 {
				w, h = 3840, 2160
			}
			img := image.NewRGBA(image.Rect(0, 0, w, h))
			for y := range h {
				for x := range w {
					img.SetRGBA(x, y, color.RGBA{uint8(x / 8), uint8(y / 6), uint8((x^y)/16 + i), 255})
				}
			}
			f, err := os.Create(file)
			must(err)
			must(jpeg.Encode(f, img, &jpeg.Options{Quality: 90}))
			must(f.Close())
			item, _, err := db.ImportWallpaper(ctx, paths, file)
			must(err)
			if i == 0 {
				cfg.Wallpaper.LightID, cfg.Wallpaper.DarkID = item.ID, item.ID
			}
		}
	}
	must(db.SaveSettings(ctx, cfg))
}
