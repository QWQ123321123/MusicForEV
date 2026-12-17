//go:build ignore

// Build alongside native_baseline.go to mount the real empty home page
// without SQLite, audio, network, tray or any other host services.
package main

import (
	"musicforev/internal/domain"
	"musicforev/internal/ui"
)

func init() {
	makeView = func() func() {
		snap := domain.Snapshot{Section: domain.NavHome, Settings: domain.DefaultSettings()}
		return ui.NewShell(func() domain.Snapshot { return snap }, func(domain.Action) {}, nil).View
	}
}
