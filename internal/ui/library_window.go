package ui

import (
	"slices"
	"strings"

	mygoui "github.com/egoist/mygo/ui"
	"musicforev/internal/domain"
	"musicforev/internal/theme"
)

type artworkViewport interface {
	ArtworkViewport(domain.NavSection, []domain.Track, domain.TrackKey)
}

// Visible reports the previous committed frame. Only changing windows signal the host.
func (s *Shell) syncLibraryWindow(snap domain.Snapshot) {
	tracks := snap.LibraryTracks
	if len(tracks) == 0 || snap.LibraryFiltering {
		return
	}
	filtered := snap.LibraryFilter.Active()
	if !s.libraryRestored && !filtered {
		s.libraryRestored = true
		if key := snap.Settings.LibraryAnchor; key != "" {
			if i := slices.IndexFunc(tracks, func(tr domain.Track) bool { return tr.Key == key }); i > 0 {
				s.libraryList.ScrollTo(i, mygoui.Start)
				return
			}
		}
	}
	first, last := s.libraryList.Visible()
	last = min(last, len(tracks)-1)
	if first < 0 || first > last {
		return
	}
	// Keep the first visible song as the anchor, never a sidebar or overlay item.
	a := &s.collectionArt
	if !filtered {
		a.anchor = tracks[first].Key
	}
	pad := min(12, (last-first+2)/2)
	a.rows = append(a.rows, tracks[first:last+1]...)
	a.rows = append(a.rows, tracks[last+1:min(len(tracks), last+1+pad)]...)
	a.rows = append(a.rows, tracks[max(0, first-pad):first]...)
}

// A frame has a single artwork budget shared by the active page and sidebar.
// The working slices are reusable; sent remains immutable for the async host.
type collectionArtwork struct {
	rows, sidebar, sent []domain.Track
	anchor, sentAnchor  domain.TrackKey
	section             domain.NavSection
	detail              string
	overlay             bool
	revision            uint64
}

func (a *collectionArtwork) begin() {
	a.rows = a.rows[:0]
	a.sidebar = a.sidebar[:0]
	a.anchor = ""
}

func (a *collectionArtwork) add(tr domain.Track) {
	if len(a.rows) >= 96 || (tr.Key == "" && tr.CoverRef == "") {
		return
	}
	for i := range a.rows {
		old := &a.rows[i]
		if (tr.Key != "" && old.Key == tr.Key) || (tr.CoverRef != "" && old.SourceID == tr.SourceID && old.CoverRef == tr.CoverRef) {
			return
		}
	}
	a.rows = append(a.rows, tr)
}

// Cards have no playback identity. Keep their source for plugin-authorized
// downloads, but never pass a made-up song key to the local artwork resolver.
func (a *collectionArtwork) addCard(sourceID, ref string) {
	if ref != "" {
		a.add(domain.Track{SourceID: sourceID, CoverRef: ref})
	}
}

func (s *Shell) syncCollectionArtwork(snap domain.Snapshot) {
	a := &s.collectionArt
	media, ok := s.media.(artworkViewport)
	if !ok {
		return
	}
	for i := range a.sidebar {
		a.add(a.sidebar[i])
	}
	overlay := snap.Discover.Collection != nil || snap.Discover.CollectionReq != nil
	var detail string
	if page := snap.Discover.Collection; page != nil {
		detail = page.Collection.ID
	} else if snap.Section == domain.NavAlbums {
		detail = s.selectedAlbumKey
	} else if snap.Section == domain.NavArtists {
		detail = s.selectedArtistKey
	}
	if a.section == snap.Section && a.overlay == overlay && a.detail == detail && a.revision == snap.CatalogRevision && a.anchor == a.sentAnchor && sameArtwork(a.rows, a.sent) {
		return
	}
	a.section, a.detail, a.overlay, a.revision, a.sentAnchor = snap.Section, detail, overlay, snap.CatalogRevision, a.anchor
	if len(a.rows) == 0 && len(a.sent) == 0 {
		return
	}
	a.sent = slices.Clone(a.rows)
	media.ArtworkViewport(a.section, a.sent, a.anchor)
}

func sameArtwork(x, y []domain.Track) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i].Key != y[i].Key || x[i].SourceID != y[i].SourceID || x[i].CoverRef != y[i].CoverRef || x[i].Available != y[i].Available {
			return false
		}
	}
	return true
}

func trackHint(c *mygoui.Context, t theme.Tokens, el mygoui.Element, title, artist, album string) {
	m := t.Metrics
	mygoui.TooltipBase(c, el, func(tip mygoui.Element) {
		tip.MaxWidth(m.ContentMaxWidth/3).Padding(m.SpaceSM, m.SpaceMD).Radius(m.RadiusSM).Background(toColor(t.Colors.Surface.WithAlpha(1))).Border(1, toColor(t.Colors.BorderSubtle)).Children(func() {
			mygoui.Column(c.Key("track-hint")).Gap(m.SpaceXS).Children(func() {
				mygoui.Text(c, title).FontSize(m.FontBody).FontWeight(600).TextColor(toColor(t.Colors.TextPrimary))
				mygoui.Text(c, strings.Trim(strings.Join([]string{artist, album}, " · "), " ·")).FontSize(m.FontSM).TextColor(toColor(t.Colors.TextSecondary))
			})
		})
	})
}
