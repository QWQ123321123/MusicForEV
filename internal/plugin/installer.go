package plugin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"musicforev/internal/domain"
	"musicforev/internal/plugin/mygocompat"
)

const (
	maxPluginFiles      = 2048
	maxPluginFileBytes  = 64 * 1024 * 1024
	maxPluginTotalBytes = 256 * 1024 * 1024
	maxManifestBytes    = 1024 * 1024
)

// ResolveContainedPath cleans root and rel, resolves symlinks, and rejects any path escaping root.
func ResolveContainedPath(root, rel string) (string, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(root))
	if cleanRoot == "" || cleanRoot == "." {
		return "", errors.New("根目录无效")
	}
	normRel, err := normalizeManifestRelPath(rel)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err != nil {
		return "", fmt.Errorf("解析根目录失败：%w", err)
	}
	target := filepath.Join(realRoot, filepath.FromSlash(normRel))
	if !isSubpath(realRoot, target) {
		return "", fmt.Errorf("路径 %q 超出插件根目录", rel)
	}
	if _, statErr := os.Lstat(target); statErr == nil {
		realTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			return "", fmt.Errorf("解析目标路径失败：%w", err)
		}
		if !isSubpath(realRoot, realTarget) {
			return "", fmt.Errorf("符号链接 %q 超出插件根目录", rel)
		}
		return realTarget, nil
	}
	// Verify deepest existing ancestor remains inside realRoot when creating new files.
	probe := filepath.Dir(target)
	for {
		if _, err := os.Lstat(probe); err == nil {
			realProbe, err := filepath.EvalSymlinks(probe)
			if err != nil || (realProbe != realRoot && !isSubpath(realRoot, realProbe)) {
				return "", fmt.Errorf("父目录 %q 超出插件根目录", rel)
			}
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", fmt.Errorf("路径 %q 超出插件根目录", rel)
		}
		probe = parent
	}
	return target, nil
}

func isSubpath(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

type stagedFile struct {
	rel  string
	data []byte
	open func() (io.ReadCloser, error)
}

// PreviewImport inspects and validates a local plugin directory or ZIP archive without mutating pluginsDir.
func PreviewImport(sourcePath, pluginsDir string) (domain.PluginImportPreview, error) {
	preview, _, cleanup, err := inspectImportSource(sourcePath, pluginsDir)
	if cleanup != nil {
		cleanup()
	}
	return preview, err
}

// Install validates and extracts a local plugin directory or ZIP archive into <pluginsDir>/<id>/ atomically.
func Install(sourcePath, pluginsDir string) (domain.PluginManifest, error) {
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return domain.PluginManifest{}, fmt.Errorf("创建插件目录失败：%w", err)
	}
	preview, files, cleanup, err := inspectImportSource(sourcePath, pluginsDir)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return domain.PluginManifest{}, err
	}
	if err := ValidatePluginID(preview.Manifest.ID); err != nil {
		return domain.PluginManifest{}, err
	}

	stageDir, err := os.MkdirTemp(pluginsDir, ".install-"+preview.Manifest.ID+"-*")
	if err != nil {
		return domain.PluginManifest{}, fmt.Errorf("创建临时安装目录失败：%w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(stageDir)
		}
	}()

	var copiedTotal int64
	for _, f := range files {
		destPath, err := ResolveContainedPath(stageDir, f.rel)
		if err != nil {
			return domain.PluginManifest{}, err
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return domain.PluginManifest{}, fmt.Errorf("创建子目录失败：%w", err)
		}
		var n int64
		var copyErr error
		if f.data != nil {
			// A normalized import (for example MyGo Music compatibility) replaces the staged bytes.
			n, copyErr = writeBoundedFile(destPath, bytes.NewReader(f.data), maxPluginFileBytes)
		} else {
			rc, err := f.open()
			if err != nil {
				return domain.PluginManifest{}, fmt.Errorf("读取源文件 %q 失败：%w", f.rel, err)
			}
			n, copyErr = writeBoundedFile(destPath, rc, maxPluginFileBytes)
			_ = rc.Close()
		}
		if copyErr != nil {
			return domain.PluginManifest{}, fmt.Errorf("写入文件 %q 失败：%w", f.rel, copyErr)
		}
		copiedTotal += n
		if copiedTotal > maxPluginTotalBytes {
			return domain.PluginManifest{}, fmt.Errorf("插件解压总大小超过上限（%d MiB）", maxPluginTotalBytes/(1024*1024))
		}
	}

	destRoot := filepath.Join(filepath.Clean(pluginsDir), preview.Manifest.ID)
	var backupDir string
	if _, err := os.Lstat(destRoot); err == nil {
		backupDir = filepath.Join(filepath.Clean(pluginsDir), fmt.Sprintf(".backup-%s-%d", preview.Manifest.ID, os.Getpid()))
		_ = os.RemoveAll(backupDir)
		if err := os.Rename(destRoot, backupDir); err != nil {
			return domain.PluginManifest{}, fmt.Errorf("备份旧版本插件失败：%w", err)
		}
	}
	if err := os.Rename(stageDir, destRoot); err != nil {
		if backupDir != "" {
			_ = os.Rename(backupDir, destRoot)
		}
		return domain.PluginManifest{}, fmt.Errorf("完成插件安装失败：%w", err)
	}
	committed = true
	if backupDir != "" {
		_ = os.RemoveAll(backupDir)
	}
	return preview.Manifest, nil
}

// Uninstall deletes <pluginsDir>/<pluginID>/ after validating containment; caller clears plugin-local DB state separately.
func Uninstall(pluginsDir, pluginID string) error {
	if err := ValidatePluginID(pluginID); err != nil {
		return err
	}
	target, err := ResolveContainedPath(pluginsDir, pluginID)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("移除插件目录失败：%w", err)
	}
	return nil
}

func inspectImportSource(sourcePath, pluginsDir string) (domain.PluginImportPreview, []stagedFile, func(), error) {
	cleaned := filepath.Clean(strings.TrimSpace(sourcePath))
	info, err := os.Stat(cleaned)
	if err != nil {
		return domain.PluginImportPreview{}, nil, nil, fmt.Errorf("无法访问插件来源：%w", err)
	}
	var (
		files      []stagedFile
		isZip      bool
		totalBytes int64
		cleanup    func()
	)
	if info.IsDir() {
		files, totalBytes, err = scanDirSource(cleaned)
	} else if strings.EqualFold(filepath.Ext(cleaned), ".zip") {
		isZip = true
		files, totalBytes, cleanup, err = scanZipSource(cleaned)
	} else {
		return domain.PluginImportPreview{}, nil, nil, errors.New("仅支持导入本地插件文件夹或 .zip 压缩包")
	}
	if err != nil {
		return domain.PluginImportPreview{}, nil, cleanup, err
	}
	if len(files) == 0 {
		return domain.PluginImportPreview{}, nil, cleanup, errors.New("插件包内没有任何文件")
	}

	byRel := make(map[string]stagedFile, len(files))
	for _, f := range files {
		if _, dup := byRel[f.rel]; dup {
			return domain.PluginImportPreview{}, nil, cleanup, fmt.Errorf("插件包存在重复文件条目 %q", f.rel)
		}
		byRel[f.rel] = f
	}
	mfFile, ok := byRel["plugin.json"]
	if !ok {
		return domain.PluginImportPreview{}, nil, cleanup, errors.New("未在插件根目录找到 plugin.json")
	}
	rc, err := mfFile.open()
	if err != nil {
		return domain.PluginImportPreview{}, nil, cleanup, fmt.Errorf("读取 plugin.json 失败：%w", err)
	}
	rawMF, readErr := readBoundedAll(rc, maxManifestBytes)
	_ = rc.Close()
	if readErr != nil {
		return domain.PluginImportPreview{}, nil, cleanup, fmt.Errorf("读取 plugin.json 失败：%w", readErr)
	}
	manifest, normalizedMF, compatWarnings, err := parseImportManifest(rawMF, byRel)
	if err != nil {
		return domain.PluginImportPreview{}, nil, cleanup, err
	}
	if normalizedMF != nil {
		// Persist the normalized v1 manifest so subsequent loads never need to reinterpret upstream fields.
		for idx := range files {
			if files[idx].rel == "plugin.json" {
				files[idx].data = normalizedMF
				break
			}
		}
	}
	if _, ok := byRel[manifest.Main]; !ok {
		return domain.PluginImportPreview{}, nil, cleanup, fmt.Errorf("未找到 manifest 指定的入口脚本 %q", manifest.Main)
	}
	if manifest.Icon != "" {
		if _, ok := byRel[manifest.Icon]; !ok {
			return domain.PluginImportPreview{}, nil, cleanup, fmt.Errorf("未找到 manifest 指定的图标文件 %q", manifest.Icon)
		}
	}

	preview := domain.PluginImportPreview{
		SourcePath: cleaned,
		IsZip:      isZip,
		FileCount:  len(files),
		TotalBytes: totalBytes,
		Manifest:   manifest,
		Warnings:   append([]string(nil), compatWarnings...),
	}
	if pluginsDir != "" {
		if existingPath, err := ResolveContainedPath(pluginsDir, manifest.ID+"/plugin.json"); err == nil {
			if existingRaw, err := os.ReadFile(existingPath); err == nil {
				if existingMF, err := ParseAndValidateManifest(existingRaw); err == nil {
					preview.Replacing = true
					preview.ExistingVersion = existingMF.Version
					preview.PermissionEscalations = ComparePermissionEscalations(existingMF.Permissions, manifest.Permissions)
					preview.Warnings = append(preview.Warnings, fmt.Sprintf("将覆盖已安装版本 v%s（个人曲库元数据与凭据不会被删除）", existingMF.Version))
				}
			}
		}
	}
	if manifest.Permissions.AllowAllPublic {
		preview.Warnings = append(preview.Warnings, "该插件声明可访问任意公网域名（network: *）；本机回环与局域网仍默认隔离，需单独授权。")
	}
	if manifest.Permissions.LocalNetwork {
		defaultHosts := domain.SuggestPluginHosts(manifest, nil, nil)
		if len(manifest.Permissions.Network) == 0 && !manifest.Permissions.AllowAllPublic {
			preview.PendingHostAuth = true
			if len(defaultHosts) > 0 {
				preview.HostAuthHints = append(preview.HostAuthHints,
					fmt.Sprintf("默认配置涉及未授权主机：%s；安装后可在插件详情页点击「一键授权」放行。", strings.Join(defaultHosts, "、")))
			}
			preview.HostAuthHints = append(preview.HostAuthHints,
				"该插件未预设固定公网白名单；安装后需在插件配置中填写服务器地址，并一键授权对应主机后才可联网。")
		} else if len(defaultHosts) > 0 {
			preview.PendingHostAuth = true
			preview.HostAuthHints = append(preview.HostAuthHints,
				fmt.Sprintf("默认配置中的主机 %s 不在固定域名白名单内；安装后可在插件详情页一键授权。", strings.Join(defaultHosts, "、")))
		}
		preview.Warnings = append(preview.Warnings, "该插件声明了本机/局域网或自定义主机访问能力；安装后如需访问本机/局域网地址，请在插件详情中显式授权。")
	}
	if manifest.Permissions.Secrets {
		preview.Warnings = append(preview.Warnings, "该插件可读写归属其独立命名空间的系统密钥环凭据。")
	}
	if len(manifest.Permissions.Process) > 0 {
		preview.Warnings = append(preview.Warnings,
			fmt.Sprintf("该插件声明可调用外部程序（%s）；安装后默认禁止执行，需你在插件详情中逐项显式授权，且仅允许白名单参数数组调用。", strings.Join(manifest.Permissions.Process, "、")))
	}
	for _, pat := range manifest.Permissions.Network {
		if strings.HasPrefix(pat, "*.") {
			preview.Warnings = append(preview.Warnings, fmt.Sprintf("该插件请求访问通配符域名 %s。", pat))
		}
	}
	return preview, files, cleanup, nil
}

// parseImportManifest accepts both native v1 manifests and MyGo Music stream-plugin
// manifests. The latter are converted, validated against the compatibility subset,
// and returned with warnings plus normalized plugin.json bytes to persist.
func parseImportManifest(rawMF []byte, byRel map[string]stagedFile) (domain.PluginManifest, []byte, []string, error) {
	if !mygocompat.IsMyGoManifest(rawMF) {
		m, err := ParseAndValidateManifest(rawMF)
		return m, nil, nil, err
	}
	var upstream struct {
		Main string `json:"main"`
	}
	if err := json.Unmarshal(rawMF, &upstream); err != nil {
		return domain.PluginManifest{}, nil, nil, fmt.Errorf("解析 MyGo Music plugin.json 失败：%w", err)
	}
	if strings.TrimSpace(upstream.Main) == "" {
		upstream.Main = "index.js"
	}
	mainRel, err := normalizeManifestRelPath(upstream.Main)
	if err != nil {
		return domain.PluginManifest{}, nil, nil, fmt.Errorf("MyGo Music 插件入口路径非法：%w", err)
	}
	file, ok := byRel[mainRel]
	if !ok {
		return domain.PluginManifest{}, nil, nil, fmt.Errorf("未找到 MyGo Music 插件入口脚本 %q", mainRel)
	}
	rc, err := file.open()
	if err != nil {
		return domain.PluginManifest{}, nil, nil, fmt.Errorf("读取插件入口脚本失败：%w", err)
	}
	source, readErr := readBoundedAll(rc, maxPluginFileBytes)
	_ = rc.Close()
	if readErr != nil {
		return domain.PluginManifest{}, nil, nil, fmt.Errorf("读取插件入口脚本失败：%w", readErr)
	}
	transformed, err := mygocompat.Transform(mainRel, string(source))
	if err != nil {
		return domain.PluginManifest{}, nil, nil, fmt.Errorf("该 MyGo Music 插件超出有限兼容层支持范围：%w", err)
	}
	conv, err := mygocompat.ConvertManifest(rawMF, transformed.Exports)
	if err != nil {
		return domain.PluginManifest{}, nil, nil, err
	}
	if err := ValidateManifest(&conv.Manifest); err != nil {
		return domain.PluginManifest{}, nil, nil, fmt.Errorf("MyGo Music 插件转换后的清单不合法：%w", err)
	}
	normalized, err := json.MarshalIndent(conv.Manifest, "", "  ")
	if err != nil {
		return domain.PluginManifest{}, nil, nil, fmt.Errorf("序列化兼容清单失败：%w", err)
	}
	return conv.Manifest, normalized, conv.Warnings, nil
}

func scanDirSource(root string) ([]stagedFile, int64, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, 0, fmt.Errorf("解析源目录失败：%w", err)
	}
	var files []stagedFile
	var total int64
	err = filepath.WalkDir(realRoot, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if full == realRoot {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("为防止路径逃逸，禁止导入包含符号链接的插件目录（%s）", d.Name())
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("插件目录包含不支持的非常规文件 %s", d.Name())
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxPluginFileBytes {
			return fmt.Errorf("文件 %s 超过单文件大小上限（%d MiB）", d.Name(), maxPluginFileBytes/(1024*1024))
		}
		total += info.Size()
		if total > maxPluginTotalBytes {
			return fmt.Errorf("插件总大小超过上限（%d MiB）", maxPluginTotalBytes/(1024*1024))
		}
		if len(files)+1 > maxPluginFiles {
			return fmt.Errorf("插件文件数量超过上限（%d 个）", maxPluginFiles)
		}
		relOS, err := filepath.Rel(realRoot, full)
		if err != nil {
			return err
		}
		rel, err := normalizeManifestRelPath(filepath.ToSlash(relOS))
		if err != nil {
			return err
		}
		filePath := full
		files = append(files, stagedFile{
			rel:  rel,
			open: func() (io.ReadCloser, error) { return os.Open(filePath) },
		})
		return nil
	})
	return files, total, err
}

func scanZipSource(zipPath string) ([]stagedFile, int64, func(), error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("无法打开 ZIP 插件包：%w", err)
	}
	cleanup := func() { _ = zr.Close() }

	type rawZipEntry struct {
		rel  string
		file *zip.File
	}
	entries := make([]rawZipEntry, 0, len(zr.File))
	var total int64
	hasRootManifest := false
	topDirs := map[string]bool{}

	for _, f := range zr.File {
		slashed := strings.ReplaceAll(f.Name, `\`, `/`)
		if strings.HasPrefix(slashed, "/") || strings.ContainsRune(slashed, ':') || strings.ContainsRune(slashed, 0) {
			return nil, 0, cleanup, fmt.Errorf("ZIP 包含非法路径条目 %q（已拦截 ZipSlip）", f.Name)
		}
		for _, seg := range strings.Split(slashed, "/") {
			if seg == ".." {
				return nil, 0, cleanup, fmt.Errorf("ZIP 包含路径穿越条目 %q（已拦截 ZipSlip）", f.Name)
			}
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(slashed, "/") {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, 0, cleanup, fmt.Errorf("ZIP 包含符号链接条目 %q（已禁止）", f.Name)
		}
		if !f.Mode().IsRegular() && f.Mode() != 0 {
			return nil, 0, cleanup, fmt.Errorf("ZIP 包含不支持的非常规条目 %q", f.Name)
		}
		norm := path.Clean(slashed)
		if norm == "." || norm == ".." || strings.HasPrefix(norm, "../") {
			return nil, 0, cleanup, fmt.Errorf("ZIP 包含非法条目 %q", f.Name)
		}
		if f.UncompressedSize64 > maxPluginFileBytes {
			ext := strings.ToLower(path.Ext(norm))
			if ext == ".dylib" || ext == ".so" || ext == ".dll" || ext == ".exe" || ext == ".node" {
				return nil, 0, cleanup, fmt.Errorf("ZIP 内原生二进制文件 %q（%.1f MiB）超过单文件上限（%d MiB）；当前跨平台纯 Go/JS 宿主不支持加载第三方原生动态库", norm, float64(f.UncompressedSize64)/(1024*1024), maxPluginFileBytes/(1024*1024))
			}
			return nil, 0, cleanup, fmt.Errorf("ZIP 内文件 %q 超过单文件上限（%d MiB）", norm, maxPluginFileBytes/(1024*1024))
		}
		if len(entries)+1 > maxPluginFiles {
			return nil, 0, cleanup, fmt.Errorf("ZIP 内文件数量超过上限（%d 个）", maxPluginFiles)
		}
		total += int64(f.UncompressedSize64)
		if total > maxPluginTotalBytes {
			return nil, 0, cleanup, fmt.Errorf("ZIP 解压总大小超过上限（%d MiB）", maxPluginTotalBytes/(1024*1024))
		}
		if norm == "plugin.json" {
			hasRootManifest = true
		}
		if idx := strings.IndexByte(norm, '/'); idx > 0 {
			topDirs[norm[:idx]] = true
		} else {
			topDirs[""] = true
		}
		entries = append(entries, rawZipEntry{rel: norm, file: f})
	}

	stripPrefix := ""
	if !hasRootManifest && len(topDirs) == 1 {
		for dir := range topDirs {
			if dir != "" {
				stripPrefix = dir + "/"
			}
		}
	}

	files := make([]stagedFile, 0, len(entries))
	for _, e := range entries {
		rel := strings.TrimPrefix(e.rel, stripPrefix)
		normRel, err := normalizeManifestRelPath(rel)
		if err != nil {
			return nil, 0, cleanup, fmt.Errorf("ZIP 条目 %q 非法：%w", e.rel, err)
		}
		zf := e.file
		files = append(files, stagedFile{
			rel:  normRel,
			open: func() (io.ReadCloser, error) { return zf.Open() },
		})
	}
	return files, total, cleanup, nil
}

func readBoundedAll(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("内容超过上限（%d bytes）", limit)
	}
	return data, nil
}

func writeBoundedFile(dest string, r io.Reader, limit int64) (int64, error) {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(r, limit+1))
	closeErr := out.Close()
	if err != nil {
		_ = os.Remove(dest)
		return 0, err
	}
	if n > limit {
		_ = os.Remove(dest)
		return 0, fmt.Errorf("文件解压大小超过上限（%d MiB）", limit/(1024*1024))
	}
	if closeErr != nil {
		_ = os.Remove(dest)
		return 0, closeErr
	}
	return n, nil
}
