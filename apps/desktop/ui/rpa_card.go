// The flow card a conversation shows for a proposed RPA run.

package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaContractView renders a compact contract summary for a guided
// flow: ordered main steps, mandatory teardown steps, and active
// gateway guardrails (allowed apps, denied/ask buttons, no blind tap,
// popup guards, USB-only).
func rpaContractView(flow *spec.Flow) {
	if flow == nil {
		return
	}
	mg.Column().Style(s.Padding(sp2, sp3), s.Radius(rControl), s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line), s.Gap(sp1)).Children(func() {
		const maxShown = 6
		for i, st := range flow.Steps {
			if i >= maxShown {
				mg.Text(fmt.Sprintf("+%d more steps", len(flow.Steps)-maxShown)).Style(caption, s.TextColor(pal.ink3))
				break
			}
			line := fmt.Sprintf("%d. %s", i+1, st.Label())
			tag := string(st.Kind)
			if st.Sensitive {
				tag += " · sensitive"
			}
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(line).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				mg.Text(tag).Style(caption, s.TextColor(pal.ink3), s.NoShrink(true))
			})
		}
		if len(flow.Teardown) > 0 {
			names := make([]string, 0, len(flow.Teardown))
			for _, st := range flow.Teardown {
				names = append(names, st.Label())
			}
			mg.Text(locales.JobsFlowTeardown()+": "+strings.Join(names, " → ")).Style(caption, s.TextColor(pal.ink3), s.MaxLines(2))
		}
		if guards := rpaGuardSummary(flow); guards != "" {
			mg.Text(guards).Style(caption, s.TextColor(pal.amber), s.MaxLines(2))
		}
	})
}

// rpaGuardSummary formats the active gateway guardrails of flow into one
// concise summary line.
func rpaGuardSummary(flow *spec.Flow) string {
	if flow == nil {
		return ""
	}
	var apps, deny, ask []string
	seenApp, seenDeny, seenAsk := map[string]bool{}, map[string]bool{}, map[string]bool{}
	blindTap := flow.Guards.DenyBlindTap
	add := func(dst *[]string, seen map[string]bool, items []string) {
		for _, v := range items {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			k := strings.ToLower(v)
			if !seen[k] {
				seen[k] = true
				*dst = append(*dst, v)
			}
		}
	}
	collect := func(g spec.Guard) {
		add(&apps, seenApp, g.Apps)
		add(&deny, seenDeny, g.DenyLabels)
		add(&ask, seenAsk, g.AskLabels)
		if g.DenyBlindTap {
			blindTap = true
		}
	}
	collect(flow.Guards)
	for _, st := range flow.Steps {
		collect(st.Guards)
	}
	for _, st := range flow.Teardown {
		collect(st.Guards)
	}

	var parts []string
	if strings.EqualFold(strings.TrimSpace(flow.Transport), "usb_only") {
		parts = append(parts, "USB only")
	}
	if blindTap {
		parts = append(parts, "no blind tap")
	}
	if len(deny) > 0 {
		parts = append(parts, "deny: "+strings.Join(deny, ", "))
	}
	if len(ask) > 0 {
		parts = append(parts, "ask: "+strings.Join(ask, ", "))
	}
	if len(apps) > 0 {
		parts = append(parts, "apps: "+strings.Join(apps, ", "))
	}
	if len(flow.Popups) > 0 {
		parts = append(parts, fmt.Sprintf("%d popup guards", len(flow.Popups)))
	}
	return strings.Join(parts, " · ")
}
