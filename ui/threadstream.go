package ui

import (
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// streamed is the answer the model writes now: its thinking and its
// words, as far as they came.
func streamed(m ai.AssistantMessage) (thinking, text string) {
	var th, tx []string
	for _, c := range m.Content {
		switch b := c.(type) {
		case ai.ThinkingContent:
			if s := strings.TrimSpace(b.Thinking); s != "" && !b.Redacted {
				th = append(th, s)
			}
		case ai.TextContent:
			if s := strings.TrimSpace(b.Text); s != "" {
				tx = append(tx, s)
			}
		}
	}
	return strings.Join(th, "\n\n"), strings.Join(tx, "\n\n")
}

// liveAnswer is what a conversation's model does now, beyond its steps:
// the summary of the earlier steps it writes, or its answer's thinking and
// words as they come.
func (a *app) liveAnswer(conv *operator.Status) (compacting bool, thinking, text string) {
	if conv == nil || !conv.Running() {
		return false, "", ""
	}
	if conv.Compacting != nil {
		return true, "", ""
	}
	if m, ok := a.opt.Pilot.Streaming(conv.ID); ok {
		thinking, text = streamed(m)
	}
	return false, thinking, text
}

// liveLine is the folded live run's line of what the model does now; ok
// is false when it does nothing the steps do not show.
func (a *app) liveLine(conv *operator.Status) (line string, ok bool) {
	compacting, thinking, text := a.liveAnswer(conv)
	switch {
	case compacting:
		return locales.ThreadCompacting(), true
	case text != "":
		lines := strings.Split(text, "\n")
		return strings.TrimSpace(lines[len(lines)-1]), true
	case thinking != "":
		return locales.ThreadThinkingNow(), true
	}
	return "", false
}

// liveSteps follow a live run's steps: the summary being written, or the
// answer that streams in, its thinking folded (open on a click) above its
// words.
func (a *app) liveSteps(c *mg.Context, conv *operator.Status, key string, open map[string]bool) {
	p := pal(c)
	compacting, thinking, text := a.liveAnswer(conv)
	mark := func(fn func()) { mg.Box(c).Size(14, 18).Shrink(0).Center().Children(fn) }
	if compacting {
		mg.Row(c).Gap(sp2).AlignItems(mg.Start).Padding(2, 0).Role(mg.RoleStatus).Children(func() {
			mark(func() { spinner(c).Size(12, 12) })
			mg.Text(c, locales.ThreadCompacting()).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink)
		})
		return
	}
	if thinking != "" {
		thinkingFold(c, c.Key("thinking"), thinking, open, key+"/thinking", false)
	}
	if text != "" {
		mg.Row(c).Gap(sp2).AlignItems(mg.Start).Padding(2, 0).Children(func() {
			mark(func() { stepMarks[stepNow](c) })
			mg.Text(c, text).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink).Grow(1).MinWidth(0).Selectable()
		})
	}
}

// compactionItem is the line where the model summarized the earlier steps
// of the conversation: from how many tokens, and what the summary cost.
func compactionItem(c *mg.Context, conv operator.Status, x runtime.Compaction) {
	p := pal(c)
	parts := []string{locales.ThreadCompacted()}
	if x.TokensBefore > 0 {
		parts = append(parts, locales.ThreadCompactedFrom(tokenCount(x.TokensBefore)))
	}
	switch {
	case conv.Priced:
		parts = append(parts, dollars(x.Cost))
	case x.Tokens > 0:
		parts = append(parts, locales.AskTokens(int(x.Tokens)))
	}
	text := strings.Join(parts, " · ")
	mg.Row(c).Gap(6).AlignItems(mg.Center).Justify(mg.Center).Label(text).Children(func() {
		mg.Icon(c, icLayer).FontSize(iconSmall).TextColor(p.ink3)
		mg.Text(c, text).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").SingleLine().MinWidth(0)
	})
}

// compactFailed is the line under a run whose summary of the earlier
// steps failed, the task going on without it.
func compactFailed(c *mg.Context) {
	p := pal(c)
	mg.Row(c).Gap(6).AlignItems(mg.Center).Margin(0, 0, 0, 21).Children(func() {
		mg.Icon(c, icAlert).FontSize(iconMicro).TextColor(p.amber)
		mg.Text(c, locales.ThreadCompactFailed()).FontSize(fsSmall).TextColor(p.ink2)
	})
}

// thinkingFold is the model's thinking folded in a line, which a click
// opens: the live answer's, in the steps' column with its mark, or under a
// step's words (sub).
func thinkingFold(c *mg.Context, kc *mg.Context, thinking string, open map[string]bool, key string, sub bool) {
	p := pal(c)
	shown := open[key]
	b := mg.ButtonBase(kc).Gap(sp2).AlignItems(mg.Center).Justify(mg.Start).Padding(2, 0).Radius(rSmall).
		Label(locales.ThreadThinking()).Expanded(shown).AlignSelf(mg.Start)
	if sub {
		b.Gap(sp1).Margin(-sp1, 0, 0, 22)
	}
	if b.Clicked() {
		open[key] = !shown
	}
	ink := p.ink3
	if b.Hovered() {
		ink = p.ink
	}
	b.Children(func() {
		if sub {
			mg.Text(c, locales.ThreadThinking()).FontSize(fsCaption).TextColor(ink)
		} else {
			mg.Box(c).Size(14, 18).Shrink(0).Center().Children(func() { mg.Icon(c, icBulb).FontSize(iconMicro).TextColor(ink) })
			mg.Text(c, locales.ThreadThinking()).FontSize(fsSmall).LineHeight(1.45).TextColor(ink)
		}
		ch := mg.Icon(c, icChevR).FontSize(iconMicro).TextColor(p.ink3)
		if shown {
			ch.Rotate(90)
		}
	})
	if shown {
		mg.Text(c, thinking).FontSize(fsCaption).LineHeight(1.5).TextColor(p.ink3).Margin(0, 0, 0, 22).Padding(0, 0, 0, sp2).
			BorderWidth(0, 0, 0, 1).BorderColor(p.line2).Selectable()
	}
}

// stepThoughts are the thinking of a conversation's log by the gateway
// step it goes under: each log step's under the first of the task's steps
// that began after the log step before it ended and by the time it ended.
// When the log lost its oldest steps, its first step's thinking has no
// step it can be told to go under.
func stepThoughts(conv *operator.Status, steps []gateway.StepView) map[int]string {
	if conv == nil {
		return nil
	}
	out := map[int]string{}
	var prev time.Time
	j := 0
	for _, x := range conv.Log {
		if x.Tool == gateway.PersonStep {
			continue
		}
		for j < len(steps) && (steps[j].Tool == gateway.PersonStep || !prev.IsZero() && !steps[j].At.After(prev)) {
			j++
		}
		if x.Thinking != "" && j < len(steps) && !steps[j].At.After(x.At) && (!prev.IsZero() || conv.LogFirst <= 1) {
			out[steps[j].Index] = x.Thinking
		}
		prev = x.At
	}
	return out
}
