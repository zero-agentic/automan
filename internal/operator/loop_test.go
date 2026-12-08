package operator

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
)

// What a task's loop does, as the person, the model and the phone see it.
// pilot_test.go, steer_test.go, agents_test.go, scheduled_test.go and
// knowledge_test.go pin much of it already (TestDoneTask, TestSteer,
// TestApprovalWaits, TestLimits, TestContinue…); these tests add what they
// leave open.

// A message that arrives while a tool runs waits for the next request and
// goes after the results of all the turn's calls, in a text of its own,
// oldest first. Edit with no words takes it back. Until then the model is
// not asked again.
func TestLoopSteerWhileAToolRuns(t *testing.T) {
	h := newHarness(t)
	var steered sync.Once
	var m1, m2, m3 runtime.Message
	var during []runtime.Message
	h.dev.OnInput(func(in demo.Input) {
		steered.Do(func() {
			var err error
			m1, err = h.r.Steer(convID(t, h.r, "pixel"), "Look at the cart first", nil, Extra{})
			if err != nil {
				t.Error(err)
			}
			m2, _ = h.r.Steer(convID(t, h.r, "pixel"), "Skip the drinks", nil, Extra{})
			m3, _ = h.r.Steer(convID(t, h.r, "pixel"), "Never mind this one", nil, Extra{})
			if _, err := h.r.Edit(convID(t, h.r, "pixel"), m2.ID, "  Skip the drinks and the dessert  "); err != nil {
				t.Error(err)
			}
			if _, err := h.r.Edit(convID(t, h.r, "pixel"), m3.ID, "   "); err != nil {
				t.Errorf("edit with no words: %v", err)
			}
			if _, err := h.r.Edit(convID(t, h.r, "pixel"), "m99", "Nothing"); !errors.Is(err, ErrNoMessage) {
				t.Errorf("edit of a message that never was: %v", err)
			}
			if err := h.r.Withdraw(convID(t, h.r, "pixel"), m3.ID); !errors.Is(err, ErrNoMessage) {
				t.Errorf("withdraw of a message taken back: %v", err)
			}
			st, _ := h.conv(t, "pixel")
			during = st.Pending
			if n := len(h.api.requests()); n != 1 {
				t.Errorf("%d requests while the tool runs", n)
			}
		})
	})
	h.api.turns = []turn{
		calls(tool("t1", "phone_launch", map[string]any{"app": "Dinely"}), tool("t2", "phone_observe", nil)),
		finishes("Done."),
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Reorder lunch")
	if st.End != runtime.Done || st.Steps != 2 {
		t.Fatalf("status: %+v", st)
	}
	if len(during) != 2 || during[0].ID != m1.ID || during[0].Text != "Look at the cart first" ||
		during[1].ID != m2.ID || during[1].Text != "Skip the drinks and the dessert" || m1.ID == m2.ID || m2.ID == m3.ID {
		t.Fatalf("pending while the tool ran: %+v", during)
	}
	if len(st.Pending) != 0 {
		t.Fatalf("pending after the end: %+v", st.Pending)
	}

	reqs := h.api.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	whole(t, reqs[1])
	ids, _, texts := lastBlocks(t, reqs[1])
	if strings.Join(ids, " ") != "t1 t2" || len(texts) != 1 {
		t.Fatalf("blocks after the tool results: ids %v, texts %q", ids, texts)
	}
	a, b := strings.Index(texts[0], "<message>\nLook at the cart first\n</message>"), strings.Index(texts[0], "<message>\nSkip the drinks and the dessert\n</message>")
	if a < 0 || b < a || strings.Contains(reqs[1].raw, "Never mind") || !strings.Contains(texts[0], "not from the phone's screen") {
		t.Fatalf("messages:\n%s", texts[0])
	}
	// The results themselves hold nothing of the person's.
	for _, b := range userBlocks(t, reqs[1], -1) {
		if b["type"] == "tool_result" && strings.Contains(resultText(b), "cart first") {
			t.Fatalf("the message is in a tool result: %v", b)
		}
	}

	// Each message became a step of the task, and of the status's log.
	var read []string
	for _, s := range st.Log {
		if s.Tool == gateway.PersonStep {
			read = append(read, s.Note)
			if s.Status != "read" || s.From != "" {
				t.Errorf("log step: %+v", s)
			}
		}
	}
	if strings.Join(read, "|") != "Look at the cart first|Skip the drinks and the dessert" {
		t.Fatalf("log: %+v", st.Log)
	}
	if got := personSteps(h.task(t)); strings.Join(got, "|") != "You said: “Look at the cart first”|You said: “Skip the drinks and the dessert”" {
		t.Fatalf("steps: %q", got)
	}
}

// A message that comes with the model's answer without calls continues the
// run in place of the nudge, and the nudge is still there for the next
// silence: the message is the model's answer, and what it writes after it
// meets the nudge as before.
func TestLoopSteerAnswersTextThenNudges(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []turn{
		then(func() { h.r.Steer(convID(t, h.r, "pixel"), "The blue one", nil, Extra{}) }, writes("Which color?")),
		func(last string, _ *http.Request) any {
			if !strings.Contains(last, "<message>\nThe blue one\n</message>") {
				t.Errorf("answer: %s", last)
			}
			return message("end_turn", 100, say("Blue, then."))
		},
		func(last string, _ *http.Request) any {
			if last != nudge {
				t.Errorf("after the message's answer: %q", last)
			}
			return message("end_turn", 100, say("I do not know what else to do."))
		},
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Pick a color")
	if st.End != runtime.Failed || st.Summary != "I do not know what else to do." || len(h.api.requests()) != 3 {
		t.Fatalf("status: %+v, %d requests", st, len(h.api.requests()))
	}
}

// While the person decides on an approval, the task repeats the call with
// the approval's id itself: the model is not asked, the phone gets the tap
// once the person agrees, there is one question for the person, and the
// wait does not count against the time limit.
func TestLoopApprovalWait(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 20 * time.Millisecond })
	h.dev.Show("cart")
	const wait = 600 * time.Millisecond
	var asked int
	var waiting string
	var requestsWhileWaiting, tapsWhileWaiting int
	done := make(chan struct{})
	go func() {
		defer close(done)
		n, ok := needsApproval(t, h)
		if !ok {
			return
		}
		time.Sleep(wait)
		// Many repeats of the call have gone by: still one question.
		for _, x := range h.g.Needs() {
			if x.Kind != gateway.NeedHandoff {
				asked++
			}
		}
		st, _ := h.conv(t, "pixel")
		waiting = st.Waiting
		requestsWhileWaiting, tapsWhileWaiting = len(h.api.requests()), taps(h.dev)
		h.g.Decide(n.ID, gateway.AllowOnce, "go ahead")
	}()
	h.api.turns = []turn{
		callsFrom(func(last string) []call { return []call{placeOrder(t, "t1", last)} }),
		func(last string, r *http.Request) any {
			if !strings.HasPrefix(last, "settled") || !strings.Contains(last, `note: "go ahead"`) {
				t.Errorf("after the approval:\n%s", last)
			}
			return finishes("Ordered.")(last, r)
		},
	}
	st := h.run(t, Config{Provider: providers.Anthropic, MaxTime: 500 * time.Millisecond}, "Order lunch")
	<-done
	if st.End != runtime.Done || st.Steps != 1 {
		t.Fatalf("status: %+v", st)
	}
	if asked != 1 || waiting != WaitApproval || requestsWhileWaiting != 1 || tapsWhileWaiting != 0 {
		t.Fatalf("while the person decided: %d questions, waiting %q, %d requests, %d taps", asked, waiting, requestsWhileWaiting, tapsWhileWaiting)
	}
	if n := taps(h.dev); n != 1 {
		t.Fatalf("%d taps in all", n)
	}
	if st.Waited < wait || st.Waiting != "" {
		t.Fatalf("waited %v, waiting %q", st.Waited, st.Waiting)
	}
	// Elapsed is the time of the whole stretch, the person's wait included.
	if st.Elapsed(time.Now()) < wait {
		t.Fatalf("elapsed %v", st.Elapsed(time.Now()))
	}
}

// A person who declines gives the model an approval_denied result, and
// nothing reaches the phone.
func TestLoopApprovalDenied(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 20 * time.Millisecond })
	h.dev.Show("cart")
	go func() {
		if n, ok := needsApproval(t, h); ok {
			h.g.Decide(n.ID, gateway.Deny, "not that one")
		}
	}()
	h.api.turns = []turn{
		callsFrom(func(last string) []call { return []call{placeOrder(t, "t1", last)} }),
		func(last string, r *http.Request) any {
			if !strings.HasPrefix(last, "approval_denied") {
				t.Errorf("after the refusal:\n%s", last)
			}
			return finishes("Did not order.")(last, r)
		},
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Order lunch")
	if st.End != runtime.Done || st.Steps != 1 || taps(h.dev) != 0 {
		t.Fatalf("status: %+v, %d taps", st, taps(h.dev))
	}
	if got := st.Log[0]; got.Tool != "phone_tap" || got.Status != "approval_denied" {
		t.Fatalf("log: %+v", st.Log)
	}
}

// In a phone_batch the task does not wait: the model gets approval_pending
// with its id at once, and repeats the step with it.
func TestLoopApprovalInABatch(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 20 * time.Millisecond })
	h.dev.Show("cart")
	var ref int
	h.api.turns = []turn{
		callsFrom(func(last string) []call {
			ref = refOf(t, last, "Place order · $12.80")
			return []call{tool("t1", "phone_batch", map[string]any{"steps": []any{map[string]any{"tool": "tap", "ref": ref}}})}
		}),
		func(last string, r *http.Request) any {
			m := approvalID.FindStringSubmatch(last)
			if !strings.HasPrefix(last, "approval_pending") || m == nil {
				t.Errorf("the batch's result:\n%s", last)
				return finishes("?")(last, r)
			}
			if st, _ := h.conv(t, "pixel"); st.Waiting != "" || taps(h.dev) != 0 {
				t.Errorf("waited in a batch: %+v, %d taps", st, taps(h.dev))
			}
			needs := h.g.Needs()
			if len(needs) != 1 {
				t.Errorf("needs: %+v", needs)
			} else {
				h.g.Decide(needs[0].ID, gateway.AllowOnce, "")
			}
			return calls(tool("t2", "phone_batch", map[string]any{"steps": []any{
				map[string]any{"tool": "tap", "ref": ref, "approval_id": m[1]}}}))(last, r)
		},
		func(last string, r *http.Request) any {
			if !strings.HasPrefix(last, "settled") {
				t.Errorf("the repeated batch:\n%s", last)
			}
			return finishes("Ordered.")(last, r)
		},
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Order lunch")
	if st.End != runtime.Done || st.Steps != 2 || taps(h.dev) != 1 {
		t.Fatalf("status: %+v, %d taps", st, taps(h.dev))
	}
}

var approvalID = regexp.MustCompile(`approval_id: (\S+)`)

// While the person does something on the phone for a handoff, the model is
// not asked, and the wait is not working time.
func TestLoopHandoffWait(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 20 * time.Millisecond })
	const wait = 500 * time.Millisecond
	var waiting string
	var requests int
	done := make(chan struct{})
	go func() {
		defer close(done)
		if !poll(t, "a handoff", func() bool {
			for _, n := range h.g.Needs() {
				if n.Kind == gateway.NeedHandoff {
					return true
				}
			}
			return false
		}) {
			return
		}
		time.Sleep(wait)
		st, _ := h.conv(t, "pixel")
		waiting, requests = st.Waiting, len(h.api.requests())
		h.g.TakeOver("pixel")
		h.g.HandBack("pixel", "signed in")
	}()
	h.api.turns = []turn{
		calls(tool("t1", "phone_handoff", map[string]any{"reason": "Please sign in"})),
		finishes("Signed in."),
	}
	st := h.run(t, Config{Provider: providers.Anthropic, MaxTime: 400 * time.Millisecond}, "Sign in")
	<-done
	if st.End != runtime.Done || waiting != WaitHandoff || requests != 1 || st.Waited < wait || st.Waiting != "" {
		t.Fatalf("status: %+v; waiting %q, %d requests", st, waiting, requests)
	}
}

// A tool that answers stopped ends the run at once: the calls after it do
// not run, the model is not asked again, and Continue sends the model a
// result for each of the turn's calls, so its conversation is whole.
func TestLoopStoppedByATool(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []turn{
		then(func() { h.g.Stop("pixel") }, calls(tool("t1", "phone_observe", nil), tool("t2", "phone_observe", nil))),
		func(last string, r *http.Request) any {
			ids, results, texts := lastBlocks(t, h.api.requests()[len(h.api.requests())-1])
			if strings.Join(ids, " ") != "t1 t2" || len(texts) != 1 || !strings.Contains(texts[0], "The task had ended") {
				t.Errorf("continued request: ids %v, texts %q", ids, texts)
			}
			for _, id := range ids {
				if text := resultText(results[id]); !strings.HasPrefix(text, "error: not_run") || results[id]["is_error"] != true {
					t.Errorf("%s: %v", id, results[id])
				}
			}
			return finishes("Looked.")(last, r)
		},
	}
	if _, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look around"}); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t)
	if st.End != runtime.Stopped || st.Steps != 1 || !st.Continuable || len(h.api.requests()) != 1 {
		t.Fatalf("status: %+v, %d requests", st, len(h.api.requests()))
	}
	if got := st.Log[len(st.Log)-1]; got.Tool != "phone_observe" || got.Status != "stopped" {
		t.Fatalf("log: %+v", st.Log)
	}
	if tv := h.task(t); tv.State != gateway.TaskStopped {
		t.Fatalf("task: %+v", tv)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Go on", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h.wait(t); st.End != runtime.Done || st.Continues != 1 {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	whole(t, reqs[1])
}

// A task stopped while a tool waits for the person ends with the calls that
// never ran answered as not run, and the guide of the screen one of them
// showed goes with the next request, once.
func TestLoopCancelMidTurn(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 20 * time.Millisecond })
	h.api.turns = []turn{
		calls(tool("t1", "phone_launch", map[string]any{"app": "Calculator"}),
			tool("t2", "phone_handoff", map[string]any{"reason": "Please unlock"}),
			tool("t3", "phone_observe", nil)),
		finishes("Opened Calculator."),
	}
	if _, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Open Calculator"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the handoff", func() bool { st, _ := h.conv(t, "pixel"); return st.Waiting == WaitHandoff })
	h.g.Stop("pixel")
	h.r.Stop("pixel")
	st := h.wait(t)
	if st.End != runtime.Stopped || st.Steps != 2 || !st.Continuable || st.Waiting != "" || len(h.api.requests()) != 1 {
		t.Fatalf("status: %+v, %d requests", st, len(h.api.requests()))
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Go on", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h.wait(t); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	r := h.api.requests()[1]
	whole(t, r)
	ids, results, texts := lastBlocks(t, r)
	if strings.Join(ids, " ") != "t1 t2 t3" || !strings.HasPrefix(resultText(results["t1"]), "settled") || results["t1"]["is_error"] == true {
		t.Fatalf("results: %v", results)
	}
	for _, id := range []string{"t2", "t3"} {
		if text := resultText(results[id]); !strings.HasPrefix(text, "error: not_run") || results[id]["is_error"] != true {
			t.Errorf("%s: %v", id, results[id])
		}
	}
	text := strings.Join(texts, "\n\n")
	if !strings.Contains(text, "The task had ended") || strings.Count(r.raw, "Automan's guide to Calculator") != 1 {
		t.Fatalf("text after the results:\n%s", text)
	}
}

// A limit that ends the task between the model's answer and its calls, or
// during them, leaves the conversation whole for Continue: each call of the
// turn has a result, and the limits count anew.
func TestLoopContinueAfterALimit(t *testing.T) {
	twoCalls := func(tokens int64) turn {
		return func(string, *http.Request) any {
			return message("tool_use", tokens, use("a", "phone_observe", nil), use("b", "phone_observe", nil))
		}
	}
	for _, tc := range []struct {
		name  string
		cfg   Config
		end   runtime.End
		turns []turn
		setup func(h *harness)
	}{
		{"cost", Config{Provider: providers.Anthropic, MaxCost: 2}, runtime.CostLimit, []turn{
			func(string, *http.Request) any { return message("tool_use", 300_000, use("x", "phone_observe", nil)) },
			twoCalls(300_000)}, nil},
		{"time after an answer", Config{Provider: providers.Anthropic, MaxTime: 300 * time.Millisecond}, runtime.TimeLimit, []turn{twoCalls(100)}, func(h *harness) {
			// The budget ends right after the answer, before its calls.
			h.r.opt.Notify = func() {
				if st, ok := h.conv(t, "pixel"); ok && st.Running() && st.Tokens > 0 && st.Continues == 0 {
					time.Sleep(time.Until(st.Started.Add(st.Config.MaxTime)))
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if tc.setup != nil {
				tc.setup(h)
			}
			h.api.turns = append(tc.turns, finishes("Looked."))
			if st := h.run(t, tc.cfg, "Look around"); st.End != tc.end || !st.Continuable {
				t.Fatalf("status: %+v", st)
			}
			n := len(h.api.requests())
			if err := h.r.Continue(convID(t, h.r, "pixel"), "Go on", nil, Extra{}); err != nil {
				t.Fatal(err)
			}
			st := h.wait(t)
			if st.End != runtime.Done || len(h.api.requests()) != n+1 {
				t.Fatalf("status: %+v, %d requests", st, len(h.api.requests()))
			}
			r := h.api.requests()[n]
			whole(t, r)
			ids, results, texts := lastBlocks(t, r)
			if strings.Join(ids, " ") != "a b" || len(texts) != 1 || !strings.Contains(texts[0], "The task had ended") {
				t.Fatalf("ids %v, texts %q", ids, texts)
			}
			for _, id := range ids {
				if !strings.HasPrefix(resultText(results[id]), "error: not_run") {
					t.Errorf("%s: %v", id, results[id])
				}
			}
		})
	}
}

// The nudge comes once in a task, not once in a silence: the model that
// goes on with its tools after it and then writes again ends the task with
// what it wrote, which Activity shows as the reason.
func TestLoopNudgeOnce(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []turn{
		writes("Which phone?"),
		func(last string, r *http.Request) any {
			if last != nudge {
				t.Errorf("nudge: %q", last)
			}
			return calls(tool("t1", "phone_observe", nil))(last, r)
		},
		writes("I am stuck."),
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Do the thing")
	if st.End != runtime.Failed || st.Summary != "I am stuck." || st.Steps != 1 || !st.Continuable || len(h.api.requests()) != 3 {
		t.Fatalf("status: %+v, %d requests", st, len(h.api.requests()))
	}
	tv := h.task(t)
	if o, s := released(t, tv); tv.State != gateway.TaskFailed || o != "failed" || s != "Couldn't finish: I am stuck." {
		t.Fatalf("task %s, released %q %q", tv.State, o, s)
	}
}

// Calls that are not steps: finish, remember, a bad call and an unknown
// tool. A call that is one does not run once the limit of steps is reached,
// and the phone never gets it.
func TestLoopStepsCountPhoneTools(t *testing.T) {
	launch := func(id string) call { return tool(id, "phone_launch", map[string]any{"app": "Dinely"}) }
	launches := func(h *harness) int {
		n := 0
		for _, in := range h.dev.Inputs() {
			if in.Kind == "launch" {
				n++
			}
		}
		return n
	}
	remember := func(id string) call {
		return tool(id, rememberName, map[string]any{"kind": "learned", "text": "Reorder from the Orders tab"})
	}
	t.Run("finish after the last step", func(t *testing.T) {
		h := newHarness(t)
		mem, _ := OpenMemories("")
		h.r.opt.Memories = mem
		h.api.turns = []turn{calls(remember("r1"), launch("l1"), tool("u", "phone_nothing", nil), remember("r2"),
			finishCall("f", "done", "Opened it."))}
		st := h.run(t, Config{Provider: providers.Anthropic, MaxSteps: 1}, "Open Dinely")
		if st.End != runtime.Done || st.Steps != 1 || launches(h) != 1 || len(st.Suggested) != 1 {
			t.Fatalf("status: %+v, %d launches", st, launches(h))
		}
	})
	t.Run("the next step does not run", func(t *testing.T) {
		h := newHarness(t)
		mem, _ := OpenMemories("")
		h.r.opt.Memories = mem
		h.api.turns = []turn{calls(launch("l1"), remember("r1"), launch("l2"), finishCall("f", "done", "Opened it."))}
		st := h.run(t, Config{Provider: providers.Anthropic, MaxSteps: 1}, "Open Dinely")
		if st.End != runtime.StepLimit || st.Steps != 1 || launches(h) != 1 || len(st.Suggested) != 1 || len(h.api.requests()) != 1 {
			t.Fatalf("status: %+v, %d launches, %d requests", st, launches(h), len(h.api.requests()))
		}
	})
}

// Each end of a task as the agent that handed it over reads it with
// phone_task_wait, and as Activity records it: the word of its status, the
// summary of what Automan ended itself, and the End of the Runner's own
// Status, which keeps the summary empty for the ends Automan writes.
func TestLoopLimitEndsAsAgentsRead(t *testing.T) {
	observe := func(string, *http.Request) any { return message("tool_use", 100, use("t", "phone_observe", nil)) }
	for _, tc := range []struct {
		name     string
		cfg      Config
		turn     turn
		end      runtime.End
		limit    string
		released string
	}{
		{"steps", Config{Provider: providers.Anthropic, MaxSteps: 2}, observe, runtime.StepLimit, "steps", "Stopped: reached the limit of 2 steps."},
		{"cost", Config{Provider: providers.Anthropic, MaxCost: 2}, func(string, *http.Request) any {
			return message("tool_use", 300_000, use("t", "phone_observe", nil))
		}, runtime.CostLimit, "cost", "Stopped: reached the limit of US$2.00."},
		{"time", Config{Provider: providers.Anthropic, MaxTime: 100 * time.Millisecond}, func(string, *http.Request) any {
			time.Sleep(60 * time.Millisecond)
			return message("tool_use", 100, use("t", "phone_observe", nil))
		}, runtime.TimeLimit, "time", "Stopped: reached the limit of 0 minutes."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, func(o *gateway.Options) { o.TrustNewAgents = true })
			h.api.turns = []turn{tc.turn}
			a := h.agent(t, "claude-code", tc.cfg, true)
			text, _ := a.call(t, "phone_task_run", map[string]any{"task": "Look around"})
			id := taskID(t, text)
			text = a.waitEnd(t, id)
			if !strings.HasPrefix(text, "limit_reached · task_id: "+id+" · Pixel 9 · limit: "+tc.limit+" · steps: ") ||
				!strings.Contains(text, "ended with what it had done. "+tc.released) {
				t.Fatalf("wait:\n%s", text)
			}
			st, _ := h.conv(t, "pixel")
			if st.End != tc.end || st.Summary != "" || !st.Continuable || st.Ended.IsZero() {
				t.Fatalf("status: %+v", st)
			}
			tv := h.task(t)
			if o, s := released(t, tv); tv.State != gateway.TaskFailed || o != "failed" || s != tc.released {
				t.Fatalf("task %s, released %q %q", tv.State, o, s)
			}
		})
	}
}

// Continue reads the API key again, by the key name of the task's own
// service, so a key the person fixed after a bad one is the one it uses, and
// a task whose first request the service refused goes on from its
// conversation.
func TestLoopContinueReadsTheKeyAgain(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	var asked []string
	h.r.opt.Key = func(_ context.Context, name string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, name)
		return h.keys[name], nil
	}
	h.keys[providers.Anthropic] = "sk-ant-wrong"
	h.api.turns = []turn{
		func(string, *http.Request) any {
			h.keys[providers.Anthropic] = testKey
			return apiFailure{401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`}
		},
		finishes("Looked."),
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Look around")
	if st.End != runtime.BadKey || !st.Continuable || st.Steps != 0 {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "I fixed the key", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h.wait(t); st.End != runtime.Done || st.Continues != 1 {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 2 || reqs[0].header.Get("Authorization") != "Bearer sk-ant-wrong" || reqs[1].header.Get("Authorization") != "Bearer "+testKey {
		t.Fatalf("%d requests: %v", len(reqs), reqs[len(reqs)-1].header)
	}
	whole(t, reqs[1])
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(asked, " ") != "anthropic anthropic" {
		t.Fatalf("keys asked for: %v", asked)
	}
	// What the person said and the task's first words reach the model once.
	if n := strings.Count(reqs[1].raw, "<task>"); n != 1 {
		t.Fatalf("the task is in the second request %d times", n)
	}
}

// What can and cannot be continued: an ended conversation, also after
// another one ran on its phone, but not while another runs there, and never
// one that does not exist. Holding more than the phone's latest takes
// transcripts (held.go).
func TestLoopContinueAndAnother(t *testing.T) {
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir = t.TempDir() })
	h.api.turns = []turn{writes("Which phone?"), writes("I cannot tell."), finishes("Looked.")}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Do the thing")
	first := st.ID
	if st.End != runtime.Failed || !st.Continuable {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue(first, "Look around", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h.wait(t); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue("t000000000000", "Again", nil, Extra{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("continue what does not exist: %v", err)
	}
	asked := make(chan struct{})
	h.api.turns = []turn{func(_ string, r *http.Request) any {
		close(asked)
		<-r.Context().Done()
		return nil
	}}
	second, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Wait"})
	if err != nil {
		t.Fatal(err)
	}
	<-asked
	if err := h.r.Continue(first, "Again", nil, Extra{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("continue while another runs on the phone: %v", err)
	}
	h.g.Stop("pixel")
	h.r.Stop("pixel")
	h.wait(t)
	h.api.turns = []turn{finishes("Again.")}
	if err := h.r.Continue(first, "Again", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h.wait(t); st.ID != first || st.End != runtime.Done || st.Continues != 2 {
		t.Fatalf("status: %+v", st)
	}
	if s, ok := h.r.Conversation(second); !ok || s.End != runtime.Stopped {
		t.Fatalf("the other: %+v, %v", s, ok)
	}
}

// Notify fires for each change of a task, with the status as it is by then:
// as it starts, with each step, when a message waits, is edited or taken
// back, and as the task ends (with its End set).
func TestLoopNotify(t *testing.T) {
	h := newHarness(t)
	type seen struct {
		running bool
		steps   int
		pending int
		end     runtime.End
		version int
	}
	var mu sync.Mutex
	var log []seen
	h.r.opt.Notify = func() {
		// The status is read under the lock, so the log keeps the order of
		// the reads.
		mu.Lock()
		defer mu.Unlock()
		st, ok := h.conv(t, "pixel")
		if !ok {
			log = append(log, seen{})
			return
		}
		log = append(log, seen{st.Running(), st.Steps, len(st.Pending), st.End, st.Version})
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(log) }
	h.api.turns = []turn{
		then(func() {
			before := count()
			m, _ := h.r.Steer(convID(t, h.r, "pixel"), "Be quick", nil, Extra{})
			if count() <= before {
				t.Error("no notification for a message")
			}
			before = count()
			h.r.Edit(convID(t, h.r, "pixel"), m.ID, "Be very quick")
			if count() <= before {
				t.Error("no notification for an edit")
			}
			before = count()
			h.r.Withdraw(convID(t, h.r, "pixel"), m.ID)
			if count() <= before {
				t.Error("no notification for a withdrawn message")
			}
		}, calls(tool("t1", "phone_observe", nil))),
		finishes("Looked."),
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Look around")
	if st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(log) < 6 {
		t.Fatalf("%d notifications: %+v", len(log), log)
	}
	if first := log[0]; !first.running || first.steps != 0 || first.end != runtime.Running {
		t.Errorf("first: %+v", first)
	}
	var sawStep, sawPending bool
	for i, s := range log[:len(log)-1] {
		sawStep = sawStep || s.steps == 1
		sawPending = sawPending || s.pending == 1
		// The versions of the status only grow.
		if next := log[i+1]; s.version != 0 && next.version != 0 && next.version < s.version {
			t.Errorf("versions went back: %+v then %+v", s, next)
		}
	}
	if !sawStep || !sawPending {
		t.Errorf("a step seen %v, a message seen %v: %+v", sawStep, sawPending, log)
	}
	// The last notification is the end.
	if end := log[len(log)-1]; end.running || end.end != runtime.Done || end.steps != 1 {
		t.Errorf("the end: %+v", end)
	}
	// No notification shows an ended task whose End is not set yet.
	for _, s := range log {
		if !s.running && s.end == runtime.Running && s != (seen{}) {
			t.Errorf("ended without an End: %+v", s)
		}
	}
}

// The task an agent follows, as the MCP server reads it (mcp.Tasks, which
// phone_task_status, phone_task_wait and phone_task_list answer from): its
// numbers, its log, and the version that Wait keeps for the changes since.
// An agent sees only its own tasks, the newest first.
func TestLoopTasksAsAgentsRead(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.TrustNewAgents = true })
	tasks := h.r.ForAgents(func() (Config, bool) { return Config{Provider: providers.Anthropic}, true })
	const who = "Claude Code"
	asked, release := make(chan struct{}), make(chan struct{})
	h.api.turns = []turn{
		func(string, *http.Request) any {
			close(asked)
			<-release
			return message("tool_use", 1000, use("t1", "phone_observe", nil))
		},
		finishes("Looked."),
		finishes("Looked again."),
	}
	task, err := tasks.Run(mcp.TaskRequest{Agent: gateway.AgentInfo{Name: who}, Device: "pixel", Task: "Look around"})
	if err != nil {
		t.Fatal(err)
	}
	if !task.Running() || task.Device != "pixel" || task.Task != "Look around" || task.Model != "claude-opus-5-5" || task.MaxSteps != DefaultMaxSteps ||
		task.MaxTime != DefaultMaxTime || task.MaxCost != DefaultMaxCost || !task.Priced || task.Steps != 0 || task.First != 1 {
		t.Fatalf("task as it starts: %+v", task)
	}
	<-asked
	// The model is asked: nothing changes until it answers or someone writes.
	task, ok := tasks.Task(who, task.ID)
	if !ok {
		t.Fatal("task not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	same, err := tasks.Wait(ctx, who, task.ID, task.Version)
	cancel()
	if err != nil || same.Version != task.Version || !same.Running() {
		t.Fatalf("wait with nothing new: %+v, %v", same, err)
	}
	if _, err := tasks.Steer(who, task.ID, "Mind the cart"); err != nil {
		t.Fatal(err)
	}
	changed, err := tasks.Wait(context.Background(), who, task.ID, task.Version)
	if err != nil || changed.Version <= task.Version || changed.Pending != 1 {
		t.Fatalf("wait after a message: %+v, %v", changed, err)
	}
	close(release)
	// Following by version never goes back, and ends with the task.
	last := changed
	for last.Running() {
		next, err := tasks.Wait(context.Background(), who, task.ID, last.Version)
		if err != nil {
			t.Fatal(err)
		}
		if next.Version < last.Version || next.Steps < last.Steps {
			t.Fatalf("went back: %+v then %+v", last, next)
		}
		last = next
	}
	if last.End != "done" || last.Summary != "Looked." || last.Steps != 1 || last.Pending != 0 || last.Continues != 0 || last.Tokens <= 0 || last.Cost <= 0 ||
		last.Waiting != "" || last.Ended.IsZero() || last.Elapsed <= 0 {
		t.Fatalf("task as it ends: %+v", last)
	}
	var log []string
	for _, s := range last.Log {
		log = append(log, s.Tool+" "+s.Status+" "+s.Note)
	}
	if want := "phone_observe settled |person_message read Mind the cart"; strings.Join(log, "|") != want || last.First != 1 {
		t.Fatalf("log: %q, first %d", log, last.First)
	}
	if last.Log[1].From != who {
		t.Fatalf("who said it: %+v", last.Log[1])
	}

	// Another agent finds none of it.
	if _, ok := tasks.Task("Codex", task.ID); ok {
		t.Fatal("another agent's task")
	}
	if _, err := tasks.Wait(context.Background(), "Codex", task.ID, 0); err == nil {
		t.Fatal("another agent's wait")
	}
	if got := tasks.List("Codex"); len(got) != 0 {
		t.Fatalf("another agent's list: %+v", got)
	}

	// Continued by its agent, it is the same task, counted again.
	if _, err := tasks.Steer(who, task.ID, "Once more"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the continued task to end", func() bool { s, _ := tasks.Task(who, task.ID); return !s.Running() && s.Continues == 1 })
	again, _ := tasks.Task(who, task.ID)
	if again.End != "done" || again.Summary != "Looked again." || again.Steps != 1 || again.Version <= last.Version {
		t.Fatalf("task continued: %+v", again)
	}

	// A new task of the same agent is listed first.
	second, err := tasks.Run(mcp.TaskRequest{Agent: gateway.AgentInfo{Name: who}, Device: "pixel", Task: "Look again"})
	if err != nil {
		t.Fatal(err)
	}
	list := tasks.List(who)
	if len(list) != 2 || list[0].ID != second.ID || list[1].ID != task.ID {
		t.Fatalf("list: %+v", list)
	}
}

// A scheduled run nobody started has no phone_handoff and keeps
// phone_request_approval, and an approval nobody answers in time is a
// denial the model reads like any other, with no tap on the phone. A person's
// message to it is read as in any task, and changes nothing about it.
func TestLoopScheduledUnattended(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) {
		o.MaxBlock = 20 * time.Millisecond
		o.ApprovalTimeout = 150 * time.Millisecond
	})
	h.dev.Show("cart")
	h.api.turns = []turn{
		then(func() { h.r.Steer(convID(t, h.r, "pixel"), "Be careful with the order", nil, Extra{}) },
			callsFrom(func(last string) []call { return []call{placeOrder(t, "t1", last)} })),
		func(last string, r *http.Request) any {
			if !strings.HasPrefix(last, "approval_denied") {
				t.Errorf("an approval nobody answered:\n%s", last)
			}
			return calls(finishCall("f", "failed", "Skipped the order: nobody approved it."))(last, r)
		},
	}
	if _, err := h.r.StartScheduled(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Order lunch"}, Scheduled{Unattended: true}); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t)
	if st.End != runtime.Failed || st.Steps != 1 || taps(h.dev) != 0 || st.Scheduled == nil || !st.Scheduled.Unattended {
		t.Fatalf("status: %+v, %d taps", st, taps(h.dev))
	}
	reqs := h.api.requests()
	names := map[string]bool{}
	for _, tl := range reqs[0].body["tools"].([]any) {
		names[tl.(map[string]any)["name"].(string)] = true
	}
	if names["phone_handoff"] || !names["phone_request_approval"] || !names[finishName] {
		t.Fatalf("tools: %v", names)
	}
	if text := automanText(t, reqs[1]); !strings.Contains(text, "<message>\nBe careful with the order\n</message>") {
		t.Fatalf("the message: %s", text)
	}
	if st.Waited != 0 { // the gateway denies an unattended payment at once
		t.Fatalf("waited %v", st.Waited)
	}
	tv := h.task(t)
	if o, _ := released(t, tv); tv.State != gateway.TaskFailed || o != "failed" {
		t.Fatalf("task %s, released %q", tv.State, o)
	}
}

// A guide and a message that wait for the same request come in one text
// after the results, the guide first and the message last.
func TestLoopGuideAndMessageShareARequest(t *testing.T) {
	h := newHarness(t)
	h.dev.OnInput(func(in demo.Input) {
		if in.Kind == "launch" {
			h.r.Steer(convID(t, h.r, "pixel"), "Use the dark theme", nil, Extra{})
		}
	})
	h.api.turns = []turn{
		calls(tool("t1", "phone_launch", map[string]any{"app": "Calculator"})),
		finishes("Done."),
	}
	if st := h.run(t, Config{Provider: providers.Anthropic}, "Open Calculator"); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	r := h.api.requests()[1]
	whole(t, r)
	ids, _, texts := lastBlocks(t, r)
	if strings.Join(ids, " ") != "t1" || len(texts) != 1 {
		t.Fatalf("ids %v, texts %q", ids, texts)
	}
	guide, msg := strings.Index(texts[0], "Automan's guide to Calculator"), strings.Index(texts[0], "<message>\nUse the dark theme\n</message>")
	if guide < 0 || msg < guide {
		t.Fatalf("guide at %d, message at %d:\n%s", guide, msg, texts[0])
	}
}
