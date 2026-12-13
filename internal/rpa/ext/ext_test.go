package ext

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
	"github.com/zero-agentic/automan/internal/screen"
)

// fakeDeps is a conversation the tools read from and propose to.
type fakeDeps struct {
	store    *store.Store
	blocked  func(screen.App) bool
	columns  map[string][]string
	runs     map[string]Run
	convs    map[string]Transcript
	proposed []Proposal
}

func (d *fakeDeps) Store() *store.Store            { return d.store }
func (d *fakeDeps) Blocked() func(screen.App) bool { return d.blocked }

func (d *fakeDeps) DatasetColumns(name string) ([]string, bool) {
	cols, ok := d.columns[name]
	return cols, ok
}

func (d *fakeDeps) Run(id string) (Run, bool) {
	r, ok := d.runs[id]
	return r, ok
}

func (d *fakeDeps) Transcript(_ context.Context, id string) (Transcript, bool) {
	t, ok := d.convs[id]
	return t, ok
}

func (d *fakeDeps) Mode(arg string) (policy.Mode, agent.AgentToolResult, bool) {
	if arg == "full" {
		return "", fail("permission_denied", "Mode full is looser than the conversation's."), false
	}
	return policy.ModeRules, agent.AgentToolResult{}, true
}

func (d *fakeDeps) ProposeParams() map[string]any {
	return map[string]any{"phones": map[string]any{"type": "array"}}
}

func (d *fakeDeps) Propose(_ *extensions.API, p Proposal) agent.AgentToolResult {
	d.proposed = append(d.proposed, p)
	return agent.TextResult("proposed")
}

// withStore is a fakeDeps with an empty store.
func withStore(t *testing.T) *fakeDeps {
	return &fakeDeps{store: store.OpenStore(t.TempDir())}
}

// saved stores f in d's store.
func (d *fakeDeps) saved(t *testing.T, f spec.Flow) spec.Flow {
	t.Helper()
	got, err := d.store.Save(f)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func text(r agent.AgentToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(ai.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// wantError fails t unless r is an error result of code.
func wantError(t *testing.T, r agent.AgentToolResult, code string) {
	t.Helper()
	if got := text(r); !r.IsError || !strings.HasPrefix(got, "error: "+code+"\n") {
		t.Fatalf("result = %q (error %v), want error %s", got, r.IsError, code)
	}
}

// wantText fails t unless r is a result holding each of want.
func wantText(t *testing.T, r agent.AgentToolResult, want ...string) {
	t.Helper()
	got := text(r)
	if r.IsError {
		t.Fatalf("result is an error: %q", got)
	}
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Fatalf("result = %q, want it to hold %q", got, w)
		}
	}
}

func TestNewRegistersTools(t *testing.T) {
	r := extensions.NewRunner("", nil, nil)
	r.Load("rpa", New(&fakeDeps{}))
	var names []string
	for _, tool := range r.AllRegisteredTools() {
		names = append(names, tool.Definition.Name)
		if tool.Definition.ExecutionMode != agent.Sequential {
			t.Errorf("%s runs %v, want sequential", tool.Definition.Name, tool.Definition.ExecutionMode)
		}
	}
	if !reflect.DeepEqual(names, ToolNames) {
		t.Fatalf("registered %v, want %v", names, ToolNames)
	}
	def, _ := r.ToolDefinition(ProposeName)
	if props := def.Parameters["properties"].(map[string]any); props["phones"] == nil || props["flow_id"] == nil {
		t.Fatalf("%s parameters lack the conversation's: %v", ProposeName, props)
	}
}
