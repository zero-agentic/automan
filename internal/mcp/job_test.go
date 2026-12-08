package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

// connectJob starts an MCP session of one row of a job.
func (h *harness) connectJob(t *testing.T, job string, row int) (*sdk.ClientSession, error) {
	t.Helper()
	st, ct := sdk.NewInMemoryTransports()
	if err := h.srv.ConnectJob(context.Background(), st, job, row, false, nil); err != nil {
		return nil, err
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "automan", Version: "1.0"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs, nil
}

// ConnectJob is the one way a session gets a job and a row: its saved
// files go to the row's folder, a session of any other agent's saves in the
// phone's folder.
func TestConnectJobSavesInTheRowsFolder(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.DataDir = t.TempDir() })
	dir := h.g.FilesDir("pixel")
	save := func(cs *sdk.ClientSession) {
		t.Helper()
		if res := callResult(t, cs, "phone_connect", map[string]any{"task": "Row"}); res.IsError {
			t.Fatalf("connect: %s", textOf(res))
		}
		if res := callResult(t, cs, "phone_observe", map[string]any{"save": "shot.png"}); res.IsError {
			t.Fatalf("observe: %s", textOf(res))
		}
		callResult(t, cs, "phone_release", map[string]any{})
		cs.Close()
	}

	for _, c := range []struct {
		job  string
		row  int
		want string
	}{
		{"j1", 1, "jobs/j1/row-1/shot.png"},
		{"j1", 2, "jobs/j1/row-2/shot.png"},
	} {
		cs, err := h.connectJob(t, c.job, c.row)
		if err != nil {
			t.Fatal(err)
		}
		save(cs)
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(c.want))); err != nil {
			t.Errorf("job %s row %d: %v", c.job, c.row, err)
		}
	}

	save(h.builtin(t))
	if _, err := os.Stat(filepath.Join(dir, "shot.png")); err != nil {
		t.Errorf("another session of Automan's: %v", err)
	}

	for _, c := range []struct {
		job string
		row int
	}{{"", 1}, {"j1", 0}} {
		if _, err := h.connectJob(t, c.job, c.row); err == nil {
			t.Errorf("ConnectJob(%q, %d) accepted", c.job, c.row)
		}
	}
}

const jobEmail = "li.na@example.com"

// cellJobs is a job runner with one cell, covered in Dinely.
type cellJobs struct {
	mu    sync.Mutex
	calls int
}

func (c *cellJobs) Secret(job string, row int, column, _ string, app screen.App) (secret.Value, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return secret.NewValue(column, jobEmail), job == "j1" && row == 2 && column == "Email" && app.ID == demo.Dinely
}
func (c *cellJobs) Masks(string) []gateway.Mask                   { return nil }
func (c *cellJobs) Covers(string, string, gateway.Ask) bool       { return false }
func (c *cellJobs) Allowed(string, int, string, gateway.Ask) bool { return false }

// column exists on a job's server and nowhere else: its tools list it, and
// a session of any other agent that passes it is refused before anything is
// typed.
func TestColumnOnlyOnAJobsServer(t *testing.T) {
	h := newHarness(t)
	jobs := &cellJobs{}
	h.g.SetJobs(jobs)
	job, err := h.connectJob(t, "j1", 2)
	if err != nil {
		t.Fatal(err)
	}
	list := func(cs *sdk.ClientSession) map[string]*sdk.Tool {
		out := map[string]*sdk.Tool{}
		for tool, err := range cs.Tools(context.Background(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			out[tool.Name] = tool
		}
		return out
	}
	props := func(tool *sdk.Tool) (props map[string]any, required []string) {
		var s struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
			Items      struct {
				Properties map[string]any `json:"properties"`
			} `json:"items"`
		}
		b, _ := json.Marshal(tool.InputSchema)
		json.Unmarshal(b, &s)
		return s.Properties, s.Required
	}
	tools := list(job)
	names := make([]string, 0, len(tools))
	for n := range tools {
		names = append(names, n)
	}
	slices.Sort(names)
	if !slices.Equal(names, ToolNames()) {
		t.Errorf("a job's tools %v, public %v", names, ToolNames())
	}
	if p, req := props(tools["phone_type"]); p["column"] == nil || slices.Contains(req, "text") {
		t.Errorf("phone_type: %v required %v", p, req)
	}
	steps, _ := props(tools["phone_batch"])
	if items, _ := steps["steps"].(map[string]any)["items"].(map[string]any); items["properties"].(map[string]any)["column"] == nil {
		t.Errorf("phone_batch steps: %v", steps["steps"])
	}
	if p, _ := props(list(h.connect(t, "claude-code").cs)["phone_type"]); p["column"] != nil {
		t.Errorf("a public session lists column: %v", p)
	}

	// Typed from a job's session, by phone_type and by a batch step.
	if res := callResult(t, job, "phone_connect", map[string]any{"task": "Row 2"}); res.IsError {
		t.Fatalf("connect: %s", textOf(res))
	}
	callResult(t, job, "phone_launch", map[string]any{"app": "Dinely"})
	acct := callResult(t, job, "phone_tap", map[string]any{"ref": refOf(t, textOf(callResult(t, job, "phone_observe", nil)), "Account")})
	email := refOf(t, textOf(acct), "Email")
	if res := callResult(t, job, "phone_type", map[string]any{"ref": email, "column": "Email"}); res.IsError {
		t.Fatalf("type: %s", textOf(res))
	}
	email = refOf(t, textOf(callResult(t, job, "phone_observe", nil)), jobEmail)
	if res := callResult(t, job, "phone_batch", map[string]any{"steps": []any{map[string]any{"tool": "type", "ref": email, "column": "Email"}}}); res.IsError {
		t.Fatalf("batch: %s", textOf(res))
	}
	typed := func() (n int) {
		for _, in := range h.dev.Inputs() {
			if in.Kind == "type" && in.Text == jobEmail {
				n++
			}
		}
		return n
	}
	if typed() != 2 {
		t.Errorf("typed %d times, want 2", typed())
	}

	// Any other session is refused by its tool's schema.
	other := h.builtin(t)
	callResult(t, other, "phone_connect", map[string]any{"task": "Other"})
	for _, call := range []struct {
		tool string
		args map[string]any
	}{
		{"phone_type", map[string]any{"ref": email, "column": "Email"}},
		{"phone_batch", map[string]any{"steps": []any{map[string]any{"tool": "type", "ref": email, "column": "Email"}}}},
	} {
		if res := callResult(t, other, call.tool, call.args); !res.IsError {
			t.Errorf("%s with column on another session: %s", call.tool, textOf(res))
		}
	}
	if typed() != 2 {
		t.Errorf("another session typed: %d", typed())
	}
}
