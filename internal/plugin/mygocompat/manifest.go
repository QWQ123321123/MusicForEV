package mygocompat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
		Network        []string          `json:"network"`
		Process        json.RawMessage   `json:"process"`
		RequestHeaders map[string]string `json:"requestHeaders"`
	} `json:"permissions"`
	Settings []struct {
		Key         string   `json:"key"`
		Label       string   `json:"label"`
		Help        string   `json:"help"`
		Link        string   `json:"link"`
		Type        string   `json:"type"`
		Default     string   `json:"default"`
		Placeholder string   `json:"placeholder"`
		Required    bool     `json:"required"`
		Options     []string `json:"options"`
	} `json:"settings"`
	Navigation json.RawMessage `json:"navigation"`
}

// IsMyGoManifest reports whether raw looks like an upstream stream-plugin manifest.
func IsMyGoManifest(raw []byte) bool {
	var head struct {
		SchemaVersion int    `json:"schemaVersion"`
		Playback      string `json:"playback"`
	}
	return json.Unmarshal(raw, &head) == nil && head.SchemaVersion == 0 && head.Playback == "stream"
}

// ConvertManifest maps the public upstream manifest contract without copying upstream code.
func ConvertManifest(raw []byte, exports []string) (ManifestResult, error) {
	var up upstreamManifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&up); err != nil {
		return ManifestResult{}, fmt.Errorf("解析 MyGo Music plugin.json 失败：%w", err)
	}
	if up.SchemaVersion != 0 || up.Playback != "stream" {
		return ManifestResult{}, errors.New("仅支持 playback=stream 的 MyGo Music 插件")
	}
	if rawPresent(up.Permissions.Process) {
		return ManifestResult{}, errors.New("MyGo Music 插件声明了 process 权限，MusicForEV 禁止插件子进程，拒绝导入")
	}
	if len(up.Permissions.RequestHeaders) > 0 {
		return ManifestResult{}, errors.New("暂不支持 MyGo Music requestHeaders 自动附加权限")
	}
	for _, name := range exports {
		if name == "default" {
			return ManifestResult{}, errors.New("当前导入器需要命名导出，暂不支持 default export")
		}
	}

	m := domain.PluginManifest{
		SchemaVersion: domain.PluginSchemaVersion,
		Runtime:       domain.PluginRuntimeMyGoMusic,
		ID:            strings.TrimSpace(up.ID),
		Name:          strings.TrimSpace(up.Name),
		Version:       strings.TrimSpace(up.Version),
		Description:   strings.TrimSpace(up.Description),
		Author:        strings.TrimSpace(up.Author),
		Main:          strings.TrimSpace(up.Main),
		Icon:          strings.TrimSpace(up.Icon),
	}
	var warnings []string
	if up.MinAppVersion != "" {
		warnings = append(warnings, "上游 minAppVersion="+up.MinAppVersion+" 仅作提示；兼容层按实际支持的 API 子集校验，不与 MusicForEV 版本混比。")
	}
	if rawPresent(up.Navigation) {
		warnings = append(warnings, "自定义 navigation 页面不会导入；仅映射可兼容的目录、搜索、集合、播放与歌词能力。")
	}
	for _, host := range up.Permissions.Network {
		host = strings.TrimSpace(host)
		if host == "*" {
			m.Permissions.LocalNetwork = true
			warnings = append(warnings, "上游全网通配权限未放行；已改为安装后由用户逐主机授权（包括公网、本机与局域网）。")
			continue
		}
		m.Permissions.Network = append(m.Permissions.Network, host)
	}
	caps := map[domain.PluginCapability]bool{}
	unsupported := map[string]bool{}
	for _, name := range exports {
		switch name {
		case "home", "browse":
			caps[domain.CapBrowse] = true
		case "search":
			caps[domain.CapSearch] = true
		case "stream":
			caps[domain.CapStream] = true
		case "lyrics":
			caps[domain.CapLyrics] = true
		case "album", "artist", "playlist":
			// Collection hooks supplement browse/search rather than adding a new capability.
		default:
			unsupported[name] = true
		}
	}
	for _, c := range []domain.PluginCapability{domain.CapBrowse, domain.CapSearch, domain.CapStream, domain.CapLyrics} {
		if caps[c] {
			m.Capabilities = append(m.Capabilities, c)
		}
	}
	if len(m.Capabilities) == 0 {
		return ManifestResult{}, errors.New("插件未导出兼容层支持的 home/browse/search/stream/lyrics 能力")
	}
	if len(unsupported) > 0 {
		warnings = append(warnings, "账号、远程播放、评论、电台、播客等未映射导出不会注册；调用不支持的宿主 API 时会明确失败。")
	}
	for _, field := range up.Settings {
		f := domain.PluginSettingField{
			Key:         strings.TrimSpace(field.Key),
			Label:       strings.TrimSpace(field.Label),
			Description: strings.TrimSpace(field.Help),
			Placeholder: strings.TrimSpace(field.Placeholder),
			Default:     field.Default,
			Required:    field.Required,
			Options:     append([]string(nil), field.Options...),
		}
		switch field.Type {
		case "", "text":
			f.Type = domain.SettingText
		case "password":
			f.Type = domain.SettingSecret
			m.Permissions.Secrets = true
		case "boolean":
			f.Type = domain.SettingBool
		case "select":
			f.Type = domain.SettingSelect
		default:
			return ManifestResult{}, fmt.Errorf("设置 %q 使用不支持的类型 %q", field.Key, field.Type)
		}
		if field.Link != "" {
			warnings = append(warnings, "设置 "+f.Key+" 的上游帮助链接未导入。")
		}
		m.Settings = append(m.Settings, f)
	}
	if len(warnings) == 0 {
		warnings = append(warnings, "该插件以 MyGo Music 有限兼容模式运行，不代表全部上游 API 均可用。")
	}
	return ManifestResult{Manifest: m, Warnings: warnings}, nil
}

func rawPresent(raw json.RawMessage) bool {
	t := strings.TrimSpace(string(raw))
	return t != "" && t != "null" && t != "[]" && t != "{}" && t != "false" && t != `""`
}
