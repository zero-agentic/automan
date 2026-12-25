package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeRPA struct {
	list []FlowSummary
	got  FlowRunRequest
	task Task
}

func (f *fakeRPA) ListFlows() ([]FlowSummary, error) { return f.list, nil }
func (f *fakeRPA) RunFlowFor(req FlowRunRequest) (Task, error) {
	f.got = req
	return f.task, nil
}

func TestRPAMCPTools(t *testing.T) {
	h := newHarness(t)
	c := h.connect(t, "claude-code")

	// Without SetRPA, tools return unsupported cleanly.
	res, err := c.cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "phone_rpa_list"})
	if err != nil {
		t.Fatalf("CallTool list without RPA: %v", err)
	}
	if !res.IsError || !strings.Contains(resultText(res), "unsupported") {
		t.Fatalf("expected unsupported error, got %q", resultText(res))
	}

	fw := &fakeRPA{
		list: []FlowSummary{{ID: "iphone-pro", Name: "iPhone Pro Flow", Platform: "ios", Transport: "usb_only", Steps: 5, Teardown: 4}},
		task: Task{ID: "t3f9c", Kind: TaskFlow, Device: "pixel", Task: "RPA: iPhone Pro Flow", Started: time.Now(), MaxSteps: 9},
	}
	h.srv.SetRPA(fw)

	res, err = c.cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "phone_rpa_list"})
	if err != nil || res.IsError {
		t.Fatalf("phone_rpa_list failed: err=%v text=%q", err, resultText(res))
	}
	if txt := resultText(res); !strings.Contains(txt, "iphone-pro") || !strings.Contains(txt, "usb_only") {
		t.Fatalf("unexpected list output: %q", txt)
	}

	res, err = c.cs.CallTool(context.Background(), &sdk.CallToolParams{
		Name: "phone_rpa_run",
		Arguments: map[string]any{
			"flow_id": "iphone-pro",
			"vars":    map[string]any{"email": "a@example.com"},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("phone_rpa_run failed: err=%v text=%q", err, resultText(res))
	}
	if fw.got.FlowID != "iphone-pro" || fw.got.Vars["email"] != "a@example.com" || fw.got.Device == "" {
		t.Fatalf("unexpected FlowRunRequest: %+v", fw.got)
	}
	if fw.got.Agent.Owner == nil {
		t.Error("the flow does not share the Stops of the session that asked for it")
	}
	txt := resultText(res)
	if !strings.HasPrefix(txt, "running · task_id: t3f9c · Pixel 9 · steps: 0\n") ||
		!strings.Contains(txt, "Automan started “RPA: iPhone Pro Flow” on Pixel 9.") || !strings.Contains(txt, "Follow it with phone_task_wait.") {
		t.Fatalf("unexpected run output: %q", txt)
	}
}

func resultText(r *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}
