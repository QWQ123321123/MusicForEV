package ui

import mygoui "github.com/egoist/mygo/ui"

func strokeSVG(inner string) *mygoui.SVG {
	const head = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">`
	return mygoui.MustParseSVG([]byte(head + inner + `</svg>`))
}

func fillSVG(inner string) *mygoui.SVG {
	const head = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="currentColor">`
	return mygoui.MustParseSVG([]byte(head + inner + `</svg>`))
}

// Monochrome vector icons parsed once at package initialization and tinted via ui.Icon / TextColor.
var (
	iconSearch      = strokeSVG(`<circle cx="11" cy="11" r="7"/><line x1="20" y1="20" x2="16.2" y2="16.2"/>`)
	iconHome        = strokeSVG(`<path d="M3 10.5L12 3l9 7.5"/><path d="M5.5 9.5V20a1 1 0 0 0 1 1h11a1 1 0 0 0 1-1V9.5"/><path d="M9.5 21v-6a1 1 0 0 1 1-1h3a1 1 0 0 1 1 1v6"/>`)
	iconCompass     = strokeSVG(`<circle cx="12" cy="12" r="9"/><polygon points="15.8 8.2 14.1 14.1 8.2 15.8 9.9 9.9 15.8 8.2"/>`)
	iconMusic       = strokeSVG(`<path d="M9 18V6l11-2v12"/><circle cx="6.5" cy="18" r="2.5"/><circle cx="17.5" cy="16" r="2.5"/>`)
	iconDisc        = strokeSVG(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.6"/>`)
	iconUser        = strokeSVG(`<circle cx="12" cy="8" r="4"/><path d="M4.5 20.5a7.5 7.5 0 0 1 15 0"/>`)
	iconHeart       = strokeSVG(`<path d="M12 20.2s-7.5-4.7-9.3-8.9C1.1 7.6 3.5 4 7.2 4c2.1 0 3.7 1.1 4.8 2.6C13.1 5.1 14.7 4 16.8 4c3.7 0 6.1 3.6 4.5 7.3-1.8 4.2-9.3 8.9-9.3 8.9z"/>`)
	iconHeartFilled = fillSVG(`<path d="M12 20.8s-7.7-4.8-9.5-9.1C.8 7.8 3.3 4 7.2 4c2.1 0 3.7 1.1 4.8 2.6C13.1 5.1 14.7 4 16.8 4c3.9 0 6.4 3.8 4.7 7.7-1.8 4.3-9.5 9.1-9.5 9.1z"/>`)
	iconTag         = strokeSVG(`<path d="M20.2 13.2l-7 7a2 2 0 0 1-2.8 0L3 12.8V3h9.8l7.4 7.4a2 2 0 0 1 0 2.8z"/><circle cx="7.8" cy="7.8" r="1.3" fill="currentColor" stroke="none"/>`)
	iconStats       = strokeSVG(`<line x1="6" y1="19" x2="6" y2="12"/><line x1="12" y1="19" x2="12" y2="5"/><line x1="18" y1="19" x2="18" y2="9"/>`)
	iconSparkles    = strokeSVG(`<path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3z"/><path d="M19 16l.8 2.2L22 19l-2.2.8L19 22l-.8-2.2L16 19l2.2-.8L19 16z"/>`)
	iconPlaylist    = strokeSVG(`<line x1="4" y1="6" x2="17" y2="6"/><line x1="4" y1="12" x2="14" y2="12"/><line x1="4" y1="18" x2="11" y2="18"/><path d="M17 18V11l4-1v7"/><circle cx="15.5" cy="18" r="1.7"/>`)
	iconPuzzle      = strokeSVG(`<path d="M9.5 4a2 2 0 1 1 4 0h3.5a1 1 0 0 1 1 1v3.5a2 2 0 1 1 0 4V16a1 1 0 0 1-1 1h-3.5a2 2 0 1 0-4 0H6a1 1 0 0 1-1-1v-3.5a2 2 0 1 0 0-4V5a1 1 0 0 1 1-1h3.5z"/>`)
	iconSettings    = strokeSVG(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.08a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51h.08a1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.08a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>`)

	iconChevronDown  = strokeSVG(`<polyline points="6 9 12 15 18 9"/>`)
	iconChevronRight = strokeSVG(`<polyline points="9 6 15 12 9 18"/>`)
	iconPlus         = strokeSVG(`<line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/>`)
	iconFolder       = strokeSVG(`<path d="M3 7a2 2 0 0 1 2-2h4.2l2 2.4H19a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7z"/>`)

	iconPlay    = fillSVG(`<path d="M7.2 4.8c0-.9.98-1.45 1.75-.98l11.2 6.8c.73.45.73 1.51 0 1.96l-11.2 6.8c-.77.47-1.75-.08-1.75-.98V4.8z"/>`)
	iconPause   = fillSVG(`<rect x="6" y="4.5" width="4.4" height="15" rx="1.4"/><rect x="13.6" y="4.5" width="4.4" height="15" rx="1.4"/>`)
	iconPrev    = fillSVG(`<path d="M11.6 11.15l7.4-5.1c.72-.5 1.7.02 1.7.9v10.1c0 .88-.98 1.4-1.7.9l-7.4-5.1a1.03 1.03 0 0 1 0-1.7z"/><path d="M3.7 11.15l7.4-5.1c.72-.5 1.7.02 1.7.9v10.1c0 .88-.98 1.4-1.7.9l-7.4-5.1a1.03 1.03 0 0 1 0-1.7z"/>`)
	iconNext    = fillSVG(`<path d="M12.4 11.15l-7.4-5.1c-.72-.5-1.7.02-1.7.9v10.1c0 .88.98 1.4 1.7.9l7.4-5.1a1.03 1.03 0 0 0 0-1.7z"/><path d="M20.3 11.15l-7.4-5.1c-.72-.5-1.7.02-1.7.9v10.1c0 .88.98 1.4 1.7.9l7.4-5.1a1.03 1.03 0 0 0 0-1.7z"/>`)
	iconShuffle = strokeSVG(`<polyline points="16 3 21 3 21 8"/><line x1="4" y1="20" x2="21" y2="3"/><polyline points="21 16 21 21 16 21"/><line x1="15" y1="15" x2="21" y2="21"/><line x1="4" y1="4" x2="9" y2="9"/>`)
	iconRepeat  = strokeSVG(`<polyline points="17 2 21 6 17 10"/><path d="M3 11V9a4 4 0 0 1 4-4h14"/><polyline points="7 22 3 18 7 14"/><path d="M21 13v2a4 4 0 0 1-4 4H3"/>`)
	iconRepeat1 = strokeSVG(`<polyline points="17 2 21 6 17 10"/><path d="M3 11V9a4 4 0 0 1 4-4h14"/><polyline points="7 22 3 18 7 14"/><path d="M21 13v2a4 4 0 0 1-4 4H3"/><path d="M11 10h1v4"/>`)

	iconLyrics     = strokeSVG(`<path d="M4 5.5A2.5 2.5 0 0 1 6.5 3h11A2.5 2.5 0 0 1 20 5.5v9A2.5 2.5 0 0 1 17.5 17H9l-4.2 3.4A.5.5 0 0 1 4 20V5.5z"/><line x1="8" y1="8.2" x2="16" y2="8.2"/><line x1="8" y1="12" x2="13.5" y2="12"/>`)
	iconQueue      = strokeSVG(`<line x1="4" y1="6.5" x2="20" y2="6.5"/><line x1="4" y1="12" x2="14" y2="12"/><line x1="4" y1="17.5" x2="12" y2="17.5"/><polygon points="16.5 12 21 14.8 16.5 17.6 16.5 12" fill="currentColor" stroke="none"/>`)
	iconVolume     = strokeSVG(`<polygon points="4 9.5 8.5 9.5 13.5 5.2 13.5 18.8 8.5 14.5 4 14.5 4 9.5"/><path d="M17 8.8a4.6 4.6 0 0 1 0 6.4"/><path d="M19.8 6a8.6 8.6 0 0 1 0 12"/>`)
	iconVolumeMute = strokeSVG(`<polygon points="4 9.5 8.5 9.5 13.5 5.2 13.5 18.8 8.5 14.5 4 14.5 4 9.5"/><line x1="17" y1="9.2" x2="21.5" y2="14.8"/><line x1="21.5" y1="9.2" x2="17" y2="14.8"/>`)
	iconLoader     = strokeSVG(`<path d="M12 3a9 9 0 1 0 9 9"/>`)

	iconMaximize    = strokeSVG(`<polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/>`)
	iconMinimize    = strokeSVG(`<polyline points="4 14 10 14 10 20"/><polyline points="20 10 14 10 14 4"/><line x1="14" y1="10" x2="21" y2="3"/><line x1="3" y1="21" x2="10" y2="14"/>`)
	iconLock        = strokeSVG(`<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>`)
	iconUnlock      = strokeSVG(`<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 7.6-1.7"/>`)
	iconFloatLyrics = strokeSVG(`<rect x="3" y="5" width="18" height="14" rx="2.5"/><line x1="7" y1="10" x2="17" y2="10"/><line x1="9" y1="14" x2="15" y2="14"/>`)
	iconCommand     = strokeSVG(`<path d="M18 3a3 3 0 0 0-3 3v12a3 3 0 0 0 3 3 3 3 0 0 0 3-3 3 3 0 0 0-3-3H6a3 3 0 0 0-3 3 3 3 0 0 0 3 3 3 3 0 0 0 3-3V6a3 3 0 0 0-3-3 3 3 0 0 0-3 3 3 3 0 0 0 3 3h12a3 3 0 0 0 3-3 3 3 0 0 0-3-3z"/>`)
	iconClose       = strokeSVG(`<line x1="6" y1="6" x2="18" y2="18"/><line x1="18" y1="6" x2="6" y2="18"/>`)
	iconGrip        = fillSVG(`<circle cx="9" cy="7" r="1.4"/><circle cx="15" cy="7" r="1.4"/><circle cx="9" cy="12" r="1.4"/><circle cx="15" cy="12" r="1.4"/><circle cx="9" cy="17" r="1.4"/><circle cx="15" cy="17" r="1.4"/>`)
)

func allUIIcons() []*mygoui.SVG {
	return []*mygoui.SVG{
		iconSearch, iconHome, iconCompass, iconMusic, iconDisc, iconUser,
		iconHeart, iconHeartFilled, iconTag, iconStats, iconSparkles, iconPlaylist, iconPuzzle,
		iconSettings, iconChevronDown, iconChevronRight, iconPlus, iconFolder,
		iconPlay, iconPause, iconPrev, iconNext, iconShuffle, iconRepeat,
		iconRepeat1, iconLyrics, iconQueue, iconVolume, iconVolumeMute, iconLoader,
		iconMaximize, iconMinimize, iconLock, iconUnlock, iconFloatLyrics, iconCommand, iconClose, iconGrip,
	}
}
