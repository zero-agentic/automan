package ui

import (
	"errors"
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// pickRole clicks the element of the role and name.
func pickRole(t *testing.T, tt *mg.Tester, role mg.AccessRole, name string) {
	t.Helper()
	e, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %q in %q", name, tt.Texts())
	}
	tt.ClickAt(e.Bounds.Center())
	tt.Frame()
}

func phone(id string, status gateway.DeviceStatus) gateway.DeviceView {
	d := gateway.DeviceView{Info: driver.Info{ID: id, Name: id, State: driver.StateOnline}, Status: status}
	if status == gateway.DeviceOffline {
		d.Info.State = driver.StateOffline
	}
	return d
}

// The form becomes the spec: the split, its data as the source, how rows
// go to phones, the total, the apps; a task for one phone that splits
// nothing is a chat.
func TestSendSpec(t *testing.T) {
	one := operator.Target{Phones: []string{"a"}}
	table := dataset.Table{Info: dataset.Info{Columns: []dataset.Column{{Name: "Store"}, {Name: "Phone"}}}, Cells: [][]string{{"North", "a"}, {"Port", "b"}}}

	f := newSendForm()
	f.text.Set(" Check prices ")
	f.mode.Set(policy.ModeAuto)
	s, err := f.spec(one)
	if err != nil || s.Dist != operator.DistEach || s.Current().Text != "Check prices" || s.Mode != policy.ModeAuto || !chatTask(s) {
		t.Errorf("plain task: %+v, %v, chat %v", s, err, chatTask(s))
	}
	for _, change := range []func(*sendForm){
		func(f *sendForm) { f.trial.Set(true) },
		func(f *sendForm) { f.outputs.Set([]operator.OutputField{{Name: "price", Type: operator.FieldNumber}}) },
	} {
		g := newSendForm()
		g.text.Set(" Check prices ")
		change(g)
		if s, _ := g.spec(one); chatTask(s) {
			t.Errorf("%+v is taken for a chat", s)
		}
	}
	if s, _ := f.spec(operator.Target{Phones: []string{"a", "b"}}); chatTask(s) {
		t.Error("two phones are taken for a chat")
	}
	if s, _ := f.spec(operator.Target{Group: "g1"}); chatTask(s) {
		t.Error("a group is taken for a chat")
	}

	f = newSendForm()
	f.text.Set("Check {{Store}}")
	f.dist.Set(slices.Index(sendDists, operator.DistRows))
	f.data.Set(sendData{kind: dataTable, table: table})
	f.assign.Set(slices.Index(sendAssigns, operator.AssignColumn))
	f.phone.Set("Phone")
	f.name.Set("Store")
	f.total.Set("12.5")
	f.retry.Set(2)
	f.once.Set("3")
	s, err = f.spec(one)
	if err != nil {
		t.Fatal(err)
	}
	if s.Source.Kind != operator.SourceRows || !slices.Equal(s.Source.Columns, []string{"Store", "Phone"}) || len(s.Source.Rows) != 2 ||
		s.Assign != operator.AssignColumn || s.PhoneColumn != "Phone" || s.NameColumn != "Store" || s.Total != 12.5 || s.Retry != 2 || s.Concurrency != 3 {
		t.Errorf("by data: %+v", s)
	}
	f.assign.Set(slices.Index(sendAssigns, operator.AssignQueue))
	if s, _ := f.spec(one); s.PhoneColumn != "" {
		t.Errorf("the phone column stays without its assign: %+v", s)
	}
	f.dist.Set(slices.Index(sendDists, operator.DistEach))
	if s, _ := f.spec(one); s.Source.Kind != "" {
		t.Errorf("data goes with Every phone: %+v", s.Source)
	}

	f = newSendForm()
	f.text.Set("x")
	f.dist.Set(slices.Index(sendDists, operator.DistRows))
	f.data.Set(sendData{kind: dataSet, dsID: "ds1"})
	if s, _ := f.spec(one); s.Source.Kind != operator.SourceDataset || s.Source.Dataset != "ds1" || s.Assign != operator.AssignQueue {
		t.Errorf("dataset: %+v", s)
	}
	f = newSendForm()
	f.text.Set("x")
	f.dist.Set(slices.Index(sendDists, operator.DistRows))
	f.data.Set(sendData{kind: dataJob, jobID: "j1"})
	if s, _ := f.spec(one); s.Source.Kind != operator.SourceJob || s.Source.Job != "j1" {
		t.Errorf("last result: %+v", s.Source)
	}

	f = newSendForm()
	f.text.Set("x")
	f.total.Set("a lot")
	if _, err := f.spec(one); !errors.Is(err, operator.ErrLimits) {
		t.Errorf("a total that is no number: %v", err)
	}
	f = newSendForm()
	f.text.Set("x")
	f.appsOnly.Set(true)
	if _, err := f.spec(one); !errors.Is(err, errNoApps) {
		t.Errorf("no app chosen: %v", err)
	}
	f.apps.apps.Set("Dinely")
	if s, err := f.spec(one); err != nil || !slices.Equal(s.Apps, []string{"Dinely"}) || chatTask(s) {
		t.Errorf("apps: %+v, %v", s.Apps, err)
	}
}

// sendApp is All phones of the demo's phone, idle, with Ask Automan.
func sendApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	fp.idle = []string{ta.devices.Peek()[0].Info.ID}
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1280, 900)
	tt.Frame()
	return ta, fp, tt
}

// A task for the one idle phone, split Every phone, with no total, is a
// chat on it, as the phone's own box starts.
func TestSendTaskChat(t *testing.T) {
	ta, fp, tt := sendApp(t)
	id := ta.devices.Peek()[0].Info.ID
	ta.openSend()
	tt.Frame()
	typeIn(t, tt, locales.SendInstruction(), "Open Clock")
	ta.compose.total.Set("")
	ta.compose.totalSet.Set(true)
	tt.Frame()
	press(t, tt, locales.AskStart())
	tt.Frame()
	if len(fp.started) != 1 || fp.started[0].device != id || fp.started[0].task != "Open Clock" || len(fp.jobs) != 0 {
		t.Fatalf("started %+v, jobs %d", fp.started, len(fp.jobs))
	}
	if ta.compose.text.Peek() != "" {
		t.Errorf("the text stays: %q", ta.compose.text.Peek())
	}
}

// With an output the task is a job, which opens its page.
func TestSendTaskJob(t *testing.T) {
	ta, fp, tt := sendApp(t)
	ta.openSend()
	tt.Frame()
	typeIn(t, tt, locales.SendInstruction(), "Read the battery")
	typeIn(t, tt, locales.SendOutputName(), "level")
	press(t, tt, locales.SendAddOutput())
	tt.Frame()
	pickRole(t, tt, mg.RoleSwitch, locales.SendTrial())
	press(t, tt, locales.SendStartTrial())
	ta.waitFor(t, "job started", func() bool {
		tt.Frame()
		fp.mu.Lock()
		n := len(fp.jobs)
		fp.mu.Unlock()
		return n == 1 && !ta.compose.page.Peek()
	})
	fp.mu.Lock()
	s := fp.jobs[0].spec
	started := len(fp.started)
	fp.mu.Unlock()
	if started != 0 {
		t.Fatalf("chats %d", started)
	}
	if !s.Trial || len(s.Outputs) != 1 || s.Outputs[0] != (operator.OutputField{Name: "level", Type: operator.FieldText}) ||
		!slices.Equal(s.Target.Phones, []string{ta.devices.Peek()[0].Info.ID}) {
		t.Errorf("spec: %+v", s)
	}
	if ta.page.Peek() != pageTasks || ta.jobs.open.Peek() != "job1" || ta.compose.page.Peek() {
		t.Errorf("page %v, job %q, send page %v", ta.page.Peek(), ta.jobs.open.Peek(), ta.compose.page.Peek())
	}
}

// Pasted rows go to the task as they are, every column a variable.
func TestSendPastedRows(t *testing.T) {
	ta, fp, tt := sendApp(t)
	ta.openSend()
	ta.compose.text.Set("Sign in as {{Email}} with {{Password}}")
	tt.Frame()
	press(t, tt, locales.SendByData())
	tt.Frame()
	press(t, tt, locales.SendChooseData())
	tt.Frame()
	press(t, tt, locales.SendPaste())
	frameUntil(t, ta, tt, locales.SendPasteTitle())
	typeIn(t, tt, locales.SendPasteTitle(), "Email,Password\nli.na@corp-test.com,Tr0ub4dor&3\n")
	press(t, tt, locales.SendUse())
	tt.Frame()
	if sendDists[ta.compose.dist.Peek()] != operator.DistRows || !slices.Equal(ta.compose.data.Peek().columns(), []string{"Email", "Password"}) {
		t.Fatalf("split %q, columns %q", sendDists[ta.compose.dist.Peek()], ta.compose.data.Peek().columns())
	}
	press(t, tt, locales.AskStart())
	ta.waitFor(t, "job started", func() bool {
		tt.Frame()
		fp.mu.Lock()
		n := len(fp.jobs)
		fp.mu.Unlock()
		return n == 1
	})
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if fp.jobs[0].spec.Source.Kind != operator.SourceRows || fp.jobs[0].spec.Source.Rows[0][1] != "Tr0ub4dor&3" {
		t.Fatalf("jobs: %+v", fp.jobs)
	}
}

// A template keeps the whole form, its phones with it, and fills it again.
func TestSendTemplate(t *testing.T) {
	ta, fp, tt := sendApp(t)
	id := ta.devices.Peek()[0].Info.ID
	ta.phone.wall.sel.Set([]string{id})
	ta.openSend()
	f := ta.compose
	f.text.Set("Check prices")
	f.dist.Set(slices.Index(sendDists, operator.DistEach))
	f.retry.Set(2)
	f.outputs.Set([]operator.OutputField{{Name: "price", Type: operator.FieldNumber}})
	tt.Frame()
	press(t, tt, locales.JobsSaveTemplate())
	frameUntil(t, ta, tt, locales.SettingsSave())
	press(t, tt, locales.SettingsSave())
	tt.Frame()
	list := fp.templates.List()
	if len(list) != 1 || list[0].Spec.Retry != 2 || !slices.Equal(list[0].Spec.Target.Phones, []string{id}) {
		t.Fatalf("templates: %+v", list)
	}

	f.reset()
	ta.phone.wall.sel.Set(nil)
	tt.Frame()
	press(t, tt, locales.JobsTemplatesTitle())
	tt.Frame()
	press(t, tt, list[0].Name)
	tt.Frame()
	if f.text.Peek() != "Check prices" || sendDists[f.dist.Peek()] != operator.DistEach || f.retry.Peek() != 2 || len(f.outputs.Peek()) != 1 || !slices.Equal(ta.phone.wall.sel.Peek(), []string{id}) {
		t.Errorf("the form from the template: text %q, dist %v, retry %d, outputs %d, sel %v", f.text.Peek(), sendDists[f.dist.Peek()], f.retry.Peek(), len(f.outputs.Peek()), ta.phone.wall.sel.Peek())
	}
}

// A template that names a phone that is away keeps it as the target, never
// the idle phones.
func TestSendTemplateKeepsItsPhones(t *testing.T) {
	ta, _, tt := sendApp(t)
	ta.useTemplate(operator.Template{Name: "Stores", Spec: operator.JobSpec{Dist: operator.DistEach,
		Instructions: []operator.Instruction{{Text: "Open the store"}}, Target: operator.Target{Phones: []string{"away-phone"}}}})
	tt.Frame()
	if got := ta.target(); !slices.Equal(got.Phones, []string{"away-phone"}) {
		t.Errorf("target %+v", got)
	}
}
