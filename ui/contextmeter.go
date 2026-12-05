package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// meterWarn is the share of the window from which the meter is amber.
const meterWarn = 80

// contextMeter is how much of its model's window the conversation fills,
// as the last answer told it, or about as much after a summary: a ring, or
// the tokens when the window is not known; the numbers in its tooltip.
// Nothing before an answer told it.
func contextMeter(c *mg.Context, conv *operator.Status) {
	if conv == nil || conv.Context.Tokens <= 0 {
		return
	}
	p := pal(c)
	used, window, about := conv.Context.Tokens, conv.Context.Window, conv.Context.Estimated
	tip, pct := locales.ComposerContextTokens(int(used)), 0
	if about {
		tip = locales.ComposerContextTokensAbout(int(used))
	}
	if window > 0 {
		pct = int(min(100, used*100/window))
		tip = locales.ComposerContext(pct, int(used), int(window))
		if about {
			tip = locales.ComposerContextAbout(pct, int(used), int(window))
		}
	}
	ink := p.ink2
	if pct >= meterWarn {
		ink = p.amber
	}
	mg.Row(c.Key("context")).Height(30).Padding(0, sp1).AlignItems(mg.Center).Shrink(0).Label(tip).Tooltip(tip).Role(mg.RoleStatus).
		Children(func() {
			if window > 0 {
				meterRing(c, float32(pct)/100, ink)
				return
			}
			mg.Text(c, tokenCount(used)).FontSize(fsCaption).TextColor(ink).FontFeatures("tnum").SingleLine()
		})
}

// meterRing is a circle 16 points wide filled clockwise from the top to frac.
func meterRing(c *mg.Context, frac float32, col mg.Color) {
	b := mg.Box(c).Size(iconBody, iconBody).Shrink(0)
	b.Draw(func(pt *mg.Painter, r mg.Rect) {
		cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, float32(6.5)
		var track mg.Path
		track.Circle(cx, cy, rad)
		pt.StrokePath(&track, 2, col.Alpha(0.25))
		if frac <= 0 {
			return
		}
		// A circle from the top, as Circle draws one from the right.
		const k = 0.5522847498
		var arc mg.Path
		arc.MoveTo(cx, cy-rad)
		arc.CubeTo(cx+rad*k, cy-rad, cx+rad, cy-rad*k, cx+rad, cy)
		arc.CubeTo(cx+rad, cy+rad*k, cx+rad*k, cy+rad, cx, cy+rad)
		arc.CubeTo(cx-rad*k, cy+rad, cx-rad, cy+rad*k, cx-rad, cy)
		arc.CubeTo(cx-rad, cy-rad*k, cx-rad*k, cy-rad, cx, cy-rad)
		pt.StrokePath(arc.Trim(0, frac), 2, col)
	})
}
