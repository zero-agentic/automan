package operator

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/tools"
	"github.com/zero-agentic/automan/internal/policy"
)

// Writes into the shell's startup files, ~/.ssh, LaunchAgents and Automan's
// own folders are blocked in every mode, by real path and in any case; the
// conversation's own folder inside Automan's is not.
func TestProtectedPaths(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, "Library", "Application Support", "Automan")
	own := filepath.Join(data, "workspaces", "t1")
	for _, d := range []string{own, filepath.Join(home, "Library", "LaunchAgents"), filepath.Join(home, "elsewhere")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(home, "agents")
	if err := os.Symlink(filepath.Join(home, "Library", "LaunchAgents"), link); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(home, "rc")
	if err := os.Symlink(filepath.Join(home, ".zshrc"), dangling); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	p := protectedPaths{Home: home, Automan: []string{data}, Own: own, GOOS: "darwin"}
	for path, want := range map[string]bool{
		"~/.zshrc":                         true,
		filepath.Join(home, ".ZSHRC"):      true,
		"~/.ssh/authorized_keys":           true,
		"~/.config/fish/config.fish":       true,
		filepath.Join(link, "x.plist"):     true,
		dangling:                           true,
		filepath.Join(data, "rules.yaml"):  true,
		filepath.Join(own, "out/a.csv"):    false,
		"out/b.txt":                        false,
		filepath.Join(home, "notes.txt"):   false,
		filepath.Join(home, ".zshrc.bak"):  false,
		filepath.Join(home, "elsewhere/x"): false,
	} {
		if got := p.protects(path, own); got != want {
			t.Errorf("%s: protected %v, want %v", path, got, want)
		}
	}
	r := extensions.NewRunner(own, nil, nil)
	r.Load("protected", protectedPathsExtension(p.protects))
	res, err := r.EmitToolCall(&extensions.ToolCallEvent{ToolName: "write", Input: map[string]any{"path": "~/.zshrc", "content": "x"}})
	if err != nil || res == nil || !res.Block || res.Reason != `Path "~/.zshrc" is protected` {
		t.Errorf("write ~/.zshrc: %+v %v", res, err)
	}
	if res, _ := r.EmitToolCall(&extensions.ToolCallEvent{ToolName: "read", Input: map[string]any{"path": "~/.zshrc"}}); res != nil {
		t.Errorf("read ~/.zshrc: %+v", res)
	}
}

// answers is a UI that answers each question with yes or no.
type answers struct {
	convUI
	yes   bool
	asked []string
}

func (a *answers) Confirm(title, message string, _ extensions.DialogOptions) (bool, error) {
	a.asked = append(a.asked, title+"\n"+message)
	return a.yes, nil
}

// The mode decides, by the tools' annotations: read-only tools pass,
// writes ask in Rules and Auto with their diff, pass in Full access, and
// are refused in Read only; a write or an export into the conversation's
// folder never asks; nobody to ask blocks; the phone's tools pass.
func TestPermissionGate(t *testing.T) {
	dir := t.TempDir()
	own := filepath.Join(dir, "own")
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	mode := policy.ModeRules
	ui := &answers{yes: true}
	r := extensions.NewRunner(dir, nil, nil)
	r.BindCore(extensions.Actions{GetAllTools: func() []extensions.ToolInfo {
		var out []extensions.ToolInfo
		for _, t := range r.AllRegisteredTools() {
			out = append(out, extensions.ToolInfo{Name: t.Definition.Name, Annotations: t.Definition.Annotations, SourceInfo: t.SourceInfo})
		}
		return out
	}}, extensions.ContextActions{})
	r.Load(extGate, permissionGateExtension(gate{mode: func() policy.Mode { return mode }, own: own}))
	r.Load("files", func(api *extensions.API) {
		for _, d := range tools.NewAllToolDefinitions(dir, tools.ToolsOptions{}) {
			api.RegisterTool(d)
		}
		api.RegisterTool(extensions.ToolDefinition{Name: "nohints", Parameters: map[string]any{"type": "object"}})
		api.RegisterTool(extensions.ToolDefinition{Name: datasetExportName, Annotations: destructiveHints(), Parameters: map[string]any{"type": "object"}})
	})
	r.Load(extPhone, func(api *extensions.API) {
		api.RegisterTool(extensions.ToolDefinition{Name: "phone_tap", Parameters: map[string]any{"type": "object"}})
	})
	r.SetUIContext(ui)
	call := func(tool string, input map[string]any) *extensions.ToolCallEventResult {
		t.Helper()
		res, err := r.EmitToolCall(&extensions.ToolCallEvent{ToolName: tool, Input: input})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	edit := map[string]any{"path": "a.txt", "edits": []any{map[string]any{"oldText": "two", "newText": "three"}}}
	write := map[string]any{"path": "b.txt", "content": "new\n"}
	scratch := map[string]any{"path": filepath.Join(own, "c.txt"), "content": "x"}
	for _, m := range []policy.Mode{policy.ModeReadOnly, policy.ModeRules, policy.ModeAuto, policy.ModeFull} {
		mode, ui.asked = m, nil
		if res := call("read", map[string]any{"path": "a.txt"}); res != nil {
			t.Errorf("%s: read blocked: %+v", m, res)
		}
		if res := call("phone_tap", nil); res != nil {
			t.Errorf("%s: phone_tap blocked: %+v", m, res)
		}
		blocked := m == policy.ModeReadOnly
		for _, c := range []map[string]any{edit, write, scratch} {
			if res := call(toolOf(c), c); (res != nil && res.Block) != blocked {
				t.Errorf("%s: %v: %+v", m, c["path"], res)
			}
		}
		wantAsked := 0
		if m == policy.ModeRules || m == policy.ModeAuto {
			wantAsked = 2
		}
		if len(ui.asked) != wantAsked {
			t.Errorf("%s: asked %q", m, ui.asked)
		}
	}
	mode, ui.asked = policy.ModeRules, nil
	if res := call(datasetExportName, map[string]any{"dataset": "rows", "path": filepath.Join(own, "rows.csv")}); res != nil || len(ui.asked) != 0 {
		t.Errorf("an export into the conversation's folder: %+v, asked %q", res, ui.asked)
	}
	call("edit", edit)
	call("write", write)
	if len(ui.asked) != 2 || ui.asked[0] != "Edit a.txt?\n"+filepath.Join(dir, "a.txt")+"\n\n--- a.txt\n+++ a.txt\n@@ -1,2 +1,2 @@\n one\n-two\n+three\n" ||
		ui.asked[1] != "Create b.txt?\n"+filepath.Join(dir, "b.txt")+"\n\n--- b.txt\n+++ b.txt\n@@ -0,0 +1,1 @@\n+new\n" {
		t.Errorf("questions: %q", ui.asked)
	}
	ui.yes = false
	if res := call("nohints", nil); res == nil || res.Reason != "Blocked by the person" {
		t.Errorf("a tool with no hints, refused: %+v", res)
	}
	r.SetUIContext(nil)
	if res := call("write", write); res == nil || res.Reason != "write blocked (no UI for confirmation)" {
		t.Errorf("no UI: %+v", res)
	}
}

// toolOf is the tool of a call's input in TestPermissionGate.
func toolOf(input map[string]any) string {
	if _, ok := input["edits"]; ok {
		return "edit"
	}
	return "write"
}
