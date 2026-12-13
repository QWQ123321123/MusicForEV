package domain

import (
	"encoding/json"
	"strings"
)

// ArtistRef is a source-scoped artist identity carried in Track.ExtraJSON.
type ArtistRef struct {
	ID   string
	Name string
}

type trackExtraMeta struct {
	AlbumID     string `json:"albumId"`
	AlbumArtist string `json:"albumArtist"`
	Artists     []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artists"`
	Album *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"album"`
}

func (t Track) extraMeta() trackExtraMeta {
	raw := strings.TrimSpace(t.ExtraJSON)
	if raw == "" || raw == "{}" {
		return trackExtraMeta{}
	}
	var meta trackExtraMeta
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return trackExtraMeta{}
	}
	return meta
}

// AlbumID returns the source-native album id when the plugin provided one.
func (t Track) AlbumID() string {
	return strings.TrimSpace(t.extraMeta().AlbumID)
}

// AlbumArtistName returns the album-level artist credit when the source provided one.
func (t Track) AlbumArtistName() string {
	if name := strings.TrimSpace(t.AlbumArtist); name != "" {
		return name
	}
	meta := t.extraMeta()
	if name := strings.TrimSpace(meta.AlbumArtist); name != "" {
		return name
	}
	if meta.Album != nil {
		return strings.TrimSpace(meta.Album.Name)
	}
	return ""
}

// ArtistRefs returns source-native artist identities in display order.
func (t Track) ArtistRefs() []ArtistRef {
	meta := t.extraMeta()
	if len(meta.Artists) == 0 {
		return nil
	}
	out := make([]ArtistRef, 0, len(meta.Artists))
	seenIDs := make(map[string]bool, len(meta.Artists))
	seenNames := make(map[string]bool, len(meta.Artists))
	for _, a := range meta.Artists {
		ref := ArtistRef{ID: strings.TrimSpace(a.ID), Name: strings.TrimSpace(a.Name)}
		if ref.ID == "" && ref.Name == "" {
			continue
		}
		if ref.ID != "" && seenIDs[ref.ID] {
			continue
		}
		if ref.Name != "" && seenNames[ref.Name] {
			continue
		}
		if ref.ID != "" {
			seenIDs[ref.ID] = true
		}
		if ref.Name != "" {
			seenNames[ref.Name] = true
		}
		out = append(out, ref)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// BackupExtraJSON keeps only portable metadata, not plugin-specific request data or scan stamps.
func (t Track) BackupExtraJSON() string {
	if t.ExtraJSON == "" || t.ExtraJSON == "{}" {
		return "{}"
	}
	var data any
	if t.SourceID == "local" {
		var local LocalTrackExtra
		if json.Unmarshal([]byte(t.ExtraJSON), &local) != nil {
			return "{}"
		}
		local.ScanStamp = ""
		data = local
	} else {
		data = t.extraMeta()
	}
	raw, _ := json.Marshal(data)
	return string(raw)
}
