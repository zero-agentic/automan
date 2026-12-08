package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
)

// fakeCtx is an extension context with a folder and a model; its other
// methods are not called.
type fakeCtx struct {
	extensions.Context
	cwd   string
	model *ai.Model
}

func (c fakeCtx) Cwd() string      { return c.cwd }
func (c fakeCtx) Model() *ai.Model { return c.model }

// execute runs d with params as the loop would, after PrepareArguments.
func execute(d extensions.ToolDefinition, params map[string]any, ec extensions.Context) (agent.AgentToolResult, error) {
	return executeCtx(context.Background(), d, params, ec)
}

func executeCtx(ctx context.Context, d extensions.ToolDefinition, params map[string]any, ec extensions.Context) (agent.AgentToolResult, error) {
	if d.PrepareArguments != nil {
		params = d.PrepareArguments(params)
	}
	return d.Execute(ctx, "call", params, nil, ec)
}

// mustExecute is execute's result, failing the test on an error.
func mustExecute(t *testing.T, d extensions.ToolDefinition, params map[string]any) agent.AgentToolResult {
	t.Helper()
	res, err := execute(d, params, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// wantError fails unless execute fails with an error holding want.
func wantError(t *testing.T, d extensions.ToolDefinition, params map[string]any, want string) {
	t.Helper()
	_, err := execute(d, params, nil)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error %v, want one holding %q", err, want)
	}
}

// writeFiles writes files under dir, by slash path.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// tempDir is a temporary folder by its real path, as macOS's /var is a
// symlink.
func tempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}
