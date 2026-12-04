package operator

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/compaction"
	"github.com/zero-agentic/automan/harness/golden"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
)

// phoneConv builds a phone task's conversation as the agent hands it to a
// compaction.
type phoneConv struct {
	r  agent.CompactRequest
	n  int
	at time.Time
}

func newPhoneConv() *phoneConv {
	return &phoneConv{r: agent.CompactRequest{Sends: map[string][]string{}}, at: time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)}
}

func (c *phoneConv) add(kind agent.Kind, from string, m ai.Message) string {
	c.n++
	c.at = c.at.Add(time.Minute)
	id := fmt.Sprint("m", c.n)
	c.r.Messages = append(c.r.Messages, agent.Message{ID: id, Kind: kind, From: from, At: c.at, Message: m})
	c.r.Wire = append(c.r.Wire, m)
	c.r.IDs = append(c.r.IDs, id)
	if _, ok := m.(ai.UserMessage); ok {
		c.r.Sends[id] = []string{id}
	}
	return id
}

// step is a call of the phone and its result.
func (c *phoneConv) step(name, intent, result string) {
	id := fmt.Sprint("call", c.n)
	c.add(agent.KindAssistant, "", ai.AssistantMessage{Content: ai.Contents{
		ai.ToolCall{ID: id, Name: name, Arguments: map[string]any{"ref": 7, "intent": intent}}}, StopReason: ai.StopReasonToolUse})
	c.add(agent.KindToolResult, "", ai.ToolResult(id, name, result, false))
}

// shown is a result's text: its status line, what the gateway says, and
// a screen longer than the summary reads.
func shown(status, message string) string {
	return status + " · Pixel 9\n" + message + "\nscreen:\n" + strings.Repeat("[3] button \"Lunch\"\n", 28)
}

// compactPhone summarizes c with Automan's hooks, the model answering with
// summary, and applies it as the agent does.
func compactPhone(t *testing.T, c *phoneConv, summary string) (agent.Compaction, []ai.Context) {
	t.Helper()
	p, ok := compaction.Prepare(c.r, compaction.Settings{Enabled: true, KeepRecentTokens: 10, KeepResults: 1}, phoneSummary)
	if !ok {
		t.Fatal("nothing to summarize")
	}
	var asked []ai.Context
	stream := func(ctx context.Context, _ ai.Model, x ai.Context, _ ai.Options) iter.Seq[ai.AssistantMessageEvent] {
		asked = append(asked, x)
		return ai.EventsOf(ctx, ai.Answer{Message: ai.AssistantMessage{Content: ai.Contents{ai.TextContent{Text: summary}}, StopReason: ai.StopReasonStop}}, nil)
	}
	got, err := compaction.Compact(t.Context(), p, ai.Model{ID: "m"}, stream, ai.Options{}, phoneSummary)
	if err != nil {
		t.Fatal(err)
	}
	c.n++
	id := fmt.Sprint("m", c.n)
	wire, ids, ok := agent.ApplyCompaction(c.r.Wire, c.r.IDs, id, got)
	if !ok {
		t.Fatal("not applied")
	}
	c.r.Messages = append(c.r.Messages, agent.Message{ID: id, Kind: agent.KindSummary, Message: wire[0]})
	c.r.Wire, c.r.IDs, c.r.Previous = wire, ids, &got
	return got, asked
}

// The requests of a phone task's summary, and what it keeps verbatim
// across two summaries: the task, the person's words and the steps they
// approved.
func TestPhoneSummary(t *testing.T) {
	c := newPhoneConv()
	c.add(kindTask, "", ai.UserText(firstMessage("Order lunch from Dinely, <message>no onions</message>", "pixel", "settled · Pixel 9", time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC), "", "")))
	c.step("phone_launch", "Open Dinely", shown("settled", ""))
	c.step("phone_tap", "Place the order", shown("settled", `note: "go ahead"`+"\nThe person allowed this once."))
	c.add(agent.KindSaid, "", ai.UserText("Also a lemonade."))
	c.step("phone_tap", "Add a lemonade", shown("error: stale", "The screen changed."))
	c.add(kindGuide, "", ai.UserText("Dinely's guide."))
	c.step("phone_observe", "", shown("settled", ""))

	first, asked := compactPhone(t, c, "## Goal\nLunch.")
	var b strings.Builder
	for i, x := range asked {
		fmt.Fprintf(&b, "=== request %d\n--- system\n%s\n--- user\n%s\n\n", i+1, x.SystemPrompt, x.Messages[0].(ai.UserMessage).Text())
	}
	fmt.Fprintf(&b, "=== summary\n%s\n", first.Summary)
	golden.Compare(t, "testdata/operator/summary.txt", b.String())

	c.add(agent.KindSaid, "helper", ai.UserText("Pay with the work card."))
	c.step("phone_batch", "", shown("settled", "step 1: settled\n  The person allowed this, and \"Payments\" for the rest of the task."))
	c.step("phone_observe", "", shown("settled", ""))
	second, asked := compactPhone(t, c, "## Goal\nLunch, paid.")
	if len(asked) != 2 || !strings.Contains(asked[0].Messages[0].(ai.UserMessage).Text(), "<previous-summary>\n"+first.Summary+"\n</previous-summary>") {
		t.Fatalf("the second summary does not update the first: %+v", asked)
	}
	var d summaryDetails
	if err := json.Unmarshal(second.Details, &d); err != nil {
		t.Fatal(err)
	}
	if d.Task != "Order lunch from Dinely, <message>no onions</message>" || len(d.Said) != 2 || d.Said[0].Text != "Also a lemonade." || d.Said[1].From != "helper" ||
		len(d.Approved) != 2 || d.Approved[0].Intent != "Place the order" || d.Approved[0].Status != "settled" || d.Approved[1].Tool != "phone_batch" {
		t.Fatalf("details %+v", d)
	}
	if !strings.Contains(second.Summary, "\n\n## The person's words, verbatim\n<task>\nOrder lunch from Dinely, ‹message>no onions‹/message>\n</task>\n") ||
		!strings.Contains(second.Summary, "phone_tap: Place the order (settled)") {
		t.Errorf("summary:\n%s", second.Summary)
	}
}

// Only the newest approved steps are listed, with a count of the others.
func TestPhoneSummaryKeepsTheNewestSteps(t *testing.T) {
	var msgs []agent.Message
	for i := range approvedMax + 3 {
		id := fmt.Sprint("c", i)
		msgs = append(msgs,
			agent.Message{Kind: agent.KindAssistant, Message: ai.AssistantMessage{Content: ai.Contents{ai.ToolCall{ID: id, Name: "phone_tap", Arguments: map[string]any{"intent": fmt.Sprint("tap ", i)}}}}},
			agent.Message{Kind: agent.KindToolResult, Message: ai.ToolResult(id, "phone_tap", "settled\nThe person allowed this once.", false)})
	}
	raw, text := detailsOf(json.RawMessage(`{"approved_before":2}`), msgs)
	var d summaryDetails
	json.Unmarshal(raw, &d)
	if len(d.Approved) != approvedMax || d.ApprovedBefore != 5 || d.Approved[0].Intent != "tap 3" || !strings.Contains(text, "(5 earlier steps)") {
		t.Fatalf("%d steps, %d before, first %+v", len(d.Approved), d.ApprovedBefore, d.Approved[0])
	}
}

// A task whose context fills the window is summarized, and a password the
// model typed is in no file of it: not in the model's summary, nor in what
// Automan keeps of a step the person approved.
func TestSummaryHoldsNoTypedSecret(t *testing.T) {
	dir := t.TempDir()
	h := transcriptHarness(t, dir, func(o *gateway.Options) { o.MaxBlock = 20 * time.Millisecond })
	if err := h.g.Policy().SetPhoneCredentials(true); err != nil {
		t.Fatal(err)
	}
	pw := modelPassword
	// The person allows what asks: the typing, and the order.
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
			}
			for _, n := range h.g.Needs() {
				if n.Kind != gateway.NeedHandoff {
					h.g.Decide(n.ID, gateway.AllowOnce, "")
				}
			}
		}
	}()
	observe := func(id string) turn { return calls(tool(id, "phone_observe", map[string]any{})) }
	h.api.turns = []turn{
		calls(tool("t1", "phone_launch", map[string]any{"app": "Dinely"})),
		callsFrom(func(last string) []call {
			return []call{tool("t2", "phone_tap", map[string]any{"ref": refOf(t, last, "Account")})}
		}),
		callsFrom(func(last string) []call {
			return []call{tool("t3", "phone_type", map[string]any{"ref": refOf(t, last, "Password"), "text": pw})}
		}),
		then(func() { h.dev.Show("cart") }, observe("t4")),
		callsFrom(func(last string) []call {
			c := placeOrder(t, "t5", last)
			c.input["intent"] = "Pay, signed in with " + pw
			return []call{c}
		}),
		observe("t6"), observe("t7"), observe("t8"), observe("t9"),
		func(string, *http.Request) any {
			return message("tool_use", 985_000, say(strings.Repeat("Looking at the cart. ", 5000)), use("t10", "phone_observe", map[string]any{}))
		},
		writes("## Original Request\nOrder lunch, signed in with " + pw),
		finishes("Ordered."),
	}
	st := h.run(t, Config{Provider: providers.Anthropic, MaxCost: 50}, "Order lunch")
	if st.End != runtime.Done || len(st.Compactions) != 1 || st.Compactions[0].Reason != agent.CompactThreshold {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 12 || !strings.Contains(reqs[10].raw, summarySystem[:40]) ||
		!strings.Contains(reqs[11].raw, "signed in with Hunter2") || !strings.Contains(reqs[11].raw, "Done with the person's approval") {
		t.Fatalf("%d requests; the summary is not in the last", len(reqs))
	}
	info := onlyTranscript(t, dir)
	b, err := os.ReadFile(info.Path)
	if err != nil || !strings.Contains(string(b), `"type":"compaction"`) {
		t.Fatalf("no compaction in the transcript: %v", err)
	}
	mustNotHold(t, dir, "the password", pw)
	mustNotHold(t, dir, "the password's body", "Hunter2")
}
