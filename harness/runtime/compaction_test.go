package runtime

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/session"
)

// screenHooks are a fake app whose screen tool returns 30,000 characters,
// so that old results are cleared and a summary has something to take.
func screenHooks() Hooks[app] {
	h := (&fake{}).hooks()
	stretch := h.Stretch
	h.Stretch = func(ctx context.Context, st StretchStart) (StretchHooks, error) {
		sh, err := stretch(ctx, st)
		connect := sh.Connect
		sh.Connect = func(ctx context.Context) (Reached, End, string) {
			r, e, s := connect(ctx)
			r.Tools = append(r.Tools, agent.Tool{Spec: ai.Tool{Name: "screen"}, Run: func(context.Context, ai.ToolCall) (agent.Result, error) {
				return agent.Result{Text: strings.Repeat("a screen ", 3_334)}, nil
			}})
			return r, e, s
		}
		return sh, err
	}
	return h
}

// compactingModel is a model of an 80,000-token window whose seventh answer
// fills it; summary is its answer to the summary's request.
func compactingModel(summary turn) *model {
	var turns []turn
	for i := range 7 {
		t := call("s"+string(rune('1'+i)), "screen")
		if i == 6 {
			t = withUsage(t, ai.Usage{Input: 70_000})
		}
		turns = append(turns, t)
	}
	return newModel(append(turns, summary, call("f", "finish"))...)
}

func withUsage(t turn, u ai.Usage) turn {
	return func(ctx context.Context) (ai.AssistantMessage, error) {
		m, err := t(ctx)
		m.Usage = u
		return m, err
	}
}

func compactingRequest() Request {
	r := request()
	r.Config.Model = ai.Model{Provider: "test", ID: "one", ContextWindow: 80_000,
		Cost: &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: 1, Output: 1}}}
	r.Config.Limits = agent.Limits{Steps: 100, Time: 5 * time.Minute, Cost: 10}
	return r
}

// A context near the window is summarized before the next request; what the
// summary used counts in the status, the stretch and the usage log, live
// and after a restore.
func TestAutomaticCompaction(t *testing.T) {
	m := compactingModel(withUsage(say("## Goal\nLook at screens."), ai.Usage{Input: 1_234, Output: 66}))
	o := options(t, m)
	o.Usage = OpenUsageLog(filepath.Join(t.TempDir(), "usage.json"), nil)
	s := New(t.Context(), o, compactingRequest(), screenHooks(), app{})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	st := ended(t, s)
	if st.End != Done || len(st.Compactions) != 1 || st.Compactions[0].Reason != agent.CompactThreshold || st.Compactions[0].Tokens != 1_300 {
		t.Fatalf("status %+v", st)
	}
	sent := m.sent()
	if len(sent) != 9 || !strings.Contains(texts(sent[8].Messages)[0], "## Goal\nLook at screens.") {
		t.Fatalf("%d requests; the last begins %q", len(sent), texts(sent[len(sent)-1].Messages))
	}
	if st.Context.Estimated || st.Compacting != nil {
		t.Errorf("context %+v, compacting %+v", st.Context, st.Compacting)
	}
	var want int64 = 1_300 + 70_000 + 7*10
	if st.Tokens != want || st.Stretches[0].Tokens != want || st.Cost != float64(want)/1e6 {
		t.Errorf("tokens %d, stretch %d, cost %v; want %d", st.Tokens, st.Stretches[0].Tokens, st.Cost, want)
	}
	var logged int64
	for _, r := range o.Usage.Rows("") {
		logged += r.Input + r.Output
	}
	if logged != want {
		t.Errorf("usage log %d, want %d", logged, want)
	}
	r, err := Restore(t.Context(), o, s.Path(), func(session.Outline, *Status[app]) (Hooks[app], error) { return screenHooks(), nil })
	if err != nil {
		t.Fatal(err)
	}
	if rs := r.Status(); rs.Tokens != want || rs.Cost != st.Cost || len(rs.Compactions) != 1 || rs.Compactions[0].Tokens != 1_300 {
		t.Errorf("restored %+v", rs)
	}
}

// A summary that failed is not applied, and the stretch goes on; what it
// used counts the same live and after a restore.
func TestFailedCompactionCounts(t *testing.T) {
	cut := func(ctx context.Context) (ai.AssistantMessage, error) {
		return ai.AssistantMessage{Content: ai.Contents{ai.TextContent{Text: "## Goal"}}, StopReason: ai.StopReasonLength,
			Usage: ai.Usage{Input: 1_234, Output: 66}}, nil
	}
	m := compactingModel(cut)
	o := options(t, m)
	s := New(t.Context(), o, compactingRequest(), screenHooks(), app{})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	st := ended(t, s)
	if st.End != Done || len(st.Compactions) != 0 || st.CompactFailed == "" || st.CompactFailedAt.IsZero() {
		t.Fatalf("status %+v", st)
	}
	if want := int64(1_300 + 70_000 + 7*10); st.Tokens != want {
		t.Errorf("tokens %d, want %d", st.Tokens, want)
	}
	r, err := Restore(t.Context(), o, s.Path(), func(session.Outline, *Status[app]) (Hooks[app], error) { return screenHooks(), nil })
	if err != nil {
		t.Fatal(err)
	}
	if rs := r.Status(); rs.Tokens != st.Tokens || rs.Cost != st.Cost {
		t.Errorf("restored tokens %d, cost %v; live %d, %v", rs.Tokens, rs.Cost, st.Tokens, st.Cost)
	}
}

// A window so small that what a summary keeps fills it is not summarized:
// the stretch goes on until the model cannot read the conversation.
func TestCompactionThatCannotFit(t *testing.T) {
	var turns []turn
	for i := range 7 {
		turns = append(turns, call("s"+string(rune('1'+i)), "screen"))
	}
	turns[6] = withUsage(turns[6], ai.Usage{Input: 30_000})
	m := newModel(append(turns, call("f", "finish"))...)
	r := compactingRequest()
	r.Config.Model.ContextWindow = 40_000
	s := New(t.Context(), options(t, m), r, screenHooks(), app{})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	st := ended(t, s)
	if st.End != Done || len(st.Compactions) != 0 || st.CompactFailed != "" || len(m.sent()) != 8 {
		t.Fatalf("status %+v after %d requests", st, len(m.sent()))
	}
}

// A request the model could not read for its length is summarized, then
// goes again.
func TestCompactionOnOverflow(t *testing.T) {
	var turns []turn
	for i := range 7 {
		turns = append(turns, call("s"+string(rune('1'+i)), "screen"))
	}
	over := func(context.Context) (ai.AssistantMessage, error) {
		return ai.AssistantMessage{}, &ai.APIError{Kind: ai.ErrOverflow, Message: "prompt is too long"}
	}
	m := newModel(append(turns, over, say("## Goal\nLook at screens."), call("f", "finish"))...)
	s := New(t.Context(), options(t, m), compactingRequest(), screenHooks(), app{})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	st := ended(t, s)
	if st.End != Done || len(st.Compactions) != 1 || st.Compactions[0].Reason != agent.CompactOverflow {
		t.Fatalf("status %+v", st)
	}
	sent := m.sent()
	if len(sent) != 10 || !strings.Contains(texts(sent[9].Messages)[0], "## Goal\nLook at screens.") ||
		len(sent[9].Messages) >= len(sent[7].Messages) {
		t.Fatalf("%d requests; the last begins %q", len(sent), texts(sent[len(sent)-1].Messages))
	}
}

// Stopped while it writes a summary, the stretch keeps none.
func TestStopDuringCompaction(t *testing.T) {
	never := make(chan struct{})
	m := compactingModel(after(never, say("never")))
	s := New(t.Context(), options(t, m), compactingRequest(), screenHooks(), app{})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return s.Status().Compacting != nil })
	s.Stop()
	st := ended(t, s)
	if st.End != Stopped || len(st.Compactions) != 0 || st.CompactFailed != "" {
		t.Fatalf("status %+v", st)
	}
	l, err := session.Load(s.Path(), nil)
	if err != nil || l.Snapshot.Compaction != nil {
		t.Fatalf("loaded %+v, %v", l.Snapshot.Compaction, err)
	}
}

// Compact summarizes before the next request, whatever the size; the
// context is then estimated until the next answer.
func TestManualCompaction(t *testing.T) {
	release, finish := make(chan struct{}), make(chan struct{})
	m := newModel(call("s1", "screen"), call("s2", "screen"), after(release, call("s3", "screen")), say("## Goal\nManual."),
		after(finish, call("f", "finish")))
	s := New(t.Context(), options(t, m), compactingRequest(), screenHooks(), app{})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return len(m.sent()) == 3 })
	s.Compact()
	close(release)
	eventually(t, func() bool { return len(m.sent()) == 5 })
	if st := s.Status(); len(st.Compactions) != 1 || st.Compactions[0].Reason != agent.CompactManual ||
		!st.Context.Estimated || st.Context.Tokens == 0 {
		t.Fatalf("after the summary: compactions %+v, context %+v", st.Compactions, st.Context)
	}
	close(finish)
	if st := ended(t, s); st.End != Done || st.Context.Estimated {
		t.Fatalf("status %+v", st)
	}
}
