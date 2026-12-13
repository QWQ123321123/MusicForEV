package theme

// Derived layout tokens keep window-size adaptations out of the theme file format.
func (m Metrics) NarrowPane(windowWidth float32) bool {
	return windowWidth-m.SidebarWidth < 800
}

func (m Metrics) PageInset(windowWidth float32) float32 {
	if m.NarrowPane(windowWidth) {
		return m.SpaceMD
	}
	return m.SpaceXL
}

type PlayerLayout struct {
	Inset, Gap, Transport, Button, Volume, Artwork float32
}

func (m Metrics) PlayerLayout(windowWidth float32) PlayerLayout {
	pane := windowWidth - m.SidebarWidth - 1 // allow for the sidebar divider
	l := PlayerLayout{Inset: m.SpaceMD, Gap: m.SpaceSM, Transport: 400, Button: 32, Volume: 66, Artwork: 46}
	if m.NarrowPane(windowWidth) {
		l = PlayerLayout{Inset: m.SpaceSM, Gap: m.SpaceXS, Transport: 320, Button: 28, Volume: 52, Artwork: 38}
	}
	// Keep both wings symmetric, even when the song title is empty.
	wing := 4*l.Button + 4*(m.SpaceXS/2) + l.Volume
	l.Transport = min(l.Transport, pane-2*(l.Inset+l.Gap+wing))
	return l
}

type TrackLayout struct{ Row, Cover, Actions, Time, Button float32 }

func (m Metrics) TrackLayout(compact bool) TrackLayout {
	l := TrackLayout{Row: 60, Cover: 40, Actions: 96, Time: 60, Button: 30}
	if compact {
		l.Row, l.Cover = 46, 32
	}
	return l
}

// VinylLayout scales the entire record assembly, including its tonearm, as one unit.
type VinylLayout struct {
	Margin, Gap, Column, Record, ControlsGap, MinimalCover float32
}

func (m Metrics) VinylLayout(width, height float32) VinylLayout {
	l := VinylLayout{Margin: m.SpaceXL, Gap: m.SpaceXL, Column: 388, Record: 352, ControlsGap: m.SpaceSM, MinimalCover: 264}
	if m.NarrowPane(width) || height < 700 {
		l.Margin, l.Gap, l.Column, l.ControlsGap = m.SpaceMD, m.SpaceMD, 336, m.SpaceXS
	}
	l.Record = min(l.Column-m.SpaceMD, l.Record, max(160, height-366))
	l.MinimalCover = min(l.MinimalCover, max(112, height-428))
	return l
}

type LyricStyle struct {
	Size, Gap, Top, Bottom, Right                               float32
	Pending, Inactive, Hover, Translation, SecondaryTranslation Color
}

func (t Tokens) LyricStyle(width, height float32, centered bool, ink Color) LyricStyle {
	m := t.Metrics
	l := LyricStyle{
		Size: m.FontBrand, Gap: m.SpaceMD, Top: 110, Bottom: 160, Right: 44,
		Pending: ink.WithAlpha(.72), Inactive: ink.WithAlpha(.42), Hover: ink.WithAlpha(.78),
		Translation: ink.WithAlpha(.81), SecondaryTranslation: ink.WithAlpha(.40),
	}
	if centered {
		l.Size, l.Gap = m.FontTitle, m.SpaceSM*2
	}
	if height < 680 || m.NarrowPane(width) {
		l.Top, l.Bottom, l.Right, l.Gap = m.SpaceXL, m.SpaceXL*2, m.SpaceLG, m.SpaceSM
		if centered {
			l.Size = m.FontBrand
		} else {
			l.Size = m.FontHeading
		}
	}
	return l
}
