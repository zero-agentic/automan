package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A confirm question (gateway.NeedView.Approval approval.KindConfirm) is a
// conversation's: a file it would change, with the change as a diff, a
// dataset or batch task, or tasks it would start on phones. It shows on the
// conversation's phone, or with All phones when it has none, and takes
// Allow once or Deny.

// confirmNeed reports a confirm question.
func confirmNeed(n gateway.NeedView) bool { return n.Approval == approval.KindConfirm }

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

// tasksView is the tasks a question would start: each phone and its task,
// in a box that scrolls.
func tasksView(c *mg.Context, tasks []approval.PhoneTask) mg.Element {
	p := pal(c)
	return mg.Scroll(c.Key("tasks")).Margin(10, 0, 0, 0).Radius(rControl).Background(p.card).Border(1, p.line).Padding(sp2, sp3).Gap(sp2).
		Label(locales.NeedsTasks()).Children(func() {
		for i, t := range tasks {
			mg.Column(c.Key(i)).Gap(1).Children(func() {
				mg.Text(c, t.Phone).FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.ink).SingleLine()
				mg.Text(c, t.Task).FontSize(fsCaption).LineHeight(1.45).TextColor(p.ink2).Selectable()
			})
		}
	})
}

// confirmControls are a confirm question's change or tasks, and its Deny and
// Allow.
func (a *app) confirmControls(c *mg.Context, n gateway.NeedView, diffH float32) {
	size := func(d mg.Element) {
		if diffH > 0 {
			d.MaxHeight(diffH)
		} else {
			d.Grow(1).MinHeight(60)
		}
	}
	switch {
	case len(n.Tasks) > 0:
		size(tasksView(c, n.Tasks))
	case n.Diff != "":
		size(diffView(c, n.Diff))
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
