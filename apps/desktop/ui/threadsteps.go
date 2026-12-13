package ui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// A run's steps, as the thread shows them: each step's mark, words and
// second line (stepDisplay), its thinking on a click, and in Developer
// mode the tool call and its result. stepMarks draw the marks, toolCalls
// word the calls.

// stepsShown is how many of a run's last steps show before "earlier".
const stepsShown = 8

// stepEntry is a row of a run's steps: a step on the phone, as it reads,
// or a call that is not the phone's.
type stepEntry struct {
	key  string
	call *operator.Step
	// text, sub and kind are the step's words, its second line and its
	// mark; strong says it is the one the run is on, quotes what it quoted,
	// thinking the model's thinking before it, and before/after its
	// screenshots.
	text, sub     string
	kind          stepKind
	strong        bool
	quotes        []string
	thinking        string
	before, after   string
	deviceID        string
	step            gateway.StepView
	device, col     string
	stepIdx         int
}

func entryKey(e stepEntry) string { return e.key }

// stepEntries are a run's rows, t's steps on the phone and its calls that
// are not the phone's by when they happened, the last stepsShown unless
// all: and how many earlier ones that leaves out.
func (a *app) stepEntries(t gateway.TaskView, calls []operator.Step, all bool, thoughts map[int]string) ([]stepEntry, int) {
	rows := runRows(t.Steps, calls)
	from := 0
	if !all {
		from = max(0, len(rows)-stepsShown)
	}
	out := make([]stepEntry, 0, len(rows)-from)
	for _, r := range rows[from:] {
		if r >= len(t.Steps) {
			c := calls[r-len(t.Steps)]
			out = append(out, stepEntry{key: "c:" + c.At.Format(time.RFC3339Nano), call: &c, text: a.stepText(c)})
			continue
		}
		st := t.Steps[r]
		text, sub, kind := stepDisplay(t, r)
		if st.Tool == gateway.PersonStep {
			kind = stepYou
		}
		out = append(out, stepEntry{key: fmt.Sprintf("s:%d", st.Index), text: text, sub: sub, kind: kind, quotes: st.Quotes,
			thinking: thoughts[st.Index],
			before:   st.Before, after: st.After, deviceID: t.DeviceID, step: st, device: t.DeviceName, col: appColor(nonEmpty(appOf(t), t.Title)), stepIdx: st.Index,
			strong: kind == stepNow || kind == stepYou && r == len(t.Steps)-1 && running(t.State)})
	}
	return out, from
}

// runSteps lists a run's steps (stepEntries), with "N earlier steps" above
// them to show the rest, or says there are none unless more follow. key
// tells the run from others for the thinking its steps open and whether it
// shows all of them (all).
func (a *app) runSteps(rows func() ([]stepEntry, int), key string, all *mg.Set[string], more func() bool) {
	entries := mg.NewMemoFunc(func() []stepEntry { e, _ := rows(); return e }, nil)
	earlier := mg.NewMemo(func() int { _, n := rows(); return n })
	mg.Column().Style(s.Gap(sp1)).Role(mg.RoleList).Children(func() {
		mg.Show(func() bool { return earlier.Get() > 0 }, func() {
			label := func() string { return locales.TasksEarlierSteps(earlier.Get()) }
			mg.ButtonBase().Label(label).Group().Style(earlierButton).OnClick(func() { all.Add(key) }).Children(func() {
				mg.Text(label).Style(caption, s.TextColor(pal.ink3), fade, s.GroupHover(s.TextColor(pal.accentInk)))
			})
		})
		mg.ForStore(entries, entryKey, func(e *mg.Store[stepEntry]) {
			if e.Peek().call != nil {
				a.callRow(e, key, false)
				return
			}
			a.stepRow(e, key)
		})
		mg.Show(func() bool { return len(entries.Get()) == 0 && !more() }, func() {
			mg.Text(locales.ThreadNoSteps()).Style(caption, s.TextColor(pal.ink3))
		})
	})
}

var earlierButton = s.Of(s.Radius(rSmall), s.Padding(2, 0, 2, 22), s.Justify(s.Start))

// runRows are a run's steps in the order they happened: the index of a
// step on the phone, or past len(steps) that of a call.
func runRows(steps []gateway.StepView, calls []operator.Step) []int {
	rows := make([]int, 0, len(steps)+len(calls))
	i, j := 0, 0
	for i < len(steps) || j < len(calls) {
		if j == len(calls) || i < len(steps) && !steps[i].At.After(calls[j].At) {
			rows = append(rows, i)
			i++
		} else {
			rows = append(rows, len(steps)+j)
			j++
		}
	}
	return rows
}

// fileTools are the tools whose subject is a file, which their step names
// by the file's name.
var fileTools = map[string]bool{"read": true, "ls": true, "write": true, "edit": true, "dataset_preview": true, "dataset_import": true,
	"dataset_export": true}

// stepText is a call that is not the phone's, in the app's language.
func (a *app) stepText(st operator.Step) string {
	what := st.Intent
	switch {
	case fileTools[st.Tool] && what != "message" && strings.ContainsAny(what, `/\`):
		what = filepath.Base(what)
	case st.Tool == "subagent":
		if d := a.device(what); d != nil {
			what = d.Info.Name
		}
	}
	return locales.ThreadStep(st.Tool, what)
}

// callRow is a call that is not the phone's: with words, what the model
// wrote before it; its thinking folded; its mark and what it did; and why
// it failed.
func (a *app) callRow(e *mg.Store[stepEntry], key string, words bool) {
	st := *e.Peek().call
	k := key + "/" + st.At.Format(time.RFC3339Nano)
	mg.Column().Style(s.Gap(sp1)).Role(mg.RoleListItem).Children(func() {
		if words && st.Note != "" {
			mg.Text(st.Note).Style(stepWords, s.LineHeight(1.5), s.TextColor(pal.ink), s.Margin(2, 0, 2, 22)).Selectable()
		}
		if st.Thinking != "" {
			thinkingFold(st.Thinking, a.right.previews, k+"/thinking", true)
		}
		failed := st.Status != "done"
		mg.Row().Style(stepLine).Children(func() {
			stepMark(func() {
				if failed {
					mg.Icon(icX).Style(s.FontSize(iconMicro), s.TextColor(pal.red))
				} else {
					stepMarks[stepDone]()
				}
			})
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				mg.Text(e.Select(func(x *stepEntry) string { return x.text })).Style(stepWords).Selectable()
				if failed {
					mg.Text(locales.StepFailedCode(st.Status)).Style(caption, s.TextColor(pal.red))
				}
			})
		})
	})
}

// stepRow is one step: its mark, its words with what it quoted above them
// and its second line under them, and the model's thinking folded under
// it. A step with a screenshot opens it under the step on a click.
func (a *app) stepRow(e *mg.Store[stepEntry], key string) {
	p := e.Peek()
	shotKey := fmt.Sprintf("%s/%d", key, p.stepIdx)
	k := key + "/" + p.key
	kind := e.Select(func(x *stepEntry) stepKind { return x.kind })
	strong := e.Select(func(x *stepEntry) bool { return x.strong })
	sub := e.Select(func(x *stepEntry) string { return x.sub })
	text := e.Select(func(x *stepEntry) string { return x.text })
	thinking := e.Select(func(x *stepEntry) string { return x.thinking })
	quotes := e.SelectFunc(func(x *stepEntry) []string { return x.quotes }, slices.Equal)
	hasShot := e.Select(func(x *stepEntry) bool { return a.hasShots() && (x.before != "" || x.after != "") })
	open := func() bool { return hasShot.Get() && a.right.previews.Has(shotKey) }
	mg.Column().Style(s.Gap(sp2), rowIn).Role(mg.RoleListItem).Children(func() {
		body := func(cam bool) {
			stepMark(func() { mg.DynamicOn(kind.Get, func(k stepKind) { stepMarks[k]() }) })
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				mg.For(quotes, func(q string) string { return q }, func(q string) {
					quoteText(q, fsCaption, 3).Style(s.MarginBottom(2))
				})
				mg.Text(text).Style(stepWords,
					s.When(strong, s.TextColor(pal.ink), s.FontWeight(fwSemibold)),
					s.When(func() bool { return kind.Get() == stepWait }, s.TextColor(pal.amber), s.FontWeight(fwSemibold)))
				mg.Show(func() bool { return sub.Get() != "" }, func() {
					mg.Text(sub).Style(caption, s.TextColor(pal.ink3))
				})
			})
			if cam {
				// Hidden until the row is pointed at, focused or open.
				mg.Icon(icCamera).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3), s.Margin(3, 2, 0, 0), s.NoShrink(true),
					s.Opacity(0), s.GroupHover(s.Opacity(1)), s.When(open, s.Opacity(1)))
			}
		}
		mg.Show(hasShot, func() {
			mg.ButtonBase().Group().Label(func() string { return locales.TasksStepWithShot(text.Get()) }).Expanded(open).
				Style(stepLine, s.Radius(rSmall), s.Justify(s.Start), fade,
					s.Hover(s.Background(pal.bg3)), s.When(open, s.Background(pal.bg3))).
				OnClick(func() { a.right.previews.Toggle(shotKey) }).
				Children(func() { body(true) })
		}, func() {
			mg.Row().Style(stepLine).Children(func() { body(false) })
		})
		mg.Show(func() bool { return thinking.Get() != "" }, func() {
			thinkingFold(thinking, a.right.previews, k+"/thinking", true)
		})
		mg.Show(open, func() {
			x := e.Peek()
			a.shotView(x.deviceID, x.step, 300, locales.ShotLabel(x.device), x.col).Style(s.Margin(0, 0, 4, 22))
		})
	})
}

// stepMarks draw the mark of each kind of step: waiting for the person,
// in progress, the person's own, done.
var stepMarks = map[stepKind]func(){
	stepWait: func() { dot(pal.amberDot, still) },
	stepNow:  func() { dot(pal.green, always) },
	stepYou:  func() { mg.Icon(icPerson).Style(s.FontSize(iconMicro), s.TextColor(pal.accentInk)) },
	stepDone: func() { mg.Icon(icCheck).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3)) },
}

// always is the live of a dot that always pulses.
func always() bool { return true }

// techSteps shows the tool calls behind the steps and their results, in
// Developer mode.
func techSteps(t func() gateway.TaskView) {
	calls := mg.NewMemoFunc(func() []gateway.StepView {
		var out []gateway.StepView
		for _, st := range t().Steps {
			if st.Tool != "" {
				out = append(out, st)
			}
		}
		return out
	}, nil)
	mg.Column().Children(func() {
		mg.For(calls, func(st gateway.StepView) int { return st.Index }, func(st gateway.StepView) {
			mg.Column().Style(s.Padding(sp1, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line)).Children(func() {
				mg.Text(renderCall(st)).Style(techText, s.TextColor(pal.ink2)).Selectable()
				mg.Text(renderResult(st)).Style(techText, s.TextColor(pal.ink3)).Selectable()
			})
		})
		mg.Show(func() bool { return len(calls.Get()) == 0 }, func() {
			mg.Text(locales.TasksNoToolCalls()).Style(caption, s.TextColor(pal.ink3))
		})
	})
}

var techText = s.Of(s.Font("monospace"), s.FontSize(11.5))

// toolCalls word the calls of the tools whose arguments say more in a line
// of their own than as JSON; every other tool shows its name and
// arguments.
var toolCalls = map[string]func(st gateway.StepView) string{
	gateway.PersonStep: func(st gateway.StepView) string {
		var a struct {
			Text string `json:"text"`
			From string `json:"from"`
		}
		if json.Unmarshal([]byte(st.Args), &a) != nil {
			return st.Tool
		}
		who := "person"
		if a.From != "" {
			who = a.From
		}
		return fmt.Sprintf("%s %s: %q", st.Tool, who, a.Text)
	},
}

// renderCall is a step's tool call.
func renderCall(st gateway.StepView) string {
	if f, ok := toolCalls[st.Tool]; ok {
		return f(st)
	}
	if st.Args != "" && st.Args != "{}" {
		return st.Tool + " " + st.Args
	}
	return st.Tool
}

// renderResult is how a step's call went: its status, how long it took,
// and the element it acted on.
func renderResult(st gateway.StepView) string {
	parts := []string{nonEmpty(st.Status, "running")}
	if st.Elapsed > 0 {
		parts = append(parts, fmt.Sprintf("%.1f"+nbsp+"s", st.Elapsed.Seconds()))
	}
	if !st.Target.Empty() {
		parts = append(parts, fmt.Sprintf("target %d,%d %dx%d", st.Target.X, st.Target.Y, st.Target.W, st.Target.H))
	}
	return strings.Join(parts, " · ")
}
