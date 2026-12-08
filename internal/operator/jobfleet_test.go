package operator

import (
	"errors"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

var anthropic = Config{Provider: providers.Anthropic}

func TestPhoneQueue(t *testing.T) {
	r := New(Options{})
	defer r.Close()
	claim := func(who string, front bool) bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.claimLocked("p", who, front)
	}
	if !claim("job:a", false) || claim("job:b", false) {
		t.Fatal("two jobs had the phone")
	}
	if r.AskPhone("p", "s") {
		t.Fatal("an ask had a phone a job has")
	}
	if claim("t1", true) {
		t.Fatal("a task had a phone a job has")
	}
	if n := r.Queued("p"); n != 3 {
		t.Fatalf("%d wait", n)
	}
	r.release("p", "job:a")
	if claim("job:b", false) || claim("t1", true) {
		t.Error("a row or a task went ahead of the ask that came first")
	}
	if !r.AskPhone("p", "s") {
		t.Error("the ask that waits first is not free to go")
	}
	r.UnaskPhone("p", "s")
	if claim("job:b", false) {
		t.Error("a row went ahead of a task")
	}
	if !claim("t1", true) {
		t.Error("the task that waits first did not get the phone")
	}
	r.release("p", "t1")
	if !claim("job:b", false) {
		t.Error("the row that waits did not get the phone")
	}
	r.release("p", "job:b")
	if n := r.Queued("p"); n != 0 {
		t.Errorf("%d wait", n)
	}
}

// Two jobs on one phone take it row by row, in the order they asked.
func TestAPhoneInTwoJobsTakesTheirRowsInTurn(t *testing.T) {
	rig := newJobRig(t, 1)
	hold := make(chan struct{})
	rig.model.setHold(hold)
	a, err := rig.r.StartJob(anthropic, rig.spec(rig.dataset("a1", "a2", "a3"), "p1"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a row of a runs", func() bool { j, _ := rig.r.Job(a); return running(j) == 1 })
	b, err := rig.r.StartJob(anthropic, rig.spec(rig.dataset("b1", "b2", "b3"), "p1"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "b waits for the phone", func() bool { j, _ := rig.r.Job(b); return j.Subs[0].State == SubWaiting })
	rig.model.setHold(nil)
	close(hold)
	subs := append(rig.settled(a).Subs, rig.settled(b).Subs...)
	slices.SortFunc(subs, func(x, y SubTask) int { return x.Started.Compare(y.Started) })
	var order []string
	for _, s := range subs {
		order = append(order, s.Name)
	}
	if want := []string{"a1", "b1", "a2", "b2", "a3", "b3"}; !slices.Equal(order, want) {
		t.Errorf("the phone ran %v", order)
	}
}

// A schedule's ask goes ahead of the rows that wait: the phone is free for it
// as the row that runs ends, and the next row waits until it lets go.
func TestAnAskGoesAheadOfTheJobsRows(t *testing.T) {
	rig := newJobRig(t, 1)
	hold := make(chan struct{})
	rig.model.setHold(hold)
	id, err := rig.r.StartJob(anthropic, rig.spec(rig.dataset("q1", "q2"), "p1"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a row runs", func() bool { j, _ := rig.r.Job(id); return running(j) == 1 })
	if rig.r.AskPhone("p1", "sched") {
		t.Fatal("the phone was free while a row ran")
	}
	rig.model.setHold(nil)
	close(hold)
	eventually(t, "the phone is free for the ask", func() bool { return rig.r.AskPhone("p1", "sched") })
	time.Sleep(100 * time.Millisecond)
	if j, _ := rig.r.Job(id); latest(j)[2].TaskID != "" {
		t.Fatalf("a row went ahead of the ask: %+v", latest(j)[2])
	}
	rig.r.UnaskPhone("p1", "sched")
	if j := rig.settled(id); j.State != JobDone {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

// A restart interrupts what ran, queues what waited for a phone, skips the
// tasks a planner's orchestrator had queued, and ends a hold whose time is up.
func TestRestartMapsTheRows(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	j := sampleJob("j0000000000000001", JobRunning, now)
	j.Rows = [][]string{{"a"}, {"b"}, {"c"}, {"d"}, {"e"}}
	j.Subs = []SubTask{
		{ID: "t1", Row: 1, Attempt: 1, State: SubRunning, Device: "pixel"},
		{ID: "t2", Row: 2, Attempt: 1, State: SubWaiting},
		{ID: "t3", Row: 3, Attempt: 1, State: SubHeld, Held: &Held{Rule: "x", Until: now.Add(-time.Minute)}},
		{ID: "t4", Row: 4, Attempt: 1, State: SubHeld, Held: &Held{Rule: "x", Until: now.Add(time.Hour)}},
		{ID: "t5", Row: 5, Attempt: 1, State: SubQueued},
	}
	plan := Job{ID: "j0000000000000002", Spec: planSpec("Look", "pixel"), Config: Config{Model: "m"}.Normalize(), State: JobRunning, Created: now, Started: now,
		Orch: &Orchestrator{}, Proposal: &Proposal{Tasks: []ProposedTask{{Phones: []string{"pixel"}, Instruction: "Look"}}, Confirmed: true},
		Subs: []SubTask{{ID: "t6", Row: 1, Attempt: 1, State: SubQueued, Device: "pixel"}, {ID: "t7", Row: 2, Attempt: 1, State: SubWaiting, Device: "pixel"}}}
	for _, x := range []Job{j, plan} {
		if err := (jobStore{dir}).save(x, true); err != nil {
			t.Fatal(err)
		}
	}
	r := New(Options{JobsDir: dir})
	defer r.Close()
	got, _ := r.Job(j.ID)
	if got.State != JobInterrupted {
		t.Fatalf("the job is %s", got.State)
	}
	want := []SubState{SubInterrupted, SubQueued, SubUnattended, SubHeld, SubQueued}
	for i, s := range got.Subs {
		if s.State != want[i] {
			t.Errorf("row %d is %s, want %s", s.Row, s.State, want[i])
		}
	}
	if s := got.Subs[0]; s.Cause != CauseSystem || s.End != "interrupted" {
		t.Errorf("the row that ran: %+v", s)
	}
	got, _ = r.Job(plan.ID)
	for _, s := range got.Subs {
		if got.State != JobInterrupted || s.State != SubSkipped || s.Summary != skipClosed {
			t.Errorf("%s: a planned task %+v", got.State, s)
		}
	}
}

// outModel finishes each row at once, with the finish arguments listed for
// its query; told that finish was refused, it finishes with none.
type outModel struct {
	mu      sync.Mutex
	answers map[string]map[string]any
	told    []string
	// hold, when set, keeps every row's first request until it closes.
	hold chan struct{}
}

func (m *outModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := readJobRequest(r)
	query := ""
	if s := queryRe.FindStringSubmatch(q.first); s != nil {
		query = strings.TrimSpace(s[1])
	}
	args := map[string]any{"outcome": "done", "summary": "Looked up " + query}
	m.mu.Lock()
	hold := m.hold
	if q.assistant == 0 {
		for k, v := range m.answers[query] {
			args[k] = v
		}
	} else {
		m.told = append(m.told, lastText(q.body))
	}
	m.mu.Unlock()
	if hold != nil && q.assistant == 0 {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	apitest.JSON(w, r, message("tool_use", 100, use("f", finishName, args)))
}

// outputsJob runs a job over q1 to q4 whose rows bring back a price and
// whether the place is open: q1's price is no number, q2's values are
// good, q3 names an image outside its folder, and q4's price is doubted.
func outputsJob(t *testing.T) (*jobRig, *outModel, string, string) {
	rig := newJobRig(t, 1)
	m := &outModel{answers: map[string]map[string]any{
		"q1": {"outputs": map[string]any{"Price": "about 12", "Open": true}},
		"q2": {"outputs": map[string]any{"Price": "4.25", "Open": "no"}},
		"q3": {"outputs": map[string]any{"Shot": "jobs/elsewhere/row-1/x.png"}},
		"q4": {"outputs": map[string]any{"Price": 2}, "unsure": []any{"Price"}},
	}}
	rig.serve = m
	ds := rig.dataset("q1", "q2", "q3", "q4")
	spec := rig.spec(ds, "p1")
	spec.Outputs = []OutputField{{"Price", FieldNumber}, {"Open", FieldBool}, {"Shot", FieldImage}}
	id, err := rig.r.StartJob(anthropic, spec)
	if err != nil {
		t.Fatal(err)
	}
	if j := rig.settled(id); j.State != JobDone {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	return rig, m, id, ds
}

func num(f float64) *float64 { return &f }
func yes(b bool) *bool       { return &b }

// A row's values are checked as they come: what does not parse stays unsure
// with its text, an image outside the row's folder is refused to the model,
// and a row with an unsure value waits in review until the person accepts it.
func TestRowOutputs(t *testing.T) {
	rig, m, id, _ := outputsJob(t)
	j, _ := rig.r.Job(id)
	l := latest(j)
	want := map[int]struct {
		state  SubState
		values map[string]Value
	}{
		1: {SubReview, map[string]Value{"Price": {Text: "about 12", Unsure: true}, "Open": {Bool: yes(true)}}},
		2: {SubDone, map[string]Value{"Price": {Number: num(4.25)}, "Open": {Bool: yes(false)}}},
		3: {SubDone, nil},
		4: {SubReview, map[string]Value{"Price": {Number: num(2), Unsure: true}}},
	}
	for row, w := range want {
		if s := l[row]; s.State != w.state || len(s.Values) != len(w.values) || len(w.values) > 0 && !reflect.DeepEqual(s.Values, w.values) {
			t.Errorf("row %d: %s %+v", row, s.State, s.Values)
		}
	}
	m.mu.Lock()
	told := slices.Clone(m.told)
	m.mu.Unlock()
	if len(told) != 1 || !strings.Contains(told[0], "outside this task's folder") {
		t.Errorf("the model was told %q", told)
	}

	var bad *FieldValueError
	if err := rig.r.AcceptRow(id, 1, nil); !errors.As(err, &bad) || bad.Field != "Price" {
		t.Errorf("accepting text that is no number: %v", err)
	}
	if err := rig.r.AcceptRow(id, 1, map[string]Value{"Price": {Number: num(12)}}); err != nil {
		t.Fatal(err)
	}
	j, _ = rig.r.Job(id)
	if s := latest(j)[1]; s.State != SubDone || !reflect.DeepEqual(s.Values, map[string]Value{"Price": {Number: num(12)}, "Open": {Bool: yes(true)}}) {
		t.Errorf("the accepted row: %s %+v", s.State, s.Values)
	}
	for _, c := range []struct {
		name   string
		row    int
		values map[string]Value
		want   error
	}{
		{"a row that is done", 2, nil, ErrRowState},
		{"a field the job has not", 4, map[string]Value{"Nope": {Text: "x"}}, ErrOutputName},
	} {
		if err := rig.r.AcceptRow(id, c.row, c.values); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// A number or a yes/no that holds a secret value of the job's table stays
// masked text, unsure, however the model gave it.
func TestOutputsMaskSecrets(t *testing.T) {
	r := New(Options{})
	defer r.Close()
	jr := newJobRun(r, Job{ID: "j0000000000000001"})
	jr.grant = &grantRun{Grant: Grant{Expires: time.Now().Add(time.Hour)},
		masks: []gateway.Mask{{Label: "PIN", Value: secret.NewValue("PIN", "4242424242")}, {Label: "Answer", Value: secret.NewValue("Answer", "true")}}}
	r.jmu.Lock()
	r.jobs[jr.job.ID] = jr
	r.jmu.Unlock()
	ru := &run{r: r, req: Request{job: &jobRef{id: jr.job.ID}}}
	for _, c := range []struct {
		field OutputField
		raw   any
	}{
		{OutputField{"Code", FieldNumber}, 4242424242.0},
		{OutputField{"Code", FieldNumber}, "4242424242"},
		{OutputField{"Yes", FieldBool}, true},
	} {
		v, why := ru.value(c.field, c.raw)
		if why != "" || v.Number != nil || v.Bool != nil || !v.Unsure || strings.Contains(v.Text, "4242") || strings.Contains(v.Text, "true") {
			t.Errorf("%v: %+v, %q", c.raw, v, why)
		}
	}
	if v, _ := ru.value(OutputField{"Price", FieldNumber}, 12.5); v.Number == nil || *v.Number != 12.5 || v.Unsure {
		t.Errorf("a number that is no secret: %+v", v)
	}
}

// The values go back into the dataset by row id, without what is unsure; a
// column of the person's own is overwritten only when asked, the write can
// be undone, and neither happens while another job runs over the dataset.
func TestWriteBack(t *testing.T) {
	rig, m, id, ds := outputsJob(t)
	if err := rig.r.AcceptRow(id, 1, map[string]Value{"Price": {Number: num(12)}}); err != nil {
		t.Fatal(err)
	}
	w, err := rig.r.WriteBack(id, []string{"Price"}, false)
	if err != nil || w.Rows != 2 {
		t.Fatalf("%+v, %v", w, err)
	}
	cells := func(column string) []string {
		tb, err := rig.datasets.Get(ds)
		if err != nil {
			t.Fatal(err)
		}
		c := tb.Index(column)
		if c < 0 {
			return nil
		}
		var out []string
		for _, row := range tb.Cells {
			out = append(out, row[c])
		}
		return out
	}
	if got := cells("Price"); !slices.Equal(got, []string{"12", "4.25", "", ""}) {
		t.Errorf("Price %q", got)
	}

	tb, _ := rig.datasets.Get(ds)
	tb.Columns = append(tb.Columns, dataset.Column{Name: "Open"})
	mine := []string{"mine", "mine", "", ""}
	for i := range tb.Cells {
		tb.Cells[i] = append(tb.Cells[i], mine[i])
	}
	if _, err := rig.datasets.Save(tb); err != nil {
		t.Fatal(err)
	}
	var taken *ColumnTakenError
	if _, err := rig.r.WriteBack(id, []string{"Open"}, false); !errors.As(err, &taken) || !slices.Equal(taken.Columns, []string{"Open"}) {
		t.Errorf("a column of the person's own: %v", err)
	}
	if _, err := rig.r.WriteBack(id, []string{"Open"}, true); err != nil {
		t.Fatal(err)
	}
	if got := cells("Open"); !slices.Equal(got, []string{"true", "false", "", ""}) {
		t.Errorf("Open %q", got)
	}
	if err := rig.r.UndoWriteBack(ds); err != nil {
		t.Fatal(err)
	}
	if got := cells("Open"); !slices.Equal(got, mine) {
		t.Errorf("Open after undo %q", got)
	}

	hold := make(chan struct{})
	m.mu.Lock()
	m.hold = hold
	m.mu.Unlock()
	other, err := rig.r.StartJob(anthropic, rig.spec(ds, "p1"))
	if err != nil {
		t.Fatal(err)
	}
	var inUse *DatasetInUseError
	if _, err := rig.r.WriteBack(id, nil, false); !errors.As(err, &inUse) || inUse.Job != other {
		t.Errorf("a dataset another job runs over: %v", err)
	}
	if err := rig.r.UndoWriteBack(ds); !errors.As(err, &inUse) {
		t.Errorf("an undo under another job: %v", err)
	}
	close(hold)
	rig.settled(other)
}

// A job nobody watches holds a row whose approval nobody answered, with the
// screen as it asked; allowed, the row runs again with that rule in that
// app, and only that.
func TestHeldRow(t *testing.T) {
	shot := image.NewRGBA(image.Rect(0, 0, 4, 4))
	rig := newJobRig(t, 1, func(o *Options) {
		o.Unanswered = func(string) (Unanswered, bool) {
			return Unanswered{Rule: policy.RulePhoneSettings, App: "com.dinely", Title: "Change a setting", Screenshot: shot}, true
		}
	})
	rig.model.fails["q1"] = 1
	spec := rig.spec(rig.dataset("q1"), "p1")
	spec.Unattended = &Unattended{Wait: time.Hour}
	id, err := rig.r.StartJob(anthropic, spec)
	if err != nil {
		t.Fatal(err)
	}
	var j Job
	eventually(t, "the row is held", func() bool { j, _ = rig.r.Job(id); return j.Subs[0].State == SubHeld })
	h := j.Subs[0].Held
	if j.State != JobRunning || h == nil || h.Rule != policy.RulePhoneSettings || h.App != "com.dinely" || h.Shot != rowDir(id, 1)+"/held-1.png" {
		t.Fatalf("%s: %+v", j.State, h)
	}
	f, err := os.Open(filepath.Join(rig.g.FilesDir("p1"), filepath.FromSlash(h.Shot)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = png.Decode(f)
	f.Close()
	if err != nil {
		t.Errorf("the screen: %v", err)
	}

	hold := make(chan struct{})
	rig.model.setHold(hold)
	if err := rig.r.AnswerHeld(id, 1, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the row runs again", func() bool {
		j, _ = rig.r.Job(id)
		rig.model.mu.Lock()
		defer rig.model.mu.Unlock()
		return running(j) == 1 && len(rig.model.firsts) == 2
	})
	if a := j.Subs[1].Allow; j.Subs[0].State != SubFailed || a == nil || *a != (Allowance{Rule: policy.RulePhoneSettings, App: "com.dinely"}) {
		t.Errorf("attempts %+v", j.Subs)
	}
	grants := jobGrants{r: rig.r}
	ask := func(rule, app string) gateway.Ask { return gateway.Ask{Rule: rule, App: screen.App{ID: app}} }
	for _, c := range []struct {
		name string
		row  int
		ask  gateway.Ask
		want bool
	}{
		{"the rule in the app", 1, ask(policy.RulePhoneSettings, "com.dinely"), true},
		{"the rule in another app", 1, ask(policy.RulePhoneSettings, "com.other"), false},
		{"another rule", 1, ask(policy.RuleClear, "com.dinely"), false},
		{"another row", 2, ask(policy.RulePhoneSettings, "com.dinely"), false},
	} {
		if got := grants.Allowed(id, c.row, "p1", c.ask); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	jr := rig.r.findJob(id)
	jr.mu.Lock()
	jr.job.Subs[1].Allow.Rule = policy.RulePayments
	jr.mu.Unlock()
	if grants.Allowed(id, 1, "p1", ask(policy.RulePayments, "com.dinely")) {
		t.Error("a payment was allowed")
	}
	rig.model.mu.Lock()
	first := rig.model.firsts[len(rig.model.firsts)-1]
	rig.model.mu.Unlock()
	if !strings.Contains(first, "The person has since allowed \""+policy.RulePhoneSettings+"\" in com.dinely") {
		t.Errorf("the attempt was told %q", first)
	}
	rig.model.setHold(nil)
	close(hold)
	if j := rig.settled(id); j.State != JobDone {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

// A hold whose time is up ends the row unattended, and the job with it.
func TestHeldRowRunsOutOfTime(t *testing.T) {
	rig := newJobRig(t, 1, func(o *Options) {
		o.Unanswered = func(string) (Unanswered, bool) { return Unanswered{Rule: policy.RulePhoneSettings}, true }
	})
	rig.model.fails["q1"] = 1
	spec := rig.spec(rig.dataset("q1"), "p1")
	spec.Unattended = &Unattended{Wait: time.Hour}
	id, err := rig.r.StartJob(anthropic, spec)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the row is held", func() bool { j, _ := rig.r.Job(id); return j.Subs[0].State == SubHeld })
	jr := rig.r.findJob(id)
	jr.mu.Lock()
	jr.job.Subs[0].Held.Until = time.Now().Add(-time.Second)
	jr.mu.Unlock()
	if err := rig.r.AnswerHeld(id, 1, true); !errors.Is(err, ErrRowState) {
		t.Errorf("an answer too late: %v", err)
	}
	jr.poke()
	if j := rig.settled(id); j.State != JobFailed || j.Subs[0].State != SubUnattended || len(j.Subs) != 1 {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

// A planner proposes what each phone does; the person may change the plan,
// and confirms it; the orchestrator then reads it and works on its phones
// only, a busy one taking its task once it is free.
func TestPlannedJob(t *testing.T) {
	g := newGoalRig(t, 3)
	bad := proposes([]string{"p9"}, "Look")
	good := calls(tool("p", proposeName, map[string]any{"note": "p3 stays idle",
		"tasks": []any{map[string]any{"phones": []any{"p1", "p2"}, "instruction": "Search for pizza"}}}))
	g.planner = []turn{bad, good}
	g.play(g.block())
	id := g.plan(anthropic, planSpec("Look up dinner", "p1", "p2", "p3"))
	j := g.settled(id)
	want := Proposal{Tasks: []ProposedTask{{Phones: []string{"p1", "p2"}, Instruction: "Search for pizza"}}, Note: "p3 stays idle"}
	if j.State != JobProposed || j.Proposal == nil || !reflect.DeepEqual(*j.Proposal, want) || g.orchOf(id) != nil {
		t.Fatalf("%s: %+v", j.State, j.Proposal)
	}
	g.mu.Lock()
	told := lastText(g.plans[1].body)
	g.mu.Unlock()
	if !strings.Contains(told, "Give 1 to") {
		t.Errorf("the planner was told %q", told)
	}

	many := make([]ProposedTask, maxPlanTasks+1)
	for i := range many {
		many[i] = ProposedTask{Phones: []string{"p1"}, Instruction: "x"}
	}
	for _, c := range []struct {
		name string
		id   string
		p    Proposal
		want error
	}{
		{"no job", "j0000000000000000", want, ErrNoJob},
		{"no task", id, Proposal{}, ErrProposal},
		{"no words", id, Proposal{Tasks: []ProposedTask{{Phones: []string{"p1"}, Instruction: " "}}}, ErrProposal},
		{"no phone", id, Proposal{Tasks: []ProposedTask{{Instruction: "x"}}}, ErrProposal},
		{"a phone of no plan", id, Proposal{Tasks: []ProposedTask{{Phones: []string{"p9"}, Instruction: "x"}}}, ErrProposal},
		{"too many tasks", id, Proposal{Tasks: many}, ErrProposal},
	} {
		if err := g.r.EditProposal(c.id, c.p); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	edited := Proposal{Tasks: []ProposedTask{{Phones: []string{"p2", "p3", "p2"}, Instruction: " Search for sushi "}}}
	if err := g.r.EditProposal(id, edited); err != nil {
		t.Fatal(err)
	}

	hold := make(chan struct{})
	g.model.setHold(hold)
	if _, err := g.r.Start(anthropic, Request{Device: "p3", Task: "Search for mine"}); err != nil {
		t.Fatal(err)
	}
	if err := g.r.ConfirmJob(id); err != nil {
		t.Fatal(err)
	}
	j, _ = g.r.Job(id)
	if j.State != JobRunning || !j.Proposal.Confirmed || !slices.Equal(j.Proposal.Tasks[0].Phones, []string{"p2", "p3"}) {
		t.Fatalf("%s: %+v", j.State, j.Proposal)
	}
	if err := g.r.EditProposal(id, edited); !errors.Is(err, ErrJobState) {
		t.Errorf("editing a plan that runs: %v", err)
	}
	eventually(t, "the orchestrator asks", func() bool { return len(g.orchRequests()) == 1 })
	if first := firstText(g.orchRequests()[0].body); !strings.Contains(first, "<plan>\n1. On p2, p3: Search for sushi\n</plan>") {
		t.Errorf("the orchestrator read %q", first)
	}
	o := g.orchOf(id)
	if res, _ := o.subagent(t.Context(), toolCall(subagentName, subagentArgs("single", task("p1", "x")))); !res.IsError || !strings.Contains(res.Text, "not a phone of the plan") {
		t.Errorf("a phone of the job outside the plan: %q", res.Text)
	}
	res, _ := o.subagent(t.Context(), toolCall(subagentName, subagentArgs("single", task("p3", "Search for sushi"))))
	ids := idsIn(res.Text)
	if res.IsError || len(ids) != 1 || !strings.Contains(res.Text, "waits for the phone") {
		t.Fatalf("a busy phone: %q", res.Text)
	}
	if s := g.sub(id, ids[0]); s.State != SubWaiting {
		t.Errorf("the task is %s", s.State)
	}
	g.model.setHold(nil)
	close(hold)
	eventually(t, "the task runs once the phone is free", g.subIs(id, ids[0], SubDone))
}

// firstText is the text of a request's first message.
func firstText(body map[string]any) string {
	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		return ""
	}
	m, _ := msgs[0].(map[string]any)
	return textOf(m["content"])
}

// Rows added to a job over a dataset go into the dataset first, with their
// ids; a job that ended runs again for them.
func TestAddRowsToADataset(t *testing.T) {
	rig := newJobRig(t, 1)
	hold := make(chan struct{})
	rig.model.setHold(hold)
	ds := rig.dataset("q1", "q2")
	id, err := rig.r.StartJob(anthropic, rig.spec(ds, "p1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.r.AddRows(id, [][]string{{"q3"}, {"q4"}}); err != nil {
		t.Fatal(err)
	}
	tb, err := rig.datasets.Get(ds)
	if err != nil {
		t.Fatal(err)
	}
	j, _ := rig.r.Job(id)
	if len(tb.Cells) != 4 || tb.Cells[3][0] != "q4" || !slices.Equal(j.RowIDs, tb.RowIDs) || !j.DatasetAt.Equal(tb.Updated) || len(j.Rows) != 4 {
		t.Errorf("the dataset %v %v, the job %v %v", tb.Cells, tb.RowIDs, j.Rows, j.RowIDs)
	}
	if err := rig.r.AddRows(id, [][]string{{"q5", "extra"}}); !errors.Is(err, dataset.ErrRagged) {
		t.Errorf("a row wider than the columns: %v", err)
	}
	rig.model.setHold(nil)
	close(hold)
	if j := rig.settled(id); j.State != JobDone || len(latest(j)) != 4 {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	if err := rig.r.AddRows(id, [][]string{{"q5"}}); err != nil {
		t.Fatal(err)
	}
	if j := rig.settled(id); j.State != JobDone || len(latest(j)) != 5 || latest(j)[5].Name != "q5" {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
	if got := typed(rig.devs[0]); !slices.Equal(got, []string{"q1", "q2", "q3", "q4", "q5"}) {
		t.Errorf("typed %q", got)
	}

	each, err := rig.r.StartJob(anthropic, JobSpec{Dist: DistEach, Instructions: instr("Open Dinely"), Target: Target{Phones: []string{"p1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.r.AddRows(each, [][]string{{"x"}}); !errors.Is(err, ErrSource) {
		t.Errorf("rows for a job of each phone: %v", err)
	}
	rig.settled(each)
}

// A phone added to a job of each phone gets its row; one taken out stops
// it and takes no more until it rejoins.
func TestJobPhonesChange(t *testing.T) {
	rig := newJobRig(t, 2)
	hold := make(chan struct{})
	rig.model.setHold(hold)
	defer close(hold)
	id, err := rig.r.StartJob(anthropic, JobSpec{Dist: DistEach, Instructions: instr("Open Dinely\nSearch for x"), Target: Target{Phones: []string{"p1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.r.AddPhones(id, []string{"p2", "p1"}); err != nil {
		t.Fatal(err)
	}
	var j Job
	eventually(t, "both phones run their rows", func() bool { j, _ = rig.r.Job(id); return running(j) == 2 })
	if !slices.Equal(j.Spec.Target.Phones, []string{"p1", "p2"}) || len(j.Rows) != 2 || latest(j)[2].Name != "Phone 2" || latest(j)[2].Device != "p2" {
		t.Errorf("phones %v, rows %+v", j.Spec.Target.Phones, j.Subs)
	}
	if err := rig.r.AddPhones(id, []string{"p9"}); !errors.Is(err, ErrPhoneGone) {
		t.Errorf("a phone that is not there: %v", err)
	}
	if err := rig.r.RemovePhone(id, "p2"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "its row stops", func() bool { j, _ = rig.r.Job(id); return latest(j)[2].State == SubStopped })
	if !slices.Equal(j.Out, []string{"p2"}) || len(j.Subs) != 2 {
		t.Errorf("out %v, rows %+v", j.Out, j.Subs)
	}
	if err := rig.r.RemovePhone(id, "p2"); !errors.Is(err, ErrNotInJob) {
		t.Errorf("taking it out twice: %v", err)
	}
	if err := rig.r.Rejoin(id, "p2"); err != nil {
		t.Fatal(err)
	}
	if j, _ = rig.r.Job(id); len(j.Out) != 0 {
		t.Errorf("out %v", j.Out)
	}
	if err := rig.r.Rejoin(id, "p2"); !errors.Is(err, ErrNotInJob) {
		t.Errorf("rejoining twice: %v", err)
	}
}

// A new version of the instruction with rerun runs the rows that ended again
// on it.
func TestEditInstructionReruns(t *testing.T) {
	rig := newJobRig(t, 1)
	id, err := rig.r.StartJob(anthropic, rig.spec(rig.dataset("q1", "q2"), "p1"))
	if err != nil {
		t.Fatal(err)
	}
	rig.settled(id)
	if err := rig.r.EditInstruction(id, "Open Dinely\nSearch for {{Zip}}", true); !errors.Is(err, ErrUnknownVariable) {
		t.Errorf("a variable that is no column: %v", err)
	}
	if err := rig.r.EditInstruction(id, "Open Dinely\nSearch for {{Query}} near me", true); err != nil {
		t.Fatal(err)
	}
	j := rig.settled(id)
	if j.State != JobDone || len(j.Spec.Instructions) != 2 || !j.Spec.Instructions[1].Rerun || j.Spec.Current().Version != 2 {
		t.Fatalf("%s: %+v", j.State, j.Spec.Instructions)
	}
	for row, s := range latest(j) {
		if s.State != SubDone || s.Version != 2 {
			t.Errorf("row %d: %+v", row, s)
		}
	}
	if got := typed(rig.devs[0]); !slices.Equal(got, []string{"q1", "q2", "q1 near me", "q2 near me"}) {
		t.Errorf("typed %q", got)
	}
}

// A rerun of a job that ended and types secrets asks the person again, as a
// retry does, and runs under the new grant.
func TestEditInstructionRerunAsksForTheGrant(t *testing.T) {
	sr := newSecretRig(t, 1, 2)
	id, err := sr.r.StartJob(anthropic, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	if j := sr.settled(id); j.State != JobDone {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	if err := sr.r.EditInstruction(id, signInText+" again", true); err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobDone || len(j.Subs) != 4 {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	for row, s := range latest(j) {
		if s.State != SubDone || s.Version != 2 {
			t.Errorf("row %d: %+v", row, s)
		}
	}
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if len(sr.asked) != 2 {
		t.Errorf("the person was asked %d times: %q", len(sr.asked), sr.asked)
	}
}

// A new version that would type a secret is refused to an unattended job, and
// no version is added to a proposal or a job a restart cut off.
func TestEditInstructionRefusals(t *testing.T) {
	sr := newSecretRig(t, 1, 1)
	spec := sr.signIn("p1")
	spec.Instructions = instr("Open the Demo App\nSign in as {{Email}}")
	spec.Unattended = &Unattended{}
	id, err := sr.r.StartJob(anthropic, spec)
	if err != nil {
		t.Fatal(err)
	}
	sr.settled(id)
	if err := sr.r.EditInstruction(id, signInText, true); !errors.Is(err, ErrNotSchedulable) {
		t.Errorf("a secret in an unattended job: %v", err)
	}
	for _, state := range []JobState{JobProposed, JobInterrupted} {
		jr := sr.r.findJob(id)
		jr.mu.Lock()
		jr.job.State = state
		jr.mu.Unlock()
		if err := sr.r.EditInstruction(id, "Open the Demo App", true); !errors.Is(err, ErrJobState) {
			t.Errorf("%s: %v", state, err)
		}
	}
	if j, _ := sr.r.Job(id); len(j.Spec.Instructions) != 1 {
		t.Errorf("versions %+v", j.Spec.Instructions)
	}
}

// A trial runs one row, and the job goes on when the person continues it.
func TestTrialRunsOneRowFirst(t *testing.T) {
	rig := newJobRig(t, 2)
	spec := rig.spec(rig.dataset("q1", "q2", "q3"), "p1", "p2")
	spec.Trial = true
	id, err := rig.r.StartJob(anthropic, spec)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the trial row ends", func() bool { j, _ := rig.r.Job(id); return j.Subs[0].State == SubDone })
	time.Sleep(100 * time.Millisecond)
	if j, _ := rig.r.Job(id); !j.State.Live() || latest(j)[2].TaskID != "" || latest(j)[3].TaskID != "" {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	if err := rig.r.ContinueJob(id); err != nil {
		t.Fatal(err)
	}
	if err := rig.r.ContinueJob(id); !errors.Is(err, ErrJobState) {
		t.Errorf("continuing twice: %v", err)
	}
	if j := rig.settled(id); j.State != JobDone || len(latest(j)) != 3 {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}
