package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/llm/providers"
)

// An orchestrator's conversation is long: it hands tasks out and waits for
// their reports, turn after turn. These tests run such a conversation through
// the real loop and the providers against a server that records the size of each
// request, which is what a long conversation costs, and pin how big it stays
// once llm clears the old reports.

// longRun is the server's record of a conversation.
type longRun struct {
	mu    sync.Mutex
	sizes []int // the bytes of each request's body
}

func (l *longRun) record(n int) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sizes = append(l.sizes, n)
	return len(l.sizes)
}

// serveLongRun is a model that calls subagent and wait in turn, and finishes
// at the turn'th request.
func serveLongRun(t *testing.T, provider string, turns int) (*httptest.Server, *longRun) {
	t.Helper()
	run := &longRun{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		n := run.record(len(body))
		name, args := "subagent", map[string]any{"mode": "parallel", "tasks": []any{
			map[string]any{"phone": "p1", "task": strings.Repeat("Look up the opening hours of the shop. ", 8)},
			map[string]any{"phone": "p2", "task": strings.Repeat("Check the price of the item in the app. ", 8)},
			map[string]any{"phone": "p3", "task": strings.Repeat("Read the last message from the courier. ", 8)}}}
		switch {
		case n >= turns:
			name, args = "finish", map[string]any{"outcome": "done", "summary": "ok"}
		case n%2 == 0:
			name, args = "wait", map[string]any{"ids": []any{"t0000000000a1", "t0000000000a2", "t0000000000a3"}}
		}
		input, _ := json.Marshal(args)
		var out any
		if provider == providers.OpenAI {
			out = map[string]any{"choices": []any{map[string]any{"finish_reason": "tool_calls", "message": map[string]any{
				"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"id": fmt.Sprintf("c%d", n), "type": "function",
					"function": map[string]any{"name": name, "arguments": string(input)}}}}}},
				"usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1}}
		} else {
			out = map[string]any{"id": "m", "type": "message", "role": "assistant", "model": "orchestra-1", "stop_reason": "tool_use",
				"content": []any{map[string]any{"type": "tool_use", "id": fmt.Sprintf("c%d", n), "name": name, "input": args}},
				"usage":   map[string]any{"input_tokens": 1, "output_tokens": 1}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return srv, run
}

// runLong runs the loop with model against srv until the model finishes; each
// wait answers with a report of reportBytes. It returns the size of each
// request.
func runLong(t *testing.T, srv *httptest.Server, run *longRun, model llm.Model, reportBytes int) []int {
	t.Helper()
	unit := "The shop opens at nine and closes at six; the price is 4.99. "
	report := strings.Repeat(unit, reportBytes/len(unit)+1)[:reportBytes]
	started := "Started: t0000000000a1 on p1, t0000000000a2 on p2, t0000000000a3 on p3. Follow them with wait."
	text := func(s string) func(context.Context, llm.ToolCall) (Result, error) {
		return func(context.Context, llm.ToolCall) (Result, error) { return Result{Text: s}, nil }
	}
	a := New(Config{Model: model, System: strings.Repeat("You split a goal over phones. ", 100),
		Tools: []Tool{
			{Spec: llm.Tool{Name: "subagent", Parameters: map[string]any{"type": "object"}}, Sequential: true, Run: text(started)},
			{Spec: llm.Tool{Name: "wait", Parameters: map[string]any{"type": "object"}}, Sequential: true, Run: text(report)},
			{Spec: llm.Tool{Name: "finish", Parameters: map[string]any{"type": "object"}}, Sequential: true, Free: true,
				Run: func(context.Context, llm.ToolCall) (Result, error) { return Result{Terminate: true}, nil }},
		},
		Key: func(context.Context) (string, error) { return "key", nil },
		Stream: func(ctx context.Context, m llm.Model, c llm.Context, o llm.Options) iter.Seq[llm.AssistantMessageEvent] {
			o.HTTPClient = srv.Client()
			return providers.NewModels().Stream(ctx, m, c, o)
		}})
	if end := a.Run(context.Background(), Message{Kind: KindTask, Message: llm.UserText("Look into the three shops.")}); end.Reason != Terminated {
		t.Fatalf("the run ended %v: %v", end.Reason, end.Err)
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	return slices.Clone(run.sizes)
}

// Two hundred turns of subagent and wait, whose reports are what the
// orchestrator caps them at (8 KB a summary, 64 KB a wait): llm clears the
// old reports, so a request never grows with their number. What stays is the
// model's own calls, which the loop never drops; the numbers are in the log
// as the size to compare a compaction against.
func TestLongOrchestratorConversationStaysBounded(t *testing.T) {
	const turns = 200
	for _, c := range []struct {
		provider string
		report   int
		peak     int // the most bytes a request may hold: the measured peak and a tenth
	}{
		{providers.Anthropic, 8 << 10, 340_000},
		{providers.OpenAI, 8 << 10, 340_000},
		{providers.Anthropic, 64 << 10, 400_000},
		{providers.OpenAI, 64 << 10, 400_000},
	} {
		t.Run(fmt.Sprintf("%s %d KB", c.provider, c.report>>10), func(t *testing.T) {
			srv, run := serveLongRun(t, c.provider, turns)
			// A model of the person's own service: Automan clears its old
			// reports (Anthropic's own API does it itself).
			model := llm.Model{Provider: providers.CustomAnthropic, API: llm.APIAnthropicMessages, ID: "orchestra-1", BaseURL: srv.URL}
			if c.provider == providers.OpenAI {
				model.Provider, model.API, model.BaseURL = providers.CustomOpenAI, llm.APIOpenAICompletions, model.BaseURL+"/v1"
			}
			sizes := runLong(t, srv, run, model, c.report)
			if len(sizes) != turns {
				t.Fatalf("%d requests", len(sizes))
			}
			floor := func(to int) int { return slices.Min(sizes[to-40 : to]) }
			peak := slices.Max(sizes)
			t.Logf("peak %d; lowest request of the 40 turns up to 50/100/150/200: %d %d %d %d", peak, floor(50), floor(100), floor(150), floor(200))
			if peak > c.peak {
				t.Errorf("a request of %d bytes", peak)
			}
		})
	}
}
