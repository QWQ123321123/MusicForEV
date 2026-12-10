package market

import (
	"slices"
	"sort"
	"strings"

	"musicforev/internal/domain"
)

// SourceCatalog pairs an enabled MarketSource with its parsed plugin entries for deterministic aggregation.
type SourceCatalog struct {
	Source  domain.MarketSource
	Entries []domain.MarketEntry
}

// Aggregate merges entries across enabled sources by plugin ID with deterministic precedence:
// 1. Entry coming from the plugin's recorded installed origin source.
// 2. Higher semantic version.
// 3. Lower source SortOrder (earlier subscription wins ties).
func Aggregate(catalogs []SourceCatalog, installed []domain.PluginInfo, origins map[string]domain.PluginOrigin) []domain.MarketEntry {
	installedVer := make(map[string]string, len(installed))
	for _, p := range installed {
		installedVer[p.Manifest.ID] = p.Manifest.Version
	}
	orderedCats := slices.Clone(catalogs)
	sort.Slice(orderedCats, func(i, j int) bool {
		if orderedCats[i].Source.SortOrder != orderedCats[j].Source.SortOrder {
			return orderedCats[i].Source.SortOrder < orderedCats[j].Source.SortOrder
		}
		return orderedCats[i].Source.ID < orderedCats[j].Source.ID
	})

	type winner struct {
		entry     domain.MarketEntry
		fromOrig  bool
		sortOrder int
	}
	picked := map[string]*winner{}
	for _, cat := range orderedCats {
		if !cat.Source.Enabled {
			continue
		}
		for _, raw := range cat.Entries {
			entry := raw.Clone()
			origin, hasOrigin := origins[entry.ID]
			fromOrig := hasOrigin && origin.SourceID != "" && origin.SourceID == entry.SourceID
			cur, exists := picked[entry.ID]
			if !exists {
				picked[entry.ID] = &winner{entry: entry, fromOrig: fromOrig, sortOrder: cat.Source.SortOrder}
				continue
			}
			replace := false
			switch {
			case fromOrig && !cur.fromOrig:
				replace = true
			case !fromOrig && cur.fromOrig:
				replace = false
			case CompareVersion(entry.Version, cur.entry.Version) > 0:
				replace = true
			case CompareVersion(entry.Version, cur.entry.Version) == 0 && cat.Source.SortOrder < cur.sortOrder:
				replace = true
			}
			if replace {
				alts := appendAltSource(cur.entry.AlsoInSources, cur.entry.SourceName)
				entry.AlsoInSources = removeAltSource(alts, entry.SourceName)
				picked[entry.ID] = &winner{entry: entry, fromOrig: fromOrig, sortOrder: cat.Source.SortOrder}
			} else {
				cur.entry.AlsoInSources = appendAltSource(cur.entry.AlsoInSources, entry.SourceName)
			}
		}
	}

	out := make([]domain.MarketEntry, 0, len(picked))
	for _, w := range picked {
		e := w.entry
		if ver, ok := installedVer[e.ID]; ok {
			e.Installed = true
			e.InstalledVersion = ver
			e.UpdateAvailable = CompareVersion(e.Version, ver) > 0
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdateAvailable != out[j].UpdateAvailable {
			return out[i].UpdateAvailable
		}
		li, lj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if li != lj {
			return li < lj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func appendAltSource(list []string, name string) []string {
	if name == "" || slices.Contains(list, name) {
		return list
	}
	return append(list, name)
}

func removeAltSource(list []string, name string) []string {
	out := list[:0]
	for _, item := range list {
		if item != name {
			out = append(out, item)
		}
	}
	return out
}
