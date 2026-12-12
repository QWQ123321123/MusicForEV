package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

var (
	pluginIDRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-_]{0,63}$`)
	settingKeyRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	hostLabelRe  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

// ValidatePluginID ensures id uses safe slug characters and avoids reserved built-in source IDs.
func ValidatePluginID(id string) error {
	if !pluginIDRe.MatchString(id) {
		return fmt.Errorf("插件标识 %q 无效，仅允许小写字母、数字、- 和 _（1–64 字符且以字母或数字开头）", id)
	}
	if id == source.LocalSourceID || id == "all" {
		return fmt.Errorf("插件标识 %q 为系统保留名称", id)
	}
	return nil
}

// ParseAndValidateManifest decodes raw plugin.json bytes and strictly enforces the MusicForEV v1 contract.
func ParseAndValidateManifest(raw []byte) (domain.PluginManifest, error) {
	if len(raw) == 0 {
		return domain.PluginManifest{}, errors.New("插件清单为空")
	}
	var m domain.PluginManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return domain.PluginManifest{}, fmt.Errorf("插件清单无法解析：%w", err)
	}
	if err := ValidateManifest(&m); err != nil {
		return domain.PluginManifest{}, err
	}
	return m, nil
}

// ValidateManifest normalizes and checks all required fields, relative entry paths, permissions, and settings schemas.
func ValidateManifest(m *domain.PluginManifest) error {
	if m == nil {
		return errors.New("插件清单不能为空")
	}
	if m.SchemaVersion != domain.PluginSchemaVersion {
		return errors.New("插件清单版本不受支持")
	}
	m.ID = strings.TrimSpace(m.ID)
	if err := ValidatePluginID(m.ID); err != nil {
		return err
	}
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" || utf8.RuneCountInString(m.Name) > 80 {
		return errors.New("插件名称不能为空且不能超过 80 个字符")
	}
	m.Version = strings.TrimSpace(m.Version)
	if m.Version == "" || len(m.Version) > 32 || strings.ContainsAny(m.Version, "/\\\r\n\t") {
		return fmt.Errorf("插件版本号 %q 无效", m.Version)
	}
	m.MinAppVersion = strings.TrimSpace(m.MinAppVersion)
	m.Description = strings.TrimSpace(m.Description)
	m.Author = strings.TrimSpace(m.Author)
	switch m.Runtime {
	case "", domain.PluginRuntimeMyGoMusic:
	default:
		return errors.New("插件运行方式不受支持")
	}
	if m.Runtime == domain.PluginRuntimeMyGoMusic && !m.Permissions.Secrets {
		// The compatibility layer exposes host.setting() to read secrets; keep the manifest honest.
		for _, field := range m.Settings {
			if field.Type == domain.SettingSecret {
				return errors.New("插件包含需要保存登录信息的设置时，必须声明相应权限")
			}
		}
	}

	mainRel, err := normalizeManifestRelPath(m.Main)
	if err != nil {
		return fmt.Errorf("插件入口文件路径无效：%w", err)
	}
	lowerMain := strings.ToLower(mainRel)
	if !strings.HasSuffix(lowerMain, ".js") && !strings.HasSuffix(lowerMain, ".cjs") && !strings.HasSuffix(lowerMain, ".mjs") {
		return fmt.Errorf("插件入口文件 %q 必须是 .js 文件", m.Main)
	}
	m.Main = mainRel

	if strings.TrimSpace(m.Icon) != "" {
		iconRel, err := normalizeManifestRelPath(m.Icon)
		if err != nil {
			return fmt.Errorf("插件图标路径无效：%w", err)
		}
		m.Icon = iconRel
	} else {
		m.Icon = ""
	}

	if len(m.Capabilities) == 0 {
		return errors.New("插件没有声明任何功能")
	}
	seenCaps := make(map[domain.PluginCapability]bool, len(m.Capabilities))
	cleanCaps := make([]domain.PluginCapability, 0, len(m.Capabilities))
	for _, cap := range m.Capabilities {
		if !cap.Valid() {
			return fmt.Errorf("插件包含无法识别的功能 %q", cap)
		}
		if seenCaps[cap] {
			continue
		}
		seenCaps[cap] = true
		cleanCaps = append(cleanCaps, cap)
	}
	m.Capabilities = cleanCaps

	if len(m.Permissions.Network) > 0 {
		seenNet := make(map[string]bool, len(m.Permissions.Network))
		cleanNet := make([]string, 0, len(m.Permissions.Network))
		for _, pat := range m.Permissions.Network {
			norm, err := normalizeNetworkPattern(pat)
			if err != nil {
				return err
			}
			if seenNet[norm] {
				continue
			}
			seenNet[norm] = true
			cleanNet = append(cleanNet, norm)
		}
		m.Permissions.Network = cleanNet
	}
	if len(m.Permissions.Process) > 0 {
		seenProc := make(map[string]bool, len(m.Permissions.Process))
		cleanProc := make([]string, 0, len(m.Permissions.Process))
		for _, pat := range m.Permissions.Process {
			norm, err := normalizeProcessPattern(pat)
			if err != nil {
				return err
			}
			if seenProc[norm] {
				continue
			}
			seenProc[norm] = true
			cleanProc = append(cleanProc, norm)
		}
		m.Permissions.Process = cleanProc
	}
	if len(m.Permissions.RequestHeaders) > 0 {
		cleanRules := make([]domain.PluginHeaderRule, 0, len(m.Permissions.RequestHeaders))
		for _, rule := range m.Permissions.RequestHeaders {
			normRule, err := normalizeHeaderRule(rule)
			if err != nil {
				return err
			}
			cleanRules = append(cleanRules, normRule)
		}
		m.Permissions.RequestHeaders = cleanRules
	}

	if len(m.Settings) > 0 {
		seenKeys := make(map[string]bool, len(m.Settings))
		for i := range m.Settings {
			f := &m.Settings[i]
			f.Key = strings.TrimSpace(f.Key)
			if !settingKeyRe.MatchString(f.Key) {
				return fmt.Errorf("设置项标识 %q 无效", f.Key)
			}
			if seenKeys[f.Key] {
				return fmt.Errorf("设置项标识 %q 重复", f.Key)
			}
			seenKeys[f.Key] = true
			f.Label = strings.TrimSpace(f.Label)
			if f.Label == "" {
				return fmt.Errorf("设置项 %q 缺少名称", f.Key)
			}
			if !f.Type.Valid() {
				return fmt.Errorf("设置项 %q 的类型不受支持", f.Key)
			}
			if f.Type == domain.SettingSelect {
				cleanOpts := make([]string, 0, len(f.Options))
				for _, opt := range f.Options {
					if t := strings.TrimSpace(opt); t != "" {
						cleanOpts = append(cleanOpts, t)
					}
				}
				if len(cleanOpts) == 0 {
					return fmt.Errorf("下拉设置项 %q 至少需要一个选项", f.Key)
				}
				f.Options = cleanOpts
			}
		}
	}
	return nil
}

func normalizeManifestRelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("路径不能为空")
	}
	if strings.ContainsRune(trimmed, 0) || strings.ContainsRune(trimmed, ':') {
		return "", errors.New("包含非法字符")
	}
	slashed := strings.ReplaceAll(trimmed, `\`, `/`)
	if strings.HasPrefix(slashed, "/") {
		return "", errors.New("禁止使用绝对路径")
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", errors.New("禁止路径穿越")
	}
	return cleaned, nil
}

func normalizeNetworkPattern(raw string) (string, error) {
	pat := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if pat == "" {
		return "", errors.New("网络权限不能包含空域名")
	}
	if strings.ContainsAny(pat, " \t\r\n/@:?#\\") {
		return "", fmt.Errorf("网络权限 %q 只能填写主机名或 *.域名", raw)
	}
	wildcard := false
	check := pat
	if strings.HasPrefix(pat, "*.") {
		wildcard = true
		check = strings.TrimPrefix(pat, "*.")
	}
	if strings.ContainsRune(check, '*') {
		return "", fmt.Errorf("网络权限 %q 仅支持前缀 *. 通配符", raw)
	}
	labels := strings.Split(check, ".")
	if wildcard && len(labels) < 2 {
		return "", fmt.Errorf("网络权限通配符 %q 范围过宽", raw)
	}
	for _, lbl := range labels {
		if !hostLabelRe.MatchString(lbl) {
			return "", fmt.Errorf("网络权限主机名 %q 格式无效", raw)
		}
	}
	return pat, nil
}

var blockedShellCommands = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true, "csh": true, "tcsh": true,
	"cmd": true, "cmd.exe": true, "powershell": true, "powershell.exe": true, "pwsh": true, "pwsh.exe": true,
	"wsl": true, "wsl.exe": true, "wscript": true, "wscript.exe": true, "cscript": true, "cscript.exe": true,
	"mshta": true, "mshta.exe": true, "reg": true, "reg.exe": true, "sudo": true, "su": true, "osascript": true,
}

// isBlockedShellCommand reports whether cmd resolves to a shell or script-host interpreter that plugins may never invoke.
func isBlockedShellCommand(cmd string) bool {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return true
	}
	slashed := strings.ReplaceAll(s, `\`, `/`)
	base := strings.ToLower(path.Base(slashed))
	if blockedShellCommands[base] {
		return true
	}
	baseNoExt := strings.TrimSuffix(base, ".exe")
	return blockedShellCommands[baseNoExt]
}

func normalizeProcessPattern(raw string) (string, error) {
	pat := strings.TrimSpace(raw)
	if pat == "" {
		return "", errors.New("程序权限不能包含空程序名")
	}
	if len(pat) > 256 || strings.ContainsAny(pat, "\x00\r\n\t;|&><`$") {
		return "", fmt.Errorf("程序权限 %q 包含无效字符", raw)
	}
	if strings.Contains(pat, " ") {
		return "", fmt.Errorf("程序权限 %q 不能包含空格或拼接参数", raw)
	}
	slashed := strings.ReplaceAll(pat, `\`, `/`)
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("程序权限 %q 包含不安全的路径", raw)
		}
	}
	if isBlockedShellCommand(slashed) {
		return "", fmt.Errorf("不允许在插件清单中声明系统命令行或脚本宿主 %q", raw)
	}
	if strings.HasPrefix(slashed, "/") {
		cleaned := path.Clean(slashed)
		if cleaned == "/" || isBlockedShellCommand(cleaned) {
			return "", fmt.Errorf("程序权限 %q 无效", raw)
		}
		return cleaned, nil
	}
	if strings.ContainsRune(slashed, ':') {
		return "", fmt.Errorf("程序权限 %q 不支持盘符绝对路径，请填写程序名（如 ffmpeg）或插件内的相对路径", raw)
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || isBlockedShellCommand(cleaned) {
		return "", fmt.Errorf("程序权限 %q 无效", raw)
	}
	return cleaned, nil
}

func normalizeHeaderRule(rule domain.PluginHeaderRule) (domain.PluginHeaderRule, error) {
	if len(rule.Headers) == 0 {
		return domain.PluginHeaderRule{}, errors.New("网络请求规则缺少请求头")
	}
	out := domain.PluginHeaderRule{
		Headers: make(map[string]string, len(rule.Headers)),
	}
	for _, h := range rule.Hosts {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if strings.ContainsAny(h, "\r\n\x00") {
			return domain.PluginHeaderRule{}, fmt.Errorf("网络请求规则的主机 %q 无效", h)
		}
		out.Hosts = append(out.Hosts, h)
	}
	if len(out.Hosts) == 0 {
		return domain.PluginHeaderRule{}, errors.New("网络请求规则至少要指定一个目标主机")
	}
	for _, k := range rule.Kinds {
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" {
			continue
		}
		if k != "audio" && k != "image" {
			return domain.PluginHeaderRule{}, fmt.Errorf("网络请求规则不支持资源类型 %q", k)
		}
		out.Kinds = append(out.Kinds, k)
	}
	for k, v := range rule.Headers {
		key := strings.TrimSpace(k)
		if key == "" || strings.ContainsAny(key, "\r\n\x00:") || strings.ContainsAny(v, "\r\n\x00") {
			return domain.PluginHeaderRule{}, fmt.Errorf("网络请求头 %q 无效", k)
		}
		if blockedReqHdrs[strings.ToLower(key)] {
			return domain.PluginHeaderRule{}, fmt.Errorf("不允许设置受保护的请求头 %q", key)
		}
		out.Headers[key] = v
	}
	return out, nil
}
