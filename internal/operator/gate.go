package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/tools"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/policy"
)

// The file tools reach every file the person's account can, as pi's do. Two
// extensions stand between a call and its tool, as pi's examples
// protected-paths.ts and permission-gate.ts do: protectedPaths blocks writes
// that would run code later, open the computer to others or change
// Automan's own permissions, in every mode; permissionGate asks the person,
// or refuses, as the conversation's permission mode says of the tool's
// annotations (policy.ToolVerdict).

// writers are the tools that write the file at their path.
var writers = []string{"write", "edit", datasetExportName}

// protectedPathsExtension blocks a writer's call into a path protects
// reports, as pi's protected-paths.ts does.
func protectedPathsExtension(protects func(path, cwd string) bool) extensions.Extension {
	return func(api *extensions.API) {
		api.OnToolCall(func(ctx extensions.Context, e *extensions.ToolCallEvent) (*extensions.ToolCallEventResult, error) {
			if !slices.Contains(writers, e.ToolName) {
				return nil, nil
			}
			path, _ := e.Input["path"].(string)
			if path == "" || !protects(path, ctx.Cwd()) {
				return nil, nil
			}
			if ctx.HasUI() {
				ctx.UI().Notify("Blocked write to protected path: "+path, extensions.NotifyWarning)
			}
			return &extensions.ToolCallEventResult{Block: true, Reason: `Path "` + path + `" is protected`}, nil
		})
	}
}

// protectedPaths are the places the file tools never write: Automan's own
// folders, but for the conversation's own (Own), and those the system or a
// shell runs code from, or that let others in.
type protectedPaths struct {
	// Home is the person's home folder; Automan's own folders are its data
	// and config folders.
	Home    string
	Automan []string
	Own     string
	// ZDotDir is $ZDOTDIR, AppData %APPDATA%; GOOS the system's.
	ZDotDir, AppData, GOOS string
}

// systemProtected are the protected paths of this computer, with own as
// the conversation's folder.
func (r *Runner) systemProtected(own string) protectedPaths {
	home, _ := os.UserHomeDir()
	return protectedPaths{Home: home, Automan: r.opt.OwnDirs, Own: own, ZDotDir: os.Getenv("ZDOTDIR"), AppData: os.Getenv("APPDATA"), GOOS: runtime.GOOS}
}

// roots are the protected folders and files.
func (p protectedPaths) roots() []string {
	out := slices.Clone(p.Automan)
	if p.GOOS == "windows" {
		if p.AppData != "" {
			out = append(out, filepath.Join(p.AppData, `Microsoft\Windows\Start Menu\Programs\Startup`))
		}
		return out
	}
	if p.Home == "" {
		return out
	}
	shells := []string{".zshrc", ".zprofile", ".zshenv", ".zlogin", ".zlogout"}
	for _, name := range shells {
		out = append(out, filepath.Join(p.Home, name))
		if p.ZDotDir != "" {
			out = append(out, filepath.Join(p.ZDotDir, name))
		}
	}
	for _, name := range []string{".bashrc", ".bash_profile", ".profile", ".config/fish", ".ssh", "Library/LaunchAgents"} {
		out = append(out, filepath.Join(p.Home, filepath.FromSlash(name)))
	}
	return out
}

// protects reports whether a tool's path, resolved against cwd as the tool
// resolves it, is protected. Paths are compared by their real paths,
// through the deepest folder that exists (a file not there yet under a
// linked folder is caught), case-folded and in NFC, as APFS and NTFS
// compare names.
func (p protectedPaths) protects(path, cwd string) bool {
	abs, err := tools.ResolveToCwd(path, cwd)
	if err != nil {
		return false
	}
	key := pathKey(realPath(abs))
	if p.Own != "" && within(key, pathKey(realPath(p.Own))) {
		return false
	}
	for _, root := range p.roots() {
		if within(key, pathKey(realPath(root))) {
			return true
		}
	}
	return false
}

// inside reports whether path, resolved against cwd, is dir or in it, by
// real paths.
func inside(path, cwd, dir string) bool {
	if dir == "" {
		return false
	}
	abs, err := tools.ResolveToCwd(path, cwd)
	return err == nil && within(pathKey(realPath(abs)), pathKey(realPath(dir)))
}

// within reports whether path is root or below it.
func within(path, root string) bool {
	if path == root {
		return true
	}
	if !strings.HasSuffix(root, string(filepath.Separator)) {
		root += string(filepath.Separator)
	}
	return strings.HasPrefix(path, root)
}

var fold = cases.Fold()

// pathKey is a path as names compare on APFS and NTFS.
func pathKey(path string) string { return fold.String(norm.NFC.String(path)) }

// realPath is path with every link resolved, through its deepest part that
// exists, and a link to what is not there yet followed.
func realPath(path string) string {
	path = filepath.Clean(path)
	var rest []string
	for range 64 {
		if r, err := filepath.EvalSymlinks(path); err == nil {
			return filepath.Join(append([]string{r}, rest...)...)
		}
		if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			if to, err := os.Readlink(path); err == nil {
				if !filepath.IsAbs(to) {
					to = filepath.Join(filepath.Dir(path), to)
				}
				path = filepath.Clean(to)
				continue
			}
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		rest = append([]string{filepath.Base(path)}, rest...)
		path = parent
	}
	return filepath.Join(append([]string{path}, rest...)...)
}

// gate is what permissionGate reads of the conversation: its mode now, its
// own folder, where writes need no question, and the phones and words a
// subagent or subagent_steer call would start tasks with or send (false
// when the call would fail).
type gate struct {
	mode  func() policy.Mode
	own   string
	tasks func(tool string, input map[string]any) ([]approval.PhoneTask, bool)
}

// tasksKey keys, in a question's context, the phones and tasks it is about,
// which convUI shows apart from its message.
type tasksKey struct{}

// tasksIn are the phones and tasks a question's context carries.
func tasksIn(ctx context.Context) []approval.PhoneTask {
	if ctx == nil {
		return nil
	}
	ts, _ := ctx.Value(tasksKey{}).([]approval.PhoneTask)
	return ts
}

// maxDiff is the most bytes of a diff a question shows.
const maxDiff = 64 << 10

// permissionGateExtension asks the person, or refuses, as the mode says of
// each call's tool (policy.ToolVerdict), as pi's permission-gate.ts asks
// before a dangerous command: through ctx.UI().Confirm, with the diff a
// write or an edit would make, or with each phone and task a subagent call
// would start (tasksKey), and blocking when nobody can answer. While
// the mode is Read only it offers only the tools whose definitions are
// read-only, as pi's plan mode does: before the agent starts, and again at
// the end of a turn after the mode changed. The phone's tools pass and stay
// offered: the gateway's policy gates them.
func permissionGateExtension(g gate) extensions.Extension {
	return func(api *extensions.API) {
		// approved are the calls the person said yes to, whose results get
		// the approval mark.
		approved := map[string]bool{}
		// full are the tools that were active before Read only narrowed them.
		var full []string
		apply := func() {
			switch ro := g.mode() == policy.ModeReadOnly; {
			case ro && full == nil:
				full = api.GetActiveTools()
				all := api.GetAllTools()
				var names []string
				for _, n := range full {
					i := slices.IndexFunc(all, func(t extensions.ToolInfo) bool { return t.Name == n })
					if i < 0 {
						continue
					}
					if t := all[i]; t.SourceInfo.Path == extPhone || t.Annotations.ReadOnlyHint != nil && *t.Annotations.ReadOnlyHint {
						names = append(names, n)
					}
				}
				api.SetActiveTools(names)
			case !ro && full != nil:
				api.SetActiveTools(full)
				full = nil
			}
		}
		api.OnBeforeAgentStart(func(extensions.Context, extensions.BeforeAgentStartEvent) (*extensions.BeforeAgentStartResult, error) {
			apply()
			return nil, nil
		})
		api.OnTurnEnd(func(extensions.Context, extensions.TurnEndEvent) (*extensions.BoundaryResult, error) {
			apply()
			return nil, nil
		})
		api.OnToolCall(func(ctx extensions.Context, e *extensions.ToolCallEvent) (*extensions.ToolCallEventResult, error) {
			all := api.GetAllTools()
			i := slices.IndexFunc(all, func(t extensions.ToolInfo) bool { return t.Name == e.ToolName })
			if i < 0 || all[i].SourceInfo.Path == extPhone {
				return nil, nil
			}
			a := all[i].Annotations
			act := policy.ToolAct{ReadOnly: a.ReadOnlyHint != nil && *a.ReadOnlyHint, Destructive: a.DestructiveHint,
				OpenWorld: a.OpenWorldHint != nil && *a.OpenWorldHint}
			if slices.Contains(writers, e.ToolName) {
				path, _ := e.Input["path"].(string)
				act.Scratch = inside(path, ctx.Cwd(), g.own)
			}
			mode := g.mode()
			switch policy.ToolVerdict(mode, act) {
			case policy.Allow:
				return nil, nil
			case policy.Deny:
				return &extensions.ToolCallEventResult{Block: true,
					Reason: fmt.Sprintf("%s is not allowed in the permission mode %s. Only the person changes the mode.", e.ToolName, mode.Name())}, nil
			}
			q, ok := g.question(e.ToolName, e.Input, ctx.Cwd())
			if !ok {
				// The call fails without changing anything: no need to ask.
				return nil, nil
			}
			if !ctx.HasUI() {
				return &extensions.ToolCallEventResult{Block: true, Reason: e.ToolName + " blocked (no UI for confirmation)"}, nil
			}
			yes, err := ctx.UI().Confirm(q.title, q.message(), extensions.DialogOptions{Context: context.WithValue(ctx, tasksKey{}, q.tasks)})
			if err != nil || !yes {
				return &extensions.ToolCallEventResult{Block: true, Reason: "Blocked by the person"}, nil
			}
			approved[e.ToolCallID] = true
			return nil, nil
		})
		api.OnToolResult(func(_ extensions.Context, e extensions.ToolResultEvent) (*extensions.ToolResultEventResult, error) {
			if !approved[e.ToolCallID] {
				return nil, nil
			}
			delete(approved, e.ToolCallID)
			return &extensions.ToolResultEventResult{Details: withApproval(e.Details)}, nil
		})
	}
}

// ask is a question permissionGate asks: its title, the thing it is about
// and the change it would make, or the tasks it would start.
type ask struct {
	title, detail, diff string
	tasks               []approval.PhoneTask
}

// message is the question as Confirm takes it: the detail, then the diff
// or the tasks after a blank line (convUI).
func (q ask) message() string {
	var lines []string
	for _, t := range q.tasks {
		lines = append(lines, t.Phone+": "+t.Task)
	}
	switch {
	case len(lines) > 0:
		return q.detail + "\n\n" + strings.Join(lines, "\n")
	case q.diff == "":
		return q.detail
	}
	return q.detail + "\n\n" + q.diff
}

// question is what permissionGate asks of a call; false when the call would
// fail without changing anything.
func (g gate) question(tool string, input map[string]any, cwd string) (ask, bool) {
	path, _ := input["path"].(string)
	switch tool {
	case subagentName, subagentSteerName:
		if g.tasks == nil {
			return ask{}, false
		}
		tasks, ok := g.tasks(tool, input)
		title := "Start these tasks on phones?"
		if tool == subagentSteerName {
			title = "Send this to the task on its phone?"
		}
		return ask{title: title, tasks: tasks}, ok
	case "write":
		abs, err := tools.ResolveToCwd(path, cwd)
		if err != nil {
			return ask{}, false
		}
		content, _ := input["content"].(string)
		old, err := os.ReadFile(abs)
		title := "Overwrite " + filepath.Base(abs) + "?"
		if errors.Is(err, fs.ErrNotExist) {
			title, old = "Create "+filepath.Base(abs)+"?", nil
		}
		return ask{title: title, detail: abs, diff: cutDiff(tools.GenerateUnifiedPatch(path, string(old), content, 4))}, true
	case "edit":
		abs, err := tools.ResolveToCwd(path, cwd)
		if err != nil {
			return ask{}, false
		}
		var edits []tools.Edit
		list, _ := input["edits"].([]any)
		for _, x := range list {
			m, _ := x.(map[string]any)
			o, _ := m["oldText"].(string)
			n, _ := m["newText"].(string)
			edits = append(edits, tools.Edit{OldText: o, NewText: n})
		}
		d, err := tools.ComputeEditsDiff(path, edits, cwd)
		if err != nil {
			return ask{}, false
		}
		return ask{title: "Edit " + filepath.Base(abs) + "?", detail: abs, diff: cutDiff(d.Patch)}, true
	case datasetDeleteName:
		return ask{title: "Delete the dataset " + argString(input, "dataset") + "?", detail: argString(input, "dataset")}, true
	case datasetExportName:
		abs, err := tools.ResolveToCwd(path, cwd)
		if err != nil {
			return ask{}, false
		}
		return ask{title: "Export " + argString(input, "dataset") + " to " + filepath.Base(abs) + "?", detail: abs}, true
	case jobStopName:
		return ask{title: "Stop the batch task " + argString(input, "job") + "?", detail: argString(input, "job")}, true
	case jobContinueName:
		return ask{title: "Run the rest of the batch task " + argString(input, "job") + "?", detail: argString(input, "job")}, true
	}
	args, _ := json.Marshal(input)
	return ask{title: "Allow " + tool + "?", detail: cut(string(args), 300)}, true
}

// cutDiff is a diff a question can show.
func cutDiff(d string) string {
	if len(d) <= maxDiff {
		return d
	}
	return cutBytes(d, maxDiff) + "\n[The diff is longer; this is its start.]"
}
