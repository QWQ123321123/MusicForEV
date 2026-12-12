package mygocompat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"musicforev/internal/domain"
)

// ManifestResult describes a normalized manifest and any explicit compatibility losses.
type ManifestResult struct {
	Manifest domain.PluginManifest
	Warnings []string
}

type upstreamManifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	MinAppVersion string `json:"minAppVersion"`
	Description   string `json:"description"`
	Author        string `json:"author"`
	Main          string `json:"main"`
	Icon          string `json:"icon"`
	Playback      string `json:"playback"`
	Permissions   struct {
		Network        []string        `json:"network"`
		Process        json.RawMessage `json:"process"`
		RequestHeaders json.RawMessage `json:"requestHeaders"`
	} `json:"permissions"`
	RequestHeaders json.RawMessage `json:"requestHeaders"`
	Settings       []struct {
		Key         string            `json:"key"`
		Label       string            `json:"label"`
		Help        string            `json:"help"`
		Description string            `json:"description"`
		Link        string            `json:"link"`
		Type        string            `json:"type"`
		Default     json.RawMessage   `json:"default"`
		Placeholder string            `json:"placeholder"`
		Required    bool              `json:"required"`
		Options     []json.RawMessage `json:"options"`
	} `json:"settings"`
	Navigation json.RawMessage `json:"navigation"`
}

// IsMyGoManifest reports whether raw looks like an upstream MyGo Music plugin manifest (schemaVersion omitted/0).
func IsMyGoManifest(raw []byte) bool {
	var head struct {
		SchemaVersion int    `json:"schemaVersion"`
		ID            string `json:"id"`
		Name          string `json:"name"`
		Playback      string `json:"playback"`
	}
	if json.Unmarshal(raw, &head) != nil || head.SchemaVersion != 0 {
		return false
	}
	return strings.TrimSpace(head.ID) != "" || strings.TrimSpace(head.Name) != "" || strings.TrimSpace(head.Playback) != ""
}

// ConvertManifest maps the public upstream manifest contract without copying upstream code.
func ConvertManifest(raw []byte, exports []string) (ManifestResult, error) {
	var up upstreamManifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&up); err != nil {
		return ManifestResult{}, fmt.Errorf("解析 MyGo Music plugin.json 失败：%w", err)
	}
	if up.SchemaVersion != 0 {
		return ManifestResult{}, fmt.Errorf("不支持的 MyGo Music schemaVersion=%d", up.SchemaVersion)
	}
	playback := strings.ToLower(strings.TrimSpace(up.Playback))
	if playback == "" {
		playback = "stream"
	}
	if playback != "stream" && playback != "remote" {
		return ManifestResult{}, fmt.Errorf("不支持的 MyGo Music playback 模式 %q", up.Playback)
	}

	mainEntry := strings.TrimSpace(up.Main)
	if mainEntry == "" {
		mainEntry = "index.js"
	}
	version := strings.TrimSpace(up.Version)
	if version == "" {
		version = "0.0.0"
	}
	name := strings.TrimSpace(up.Name)
	if name == "" {
		name = strings.TrimSpace(up.ID)
	}

	m := domain.PluginManifest{
		SchemaVersion: domain.PluginSchemaVersion,
		Runtime:       domain.PluginRuntimeMyGoMusic,
		ID:            strings.TrimSpace(up.ID),
		Name:          name,
		Version:       version,
		MinAppVersion: strings.TrimSpace(up.MinAppVersion),
		Description:   strings.TrimSpace(up.Description),
		Author:        strings.TrimSpace(up.Author),
		Main:          mainEntry,
		Icon:          strings.TrimSpace(up.Icon),
	}
	var warnings []string
	if playback == "remote" {
		warnings = append(warnings, "该插件使用 playback=remote 播放模式；发现、搜索、歌词与认证已接入，远程播放由插件自身进程/外部端协同处理。")
	}
	if rawPresent(up.Permissions.Process) {
		var procs []string
		if err := json.Unmarshal(up.Permissions.Process, &procs); err != nil {
			return ManifestResult{}, fmt.Errorf("解析 MyGo Music permissions.process 失败（需要可执行程序名数组）：%w", err)
		}
		for _, p := range procs {
			t := strings.TrimSpace(p)
			if t == "" {
				continue
			}
			if isBlockedShellName(t) {
				return ManifestResult{}, fmt.Errorf("MyGo Music 插件声明了受禁止的 Shell 进程权限 %q，拒绝导入", t)
			}
			m.Permissions.Process = append(m.Permissions.Process, t)
		}
		if len(m.Permissions.Process) > 0 {
			warnings = append(warnings, "该插件声明了外部程序调用权限（"+strings.Join(m.Permissions.Process, "、")+"）；安装后默认禁止执行，可在预览确认时一键授权或在插件详情中逐项放行。")
		}
	}
	reqHeadersRaw := up.RequestHeaders
	if !rawPresent(reqHeadersRaw) {
		reqHeadersRaw = up.Permissions.RequestHeaders
	}
	if rawPresent(reqHeadersRaw) {
		rules, err := parseUpstreamHeaderRules(reqHeadersRaw, up.Permissions.Network)
		if err != nil {
			return ManifestResult{}, err
		}
		m.Permissions.RequestHeaders = rules
	}
	if rawPresent(up.Navigation) {
		var navItems []domain.PluginNavItem
		if json.Unmarshal(up.Navigation, &navItems) == nil {
			for _, item := range navItems {
				item.Title = strings.TrimSpace(item.Title)
				item.Page = strings.TrimSpace(item.Page)
				item.Builtin = strings.TrimSpace(item.Builtin)
				item.Icon = strings.TrimSpace(item.Icon)
				if item.Page != "" || item.Builtin != "" {
					m.Navigation = append(m.Navigation, item)
				}
			}
		}
	}
	for _, rawHost := range up.Permissions.Network {
		host := strings.TrimSpace(rawHost)
		if host == "" {
			continue
		}
		if host == "*" || host == "*.*" {
			m.Permissions.AllowAllPublic = true
			m.Permissions.LocalNetwork = true
			warnings = append(warnings, "该插件声明访问任意公网域名（network: *）；公网请求将直接放行，本机与局域网仍默认隔离需手动授权。")
			continue
		}
		if strings.Contains(host, "://") {
			if u, err := url.Parse(host); err == nil && u.Hostname() != "" {
				host = u.Hostname()
			}
		} else if idx := strings.IndexByte(host, '/'); idx > 0 {
			host = host[:idx]
		}
		if h, _, hasPort := strings.Cut(host, ":"); hasPort && !strings.Contains(host, "]") {
			host = h
		}
		lower := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
		if lower == "localhost" || lower == "127.0.0.1" || lower == "::1" || strings.HasSuffix(lower, ".local") {
			m.Permissions.LocalNetwork = true
			continue
		}
		m.Permissions.Network = append(m.Permissions.Network, lower)
	}
	caps := map[domain.PluginCapability]bool{}
	for _, name := range exports {
		switch name {
		case "home", "browse", "playlists", "liked", "stations", "recent":
			caps[domain.CapBrowse] = true
		case "search":
			caps[domain.CapSearch] = true
		case "stream", "remotePlay":
			caps[domain.CapStream] = true
		case "lyrics":
			caps[domain.CapLyrics] = true
		case "signIn":
			caps[domain.CapAuth] = true
		}
	}
	for _, c := range []domain.PluginCapability{domain.CapBrowse, domain.CapSearch, domain.CapStream, domain.CapLyrics, domain.CapAuth} {
		if caps[c] {
			m.Capabilities = append(m.Capabilities, c)
		}
	}
	if len(m.Capabilities) == 0 {
		return ManifestResult{}, errors.New("插件未导出任何可识别的 MyGo Music 能力（home/browse/search/stream/lyrics/signIn）")
	}
	for _, field := range up.Settings {
		desc := strings.TrimSpace(field.Help)
		if desc == "" {
			desc = strings.TrimSpace(field.Description)
		}
		label := strings.TrimSpace(field.Label)
		if label == "" {
			label = strings.TrimSpace(field.Key)
		}
		f := domain.PluginSettingField{
			Key:         strings.TrimSpace(field.Key),
			Label:       label,
			Description: desc,
			Placeholder: strings.TrimSpace(field.Placeholder),
			Default:     parseSettingDefault(field.Default),
			Required:    field.Required,
			Options:     parseSettingOptions(field.Options),
		}
		switch strings.ToLower(strings.TrimSpace(field.Type)) {
		case "", "text", "url", "textarea", "string":
			f.Type = domain.SettingText
		case "password", "secret", "cookie":
			f.Type = domain.SettingSecret
			m.Permissions.Secrets = true
		case "boolean", "bool", "checkbox", "toggle":
			f.Type = domain.SettingBool
		case "number", "int", "integer", "float":
			f.Type = domain.SettingNumber
		case "select", "enum":
			if len(f.Options) > 0 {
				f.Type = domain.SettingSelect
			} else {
				f.Type = domain.SettingText
			}
		default:
			f.Type = domain.SettingText
		}
		m.Settings = append(m.Settings, f)
	}
	if len(warnings) == 0 {
		warnings = append(warnings, "该插件以 MyGo Music 兼容模式运行。")
	}
	return ManifestResult{Manifest: m, Warnings: warnings}, nil
}

func parseSettingDefault(raw json.RawMessage) string {
	t := strings.TrimSpace(string(raw))
	if t == "" || t == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		if b {
			return "true"
		}
		return "false"
	}
	var num json.Number
	if json.Unmarshal(raw, &num) == nil {
		return num.String()
	}
	return t
}

func parseSettingOptions(rawOpts []json.RawMessage) []string {
	if len(rawOpts) == 0 {
		return nil
	}
	out := make([]string, 0, len(rawOpts))
	for _, raw := range rawOpts {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
			continue
		}
		var obj struct {
			Value string `json:"value"`
			Label string `json:"label"`
		}
		if json.Unmarshal(raw, &obj) == nil {
			val := strings.TrimSpace(obj.Value)
			if val == "" {
				val = strings.TrimSpace(obj.Label)
			}
			if val != "" {
				out = append(out, val)
			}
		}
	}
	return out
}

func rawPresent(raw json.RawMessage) bool {
	t := strings.TrimSpace(string(raw))
	return t != "" && t != "null" && t != "[]" && t != "{}" && t != "false" && t != `""`
}

func isBlockedShellName(raw string) bool {
	slashed := strings.ReplaceAll(strings.TrimSpace(raw), `\`, `/`)
	idx := strings.LastIndexByte(slashed, '/')
	base := strings.ToLower(slashed[idx+1:])
	base = strings.TrimSuffix(base, ".exe")
	switch base {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "csh", "tcsh",
		"cmd", "powershell", "pwsh", "wsl", "wscript", "cscript", "mshta", "reg", "sudo", "su", "osascript":
		return true
	default:
		return false
	}
}

func parseUpstreamHeaderRules(raw json.RawMessage, networkHosts []string) ([]domain.PluginHeaderRule, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var rules []domain.PluginHeaderRule
		if err := json.Unmarshal(raw, &rules); err != nil {
			return nil, fmt.Errorf("解析 MyGo Music requestHeaders 规则数组失败：%w", err)
		}
		return rules, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var hdrs map[string]string
		if err := json.Unmarshal(raw, &hdrs); err != nil {
			return nil, fmt.Errorf("解析 MyGo Music requestHeaders 映射失败：%w", err)
		}
		if len(hdrs) == 0 {
			return nil, nil
		}
		var hosts []string
		for _, h := range networkHosts {
			h = strings.TrimSpace(h)
			if h != "" && h != "*" {
				hosts = append(hosts, h)
			}
		}
		if len(hosts) == 0 {
			return nil, errors.New("requestHeaders 缺少目标 hosts 声明")
		}
		return []domain.PluginHeaderRule{{Hosts: hosts, Headers: hdrs}}, nil
	}
	return nil, errors.New("不支持的 requestHeaders 格式")
}
