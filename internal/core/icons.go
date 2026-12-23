package core

import "github.com/egoist/mygo/ui"

// Shared Material-style line-icon set. mygo/ui has no icon font, so icons are
// inline SVGs drawn in the current text color (stroke=currentColor). These
// replace the Unicode glyphs (⌂ ★ ◎ ▦ ✦ ♥ ◷ …) the modules used as
// placeholders, so every module shares one icon language like Flutter's
// Material icons.
func mustIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	IconHome     = mustIcon(`<path d="M4 10.5 12 4l8 6.5V19a1 1 0 0 1-1 1h-4v-6H9v6H5a1 1 0 0 1-1-1z"/>`)
	IconStar     = mustIcon(`<path d="m12 3.5 2.6 5.3 5.9.9-4.3 4.1 1 5.9L12 16.9 6.8 19.7l1-5.9L3.5 9.7l5.9-.9z"/>`)
	IconHeart    = mustIcon(`<path d="M12 20s-7-4.4-7-9.3A3.7 3.7 0 0 1 12 7a3.7 3.7 0 0 1 7 3.7C19 15.6 12 20 12 20z"/>`)
	IconExplore  = mustIcon(`<circle cx="12" cy="12" r="9"/><path d="m15.5 8.5-2 5-5 2 2-5z"/>`)
	IconGrid     = mustIcon(`<rect x="4" y="4" width="7" height="7" rx="1.5"/><rect x="13" y="4" width="7" height="7" rx="1.5"/><rect x="4" y="13" width="7" height="7" rx="1.5"/><rect x="13" y="13" width="7" height="7" rx="1.5"/>`)
	IconSettings = mustIcon(`<circle cx="12" cy="12" r="3.2"/><path d="M12 2.5v3M12 18.5v3M2.5 12h3M18.5 12h3M5.3 5.3l2.1 2.1M16.6 16.6l2.1 2.1M18.7 5.3l-2.1 2.1M7.4 16.6l-2.1 2.1"/>`)
	IconSearch   = mustIcon(`<circle cx="11" cy="11" r="6.5"/><path d="m16 16 4.5 4.5"/>`)
	IconRefresh  = mustIcon(`<path d="M20 11a8 8 0 1 0-1.5 6.5"/><path d="M20 5v6h-6"/>`)
	IconHistory  = mustIcon(`<path d="M3.5 12a8.5 8.5 0 1 1 2.6 6.1"/><path d="M3.5 5.5V12H10"/><path d="M12 8v4.5l3 2"/>`)
	IconPlaylist = mustIcon(`<path d="M4 7h11M4 12h11M4 17h7"/><circle cx="18" cy="16.5" r="2.5"/><path d="M20.5 16.5V8l-3 1"/>`)
	IconAccount  = mustIcon(`<circle cx="12" cy="8.5" r="3.7"/><path d="M5 20a7 7 0 0 1 14 0"/>`)
	IconBookmark = mustIcon(`<path d="M7 4h10a1 1 0 0 1 1 1v15l-6-3.5L6 20V5a1 1 0 0 1 1-1z"/>`)
	IconImage    = mustIcon(`<rect x="3.5" y="4.5" width="17" height="15" rx="2"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="m4 17 5-4 4 3 3-2 4 3"/>`)
	IconBook     = mustIcon(`<path d="M3.5 5.5c3-1 6-.5 8.5 1 2.5-1.5 5.5-2 8.5-1v13c-3-1-6-.5-8.5 1-2.5-1.5-5.5-2-8.5-1z"/><path d="M12 6.5v13"/>`)
	IconMusic    = mustIcon(`<path d="M9 18.5V5l10-2v13.5"/><circle cx="6.5" cy="18.5" r="2.5"/><circle cx="16.5" cy="16.5" r="2.5"/>`)
	IconSparkle  = mustIcon(`<path d="m12 4 1.8 6.2L20 12l-6.2 1.8L12 20l-1.8-6.2L4 12l6.2-1.8z"/>`)
	IconChevron  = mustIcon(`<path d="m6 9 6 6 6-6"/>`)
	IconBack     = mustIcon(`<path d="M20 12H5M11 6l-6 6 6 6"/>`)
	IconAdd      = mustIcon(`<path d="M12 5v14M5 12h14"/>`)
	IconTrash    = mustIcon(`<path d="M4 7h16M9 7V5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M6.5 7l1 12a1 1 0 0 0 1 1h7a1 1 0 0 0 1-1l1-12"/>`)
	IconPlay     = mustIcon(`<path d="M8 5.5v13l11-6.5z"/>`)
	IconPause    = mustIcon(`<path d="M8 5v14M16 5v14"/>`)
	IconPrev     = mustIcon(`<path d="M18 6v12L9 12z"/><path d="M6 5v14"/>`)
	IconNext     = mustIcon(`<path d="M6 6v12l9-6z"/><path d="M18 5v14"/>`)
	IconDownload = mustIcon(`<path d="M12 4v10M7.5 10l4.5 4.5L16.5 10"/><path d="M5 19h14"/>`)
	IconCloud    = mustIcon(`<path d="M7 18a4 4 0 0 1-.6-8 5.5 5.5 0 0 1 10.7 1A3.5 3.5 0 0 1 17 18z"/>`)
	IconTag      = mustIcon(`<path d="M4 4h7l9 9-7 7-9-9z"/><circle cx="8" cy="8" r="1.3"/>`)
	IconFolder   = mustIcon(`<path d="M3.5 7a1.5 1.5 0 0 1 1.5-1.5h5l2 2h7A1.5 1.5 0 0 1 20.5 9v9a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 18z"/>`)
	IconCheck    = mustIcon(`<path d="m5 12.5 4.5 4.5L19 7"/>`)
	IconClose    = mustIcon(`<path d="M6 6l12 12M18 6 6 18"/>`)
	IconMore     = mustIcon(`<circle cx="6" cy="12" r="1.4"/><circle cx="12" cy="12" r="1.4"/><circle cx="18" cy="12" r="1.4"/>`)
)
