package domain

import "slices"

const (
	// MarketIndexSchemaVersion is the current supported market-index.json schema version.
	MarketIndexSchemaVersion = 1
	// BuiltinDemoMarketURL identifies the offline embedded example index backed by plugins-example (mock-catalog and subsonic).
	BuiltinDemoMarketURL = "builtin:mock-catalog"
	// BuiltinDemoMarketID is the stable source ID assigned to the offline demo market feed.
	BuiltinDemoMarketID = "builtin-demo"
)

// PluginsTab selects the active sub-view inside NavPlugins.
type PluginsTab string

const (
	PluginsTabInstalled PluginsTab = "installed"
	PluginsTabMarket    PluginsTab = "market"
	PluginsTabSources   PluginsTab = "sources"
)

// Valid reports whether t is a known Plugins page tab.
func (t PluginsTab) Valid() bool {
	return t == PluginsTabInstalled || t == PluginsTabMarket || t == PluginsTabSources
}

// MarketSource represents one user-subscribed remote HTTPS feed (or the optional offline builtin demo feed).
type MarketSource struct {
	ID            string
	URL           string
	Name          string
	Homepage      string
	Enabled       bool
	SortOrder     int
	ETag          string
	LastModified  string
	LastFetchedAt int64
	LastError     string
	PluginCount   int
	Builtin       bool
}

// MarketDownload holds package location and mandatory integrity metadata inside a market index entry.
type MarketDownload struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// MarketEntry describes one aggregated installable plugin discovered from enabled MarketSources.
type MarketEntry struct {
	Key              string // "<source_id>:<plugin_id>"
	SourceID         string
	SourceName       string
	AlsoInSources    []string
	ID               string
	Name             string
	Version          string
	MinAppVersion    string
	Author           string
	License          string
	Description      string
	Tags             []string
	Homepage         string
	Capabilities     []PluginCapability
	Permissions      PluginPermissions
	Download         MarketDownload
	Signature        string
	PublisherKeys    []string
	HasPublisherKeys bool
	Changelog        string
	Installed        bool
	InstalledVersion string
	UpdateAvailable  bool
}

// Clone detaches slices for safe frame snapshot exposure.
func (e MarketEntry) Clone() MarketEntry {
	out := e
	out.AlsoInSources = slices.Clone(e.AlsoInSources)
	out.Tags = slices.Clone(e.Tags)
	out.Capabilities = slices.Clone(e.Capabilities)
	out.Permissions = e.Permissions.Clone()
	out.PublisherKeys = slices.Clone(e.PublisherKeys)
	return out
}

// PluginOrigin tracks which market feed and verified archive produced an installed plugin.
type PluginOrigin struct {
	PluginID    string
	SourceID    string
	SourceName  string
	Version     string
	SHA256      string
	Signed      bool
	InstalledAt int64
}

// Clone returns a shallow copy pointer when non-nil.
func (o *PluginOrigin) Clone() *PluginOrigin {
	if o == nil {
		return nil
	}
	cp := *o
	return &cp
}

// MarketState captures the immutable snapshot state for the Market and Sources tabs inside NavPlugins.
type MarketState struct {
	Tab           PluginsTab
	Sources       []MarketSource
	Entries       []MarketEntry
	Query         string
	CapFilter     PluginCapability // empty matches all capabilities
	TagFilter     string           // empty matches all tags
	SelectedKey   string
	Busy          bool
	DownloadingID string
	Error         string
}

// Clone detaches source and entry slices.
func (m MarketState) Clone() MarketState {
	out := m
	out.Sources = slices.Clone(m.Sources)
	if len(m.Entries) > 0 {
		out.Entries = make([]MarketEntry, len(m.Entries))
		for i, e := range m.Entries {
			out.Entries[i] = e.Clone()
		}
	}
	return out
}
