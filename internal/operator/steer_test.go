package operator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
)

// lastUser is the blocks of a Messages API request's last message, which
// is the person's.
func lastUser(t *testing.T, r request) []map[string]any {
	t.Helper()
	msgs, _ := r.body["messages"].([]any)
	m, _ := msgs[len(msgs)-1].(map[string]any)
	if m["role"] != "user" {
		t.Fatalf("last message: %v", m)
	}
	var out []map[string]any
	for _, b := range m["content"].([]any) {
		out = append(out, b.(map[string]any))
	}
	return out
}

// alternates fails when a Messages API request has two turns of the same
// role in a row.
func alternates(t *testing.T, r request) {
	t.Helper()
	msgs, _ := r.body["messages"].([]any)
	prev := ""
	for i, m := range msgs {
		role := m.(map[string]any)["role"].(string)
		if role == prev {
			t.Fatalf("two %s turns in a row at %d: %s", role, i, r.raw)
		}
		prev = role
	}
}

// personSteps are the person's messages among a task's steps.
func personSteps(tv gateway.TaskView) []string {
	var out []string
	for _, s := range tv.Steps {
		if s.Tool == gateway.PersonStep {
			out = append(out, s.Text)
		}
	}
	return out
}

func TestSteer(t *testing.T) {
	h := newHarness(t)
	var first runtime.Message
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			// The person writes while the model thinks: one message they
			// edit, one they take back.
			var err error
			if first, err = h.r.Steer(convID(t, h.r, "pixel"), "Use the red one", nil, Extra{}); err != nil {
				t.Error(err)
			}
			if _, err := h.r.Edit(convID(t, h.r, "pixel"), first.ID, "  Use the blue one  "); err != nil {
				t.Error(err)
			}
			second, _ := h.r.Steer(convID(t, h.r, "pixel"), "Never mind", nil, Extra{})
			if err := h.r.Withdraw(convID(t, h.r, "pixel"), second.ID); err != nil {
				t.Error(err)
			}
			if err := h.r.Withdraw(convID(t, h.r, "pixel"), second.ID); !errors.Is(err, ErrNoMessage) {
				t.Errorf("withdrawn twice: %v", err)
			}
			if st, _ := h.conv(t, "pixel"); len(st.Pending) != 1 || st.Pending[0].Text != "Use the blue one" {
				t.Errorf("pending: %+v", st.Pending)
			}
			return message("tool_use", 100, use("t1", "phone_observe", nil))
		},
		func(string, *http.Request) any {
			if st, _ := h.conv(t, "pixel"); len(st.Pending) != 0 {
				t.Errorf("still pending once read: %+v", st.Pending)
			}
			if _, err := h.r.Edit(convID(t, h.r, "pixel"), first.ID, "Too late"); !errors.Is(err, ErrRead) {
				t.Errorf("edit after reading: %v", err)
			}
			if err := h.r.Withdraw(convID(t, h.r, "pixel"), first.ID); !errors.Is(err, ErrRead) {
				t.Errorf("withdraw after reading: %v", err)
			}
			return message("tool_use", 100, use("t2", finishName, map[string]any{"outcome": "done", "summary": "Picked blue."}))
		},
	}
	if _, err := h.r.Steer(convID(t, h.r, "pixel"), "Hello", nil, Extra{}); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("steer with no task: %v", err)
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Pick a color")
	if st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	if _, err := h.r.Steer(convID(t, h.r, "pixel"), "More", nil, Extra{}); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("steer after the end: %v", err)
	}
	if _, err := h.r.Steer(convID(t, h.r, "pixel"), "  ", nil, Extra{}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty: %v", err)
	}

	// The message goes after the tool's result, in a text of its own, as
	// the person's.
	reqs := h.api.requests()
	blocks := lastUser(t, reqs[1])
	if len(blocks) != 2 || blocks[0]["type"] != "tool_result" || blocks[1]["type"] != "text" {
		t.Fatalf("blocks: %v", blocks)
	}
	text, _ := blocks[1]["text"].(string)
	if !strings.Contains(text, "<message>\nUse the blue one\n</message>") || !strings.Contains(text, "not from the phone's screen") ||
		strings.Contains(reqs[1].raw, "Never mind") || strings.Contains(reqs[1].raw, "red one") {
		t.Fatalf("message: %s", text)
	}
	if !strings.Contains(reqs[0].raw, "approves nothing") {
		t.Fatal("the system prompt does not say a message approves nothing")
	}
	if got := personSteps(h.task(t)); len(got) != 1 || got[0] != "You said: “Use the blue one”" {
		t.Fatalf("steps: %q", got)
	}
}

// The messages that wait keep their ids and their order through edits and
// withdrawals, before the model exists and while it thinks, and the model
// reads them in that order.
func TestPendingKeepsIDsAndOrder(t *testing.T) {
	h := newHarness(t)
	var early runtime.Message
	h.r.opt.Key = func(context.Context, string) (string, error) {
		var err error
		if early, err = h.r.Steer(convID(t, h.r, "pixel"), "First", nil, Extra{}); err != nil {
			t.Error(err)
		}
		return testKey, nil
	}
	ids := func() []string {
		st, _ := h.conv(t, "pixel")
		var out []string
		for _, m := range st.Pending {
			out = append(out, m.ID+":"+m.Text)
		}
		return out
	}
	h.api.turns = []turn{
		then(func() {
			a, _ := h.r.Steer(convID(t, h.r, "pixel"), "Second", nil, Extra{})
			b, _ := h.r.Steer(convID(t, h.r, "pixel"), "Third", nil, Extra{})
			c, _ := h.r.Steer(convID(t, h.r, "pixel"), "Fourth", nil, Extra{})
			if _, err := h.r.Edit(convID(t, h.r, "pixel"), b.ID, "Third, edited"); err != nil {
				t.Error(err)
			}
			if err := h.r.Withdraw(convID(t, h.r, "pixel"), a.ID); err != nil {
				t.Error(err)
			}
			want := []string{b.ID + ":Third, edited", c.ID + ":Fourth"}
			if got := ids(); !slices.Equal(got, want) {
				t.Errorf("pending %q, want %q", got, want)
			}
			seen := map[string]bool{early.ID: true}
			for _, m := range []runtime.Message{a, b, c} {
				if m.ID == "" || seen[m.ID] {
					t.Errorf("id %q again", m.ID)
				}
				seen[m.ID] = true
			}
		}, calls(tool("t1", "phone_observe", nil))),
		finishes("Done."),
	}
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Look around"); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	first := reqs[0].raw
	if !strings.Contains(first, "First") {
		t.Fatalf("the early message is not in the first request: %s", first)
	}
	second := reqs[1].raw
	i, j := strings.Index(second, "Third, edited"), strings.Index(second, "Fourth")
	if i < 0 || j < i || strings.Contains(second, "Second") {
		t.Fatalf("second request: %s", second)
	}
}

func TestSteerBeforeTheModel(t *testing.T) {
	// A message typed while Automan connects goes with the first request.
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t1", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	h.r.opt.Key = func(context.Context, string) (string, error) {
		if _, err := h.r.Steer(convID(t, h.r, "pixel"), "Be quick", nil, Extra{}); err != nil {
			t.Error(err)
		}
		return testKey, nil
	}
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Look around"); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	blocks := lastUser(t, h.api.requests()[0])
	text, _ := blocks[len(blocks)-1]["text"].(string)
	if !strings.Contains(text, "<task>\nLook around\n</task>") || !strings.Contains(text, "<message>\nBe quick\n</message>") {
		t.Fatalf("first message: %s", text)
	}
}

func TestSteerAnswersText(t *testing.T) {
	// The model writes instead of calling a tool while the person's
	// message waits: the message is the answer, not the nudge.
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			h.r.Steer(convID(t, h.r, "pixel"), "Yes, the blue one", nil, Extra{})
			return message("end_turn", 100, say("Which color?"))
		},
		func(last string, _ *http.Request) any {
			if !strings.Contains(last, "Yes, the blue one") || strings.Contains(last, "Nobody reads") {
				t.Errorf("answer: %s", last)
			}
			return message("tool_use", 100, use("t1", finishName, map[string]any{"outcome": "done", "summary": "Blue."}))
		},
	}
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Pick a color"); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
}

func TestContinue(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t1", "phone_launch", map[string]any{"app": "Dinely"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t2", finishName, map[string]any{"outcome": "done", "summary": "Opened Dinely."}))
		},
		func(string, *http.Request) any {
			reqs := h.api.requests()
			blocks := lastUser(t, reqs[len(reqs)-1])
			text, _ := blocks[len(blocks)-1]["text"].(string)
			return message("tool_use", 100, use("t3", "phone_tap", map[string]any{"ref": refOf(t, text, "Orders")}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t4", finishName, map[string]any{"outcome": "done", "summary": "Opened your orders."}))
		},
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Go on", nil, Extra{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("continue with no task: %v", err)
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Open Dinely")
	if st.End != runtime.Done || !st.Continuable || st.TaskID == "" || st.Steps != 1 {
		t.Fatalf("status: %+v", st)
	}
	first := h.task(t)
	if err := h.r.Continue(convID(t, h.r, "pixel"), "", nil, Extra{}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("continue with nothing: %v", err)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Now open my orders", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Again", nil, Extra{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("continue while running: %v", err)
	}
	st = h.wait(t)
	if st.End != runtime.Done || st.Summary != "Opened your orders." || st.Continues != 1 || st.Steps != 2 || st.TaskID != first.ID {
		t.Fatalf("status: %+v", st)
	}

	// One task in the history, done, with both stretches' steps, each from its
	// connect, and the person's message after the second connect.
	h.g.Flush()
	tasks, err := h.g.History(context.Background(), gateway.HistoryQuery{Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].ID != first.ID || tasks[0].State != gateway.TaskDone || tasks[0].Ended.IsZero() {
		t.Fatalf("history: %+v", tasks)
	}
	var tools []string
	for i, s := range tasks[0].Steps {
		tools = append(tools, s.Tool)
		// The second stretch numbers on: no step overwrites an earlier one.
		if i > 0 && s.Index <= tasks[0].Steps[i-1].Index {
			t.Errorf("step %d has index %d after %d", i, s.Index, tasks[0].Steps[i-1].Index)
		}
	}
	want := "phone_connect phone_launch phone_release phone_connect person_message phone_tap phone_release"
	if got := strings.Join(tools, " "); got != want {
		t.Fatalf("steps: %s, want %s", got, want)
	}
	if o, s := released(t, gateway.TaskView{Steps: tasks[0].Steps[len(tasks[0].Steps)-1:]}); o != "done" || s != "Opened your orders." {
		t.Fatalf("released %q %q", o, s)
	}

	// The model goes on from its conversation: finish gets its answer, then
	// the person's message comes with the phone's screen.
	reqs := h.api.requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests", len(reqs))
	}
	r := reqs[2]
	alternates(t, r)
	if msgs, _ := r.body["messages"].([]any); len(msgs) != 5 {
		t.Fatalf("messages: %s", r.raw)
	}
	blocks := lastUser(t, r)
	if len(blocks) != 2 || blocks[0]["type"] != "tool_result" || blocks[0]["tool_use_id"] != "t2" {
		t.Fatalf("blocks: %v", blocks)
	}
	text, _ := blocks[1]["text"].(string)
	if !strings.Contains(text, "The person has continued it") || !strings.Contains(text, "<message>\nNow open my orders\n</message>") ||
		!strings.Contains(text, "settled · Pixel 9") {
		t.Fatalf("message: %s", text)
	}
	if r.header.Get("Authorization") != "Bearer "+testKey {
		t.Fatalf("no key: %v", r.header)
	}
}

// The person continues a task with passages of Automan's reply they quoted:
// the passages go in their message, each in a <quote> of its own before
// their words, and with the message's step, apart from their words. A
// message may be only quotes.
func TestContinueQuoting(t *testing.T) {
	h := newHarness(t)
	finish := func(id, summary string) func(string, *http.Request) any {
		return func(string, *http.Request) any {
			return message("tool_use", 100, use(id, finishName, map[string]any{"outcome": "done", "summary": summary}))
		}
	}
	h.api.turns = []func(string, *http.Request) any{
		finish("f1", "Battery at 12%. Wi-Fi is off."),
		finish("f2", "Wi-Fi is off to save power."),
		finish("f3", "Turned Wi-Fi on."),
	}
	// What waits for the model as each stretch starts, which the person
	// could still edit or withdraw.
	var mu sync.Mutex
	var pending []runtime.Message
	h.r.opt.Key = func(context.Context, string) (string, error) {
		st, _ := h.conv(t, "pixel")
		mu.Lock()
		pending = append(pending, st.Pending...)
		mu.Unlock()
		return testKey, nil
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "", []string{"Wi-Fi is off."}, Extra{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("continue with no task: %v", err)
	}
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Check the battery"); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), " ", []string{"", "  "}, Extra{}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("continue with empty quotes: %v", err)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "", []string{" Wi-Fi is off. "}, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Done || st.Continues != 1 || st.Summary != "Wi-Fi is off to save power." {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Turn it on", []string{"Wi-Fi is off to save power.", "Battery at 12%."}, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Done || st.Continues != 2 {
		t.Fatalf("status: %+v", st)
	}

	mu.Lock()
	if len(pending) != 2 || pending[0].Text != "" || !slices.Equal(pending[0].Quotes, []string{"Wi-Fi is off."}) ||
		pending[1].Text != "Turn it on" || !slices.Equal(pending[1].Quotes, []string{"Wi-Fi is off to save power.", "Battery at 12%."}) {
		t.Errorf("pending: %+v", pending)
	}
	mu.Unlock()

	reqs := h.api.requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	text := func(r request) string {
		blocks := lastUser(t, r)
		s, _ := blocks[len(blocks)-1]["text"].(string)
		return s
	}
	// A quote alone: no words of theirs, so nothing tells their language.
	if s := text(reqs[1]); !strings.Contains(s, "<message>\n<quote>\nWi-Fi is off.\n</quote>\n</message>") ||
		!strings.Contains(s, "Each <quote> is a passage of your earlier reply that they quoted, not their words.") ||
		strings.Contains(s, "They wrote in") {
		t.Fatalf("a quote alone: %s", s)
	}
	if s := text(reqs[2]); !strings.Contains(s, "<message>\n<quote>\nWi-Fi is off to save power.\n</quote>\n<quote>\nBattery at 12%.\n</quote>\nTurn it on\n</message>") ||
		!strings.Contains(s, "They wrote in English") {
		t.Fatalf("quotes and words: %s", s)
	}

	var got []string
	for _, s := range h.task(t).Steps {
		if s.Tool == gateway.PersonStep {
			got = append(got, s.Text+" | "+strings.Join(s.Quotes, " | "))
		}
	}
	want := []string{"You quoted Automan's reply | Wi-Fi is off.", "You said: “Turn it on” | Wi-Fi is off to save power. | Battery at 12%."}
	if !slices.Equal(got, want) {
		t.Fatalf("steps: %q", got)
	}
}

func TestContinueLimits(t *testing.T) {
	// The limits count anew: one step a stretch here. The model asks for
	// two steps at once; the limit stops the task before the second.
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t1", "phone_observe", nil), use("t2", "phone_observe", nil))
		},
		func(string, *http.Request) any { return message("tool_use", 100, use("t3", "phone_observe", nil)) },
	}
	st := h.run(t, Config{Provider: providers.Anthropic, MaxSteps: 1}, "Look around")
	if st.End != runtime.StepLimit || st.Steps != 1 || !st.Continuable {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Look once more", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	st = h.wait(t)
	if st.End != runtime.StepLimit || st.Steps != 2 || st.Continues != 1 {
		t.Fatalf("status: %+v", st)
	}
	// Both calls are answered before the message: the first with its
	// result, the one the limit cut off as not run.
	reqs := h.api.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	r := reqs[1]
	alternates(t, r)
	blocks := lastUser(t, r)
	if len(blocks) != 3 || blocks[0]["tool_use_id"] != "t1" || blocks[1]["tool_use_id"] != "t2" || blocks[2]["type"] != "text" ||
		!strings.Contains(r.raw, "error: not_run") || blocks[1]["is_error"] != true {
		t.Fatalf("blocks: %v", blocks)
	}
}

func TestContinueAfterStop(t *testing.T) {
	// Stopped while the model thought: that request was never answered, so
	// the continuing one adds to it.
	h := newHarness(t)
	asked := make(chan struct{})
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any { return message("tool_use", 100, use("t1", "phone_observe", nil)) },
		func(_ string, r *http.Request) any {
			close(asked)
			<-r.Context().Done()
			return nil
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t2", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	if _, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look around"}); err != nil {
		t.Fatal(err)
	}
	<-asked
	// A message typed just before Stop waits for Continue.
	if _, err := h.r.Steer(convID(t, h.r, "pixel"), "Check the cart too", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	h.g.Stop("pixel")
	h.r.Stop("pixel")
	st := h.wait(t)
	if st.End != runtime.Stopped || !st.Continuable || len(st.Pending) != 1 {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h.wait(t); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	r := reqs[len(reqs)-1]
	alternates(t, r)
	if !strings.Contains(r.raw, "Check the cart too") {
		t.Fatalf("request: %s", r.raw)
	}
	if tv := h.task(t); tv.State != gateway.TaskDone {
		t.Fatalf("task: %+v", tv)
	}
}

func TestContinueOpenAI(t *testing.T) {
	h := newHarness(t)
	toolCall := func(id, name string, args map[string]any) any {
		a, _ := json.Marshal(args)
		return map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": nil,
				"tool_calls": []any{map[string]any{"id": id, "type": "function", "function": map[string]any{"name": name, "arguments": string(a)}}}},
				"finish_reason": "tool_calls"}},
			"usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 20},
		}
	}
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return toolCall("c1", finishName, map[string]any{"outcome": "done", "summary": "Looked."})
		},
		func(string, *http.Request) any {
			return toolCall("c2", finishName, map[string]any{"outcome": "done", "summary": "Looked again."})
		},
	}
	cfg := Config{Provider: providers.CustomOpenAI, Model: "gpt-6", BaseURL: ai.AnthropicURL + "/v1"}
	if st := h.run(t, cfg, "Look around"); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Look again", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Done || st.Summary != "Looked again." {
		t.Fatalf("status: %+v", st)
	}
	msgs, _ := h.api.requests()[1].body["messages"].([]any)
	var roles []string
	for _, m := range msgs {
		roles = append(roles, m.(map[string]any)["role"].(string))
	}
	if got := strings.Join(roles, " "); got != "system user assistant tool user" {
		t.Fatalf("roles: %s", got)
	}
	if tm := msgs[3].(map[string]any); tm["tool_call_id"] != "c1" {
		t.Fatalf("tool message: %v", tm)
	}
}

func TestCannotContinue(t *testing.T) {
	// A task that never reached the model has nothing to continue.
	h := newHarness(t)
	delete(h.keys, providers.Anthropic)
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Look around"); st.End != runtime.NoKey || st.Continuable {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Go on", nil, Extra{}); !errors.Is(err, ErrCannotContinue) {
		t.Fatalf("continue: %v", err)
	}
}

func TestElapsed(t *testing.T) {
	t0 := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	s := Status{Started: t0, Resumed: t0.Add(time.Hour), Worked: 2 * time.Minute}
	if got := s.Elapsed(t0.Add(time.Hour + time.Minute)); got != 3*time.Minute {
		t.Fatalf("running: %v", got)
	}
	s.Ended = t0.Add(time.Hour + 30*time.Second)
	if got := s.Elapsed(t0.Add(2 * time.Hour)); got != 150*time.Second {
		t.Fatalf("ended: %v", got)
	}
}
