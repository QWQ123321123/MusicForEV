package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"musicforev/internal/domain"
	"musicforev/internal/plugin"
)

// bundledPluginIDs is the allowlist of plugin folders that a packaged build may
// ship beside the executable and install on first launch. The plugin code itself
// is never committed to this repository: it is staged locally into
// resources/plugins/ (git-ignored) only while producing a release.
var bundledPluginIDs = []string{"netease", "kugou-lite"}

// examplePluginIDs must never be seeded: they are documentation fixtures from
// plugins-example and the offline demo market, not shipped integrations.
var examplePluginIDs = []string{"mock-catalog", "subsonic", "internet-archive"}

const (
	bundledPluginsStateVersion = 1
	bundledPluginsStateFile    = "bundled-plugins.json"
)

// bundledPluginsState records which bundled IDs were already seeded once. It
// deliberately survives plugin uninstalls so a user who removes a preinstalled
// plugin does not get it back on every launch.
type bundledPluginsState struct {
	SchemaVersion int      `json:"schema_version"`
	Seeded        []string `json:"seeded"`
}

type bundledPluginInstaller func(ctx context.Context, sourcePath string) (domain.PluginManifest, error)

// seedBundledPlugins installs the allowlisted plugin folders shipped next to
// the executable and returns the IDs it actually installed. It is safe to call
// on every startup: existing installs and previously seeded IDs are skipped.
func seedBundledPlugins(ctx context.Context, bundledRoot, pluginsDir, statePath string, install bundledPluginInstaller) ([]string, error) {
	if bundledRoot == "" || pluginsDir == "" || statePath == "" || install == nil {
		return nil, nil
	}
	info, err := os.Stat(bundledRoot)
	if err != nil || !info.IsDir() {
		// Development builds and store copies without bundled plugins have
		// nothing to seed.
		return nil, nil
	}

	state := loadBundledPluginsState(statePath)
	seeded := make(map[string]bool, len(state.Seeded))
	for _, id := range state.Seeded {
		seeded[id] = true
	}

	var installed []string
	var errs []error
	changed := false
	for _, id := range bundledPluginIDs {
		if err := plugin.ValidatePluginID(id); err != nil {
			errs = append(errs, fmt.Errorf("bundled plugin ID %q: %w", id, err))
			continue
		}
		if seeded[id] || slices.Contains(examplePluginIDs, id) {
			continue
		}
		destManifest := filepath.Join(filepath.Clean(pluginsDir), id, "plugin.json")
		if _, err := os.Stat(destManifest); err == nil {
			// The user already has this plugin (possibly from the market).
			// Record it as handled but never overwrite their copy.
			seeded[id] = true
			changed = true
			continue
		}

		sourcePath := filepath.Join(filepath.Clean(bundledRoot), id)
		if srcInfo, err := os.Stat(sourcePath); err != nil || !srcInfo.IsDir() {
			continue
		}
		preview, err := plugin.PreviewImport(sourcePath, pluginsDir)
		if err != nil {
			errs = append(errs, fmt.Errorf("预装插件 %s 检查失败：%w", id, err))
			continue
		}
		if preview.Manifest.ID != id {
			errs = append(errs, fmt.Errorf("预装插件 %s 的标识为 %q", id, preview.Manifest.ID))
			continue
		}
		// Bundled plugins are ordinary public-network sources. Refuse to seed
		// anything that asks for local-network or subprocess access.
		if preview.Manifest.Permissions.LocalNetwork || len(preview.Manifest.Permissions.Process) > 0 {
			errs = append(errs, fmt.Errorf("预装插件 %s 声明了本机网络或外部程序权限，已跳过", id))
			continue
		}
		if _, err := install(ctx, sourcePath); err != nil {
			errs = append(errs, fmt.Errorf("预装插件 %s 失败：%w", id, err))
			continue
		}
		seeded[id] = true
		changed = true
		installed = append(installed, id)
	}

	if changed {
		state.SchemaVersion = bundledPluginsStateVersion
		state.Seeded = make([]string, 0, len(seeded))
		for _, id := range bundledPluginIDs {
			if seeded[id] {
				state.Seeded = append(state.Seeded, id)
			}
		}
		if err := writeBundledPluginsState(statePath, state); err != nil {
			errs = append(errs, err)
		}
	}
	return installed, errors.Join(errs...)
}

func loadBundledPluginsState(path string) bundledPluginsState {
	var state bundledPluginsState
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return state
	}
	if err := json.Unmarshal(raw, &state); err != nil || state.SchemaVersion != bundledPluginsStateVersion {
		// A corrupt or newer marker is treated as absent: seeding remains
		// best-effort and the next successful run rewrites it.
		return bundledPluginsState{}
	}
	return state
}

func writeBundledPluginsState(path string, state bundledPluginsState) error {
	dir := filepath.Dir(filepath.Clean(path))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建预装状态目录失败：%w", err)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("保存预装状态失败：%w", err)
	}
	tmp, err := os.CreateTemp(dir, ".bundled-plugins-*.tmp")
	if err != nil {
		return fmt.Errorf("创建预装状态临时文件失败：%w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入预装状态失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("写入预装状态失败：%w", err)
	}
	if err := os.Rename(tmpPath, filepath.Clean(path)); err != nil {
		return fmt.Errorf("保存预装状态失败：%w", err)
	}
	return nil
}

// bundledPluginsRoot returns the resources directory's plugins folder, which
// MyGo installs next to the executable (or inside the macOS bundle).
func bundledPluginsRoot() string {
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "plugins")
}

// logSeedErr keeps a failed preinstall visible in the log without blocking
// startup; the caller also surfaces a shortened notice.
func logSeedErr(err error) {
	if err != nil {
		log.Printf("seed bundled plugins: %v", err)
	}
}

// truncateNotice keeps a multi-error notice readable in the single-line banner.
func truncateNotice(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}
