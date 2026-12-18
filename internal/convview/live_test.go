package convview

import (
	"maps"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// Each log step's thinking goes under the first of the task's steps that
// began after its answer came: a batch's first, past the person's messages,
// the connection and the release, also after a Continue and when the log
// lost its oldest steps.
func TestStepThoughts(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	steps := []gateway.StepView{
		{Index: 0, Tool: "phone_connect", At: at(0)},
		{Index: 1, Tool: "phone_launch", At: at(110)},
		{Index: 2, Tool: gateway.PersonStep, At: at(150)},
		{Index: 3, Tool: "phone_tap", At: at(200)},
		{Index: 4, Tool: "phone_type", At: at(250)},
		{Index: 5, Tool: "phone_observe", At: at(400)},
		{Index: 6, Tool: "phone_release", At: at(500)},
		{Index: 7, Tool: "phone_connect", At: at(600)},
		{Index: 8, Tool: "phone_tap", At: at(700)},
	}
	log := []operator.Step{
		{Tool: "phone_launch", Answered: at(100), At: at(120), Thinking: "Open it."},
		{Tool: gateway.PersonStep, At: at(160), Note: "hurry"},
		{Tool: "phone_batch", Answered: at(180), At: at(300), Thinking: "Sign in."},
		{Tool: "phone_observe", Answered: at(350), At: at(450)},
		{Tool: "phone_tap", Answered: at(650), At: at(720), Thinking: "Again."},
	}
	conv := &operator.Status{Log: log, LogFirst: 1}
	want := map[int]string{1: "Open it.", 3: "Sign in.", 8: "Again."}
	if got := stepThoughts(conv, steps); !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	conv.Log, conv.LogFirst = log[2:], 3
	if got := stepThoughts(conv, steps); !maps.Equal(got, map[int]string{3: "Sign in.", 8: "Again."}) {
		t.Errorf("a trimmed log: %v", got)
	}
}

// The live run of a conversation carries what its model writes now, and
// only while it runs.
func TestBuildNow(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	streaming := func(id string) (ai.AssistantMessage, bool) {
		return ai.AssistantMessage{Content: []ai.Content{
			ai.ThinkingContent{Thinking: " Two stores. "}, ai.ThinkingContent{Thinking: "hidden", Redacted: true},
			ai.TextContent{Text: "Checking"}, ai.TextContent{Text: "the first "},
		}}, id == "c1"
	}
	conv := &operator.Status{ID: "c1", Task: "Check stores", Started: t0}
	now := func() *Now {
		for _, it := range Build(Input{Conv: conv, Now: t0, Streaming: streaming}) {
			if it.Kind == KindRun {
				return it.Run.Now
			}
		}
		t.Fatal("no run")
		return nil
	}
	if got, want := now(), (&Now{Thinking: "Two stores.", Text: "Checking\n\nthe first"}); *got != *want {
		t.Errorf("running: %+v, want %+v", got, want)
	}
	conv.Ended = t0.Add(time.Minute)
	if got := now(); got != nil {
		t.Errorf("ended: %+v", got)
	}
}
