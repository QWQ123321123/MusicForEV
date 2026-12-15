package domain

import (
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

const (
	// PluginSchemaVersion is the current MusicForEV independent plugin manifest version.
	PluginSchemaVersion = 1
	// PluginRuntimeMyGoMusic marks a normalized plugin executed through the limited MyGo Music compatibility adapter.
	PluginRuntimeMyGoMusic = "mygo-music"
	// DefaultPluginKVQuotaBytes bounds each plugin's persistent non-secret KV storage (1 MiB).
	DefaultPluginKVQuotaBytes = 1024 * 1024
)

// PluginCapability identifies an optional protocol contract exported by a plugin module.
type PluginCapability string

const (
	CapBrowse PluginCapability = "browse"
	CapSearch PluginCapability = "search"
	CapStream PluginCapability = "stream"
	CapLyrics PluginCapability = "lyrics"
	CapAuth   PluginCapability = "auth"
)

// Valid reports whether c is a recognized MusicForEV v1 plugin capability.
func (c PluginCapability) Valid() bool {
	switch c {
	case CapBrowse, CapSearch, CapStream, CapLyrics, CapAuth:
		return true
	default:
		return false
	}
}

// PluginHeaderRule declares conditional request headers attached by the host to audio/image fetches
// targeting allowed hosts (supports {setting:key} and {storage:key} placeholders).
type PluginHeaderRule struct {
	Hosts   []string          `json:"hosts,omitempty"`
	Kinds   []string          `json:"kinds,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Clone detaches slices and maps.
func (r PluginHeaderRule) Clone() PluginHeaderRule {
	out := PluginHeaderRule{
		Hosts: slices.Clone(r.Hosts),
		Kinds: slices.Clone(r.Kinds),
	}
	if r.Headers != nil {
		out.Headers = maps.Clone(r.Headers)
	}
	return out
}

// PluginPermissions declares the minimum host capabilities requested by a plugin manifest.
type PluginPermissions struct {
	Network        []string           `json:"network,omitempty"`
	AllowAllPublic bool               `json:"allowAllPublic,omitempty"`
	LocalNetwork   bool               `json:"localNetwork,omitempty"`
	Secrets        bool               `json:"secrets,omitempty"`
	Process        []string           `json:"process,omitempty"`
	RequestHeaders []PluginHeaderRule `json:"requestHeaders,omitempty"`
}

// PluginNavItem declares a plugin-provided Discover page tab (imported from MyGo Music navigation).
type PluginNavItem struct {
	Title   string `json:"title,omitempty"`
	Page    string `json:"page,omitempty"`
	Builtin string `json:"builtin,omitempty"`
	Icon    string `json:"icon,omitempty"`
}

// Clone returns a copy with detached Network, Process, and RequestHeaders storage.
func (p PluginPermissions) Clone() PluginPermissions {
	out := p
	out.Network = slices.Clone(p.Network)
	out.Process = slices.Clone(p.Process)
	if len(p.RequestHeaders) > 0 {
		out.RequestHeaders = make([]PluginHeaderRule, len(p.RequestHeaders))
		for i, r := range p.RequestHeaders {
			out.RequestHeaders[i] = r.Clone()
		}
	}
	return out
}

// PluginSettingType classifies schema-driven plugin configuration fields.
type PluginSettingType string

const (
	SettingText   PluginSettingType = "text"
	SettingSecret PluginSettingType = "secret"
	SettingSelect PluginSettingType = "select"
	SettingNumber PluginSettingType = "number"
	SettingBool   PluginSettingType = "bool"
)

// Valid reports whether t is a supported manifest setting field type.
func (t PluginSettingType) Valid() bool {
	switch t {
	case SettingText, SettingSecret, SettingSelect, SettingNumber, SettingBool:
		return true
	default:
		return false
	}
}

// PluginSettingField describes one entry in the auto-generated plugin settings form.
type PluginSettingField struct {
	Key         string            `json:"key"`
	Label       string            `json:"label"`
	Type        PluginSettingType `json:"type"`
	Description string            `json:"description,omitempty"`
	Placeholder string            `json:"placeholder,omitempty"`
	Default     string            `json:"default,omitempty"`
	Required    bool              `json:"required,omitempty"`
	Options     []string          `json:"options,omitempty"`
}

// Clone detaches Options storage.
func (f PluginSettingField) Clone() PluginSettingField {
	out := f
	out.Options = slices.Clone(f.Options)
	return out
}

// PluginManifest mirrors a validated plugin.json v1 descriptor.
type PluginManifest struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Runtime       string               `json:"runtime,omitempty"`
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Version       string               `json:"version"`
	MinAppVersion string               `json:"minAppVersion,omitempty"`
	Description   string               `json:"description,omitempty"`
	Author        string               `json:"author,omitempty"`
	Main          string               `json:"main"`
	Icon          string               `json:"icon,omitempty"`
	Capabilities  []PluginCapability   `json:"capabilities"`
	Permissions   PluginPermissions    `json:"permissions"`
	Settings      []PluginSettingField `json:"settings,omitempty"`
	Navigation    []PluginNavItem      `json:"navigation,omitempty"`
}

// HasCapability reports whether cap is declared in the manifest.
func (m PluginManifest) HasCapability(cap PluginCapability) bool {
	return slices.Contains(m.Capabilities, cap)
}

// Clone returns a deep copy safe for immutable snapshot exposure.
func (m PluginManifest) Clone() PluginManifest {
	out := m
	out.Capabilities = slices.Clone(m.Capabilities)
	out.Permissions = m.Permissions.Clone()
	out.Navigation = slices.Clone(m.Navigation)
	if len(m.Settings) > 0 {
		out.Settings = make([]PluginSettingField, len(m.Settings))
		for i, f := range m.Settings {
			out.Settings[i] = f.Clone()
		}
	}
	return out
}

// PluginAuthStatus captures the lifecycle state of an optional QR / device-code login flow.
type PluginAuthStatus string

const (
	AuthIdle       PluginAuthStatus = ""
	AuthPending    PluginAuthStatus = "pending"
	AuthAuthorized PluginAuthStatus = "authorized"
	AuthExpired    PluginAuthStatus = "expired"
	AuthDenied     PluginAuthStatus = "denied"
	AuthError      PluginAuthStatus = "error"
)

// PluginAuthSession describes the active interactive login state rendered in the plugin management panel.
type PluginAuthSession struct {
	PluginID        string
	SessionID       string
	Status          PluginAuthStatus
	QRText          string
	QRMatrix        [][]bool
	VerificationURL string
	UserCode        string
	Message         string
	AccountLabel    string
	IntervalSec     int
	ExpiresAtUnix   int64
}

// PluginWebSignInRequest describes a plugin-initiated interactive web login popup (e.g., MyGo Music host.webSignIn).
type PluginWebSignInRequest struct {
	PluginID  string
	Title     string
	URL       string
	CookiesOf []string
	Until     string
	UserAgent string
}

// PluginWebSignInResult returns cookies captured from the ephemeral web login session.
type PluginWebSignInResult struct {
	Cookie  string
	Cookies map[string]string
	URL     string
}

// Clone detaches the rendered QR matrix rows.
func (a PluginAuthSession) Clone() PluginAuthSession {
	out := a
	if len(a.QRMatrix) > 0 {
		out.QRMatrix = make([][]bool, len(a.QRMatrix))
		for i, row := range a.QRMatrix {
			out.QRMatrix[i] = slices.Clone(row)
		}
	}
	return out
}

// PluginInfo summarizes an installed plugin for display and dynamic configuration in internal/ui.
// Sensitive secret values are intentionally never copied into PluginInfo; only SecretSet presence flags are exposed.
type PluginInfo struct {
	Manifest         PluginManifest
	Enabled          bool
	Loaded           bool
	Dir              string
	LastError        string
	Settings         map[string]string
	SecretSet        map[string]bool
	Auth             PluginAuthSession
	GainDB           float64
	LocalHosts       []string
	ProcessTargets   []string
	ProcessGrants    []string
	ProcessAvailable map[string]bool
	Origin           *PluginOrigin
}

// Clone returns a deep copy safe for frame rendering.
func (p PluginInfo) Clone() PluginInfo {
	out := p
	out.Manifest = p.Manifest.Clone()
	if p.Settings != nil {
		out.Settings = maps.Clone(p.Settings)
	}
	if p.SecretSet != nil {
		out.SecretSet = maps.Clone(p.SecretSet)
	}
	out.Auth = p.Auth.Clone()
	out.LocalHosts = slices.Clone(p.LocalHosts)
	out.ProcessTargets = slices.Clone(p.ProcessTargets)
	out.ProcessGrants = slices.Clone(p.ProcessGrants)
	if p.ProcessAvailable != nil {
		out.ProcessAvailable = maps.Clone(p.ProcessAvailable)
	}
	out.Origin = p.Origin.Clone()
	return out
}

// PluginImportPreview presents validated manifest metadata and requested permissions for explicit user approval.
type PluginImportPreview struct {
	SourcePath            string
	TempFile              bool
	FromMarket            bool
	MarketSourceID        string
	MarketSourceName      string
	SHA256                string
	Signed                bool
	IsZip                 bool
	FileCount             int
	TotalBytes            int64
	Replacing             bool
	ExistingVersion       string
	Manifest              PluginManifest
	PermissionEscalations []string
	PendingHostAuth       bool
	HostAuthHints         []string
	Warnings              []string
}

// Clone detaches manifest and warnings slices.
func (p *PluginImportPreview) Clone() *PluginImportPreview {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Manifest = p.Manifest.Clone()
	cp.PermissionEscalations = slices.Clone(p.PermissionEscalations)
	cp.HostAuthHints = slices.Clone(p.HostAuthHints)
	cp.Warnings = slices.Clone(p.Warnings)
	return &cp
}

// ExtractGrantHostFromSetting parses an http/https URL (or bare host:port for server-like keys)
// into a canonical grant target ("host" or "host:port"), lowercase hostname, and effective port.
func ExtractGrantHostFromSetting(key, raw string) (grant, host, port string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n*?#\\") {
		return "", "", "", false
	}
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.User != nil {
			return "", "", "", false
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" {
			return "", "", "", false
		}
		h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		if h == "" {
			return "", "", "", false
		}
		explicitPort := u.Port()
		effPort := explicitPort
		if effPort == "" {
			if scheme == "https" {
				effPort = "443"
			} else {
				effPort = "80"
			}
		}
		if explicitPort != "" {
			return net.JoinHostPort(h, explicitPort), h, effPort, true
		}
		return h, h, effPort, true
	}
	// Accept bare host:port only for setting keys that clearly indicate a server/host/endpoint.
	lowerKey := strings.ToLower(key)
	if !(strings.Contains(lowerKey, "server") || strings.Contains(lowerKey, "host") || strings.Contains(lowerKey, "url") || strings.Contains(lowerKey, "endpoint")) {
		return "", "", "", false
	}
	if strings.ContainsRune(trimmed, '/') || strings.ContainsRune(trimmed, '@') {
		return "", "", "", false
	}
	if h, p, err := net.SplitHostPort(trimmed); err == nil {
		h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
		if h == "" || p == "" {
			return "", "", "", false
		}
		return net.JoinHostPort(h, p), h, p, true
	}
	return "", "", "", false
}

// SuggestPluginHosts inspects configured setting values (or manifest defaults when values is nil)
// and returns normalized hosts that are not yet authorized by manifest.Permissions.Network or granted.
func SuggestPluginHosts(manifest PluginManifest, values map[string]string, granted []string) []string {
	if !manifest.Permissions.LocalNetwork {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	check := func(key, raw string) {
		grant, host, port, ok := ExtractGrantHostFromSetting(key, raw)
		if !ok || seen[grant] {
			return
		}
		if isHostAlreadyGranted(host, port, granted) {
			return
		}
		if !isLocalLiteralHost(host) && matchesNetworkAllowlist(host, manifest.Permissions.Network) {
			return
		}
		seen[grant] = true
		out = append(out, grant)
	}
	for _, field := range manifest.Settings {
		if field.Type == SettingSecret || field.Type == SettingBool {
			continue
		}
		if values != nil {
			if val, ok := values[field.Key]; ok && strings.TrimSpace(val) != "" {
				check(field.Key, val)
				continue
			}
		}
		if strings.TrimSpace(field.Default) != "" {
			check(field.Key, field.Default)
		}
	}
	return out
}

func isHostAlreadyGranted(host, port string, grants []string) bool {
	hostPort := net.JoinHostPort(host, port)
	for _, g := range grants {
		g = strings.ToLower(strings.TrimSpace(g))
		if g == host || g == hostPort {
			return true
		}
	}
	return false
}

func matchesNetworkAllowlist(host string, patterns []string) bool {
	for _, pat := range patterns {
		pat = strings.ToLower(strings.TrimSpace(pat))
		if strings.HasPrefix(pat, "*.") {
			suffix := strings.TrimPrefix(pat, "*.")
			if strings.HasSuffix(host, "."+suffix) && len(host) > len(suffix)+1 {
				return true
			}
			continue
		}
		if host == pat {
			return true
		}
	}
	return false
}

func isLocalLiteralHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

// CatalogKind identifies the entity type searched or opened in Discover / Search.
type CatalogKind string

const (
	CatalogTrack    CatalogKind = "track"
	CatalogAlbum    CatalogKind = "album"
	CatalogPlaylist CatalogKind = "playlist"
	CatalogArtist   CatalogKind = "artist"
)

// Valid reports whether k is a supported catalog entity kind.
func (k CatalogKind) Valid() bool {
	switch k {
	case CatalogTrack, CatalogAlbum, CatalogPlaylist, CatalogArtist:
		return true
	default:
		return false
	}
}

// CatalogSection describes a selectable feed tab exported by a plugin's browse() hook.
type CatalogSection struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// CatalogCollection summarizes an online album, playlist, or artist shelf card.
type CatalogCollection struct {
	SourceID    string      `json:"sourceId"`
	ID          string      `json:"id"`
	Kind        CatalogKind `json:"kind"`
	Title       string      `json:"title"`
	Subtitle    string      `json:"subtitle,omitempty"`
	Description string      `json:"description,omitempty"`
	CoverURL    string      `json:"coverUrl,omitempty"`
	TrackCount  int         `json:"trackCount,omitempty"`
}

// BrowsePage holds one page returned from a plugin's browse(cursor, section) hook.
type BrowsePage struct {
	SourceID    string
	Section     string
	Sections    []CatalogSection
	Title       string
	Tracks      []Track
	Collections []CatalogCollection
	NextCursor  string
	HasMore     bool
}

// Clone detaches slices for snapshot immutability.
func (b BrowsePage) Clone() BrowsePage {
	out := b
	out.Sections = slices.Clone(b.Sections)
	out.Tracks = slices.Clone(b.Tracks)
	out.Collections = slices.Clone(b.Collections)
	return out
}

// CollectionPage holds the detail view returned from getCollection(kind, id, page).
type CollectionPage struct {
	Collection CatalogCollection
	Tracks     []Track
	HotTracks  []Track
	Albums     []CatalogCollection
	Page       int
	HasMore    bool
}

// Clone detaches slice storage.
func (c *CollectionPage) Clone() *CollectionPage {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Tracks = slices.Clone(c.Tracks)
	cp.HotTracks = slices.Clone(c.HotTracks)
	cp.Albums = slices.Clone(c.Albums)
	return &cp
}

// SearchState captures the active Discover/Search tab query and results.
type SearchState struct {
	Query       string
	SourceID    string // "" queries local library + all enabled search plugins
	Kind        CatalogKind
	Page        int
	Busy        bool
	Error       string
	Tracks      []Track
	Collections []CatalogCollection
	HasMore     bool
}

// Clone detaches result slices.
func (s SearchState) Clone() SearchState {
	out := s
	out.Tracks = slices.Clone(s.Tracks)
	out.Collections = slices.Clone(s.Collections)
	return out
}

// CollectionPosition is a transient reading position, never sent to plugins or persisted.
type CollectionPosition struct {
	Tab, Query, Order string
	OffsetY           float32
}

// DiscoverState captures the active online Discover browsing view.
type DiscoverState struct {
	SourceID   string
	Section    string
	Busy       bool
	Error      string
	Page       BrowsePage
	Collection *CollectionPage
	// CollectionReq tracks an in-flight or failed collection request so the
	// detail page can render outside the Discover section and retry failures.
	CollectionReq    *CatalogCollection
	CollectionBusy   bool
	CollectionError  string
	CollectionResume CollectionPosition // Initial position when returning to a previously loaded page.
}

// Clone detaches nested page and active collection pointers.
func (d DiscoverState) Clone() DiscoverState {
	out := d
	out.Page = d.Page.Clone()
	out.Collection = d.Collection.Clone()
	if d.CollectionReq != nil {
		req := *d.CollectionReq
		out.CollectionReq = &req
	}
	return out
}

// StreamCandidate represents one candidate audio stream returned by resolveStream(itemId, quality).
type StreamCandidate struct {
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers,omitempty"`
	Format     string            `json:"format,omitempty"`
	Codec      string            `json:"codec,omitempty"`
	Quality    string            `json:"quality,omitempty"`
	Bitrate    int               `json:"bitrate,omitempty"`
	TTLSec     int64             `json:"ttlSec,omitempty"`
	ReplayGain float64           `json:"replayGainDb,omitempty"`
	SizeBytes  int64             `json:"sizeBytes,omitempty"`
}
