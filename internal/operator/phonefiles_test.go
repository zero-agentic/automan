package operator

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// The operator on a Runner that offers files and datasets uses them: a
// dataset it makes reads back, and a write outside its folder asks the
// person in Rules mode on the conversation's phone, and runs on their yes.
// Read only offers only the tools that read.
func TestPhoneConversationFilesAndDatasets(t *testing.T) {
	h := assistantHarness(t, func(o *Options) { o.Datasets = dataset.Open(t.TempDir()) })
	h.r.opt.Ask = h.g.Confirm
	target := filepath.Join(t.TempDir(), "shops.txt")
	h.api.turns = []turn{
		calls(tool("c1", datasetCreateName, map[string]any{"name": "Shops", "columns": []any{map[string]any{"name": "Shop"}},
			"rows": []any{[]any{"Oslo"}}})),
		calls(tool("r1", datasetReadName, map[string]any{"dataset": "Shops"})),
		calls(tool("w1", "write", map[string]any{"path": target, "content": "Oslo\n"})),
		finishes("Written."),
	}
	id, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Note the shops", Mode: policy.ModeRules})
	if err != nil {
		t.Fatal(err)
	}
	n, ok := needsApproval(t, h)
	if !ok || n.Approval != approval.KindConfirm || n.TaskID != id || n.DeviceID != "pixel" || n.DeviceName != "Pixel 9" || n.Detail != target {
		t.Fatalf("the question: %+v", n)
	}
	if err := h.g.Decide(n.ID, gateway.AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	if st := h.ended(t, id); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if got := results(t, reqs[2])["r1"]; !strings.Contains(got, "| Oslo |") {
		t.Errorf("the read: %s", got)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "Oslo\n" {
		t.Errorf("the file: %q %v", b, err)
	}

	h.api.turns = []turn{finishes("Looked.")}
	id, err = h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look", Mode: policy.ModeReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	h.ended(t, id)
	reqs = h.api.requests()
	tools := offered(reqs[len(reqs)-1])
	for _, name := range []string{"read", datasetReadName, "phone_tap"} {
		if !slices.Contains(tools, name) {
			t.Errorf("Read only has no %s: %v", name, tools)
		}
	}
	for _, name := range []string{"write", "edit", datasetCreateName, datasetUpdateName} {
		if slices.Contains(tools, name) {
			t.Errorf("Read only has %s", name)
		}
	}
}

// The person's AGENTS.md and APPEND_SYSTEM.md reach the prompt of every
// definition.
func TestInstructionsReachEveryPrompt(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Call me Kim."), 0o644)
	os.WriteFile(filepath.Join(dir, "APPEND_SYSTEM.md"), []byte("Answer in haiku."), 0o644)
	h := assistantHarness(t, func(o *Options) { o.InstructionsDir = dir })
	h.api.turns = []turn{finishes("Done."), writes("Hello.")}
	id, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look"})
	if err != nil {
		t.Fatal(err)
	}
	h.ended(t, id)
	h.ended(t, h.startAssistant(t, "Hi", ""))
	reqs := h.api.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	for i, r := range reqs {
		for _, want := range []string{`<addendum>\nAnswer in haiku.\n</addendum>`, `AGENTS.md\">\nCall me Kim.\n</project_instructions>`} {
			if !strings.Contains(r.raw, want) {
				t.Errorf("request %d has no %s", i, want)
			}
		}
	}
}
