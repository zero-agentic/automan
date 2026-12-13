package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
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

// liveNow is what a conversation's model does now, beyond its steps: the
// summary of the earlier steps it writes, or its answer's thinking and
// words as they come.
type liveNow struct {
	compacting     bool
	thinking, text string
}

// liveAnswer is what conv's model does now, followed.
func (a *app) liveAnswer(conv *operator.Status) liveNow {
	if conv == nil || !conv.Running() {
		return liveNow{}
	}
	if conv.Compacting != nil {
		return liveNow{compacting: true}
	}
	var n liveNow
	a.pilot.Get()
	if m, ok := a.opt.Pilot.Streaming(conv.ID); ok {
		n.thinking, n.text = streamed(m)
	}
	return n
}

// line is the folded live run's line of what the model does now; ok is
// false when it does nothing the steps do not show.
func (n liveNow) line() (line string, ok bool) {
	switch {
	case n.compacting:
		return locales.ThreadCompacting(), true
	case n.text != "":
		lines := strings.Split(n.text, "\n")
		return strings.TrimSpace(lines[len(lines)-1]), true
	case n.thinking != "":
		return locales.ThreadThinkingNow(), true
	}
	return "", false
}

// liveSteps follow a live run's steps: the summary being written, or the
// answer that streams in, its thinking folded (open on a click) above its
// words.
func liveSteps(now *mg.Memo[liveNow], key string, open *mg.Set[string]) {
	mg.Show(func() bool { return now.Get().compacting }, func() {
		mg.Row().Style(stepLine).Role(mg.RoleStatus).Children(func() {
			stepMark(func() { spinner().Style(s.Size(12)) })
			mg.Text(locales.ThreadCompacting()).Style(stepWords, s.TextColor(pal.ink))
		})
	}, func() {
		mg.Show(func() bool { return now.Get().thinking != "" }, func() {
			thinkingFold(func() string { return now.Get().thinking }, open, key+"/thinking", false)
		})
		mg.Show(func() bool { return now.Get().text != "" }, func() {
			mg.Row().Style(stepLine).Children(func() {
				stepMark(stepMarks[stepNow])
				mg.Text(func() string { return now.Get().text }).Style(stepWords, s.TextColor(pal.ink), s.Grow(1), s.MinWidth(0)).Selectable()
			})
		})
	})
}

// stepMark is the box of a step's mark, as high as its first line.
func stepMark(fn func()) {
	mg.Box().Style(stepMarkBox).Children(fn)
}

var (
	stepMarkBox = s.Of(s.Width(14), s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	stepLine    = s.Of(s.Gap(sp2), s.Align(s.Start), s.Padding(2, 0))
	stepWords   = s.Of(s.FontSize(fsSmall), s.LineHeight(1.45), s.TextColor(pal.ink2))
)

// compactionItem is the line where the model summarized the earlier steps
// of the conversation: from how many tokens, and what the summary cost.
func compactionItem(conv operator.Status, x runtime.Compaction) {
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
	mg.Row().Style(centerLine).Label(text).Children(func() {
		mg.Icon(icLayer).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		mg.Text(text).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0))
	})
}

var centerLine = s.Of(s.Gap(6), s.Align(s.Center), s.Justify(s.Center))

// compactFailed is the line under a run whose summary of the earlier
// steps failed, the task going on without it.
func compactFailed() {
	mg.Row().Style(s.Gap(6), s.Align(s.Center), s.MarginLeft(21)).Children(func() {
		mg.Icon(icAlert).Style(s.FontSize(iconMicro), s.TextColor(pal.amber))
		mg.Text(locales.ThreadCompactFailed()).Style(secondary)
	})
}

// thinkingFold is the model's thinking folded in a line, which a click
// opens: the live answer's, in the steps' column with its mark, or under a
// step's words (sub). open keeps the folds opened, by key.
func thinkingFold[V mg.StringValue](thinking V, open *mg.Set[string], key string, sub bool) {
	on := func() bool { return open.Has(key) }
	b := mg.ButtonBase().Label(locales.ThreadThinking()).Expanded(on).Group().Style(foldButton).OnClick(func() { open.Toggle(key) })
	if sub {
		b.Style(s.Gap(sp1), s.Margin(-sp1, 0, 0, 22))
	}
	b.Children(func() {
		if sub {
			mg.Text(locales.ThreadThinking()).Style(foldWords, s.FontSize(fsCaption))
		} else {
			stepMark(func() { mg.Icon(icBulb).Style(foldWords, s.FontSize(iconMicro)) })
			mg.Text(locales.ThreadThinking()).Style(foldWords, s.FontSize(fsSmall), s.LineHeight(1.45))
		}
		chevron(on)
	})
	mg.Show(on, func() {
		mg.Text(thinking).Style(thinkingText).Selectable()
	})
}

// chevron is the mark of a fold, turned down while it is open.
func chevron(open func() bool) {
	mg.Icon(icChevR).Style(chevronStyle, s.When(open, s.Rotate(90)))
}

var (
	foldButton   = s.Of(s.Gap(sp2), s.Align(s.Center), s.Justify(s.Start), s.Padding(2, 0), s.Radius(rSmall), s.AlignSelf(s.Start))
	foldWords    = s.Of(s.TextColor(pal.ink3), fade, s.GroupHover(s.TextColor(pal.ink)))
	chevronStyle = s.Of(s.FontSize(iconMicro), s.TextColor(pal.ink3), s.NoShrink(true),
		mg.Animate(&mg.Transition{Pose: true, Animation: mg.Animation{Duration: motionQuick}}))
	thinkingText = s.Of(s.FontSize(fsCaption), s.LineHeight(1.5), s.TextColor(pal.ink3), s.MarginLeft(22), s.PaddingLeft(sp2),
		s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line2))
)

// stepThoughts are the thinking of a conversation's calls of the phone's
// tools by the gateway step it goes under: each call's under the first of
// the task's steps that began after its answer came and by the time it
// ended. The other calls show their own (callRow).
func stepThoughts(conv *operator.Status, steps []gateway.StepView) map[int]string {
	if conv == nil {
		return nil
	}
	out := map[int]string{}
	j := 0
	for _, x := range conv.Log {
		if !x.OnPhone() {
			continue
		}
		for j < len(steps) && (steps[j].Tool == gateway.PersonStep || steps[j].At.Before(x.Answered)) {
			j++
		}
		if x.Thinking != "" && j < len(steps) && !steps[j].At.After(x.At) {
			out[steps[j].Index] = x.Thinking
		}
	}
	return out
}
