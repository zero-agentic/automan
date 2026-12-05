package ui

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/secret"
)

// shownElsewhere are the exported errors of internal/dataset,
// internal/operator and harness/skills that errorTable has no label for, each
// with why: the page that says it in its own way, or why the person cannot
// meet it.
var shownElsewhere = map[string]string{
	"dataset.ErrKind": "the grid offers the two kinds of column there are",

	"operator.ErrStoppedByPerson":    "ends a task as Stopped; its end is shown, not its error",
	"operator.ErrAgentNotApproved":   "an agent's message over MCP (phone_task_steer), never the person's",
	"operator.ErrLooserMode":         "an agent's message over MCP (phone_task_steer), never the person's",
	"operator.ErrClosed":             "the runner is closed when Automan quits",
	"operator.ErrNotFound":           "a conversation deleted already (panelstate.go)",
	"operator.ErrEmpty":              "Send is off while a message is empty (composer.go, orchestra.go)",
	"operator.ErrNotRunning":         "Ask Automan's box (composer.go)",
	"operator.ErrNotLoaded":          "Continue goes on once the runner holds the conversation (composer.go)",
	"operator.ErrNoKey":              "the box's model menu offers only providers with a key (composermenus.go)",
	"operator.ErrRead":               "Ask Automan's box (composer.go)",
	"operator.ErrNoMessage":          "Ask Automan's box (composer.go)",
	"operator.ErrCannotContinue":     "Continue is offered only when it can (composer.go)",
	"operator.ErrExtra":              "the box shares only the screen, within limits (composer.go)",
	"operator.ErrNoSkill":            "a /skill: that names none (composer.go)",
	"operator.NoSkillError":          "a /skill: that names none (composer.go)",
	"operator.ErrDefinitionExists":   "Settings › Agents (definitions.go)",
	"operator.DefinitionsNotUpdated": "Settings › Skills (skills.go)",
	"operator.ErrMemoryEmpty":        "Settings › Memory (memory.go)",
	"operator.ErrMemoryLong":         "Settings › Memory (memory.go)",
	"operator.ErrMemoryFull":         "Settings › Memory (memory.go)",
	"operator.ErrSensitive":          "Settings › Memory (memory.go)",
	"operator.ErrMemoryGone":         "Settings › Memory (memory.go)",
	"operator.ErrSkillFull":          "Settings › Skills (skills.go)",
	"operator.ErrNoSkillsDir":        "Settings › Skills (skills.go)",
	"operator.ErrUnknownVariable":    "only as *UnknownVariableError, which the table has",
	"operator.ErrAssign":             "the form offers Queue and Round robin",
	"operator.ErrClearNeedsFile":     "the form offers Clear only with a file to install",
	"operator.ErrBadMode":            "the mode menus offer only the modes there are",

	"skills.ErrInvalid":      "Settings › Skills (skills.go)",
	"skills.ErrFull":         "read as operator.ErrSkillFull",
	"skills.ErrExists":       "Settings › Skills (skills.go)",
	"skills.ErrChanged":      "Settings › Skills (skills.go)",
	"skills.ErrNoDir":        "read as operator.ErrNoSkillsDir",
	"skills.ErrNotFound":     "Settings › Skills (skills.go)",
	"skills.ErrFileNotFound": "Settings › Skills (skills.go)",
	"skills.ErrPath":         "Settings › Skills (skills.go)",
	"skills.ErrNotText":      "Settings › Skills (skills.go)",
}

// exportedErrors are the exported error variables and error types of the Go
// files of a package folder, as "pkg.Name".
func exportedErrors(t *testing.T, pkg, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no files in %s (%v)", dir, err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if v, ok := spec.(*ast.ValueSpec); ok && d.Tok == token.VAR {
						for _, n := range v.Names {
							if strings.HasPrefix(n.Name, "Err") && n.IsExported() {
								out = append(out, pkg+"."+n.Name)
							}
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv == nil || d.Name.Name != "Error" || len(d.Recv.List) != 1 {
					continue
				}
				recv := d.Recv.List[0].Type
				if star, ok := recv.(*ast.StarExpr); ok {
					recv = star.X
				}
				if id, ok := recv.(*ast.Ident); ok && id.IsExported() {
					out = append(out, pkg+"."+id.Name)
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// tabled are the names of those packages that errors.go mentions.
func tabled(t *testing.T) map[string]bool {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "errors.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "dataset" || id.Name == "operator") {
				names[id.Name+"."+sel.Sel.Name] = true
			}
		}
		return true
	})
	return names
}

// Every exported error of internal/dataset, internal/operator and
// harness/skills is in errorTable with a label, or is listed with the reason
// it has none.
func TestEveryErrorHasALabel(t *testing.T) {
	var all []string
	all = append(all, exportedErrors(t, "dataset", "../internal/dataset")...)
	all = append(all, exportedErrors(t, "operator", "../internal/operator")...)
	all = append(all, exportedErrors(t, "skills", "../harness/skills")...)
	in := tabled(t)
	for _, name := range all {
		_, elsewhere := shownElsewhere[name]
		switch {
		case in[name] && elsewhere:
			t.Errorf("%s is in errorTable and in shownElsewhere", name)
		case !in[name] && !elsewhere:
			t.Errorf("%s has no label: add it to errorTable (errors.go), or to shownElsewhere with the reason", name)
		}
	}
	for name := range shownElsewhere {
		if !slices.Contains(all, name) {
			t.Errorf("shownElsewhere lists %s, which is no exported error", name)
		}
	}
}

// A typed error is said in the app's words, whatever it wraps, and never in
// Go's; the person's Cancel says nothing.
func TestErrorText(t *testing.T) {
	ta, _, _ := newAskApp(t, true, true)
	phone := ta.devices[0].Info
	for _, c := range []struct {
		err  error
		want string
	}{
		{dataset.ErrLocked, locales.DatasetsErrLocked()},
		{fmt.Errorf("%w: row 2, column %q", dataset.ErrSecrets, "Password"), locales.DatasetsErrSecrets()},
		{dataset.ErrChanged, locales.DatasetsErrChanged()},
		{dataset.ErrNoFolder, locales.DatasetsErrNoFolder()},
		{dataset.ErrIndex, locales.DatasetsErrIndex()},
		{dataset.ErrRagged, locales.DatasetsErrRagged()},
		{dataset.ErrCellKind, locales.DatasetsErrCellKind()},
		{fmt.Errorf("%w: %s", operator.ErrPhoneInJob, phone.ID), locales.JobsErrPhoneInJob(phone.Name)},
		{&operator.NotAndroidError{Device: phone.ID, Name: "iPhone 13 mini"}, locales.JobsErrNotAndroid("iPhone 13 mini")},
		{&operator.UnknownVariableError{Name: "Nope"}, locales.JobsErrUnknownVariable("Nope")},
		{operator.ErrNoTemplate, locales.JobsErrNoTemplate()},
		{fmt.Errorf("saving: %w", secret.ErrCancelled), ""},
		{context.Canceled, ""},
	} {
		if got := ta.errorText(c.err); got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
	}
	if got := ta.errorText(errors.New("disk full")); got != "disk full" {
		t.Errorf("an error the table does not know: %q", got)
	}
}
