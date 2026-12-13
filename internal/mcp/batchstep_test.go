package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/gateway"
)

// phone_batch's steps can decide by the screen (GitHub issue #277): the
// schema offers what they take, a skipped step says so on its status line,
// and a find that matches nothing stops the batch with an error.
func TestBatchStepsDecideByScreen(t *testing.T) {
	h := newHarness(t)
	c := h.connect(t, "claude-code")
	tools, err := c.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "phone_batch" {
			continue
		}
		schema, _ := json.Marshal(tool.InputSchema)
		for _, s := range []string{`"wait_for"`, `"find"`, `"role"`, `"switch"`, `"if_shown"`, `"if_not_shown"`, `"if_on"`,
			`"if_off"`, `"until"`, `"max_swipes"`, `"maximum":30`, `"any"`, `"gone"`, `"area"`, `"timeout_ms"`, `"maximum":45000`} {
			if !strings.Contains(string(schema), s) {
				t.Fatalf("phone_batch schema misses %s: %s", s, schema)
			}
		}
	}

	c.call(t, "phone_connect", map[string]any{"task": "Wi-Fi"})
	text, isErr := c.call(t, "phone_batch", map[string]any{"steps": []any{
		map[string]any{"tool": "launch", "app": "Settings"},
		map[string]any{"tool": "tap", "find": "Wi-Fi", "if_off": "Wi-Fi"}, // it is on
		map[string]any{"tool": "wait_for", "text": "About phone", "timeout_ms": 1000},
		map[string]any{"tool": "swipe", "direction": "up", "until": "Bluetooth", "max_swipes": 5},
	}})
	if isErr || !strings.HasPrefix(text, "settled") || !strings.Contains(text, "step 2: settled · skipped · ") ||
		!strings.Contains(text, "Skipped: the switch [") || !strings.Contains(text, "step 4: settled · ") ||
		strings.Count(text, "matched: true") != 2 {
		t.Fatalf("batch:\n%s", text)
	}
	for _, in := range h.dev.Inputs() {
		if in.Kind == "tap" || in.Kind == "swipe" {
			t.Fatalf("inputs: %+v", h.dev.Inputs())
		}
	}

	text, isErr = c.call(t, "phone_batch", map[string]any{"steps": []any{
		map[string]any{"tool": "tap", "find": "Airplane mode", "role": "switch"},
		map[string]any{"tool": "key", "key": "home"},
	}})
	if !isErr || !strings.HasPrefix(text, "error: not_found") || !strings.Contains(text, "Stopped at step 1 of 2.") ||
		!strings.Contains(text, "No element labelled “Airplane mode” with role switch is on the screen.") {
		t.Fatalf("batch:\n%s", text)
	}
	if text, isErr = c.call(t, "phone_batch", map[string]any{"steps": []any{
		map[string]any{"tool": "tap", "find": "  "},
	}}); !isErr || !strings.Contains(text, "step 1: find, until and the conditions need a text that is not blank.") {
		t.Fatalf("blank find:\n%s", text)
	}
}

// Every session's phone_batch result carries the outcome of each step that
// ran in its _meta, in order: an app step's approval_id among them.
func TestBatchStepsMeta(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 20 * time.Millisecond })
	c := h.connect(t, "claude-code")
	tools, err := c.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "phone_batch" {
			continue
		}
		schema, _ := json.Marshal(tool.InputSchema)
		for _, s := range []string{`"phone_app"`, `"action"`, `"enum":["stop","clear","uninstall"]`} {
			if !strings.Contains(string(schema), s) {
				t.Fatalf("phone_batch schema misses %s: %s", s, schema)
			}
		}
	}
	steps := func(res *sdk.CallToolResult) []BatchStepMeta {
		t.Helper()
		b, _ := json.Marshal(res.Meta[MetaKey])
		var m KeptMeta
		if err := json.Unmarshal(b, &m); err != nil || m.Kept != "" {
			t.Fatalf("_meta %+v", res.Meta)
		}
		for i, st := range m.Steps {
			if stops := st.Outcome == "missed" || st.Outcome == "unchanged" || st.Outcome == "failed"; stops != (st.Message != "") {
				t.Fatalf("step %d message %q", i+1, st.Message)
			}
			m.Steps[i].Message = ""
		}
		return m.Steps
	}

	c.call(t, "phone_connect", map[string]any{"task": "Clean up"})
	res := callResult(t, c.cs, "phone_batch", map[string]any{"steps": []any{
		map[string]any{"tool": "key", "key": "home"},
		map[string]any{"tool": "key", "key": "back", "if_shown": "Nothing like this"},
		map[string]any{"tool": "phone_app", "action": "uninstall", "app": "Dinely"},
		map[string]any{"tool": "launch", "app": "Settings"},
	}})
	got := steps(res)
	if len(got) != 3 || got[0] != (BatchStepMeta{Status: "settled", Outcome: "done"}) ||
		got[1] != (BatchStepMeta{Status: "settled", Outcome: "skipped"}) ||
		got[2].Status != "approval_pending" || got[2].Outcome != "pending" || !strings.HasPrefix(got[2].ApprovalID, "ap_") || got[2].Error != "" {
		t.Fatalf("steps %+v\n%s", got, textOf(res))
	}
	if err := h.g.Decide(got[2].ApprovalID, gateway.AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	res = callResult(t, c.cs, "phone_batch", map[string]any{"steps": []any{
		map[string]any{"tool": "app", "action": "uninstall", "app": "Dinely", "approval_id": got[2].ApprovalID},
		map[string]any{"tool": "app", "action": "stop", "app": "Dinely"},
		map[string]any{"tool": "key", "key": "home"},
	}})
	if got := steps(res); len(got) != 2 || got[0] != (BatchStepMeta{Status: "settled", Outcome: "done"}) ||
		got[1] != (BatchStepMeta{Error: "not_found", Outcome: "failed"}) {
		t.Fatalf("steps %+v\n%s", got, textOf(res))
	}

	// Steps that settle but do not find what they look for.
	for _, step := range []map[string]any{
		{"tool": "wait_for", "text": "Download complete", "timeout_ms": 300},
		{"tool": "swipe", "direction": "up", "until": "Nothing like this", "max_swipes": 1},
	} {
		res := callResult(t, c.cs, "phone_batch", map[string]any{"steps": []any{step, map[string]any{"tool": "key", "key": "home"}}})
		if got := steps(res); len(got) != 1 || got[0] != (BatchStepMeta{Status: "settled", Outcome: "missed"}) {
			t.Fatalf("%v: steps %+v\n%s", step, got, textOf(res))
		}
	}
	res = callResult(t, c.cs, "phone_batch", map[string]any{"steps": []any{map[string]any{"tool": "tap", "find": "Nothing like this"}}})
	if got := steps(res); len(got) != 1 || got[0] != (BatchStepMeta{Error: "not_found", Outcome: "missed"}) {
		t.Fatalf("find: steps %+v\n%s", got, textOf(res))
	}

	// A step the call's budget cut short.
	h = newHarness(t, func(o *gateway.Options) { o.CallBudget = time.Second })
	c = h.connect(t, "claude-code")
	c.call(t, "phone_connect", map[string]any{"task": "Wait"})
	res = callResult(t, c.cs, "phone_batch", map[string]any{"steps": []any{
		map[string]any{"tool": "wait_for", "text": "Download complete", "timeout_ms": 5000},
		map[string]any{"tool": "key", "key": "home"},
	}})
	if got := steps(res); len(got) != 1 || got[0] != (BatchStepMeta{Status: "settled", Outcome: "cut"}) {
		t.Fatalf("cut: steps %+v\n%s", got, textOf(res))
	}
}
