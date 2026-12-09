package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// The fake runner changes tasks while they run, as operator.Runner does;
// what the person did lands in jobCalls.

func (f *fakePilot) call(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobCalls = append(f.jobCalls, fmt.Sprintf(format, args...))
}

func (f *fakePilot) calls() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.jobCalls, ",")
}

func (f *fakePilot) AddPhones(id string, devices []string) error {
	f.call("add-phones %s %v", id, devices)
	return nil
}

func (f *fakePilot) Rejoin(id, device string) error {
	f.call("rejoin %s %s", id, device)
	return nil
}

func (f *fakePilot) AddRows(id string, rows [][]string) error {
	f.call("add-rows %s %v", id, rows)
	return nil
}

func (f *fakePilot) SetConcurrency(id string, n int) error {
	f.call("concurrency %s %d", id, n)
	f.setJob(id, func(j *operator.Job) { j.Spec.Concurrency = n })
	return nil
}

func (f *fakePilot) SetJobMode(id string, m policy.Mode) error {
	f.call("mode %s %s", id, m)
	f.setJob(id, func(j *operator.Job) { j.Spec.Mode = m })
	return nil
}

func (f *fakePilot) JobMode(id string) (policy.Mode, bool) {
	j, ok := f.Job(id)
	return j.Spec.Mode, ok && j.Spec.Mode != ""
}

func (f *fakePilot) EditInstruction(id, text string, rerun bool) error {
	f.call("edit %s %v %s", id, rerun, text)
	return nil
}

func (f *fakePilot) ContinueJob(id string) error {
	f.call("continue %s", id)
	return nil
}

func (f *fakePilot) AcceptRow(id string, row int, values map[string]operator.Value) error {
	var parts []string
	for k, v := range values {
		parts = append(parts, k+"="+valueText(v))
	}
	slices.Sort(parts)
	f.call("accept %s %d %s", id, row, strings.Join(parts, ";"))
	return nil
}

func (f *fakePilot) AnswerHeld(id string, row int, allow bool) error {
	f.call("held %s %d %v", id, row, allow)
	return nil
}

// WriteBack adds an empty column for each field to the task's dataset, as
// the runner writes them, unless writeErr says no.
func (f *fakePilot) WriteBack(id string, fields []string, replace bool) (dataset.Written, error) {
	f.call("write-back %s %v %v", id, fields, replace)
	if f.writeErr != nil {
		return dataset.Written{}, f.writeErr
	}
	j, _ := f.Job(id)
	var ws []dataset.Write
	for _, name := range fields {
		ws = append(ws, dataset.Write{Column: name, Source: &dataset.Origin{Job: id, Title: j.Spec.Heading(), At: time.Now()}, Values: map[string]string{}})
	}
	return f.datasets.WriteColumns(j.Spec.Source.Dataset, ws)
}

func (f *fakePilot) UndoWriteBack(ds string) error {
	f.call("undo %s", ds)
	return f.datasets.Undo(ds)
}

func (f *fakePilot) EditProposal(id string, p operator.Proposal) error {
	var parts []string
	for _, t := range p.Tasks {
		parts = append(parts, fmt.Sprintf("%v:%s", t.Phones, t.Instruction))
	}
	f.call("proposal %s %s", id, strings.Join(parts, "|"))
	return nil
}

// newFleetApp is a task's page over demoJob.
func newFleetApp(t *testing.T, change func(*operator.Job)) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, tt, j := newJobsApp(t)
	if change != nil {
		change(&j)
	}
	fp.jobList = []operator.Job{j}
	ta.openJob(j.ID)
	refreshJobs(ta, tt)
	return ta, fp, tt
}

// clickNth clicks the button of that name at i, from the end when i < 0,
// and says how many there are.
func clickNth(t *testing.T, tt *mg.Tester, name string, i int) int {
	t.Helper()
	var all []mg.AccessInfo
	for _, e := range tt.AccessAll() {
		if e.Role == mg.RoleButton && e.Name == name {
			all = append(all, e)
		}
	}
	if i < 0 {
		i += len(all)
	}
	if i < 0 || i >= len(all) {
		t.Fatalf("no button %q at %d of %d", name, i, len(all))
	}
	b := all[i].Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
	return len(all)
}

// waitCalls waits for the runner to have been called so.
func waitCalls(t *testing.T, ta *testApp, f *fakePilot, want string) {
	t.Helper()
	ta.waitFor(t, want, func() bool { return f.calls() == want })
}

// Needs with one Merge key are one card; a request on its own or without a
// key is a card of its own, in the order they came.
func TestMergeNeeds(t *testing.T) {
	needs := []gateway.NeedView{
		{ID: "a", Merge: "m1"}, {ID: "b"}, {ID: "c", Merge: "m2"}, {ID: "d", Merge: "m1"}, {ID: "e"},
	}
	var got []string
	for _, b := range mergeNeeds(needs) {
		var ids []string
		for _, n := range b.needs {
			ids = append(ids, n.ID)
		}
		got = append(got, strings.Join(ids, "+"))
	}
	if want := []string{"a+d", "b", "c", "e"}; !slices.Equal(got, want) {
		t.Errorf("bunches %v, want %v", got, want)
	}
}

// A payment or Automan's own ask is answered phone by phone unless the
// task's mode lifts it; Allow all is for two or more of the rest.
func TestNeedsPerPhone(t *testing.T) {
	pay := gateway.NeedView{Classes: []policy.AskClass{policy.AskPayment}}
	fixed := gateway.NeedView{Classes: []policy.AskClass{policy.AskFixed}}
	person := gateway.NeedView{Classes: []policy.AskClass{policy.AskPerson}}
	for _, c := range []struct {
		n    gateway.NeedView
		mode policy.Mode
		want bool
	}{
		{pay, policy.ModeRules, true},
		{pay, policy.ModeAuto, true},
		{pay, policy.ModeFull, false},
		{fixed, policy.ModeAuto, true},
		{person, policy.ModeRules, false},
		{gateway.NeedView{}, policy.ModeRules, false},
	} {
		if got := perPhone(c.n, c.mode); got != c.want {
			t.Errorf("perPhone(%v, %s) = %v", c.n.Classes, c.mode, got)
		}
	}
	two := needBunch{needs: []gateway.NeedView{person, person}}
	if !two.bulk(policy.ModeRules) || (needBunch{needs: []gateway.NeedView{person}}).bulk(policy.ModeRules) {
		t.Error("Allow all is for two or more")
	}
	if (needBunch{needs: []gateway.NeedView{person, pay}}).bulk(policy.ModeAuto) {
		t.Error("a payment the mode does not lift went into Allow all")
	}
}

// A task's merged approvals show one card with Allow all, which answers each;
// payments on its phones under Rules have an Allow of their own instead.
func TestJobNeedsAllowAll(t *testing.T) {
	ta, _, tt := newFleetApp(t, nil)
	id := ta.devices[0].Info.ID
	need := func(nid string, row int, classes ...policy.AskClass) gateway.NeedView {
		return gateway.NeedView{ID: nid, Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", Job: "job1", Row: row,
			Title: "Post the review?", Rule: "Posting", Classes: classes, Merge: fmt.Sprintf("job1/post/%d", classes[0])}
	}
	ta.needs = []gateway.NeedView{need("n1", 4, policy.AskPerson), need("n2", 5, policy.AskPerson)}
	ta.openNeeds("job1")
	tt.Frame()
	if !hasText(tt, joinDot(locales.NeedsApprovalEyebrow(), locales.NeedsOnPhones(2))) {
		t.Fatalf("no merged card: %q", tt.Texts())
	}
	press(t, tt, locales.NeedsAllowAll())
	var got []string
	for _, x := range ta.answered {
		got = append(got, x.need.ID+":"+string(x.d))
	}
	if want := []string{"n1:" + string(gateway.AllowOnce), "n2:" + string(gateway.AllowOnce)}; !slices.Equal(got, want) {
		t.Errorf("answered %v, want %v", got, want)
	}

	ta.answered = nil
	ta.needs = []gateway.NeedView{need("p1", 4, policy.AskPayment), need("p2", 5, policy.AskPayment)}
	tt.Frame()
	if _, ok := tt.AccessByRole(mg.RoleButton, locales.NeedsAllowAll()); ok {
		t.Fatalf("payments under Rules offer Allow all: %q", tt.Texts())
	}
	if n := clickNth(t, tt, locales.NeedsAllow(), 1); n != 2 {
		t.Fatalf("%d Allow buttons, want one for each phone", n)
	}
	if len(ta.answered) != 1 || ta.answered[0].need.ID != "p2" {
		t.Errorf("answered %+v", ta.answered)
	}
}

// Edit instruction saves the words for the rows not started unless the
// person chooses to run the ended ones again too.
func TestEditInstructionChoice(t *testing.T) {
	for _, rerun := range []bool{false, true} {
		ta, f, tt := newFleetApp(t, nil)
		press(t, tt, locales.JobsEditInstruction())
		typeIn(t, tt, locales.JobsEditInstruction(), "Open the store and read the price")
		if rerun {
			pickRole(t, tt, mg.RoleRadio, locales.JobsEditRerun(3))
		}
		press(t, tt, locales.JobsEditSave(2))
		waitCalls(t, ta, f, fmt.Sprintf("edit job1 %v Open the store and read the price", rerun))
		ta.waitFor(t, "the sheet to close", func() bool { return !ta.jobs.edit.open })
	}
}

// A row in review takes the values the person typed, read by their fields'
// types, and Accept gives the runner the ones that changed or were unsure.
func TestAcceptReview(t *testing.T) {
	price, open := 12.5, true
	ta, f, tt := newFleetApp(t, func(j *operator.Job) {
		j.Spec.Outputs = []operator.OutputField{{Name: "Price", Type: operator.FieldNumber}, {Name: "Open", Type: operator.FieldBool}, {Name: "Note"}}
		j.Subs[1].State = operator.SubReview
		j.Subs[1].Values = map[string]operator.Value{"Price": {Number: &price, Unsure: true}, "Open": {Bool: &open}, "Note": {Text: "fine"}}
	})
	ta.jobs.table = true
	ta.jobs.row = 2
	settle(ta, tt)
	typeIn(t, tt, "Price", "abc")
	clickNth(t, tt, locales.JobsAccept(), -1) // the drawer's, after the card's
	if want := locales.JobsErrFieldValue("Price", locales.DatasetsKindNumber()); !hasText(tt, want) {
		t.Fatalf("no %q: %q", want, tt.Texts())
	}
	typeIn(t, tt, "Price", "13")
	clickNth(t, tt, locales.JobsAccept(), -1)
	waitCalls(t, ta, f, "accept job1 2 Price=13")
}

// A held row is allowed or denied from its card in Needs you, which the
// task's line of what it waits for opens.
func TestHeldRow(t *testing.T) {
	ta, f, tt := newFleetApp(t, func(j *operator.Job) {
		j.Subs[4].State = operator.SubHeld
		j.Subs[4].Held = &operator.Held{Rule: "Payments", Title: "Pay $3?", Until: time.Now().Add(time.Hour)}
	})
	mustHave(t, tt, locales.NeedsThings(1), locales.NeedsKindHeld(1))
	press(t, tt, locales.OthersNeedGo())
	settle(ta, tt)
	if ta.page != pageNeeds || ta.needsShown != "job1" || !hasText(tt, locales.NeedsHeldEyebrow()) {
		t.Fatalf("no held card: %q", tt.Texts())
	}
	press(t, tt, locales.NeedsDeny())
	waitCalls(t, ta, f, "held job1 5 false")
}

// The stepper's + up to every phone sets 0, so that phones added later work
// too; − sets the number.
func TestConcurrencyStepper(t *testing.T) {
	ta, f, tt := newFleetApp(t, func(j *operator.Job) {
		j.Spec.Target.Phones = append(j.Spec.Target.Phones, "p2", "p3")
		j.Spec.Concurrency = 2
	})
	press(t, tt, "+ "+locales.JobsAtOnce())
	waitCalls(t, ta, f, "concurrency job1 0")
	refreshJobs(ta, tt)
	press(t, tt, "− "+locales.JobsAtOnce())
	waitCalls(t, ta, f, "concurrency job1 0,concurrency job1 2")
}

// Only the typed values that changed, or whose value was unsure, are
// accepted, read by their fields' types.
func TestAcceptedValues(t *testing.T) {
	n := 3.0
	fields := []operator.OutputField{{Name: "N", Type: operator.FieldNumber}, {Name: "T"}, {Name: "B", Type: operator.FieldBool}}
	had := map[string]operator.Value{"N": {Number: &n}, "T": {Text: "x", Unsure: true}}
	got, err := acceptedValues(fields, had, map[string]string{"N": "3", "T": "x", "B": locales.JobsYes()})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["T"].Text != "x" || got["B"].Bool == nil || !*got["B"].Bool {
		t.Errorf("accepted %+v", got)
	}
}

// Run again starts the task with its current instruction and its own rows.
func TestRunAgain(t *testing.T) {
	ta, fp, tt, _ := newJobsApp(t)
	fp.setJob("job1", func(j *operator.Job) {
		j.State = operator.JobDone
		j.Spec.Dist, j.Spec.Source = operator.DistRows, operator.Source{Kind: operator.SourceRows}
		j.Spec.Instructions = append(j.Spec.Instructions, operator.Instruction{Version: 2, Text: "Open the store again"})
	})
	ta.openJob("job1")
	refreshJobs(ta, tt)
	press(t, tt, locales.JobsRunAgain())
	ta.waitFor(t, "the new task", func() bool { return !ta.jobs.busy })
	if len(ta.toasts) > 0 {
		t.Fatalf("toasts %q", ta.toasts)
	}
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if len(fp.jobs) != 1 {
		t.Fatalf("started %d tasks", len(fp.jobs))
	}
	s := fp.jobs[0].spec
	if len(s.Instructions) != 1 || s.Instructions[0].Text != "Open the store again" || len(s.Source.Rows) != 6 || s.Source.Rows[2][0] != "East Dock" ||
		!slices.Equal(s.Source.Columns, []string{"Name"}) {
		t.Errorf("spec %+v", s)
	}
}

// Write back writes the fields ticked; a column the dataset has of its own
// waits for Replace; once written the banner names the fields, and Undo
// takes them out again.
func TestWriteBackFlow(t *testing.T) {
	ta, fp, tt, _ := newJobsApp(t)
	info := saveDataset(t, fp, "Stores", "Name\nNorth Gate\nOld Port\n")
	fp.setJob("job1", func(j *operator.Job) {
		j.State = operator.JobDone
		j.Spec.Source = operator.Source{Kind: operator.SourceDataset, Dataset: info.ID}
		j.Spec.Outputs = []operator.OutputField{{Name: "Price", Type: operator.FieldNumber}, {Name: "Hours"}}
	})
	f := fp
	f.writeErr = &operator.ColumnTakenError{Columns: []string{"Price"}}
	ta.opt.Pilot = f
	ta.openJob("job1")
	refreshJobs(ta, tt)
	if !hasText(tt, locales.JobsWriteBackTo("Stores")) {
		t.Fatalf("no banner: %q", tt.Texts())
	}
	pickRole(t, tt, mg.RoleCheckBox, "Hours")
	press(t, tt, locales.JobsWriteBack())
	ta.waitFor(t, "Replace", func() bool { tt.Frame(); return hasText(tt, locales.JobsWriteReplace()) })
	f.writeErr = nil
	press(t, tt, locales.JobsWriteReplace())
	written := locales.JobsWrittenBack("Stores", "Price")
	ta.waitFor(t, "the fields written", func() bool { tt.Frame(); return hasText(tt, written) })
	press(t, tt, locales.JobsUndo())
	ta.waitFor(t, "the banner again", func() bool { tt.Frame(); return hasText(tt, locales.JobsWriteBackTo("Stores")) })
	if want := "write-back job1 [Price] false,write-back job1 [Price] true,undo " + info.ID; f.calls() != want {
		t.Errorf("calls %q, want %q", f.calls(), want)
	}
}
