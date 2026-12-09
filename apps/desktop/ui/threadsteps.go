package ui

import (
	"encoding/json"
	"fmt"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A run's steps, as the thread shows them: each step's mark, words and
// second line (stepDisplay), its screenshot on a click, and in Developer
// mode the tool call and its result. Each kind of step has its own
// renderer: stepMarks draw the marks, toolCalls word the calls.

// stepsShown is how many of a run's last steps show before "earlier".
const stepsShown = 8

// runSteps lists t's steps, the last stepsShown unless all is set, with
// "N earlier steps" above them to show the rest (all), or says there are
// none unless more follow. Each step's thinking (thoughts, by its index)
// folds under it. key tells the run from others for the screenshots and
// thinking its steps open.
func (a *app) runSteps(c *mg.Context, t gateway.TaskView, key string, all *bool, more bool, thoughts map[int]string) {
	p := pal(c)
	from := 0
	if !*all {
		from = max(0, len(t.Steps)-stepsShown)
	}
	mg.Column(c).Gap(sp1).Role(mg.RoleList).Children(func() {
		if from > 0 {
			more := mg.ButtonBase(c.Key("earlier")).Radius(rSmall).Padding(2, 0, 2, 22).Justify(mg.Start).Label(locales.TasksEarlierSteps(from))
			col := p.ink3
			if more.Hovered() {
				col = p.accentInk
			}
			if more.Clicked() {
				*all = true
			}
			more.Children(func() { mg.Text(c, locales.TasksEarlierSteps(from)).FontSize(fsCaption).TextColor(col) })
		}
		for i := from; i < len(t.Steps); i++ {
			a.stepRow(c.Key(t.Steps[i].Index), t, i, key, thoughts[t.Steps[i].Index])
		}
		if len(t.Steps) == 0 && !more {
			mg.Text(c, locales.ThreadNoSteps()).FontSize(fsCaption).TextColor(p.ink3)
		}
	})
}

// stepRow is one step: its mark, its words with what it quoted above them
// and its second line under them, and the model's thinking folded under
// it. A step with a screenshot opens it under the step on a click.
func (a *app) stepRow(c *mg.Context, t gateway.TaskView, i int, key, thinking string) {
	p := pal(c)
	s := t.Steps[i]
	text, sub, kind := stepDisplay(t, i)
	if s.Tool == gateway.PersonStep {
		kind = stepYou
	}
	shotKey := fmt.Sprintf("%s/%d", key, s.Index)
	shot := a.hasShot(s)
	open := shot && a.previews[shotKey]
	mg.Column(c).Gap(sp2).Role(mg.RoleListItem).Transition(rowIn()).Children(func() {
		var row mg.Element
		if shot {
			row = mg.ButtonBase(c).Radius(rSmall).Gap(sp2).AlignItems(mg.Start).Justify(mg.Start).
				Label(locales.TasksStepWithShot(text)).Expanded(open)
			if row.Hovered() || open {
				row.Background(p.bg3)
			}
			if row.Clicked() {
				a.previews[shotKey] = !open
			}
		} else {
			row = mg.Row(c).Gap(sp2).AlignItems(mg.Start)
		}
		row.Padding(2, 0).Children(func() {
			mg.Box(c).Size(14, 18).Shrink(0).Center().Children(func() { stepMarks[kind](c) })
			mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				for _, q := range s.Quotes {
					quoteText(c, q, fsCaption, 3).Margin(0, 0, 2, 0)
				}
				tx := mg.Text(c, text).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2)
				switch {
				case kind == stepWait:
					tx.TextColor(p.amber).FontWeight(fwSemibold)
				case kind == stepNow, kind == stepYou && i == len(t.Steps)-1 && running(t.State):
					tx.TextColor(p.ink).FontWeight(fwSemibold)
				}
				if sub != "" {
					mg.Text(c, sub).FontSize(fsCaption).TextColor(p.ink3)
				}
			})
			if shot {
				// Hidden until the row is pointed at or focused: most steps
				// have one, and a camera on each is noise.
				cam := mg.Icon(c, icCamera).FontSize(iconMicro).TextColor(p.ink3).Margin(3, 2, 0, 0).Shrink(0)
				if !row.Hovered() && !row.Focused() && !open {
					cam.Opacity(0)
				}
			}
		})
		if thinking != "" {
			thinkingFold(c, c.Key("thinking"), thinking, a.previews, shotKey+"/thinking", true)
		}
		if open {
			a.shotView(c, t, s, 300).Margin(0, 0, 4, 22)
		}
	})
}

// stepMarks draw the mark of each kind of step: waiting for the person,
// in progress, the person's own, done.
var stepMarks = map[stepKind]func(c *mg.Context){
	stepWait: func(c *mg.Context) { dot(c, pal(c).amberDot, false) },
	stepNow:  func(c *mg.Context) { dot(c, pal(c).green, true) },
	stepYou:  func(c *mg.Context) { mg.Icon(c, icPerson).FontSize(iconMicro).TextColor(pal(c).accentInk) },
	stepDone: func(c *mg.Context) { mg.Icon(c, icCheck).FontSize(iconMicro).TextColor(pal(c).ink3) },
}

// techSteps shows the tool calls behind the steps and their results, in
// Developer mode.
func techSteps(c *mg.Context, t gateway.TaskView) {
	p := pal(c)
	mg.Column(c).Gap(0).Children(func() {
		n := 0
		for i, s := range t.Steps {
			if s.Tool == "" {
				continue
			}
			n++
			mg.Column(c.Key(i)).Padding(sp1, 0).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
				mg.Text(c, renderCall(s)).Font("monospace").FontSize(11.5).TextColor(p.ink2).Selectable()
				mg.Text(c, renderResult(s)).Font("monospace").FontSize(11.5).TextColor(p.ink3).Selectable()
			})
		}
		if n == 0 {
			mg.Text(c, locales.TasksNoToolCalls()).FontSize(fsCaption).TextColor(p.ink3)
		}
	})
}

// toolCalls word the calls of the tools whose arguments say more in a line
// of their own than as JSON; every other tool shows its name and
// arguments.
var toolCalls = map[string]func(s gateway.StepView) string{
	gateway.PersonStep: func(s gateway.StepView) string {
		var a struct {
			Text string `json:"text"`
			From string `json:"from"`
		}
		if json.Unmarshal([]byte(s.Args), &a) != nil {
			return s.Tool
		}
		who := "person"
		if a.From != "" {
			who = a.From
		}
		return fmt.Sprintf("%s %s: %q", s.Tool, who, a.Text)
	},
}

// renderCall is a step's tool call.
func renderCall(s gateway.StepView) string {
	if f, ok := toolCalls[s.Tool]; ok {
		return f(s)
	}
	if s.Args != "" && s.Args != "{}" {
		return s.Tool + " " + s.Args
	}
	return s.Tool
}

// renderResult is how a step's call went: its status, how long it took,
// and the element it acted on.
func renderResult(s gateway.StepView) string {
	parts := []string{nonEmpty(s.Status, "running")}
	if s.Elapsed > 0 {
		parts = append(parts, fmt.Sprintf("%.1f"+nbsp+"s", s.Elapsed.Seconds()))
	}
	if !s.Target.Empty() {
		parts = append(parts, fmt.Sprintf("target %d,%d %dx%d", s.Target.X, s.Target.Y, s.Target.W, s.Target.H))
	}
	return strings.Join(parts, " · ")
}
