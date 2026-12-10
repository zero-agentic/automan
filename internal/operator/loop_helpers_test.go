package operator

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Helpers of loop_test.go, which pins what the loop of a task does as the
// person, the model and the phone see it: the requests the fake model gets,
// the Status, the End values, and the calls the demo phone receives. They
// are written against the Runner's public API so that a new Runner can
// run the same tests with its names.

// conv is the conversation the person sees on a phone: the one that runs,
// else the newest.
func (h *harness) conv(t *testing.T, device string) (Status, bool) {
	t.Helper()
	return convOf(t, h.r, device)
}

// convOf is the conversation the person sees on a phone of r: the one that
// runs, else the newest, read back when r does not hold it.
func convOf(t *testing.T, r *Runner, device string) (Status, bool) {
	t.Helper()
	if st, ok := r.Active(device); ok {
		return st, true
	}
	id, ok := r.Latest(device)
	if !ok {
		return Status{}, false
	}
	if st, ok := r.Conversation(id); ok {
		return st, true
	}
	r.Open(id)
	var st Status
	eventually(t, "the conversation opens", func() bool { st, ok = r.Conversation(id); return ok })
	return st, true
}

// convID is the id of the conversation convOf finds, "" when there is none.
func convID(t *testing.T, r *Runner, device string) string {
	t.Helper()
	st, _ := convOf(t, r, device)
	return st.ID
}

// rowOn is the row of a batch job that r holds for a phone.
func rowOn(r *Runner, device string) (Status, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ru := range r.runs {
		if s := ru.status(); s.Device == device && s.Job != "" {
			return s, true
		}
	}
	return Status{}, false
}

// noID is the error of a start.
func noID(_ string, err error) error { return err }

// A turn of the fake model.
type turn = func(last string, r *http.Request) any

// calls answers with the tool calls, in the model's order: each is a name
// and its input.
func calls(cs ...call) turn {
	return callsFrom(func(string) []call { return cs })
}

// callsFrom answers with the calls f makes of the text the request ends
// with (the last tool result: the phone's screen).
func callsFrom(f func(last string) []call) turn {
	return func(last string, _ *http.Request) any {
		var blocks []map[string]any
		for _, c := range f(last) {
			blocks = append(blocks, use(c.id, c.name, c.input))
		}
		return message("tool_use", 100, blocks...)
	}
}

type call struct {
	id, name string
	input    map[string]any
}

func tool(id, name string, input map[string]any) call { return call{id, name, input} }

func finishCall(id, outcome, summary string) call {
	return call{id, finishName, map[string]any{"outcome": outcome, "summary": summary}}
}

// finishes answers with finish.
func finishes(summary string) turn { return calls(finishCall("f", "done", summary)) }

// writes answers with text and no call.
func writes(text string) turn {
	return func(string, *http.Request) any { return message("end_turn", 100, say(text)) }
}

// then runs f as the model's turn starts, and answers as t does.
func then(f func(), t turn) turn {
	return func(last string, r *http.Request) any {
		f()
		return t(last, r)
	}
}

// poll polls cond until it holds and reports whether it did before the
// deadline, for goroutines other than the test's.
func poll(t *testing.T, what string, cond func() bool) bool {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Errorf("timed out: %s", what)
			return false
		}
	}
	return true
}

// eventually is poll for the test's own goroutine: it ends the test when
// cond does not hold in time.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	if !poll(t, what, cond) {
		t.FailNow()
	}
}

// userBlocks are the blocks of the user message at i of a Messages API
// request (a negative i counts from the last).
func userBlocks(t *testing.T, r request, i int) []map[string]any {
	t.Helper()
	msgs, _ := r.body["messages"].([]any)
	if i < 0 {
		i += len(msgs)
	}
	m, _ := msgs[i].(map[string]any)
	if m["role"] != "user" {
		t.Fatalf("message %d is %v, not the user's", i, m["role"])
	}
	var out []map[string]any
	switch c := m["content"].(type) {
	case string:
		out = append(out, map[string]any{"type": "text", "text": c})
	case []any:
		for _, b := range c {
			out = append(out, b.(map[string]any))
		}
	}
	return out
}

// resultText is the text of a tool_result block.
func resultText(b map[string]any) string {
	parts, _ := b["content"].([]any)
	var out []string
	for _, p := range parts {
		p, _ := p.(map[string]any)
		if s, ok := p["text"].(string); ok {
			out = append(out, s)
		}
	}
	if s, ok := b["content"].(string); ok {
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

// lastBlocks splits a request's last user message into the results of the
// calls (by call id, in order) and the text that follows them.
func lastBlocks(t *testing.T, r request) (ids []string, results map[string]map[string]any, texts []string) {
	t.Helper()
	results = map[string]map[string]any{}
	seenText := false
	for _, b := range userBlocks(t, r, -1) {
		switch b["type"] {
		case "tool_result":
			if seenText {
				t.Fatalf("a tool result after the text: %s", r.raw)
			}
			id, _ := b["tool_use_id"].(string)
			ids = append(ids, id)
			results[id] = b
		case "text":
			seenText = true
			s, _ := b["text"].(string)
			texts = append(texts, s)
		}
	}
	return
}

// whole fails unless a Messages API request holds a whole conversation:
// the roles alternate, and each call of the model's has its result in the
// message that follows, in order.
func whole(t *testing.T, r request) {
	t.Helper()
	msgs, _ := r.body["messages"].([]any)
	prev := ""
	for i, m := range msgs {
		m := m.(map[string]any)
		role, _ := m["role"].(string)
		if role == prev {
			t.Fatalf("two %s messages in a row at %d: %s", role, i, r.raw)
		}
		prev = role
		blocks, _ := m["content"].([]any)
		var called []string
		for _, b := range blocks {
			if b, _ := b.(map[string]any); role == "assistant" && b["type"] == "tool_use" {
				called = append(called, b["id"].(string))
			}
		}
		if len(called) == 0 {
			continue
		}
		if i+1 >= len(msgs) {
			t.Fatalf("calls %v have no answer: %s", called, r.raw)
		}
		var answered []string
		next, _ := msgs[i+1].(map[string]any)
		nb, _ := next["content"].([]any)
		for _, b := range nb {
			if b, _ := b.(map[string]any); b["type"] == "tool_result" {
				answered = append(answered, b["tool_use_id"].(string))
			}
		}
		if strings.Join(called, " ") != strings.Join(answered, " ") {
			t.Fatalf("calls %v are answered by %v: %s", called, answered, r.raw)
		}
	}
}

// taps are the taps the demo phone received.
func taps(d *demo.Device) int {
	n := 0
	for _, in := range d.Inputs() {
		if in.Kind == "tap" {
			n++
		}
	}
	return n
}

// needsApproval waits until a decision waits for the person, and returns
// it; false when none came.
func needsApproval(t *testing.T, h *harness) (gateway.NeedView, bool) {
	t.Helper()
	var n gateway.NeedView
	ok := poll(t, "an approval", func() bool {
		for _, x := range h.g.Needs() {
			if x.Kind != gateway.NeedHandoff {
				n = x
				return true
			}
		}
		return false
	})
	return n, ok
}

// placeOrder is the call of the tap on the cart's button, which the
// person must approve.
func placeOrder(t *testing.T, id, last string) call {
	return tool(id, "phone_tap", map[string]any{"ref": refOf(t, last, "Place order · $12.80")})
}

// stopPhone stops the conversation that runs on device.
func stopPhone(r *Runner, device string) {
	if st, ok := r.Active(device); ok {
		r.Stop(st.ID)
	}
}
