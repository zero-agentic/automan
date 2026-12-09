package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A question of the desk's (gateway.NeedView.Approval approval.KindDesk)
// is about no phone: a file it would change, with the change as a diff, or
// a dataset or batch task. It takes Allow once or Deny.

// deskNeed reports a question of the desk's.
func deskNeed(n gateway.NeedView) bool { return n.Approval == approval.KindDesk }

// maxDiffLines is how many lines of a change a card shows.
const maxDiffLines = 400

// diffView is a change as a unified diff: added lines green, removed ones
// red, the hunks' heads dimmed, in a box that scrolls.
func diffView(c *mg.Context, diff string) mg.Element {
	p := pal(c)
	lines := strings.Split(strings.TrimRight(diff, "\n"), "\n")
	if len(lines) > maxDiffLines {
		lines = append(lines[:maxDiffLines], "…")
	}
	added, removed := p.green.Alpha(0.12), p.red.Alpha(0.10)
	return mg.Scroll(c.Key("diff")).Margin(10, 0, 0, 0).Radius(rControl).Background(p.card).Border(1, p.line).Padding(6, 0).
		Label(locales.NeedsChange()).Children(func() {
		for i, l := range lines {
			row := mg.Text(c.Key(i), l).Font("monospace").FontSize(fsCaption).LineHeight(1.45).Padding(0, sp2).TextColor(p.ink2).Selectable()
			switch {
			case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "@@"):
				row.TextColor(p.ink3)
			case strings.HasPrefix(l, "+"):
				row.Background(added).TextColor(p.ink)
			case strings.HasPrefix(l, "-"):
				row.Background(removed).TextColor(p.ink)
			}
		}
	})
}

// deskControls are a desk question's change and its Deny and Allow.
func (a *app) deskControls(c *mg.Context, n gateway.NeedView, diffH float32) {
	if n.Diff != "" {
		d := diffView(c, n.Diff)
		if diffH > 0 {
			d.MaxHeight(diffH)
		} else {
			d.Grow(1).MinHeight(60)
		}
	}
	mg.Grid(c).Columns(2).Gap(8).Margin(12, 0, 0, 0).Children(func() {
		if button(c, locales.NeedsDeny(), btnOpt{}).Clicked() {
			a.decide(n, gateway.Deny, "")
		}
		if button(c, locales.NeedsAllow(), btnOpt{kind: btnPrimary}).Clicked() {
			a.decide(n, gateway.AllowOnce, "")
		}
	})
}
