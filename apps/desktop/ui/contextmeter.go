package ui

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// meterWarn is the share of the window from which the meter is amber.
const meterWarn = 80

// meterGap is the space between the meter's gauge and its share.
const meterGap = 4

// meterRead is what the meter shows: its label, the share of the window
// used, the numbers and what they come from; none while there is nothing
// to show.
type meterRead struct {
	none           bool
	label, numbers string
	basis          string
	pct            int
}

// meterOf is the meter of a conversation's window (cx) on a model whose
// window is window, when the conversation does not know it.
func meterOf(cx runtime.Context, window int64) meterRead {
	used := cx.Tokens
	if cx.Window > 0 {
		window = cx.Window
	}
	if used <= 0 && window <= 0 {
		return meterRead{none: true}
	}
	m := meterRead{label: tokenCount(used), numbers: locales.ComposerContextTokens(int(used))}
	if window > 0 {
		m.pct = int(min(100, used*100/window))
		m.label, m.numbers = strconv.Itoa(m.pct)+"%", locales.ComposerContextUsed(int(used), int(window))
	}
	switch {
	case used <= 0:
	case cx.Estimated:
		m.basis = locales.ComposerContextEstimated()
	default:
		m.basis = locales.ComposerContextLast()
	}
	return m
}

// contextMeter is how much of its model's window the conversation (conv,
// else a new one with Ask Automan's model) fills: a gauge and the share,
// or the tokens when the window is not known; the numbers, and what they
// come from, in its tooltip, which a click keeps open. Before an answer it
// is 0%, and nothing when the window is not known either.
func (a *app) contextMeter(conv *mg.Memo[*operator.Status], open *mg.Signal[bool]) {
	m := mg.NewMemo(func() meterRead {
		cfg, cx := a.askConfig(), runtime.Context{}
		if c := conv.Get(); c != nil {
			cfg, cx = c.Config, c.Context
		}
		return meterOf(cx, int64(a.prov.list.Get().Describe(cfg.LLM()).ContextWindow))
	})
	mg.Show(func() bool { return !m.Get().none }, func() {
		warn := func() bool { return m.Get().pct >= meterWarn }
		b := mg.ButtonBase().Label(locales.ComposerContext()).Description(func() string {
			if open.Get() { // the tooltip describes it while closed
				return m.Get().numbers
			}
			return ""
		}).
			Style(meterBtn, s.When(open, toolOn), s.When(warn, s.TextColor(pal.amber))).
			OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			mg.Icon(icGauge).Style(s.FontSize(iconBody))
			mg.Text(func() string { return m.Get().label }).Style(s.FontSize(fsCaption), s.FontFeatures("tnum"), s.SingleLine(true))
		})
		details := func(tip mg.Element) {
			tip.Style(meterTip).Children(func() {
				mg.Text(locales.ComposerContext()).Style(s.FontWeight(fwSemibold))
				mg.Text(func() string { return m.Get().numbers }).Style(s.FontFeatures("tnum"))
				mg.Show(func() bool { return m.Get().basis != "" }, func() {
					mg.Text(func() string { return m.Get().basis }).Style(s.TextColor(pal.bg.Alpha(0.65)))
				})
			})
		}
		mg.Show(open, func() {}, func() {
			mg.TooltipBase(b, func() string { return m.Get().numbers }, details)
		})
		mg.PopoverBase(b, open, details, mg.Placement{Side: mg.SideTop, Offset: 6})
	})
}

var (
	meterBtn = s.Of(s.Height(30), s.Padding(0, 5), s.Gap(meterGap), s.Radius(rControl), s.Align(s.Center), s.NoShrink(true),
		s.TextColor(pal.ink2), fade, s.Hover(s.Background(boxFill), s.TextColor(pal.ink)))
	meterTip = s.Of(s.MaxWidth(320), s.Padding(6, 10), s.Radius(5), s.Gap(2), s.Background(pal.ink), s.TextColor(pal.bg),
		s.FontSize(fsCaption), s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: s.RGBA(0, 0, 0, 0.2)}))
)
