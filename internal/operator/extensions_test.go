package operator

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
)

// limitsRunner is a runner with only the limits extension of l; the cause
// of the last abort is in *cause.
func limitsRunner(l limits, cause *error) *extensions.Runner {
	r := extensions.NewRunner("", nil, nil)
	r.BindCore(extensions.Actions{}, extensions.ContextActions{Abort: func(c error) { *cause = c }})
	r.Load(extLimits, limitsExtension(l))
	return r
}

func noLimits() limits {
	return limits{start: time.Now(), waited: func() time.Duration { return 0 }, priced: func() bool { return true },
		spent: func() (float64, int64) { return 0, 0 }, step: func() {}, free: []string{finishName}}
}

func TestLimitsExtension(t *testing.T) {
	call := func(r *extensions.Runner, name string) *extensions.ToolCallEventResult {
		res, err := r.EmitToolCall(&extensions.ToolCallEvent{ToolCallID: "c", ToolName: name})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	t.Run("steps", func(t *testing.T) {
		var cause error
		l := noLimits()
		l.limits.Steps = 1
		steps := 0
		l.step = func() { steps++ }
		r := limitsRunner(l, &cause)
		if call(r, finishName) != nil || call(r, "phone_tap") != nil || steps != 1 {
			t.Fatalf("a free call and a step: %d steps", steps)
		}
		res := call(r, "phone_tap")
		if res == nil || !res.Block || !res.Terminate || cause != (runtime.EndCause{End: runtime.StepLimit}) || steps != 1 {
			t.Fatalf("over the limit: %+v, cause %v, %d steps", res, cause, steps)
		}
	})
	t.Run("cost", func(t *testing.T) {
		var cause error
		l := noLimits()
		l.limits.Cost = 1
		l.priced = func() bool { return false }
		l.spent = func() (float64, int64) { return 0, runtime.TokensPerDollar }
		r := limitsRunner(l, &cause)
		r.EmitBoundary(extensions.TurnEndEvent{}, func([]extensions.SessionBoundaryDraft) extensions.BoundaryContextPreview {
			return extensions.BoundaryContextPreview{}
		})
		if cause != (runtime.EndCause{End: runtime.CostLimit}) {
			t.Fatalf("cause %v", cause)
		}
	})
	t.Run("the person's time does not count", func(t *testing.T) {
		var cause error
		l := noLimits()
		l.limits.Time = 100 * time.Millisecond
		l.start = time.Now().Add(-60 * time.Millisecond)
		r := limitsRunner(l, &cause)
		r.Emit(extensions.UIPromptStartEvent{})
		time.Sleep(60 * time.Millisecond)
		r.Emit(extensions.UIPromptEndEvent{})
		if res := call(r, "phone_tap"); res != nil || cause != nil {
			t.Fatalf("after a question: %+v, cause %v", res, cause)
		}
		time.Sleep(60 * time.Millisecond)
		if res := call(r, "phone_tap"); res == nil || cause != (runtime.EndCause{End: runtime.TimeLimit}) {
			t.Fatalf("after the limit: %+v, cause %v", res, cause)
		}
	})
	t.Run("a request past the time is cut", func(t *testing.T) {
		done := make(chan error, 1)
		l := noLimits()
		l.limits.Time = 30 * time.Millisecond
		r := extensions.NewRunner("", nil, nil)
		r.BindCore(extensions.Actions{}, extensions.ContextActions{Abort: func(c error) { done <- c }})
		r.Load(extLimits, limitsExtension(l))
		r.Emit(extensions.TurnStartEvent{})
		select {
		case c := <-done:
			if c != (runtime.EndCause{End: runtime.TimeLimit}) {
				t.Fatalf("cause %v", c)
			}
		case <-time.After(time.Second):
			t.Fatal("not cut")
		}
	})
}

func TestFinishStands(t *testing.T) {
	result := func(id string, isErr bool) agent.Message {
		return agent.Message{Kind: agent.KindToolResult, Message: ai.ToolResultMessage{ToolCallID: id, IsError: isErr}}
	}
	said := map[string]any{"f": finishDetails{Outcome: runtime.Done}}
	text := agent.Message{Kind: agent.KindAssistant, Message: ai.AssistantMessage{}}
	note := agent.Message{Kind: kindMode, Message: ai.UserText("mode")}
	person := agent.Message{Kind: agent.KindSaid, Message: ai.UserText("wait")}
	for _, c := range []struct {
		name  string
		msgs  []agent.Message
		stand bool
	}{
		{"finish last", []agent.Message{result("t", false), result("f", false)}, true},
		{"a turn of text and a note after it", []agent.Message{result("f", false), note, text}, true},
		{"a call after it", []agent.Message{result("f", false), result("t", false)}, false},
		{"the person's message after it", []agent.Message{result("f", false), person, text}, false},
		{"a failed finish", []agent.Message{result("f", true)}, false},
		{"no finish", []agent.Message{text}, false},
	} {
		if _, ok := standing(c.msgs, said); ok != c.stand {
			t.Errorf("%s: stands %v", c.name, ok)
		}
	}
}

func TestNoNudgeAfterAFinishThatStands(t *testing.T) {
	r := extensions.NewRunner("", nil, nil)
	r.BindCore(extensions.Actions{}, extensions.ContextActions{})
	var nudged bool
	var idle string
	var settled any
	r.Load(extFinish, func(api *extensions.API) {
		finishing(api, &nudged, &idle, nil, func() string { return "go on" }, func(_ context.Context, d any) { settled = d })
	})
	d := finishDetails{Outcome: runtime.Done, Summary: "Done."}
	r.EmitToolResult(extensions.ToolResultEvent{ToolCallID: "f", ToolName: finishName, Details: d})
	log := []agent.Message{{Kind: agent.KindToolResult, Message: ai.ToolResultMessage{ToolCallID: "f"}},
		{Kind: agent.KindAssistant, Message: ai.AssistantMessage{}}}
	preview := func(msgs []agent.Message) func([]extensions.SessionBoundaryDraft) extensions.BoundaryContextPreview {
		return func([]extensions.SessionBoundaryDraft) extensions.BoundaryContextPreview {
			return extensions.BoundaryContextPreview{ContextMessages: msgs}
		}
	}
	if entries, goOn := r.EmitBoundary(extensions.TurnEndEvent{}, preview(log)); len(entries) != 0 || goOn || nudged {
		t.Fatalf("nudged after a finish that stands: %v %v", entries, goOn)
	}
	r.Emit(extensions.AgentEndEvent{Messages: log})
	if settled == nil || settled.(finishDetails).Summary != "Done." {
		t.Fatalf("settled %v", settled)
	}
	// Without it, a turn of text is nudged once.
	if entries, goOn := r.EmitBoundary(extensions.TurnEndEvent{}, preview(nil)); len(entries) != 1 || !goOn || !nudged {
		t.Fatalf("no nudge: %v %v", entries, goOn)
	}
}

func TestDefinitionExtensions(t *testing.T) {
	for _, names := range [][]string{nil, {extPhone, "nope"}, {extPhone, extGate}, {extPhone, extSubagent}, {extPhone, extJobs}} {
		if err := checkExtensions(names); err == nil {
			t.Errorf("%v taken", names)
		}
	}
	if err := checkExtensions([]string{extPhone, extFiles, extDatasets}); err != nil {
		t.Error(err)
	}
}

// Every stretch runs the guards first, which no definition names, and a
// capability only when the Runner offers it.
func TestStretchExtensions(t *testing.T) {
	paths := func(o Options) []string {
		r := New(o)
		t.Cleanup(r.Close)
		s := &stretch{ru: &run{r: r}}
		var out []string
		for _, e := range s.stretchExtensions([]string{extFiles, extNotes}) {
			out = append(out, e.Path)
		}
		return out
	}
	if got := paths(Options{}); !slices.Equal(got, []string{extDropped, extProtected, extGate, extLimits, extNotes}) {
		t.Errorf("offered none: %v", got)
	}
	if got := paths(Options{Extensions: Capabilities()}); !slices.Equal(got, []string{extDropped, extProtected, extGate, extLimits, extFiles, extNotes}) {
		t.Errorf("offered all: %v", got)
	}
}
