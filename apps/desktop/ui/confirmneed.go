package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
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
func diffView(diff string) mg.Element {
	lines := strings.Split(strings.TrimRight(diff, "\n"), "\n")
	if len(lines) > maxDiffLines {
		lines = append(lines[:maxDiffLines], "…")
	}
	return mg.ScrollView().Style(confirmBox, s.Padding(6, 0)).Label(locales.NeedsChange()).Children(func() {
		for _, l := range lines {
			row := mg.Text(l).Style(diffLine).Selectable()
			switch {
			case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "@@"):
				row.Style(s.TextColor(pal.ink3))
			case strings.HasPrefix(l, "+"):
				row.Style(s.Background(pal.green.Alpha(0.12)), s.TextColor(pal.ink))
			case strings.HasPrefix(l, "-"):
				row.Style(s.Background(pal.red.Alpha(0.10)), s.TextColor(pal.ink))
			}
		}
	})
}

var (
	confirmBox = s.Of(s.MarginTop(10), s.Radius(rControl), s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line))
	diffLine   = s.Of(s.Font("monospace"), s.FontSize(fsCaption), s.LineHeight(1.45), s.Padding(0, sp2), s.TextColor(pal.ink2))
)

// tasksView is the tasks a question would start: each phone and its task,
// in a box that scrolls.
func tasksView(tasks []approval.PhoneTask) mg.Element {
	return mg.ScrollView().Style(confirmBox, s.Padding(sp2, sp3), s.Gap(sp2)).Label(locales.NeedsTasks()).Children(func() {
		for _, t := range tasks {
			mg.Column().Style(s.Gap(1)).Children(func() {
				mg.Text(t.Phone).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink), s.SingleLine(true))
				mg.Text(t.Task).Style(caption, s.LineHeight(1.45)).Selectable()
			})
		}
	})
}

// confirmControls are a confirm question's change or tasks, and its Deny
// and Allow. diffH is the most the change is tall; 0 lets it take the
// room left.
func (a *app) confirmControls(n gateway.NeedView, diffH float32) {
	size := func(box mg.Element) {
		if diffH > 0 {
			box.Style(s.MaxHeight(diffH))
		} else {
			box.Style(s.Grow(1), s.MinHeight(60))
		}
	}
	switch {
	case len(n.Tasks) > 0:
		size(tasksView(n.Tasks))
	case n.Diff != "":
		size(diffView(n.Diff))
	}
	answerRow(func() {
		button(locales.NeedsDeny(), btnOpt{}).OnClick(func() { a.decide(n, gateway.Deny, "") })
		button(locales.NeedsAllow(), btnOpt{kind: btnPrimary}).OnClick(func() { a.decide(n, gateway.AllowOnce, "") })
	})
}

// answerRow is a card's two answers, side by side, as wide as each other.
func answerRow(fn func()) {
	mg.Box().Style(answerGrid).Children(fn)
}

var answerGrid = s.Of(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(8), s.MarginTop(12))
