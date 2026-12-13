// The flow editor's glyphs, drawn on the editor demo's 16-unit grid.

package ui

import mg "github.com/egoist/mygo/ui"

// glyph makes a line icon from SVG path data on a 16-unit box, with the
// editor demo's stroke.
func glyph(body string) *mg.SVG {
	return mg.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	rpaIcAI     = glyph(`<path d="M8 2l1.4 4.6L14 8l-4.6 1.4L8 14l-1.4-4.6L2 8l4.6-1.4z"/>`)
	rpaIcHand   = glyph(`<path d="M5.5 8V3.8a1 1 0 012 0V7.5m0-.5V2.8a1 1 0 012 0V7.5m0-3.2a1 1 0 012 0V9.5c0 2.5-1.8 4.5-4.2 4.5-1.6 0-2.6-.6-3.5-1.8L2.3 9.8a1 1 0 011.5-1.3L5.5 10"/>`)
	rpaIcBatch  = glyph(`<path d="M6 4h7.5M6 8h7.5M6 12h7.5"/><path d="M2.6 4h.8M2.6 8h.8M2.6 12h.8"/>`)
	rpaIcAction = glyph(`<path d="M9 2L4 9h4l-1 5 5-7H8z"/>`)
	rpaIcClock  = glyph(`<circle cx="8" cy="8" r="6"/><path d="M8 4.8V8l2.2 1.4"/>`)
	rpaIcShield = glyph(`<path d="M8 1.8l5 2v4.1c0 3-2.2 5.2-5 6.3-2.8-1.1-5-3.3-5-6.3V3.8z"/>`)
	rpaIcApp    = glyph(`<rect x="2.5" y="2.5" width="11" height="11" rx="3"/><path d="M6.3 5.6L10.5 8l-4.2 2.4z"/>`)
	rpaIcPower  = glyph(`<path d="M8 2v5.5M4.8 4.2a5 5 0 106.4 0"/>`)
	rpaIcEraser = glyph(`<path d="M6 13.5h7.5M3 10.5l6-6.5 4 4-5.5 5.5H5z"/>`)
	rpaIcTrash  = glyph(`<path d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5"/>`)
	rpaIcTap    = glyph(`<path d="M6.5 9.5V4a1.2 1.2 0 012.4 0v4l3 .8c.8.2 1.2 1 1 1.8l-.8 3H7.4L4.6 10.7a1.1 1.1 0 011.6-1.4z"/>`)
	rpaIcHold   = glyph(`<path d="M6.5 9.5V4a1.2 1.2 0 012.4 0v4l3 .8c.8.2 1.2 1 1 1.8l-.8 3H7.4L4.6 10.7a1.1 1.1 0 011.6-1.4z"/><circle cx="7.7" cy="3.6" r="2.6" stroke-dasharray="1.6 1.4"/>`)
	rpaIcSwipe  = glyph(`<path d="M8 13V3M4.5 6.5L8 3l3.5 3.5"/>`)
	rpaIcScroll = glyph(`<path d="M8 2.5v8M5 7.5l3 3 3-3M4 13.5h8"/>`)
	rpaIcPinch  = glyph(`<path d="M3 3l3.5 3.5M13 13l-3.5-3.5M3 3h3M3 3v3M13 13h-3M13 13v-3"/>`)
	rpaIcType   = glyph(`<rect x="1.8" y="4" width="12.4" height="8" rx="1.6"/><path d="M4.5 8h.01M7 8h.01M9.5 8h.01M5 10h6"/>`)
	rpaIcKey    = glyph(`<rect x="2" y="3.5" width="12" height="9" rx="2"/><path d="M9 6.5L7 8l2 1.5"/>`)
	rpaIcWait   = glyph(`<path d="M4 2h8M4 14h8M5 2c0 3 3 4 3 6s-3 3-3 6M11 2c0 3-3 4-3 6s3 3 3 6"/>`)
	rpaIcGone   = glyph(`<path d="M2 8s2.2-4.5 6-4.5S14 8 14 8s-2.2 4.5-6 4.5S2 8 2 8z"/><path d="M3 13L13 3"/>`)
	rpaIcEye    = glyph(`<path d="M2 8s2.2-4.5 6-4.5S14 8 14 8s-2.2 4.5-6 4.5S2 8 2 8z"/><circle cx="8" cy="8" r="1.8"/>`)
	rpaIcFg     = glyph(`<rect x="3" y="1.8" width="10" height="12.4" rx="2"/><path d="M6 5h4"/>`)
	rpaIcToggle = glyph(`<rect x="1.8" y="4.5" width="12.4" height="7" rx="3.5"/><circle cx="10.7" cy="8" r="1.8"/>`)
	rpaIcVision = glyph(`<path d="M2 5V3.5A1.5 1.5 0 013.5 2H5M11 2h1.5A1.5 1.5 0 0114 3.5V5M14 11v1.5a1.5 1.5 0 01-1.5 1.5H11M5 14H3.5A1.5 1.5 0 012 12.5V11"/><circle cx="8" cy="8" r="2.2"/>`)
	rpaIcPkg    = glyph(`<path d="M8 1.8l5.5 3v6.4L8 14.2l-5.5-3V4.8z"/><path d="M2.5 4.8L8 8l5.5-3.2M8 8v6.2"/>`)
	rpaIcUSB    = glyph(`<path d="M8 14V3M5.5 5.5L8 3l2.5 2.5M8 10.5L5 8.5V7M8 9l3-1.5V6"/>`)
	rpaIcBroom  = glyph(`<path d="M10.5 2l-3 6M4 9.5h7l1 4.5H3z"/>`)
	rpaIcPlus   = glyph(`<path d="M8 3v10M3 8h10"/>`)
	rpaIcX      = glyph(`<path d="M4 4l8 8M12 4l-8 8"/>`)
	rpaIcBack   = glyph(`<path d="M10 3.5L5.5 8l4.5 4.5"/>`)
	rpaIcDown   = glyph(`<path d="M4 6l4 4 4-4"/>`)
	rpaIcUp     = glyph(`<path d="M4 10l4-4 4 4"/>`)
	rpaIcRight  = glyph(`<path d="M6 4l4 4-4 4"/>`)
	rpaIcPlay   = glyph(`<path d="M5 3.3v9.4L12.5 8z" fill="currentColor" stroke="none"/>`)
	rpaIcFlask  = glyph(`<path d="M6 2h4M6.5 2v4.3L3 12.8a.9.9 0 00.8 1.2h8.4a.9.9 0 00.8-1.2L9.5 6.3V2"/>`)
	rpaIcBrace  = glyph(`<path d="M5.5 2.5c-1.5 0-2 .7-2 2v1.6c0 .9-.5 1.4-1.3 1.9.8.5 1.3 1 1.3 1.9v1.6c0 1.3.5 2 2 2M10.5 2.5c1.5 0 2 .7 2 2v1.6c0 .9.5 1.4 1.3 1.9-.8.5-1.3 1-1.3 1.9v1.6c0 1.3-.5 2-2 2"/>`)
	rpaIcUndo   = glyph(`<path d="M5.5 3.5L2.5 6.5l3 3"/><path d="M2.5 6.5H10a3.5 3.5 0 010 7H7"/>`)
	rpaIcRedo   = glyph(`<path d="M10.5 3.5l3 3-3 3"/><path d="M13.5 6.5H6a3.5 3.5 0 000 7h3"/>`)
	rpaIcSearch = glyph(`<circle cx="7" cy="7" r="4.5"/><path d="M10.5 10.5L14 14"/>`)
	rpaIcCopy   = glyph(`<rect x="5" y="5" width="8.5" height="8.5" rx="1.5"/><path d="M3 10.5V3.5a1 1 0 011-1h6.5"/>`)
	rpaIcFold   = glyph(`<path d="M5 6l3-3 3 3M5 10l3 3 3-3"/>`)
	rpaIcLock   = glyph(`<rect x="3.5" y="7" width="9" height="6.5" rx="1.5"/><path d="M5.5 7V5a2.5 2.5 0 015 0v2"/>`)
	rpaIcData   = glyph(`<rect x="2.5" y="2.5" width="11" height="11" rx="2"/><path d="M2.5 6.5h11M6.5 6.5v7"/>`)
	rpaIcOut    = glyph(`<path d="M8 10V2.5M5 5.5l3-3 3 3M3 10v2.5a1 1 0 001 1h8a1 1 0 001-1V10"/>`)
	rpaIcRetry  = glyph(`<path d="M13 8a5 5 0 11-1.5-3.5M13 2.5v3h-3"/>`)
	rpaIcMore   = glyph(`<circle cx="3.5" cy="8" r=".9" fill="currentColor"/><circle cx="8" cy="8" r=".9" fill="currentColor"/><circle cx="12.5" cy="8" r=".9" fill="currentColor"/>`)
)
