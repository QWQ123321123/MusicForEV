package theme

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"musicforev/internal/domain"
)

const maxThemeFileBytes = 512 * 1024

var validThemeIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-_]{0,63}$`)

type customThemeEntry struct {
	option domain.ThemeOption
	tokens Tokens
}

type themeHeader struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	Variant       string `json:"variant"`
	Extends       string `json:"extends"`
}

// Registry manages built-in themes and hot-reloaded user JSON theme files from <userDataDir>/themes.
type Registry struct {
	mu      sync.RWMutex
	customs map[string]customThemeEntry
	order   []string
}

// NewRegistry returns a Registry initialized with built-in presets ready to load user JSON themes.
func NewRegistry() *Registry {
	return &Registry{
		customs: map[string]customThemeEntry{},
	}
}

// BuiltinOptions returns the immutable list of bundled theme presets.
func BuiltinOptions() []domain.ThemeOption {
	return []domain.ThemeOption{
		{ID: domain.DefaultThemeID, Name: "和纸浅色", Variant: string(VariantLight)},
		{ID: domain.DefaultDarkThemeID, Name: "墨韵深色", Variant: string(VariantDark)},
		{ID: domain.WarmVinylThemeID, Name: "暖调黑胶", Variant: string(VariantDark)},
	}
}

// LoadDir scans dir for *.json theme files, validating schema_version and merging partial fields
// onto their declared base preset. Invalid files are skipped with human-readable warnings.
func (r *Registry) LoadDir(dir string) []string {
	cleaned := strings.TrimSpace(dir)
	nextMap := map[string]customThemeEntry{}
	var nextOrder []string
	var warnings []string

	if cleaned != "" {
		entries, err := os.ReadDir(cleaned)
		if err != nil {
			if !os.IsNotExist(err) {
				warnings = append(warnings, fmt.Sprintf("读取主题目录失败：%v", err))
			}
		} else {
			sort.Slice(entries, func(i, j int) bool {
				return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
			})
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				name := ent.Name()
				if strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".json") {
					continue
				}
				fullPath := filepath.Join(cleaned, name)
				info, err := ent.Info()
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("跳过主题 %s：无法读取文件信息", name))
					continue
				}
				if info.Size() <= 0 || info.Size() > maxThemeFileBytes {
					warnings = append(warnings, fmt.Sprintf("跳过主题 %s：文件为空或超过 512 KB 上限", name))
					continue
				}
				raw, err := os.ReadFile(fullPath)
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("跳过主题 %s：读取失败", name))
					continue
				}
				tok, warn := ParseThemeJSON(raw, name)
				if warn != "" {
					warnings = append(warnings, warn)
					continue
				}
				if isReservedBuiltinID(tok.ID) {
					warnings = append(warnings, fmt.Sprintf("跳过主题 %s：ID %q 与内置预设冲突", name, tok.ID))
					continue
				}
				if _, dup := nextMap[tok.ID]; dup {
					warnings = append(warnings, fmt.Sprintf("跳过重复主题 %s：ID %q 已存在", name, tok.ID))
					continue
				}
				nextMap[tok.ID] = customThemeEntry{
					option: domain.ThemeOption{
						ID:      tok.ID,
						Name:    tok.Name,
						Variant: string(tok.Variant),
						Custom:  true,
						Path:    fullPath,
					},
					tokens: tok,
				}
				nextOrder = append(nextOrder, tok.ID)
			}
		}
	}

	r.mu.Lock()
	r.customs = nextMap
	r.order = nextOrder
	r.mu.Unlock()
	return warnings
}

// ParseThemeJSON decodes a single user theme JSON file onto a safe base preset.
func ParseThemeJSON(raw []byte, filename string) (Tokens, string) {
	var head themeHeader
	if err := json.Unmarshal(raw, &head); err != nil {
		return Tokens{}, fmt.Sprintf("主题 %s JSON 解析失败：%v", filename, err)
	}
	if head.SchemaVersion != domain.ThemeSchemaVersion {
		return Tokens{}, fmt.Sprintf("主题 %s 缺少或不支持 schema_version=%d（当前要求 %d）", filename, head.SchemaVersion, domain.ThemeSchemaVersion)
	}

	base := pickBasePreset(head.Extends, head.Variant)
	if err := json.Unmarshal(raw, &base); err != nil {
		return Tokens{}, fmt.Sprintf("主题 %s 字段格式无效：%v", filename, err)
	}

	id := strings.ToLower(strings.TrimSpace(head.ID))
	if id == "" {
		stem := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
		id = sanitizeThemeID(stem)
	}
	if !validThemeIDRe.MatchString(id) {
		return Tokens{}, fmt.Sprintf("主题 %s ID %q 非法（仅允许小写字母、数字、- 与 _）", filename, id)
	}

	base.SchemaVersion = domain.ThemeSchemaVersion
	base.ID = id
	if strings.TrimSpace(base.Name) == "" {
		base.Name = id
	}
	if base.Variant != VariantLight && base.Variant != VariantDark {
		if strings.EqualFold(strings.TrimSpace(head.Variant), string(VariantDark)) {
			base.Variant = VariantDark
		} else {
			base.Variant = VariantLight
		}
	}
	base.Metrics = clampMetrics(base.Metrics)
	if strings.TrimSpace(base.Fonts.Display) == "" {
		base.Fonts.Display = DisplayFontStack
	}
	if strings.TrimSpace(base.Fonts.Editorial) == "" {
		base.Fonts.Editorial = EditorialFontStack
	}
	return base, ""
}

// Options returns built-in presets followed by all currently loaded custom themes.
func (r *Registry) Options() []domain.ThemeOption {
	out := BuiltinOptions()
	if r == nil {
		return out
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, id := range r.order {
		if entry, ok := r.customs[id]; ok {
			out = append(out, entry.option)
		}
	}
	return out
}

// VariantOf returns "light" or "dark" for themeID if it is a known fixed-polarity theme.
func (r *Registry) VariantOf(themeID string) (Variant, bool) {
	id := strings.TrimSpace(themeID)
	switch id {
	case domain.DefaultThemeID:
		return VariantLight, true
	case domain.DefaultDarkThemeID, domain.WarmVinylThemeID:
		return VariantDark, true
	}
	if r == nil {
		return "", false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if entry, ok := r.customs[id]; ok {
		return entry.tokens.Variant, true
	}
	return "", false
}

// Resolve picks the active Tokens for themeID, falling back safely to built-in WashiLight / SumiDark.
func (r *Registry) Resolve(themeID string, mode domain.ThemeMode, systemDark bool) Tokens {
	id := strings.TrimSpace(themeID)
	if r != nil && id != "" && !isReservedBuiltinID(id) {
		r.mu.RLock()
		entry, ok := r.customs[id]
		r.mu.RUnlock()
		if ok {
			return entry.tokens
		}
	}
	return Resolve(id, mode, systemDark)
}

func isReservedBuiltinID(id string) bool {
	return id == domain.DefaultThemeID || id == domain.DefaultDarkThemeID || id == domain.WarmVinylThemeID
}

func pickBasePreset(extends, variant string) Tokens {
	switch strings.ToLower(strings.TrimSpace(extends)) {
	case domain.WarmVinylThemeID:
		return WarmVinyl()
	case domain.DefaultDarkThemeID:
		return SumiDark()
	case domain.DefaultThemeID:
		return WashiLight()
	}
	if strings.EqualFold(strings.TrimSpace(variant), string(VariantDark)) {
		return SumiDark()
	}
	return WashiLight()
}

func sanitizeThemeID(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, ch := range lower {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9', ch == '-', ch == '_':
			b.WriteRune(ch)
		case ch == ' ' || ch == '.':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

func clampMetrics(m Metrics) Metrics {
	def := defaultMetrics()
	clamp := func(v, lo, hi, fallback float32) float32 {
		if v <= 0 {
			return fallback
		}
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	m.SpaceXS = clamp(m.SpaceXS, 2, 16, def.SpaceXS)
	m.SpaceSM = clamp(m.SpaceSM, 6, 24, def.SpaceSM)
	m.SpaceMD = clamp(m.SpaceMD, 10, 36, def.SpaceMD)
	m.SpaceLG = clamp(m.SpaceLG, 16, 56, def.SpaceLG)
	m.SpaceXL = clamp(m.SpaceXL, 24, 80, def.SpaceXL)
	m.RadiusSM = clamp(m.RadiusSM, 0, 20, def.RadiusSM)
	m.RadiusMD = clamp(m.RadiusMD, 0, 24, def.RadiusMD)
	m.RadiusLG = clamp(m.RadiusLG, 0, 28, def.RadiusLG)
	m.RadiusPill = clamp(m.RadiusPill, 99, 9999, def.RadiusPill)
	m.FontXS = clamp(m.FontXS, 10, 16, def.FontXS)
	m.FontSM = clamp(m.FontSM, 11, 18, def.FontSM)
	m.FontBody = clamp(m.FontBody, 12, 20, def.FontBody)
	m.FontEyebrow = clamp(m.FontEyebrow, 12, 28, def.FontEyebrow)
	m.FontBrand = clamp(m.FontBrand, 16, 34, def.FontBrand)
	m.FontHeading = clamp(m.FontHeading, 15, 28, def.FontHeading)
	m.FontTitle = clamp(m.FontTitle, 20, 42, def.FontTitle)
	m.SidebarWidth = clamp(m.SidebarWidth, 180, 320, def.SidebarWidth)
	m.PlayerBarHeight = clamp(m.PlayerBarHeight, 64, 112, def.PlayerBarHeight)
	m.TitleBarMinHeight = clamp(m.TitleBarMinHeight, 32, 60, def.TitleBarMinHeight)
	m.ContentMaxWidth = clamp(m.ContentMaxWidth, 680, 1440, def.ContentMaxWidth)
	return m
}
