package market

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"musicforev/internal/domain"
	"musicforev/internal/plugin"
)

const (
	// MaxIndexBytes caps any downloaded market-index.json payload at 2 MiB.
	MaxIndexBytes int64 = 2 * 1024 * 1024
	// MaxPackageBytes caps any downloaded plugin ZIP archive at 32 MiB (matching plugin.Install).
	MaxPackageBytes  int64 = 32 * 1024 * 1024
	maxIndexPlugins        = 500
	maxTagsPerPlugin       = 8
)

var (
	// ErrInvalidSignature reports a malformed or non-matching Ed25519 signature over a package sha256 digest.
	ErrInvalidSignature = errors.New("插件包 Ed25519 发布者签名校验失败，已拒绝安装")
	// ErrDigestMismatch reports that a downloaded archive did not match the index sha256 hex digest.
	ErrDigestMismatch = errors.New("插件包 SHA-256 校验和不匹配，文件可能已损坏或被篡改")
	// ErrSizeMismatch reports that a downloaded archive byte length diverged from the index declaration.
	ErrSizeMismatch = errors.New("插件包文件大小与索引声明不一致，已拒绝安装")
)

// RawIndex mirrors the serialized market-index.json v1 wire document.
type RawIndex struct {
	SchemaVersion int             `json:"schemaVersion"`
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Homepage      string          `json:"homepage,omitempty"`
	PublisherKeys []string        `json:"publisherKeys,omitempty"`
	UpdatedAt     string          `json:"updatedAt,omitempty"`
	Plugins       []RawIndexEntry `json:"plugins"`
}

// RawIndexEntry describes one plugin version listed inside market-index.json v1.
type RawIndexEntry struct {
	ID            string                    `json:"id"`
	Name          string                    `json:"name"`
	Version       string                    `json:"version"`
	MinAppVersion string                    `json:"minAppVersion,omitempty"`
	Author        string                    `json:"author,omitempty"`
	License       string                    `json:"license,omitempty"`
	Description   string                    `json:"description,omitempty"`
	Tags          []string                  `json:"tags,omitempty"`
	Homepage      string                    `json:"homepage,omitempty"`
	Capabilities  []domain.PluginCapability `json:"capabilities"`
	Permissions   domain.PluginPermissions  `json:"permissions"`
	Download      domain.MarketDownload     `json:"download"`
	Signature     string                    `json:"signature,omitempty"`
	Changelog     string                    `json:"changelog,omitempty"`
}

// ParsedIndex is a validated market-index.json document ready for aggregation and caching.
type ParsedIndex struct {
	ID            string
	Name          string
	Homepage      string
	PublisherKeys []string
	UpdatedAt     string
	Entries       []domain.MarketEntry
}

// ParseAndValidateIndex parses and strictly checks raw market-index.json v1 bytes.
// validateDownloadURL validates each plugin package download URL (plugin.ValidatePublicHTTPSURL in production).
func ParseAndValidateIndex(raw []byte, sourceID, fallbackName string, allowBuiltinURL bool, validateDownloadURL func(string) (*url.URL, error)) (ParsedIndex, error) {
	if len(raw) == 0 {
		return ParsedIndex{}, errors.New("市场索引为空")
	}
	if int64(len(raw)) > MaxIndexBytes {
		return ParsedIndex{}, fmt.Errorf("市场索引超过体量上限（%d MiB）", MaxIndexBytes/(1024*1024))
	}
	var doc RawIndex
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ParsedIndex{}, fmt.Errorf("解析市场索引 JSON 失败：%w", err)
	}
	if doc.SchemaVersion != domain.MarketIndexSchemaVersion {
		return ParsedIndex{}, fmt.Errorf("不支持的市场索引 schemaVersion=%d（仅支持 %d）", doc.SchemaVersion, domain.MarketIndexSchemaVersion)
	}
	doc.ID = strings.TrimSpace(doc.ID)
	if err := plugin.ValidatePluginID(doc.ID); err != nil {
		return ParsedIndex{}, fmt.Errorf("市场索引 id 非法：%w", err)
	}
	doc.Name = strings.TrimSpace(doc.Name)
	if doc.Name == "" {
		doc.Name = fallbackName
	}
	if doc.Name == "" || utf8.RuneCountInString(doc.Name) > 80 {
		return ParsedIndex{}, errors.New("市场索引 name 不能为空且不能超过 80 字符")
	}
	if doc.Homepage != "" {
		hp, err := sanitizeOptionalHTTPURL(doc.Homepage)
		if err != nil {
			return ParsedIndex{}, fmt.Errorf("市场索引 homepage 非法：%w", err)
		}
		doc.Homepage = hp
	}
	pubKeys, cleanKeyStrings, err := ParsePublisherKeys(doc.PublisherKeys)
	if err != nil {
		return ParsedIndex{}, err
	}
	if len(doc.Plugins) > maxIndexPlugins {
		return ParsedIndex{}, fmt.Errorf("市场索引条目数量超过上限（%d 项）", maxIndexPlugins)
	}
	if validateDownloadURL == nil {
		validateDownloadURL = plugin.ValidatePublicHTTPSURL
	}

	seen := make(map[string]bool, len(doc.Plugins))
	entries := make([]domain.MarketEntry, 0, len(doc.Plugins))
	for _, it := range doc.Plugins {
		entry, err := validateIndexEntry(it, sourceID, doc.Name, cleanKeyStrings, len(pubKeys) > 0, allowBuiltinURL, validateDownloadURL)
		if err != nil {
			return ParsedIndex{}, err
		}
		if seen[entry.ID] {
			return ParsedIndex{}, fmt.Errorf("市场索引存在重复插件 id %q", entry.ID)
		}
		seen[entry.ID] = true
		entries = append(entries, entry)
	}
	return ParsedIndex{
		ID:            doc.ID,
		Name:          doc.Name,
		Homepage:      doc.Homepage,
		PublisherKeys: cleanKeyStrings,
		UpdatedAt:     strings.TrimSpace(doc.UpdatedAt),
		Entries:       entries,
	}, nil
}

func validateIndexEntry(it RawIndexEntry, sourceID, sourceName string, pubKeyStrings []string, hasPubKeys, allowBuiltinURL bool, validateDownloadURL func(string) (*url.URL, error)) (domain.MarketEntry, error) {
	id := strings.TrimSpace(it.ID)
	if err := plugin.ValidatePluginID(id); err != nil {
		return domain.MarketEntry{}, err
	}
	name := strings.TrimSpace(it.Name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return domain.MarketEntry{}, fmt.Errorf("索引插件 %q 缺少有效 name", id)
	}
	version := strings.TrimSpace(it.Version)
	if version == "" || len(version) > 32 || strings.ContainsAny(version, "/\\\r\n\t") {
		return domain.MarketEntry{}, fmt.Errorf("索引插件 %q version 非法", id)
	}
	if len(it.Capabilities) == 0 {
		return domain.MarketEntry{}, fmt.Errorf("索引插件 %q 至少需声明一项 capability", id)
	}
	seenCaps := map[domain.PluginCapability]bool{}
	caps := make([]domain.PluginCapability, 0, len(it.Capabilities))
	for _, c := range it.Capabilities {
		if !c.Valid() {
			return domain.MarketEntry{}, fmt.Errorf("索引插件 %q 包含未知能力 %q", id, c)
		}
		if !seenCaps[c] {
			seenCaps[c] = true
			caps = append(caps, c)
		}
	}
	perms := domain.PluginPermissions{
		LocalNetwork: it.Permissions.LocalNetwork,
		Secrets:      it.Permissions.Secrets,
	}
	if len(it.Permissions.Network) > 0 {
		seenNet := map[string]bool{}
		for _, pat := range it.Permissions.Network {
			norm, err := plugin.ValidateNetworkPattern(pat)
			if err != nil {
				return domain.MarketEntry{}, fmt.Errorf("索引插件 %q：%w", id, err)
			}
			if !seenNet[norm] {
				seenNet[norm] = true
				perms.Network = append(perms.Network, norm)
			}
		}
	}

	dlURL := strings.TrimSpace(it.Download.URL)
	if allowBuiltinURL && strings.HasPrefix(dlURL, "builtin:") {
		if strings.TrimPrefix(dlURL, "builtin:") != id {
			return domain.MarketEntry{}, fmt.Errorf("索引插件 %q 内置下载地址与 id 不一致", id)
		}
	} else if _, err := validateDownloadURL(dlURL); err != nil {
		return domain.MarketEntry{}, fmt.Errorf("索引插件 %q 下载地址非法：%w", id, err)
	}
	digest := strings.ToLower(strings.TrimSpace(it.Download.SHA256))
	if len(digest) != 64 {
		return domain.MarketEntry{}, fmt.Errorf("索引插件 %q 缺少 64 位 SHA-256 校验和", id)
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return domain.MarketEntry{}, fmt.Errorf("索引插件 %q SHA-256 格式非法", id)
	}
	if it.Download.Size <= 0 || it.Download.Size > MaxPackageBytes {
		return domain.MarketEntry{}, fmt.Errorf("索引插件 %q size 必须在 1–%d 字节之间", id, MaxPackageBytes)
	}

	homepage := ""
	if strings.TrimSpace(it.Homepage) != "" {
		hp, err := sanitizeOptionalHTTPURL(it.Homepage)
		if err != nil {
			return domain.MarketEntry{}, fmt.Errorf("索引插件 %q homepage 非法：%w", id, err)
		}
		homepage = hp
	}
	seenTags := map[string]bool{}
	tags := make([]string, 0, min(len(it.Tags), maxTagsPerPlugin))
	for _, rawTag := range it.Tags {
		t := strings.ToLower(strings.TrimSpace(rawTag))
		if t == "" || utf8.RuneCountInString(t) > 24 || seenTags[t] {
			continue
		}
		seenTags[t] = true
		tags = append(tags, t)
		if len(tags) >= maxTagsPerPlugin {
			break
		}
	}

	return domain.MarketEntry{
		Key:              sourceID + ":" + id,
		SourceID:         sourceID,
		SourceName:       sourceName,
		ID:               id,
		Name:             name,
		Version:          version,
		MinAppVersion:    strings.TrimSpace(it.MinAppVersion),
		Author:           strings.TrimSpace(it.Author),
		License:          strings.TrimSpace(it.License),
		Description:      strings.TrimSpace(it.Description),
		Tags:             tags,
		Homepage:         homepage,
		Capabilities:     caps,
		Permissions:      perms,
		Download:         domain.MarketDownload{URL: dlURL, SHA256: digest, Size: it.Download.Size},
		Signature:        strings.TrimSpace(it.Signature),
		PublisherKeys:    pubKeyStrings,
		HasPublisherKeys: hasPubKeys,
		Changelog:        strings.TrimSpace(it.Changelog),
	}, nil
}

// ParsePublisherKeys parses "ed25519:<base64>" public keys into raw crypto/ed25519 keys.
func ParsePublisherKeys(rawKeys []string) ([]ed25519.PublicKey, []string, error) {
	if len(rawKeys) == 0 {
		return nil, nil, nil
	}
	keys := make([]ed25519.PublicKey, 0, len(rawKeys))
	clean := make([]string, 0, len(rawKeys))
	for _, raw := range rawKeys {
		trimmed := strings.TrimSpace(raw)
		if !strings.HasPrefix(trimmed, "ed25519:") {
			return nil, nil, fmt.Errorf("不支持的 publisherKeys 格式 %q（需以 ed25519: 开头）", trimmed)
		}
		encoded := strings.TrimSpace(strings.TrimPrefix(trimmed, "ed25519:"))
		decoded, err := decodeBase64Flexible(encoded)
		if err != nil || len(decoded) != ed25519.PublicKeySize {
			return nil, nil, errors.New("publisherKeys 中的 Ed25519 公钥长度或 Base64 编码无效")
		}
		keys = append(keys, ed25519.PublicKey(decoded))
		clean = append(clean, "ed25519:"+base64.StdEncoding.EncodeToString(decoded))
	}
	return keys, clean, nil
}

// VerifySignature checks an optional Base64 Ed25519 signature over the lowercase hex sha256 string bytes.
// Missing signatures return (false, nil); present signatures must match at least one publisher key or return ErrInvalidSignature.
func VerifySignature(sha256Hex, sigB64 string, pubKeyStrings []string) (bool, error) {
	sigText := strings.TrimSpace(sigB64)
	if sigText == "" {
		return false, nil
	}
	pubKeys, _, err := ParsePublisherKeys(pubKeyStrings)
	if err != nil {
		return false, fmt.Errorf("%w：%v", ErrInvalidSignature, err)
	}
	if len(pubKeys) == 0 {
		return false, fmt.Errorf("%w：订阅源未声明 publisherKeys", ErrInvalidSignature)
	}
	sig, err := decodeBase64Flexible(sigText)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return false, fmt.Errorf("%w：签名格式无效", ErrInvalidSignature)
	}
	msg := []byte(strings.ToLower(strings.TrimSpace(sha256Hex)))
	for _, pub := range pubKeys {
		if ed25519.Verify(pub, msg, sig) {
			return true, nil
		}
	}
	return false, ErrInvalidSignature
}

func decodeBase64Flexible(s string) ([]byte, error) {
	if out, err := base64.StdEncoding.DecodeString(s); err == nil {
		return out, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

func sanitizeOptionalHTTPURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return "", errors.New("仅允许不含凭据的 http/https 链接")
	}
	return u.String(), nil
}
