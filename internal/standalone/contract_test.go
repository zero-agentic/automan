package standalone

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/harness/ai/providers"
)

// withModels resolves the models tests name: fake reasons and has a window
// of a million tokens, tiny's window leaves no room for a summary.
func withModels(o *Options) {
	o.Pilot.Resolve = func(m ai.Model) ai.Model {
		m = providers.Normalize(m)
		switch m.ID {
		case "fake":
			m.Reasoning, m.ContextWindow = true, 1_000_000
		case "tiny":
			m.ContextWindow = 16_400
		}
		return m
	}
}

var fakeLevels = []ai.ThinkingLevel{ai.ThinkingOff, ai.ThinkingMinimal, ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh}

// script is a Messages API that answers each request with the next of its
// steps; the last repeats.
type script struct {
	mu    sync.Mutex
	n     int
	steps []func(w http.ResponseWriter, r *http.Request)
}

func (s *script) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	s.mu.Lock()
	step := s.steps[min(s.n, len(s.steps)-1)]
	s.n++
	s.mu.Unlock()
	step(w, r)
}

func (h *rig) script(t *testing.T, steps ...func(w http.ResponseWriter, r *http.Request)) string {
	t.Helper()
	srv := httptest.NewServer(&script{steps: steps})
	t.Cleanup(srv.Close)
	return srv.URL
}

func answer(input int, stop string, content ...any) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		apitest.JSON(w, r, map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "fake",
			"stop_reason": stop, "content": content, "usage": map[string]any{"input_tokens": input, "output_tokens": 10}})
	}
}

func observe(id string) func(http.ResponseWriter, *http.Request) {
	return answer(100, "tool_use", call(id, "phone_observe", map[string]any{}))
}

func finish(summary string) func(http.ResponseWriter, *http.Request) {
	return answer(100, "tool_use", call("f", "finish", map[string]any{"outcome": "done", "summary": summary}))
}

// gated answers with next once the test closes release, after closing
// asked.
func gated(asked, release chan struct{}, next func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		close(asked)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		next(w, r)
	}
}

// streaming answers with thinking, then words that stream in, a delta
// every gap, then a call of phone_observe.
func streaming(thinking string, words []string, gap time.Duration) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		ev := func(typ string, data map[string]any) {
			data["type"] = typ
			b, _ := json.Marshal(data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b)
			f.Flush()
		}
		ev("message_start", map[string]any{"message": map[string]any{"id": "msg_1", "type": "message", "role": "assistant",
			"model": "fake", "content": []any{}, "stop_reason": nil, "usage": map[string]any{"input_tokens": 100, "output_tokens": 1}}})
		ev("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "thinking", "thinking": ""}})
		ev("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "thinking_delta", "thinking": thinking}})
		ev("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "signature_delta", "signature": "sig"}})
		ev("content_block_stop", map[string]any{"index": 0})
		ev("content_block_start", map[string]any{"index": 1, "content_block": map[string]any{"type": "text", "text": ""}})
		for _, word := range words {
			select {
			case <-time.After(gap):
			case <-r.Context().Done():
				return
			}
			ev("content_block_delta", map[string]any{"index": 1, "delta": map[string]any{"type": "text_delta", "text": word}})
		}
		ev("content_block_stop", map[string]any{"index": 1})
		ev("content_block_start", map[string]any{"index": 2, "content_block": map[string]any{"type": "tool_use", "id": "t1",
			"name": "phone_observe", "input": map[string]any{}}})
		ev("content_block_stop", map[string]any{"index": 2})
		ev("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "tool_use", "stop_sequence": nil},
			"usage": map[string]any{"output_tokens": 10}})
		ev("message_stop", map[string]any{})
	}
}

// fillsTheWindow are nine more steps after a first, and a tenth whose
// answer fills the fake model's window, so that the next request
// summarizes the earlier steps first.
func fillsTheWindow() []func(http.ResponseWriter, *http.Request) {
	var steps []func(http.ResponseWriter, *http.Request)
	for i := 2; i <= 9; i++ {
		steps = append(steps, observe(fmt.Sprintf("t%d", i)))
	}
	return append(steps, answer(985_000, "tool_use", map[string]any{"type": "text", "text": strings.Repeat("Looking at the screen. ", 5000)},
		call("t10", "phone_observe", map[string]any{})))
}

// The words and thinking of the answer being written reach a subscriber
// no more often than LiveEvery, and a state without them follows; then the
// summary of the earlier steps shows while it is written, and in the
// context and the summaries after.
func TestLiveAnswerAndCompaction(t *testing.T) {
	h := newHarness(t, withModels)
	var words []string
	for i := range 100 {
		words = append(words, fmt.Sprintf(" w%d", i))
	}
	summarizing, summarize := make(chan struct{}), make(chan struct{})
	finishing, finishIt := make(chan struct{}), make(chan struct{})
	steps := []func(http.ResponseWriter, *http.Request){streaming("Looking for Settings.", words, 20*time.Millisecond)}
	steps = append(steps, fillsTheWindow()...)
	steps = append(steps,
		gated(summarizing, summarize, answer(1_234, "end_turn", map[string]any{"type": "text", "text": "## Goal\nOpen Settings."})),
		gated(finishing, finishIt, finish("Opened.")))
	url := h.script(t, steps...)

	ctl := h.dial(t)
	sub := h.dial(t)
	sub.send(map[string]any{"cmd": "subscribe"})
	sub.read()
	if r := ctl.do(map[string]any{"cmd": "start", "task": "Open Settings", "key": "sk-test", "base_url": url,
		"model": "fake", "max_cost": 10}); !r.OK {
		t.Fatalf("start: %+v", r)
	}

	var lives []LiveState
	var at []time.Time
	var after State
	for {
		r := sub.read()
		if r.State == nil || r.State.Agent == nil {
			continue
		}
		if l := r.State.Agent.Live; l != nil {
			lives, at = append(lives, *l), append(at, time.Now())
			continue
		}
		if len(lives) > 0 {
			after = *r.State
			break
		}
	}
	// 100 deltas over two seconds or more; a change of something else may
	// send one state sooner.
	short := 0
	for i := 1; i < len(at); i++ {
		if at[i].Sub(at[i-1]) < 150*time.Millisecond {
			short++
		}
	}
	if len(lives) < 3 || short > 1 {
		t.Errorf("%d states while the answer streamed in, %d of them soon after the one before", len(lives), short)
	}
	text := strings.Join(words, "")
	for i, l := range lives {
		if l.Thinking != "Looking for Settings." || !strings.HasPrefix(text, " "+l.Text) ||
			i > 0 && len(l.Text) < len(lives[i-1].Text) {
			t.Fatalf("live %d: %+v", i, l)
		}
	}
	if a := after.Agent; !a.Running || a.Thinking != ai.ThinkingMedium || a.ThinkingUsed != ai.ThinkingMedium ||
		!slices.Equal(a.Levels, fakeLevels) || a.Context.Window != 1_000_000 {
		t.Fatalf("after the answer: %+v", a)
	}

	<-summarizing
	st := sub.until("the summary", func(s State) bool { return s.Agent != nil && s.Agent.Compacting != nil })
	if a := st.Agent; a.Compacting.Reason != "threshold" || a.Compacting.StartedMS < time.Now().Add(-time.Minute).UnixMilli() ||
		a.Live != nil || a.Context.Tokens != 985_010 || a.Context.Estimated || len(a.Compactions) != 0 {
		t.Fatalf("while summarizing: %+v", a)
	}
	close(summarize)
	<-finishing
	st = sub.until("summarized", func(s State) bool { return s.Agent != nil && len(s.Agent.Compactions) == 1 })
	if a := st.Agent; a.Compacting != nil || !a.Context.Estimated || a.Context.Tokens >= 985_010 || a.CompactFailed != nil {
		t.Fatalf("after the summary: %+v", a)
	}
	close(finishIt)
	st = sub.until("the end", func(s State) bool { return s.Agent != nil && !s.Agent.Running })
	a := st.Agent
	if a.End != "done" || a.Context != (ContextState{Tokens: 110, Window: 1_000_000}) || a.Live != nil {
		t.Fatalf("the end: %+v", a)
	}
	if x := a.Compactions[0]; len(st.Task.Steps) != 2 || x.Step != 1 || x.Reason != "threshold" || x.TokensBefore < 985_000 || x.Tokens != 1_244 || x.Cost != 0 ||
		x.MS < time.Now().Add(-time.Minute).UnixMilli() {
		t.Fatalf("summary: %+v", x)
	}
}

// A summary that fails leaves the task going without it, and says so where
// it failed among the steps, in the history too.
func TestCompactFailed(t *testing.T) {
	h := newHarness(t, withModels)
	steps := append([]func(http.ResponseWriter, *http.Request){observe("t1")}, fillsTheWindow()...)
	steps = append(steps, answer(1_234, "max_tokens", map[string]any{"type": "text", "text": "## Goal"}), finish("Opened."))
	url := h.script(t, steps...)
	ctl := h.dial(t)
	sub := h.dial(t)
	sub.send(map[string]any{"cmd": "subscribe"})
	sub.read()
	if r := ctl.do(map[string]any{"cmd": "start", "task": "Open Settings", "key": "sk-test", "base_url": url,
		"model": "fake", "max_cost": 10}); !r.OK {
		t.Fatalf("start: %+v", r)
	}
	st := sub.until("the end", func(s State) bool { return s.Agent != nil && !s.Agent.Running })
	if a := st.Agent; a.End != "done" || a.CompactFailed == nil || a.CompactFailed.Step != 1 || len(st.Task.Steps) != 2 ||
		len(a.Compactions) != 0 {
		t.Fatalf("agent: %+v, steps: %+v", a, st.Task.Steps)
	}
	eventually(t, "the history in the same place", func() bool {
		r := ctl.do(map[string]any{"cmd": "history", "id": st.Task.ID})
		return r.OK && len(r.History) == 1 && r.History[0].Agent != nil && r.History[0].Agent.CompactFailed != nil &&
			r.History[0].Agent.CompactFailed.Step == 1 && len(r.History[0].Steps) == 2
	})
}

// The person changes the task's model, to another service's with its key,
// and its thinking level, while it runs and after it ended; a model that
// cannot read the task is refused.
func TestModelAndThinkingCommands(t *testing.T) {
	h := newHarness(t, withModels)
	asked, goOn := make(chan struct{}), make(chan struct{})
	h.api.turns = []func(string, *http.Request) map[string]any{
		func(_ string, r *http.Request) map[string]any {
			close(asked)
			<-goOn
			return call("t1", "phone_observe", nil)
		},
		func(_ string, r *http.Request) map[string]any {
			if !strings.HasSuffix(r.URL.Path, "/chat/completions") || r.Header.Get("Authorization") != "Bearer sk-deepseek" {
				t.Errorf("after the switch: %s %v", r.URL.Path, r.Header)
			}
			return call("t2", "finish", map[string]any{"outcome": "done", "summary": "Looked."})
		},
		func(_ string, r *http.Request) map[string]any {
			if !strings.HasSuffix(r.URL.Path, "/messages") || r.Header.Get("X-Api-Key") != "sk-anthropic" {
				t.Errorf("after the switch back: %s %v", r.URL.Path, r.Header)
			}
			return call("t3", "finish", map[string]any{"outcome": "done", "summary": "Looked again."})
		},
	}
	ctl := h.dial(t)
	if r := ctl.do(map[string]any{"cmd": "model", "model": "fake", "key": "sk-anthropic"}); r.OK || r.Code != CodeCannotContinue {
		t.Fatalf("model with no task: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "thinking", "level": "high"}); r.OK || r.Code != CodeCannotContinue {
		t.Fatalf("thinking with no task: %+v", r)
	}
	sub := h.dial(t)
	sub.send(map[string]any{"cmd": "subscribe"})
	sub.read()
	if r := ctl.do(map[string]any{"cmd": "start", "task": "Look", "key": "sk-anthropic", "base_url": h.url,
		"model": "fake"}); !r.OK {
		t.Fatalf("start: %+v", r)
	}
	<-asked

	if r := ctl.do(map[string]any{"cmd": "thinking", "level": "max"}); !r.OK {
		t.Fatalf("thinking: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "thinking", "level": "most"}); r.OK {
		t.Fatalf("an unknown level: %+v", r)
	}
	st := sub.until("the level", func(s State) bool { return s.Agent != nil && s.Agent.Thinking == ai.ThinkingMax })
	if a := st.Agent; a.ThinkingUsed != ai.ThinkingHigh || !slices.Equal(a.Levels, fakeLevels) {
		t.Fatalf("clamped to the model: %+v", a)
	}
	deepseek := map[string]any{"cmd": "model", "service": "deepseek", "model": "ds-test", "base_url": h.url}
	if r := ctl.do(deepseek); r.OK || r.Code != CodeNoKey {
		t.Fatalf("another service without its key: %+v", r)
	}
	deepseek["key"] = "sk-deepseek"
	if r := ctl.do(deepseek); !r.OK {
		t.Fatalf("model: %+v", r)
	}
	st = sub.until("the model", func(s State) bool { return s.Agent != nil && s.Agent.Service == "deepseek" })
	if a := st.Agent; a.Model != "ds-test" || a.BaseURL != h.url || a.KeyName != "deepseek" || len(a.Levels) != 0 ||
		a.Thinking != ai.ThinkingMax || a.ThinkingUsed != ai.ThinkingOff {
		t.Fatalf("after the switch: %+v", a)
	}
	close(goOn)
	sub.until("the end", func(s State) bool { return s.Agent != nil && !s.Agent.Running })
	eventually(t, "the key is gone with the task", func() bool { return h.key() == "" })

	if r := ctl.do(map[string]any{"cmd": "model", "model": "tiny", "key": "sk-anthropic"}); r.OK || r.Code != CodeTooLong {
		t.Fatalf("a model that cannot read the task: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "model", "model": "fake", "base_url": h.url, "key": "sk-anthropic"}); !r.OK {
		t.Fatalf("model once ended: %+v", r)
	}
	if h.key() != "" {
		t.Fatal("the core kept the key of an ended task")
	}
	if r := ctl.do(map[string]any{"cmd": "thinking", "level": "low"}); !r.OK {
		t.Fatalf("thinking once ended: %+v", r)
	}
	st = *ctl.do(map[string]any{"cmd": "state"}).State
	if a := st.Agent; a.Service != providers.Anthropic || a.Model != "fake" || a.Thinking != ai.ThinkingLow ||
		a.ThinkingUsed != ai.ThinkingLow || !a.Continuable {
		t.Fatalf("before continue: %+v", a)
	}
	if r := ctl.do(map[string]any{"cmd": "continue", "text": "Again", "key": "sk-anthropic"}); !r.OK {
		t.Fatalf("continue: %+v", r)
	}
	st = sub.until("the second end", func(s State) bool {
		return s.Agent != nil && !s.Agent.Running && s.Agent.Continues == 1
	})
	if st.Agent.Summary != "Looked again." {
		t.Fatalf("agent: %+v", st.Agent)
	}
}
