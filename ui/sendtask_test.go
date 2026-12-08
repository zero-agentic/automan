package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// pickRole clicks the element of the role and name.
func pickRole(t *testing.T, tt *mg.Tester, role mg.Role, name string) {
	t.Helper()
	e, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %q in %q", name, tt.Texts())
	}
	tt.ClickAt(e.Bounds.X+e.Bounds.W/2, e.Bounds.Y+e.Bounds.H/2)
	tt.Frame()
}

func phone(id string, status gateway.DeviceStatus) gateway.DeviceView {
	d := gateway.DeviceView{Info: driver.Info{ID: id, Name: id, State: driver.StateOnline}, Status: status}
	if status == gateway.DeviceOffline {
		d.Info.State = driver.StateOffline
	}
	return d
}

// A task goes to the selection, else the group the wall shows, else the
// idle phones that run nothing.
func TestSendTarget(t *testing.T) {
	devices := []gateway.DeviceView{phone("a", gateway.DeviceIdle), phone("b", gateway.DeviceWorking), phone("c", gateway.DeviceIdle),
		phone("d", gateway.DeviceOffline), phone("e", gateway.DeviceIdle)}
	busy := func(id string) bool { return id == "e" }
	for _, tc := range []struct {
		sel   []string
		group string
		want  operator.Target
	}{
		{[]string{"c", "b"}, "g1", operator.Target{Phones: []string{"c", "b"}}},
		{nil, "g1", operator.Target{Group: "g1"}},
		{nil, "", operator.Target{Phones: []string{"a", "c"}}},
	} {
		got := sendTarget(tc.sel, tc.group, devices, busy)
		if got.Group != tc.want.Group || !slices.Equal(got.Phones, tc.want.Phones) {
			t.Errorf("sel %v, group %q: %+v, want %+v", tc.sel, tc.group, got, tc.want)
		}
	}
}

// The form becomes the spec: the split, its data as the source, how rows
// go to phones, the total, the apps; a task for one phone that splits
// nothing is a chat.
func TestSendSpec(t *testing.T) {
	one := operator.Target{Phones: []string{"a"}}
	table := dataset.Table{Info: dataset.Info{Columns: []dataset.Column{{Name: "Store"}, {Name: "Phone"}}}, Cells: [][]string{{"North", "a"}, {"Port", "b"}}}

	f := sendForm{text: " Check prices "}
	s, err := f.spec(one, policy.ModeAuto, nil)
	if err != nil || s.Dist != operator.DistEach || s.Current().Text != "Check prices" || s.Mode != policy.ModeAuto || !chatTask(s) {
		t.Errorf("plain task: %+v, %v, chat %v", s, err, chatTask(s))
	}
	for _, change := range []func(*sendForm){
		func(f *sendForm) { f.trial = true },
		func(f *sendForm) { f.outputs = []operator.OutputField{{Name: "price", Type: operator.FieldNumber}} },
		func(f *sendForm) { f.dist = operator.DistPlan },
	} {
		g := f
		change(&g)
		if s, _ := g.spec(one, "", nil); chatTask(s) {
			t.Errorf("%+v is taken for a chat", s)
		}
	}
	if s, _ := f.spec(operator.Target{Phones: []string{"a", "b"}}, "", nil); chatTask(s) {
		t.Error("two phones are taken for a chat")
	}
	if s, _ := f.spec(operator.Target{Group: "g1"}, "", nil); chatTask(s) {
		t.Error("a group is taken for a chat")
	}

	f = sendForm{text: "Check {{Store}}", dist: operator.DistRows, data: dataTable, table: table, assign: operator.AssignColumn, phoneCol: "Phone",
		nameCol: "Store", total: "12.5", retry: 2, concurrency: 3}
	s, err = f.spec(one, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Source.Kind != operator.SourceRows || !slices.Equal(s.Source.Columns, []string{"Store", "Phone"}) || len(s.Source.Rows) != 2 ||
		s.Assign != operator.AssignColumn || s.PhoneColumn != "Phone" || s.NameColumn != "Store" || s.Total != 12.5 || s.Retry != 2 || s.Concurrency != 3 {
		t.Errorf("by data: %+v", s)
	}
	f.assign = operator.AssignQueue
	if s, _ := f.spec(one, "", nil); s.PhoneColumn != "" {
		t.Errorf("the phone column stays without its assign: %+v", s)
	}
	f.dist = operator.DistEach
	if s, _ := f.spec(one, "", nil); s.Source.Kind != "" {
		t.Errorf("data goes with Every phone: %+v", s.Source)
	}

	f = sendForm{text: "x", dist: operator.DistRows, data: dataSet, dsID: "ds1"}
	if s, _ := f.spec(one, "", nil); s.Source.Kind != operator.SourceDataset || s.Source.Dataset != "ds1" || s.Assign != operator.AssignQueue {
		t.Errorf("dataset: %+v", s)
	}
	f = sendForm{text: "x", dist: operator.DistRows, data: dataJob, jobID: "j1"}
	if s, _ := f.spec(one, "", nil); s.Source.Kind != operator.SourceJob || s.Source.Job != "j1" {
		t.Errorf("last result: %+v", s.Source)
	}

	f = sendForm{text: "x", dist: operator.DistRows, data: dataTable, table: table, looks: []string{"Phone"}}
	if _, err := f.spec(one, "", nil); !errors.Is(err, errSecretAsk) {
		t.Errorf("a pasted secret column: %v", err)
	}
	f = sendForm{text: "x", total: "a lot"}
	if _, err := f.spec(one, "", nil); !errors.Is(err, operator.ErrLimits) {
		t.Errorf("a total that is no number: %v", err)
	}
	f = sendForm{text: "x", appsOnly: true}
	if _, err := f.spec(one, "", nil); !errors.Is(err, errNoApps) {
		t.Errorf("no app chosen: %v", err)
	}
	if s, err := f.spec(one, "", []string{"Dinely"}); err != nil || !slices.Equal(s.Apps, []string{"Dinely"}) || chatTask(s) {
		t.Errorf("apps: %+v, %v", s.Apps, err)
	}
}

// sendApp is All phones of the demo's phone, idle, with Ask Automan.
func sendApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	ta.selectPhone(allPhones)
	tt := mg.NewTester(ta.view, 1280, 900)
	tt.Frame()
	return ta, fp, tt
}

// A task for the one idle phone, split Every phone, is a chat on it, as the
// phone's own box starts.
func TestSendTaskChat(t *testing.T) {
	ta, fp, tt := sendApp(t)
	id := ta.devices[0].Info.ID
	typeIn(t, tt, locales.SendInstruction(), "Open Clock")
	press(t, tt, locales.SendSend())
	if len(fp.started) != 1 || fp.started[0].device != id || fp.started[0].task != "Open Clock" || len(fp.jobs) != 0 {
		t.Fatalf("started %+v, jobs %d", fp.started, len(fp.jobs))
	}
	if ta.compose.text != "" {
		t.Errorf("the text stays: %q", ta.compose.text)
	}
}

// With an output the task is a job, which opens its page; the page keeps
// what the composer had.
func TestSendTaskJob(t *testing.T) {
	ta, fp, tt := sendApp(t)
	typeIn(t, tt, locales.SendInstruction(), "Read the battery")
	press(t, tt, locales.SendOutputs())
	typeIn(t, tt, locales.SendOutputName(), "level")
	press(t, tt, locales.SendAddOutput())
	tt.Key(0, mg.KeyEscape)
	tt.Frame()
	press(t, tt, locales.SendExpand())
	if !ta.compose.page || !hasText(tt, "level") {
		t.Fatalf("the page lost the form: %q", tt.Texts())
	}
	pickRole(t, tt, mg.RoleSwitch, locales.SendTrial())
	press(t, tt, locales.SendStartTrial())
	settle(ta, tt)
	if len(fp.jobs) != 1 || len(fp.started) != 0 {
		t.Fatalf("jobs %d, chats %d", len(fp.jobs), len(fp.started))
	}
	s := fp.jobs[0].spec
	if !s.Trial || len(s.Outputs) != 1 || s.Outputs[0] != (operator.OutputField{Name: "level", Type: operator.FieldText}) ||
		!slices.Equal(s.Target.Phones, []string{ta.devices[0].Info.ID}) {
		t.Errorf("spec: %+v", s)
	}
	if ta.page != pageTasks || ta.jobs.open != "job1" || ta.compose.page {
		t.Errorf("page %v, job %q, send page %v", ta.page, ta.jobs.open, ta.compose.page)
	}
}

// A pasted column that looks secret holds the task until the person keeps
// it as text, or makes it secret: then the data is a dataset.
func TestSendPastedSecret(t *testing.T) {
	ta, fp, tt := sendApp(t)
	ta.openSend()
	ta.compose.text = "Sign in as {{Email}}"
	ta.compose.paste.text = "Email,Password\nli.na@corp-test.com,Tr0ub4dor&3\n"
	ta.readPaste()
	tt.Frame()
	if ta.compose.dist != operator.DistRows || !hasText(tt, locales.SendLooksSecret("Password")) {
		t.Fatalf("no question on the secret column: %q", tt.Texts())
	}
	press(t, tt, locales.AskStart())
	if !hasText(tt, locales.SendErrSecret()) || len(fp.jobs) != 0 {
		t.Fatalf("started with a secret column unanswered: %q", tt.Texts())
	}

	press(t, tt, locales.SendMakeSecret())
	settle(ta, tt)
	list, _ := fp.datasets.List()
	if ta.compose.data != dataSet || len(list) != 1 {
		t.Fatalf("data %d, datasets %+v", ta.compose.data, list)
	}
	info := list[0]
	if i := slices.IndexFunc(info.Columns, func(c dataset.Column) bool { return c.Name == "Password" }); i < 0 || info.Columns[i].Kind != dataset.KindSecret {
		t.Errorf("columns: %+v", info.Columns)
	}

	ta.compose.paste.text = "Email,Password\nli.na@corp-test.com,Tr0ub4dor&3\n"
	ta.readPaste()
	tt.Frame()
	press(t, tt, locales.SendKeepText())
	if hasText(tt, locales.SendLooksSecret("Password")) {
		t.Fatalf("the question stays: %q", tt.Texts())
	}
	press(t, tt, locales.AskStart())
	settle(ta, tt)
	if len(fp.jobs) != 1 || fp.jobs[0].spec.Source.Kind != operator.SourceRows || fp.jobs[0].spec.Source.Rows[0][1] != "Tr0ub4dor&3" {
		t.Fatalf("jobs: %+v", fp.jobs)
	}
}

// A template keeps the whole form, its phones with it, and fills it again.
func TestSendTemplate(t *testing.T) {
	ta, fp, tt := sendApp(t)
	id := ta.devices[0].Info.ID
	ta.grid.sel = []string{id}
	ta.openSend()
	f := &ta.compose
	f.text, f.dist, f.retry = "Check prices", operator.DistPlan, 2
	f.outputs = []operator.OutputField{{Name: "price", Type: operator.FieldNumber}}
	tt.Frame()
	press(t, tt, locales.JobsSaveTemplate())
	press(t, tt, locales.SettingsSave())
	list := fp.templates.List()
	if len(list) != 1 || list[0].Spec.Retry != 2 || !slices.Equal(list[0].Spec.Target.Phones, []string{id}) {
		t.Fatalf("templates: %+v", list)
	}

	ta.resetSend()
	ta.grid.sel = nil
	tt.Frame()
	press(t, tt, locales.JobsTemplatesTitle())
	press(t, tt, list[0].Name)
	if f.text != "Check prices" || f.dist != operator.DistPlan || f.retry != 2 || len(f.outputs) != 1 || !slices.Equal(ta.wallSelection(), []string{id}) {
		t.Errorf("the form from the template: %+v, selection %v", *f, ta.wallSelection())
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

// Make secret keeps the data under a name no dataset has, and a value too
// short to be a secret is refused.
func TestSendMakeSecretNames(t *testing.T) {
	ta, fp, tt := sendApp(t)
	for range 2 {
		ta.openSend()
		ta.compose.paste.text = "Email,Password\nli.na@corp-test.com,Tr0ub4dor&3\n"
		ta.readPaste()
		ta.makeSecret()
		settle(ta, tt)
	}
	list, _ := fp.datasets.List()
	if len(list) != 2 || strings.EqualFold(list[0].Name, list[1].Name) {
		t.Fatalf("datasets %+v", list)
	}
	ta.compose.paste.text = "Email,PIN\nli.na@corp-test.com,12\n"
	ta.readPaste()
	ta.makeSecret()
	if ta.compose.err != locales.DatasetsErrSecretShort(dataset.MinSecret) {
		t.Errorf("a short secret: %q", ta.compose.err)
	}
}
