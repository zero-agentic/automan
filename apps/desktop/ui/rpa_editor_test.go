package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// editorFlow is a flow of an action group and an AI step.
func editorFlow() spec.Flow {
	return spec.Flow{Version: spec.Version, Name: "Price check", Steps: []spec.Step{
		{ID: "prepare", Title: "Prepare", Kind: spec.KindBatch, Batch: []spec.Op{
			{Tool: "launch", App: "Store"},
			{Tool: "tap", Find: "Later", IfShown: "Update"},
			{Tool: "wait_for", Text: "Home"},
		}, Verify: []spec.Check{{Kind: spec.CheckTextShown, Any: []string{"Login", "Sign in"}}}},
		{ID: "signin", Title: "Sign in", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Sign in to Store"}},
	}}
}

// openEditor saves f and opens it in the editor.
func openEditor(t *testing.T, f spec.Flow) (*testApp, *fakePilot, *mg.Tester, string) {
	t.Helper()
	ta, fp, tt := newAskApp(t, true, true)
	tt.Resize(1440, 900)
	saved, err := fp.flows.Save(f)
	if err != nil {
		t.Fatal(err)
	}
	ta.readFlows()
	ta.openFlow(saved.ID, rpaTabSteps)
	frameUntil(t, ta, tt, locales.RpaLibSearch())
	return ta, fp, tt, saved.ID
}

// stored is the flow id as the store has it.
func stored(t *testing.T, fp *fakePilot, id string) spec.Flow {
	t.Helper()
	f, err := fp.flows.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

var prepare = spec.At(spec.SectionSteps).AtStep(0)

// Selecting a line shows its fields in the panel.
func TestRPAEditorSelectShowsFields(t *testing.T) {
	ta, _, tt, _ := openEditor(t, editorFlow())
	press(t, tt, "Later")
	if got := ta.rpa.sel.Peek(); got != prepare.AtOp(1) {
		t.Fatalf("selected %v, want the tap", got)
	}
	f, ok := tt.AccessByRole(mg.RoleTextField, locales.RpaFieldFind())
	if !ok || f.Value != "Later" {
		t.Fatalf("panel's target field: %+v, %v", f, ok)
	}
	if _, ok := tt.AccessNamed(locales.RpaFieldRole()); !ok {
		t.Errorf("panel lacks the element type: %q", tt.Texts())
	}
	press(t, tt, "Prepare")
	if _, ok := tt.AccessNamed(locales.RpaFieldMismatch()); !ok {
		t.Errorf("the step's panel lacks its mismatch choice: %q", tt.Texts())
	}
}

// What is typed in a field reaches the flow's YAML once typing pauses.
func TestRPAEditorFieldSaves(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	typeIn(t, tt, locales.RpaFieldFind(), "Not now")
	if got := stored(t, fp, id).Steps[0].Batch[1].Find; got != "Later" {
		t.Fatalf("saved before the pause: %q", got)
	}
	settle(tt)
	raw, err := os.ReadFile(filepath.Join(fp.flows.Dir(), id+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "find: Not now") {
		t.Errorf("YAML lacks the typed target:\n%s", raw)
	}
}

// A number field keeps the last whole number: "10s" stores nothing and goes
// back to 10 as the field loses the focus.
func TestRPAEditorNumberField(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	ta.rpa.sel.Set(prepare.AtOp(2))
	tt.Frame()
	typeIn(t, tt, locales.RpaFieldTimeout(), "10")
	settle(tt)
	if got := stored(t, fp, id).Steps[0].Batch[2].TimeoutMS; got != 10000 {
		t.Fatalf("stored %d ms, want 10000", got)
	}
	typeIn(t, tt, locales.RpaFieldTimeout(), "10s")
	settle(tt)
	if got := stored(t, fp, id).Steps[0].Batch[2].TimeoutMS; got != 10000 {
		t.Errorf("stored %d ms after 10s, want 10000", got)
	}
	tt.Key(0, mg.KeyTab)
	settle(tt)
	if f, _ := tt.AccessByRole(mg.RoleTextField, locales.RpaFieldTimeout()); f.Value != "10" {
		t.Errorf("field shows %q after leaving it, want 10", f.Value)
	}
}

// A library command goes below the selected line.
func TestRPAEditorLibraryInserts(t *testing.T) {
	ta, _, tt, _ := openEditor(t, editorFlow())
	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	press(t, tt, locales.RpaCmdKey())
	if got := ta.rpa.sel.Peek(); got != prepare.AtOp(2) {
		t.Fatalf("selected %v after the insert, want the op below the tap", got)
	}
	if f, ok := tt.AccessByRole(mg.RoleTextField, locales.RpaFieldShown()); ok {
		t.Errorf("the key's panel shows the wait's field: %+v", f)
	}
	if _, ok := tt.AccessNamed(locales.RpaFieldKey()); !ok {
		t.Errorf("the new op's panel lacks its key: %q", tt.Texts())
	}
}

// A problem selects its line and focuses its field.
func TestRPAEditorProblemGoesToLine(t *testing.T) {
	ta, _, tt, _ := openEditor(t, editorFlow())
	ta.rpa.sel.Set(spec.At(spec.SectionSteps).AtStep(1))
	tt.Frame()
	press(t, tt, locales.RpaCmdHold())
	ta.rpa.sel.Set(spec.At(spec.SectionFlow))
	tt.Frame()
	press(t, tt, locales.RpaLintOpMissingField())
	if got, want := ta.rpa.sel.Peek(), spec.At(spec.SectionSteps).AtStep(2).AtOp(0); got != want {
		t.Fatalf("selected %v, want the new group's long press %v", got, want)
	}
	if !tt.Focused(locales.RpaFieldFind()) {
		t.Errorf("the target field has no focus")
	}
}

// Undo takes an edit back, in the panel and in the store.
func TestRPAEditorUndo(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	typeIn(t, tt, locales.RpaFieldFind(), "Not now")
	settle(tt)
	press(t, tt, locales.RpaUndo())
	settle(tt)
	if f, _ := tt.AccessByRole(mg.RoleTextField, locales.RpaFieldFind()); f.Value != "Later" {
		t.Errorf("field shows %q after undo", f.Value)
	}
	if got := stored(t, fp, id).Steps[0].Batch[1].Find; got != "Later" {
		t.Errorf("stored %q after undo", got)
	}
}

// Deleting a line selects the line now nearest its place.
func TestRPAEditorDeleteSelectsNearest(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	press(t, tt, locales.SettingsDelete())
	if got := ta.rpa.sel.Peek(); got != prepare.AtOp(1) {
		t.Fatalf("selected %v, want the wait that took the tap's place", got)
	}
	settle(tt)
	ops := stored(t, fp, id).Steps[0].Batch
	if len(ops) != 2 || ops[1].Tool != "wait_for" {
		t.Errorf("stored ops %+v", ops)
	}
}

// A text check's text and any are one list of texts: one added is one
// more it accepts, and none is lost.
func TestRPAEditorCheckTexts(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	ta.rpa.sel.Set(prepare.AtCheck(0))
	tt.Frame()
	typeIn(t, tt, locales.RpaFieldShown(), "Welcome")
	tt.Key(0, mg.KeyEnter)
	settle(tt)
	c := stored(t, fp, id).Steps[0].Verify[0]
	if got := rpaTexts(c.Text, c.Any); !slices.Equal(got, []string{"Login", "Sign in", "Welcome"}) {
		t.Errorf("stored check %+v", c)
	}
	rpaSetCheckKind(&c, spec.CheckTextNotShown)
	if got := rpaTexts(c.Text, c.Any); !slices.Equal(got, []string{"Login", "Sign in", "Welcome"}) {
		t.Errorf("changing the kind lost the texts: %+v", c)
	}
}

// Emptying a condition's text keeps its field, and only Always takes the
// condition away.
func TestRPAEditorConditionKeepsKind(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	f, ok := tt.AccessByRole(mg.RoleTextField, locales.RpaFieldCondition())
	if !ok {
		t.Fatalf("no condition text: %q", tt.Texts())
	}
	tt.ClickAt(f.Bounds.Center())
	tt.Command("selectAll")
	tt.Key(0, mg.KeyBackspace)
	settle(tt)
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.RpaFieldCondition()); !ok {
		t.Fatal("the condition's field went as its text emptied")
	}
	if got := stored(t, fp, id).Steps[0].Batch[1].IfShown; got != "" {
		t.Errorf("stored condition %q", got)
	}
	tt.Type("Later")
	settle(tt)
	if got := stored(t, fp, id).Steps[0].Batch[1].IfShown; got != "Later" {
		t.Errorf("stored condition %q after typing again", got)
	}
}

// Undo takes back an insert from the library.
func TestRPAEditorUndoInsert(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	press(t, tt, locales.RpaCmdKey())
	settle(tt)
	if n := len(stored(t, fp, id).Steps[0].Batch); n != 4 {
		t.Fatalf("stored %d ops after the insert", n)
	}
	press(t, tt, locales.RpaUndo())
	settle(tt)
	ops := stored(t, fp, id).Steps[0].Batch
	if len(ops) != 3 || ops[2].Tool != "wait_for" {
		t.Errorf("stored ops %+v after undo", ops)
	}
}

// A save from outside the editor, as the assistant's, replaces the flow;
// edits not yet saved give way to it with a toast.
func TestRPAEditorFollowsStore(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	outside := func(name string) {
		f := stored(t, fp, id)
		f.Name = name
		if _, err := fp.flows.Save(f); err != nil {
			t.Fatal(err)
		}
		ta.readFlows()
		tt.Frame()
	}
	name := func() string { f, _ := tt.AccessByRole(mg.RoleTextField, locales.SettingsName()); return f.Value }
	outside("Price check 2")
	if name() != "Price check 2" || tt.HasText(locales.RpaChangedElsewhere()) {
		t.Fatalf("name %q after a save outside", name())
	}
	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	typeIn(t, tt, locales.RpaFieldFind(), "Not now")
	outside("Price check 3")
	if !tt.HasText(locales.RpaChangedElsewhere()) {
		t.Errorf("no toast as unsaved edits gave way")
	}
	settle(tt)
	f := stored(t, fp, id)
	if f.Name != "Price check 3" || f.Steps[0].Batch[1].Find != "Later" {
		t.Errorf("stored %q, %q: the edit overwrote the save outside", f.Name, f.Steps[0].Batch[1].Find)
	}
}

// focusRow selects the row showing text, which gives the list the focus.
func focusRow(t *testing.T, tt *mg.Tester, text string) {
	t.Helper()
	press(t, tt, text)
	if !tt.Focused(locales.RpaListLabel()) {
		t.Fatalf("the list has no focus after pressing %q", text)
	}
}

// opTools are the tools of the ops of the first step as stored.
func opTools(t *testing.T, fp *fakePilot, id string) []string {
	t.Helper()
	var out []string
	for _, op := range stored(t, fp, id).Steps[0].Batch {
		out = append(out, op.Tool)
	}
	return out
}

// The list's keys move, copy, delete, undo, fold and select.
func TestRPAEditorKeys(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	focusRow(t, tt, "Store")
	tt.Key(mg.Alt, mg.KeyDown)
	settle(tt)
	if got := opTools(t, fp, id); !slices.Equal(got, []string{"tap", "launch", "wait_for"}) || ta.rpa.sel.Peek() != prepare.AtOp(1) {
		t.Fatalf("⌥↓ left ops %v, selected %v", got, ta.rpa.sel.Peek())
	}
	tt.Key(mg.Cmd, mg.KeyD)
	settle(tt)
	if got := opTools(t, fp, id); !slices.Equal(got, []string{"tap", "launch", "launch", "wait_for"}) || ta.rpa.sel.Peek() != prepare.AtOp(2) {
		t.Fatalf("⌘D left ops %v, selected %v", got, ta.rpa.sel.Peek())
	}
	tt.Key(0, mg.KeyBackspace)
	settle(tt)
	if got := opTools(t, fp, id); len(got) != 3 || !tt.HasText(locales.RpaDeleted(locales.RpaCmdLaunch())) {
		t.Fatalf("⌫ left ops %v, toast %v", got, tt.HasText(locales.RpaDeleted(locales.RpaCmdLaunch())))
	}
	tt.Key(mg.Cmd, mg.KeyZ)
	settle(tt)
	if got := opTools(t, fp, id); len(got) != 4 {
		t.Fatalf("⌘Z left ops %v", got)
	}
	tt.Key(mg.Cmd|mg.Shift, mg.KeyZ)
	settle(tt)
	if got := opTools(t, fp, id); len(got) != 3 {
		t.Fatalf("⇧⌘Z left ops %v", got)
	}

	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	tt.Key(0, mg.KeyLeft)
	if !ta.rpa.folds.Peek()["prepare"] || ta.rpa.sel.Peek() != prepare {
		t.Fatalf("← folds %v, selected %v", ta.rpa.folds.Peek(), ta.rpa.sel.Peek())
	}
	tt.Key(0, mg.KeyRight)
	if ta.rpa.folds.Peek()["prepare"] {
		t.Fatalf("→ left the step folded")
	}
	tt.Key(0, mg.KeyDown)
	if got := ta.rpa.sel.Peek(); got != prepare.AtOp(0) {
		t.Fatalf("↓ selected %v", got)
	}

	tt.Key(0, mg.KeyEnter)
	if !tt.Focused(locales.RpaFieldFind()) {
		t.Fatalf("⏎ did not focus the panel's first field")
	}
	tt.Key(0, mg.KeyEscape)
	if !tt.Focused(locales.RpaListLabel()) {
		t.Fatalf("Escape in a field did not go back to the list")
	}
	tt.Key(0, mg.KeySlash)
	if !tt.Focused(locales.RpaLibSearch()) {
		t.Errorf("/ did not focus the library's search")
	}
}

// The palette finds what is typed, and ⏎ adds it below the line.
func TestRPAEditorPalette(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	focusRow(t, tt, "Later")
	tt.Key(mg.Shift, mg.KeyEnter)
	if !tt.Focused(locales.RpaPalette()) {
		t.Fatalf("⇧⏎ opened no palette: %q", tt.Texts())
	}
	tt.Type(locales.RpaCmdHold())
	tt.Key(0, mg.KeyEnter)
	settle(tt)
	ops := stored(t, fp, id).Steps[0].Batch
	if cmd, _ := spec.CommandOf(ops[2]); len(ops) != 4 || cmd.ID != "hold" {
		t.Fatalf("stored ops %+v", ops)
	}
	if got := ta.rpa.sel.Peek(); got != prepare.AtOp(2) {
		t.Errorf("selected %v, want the long press", got)
	}
	if tt.HasText(locales.RpaLibNone()) || tt.Focused(locales.RpaPalette()) {
		t.Errorf("the palette stayed open")
	}
	focusRow(t, tt, "Later")
	tt.Key(mg.Shift, mg.KeyEnter)
	tt.Key(0, mg.KeyEscape)
	if _, open := tt.AccessByRole(mg.RoleTextField, locales.RpaPalette()); open || !tt.Focused(locales.RpaListLabel()) {
		t.Errorf("Escape left the palette open (%v) or the list without the focus", open)
	}
}

// The context menu's Add condition shows the op's condition, focused.
func TestRPAEditorMenuAddsCondition(t *testing.T) {
	ta, _, tt, _ := openEditor(t, editorFlow())
	if err := tt.RightClick("Home"); err != nil {
		t.Fatal(err)
	}
	if got := ta.rpa.sel.Peek(); got != prepare.AtOp(2) {
		t.Fatalf("right-click selected %v", got)
	}
	if !slices.Contains(tt.Menu(), locales.RpaMoveDown()) {
		t.Fatalf("menu %q lacks the moves", tt.Menu())
	}
	if err := tt.ChooseMenuItem(locales.RpaAddCondition()); err != nil {
		t.Fatalf("%v in %q", err, tt.Menu())
	}
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.RpaFieldCondition()); !ok || !tt.Focused(locales.RpaFieldCondition()) {
		t.Errorf("the condition's text is not focused: %v", ok)
	}
	if err := tt.RightClick(locales.RpaLinePreflight()); err != nil {
		t.Fatal(err)
	}
	if m := tt.Menu(); !slices.Equal(m, []string{locales.RpaAddBelow()}) {
		t.Errorf("the preflight's menu is %q", m)
	}
	tt.CloseMenu()
}

// dragTo drags from the middle of a to b's, dy below its middle.
func dragTo(t *testing.T, tt *mg.Tester, a, b string, dy float32, before func()) {
	t.Helper()
	from, ok := tt.Find(a)
	to, ok2 := tt.Find(b)
	if !ok || !ok2 {
		t.Fatalf("no %q or %q in %q", a, b, tt.Texts())
	}
	p := to.Center()
	p.Y += dy
	tt.Press(from.Center(), 0)
	tt.MoveTo(mg.Point{X: from.Center().X + 10, Y: from.Center().Y + 10})
	tt.MoveTo(p)
	if before != nil {
		before()
	}
	tt.Release(p)
	settle(tt)
}

// A command dragged from the library onto an AI step lands in a new
// action group after it.
func TestRPAEditorDragFromLibrary(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	dragTo(t, tt, locales.RpaCmdKey(), "Sign in to Store", 0, func() {
		if !tt.HasText(locales.RpaNewGroup()) {
			t.Errorf("the insertion line does not say a new group")
		}
	})
	steps := stored(t, fp, id).Steps
	if len(steps) != 3 || steps[2].Kind != spec.KindBatch || len(steps[2].Batch) != 1 || steps[2].Batch[0].Tool != "key" {
		t.Fatalf("stored steps %+v", steps)
	}
	if got := ta.rpa.sel.Peek(); got != spec.At(spec.SectionSteps).AtStep(2).AtOp(0) {
		t.Errorf("selected %v", got)
	}
	if tt.HasText(locales.RpaNewGroup()) {
		t.Errorf("the insertion line stayed after the drop")
	}
}

// An op dragged onto another group's op moves there, and Escape gives a
// drag up.
func TestRPAEditorDragMovesOp(t *testing.T) {
	f := editorFlow()
	f.Steps = append(f.Steps, spec.Step{ID: "finish", Title: "Finish", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "wait_gone", Text: "Spinner"}}})
	ta, fp, tt, id := openEditor(t, f)
	from, _ := tt.Find("Later")
	tt.Press(from.Center(), 0)
	tt.MoveTo(mg.Point{X: from.Center().X, Y: from.Center().Y + 40})
	tt.Key(0, mg.KeyEscape)
	tt.Release(mg.Point{X: from.Center().X, Y: from.Center().Y + 40})
	settle(tt)
	if got := opTools(t, fp, id); len(got) != 3 {
		t.Fatalf("the drag given up moved ops: %v", got)
	}
	dragTo(t, tt, "Later", "Spinner", 8, nil)
	steps := stored(t, fp, id).Steps
	if len(steps[0].Batch) != 2 || len(steps[2].Batch) != 2 || steps[2].Batch[1].Find != "Later" {
		t.Fatalf("stored steps %+v", steps)
	}
	if got := ta.rpa.sel.Peek(); got != spec.At(spec.SectionSteps).AtStep(2).AtOp(1) {
		t.Errorf("selected %v", got)
	}
}

// toastUndo is the Undo button of the toast showing, below the toolbar's.
func toastUndo(tt *mg.Tester) (mg.Rect, bool) {
	var r mg.Rect
	ok := false
	for _, n := range tt.AccessAll() {
		if n.Role == mg.RoleButton && n.Name == locales.RpaUndo() && (!ok || n.Bounds.Y > r.Y) {
			r, ok = n.Bounds, true
		}
	}
	if !ok || r.Y < 200 {
		return mg.Rect{}, false
	}
	return r, true
}

// The delete toast's Undo brings the deleted op back.
func TestRPAEditorDeleteToastUndoes(t *testing.T) {
	_, fp, tt, id := openEditor(t, editorFlow())
	focusRow(t, tt, "Later")
	tt.Key(0, mg.KeyBackspace)
	settle(tt)
	b, ok := toastUndo(tt)
	if !ok || len(opTools(t, fp, id)) != 2 {
		t.Fatalf("no toast's Undo (%v) or ops %v", ok, opTools(t, fp, id))
	}
	tt.ClickAt(b.Center())
	settle(tt)
	if got := opTools(t, fp, id); !slices.Equal(got, []string{"launch", "tap", "wait_for"}) {
		t.Fatalf("ops %v after the toast's Undo", got)
	}
}

// An edit after a delete, or leaving the editor, closes its toast, which
// then undoes nothing.
func TestRPAEditorDeleteToastGoes(t *testing.T) {
	ta, fp, tt, id := openEditor(t, editorFlow())
	focusRow(t, tt, "Later")
	tt.Key(0, mg.KeyBackspace)
	tt.Key(mg.Cmd, mg.KeyD)
	settle(tt)
	if _, ok := toastUndo(tt); ok || tt.HasText(locales.RpaDeleted(locales.RpaCmdTap())) {
		t.Fatalf("the toast stayed after an edit")
	}
	if got := opTools(t, fp, id); !slices.Equal(got, []string{"launch", "wait_for", "wait_for"}) {
		t.Fatalf("ops %v", got)
	}
	focusRow(t, tt, "Store")
	tt.Key(0, mg.KeyBackspace)
	ta.rpa.resetToList()
	settle(tt)
	if tt.HasText(locales.RpaDeleted(locales.RpaCmdLaunch())) {
		t.Errorf("the toast stayed after leaving the editor")
	}
}

// Typing {{ in a field lists the flow's variables, and Enter puts the one
// picked in; a name no variable has is offered to add.
func TestRPAEditorVarCompletion(t *testing.T) {
	f := editorFlow()
	f.Steps[1].Agent.Goal = "Sign in as {{email}}"
	ta, fp, tt, id := openEditor(t, f)
	ta.rpa.sel.Set(prepare.AtOp(1))
	tt.Frame()
	typeIn(t, tt, locales.RpaFieldFind(), "Hi {{em")
	tt.Frame()
	tt.Key(0, mg.KeyEnter)
	settle(tt)
	if got := stored(t, fp, id).Steps[0].Batch[1].Find; got != "Hi {{email}}" {
		t.Errorf("find %q after picking email", got)
	}
	typeIn(t, tt, locales.RpaFieldFind(), "{{city")
	tt.Frame()
	if !tt.HasText(locales.RpaVarAdd("city")) {
		t.Fatalf("no offer to add city: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEnter)
	settle(tt)
	if got := stored(t, fp, id).Steps[0].Batch[1].Find; got != "{{city}}" {
		t.Errorf("find %q after adding city", got)
	}
}

// A variable in the list opens its card: the lines that use it, and a new
// name for it everywhere.
func TestRPAEditorVarCard(t *testing.T) {
	f := editorFlow()
	f.Steps[0].Batch[1].Find = "{{who}}"
	f.Steps[1].Agent.Goal = "Sign in as {{who}}"
	_, fp, tt, id := openEditor(t, f)
	at, ok := tt.Find("who")
	if !ok {
		t.Fatalf("no variable in the list: %q", tt.Texts())
	}
	tt.ClickAt(mg.Point{X: at.X + 8, Y: at.Center().Y}) // the chip starts the line's text
	tt.Frame()
	for _, want := range []string{locales.RpaVarAtRun(), "Prepare · " + locales.RpaCmdTap(), "Sign in · " + locales.RpaCmdAgent()} {
		if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("the card lacks %q: %q", want, tt.Texts())
		}
	}
	typeIn(t, tt, locales.RpaVarRename(), "person")
	tt.Key(0, mg.KeyEnter)
	settle(tt)
	got := stored(t, fp, id)
	if got.Steps[0].Batch[1].Find != "{{person}}" || got.Steps[1].Agent.Goal != "Sign in as {{person}}" {
		t.Errorf("renamed flow %+v", got.Steps)
	}
}
