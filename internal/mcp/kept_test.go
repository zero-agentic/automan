package mcp

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/screen"
)

const keptPassword = "Hunter2-zq9!"

// keptHarness is a harness whose virtual phone lets agents type passwords,
// with a password field on Dinely.
func keptHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	if err := h.g.Policy().SetVirtualCredentials(true); err != nil {
		t.Fatal(err)
	}
	h.dev.SetVirtual(true)
	h.dev.SetOverlay([]screen.Element{{Role: screen.RoleInput, Label: "Password", Source: screen.SourceTree,
		States: []string{screen.StatePassword}, Bounds: screen.Rect{X: 100, Y: 1300, W: 800, H: 120}}})
	return h
}

// builtin starts a session of Automan's own agent over the in-memory
// transport, as the harness does.
func (h *harness) builtin(t *testing.T) *sdk.ClientSession {
	t.Helper()
	st, ct := sdk.NewInMemoryTransports()
	if err := h.srv.ConnectBuiltin(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	cl := sdk.NewClient(&sdk.Implementation{Name: "automan", Version: "1.0"}, nil)
	cs, err := cl.Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func callResult(t *testing.T, cs *sdk.ClientSession, tool string, args map[string]any) *sdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return res
}

func textOf(res *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// meta is the result's _meta under MetaKey, nil when there is none.
func meta(t *testing.T, res *sdk.CallToolResult) map[string]any {
	t.Helper()
	v, ok := res.Meta[MetaKey]
	if !ok {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("_meta %+v", res.Meta)
	}
	return m
}

// Automan's own agent's results carry _meta with the text as the transcript
// keeps it, and say which calls are secret; no other session's results do,
// but for a phone_batch's step outcomes.
func TestKeptMetaOnlyForTheBuiltinSession(t *testing.T) {
	h := keptHarness(t)
	own := h.builtin(t)
	if res := callResult(t, own, "phone_connect", map[string]any{"task": "Sign in"}); res.IsError {
		t.Fatalf("connect: %s", textOf(res))
	}
	launch := callResult(t, own, "phone_launch", map[string]any{"app": "Dinely"})
	m := meta(t, launch)
	if m == nil || m["kept"] != textOf(launch) || m["secret"] != nil || m["secret_steps"] != nil {
		t.Fatalf("launch: text\n%s\n_meta %+v", textOf(launch), launch.Meta)
	}
	pw := refOf(t, textOf(launch), "Password")
	res := callResult(t, own, "phone_type", map[string]any{"ref": pw, "text": keptPassword})
	if m := meta(t, res); m == nil || m["secret"] != true || strings.Contains(m["kept"].(string), keptPassword) {
		t.Fatalf("type: _meta %+v", res.Meta)
	}
	res = callResult(t, own, "phone_batch", map[string]any{"steps": []map[string]any{
		{"tool": "key", "key": "home"}, {"tool": "type", "text": keptPassword},
	}})
	m = meta(t, res)
	steps, _ := m["secret_steps"].([]any)
	outcomes, _ := m["steps"].([]any)
	if m == nil || m["secret"] != true || len(steps) != 1 || steps[0] != float64(1) || !strings.Contains(m["kept"].(string), "step 1: ") || len(outcomes) != 2 {
		t.Fatalf("batch: _meta %+v", res.Meta)
	}
	callResult(t, own, "phone_release", nil)

	// A client over the socket or stdio.
	c := h.connect(t, "claude-code")
	if res := callResult(t, c.cs, "phone_connect", map[string]any{"task": "Sign in"}); meta(t, res) != nil {
		t.Errorf("connect over stdio has _meta %+v", res.Meta)
	}
	res = callResult(t, c.cs, "phone_launch", map[string]any{"app": "Dinely"})
	res = callResult(t, c.cs, "phone_type", map[string]any{"ref": refOf(t, textOf(res), "Password"), "text": keptPassword})
	if meta(t, res) != nil {
		t.Errorf("type over stdio has _meta %+v", res.Meta)
	}
	res = callResult(t, c.cs, "phone_batch", map[string]any{"steps": []map[string]any{{"tool": "type", "text": keptPassword}}})
	if m := meta(t, res); len(m) != 1 || m["steps"] == nil {
		t.Errorf("batch over stdio has _meta %+v, want its steps alone", res.Meta)
	}
	callResult(t, c.cs, "phone_release", nil)

	// A client over HTTP.
	ts := httptest.NewServer(h.srv.HTTP("tok"))
	defer ts.Close()
	cs := httpClient(t, ts.URL, "tok", "codex")
	defer cs.Close()
	callResult(t, cs, "phone_connect", map[string]any{"task": "Sign in"})
	callResult(t, cs, "phone_key", map[string]any{"key": "home"})
	res = callResult(t, cs, "phone_launch", map[string]any{"app": "Dinely"})
	if meta(t, res) != nil {
		t.Errorf("launch over HTTP has _meta %+v", res.Meta)
	}
	res = callResult(t, cs, "phone_type", map[string]any{"ref": refOf(t, textOf(res), "Password"), "text": keptPassword})
	if meta(t, res) != nil {
		t.Errorf("type over HTTP has _meta %+v", res.Meta)
	}
}

// A result of Automan's own agent that the gateway made no kept form for (the
// SDK refused the arguments) still carries one: no more than its status, and
// secret when the call may have typed. Other sessions get none.
func TestKeptMetaForAResultTheGatewayDidNotMake(t *testing.T) {
	h := keptHarness(t)
	own := h.builtin(t)
	long := strings.Repeat(keptPassword, 2000)
	res := callResult(t, own, "phone_type", map[string]any{"text": long})
	if !res.IsError {
		t.Fatalf("a text over the limit was accepted: %s", textOf(res))
	}
	m := meta(t, res)
	if m == nil || m["secret"] != true || strings.Contains(m["kept"].(string), keptPassword) || m["kept"] == "" {
		t.Fatalf("type: text\n%.200s\n_meta %+v", textOf(res), res.Meta)
	}
	res = callResult(t, own, "phone_batch", map[string]any{"steps": []map[string]any{
		{"tool": "tap", "ref": 1}, {"tool": "type", "text": keptPassword}, {"tool": "tap", "ref": 2}, {"tool": "tap", "ref": "x"},
	}})
	if !res.IsError {
		t.Fatalf("a bad step was accepted: %s", textOf(res))
	}
	m = meta(t, res)
	steps, _ := m["secret_steps"].([]any)
	if m == nil || strings.Contains(m["kept"].(string), keptPassword) || len(steps) != 3 || steps[0] != float64(1) || steps[2] != float64(3) {
		t.Fatalf("batch: text\n%.200s\n_meta %+v", textOf(res), res.Meta)
	}

	c := h.connect(t, "claude-code")
	if res := callResult(t, c.cs, "phone_type", map[string]any{"text": long}); meta(t, res) != nil {
		t.Errorf("a refused call over stdio has _meta %+v", res.Meta)
	}
}

func TestMaybeSecretSteps(t *testing.T) {
	steps := []any{
		map[string]any{"tool": "tap", "ref": 1.0}, map[string]any{"tool": "phone_type", "text": "x"},
		map[string]any{"tool": "tap", "ref": 2.0}, map[string]any{"tool": "swipe"}, "bad", map[string]any{"tool": "type"},
	}
	if got := MaybeSecretSteps(steps); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 5 {
		t.Errorf("secret steps %v", got)
	}
	if got := MaybeSecretSteps(nil); got != nil {
		t.Errorf("secret steps of none: %v", got)
	}
}
