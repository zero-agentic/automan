package ui

import (
	"strconv"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// meterWarn is the share of the window from which the meter is amber.
const meterWarn = 80

// meterGap is the space between the meter's gauge and its share.
const meterGap = 4

// contextMeter is how much of its model's window the conversation (conv,
// else a new one with Ask Automan's model) fills: a gauge and the share,
// or the tokens when the window is not known; the numbers, and what they
// come from, in its tooltip. Before an answer it is 0%, and nothing when
// the window is not known either. bare leaves out the share or the tokens;
// it returns the width they take.
func (a *app) contextMeter(c *mg.Context, conv *operator.Status, bare bool) float32 {
	cfg, cx := a.pilotConfig(), runtime.Context{}
	if conv != nil {
		cfg, cx = conv.Config, conv.Context
	}
	used, window := cx.Tokens, cx.Window
	if window <= 0 {
		window = int64(a.prov.list.Describe(cfg.LLM()).ContextWindow)
	}
	if used <= 0 && window <= 0 {
		return 0
	}
	p := pal(c)
	label, numbers, pct := tokenCount(used), locales.ComposerContextTokens(int(used)), 0
	if window > 0 {
		pct = int(min(100, used*100/window))
		label, numbers = strconv.Itoa(pct)+"%", locales.ComposerContextUsed(int(used), int(window))
	}
	var basis string
	switch {
	case used <= 0:
	case cx.Estimated:
		basis = locales.ComposerContextEstimated()
	default:
		basis = locales.ComposerContextLast()
	}
	title := locales.ComposerContext()
	b := mg.ButtonBase(c.Key("context")).Height(30).Padding(0, 5).Gap(meterGap).Radius(rControl).AlignItems(mg.Center).
		Label(title).Description(numbers).Shrink(0)
	ink := p.ink2
	if b.Hovered() || b.Pressed() {
		b.Background(boxFill(p))
		ink = p.ink
	}
	if pct >= meterWarn {
		ink = p.amber
	}
	fillFade(b).TextColor(ink).Children(func() {
		mg.Icon(c, icGauge).FontSize(iconBody)
		if !bare {
			mg.Text(c, label).FontSize(fsCaption).FontFeatures("tnum").SingleLine()
		}
	})
	mg.TooltipBase(c, b, func(tip mg.Element) {
		t := c.Theme()
		tip.MaxWidth(t.Space(80)).Padding(t.Space(1.5), t.Space(2.5)).Radius(t.Space(1.25)).Gap(2).
			Background(p.ink).TextColor(p.bg).FontSize(fsCaption).Shadow(0, 2, 8, 0, mg.RGBA(0, 0, 0, 0.2))
		tip.AttachTo(b, mg.AnchorTop, mg.AnchorBottom).Margin(0, 0, t.Space(1.5), 0)
		tip.Children(func() {
			mg.Text(c, title).FontWeight(fwSemibold)
			mg.Text(c, numbers).FontFeatures("tnum")
			if basis != "" {
				mg.Text(c, basis).TextColor(p.bg.Alpha(0.65))
			}
		})
	})
	w, _ := c.MeasureText(0, mg.Span{Text: label, Size: fsCaption})
	return w + meterGap
}
