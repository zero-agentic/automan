package operator

import (
	"context"
	"encoding/json"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// batchReply is one scripted phone_batch result: its status line and the
// outcome of each step that ran.
type batchReply struct {
	status string
	steps  []mcp.BatchStepMeta
}

// fakeBatch serves phone_batch from a script and records the steps of each
// call.
func fakeBatch(t *testing.T, replies ...batchReply) (*sdk.ClientSession, *[][]map[string]any) {
	t.Helper()
	srv := sdk.NewServer(&sdk.Implementation{Name: "fake", Version: "1"}, nil)
	var calls [][]map[string]any
	srv.AddTool(&sdk.Tool{Name: "phone_batch", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var in struct {
				Steps []map[string]any `json:"steps"`
			}
			if err := json.Unmarshal(req.Params.Arguments, &in); err != nil {
				t.Errorf("arguments: %v", err)
			}
			calls = append(calls, in.Steps)
			if len(calls) > len(replies) {
				t.Fatalf("call %d beyond the script", len(calls))
			}
			r := replies[len(calls)-1]
			return &sdk.CallToolResult{
				Content: []sdk.Content{&sdk.TextContent{Text: r.status + "\nmessage"}},
				Meta:    sdk.Meta{mcp.MetaKey: mcp.KeptMeta{Steps: r.steps}},
			}, nil
		})
	st, ct := sdk.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "rpa", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs, &calls
}

var (
	stepDone    = mcp.BatchStepMeta{Status: "settled", Outcome: "done"}
	stepCut     = mcp.BatchStepMeta{Status: "settled", Outcome: "cut"}
	stepPending = mcp.BatchStepMeta{Status: "approval_pending", ApprovalID: "a1", Outcome: "pending"}
)

func threeOps() []spec.Op {
	return []spec.Op{{Tool: "launch", App: "X"}, {Tool: "app", Action: "uninstall", App: "Y"}, {Tool: "key", Key: "home"}}
}

// An approval stops the batch at its step; the batch goes on from there with
// the approval_id on that step, and from the next step after a call that
// ran out of time between steps.
func TestRunBatchResumes(t *testing.T) {
	cs, calls := fakeBatch(t,
		batchReply{"approval_pending · approval_id: a1", []mcp.BatchStepMeta{stepDone, stepPending}},
		batchReply{"settled", []mcp.BatchStepMeta{stepDone}},
		batchReply{"settled", []mcp.BatchStepMeta{stepDone}},
	)
	got := runBatch(context.Background(), cs, "p1", threeOps())
	if got.Status != engine.BatchDone || got.StoppedAt != -1 {
		t.Fatalf("result = %+v", got)
	}
	c := *calls
	if len(c) != 3 || len(c[0]) != 3 || len(c[1]) != 2 || len(c[2]) != 1 {
		t.Fatalf("calls = %v", c)
	}
	if c[1][0]["tool"] != "app" || c[1][0]["approval_id"] != "a1" || c[0][1]["approval_id"] != nil {
		t.Fatalf("approval_id not on the resumed step: %v", c)
	}
	if c[2][0]["tool"] != "key" {
		t.Fatalf("third call = %v", c[2])
	}
}

// A step the call's time cut short runs again in a new call; the batch
// fails at the maxCuts-th cut in a row.
func TestRunBatchCut(t *testing.T) {
	cs, calls := fakeBatch(t,
		batchReply{"settled", []mcp.BatchStepMeta{stepDone, stepCut}},
		batchReply{"settled", []mcp.BatchStepMeta{stepDone, stepDone}},
	)
	if got := runBatch(context.Background(), cs, "p1", threeOps()); got.Status != engine.BatchDone {
		t.Fatalf("result = %+v", got)
	}
	if c := *calls; len(c) != 2 || len(c[1]) != 2 || c[1][0]["tool"] != "app" {
		t.Fatalf("calls = %v", c)
	}

	var replies []batchReply
	for range maxCuts {
		replies = append(replies, batchReply{"settled", []mcp.BatchStepMeta{stepCut}})
	}
	cs, calls = fakeBatch(t, replies...)
	got := runBatch(context.Background(), cs, "p1", threeOps())
	if got.Status != engine.BatchFailed || got.Class != engine.ErrSystem || got.StoppedAt != 0 || len(*calls) != maxCuts {
		t.Fatalf("result = %+v after %d calls", got, len(*calls))
	}
}

// Failures are classed by each step's outcome and code, not by the text.
func TestRunBatchClassifies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reply  batchReply
		status engine.BatchStatus
		class  engine.ErrorClass
		at     int
	}{
		{"missed wait", batchReply{"settled", []mcp.BatchStepMeta{stepDone, {Status: "settled", Outcome: "missed"}}},
			engine.BatchMismatch, engine.ErrBusiness, 1},
		{"unchanged switch", batchReply{"settled", []mcp.BatchStepMeta{{Status: "settled", Outcome: "unchanged"}}},
			engine.BatchMismatch, engine.ErrBusiness, 0},
		{"not found", batchReply{"error: not_found", []mcp.BatchStepMeta{stepDone, stepDone, {Error: "not_found", Outcome: "failed"}}},
			engine.BatchMismatch, engine.ErrBusiness, 2},
		{"app not installed", batchReply{"error: not_found", []mcp.BatchStepMeta{stepDone, {Error: "not_found", Outcome: "failed"}}},
			engine.BatchFailed, engine.ErrBusiness, 1},
		{"denied", batchReply{"approval_denied", []mcp.BatchStepMeta{stepDone, {Status: "approval_denied", Outcome: "failed"}}},
			engine.BatchFailed, engine.ErrPolicy, 1},
		{"blocked", batchReply{"blocked_by_policy", []mcp.BatchStepMeta{{Status: "blocked_by_policy", Outcome: "failed"}}},
			engine.BatchFailed, engine.ErrPolicy, 0},
		{"scope", batchReply{"error: scope_denied", []mcp.BatchStepMeta{{Error: "scope_denied", Outcome: "failed"}}},
			engine.BatchFailed, engine.ErrPolicy, 0},
		{"offline", batchReply{"error: device_offline", []mcp.BatchStepMeta{stepDone, {Error: "device_offline", Outcome: "failed"}}},
			engine.BatchFailed, engine.ErrSystem, 1},
		{"stopped", batchReply{"stopped", []mcp.BatchStepMeta{stepDone, stepDone}},
			engine.BatchFailed, engine.ErrStopped, 1},
		{"refused", batchReply{"error: invalid_argument", nil},
			engine.BatchFailed, engine.ErrBusiness, 0},
	} {
		cs, _ := fakeBatch(t, tc.reply)
		got := runBatch(context.Background(), cs, "p1", threeOps())
		if got.Status != tc.status || got.Class != tc.class || got.StoppedAt != tc.at {
			t.Errorf("%s: result = %+v, want %s %s at %d", tc.name, got, tc.status, tc.class, tc.at)
		}
	}
}

// After a resume, a stop at a later op reports that op's index in ops and
// its own message, not the call's text about its slice of the steps.
func TestRunBatchStopsAfterResume(t *testing.T) {
	cs, _ := fakeBatch(t,
		batchReply{"approval_pending · approval_id: a1", []mcp.BatchStepMeta{stepDone, stepPending}},
		batchReply{"error: not_found", []mcp.BatchStepMeta{stepDone, {Error: "not_found", Outcome: "missed", Message: "No element labelled “Pay” is on the screen."}}},
	)
	ops := append(threeOps(), spec.Op{Tool: "tap", Find: "Pay"})
	ops[2], ops[3] = ops[3], ops[2]
	got := runBatch(context.Background(), cs, "p1", ops)
	if got.Status != engine.BatchMismatch || got.StoppedAt != 2 || got.Message != "No element labelled “Pay” is on the screen." {
		t.Fatalf("result = %+v", got)
	}
}
