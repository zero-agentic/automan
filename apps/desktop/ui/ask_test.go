package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/secret"
)

// fakePilot is Ask Automan's runner without a model: Start records the task
// and leaves it running until Stop.
type fakePilot struct {
	mu      sync.Mutex
	started []fakeStart
	stopped []string
	status  map[string]operator.Status // each phone's latest conversation
	older   []operator.Status          // the conversations Start put behind them
	// away are conversations on disk the fake does not hold, which Open
	// holds (settleOpens), or fails to with failing's error; opens counts
	// the Opens.
	away    map[string]operator.Status
	failing map[string]error
	failed  map[string]error
	asked   []string
	opens   int
	// unreached are the conversations that ended before they reached
	// their phone, newest first.
	unreached []operator.Status
	seq       int
	cont      []string         // the texts Continue was given
	quotes    [][]string       // the quotes it was given with each of them
	extras    []operator.Extra // what Steer and Continue were given with their texts
	mem       *operator.Memories
	skills    *skills.Store
	defs      *operator.Definitions
	// skillsDir and defsDir are the folders of skills and defs.
	skillsDir, defsDir string
	startErr           error // what Start and StartJob answer, when set
	modelErr           error // what SetModel answers, when set
	// streaming is each conversation's answer as far as it came.
	streaming   map[string]ai.AssistantMessage
	statusCalls int // how often Active was asked

	datasets    *dataset.Store
	datasetsDir string
	templates   *operator.Templates
	jobs        []fakeJob      // the batch tasks StartJob accepted
	jobList     []operator.Job // the runner's jobs, newest first: StartJob adds, tests set
	jobCalls    []string       // what the person did to them: "pause j1", "retry j1 4,5"
	resumeErr   error          // what ResumeJob answers, when set
	writeErr    error          // what WriteBack answers, when set
	confirmErr  error          // what ConfirmJob answers, when set
	goals       []fakeGoal     // the jobs with a goal StartGoal accepted
	// grants are those that answer now, and revoked the jobs RevokeGrant was
	// called for.
	grants  []operator.Grant
	revoked []string
	// rule and ruleRes are what TableRule answers; samples, what it was
	// sent.
	rule    dataset.Rule
	ruleRes ai.CheckResult
	samples []string
	// idle are the phones TargetOf gives with nothing selected.
	idle []string
	// jobReturned are the messages each job's orchestrator gave back.
	jobReturned map[string][]runtime.Message
}

// fakeJob is a batch task StartJob accepted.
type fakeJob struct {
	cfg  operator.Config
	spec operator.JobSpec
}

// fakeGoal is a planned job StartJob accepted.
type fakeGoal struct {
	cfg  operator.Config
	spec operator.JobSpec
}

type fakeStart struct {
	cfg          operator.Config
	device, task string
	extra        operator.Extra
	skills       []string
	mode         policy.Mode
}

func newFakePilot(t testing.TB) *fakePilot {
	mem, _ := operator.OpenMemories("")
	dir := t.TempDir()
	templates, err := operator.OpenTemplates(filepath.Join(dir, "templates.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &fakePilot{status: map[string]operator.Status{}, mem: mem,
		skills: operator.OpenSkills(filepath.Join(dir, "skills")), defs: operator.OpenDefinitions(filepath.Join(dir, "agents")),
		skillsDir: filepath.Join(dir, "skills"), defsDir: filepath.Join(dir, "agents"),
		datasets: dataset.Open(filepath.Join(dir, "datasets")), datasetsDir: filepath.Join(dir, "datasets"), templates: templates}
}

func (f *fakePilot) Memories() *operator.Memories { return f.mem }

func (f *fakePilot) Skills() *skills.Store { return f.skills }

func (f *fakePilot) Definitions() *operator.Definitions { return f.defs }

func (f *fakePilot) Datasets() *dataset.Store { return f.datasets }

func (f *fakePilot) Templates() *operator.Templates { return f.templates }

func (f *fakePilot) TableRule(_ context.Context, _ operator.Config, sample string) (dataset.Rule, ai.CheckResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.samples = append(f.samples, sample)
	return f.rule, f.ruleRes
}

// StartJob accepts a spec that resolves over the datasets, as the runner does.
func (f *fakePilot) StartJob(cfg operator.Config, spec operator.JobSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return "", f.startErr
	}
	if spec.Dist == operator.DistPlan {
		return f.startGoalLocked(cfg, spec)
	}
	r := operator.New(operator.Options{Datasets: f.datasets})
	res, err := r.Resolve(spec)
	r.Close()
	if err != nil {
		return "", err
	}
	plan, err := f.planLocked(spec)
	if err != nil {
		return "", err
	}
	f.jobs = append(f.jobs, fakeJob{cfg, spec})
	j := operator.Job{ID: fmt.Sprintf("job%d", len(f.jobs)), Spec: spec, Config: cfg, Columns: res.Columns, Rows: res.Rows,
		State: operator.JobRunning, Created: time.Now(), Started: time.Now()}
	if plan.Needed() {
		plan.Grant.Job, plan.Grant.Expires = j.ID, time.Now().Add(24*time.Hour)
		f.grants = append(f.grants, plan.Grant)
	}
	for i := range res.Rows {
		j.Subs = append(j.Subs, operator.SubTask{Name: fmt.Sprintf("Row %d", i+1), Row: i + 1, Attempt: 1, State: operator.SubQueued})
	}
	f.jobList = slices.Insert(f.jobList, 0, j)
	return j.ID, nil
}

// PlanJob is the runner's own.
func (f *fakePilot) PlanJob(spec operator.JobSpec) (operator.Plan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.planLocked(spec)
}

func (f *fakePilot) planLocked(spec operator.JobSpec) (operator.Plan, error) {
	r := operator.New(operator.Options{Datasets: f.datasets})
	defer r.Close()
	return r.PlanJob(spec)
}

func (f *fakePilot) Grants() []operator.Grant {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.grants)
}

func (f *fakePilot) RevokeGrant(job string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = append(f.revoked, job)
	f.grants = slices.DeleteFunc(f.grants, func(g operator.Grant) bool { return g.Job == job })
}

func (f *fakePilot) Jobs() []operator.Job {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.jobList)
}

func (f *fakePilot) Job(id string) (operator.Job, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, j := range f.jobList {
		if j.ID == id {
			return j, true
		}
	}
	return operator.Job{}, false
}

// setJob changes the job with that id, as the runner does on its own.
func (f *fakePilot) setJob(id string, change func(*operator.Job)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.jobList {
		if f.jobList[i].ID == id {
			change(&f.jobList[i])
		}
	}
}

func (f *fakePilot) PauseJob(id string) error {
	f.mu.Lock()
	f.jobCalls = append(f.jobCalls, "pause "+id)
	f.mu.Unlock()
	f.setJob(id, func(j *operator.Job) { j.State = operator.JobPaused })
	return nil
}

func (f *fakePilot) ResumeJob(id string) error {
	f.mu.Lock()
	f.jobCalls = append(f.jobCalls, "resume "+id)
	err := f.resumeErr
	f.mu.Unlock()
	if err != nil {
		return err
	}
	f.setJob(id, func(j *operator.Job) { j.State, j.NeedsGrant = operator.JobRunning, false })
	return nil
}

func (f *fakePilot) StopJob(id string) {
	f.mu.Lock()
	f.jobCalls = append(f.jobCalls, "stop "+id)
	f.mu.Unlock()
	f.setJob(id, func(j *operator.Job) { j.State = operator.JobStopped })
}

// startGoalLocked accepts a planned job, as the runner does.
func (f *fakePilot) startGoalLocked(cfg operator.Config, spec operator.JobSpec) (string, error) {
	switch {
	case strings.TrimSpace(spec.Current().Text) == "":
		return "", operator.ErrNoInstruction
	case len(spec.Target.Phones) == 0:
		return "", operator.ErrNoPhones
	}
	if err := spec.Check(); err != nil {
		return "", err
	}
	f.goals = append(f.goals, fakeGoal{cfg, spec})
	j := operator.Job{ID: fmt.Sprintf("goal%d", len(f.goals)), Spec: spec, Config: cfg, Orch: &operator.Orchestrator{}, State: operator.JobRunning,
		Created: time.Now(), Started: time.Now()}
	f.jobList = slices.Insert(f.jobList, 0, j)
	return j.ID, nil
}

// SteerJob is the runner's: a running job with a goal reads the words, and its
// log keeps them.
func (f *fakePilot) SteerJob(id, text string) (runtime.Message, error) {
	f.mu.Lock()
	f.jobCalls = append(f.jobCalls, "steer "+id+" "+text)
	f.mu.Unlock()
	job, ok := f.Job(id)
	if !ok || !job.Planned() || job.State != operator.JobRunning {
		return runtime.Message{}, operator.ErrJobState
	}
	f.setJob(id, func(j *operator.Job) {
		j.Orch.Log = append(j.Orch.Log, operator.OrchLine{At: time.Now(), Kind: operator.OrchMessage, Text: text})
	})
	return runtime.Message{Text: text}, nil
}

// ConfirmJob starts the batch an orchestrator proposed.
func (f *fakePilot) TakeReturnedJob(id string) ([]runtime.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ms := f.jobReturned[id]
	delete(f.jobReturned, id)
	return ms, nil
}

func (f *fakePilot) ConfirmJob(id string) error {
	f.mu.Lock()
	f.jobCalls = append(f.jobCalls, "confirm "+id)
	err := f.confirmErr
	f.mu.Unlock()
	if err != nil {
		return err
	}
	f.setJob(id, func(j *operator.Job) { j.State, j.NeedsGrant = operator.JobRunning, false })
	return nil
}

func (f *fakePilot) RetryRows(id string, rows []int) error {
	f.mu.Lock()
	f.jobCalls = append(f.jobCalls, fmt.Sprintf("retry %s %v", id, rows))
	f.mu.Unlock()
	return nil
}

func (f *fakePilot) DeleteJob(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobCalls = append(f.jobCalls, "delete "+id)
	f.jobList = slices.DeleteFunc(f.jobList, func(j operator.Job) bool { return j.ID == id })
	return nil
}

func (f *fakePilot) WriteSkill(old string, e skills.Edit) error {
	r := operator.New(operator.Options{Skills: f.skills, Definitions: f.defs})
	defer r.Close()
	return r.WriteSkill(old, e)
}

// idOf is the id of the fake's conversation s: the one Start gave it, else
// its phone's.
func idOf(s operator.Status) string {
	if s.ID != "" {
		return s.ID
	}
	return s.Device
}

// byID is the phone of the conversation id and the conversation, under f.mu.
func (f *fakePilot) byID(id string) (string, operator.Status, bool) {
	for d, s := range f.status {
		if idOf(s) == id {
			s.ID = id
			return d, s, true
		}
	}
	return "", operator.Status{}, false
}

// get is the conversation the fake holds for a phone.
func (f *fakePilot) get(device string) (operator.Status, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.status[device]
	s.ID = idOf(s)
	return s, ok
}

func (f *fakePilot) Keep(id string, i int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok || i < 0 || i >= len(s.Suggested) || s.Suggested[i].Decided() {
		return operator.ErrMemoryGone
	}
	sg := s.Suggested[i]
	m, err := f.mem.Add(sg.Kind, sg.Text, sg.App)
	if err != nil {
		return err
	}
	s.Suggested = append([]operator.Suggestion(nil), s.Suggested...)
	s.Suggested[i].Kept = &m
	f.status[d] = s
	return nil
}

func (f *fakePilot) Drop(id string, i int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok || i < 0 || i >= len(s.Suggested) || s.Suggested[i].Decided() {
		return operator.ErrMemoryGone
	}
	s.Suggested = append([]operator.Suggestion(nil), s.Suggested...)
	s.Suggested[i].Dropped = true
	f.status[d] = s
	return nil
}

func (f *fakePilot) Start(cfg operator.Config, req operator.Request) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.TrimSpace(req.Task) == "" {
		return "", operator.ErrNoTask
	}
	if f.startErr != nil {
		return "", f.startErr
	}
	f.started = append(f.started, fakeStart{cfg, req.Device, req.Task, req.Extra, req.Skills, req.Mode})
	f.seq++
	id := fmt.Sprintf("c%d", f.seq)
	if s, ok := f.status[req.Device]; ok {
		s.ID = idOf(s)
		f.older = append(f.older, s)
	}
	now := time.Now()
	f.status[req.Device] = operator.Status{ID: id, Device: req.Device, Task: req.Task, Config: cfg, Started: now, Resumed: now, Steps: 3, Skills: req.Skills,
		Cost: 0.12, Priced: true, Screen: req.Extra.Screen, Pictures: len(req.Extra.Images), Stretches: []runtime.Stretch{{Started: now, Opening: req.Task}},
		Mode: cmp.Or(req.Mode, policy.ModeAuto), ModeSet: req.Mode != "", ReadOnly: req.ReadOnly, Desk: req.Device == ""}
	return id, nil
}

// Desks are the desk's conversations, the latest under the empty device.
func (f *fakePilot) Desks() []operator.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []operator.Status
	if s, ok := f.status[""]; ok {
		s.ID = idOf(s)
		out = append(out, s)
	}
	for i := len(f.older) - 1; i >= 0; i-- {
		if f.older[i].Desk {
			out = append(out, f.older[i])
		}
	}
	return out
}

func (f *fakePilot) StopDesk(id string) {
	if d, _, ok := f.byIDLocked(id); ok && d == "" {
		f.Stop("")
	}
}

func (f *fakePilot) byIDLocked(id string) (string, operator.Status, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byID(id)
}

func (f *fakePilot) Stop(device string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, device)
	if s, ok := f.status[device]; ok && s.Running() {
		s.Ended, s.End, s.Continuable = time.Now(), runtime.Stopped, true
		// The person's queued messages come back, as the runner gives them.
		for _, m := range append(s.Steering, s.FollowUp...) {
			if m.From == "" {
				s.Returned = append(slices.Clone(s.Returned), m)
			}
		}
		s.Steering, s.FollowUp = nil, nil
		f.status[device] = closed(s)
	}
}

func (f *fakePilot) StopAll() {
	f.mu.Lock()
	ids := make([]string, 0, len(f.status))
	for id := range f.status {
		ids = append(ids, id)
	}
	f.mu.Unlock()
	for _, id := range ids {
		f.Stop(id)
	}
}

func (f *fakePilot) Active(device string) (operator.Status, bool) {
	f.mu.Lock()
	f.statusCalls++
	f.mu.Unlock()
	s, ok := f.get(device)
	if !ok || !s.Running() {
		return operator.Status{}, false
	}
	return s, true
}

func (f *fakePilot) Latest(device string) (string, bool) {
	if s, ok := f.get(device); ok {
		return s.ID, true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var latest operator.Status
	for _, s := range f.away {
		if s.Device == device && s.Started.After(latest.Started) {
			latest = s
		}
	}
	return latest.ID, latest.ID != ""
}

func (f *fakePilot) Conversation(id string) (operator.Status, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, s, ok := f.byID(id); ok {
		return s, true
	}
	for _, s := range f.older {
		if s.ID == id {
			return s, true
		}
	}
	return operator.Status{}, false
}

// Open asks for the conversation id; settleOpens holds it then, or fails
// with failing's error, as the runner does off the main thread.
func (f *fakePilot) Open(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opens++
	delete(f.failed, id)
	if _, ok := f.away[id]; ok {
		f.asked = append(f.asked, id)
	}
}

// settleOpens ends the Opens asked for.
func (f *fakePilot) settleOpens() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range f.asked {
		s, ok := f.away[id]
		switch {
		case !ok:
		case f.failing[id] != nil:
			if f.failed == nil {
				f.failed = map[string]error{}
			}
			f.failed[id] = f.failing[id]
		default:
			delete(f.away, id)
			f.older = append(f.older, s)
		}
	}
	f.asked = nil
}

func (f *fakePilot) OpenFailed(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failed[id]
}

func (f *fakePilot) Peek(id string) (operator.Status, bool) {
	if s, ok := f.Conversation(id); ok {
		return s, true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.away[id]
	return s, ok
}

func (f *fakePilot) Unreached(device string) []operator.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []operator.Status
	for _, s := range f.unreached {
		if s.Device == device {
			out = append(out, s)
		}
	}
	return out
}

// letGo has the fake hold the conversation id no more, as the runner lets
// go of an ended one: Open holds it again, or fails with err.
func (f *fakePilot) letGo(id string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.away == nil {
		f.away, f.failing = map[string]operator.Status{}, map[string]error{}
	}
	if d, s, ok := f.byID(id); ok {
		delete(f.status, d)
		f.away[id] = s
	}
	if i := slices.IndexFunc(f.older, func(s operator.Status) bool { return s.ID == id }); i >= 0 {
		f.away[id] = f.older[i]
		f.older = slices.Delete(f.older, i, i+1)
	}
	f.failing[id] = err
}

func (f *fakePilot) ConversationOf(taskID string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range append(slices.Clone(f.older), slices.Collect(maps.Values(f.status))...) {
		if s.TaskID == taskID {
			return idOf(s), true
		}
	}
	return "", false
}

func (f *fakePilot) Steer(id, text string, _ []string, x operator.Extra) (runtime.Message, error) {
	return f.queue(id, text, x, false)
}

func (f *fakePilot) FollowUp(id, text string, _ []string, x operator.Extra) (runtime.Message, error) {
	return f.queue(id, text, x, true)
}

func (f *fakePilot) queue(id, text string, x operator.Extra, later bool) (runtime.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok || !s.Running() {
		return runtime.Message{}, operator.ErrNotRunning
	}
	f.seq++
	f.extras = append(f.extras, x)
	m := runtime.Message{ID: fmt.Sprintf("m%d", f.seq), Text: strings.TrimSpace(text), At: time.Now()}
	for _, img := range x.Images {
		m.Images = append(m.Images, ai.ImageContent{Data: img.Data, MimeType: img.MIME})
	}
	if x.Screen {
		m.Details = json.RawMessage(`{"screen":true}`)
	}
	if later {
		s.FollowUp = append(slices.Clone(s.FollowUp), m)
	} else {
		s.Steering = append(slices.Clone(s.Steering), m)
	}
	f.status[d] = s
	return m, nil
}

// ClearQueue takes the person's queued messages, as the runner does.
func (f *fakePilot) ClearQueue(id string) []runtime.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok {
		return nil
	}
	var out []runtime.Message
	take := func(ms []runtime.Message) []runtime.Message {
		var kept []runtime.Message
		for _, m := range ms {
			if m.From == "" {
				out = append(out, m)
			} else {
				kept = append(kept, m)
			}
		}
		return kept
	}
	s.Steering = take(s.Steering)
	s.FollowUp = take(s.FollowUp)
	f.status[d] = s
	return out
}

func (f *fakePilot) TakeReturned(id string) ([]runtime.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok {
		return nil, nil
	}
	out := s.Returned
	s.Returned = nil
	f.status[d] = s
	return out, nil
}

func (f *fakePilot) Continue(id, text string, quotes []string, x operator.Extra) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.away[id]; ok {
		return operator.ErrNotLoaded
	}
	d, s, ok := f.byID(id)
	if !ok {
		i := slices.IndexFunc(f.older, func(s operator.Status) bool { return s.ID == id })
		if i < 0 {
			return operator.ErrNotFound
		}
		// Continued, it is its phone's latest again.
		s, d = f.older[i], f.older[i].Device
		f.older = slices.Delete(f.older, i, i+1)
		if cur, ok := f.status[d]; ok {
			cur.ID = idOf(cur)
			f.older = append(f.older, cur)
		}
	}
	if !s.Continuable {
		return operator.ErrCannotContinue
	}
	f.cont = append(f.cont, text)
	f.extras = append(f.extras, x)
	f.quotes = append(f.quotes, slices.Clone(quotes))
	now := time.Now()
	s.Ended, s.End, s.Continuable, s.Resumed = time.Time{}, "", false, now
	s.Stretches = append(slices.Clone(s.Stretches), runtime.Stretch{Started: now, Opening: text})
	s.Continues++
	f.status[d] = s
	return nil
}

func (f *fakePilot) SetModel(id string, m ai.Model) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.away[id]; ok {
		return operator.ErrNotLoaded
	}
	d, s, ok := f.byID(id)
	switch {
	case !ok:
		return operator.ErrNotFound
	case f.modelErr != nil:
		return f.modelErr
	}
	c := &s.Config
	c.Provider, c.API, c.Model, c.BaseURL, c.Price = m.Provider, m.API, m.ID, m.BaseURL, m.Cost
	s.Switches = append(slices.Clone(s.Switches), runtime.Switch{At: time.Now(), Provider: m.Provider, Model: m.ID})
	f.status[d] = s
	return nil
}

func (f *fakePilot) Streaming(id string) (ai.AssistantMessage, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.streaming[id]
	return m, ok
}

func (f *fakePilot) SetThinking(id string, l ai.ThinkingLevel) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok {
		return operator.ErrNotFound
	}
	s.Config.Thinking = l
	f.status[d] = s
	return nil
}

func (f *fakePilot) SetMode(id string, m policy.Mode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok {
		return operator.ErrNotFound
	}
	s.Mode, s.ModeSet = m, m != ""
	if m == "" {
		s.Mode = policy.ModeAuto
	}
	s.Version++
	f.status[d] = s
	return nil
}

func (f *fakePilot) SetSkills(id string, names []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok {
		return operator.ErrNotFound
	}
	s.Skills = slices.Clone(names)
	s.Version++
	f.status[d] = s
	return nil
}

func (f *fakePilot) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i := slices.IndexFunc(f.older, func(s operator.Status) bool { return s.ID == id }); i >= 0 {
		f.older = slices.Delete(f.older, i, i+1)
		return nil
	}
	d, s, ok := f.byID(id)
	switch {
	case !ok:
		return operator.ErrNotFound
	case s.Running():
		return operator.ErrBusy
	}
	delete(f.status, d)
	return nil
}

// end ends the phone's task as the model does, with summary as its reply.
func (f *fakePilot) end(device string, end runtime.End, summary string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.status[device]
	s.Ended, s.End, s.Continuable, s.Summary = time.Now(), end, true, summary
	f.status[device] = closed(s)
}

// closed is s with its last stretch ended as s did.
func closed(s operator.Status) operator.Status {
	if n := len(s.Stretches); n > 0 {
		s.Stretches = slices.Clone(s.Stretches)
		x := &s.Stretches[n-1]
		x.Steps, x.Cost, x.Tokens = runCounts(s)
		x.Ended, x.End, x.Summary = s.Ended, s.End, s.Summary
	}
	return s
}

// continued are the texts Continue was given and the quotes with each.
func (f *fakePilot) continued() ([]string, [][]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.cont), slices.Clone(f.quotes)
}

func (f *fakePilot) stops() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.stopped...)
}

// newAskApp is the demo with one phone and Ask Automan; idle stops the demo
// agent's task first, so that the phone is free, and keyed saves an API key
// for Anthropic before the first frame asks the keychain.
func newAskApp(t *testing.T, idle, keyed bool) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta := newTestApp(t, fakeapi.OnePhone)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices) == 1 })
	if idle {
		id := ta.devices[0].Info.ID
		if err := ta.api.Stop(id); err != nil {
			t.Fatal(err)
		}
		ta.waitFor(t, "the demo task to stop", func() bool {
			tk := ta.taskOf(id)
			return tk == nil || !running(tk.State)
		})
	}
	if keyed {
		saveTestKey(t, ta, providers.Anthropic)
		useModel(ta, providers.Anthropic, providers.DefaultModel)
	}
	return ta, fp, mg.NewTester(ta.view, 1280, 820)
}

// useModel turns a provider and its model on, the model added when it is
// not listed, and picks it for Ask Automan.
func useModel(ta *testApp, provider, model string) {
	i := ta.prov.find(provider)
	pr := &ta.prov.list[i]
	pr.On = true
	j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model })
	if j < 0 {
		pr.Models = append(pr.Models, models.Model{ID: model})
		j = len(pr.Models) - 1
	}
	pr.Models[j].On = true
	ta.settings.PilotModel = models.Ref{Provider: provider, Model: model}.String()
}

// frameUntil draws frames, running what goroutines post, until the view
// shows s.
func frameUntil(t *testing.T, ta *testApp, tt *mg.Tester, s string) {
	t.Helper()
	for i := 0; i < 500; i++ {
		ta.sync()
		tt.Frame()
		if hasText(tt, s) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %q in %q", s, tt.Texts())
}

func saveTestKey(t *testing.T, ta *testApp, provider string) {
	t.Helper()
	if err := ta.secrets().Save(secret.ModelKeyAccount(provider), "sk-test-"+provider); err != nil {
		t.Fatal(err)
	}
}

func TestAskAutomanSetupAndKey(t *testing.T) {
	ta, _, tt := newAskApp(t, true, false)
	// No model: the box sends the person to choose one.
	frameUntil(t, ta, tt, "Choose a model in Settings › Agents")
	if hasText(tt, "Start") {
		t.Errorf("Start shows without a model: %q", tt.Texts())
	}
	if err := tt.Click("Choose a model in Settings › Agents"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.page != pageSettings || ta.set.sec != secAgents {
		t.Fatalf("the setup link opened page %v, section %v", ta.page, ta.set.sec)
	}
	frameUntil(t, ta, tt, "No models available")

	// A model without its key: the box sends the person to the provider.
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	ta.page = pagePhones
	frameUntil(t, ta, tt, "Add an API key in Settings › Providers")
	if err := tt.Click("Add an API key in Settings › Providers"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.page != pageSettings || ta.set.sec != secProviders || ta.prov.sel != providers.Anthropic {
		t.Fatalf("the setup link opened page %v, section %v, provider %q", ta.page, ta.set.sec, ta.prov.sel)
	}
	ta.waitFor(t, "the key's field", func() bool {
		ta.sync()
		tt.Frame()
		_, ok := tt.Access("API key")
		return ok
	})
	if err := tt.Click("API key"); err != nil {
		t.Fatal(err)
	}
	tt.Type("sk-ant-secret")
	tt.Frame()
	if hasText(tt, "sk-ant-secret") {
		t.Errorf("the key shows as typed: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEnter)
	frameUntil(t, ta, tt, "Saved")
	key, err := secret.Get(context.Background(), ta.secrets(), secret.ModelKeyAccount(providers.Anthropic))
	if err != nil || key != "sk-ant-secret" {
		t.Fatalf("keychain has %q, %v", key, err)
	}
	if ta.prov.key != "" {
		t.Errorf("the key stayed in the client's state")
	}

	// Back on the phone, the box offers to start, with the model whose menu
	// says a task's limits.
	ta.page = pagePhones
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("Claude Opus 5.5"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Up to 100 steps · 20 minutes · US$2.00 a task")
	tt.Key(0, mg.KeyEscape)

	// Turning the provider off leaves no model.
	ta.setProviderOn(providers.Anthropic, false, true)
	frameUntil(t, ta, tt, "Choose a model in Settings › Agents")
}

func TestAskAutomanStartAndStop(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	ta.settings.PilotMaxSteps = 50
	id := ta.devices[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Check the battery level")
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(fp.started) != 1 {
		t.Fatalf("started %v", fp.started)
	}
	st := fp.started[0]
	if st.device != id || st.task != "Check the battery level" || st.cfg.API != ai.APIAnthropicMessages ||
		st.cfg.Model != providers.DefaultModel || st.cfg.MaxSteps != 50 || st.cfg.MaxTime != operator.DefaultMaxTime {
		t.Errorf("started %+v", st)
	}
	if nd := ta.draftOf(newDraft(id)); nd.text != "" {
		t.Errorf("the field kept %q", nd.text)
	}
	for _, want := range []string{"Message for Automan", "3 steps · US$0.12", "Check the battery level"} {
		if !hasText(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	// Esc in the box stops it, as its Stop does.
	if err := tt.Click("Message for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, mg.KeyEscape)
	ta.waitFor(t, "the pilot to stop", func() bool { return len(fp.stops()) == 1 })
	frameUntil(t, ta, tt, "Stopped")
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if hasText(tt, "Stopped") || !ta.threadOf(id).ref.empty() {
		t.Errorf("New conversation left the task: %q", tt.Texts())
	}
}

// Current screen, in Attach, makes the box ask about what the phone shows:
// the screen explained when the box is empty, else what was typed.
func TestAskAutomanAboutTheScreen(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	screen := func() {
		t.Helper()
		frameUntil(t, ta, tt, "Attach")
		if err := tt.Click("Attach"); err != nil {
			t.Fatal(err)
		}
		frameUntil(t, ta, tt, "Current screen")
		if err := tt.Click("Current screen"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("Ask"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	screen()
	if len(fp.started) != 1 || !fp.started[0].extra.Screen || fp.started[0].task != "Explain what the phone shows." {
		t.Fatalf("started %+v", fp.started)
	}
	frameUntil(t, ta, tt, "About the screen") // the chip on the question
	fp.Stop(id)
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Which order is the cheapest?")
	tt.Frame()
	screen()
	if len(fp.started) != 2 || !fp.started[1].extra.Screen || fp.started[1].task != "Which order is the cheapest?" {
		t.Fatalf("started %+v", fp.started)
	}
	if nd := ta.draftOf(newDraft(id)); nd.text != "" || nd.screen {
		t.Errorf("the box kept %q, screen %v", nd.text, nd.screen)
	}
}

func TestAskAutomanStopAllStopsIt(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	ta.stopAll()
	ta.waitFor(t, "Stop all to reach the pilot", func() bool { return len(fp.stops()) == 1 })
}

// The box of another thread has the Stop of the conversation that runs on
// the phone.
func TestAskAutomanStopFromAnotherThread(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, locales.AskBusy("Automan", ta.devices[0].Info.Name))
	if err := tt.Click(locales.TasksStop()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the pilot to stop", func() bool { return len(fp.stops()) == 1 })
}

// TestAskAutomanWaitsForAnotherAgent: while another agent's task runs on
// the phone, the box says so and offers that task's Stop, not Start.
func TestAskAutomanWaitsForAnotherAgent(t *testing.T) {
	ta, _, tt := newAskApp(t, false, true)
	ta.draftOf(newDraft(ta.devices[0].Info.ID)).text = "Open Clock"
	frameUntil(t, ta, tt, "is using Pixel 9 now")
	if _, ok := tt.Access("Start"); ok {
		t.Errorf("Start while another agent works: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(mg.RoleButton, locales.TasksStop()); !ok {
		t.Errorf("no Stop of the other agent's task: %q", tt.Texts())
	}
}

func TestAskAutomanOff(t *testing.T) {
	ta, _, tt := newAskApp(t, true, true)
	frameUntil(t, ta, tt, "Start")
	ta.settings.AskAutoman = false
	tt.Frame()
	if hasText(tt, "Task for Automan") || hasText(tt, "Ask Automan") {
		t.Errorf("the box shows while off: %q", tt.Texts())
	}
}

func TestDescribePilot(t *testing.T) {
	cfg := operator.Config{MaxSteps: 100, MaxTime: 20 * time.Minute, MaxCost: 2}
	for _, c := range []struct {
		s    operator.Status
		want string
	}{
		{operator.Status{End: runtime.StepLimit, Config: cfg}, "Stopped. Reached the limit of 100 steps."},
		{operator.Status{End: runtime.TimeLimit, Config: cfg}, "Stopped. Reached the limit of 20 minutes."},
		{operator.Status{End: runtime.CostLimit, Config: cfg, Priced: true}, "Stopped. Reached the limit of US$2.00."},
		{operator.Status{End: runtime.CostLimit, Config: cfg}, "Stopped. Reached the limit of 2,000,000 tokens."},
		{operator.Status{End: runtime.Refused, Config: cfg}, "Couldn't finish. The model declined this task."},
		{operator.Status{End: runtime.BadKey, Config: cfg, Summary: "invalid x-api-key"}, "Couldn't start. The service didn't accept the API key. Check it in Settings › Agents."},
		{operator.Status{End: runtime.Error, Config: cfg, Summary: "overloaded"}, "Couldn't finish. overloaded"},
		{operator.Status{End: runtime.Stopped, Config: cfg}, "Stopped"},
	} {
		if got := DescribePilot(c.s); got != c.want {
			t.Errorf("%s: %q, want %q", c.s.End, got, c.want)
		}
	}
}

// A request the service refused never reads as a model that answered
// without a tool, and the service's words show under it.
func TestCheckText(t *testing.T) {
	const said = "Function tools with reasoning effort are not supported for gpt-6.1-terra in /v1/chat/completions. To use function tools, use /v1/responses or set reasoning_effort to 'none'."
	for _, c := range []struct {
		r            ai.CheckResult
		text, detail string
	}{
		{ai.CheckResult{Problem: ai.CheckNoTools, Detail: "Ready!"},
			"The model answered but didn't use a tool. Automan works through tools, so choose a model that uses them.", ""},
		{ai.CheckResult{Problem: ai.CheckNoTools, Status: 400, Detail: "this model does not support tools"},
			"The service says this model can't use tools. Automan works through tools, so choose a model that uses them.",
			"HTTP 400 · this model does not support tools"},
		{ai.CheckResult{Problem: ai.CheckToolsAPI, Status: 400, Detail: said},
			"The service lets this model use tools only through OpenAI's Responses API, or with its reasoning turned off, and this address has no Responses API. Choose another model, or an address that offers the Responses API.",
			"HTTP 400 · " + said},
		// A refused request is not a refused key: the same key may work
		// from another region, or for another model.
		{ai.CheckResult{Problem: ai.CheckForbidden, Status: 403, Detail: "Access denied | api.example.com used Cloudflare to restrict access"},
			"The service refused the request. Check that this key may use this model, and that the service takes requests from your region and network: some services don't serve every country.",
			"HTTP 403 · Access denied | api.example.com used Cloudflare to restrict access"},
		{ai.CheckResult{Problem: ai.CheckBadKey, Status: 401, Detail: "Invalid API key"},
			"The service didn't accept the API key. Check that it is a key of this service.",
			"HTTP 401 · Invalid API key"},
	} {
		if got := checkText(c.r); got != c.text {
			t.Errorf("%+v: %q", c.r, got)
		}
		if got := checkDetail(c.r); got != c.detail {
			t.Errorf("%+v: detail %q", c.r, got)
		}
	}
}

func TestAskAutomanSteerAndContinue(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Pick a color")
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")

	// A message while it works waits above the box, sent now or when done,
	// until Automan reads it; ⌥↑ takes the person's back into the box.
	if err := tt.Click("Message for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Use the red one")
	tt.Frame()
	if err := tt.Click("Send now"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Use the red one")
	s, _ := fp.get(id)
	dr := ta.draftOf(s.ID)
	if len(s.Steering) != 1 || s.Steering[0].Text != "Use the red one" || dr.text != "" {
		t.Fatalf("steering: %+v, box %q", s.Steering, dr.text)
	}
	dr.text = "Then say which"
	tt.Frame()
	// Send's right-click offers the other way to send.
	send, ok := tt.AccessByRole(mg.RoleButton, "Send now")
	if !ok {
		t.Fatalf("no Send now in %q", tt.Texts())
	}
	tt.RightClickAt(send.Bounds.X+send.Bounds.W/2, send.Bounds.Y+send.Bounds.H/2)
	tt.Frame()
	if err := tt.Click("Send when done"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Edit queued")
	if s, _ := fp.get(id); len(s.FollowUp) != 1 || s.FollowUp[0].Text != "Then say which" {
		t.Fatalf("follow-up: %+v", s.FollowUp)
	}
	dr.text = "draft"
	tt.Frame()
	if err := tt.Click("Edit queued"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s, _ := fp.get(id); len(s.Steering)+len(s.FollowUp) != 0 || dr.text != "Use the red one\n\nThen say which\n\ndraft" {
		t.Fatalf("after Edit queued: %+v, box %q", s, dr.text)
	}
	dr.text = "Use the blue one"
	tt.Frame()
	if err := tt.Click("Send now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Stop gives the person's queued message back to the box.
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the pilot to stop", func() bool { return len(fp.stops()) == 1 })
	ta.waitFor(t, "the message back in the box", func() bool { tt.Frame(); return dr.text == "Use the blue one" })
	if s, _ := fp.get(id); len(s.Returned) != 0 {
		t.Fatalf("returned after the box took them: %+v", s.Returned)
	}
	dr.text = ""

	// Once it stopped, Continue goes on with the same task.
	frameUntil(t, ta, tt, "Next message for Automan")
	if err := tt.Click("Next message for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Now the green one")
	tt.Frame()
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	if len(fp.cont) != 1 || fp.cont[0] != "Now the green one" {
		t.Fatalf("continued with %q", fp.cont)
	}
}

// TestAskAutomanQuote: on a task that ended, the menu of Automan's reply has
// Quote, which needs a selection, before Copy and Select All. The passages
// it quotes wait above Continue's field, each with a button that takes it
// out, and go with Continue, even without words; they stay with their
// conversation. Automan's own words about a limit or an error offer
// no Quote, and neither does a runner that takes no quotes.
func TestAskAutomanQuote(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	const reply = "Battery at 82%, charging. Low Power Mode is off."
	ended := func(end runtime.End, shown string) {
		t.Helper()
		if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Check the battery level"}); err != nil {
			t.Fatal(err)
		}
		fp.end(id, end, reply)
		frameUntil(t, ta, tt, shown)
	}
	menuOn := func(s string) []string {
		t.Helper()
		if err := tt.RightClick(s); err != nil {
			t.Fatal(err)
		}
		return tt.Menu()
	}
	quote := func() {
		t.Helper()
		if m := menuOn(reply); len(m) == 0 || m[0] != "Quote" {
			t.Fatalf("menu %q", m)
		}
		if err := tt.ChooseMenuItem("Quote"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	selectAll := func() {
		t.Helper()
		if m := menuOn(reply); len(m) == 0 {
			t.Fatal("no menu on the reply")
		}
		if err := tt.ChooseMenuItem("Select All"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	quoted := func() []string {
		var out []string
		for _, s := range tt.Texts() {
			if q, ok := strings.CutPrefix(s, "Quoted from Automan's reply: "); ok {
				out = append(out, q)
			}
		}
		return out
	}
	ended(runtime.Done, reply)

	// Without a selection, Quote is there but cannot be chosen.
	if m := menuOn(reply); !slices.Equal(m, []string{"Quote", "-", "Copy", "-", "Select All"}) {
		t.Fatalf("menu %q", m)
	}
	if err := tt.ChooseMenuItem("Quote"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("Quote without a selection: %v", err)
	}
	if err := tt.ChooseMenuItem("Select All"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Quote takes what is selected above the field, which takes the focus
	// for the words that go with it.
	quote()
	if q := quoted(); !slices.Equal(q, []string{reply}) {
		t.Fatalf("quoted %q", q)
	}
	if !tt.Focused("Next message for Automan") {
		t.Error("Continue's field is not focused after Quote")
	}
	if _, ok := tt.Access("Remove quote “" + reply + "”"); !ok {
		t.Errorf("no Remove quote button for %q", reply)
	}

	// A passage dragged over is another quote; the same passage again is not.
	r, ok := tt.Find(reply)
	if !ok {
		t.Fatalf("no reply in %q", tt.Texts())
	}
	y := r.Y + 6
	tt.Press(r.X+1, y)
	tt.Move(r.X+r.W/3, y)
	tt.Release(r.X+r.W/3, y)
	tt.Frame()
	tt.RightClickAt(r.X+4, y) // in the selection, which stays
	if err := tt.ChooseMenuItem("Quote"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	q := quoted()
	if len(q) != 2 || q[0] != reply || q[1] == "" || q[1] == reply || !strings.HasPrefix(reply, q[1]) {
		t.Fatalf("quoted %q after a drag", q)
	}
	part := q[1]
	selectAll()
	quote()
	if q := quoted(); !slices.Equal(q, []string{reply, part}) {
		t.Fatalf("quoted %q after the reply again", q)
	}

	// Its button takes a passage out.
	if err := tt.Click("Remove quote “" + part + "”"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if q := quoted(); !slices.Equal(q, []string{reply}) {
		t.Fatalf("quoted %q after Remove", q)
	}

	// Continue goes on with the quotes alone, and drops them.
	if b, ok := tt.Access("Continue"); !ok || b.Disabled {
		t.Fatalf("Continue with a quote and no words: %+v, %v", b, ok)
	}
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	if texts, quotes := fp.continued(); !slices.Equal(texts, []string{""}) || len(quotes) != 1 || !slices.Equal(quotes[0], []string{reply}) {
		t.Fatalf("continued with %q and %q", texts, quotes)
	}
	if s, _ := fp.get(id); len(ta.draftOf(s.ID).quotes) != 0 {
		t.Fatalf("quotes after Continue: %q", ta.draftOf(s.ID).quotes)
	}

	// With words, Continue takes both.
	fp.end(id, runtime.Done, reply)
	frameUntil(t, ta, tt, reply)
	if len(quoted()) != 0 {
		t.Fatalf("a new reply shows the last one's quotes: %q", quoted())
	}
	selectAll()
	quote()
	tt.Type("Is that enough for today?")
	tt.Frame()
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	if texts, quotes := fp.continued(); len(texts) != 2 || texts[1] != "Is that enough for today?" || !slices.Equal(quotes[1], []string{reply}) {
		t.Fatalf("continued with %q and %q", texts, quotes)
	}

	// They stay with their conversation: a new one, and another task, show
	// none.
	selectAndQuote := func() {
		t.Helper()
		selectAll()
		quote()
		if len(quoted()) != 1 {
			t.Fatalf("quoted %q", quoted())
		}
	}
	fp.end(id, runtime.Done, reply)
	frameUntil(t, ta, tt, reply)
	selectAndQuote()
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if len(quoted()) != 0 {
		t.Fatalf("a new conversation shows the last one's quotes: %q", quoted())
	}
	ended(runtime.Failed, reply)
	selectAndQuote()
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Check the storage"}); err != nil {
		t.Fatal(err)
	}
	fp.end(id, runtime.Done, reply)
	frameUntil(t, ta, tt, "Check the storage")
	if len(quoted()) != 0 {
		t.Fatalf("another task shows the last one's quotes: %q", quoted())
	}

	// Automan's own words about a limit or an error are no reply to quote.
	for _, c := range []struct {
		end   runtime.End
		shown string
	}{
		{runtime.StepLimit, locales.AskLimitSteps(ta.pilotConfig().MaxSteps)},
		{runtime.Error, reply},
	} {
		ended(c.end, c.shown)
		if m := menuOn(c.shown); slices.Contains(m, "Quote") {
			t.Errorf("%s: menu %q", c.end, m)
		}
		tt.CloseMenu()
	}
}

// TestQuotedStep: the step of a message that quoted Automan's reply shows the
// passages above the message, on the task card, in Activity and in Watch
// replay; a message of quotes alone says the person quoted the reply.
func TestQuotedStep(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	const q1, q2 = "Battery at 82%, charging.", "Low Power Mode is off."
	tv := gateway.TaskView{ID: "t1", Title: "Check the battery level", State: gateway.TaskDone, Agent: "Automan",
		Started: time.Now().Add(-time.Minute), Steps: []gateway.StepView{
			{Index: 1, Tool: "phone_observe", Text: "Looked at the screen", Status: "settled"},
			{Index: 2, Tool: gateway.PersonStep, Text: "You said: “Is that enough?”", Status: "settled", Quotes: []string{q1}},
			{Index: 3, Tool: gateway.PersonStep, Text: "You quoted Automan's reply", Status: "settled", Quotes: []string{q1, q2}},
		}}
	above := func(t *testing.T, tt *mg.Tester, quote, text string) {
		t.Helper()
		qr, ok := tt.Find("Quoted from Automan's reply: " + quote)
		tr, ok2 := tt.Find(text)
		if !ok || !ok2 {
			t.Fatalf("no %q or %q in %q", quote, text, tt.Texts())
		}
		if qr.Y+qr.H > tr.Y+1 {
			t.Errorf("the quote %q (%v) is not above %q (%v)", quote, qr, text, tr)
		}
	}
	for _, c := range []struct {
		name string
		view func(c *mg.Context)
	}{
		{"the thread", func(c *mg.Context) { all := true; ta.runSteps(c, tv, tv.ID, &all, false, nil) }},
		{"Activity", func(c *mg.Context) { ta.activityDetail(c, tv) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			tt := mg.NewTester(c.view, 900, 900)
			tt.Frame()
			above(t, tt, q1, "You said: “Is that enough?”")
			above(t, tt, q2, "You quoted Automan's reply")
			if n := strings.Count(strings.Join(tt.Texts(), "\n"), "Quoted from Automan's reply: "+q1); n != 2 {
				t.Errorf("%q quoted %d times, want 2: %q", q1, n, tt.Texts())
			}
		})
	}
	ta.act.at = 1
	tt := mg.NewTester(func(c *mg.Context) { ta.replayView(c, tv) }, 900, 900)
	tt.Frame()
	above(t, tt, q1, "You said: “Is that enough?”")
}

// checkingPilot is fakePilot that checks models and counts usage, as
// operator.Runner does.
type checkingPilot struct {
	*fakePilot
	mu      sync.Mutex
	checked []operator.Config
	rows    []runtime.UsageRow
}

func (f *checkingPilot) Check(_ context.Context, cfg operator.Config) ai.CheckResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checked = append(f.checked, cfg)
	if cfg.Model == "bad-model" {
		return ai.CheckResult{Problem: ai.CheckNotFound, Status: 404, Detail: "no such model"}
	}
	return ai.CheckResult{OK: true, Millis: 1200}
}

func (f *checkingPilot) Usage(since string) []runtime.UsageRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []runtime.UsageRow
	for _, r := range f.rows {
		if r.Day >= since {
			out = append(out, r)
		}
	}
	return out
}

func (f *checkingPilot) checks() []operator.Config {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]operator.Config(nil), f.checked...)
}

func TestAskAutomanServices(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, false)
	today := time.Now().Format(time.DateOnly)
	cp := &checkingPilot{fakePilot: fp, rows: []runtime.UsageRow{
		{Day: today, Provider: "deepseek", Model: "deepseek-flash", Requests: 3, Input: 40_000, Output: 1_000, Cost: 0.0123},
	}}
	ta.app.opt.Pilot = cp
	useModel(ta, "deepseek", "deepseek-flash")
	saveTestKey(t, ta, "deepseek")

	// The box names the model, and its menu the provider and what it used
	// today.
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("deepseek-flash"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Today: 41,000 tokens · US$0.012")
	if !hasText(tt, "DeepSeek") {
		t.Errorf("no provider: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)

	// Settings › Agents: the model picked, with its provider, and usage.
	ta.openAskSettings()
	frameUntil(t, ta, tt, "Usage")
	for _, want := range []string{"deepseek-flash", "Last 7 days", "3 requests · 41,000 tokens · US$0.012"} {
		if !hasText(tt, want) {
			t.Errorf("no %q: %q", want, tt.Texts())
		}
	}
}

func TestPilotConfig(t *testing.T) {
	s := DefaultSettings()
	l := models.Defaults()
	if c := s.PilotConfig(l); !c.NoModel() || c.MaxSteps != operator.DefaultMaxSteps {
		t.Fatalf("no model: %+v", c)
	}
	// A model of a provider that is off is none.
	s.PilotModel = "kimi-cn/kimi-k3"
	if c := s.PilotConfig(l); !c.NoModel() {
		t.Fatalf("off: %+v", c)
	}
	i := slices.IndexFunc(l, func(p models.Provider) bool { return p.ID == "kimi-cn" })
	l[i].On = true
	l[i].Models[2].On = true
	if c := s.PilotConfig(l); c.Model != "kimi-k3" || c.BaseURL != "https://api.moonshot.cn/v1" || c.KeyName() != "kimi-cn" {
		t.Fatalf("%+v", c)
	}
	// One the person added: its address, API and the model's price.
	price := &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: 1, Output: 3}}
	l = append(l, models.Provider{ID: "custom-01", Name: "Gateway", API: ai.APIOpenAIResponses, BaseURL: "https://gw.example/v1", On: true,
		Models: []models.Model{{ID: "gw/large", On: true, Price: price}}})
	s.PilotModel = "custom-01/gw/large"
	c := s.PilotConfig(l)
	if c.API != ai.APIOpenAIResponses || c.Price != price || c.BaseURL != "https://gw.example/v1" || c.KeyName() != "custom-01" || !c.KeyOptional() || !c.Priced() {
		t.Fatalf("%+v", c)
	}
}

// TestComposerToolbarFits: the box's toolbar keeps its buttons in one row
// inside the box in every language and at every width, the model's long
// name cut short rather than pushing Start out: 開始 (Start) once went past
// the box's right edge in Japanese.
func TestComposerToolbarFits(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(langShort(lang), func(t *testing.T) {
			ta, _, tt, _ := newSchedApp(t) // with Schedule…, as most have it
			inLanguage(t, lang, tt)
			model := "a-model-automan-has-no-prices-for-with-a-long-name"
			useModel(ta, providers.Anthropic, model)
			for _, w := range []int{1040, 1280, 1920} {
				tt.SetSize(w, 900)
				frameUntil(t, ta, tt, locales.AskStart())
				box, ok := tt.AccessByRole(mg.RoleGroup, locales.AskTitle())
				if !ok {
					t.Fatalf("width %d: no box", w)
				}
				var prev mg.Rect
				for _, name := range []string{locales.ComposerAttach(), locales.ComposerSkills(), locales.SchedButton(), model, locales.AskStart()} {
					b, ok := tt.AccessByRole(mg.RoleButton, name)
					switch {
					case !ok:
						t.Errorf("width %d: no %q", w, name)
					case b.Bounds.X+b.Bounds.W > box.Bounds.X+box.Bounds.W || b.Bounds.X < prev.X+prev.W:
						t.Errorf("width %d: %q %v is not after %v inside the box %v", w, name, b.Bounds, prev, box.Bounds)
					case prev.W > 0 && b.Bounds.Y != prev.Y && b.Bounds.Y+b.Bounds.H/2 != prev.Y+prev.H/2:
						t.Errorf("width %d: %q %v is not in the row of %v", w, name, b.Bounds, prev)
					}
					prev = b.Bounds
				}
			}
		})
	}
}

// TestAskAutomanInterrupted: a task that Automan's closing cut short shows
// as Interrupted, a title with no reason, and goes on with Continue, or a
// new conversation takes its place.
func TestAskAutomanInterrupted(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	now := time.Now()
	fp.mu.Lock()
	fp.status[id] = operator.Status{Device: id, Task: "Check the battery level", Config: ta.pilotConfig(),
		Started: now, Ended: now, End: runtime.Interrupted, Continuable: true, TaskID: "t1"}
	fp.mu.Unlock()
	frameUntil(t, ta, tt, "Interrupted")
	mustHave(t, tt, "Next message for Automan", "Continue")
	if title, reason := pilotEnd(operator.Status{End: runtime.Interrupted}); title != "Interrupted" || reason != "" {
		t.Errorf("title %q, reason %q", title, reason)
	}
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Start")
	if hasText(tt, "Interrupted") {
		t.Errorf("Interrupted in a new conversation: %q", tt.Texts())
	}
}

// Automan's reply reads as Markdown; Copy under it copies its source and
// says Copied for a moment.
func TestReplyCopy(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	const reply = "Battery at **82%**, charging."
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Check the battery level"}); err != nil {
		t.Fatal(err)
	}
	fp.end(id, runtime.Done, reply)
	frameUntil(t, ta, tt, "Battery at 82%, charging.")
	if hasText(tt, reply) {
		t.Errorf("the reply shows its Markdown: %q", tt.Texts())
	}
	press(t, tt, "Copy")
	tt.Frame()
	if _, ok := tt.AccessByRole(mg.RoleButton, "Copied"); !ok || tt.Clipboard() != reply {
		t.Fatalf("copied %q, Copied shown %v", tt.Clipboard(), ok)
	}
	tt.Advance(copiedFor)
	tt.Frame()
	if _, ok := tt.AccessByRole(mg.RoleButton, "Copy"); !ok {
		t.Error("Copy does not come back")
	}
}

// TestComposerResize: dragging the box's top edge makes its words taller
// or shorter, within two lines and most of the window, and keeps the
// height in the settings; a double click gives them their own height back.
func TestComposerResize(t *testing.T) {
	ta, _, tt := newAskApp(t, true, true)
	frameUntil(t, ta, tt, locales.AskStart())
	box := func() mg.Rect {
		t.Helper()
		b, ok := tt.AccessByRole(mg.RoleGroup, locales.AskTitle())
		if !ok {
			t.Fatal("no box")
		}
		return b.Bounds
	}
	drag := func(dy float32) {
		t.Helper()
		b := box()
		x, y := b.X+b.W/2, b.Y
		tt.Move(x, y)
		tt.Frame()
		if tt.Cursor() != mg.CursorResizeNS {
			t.Fatalf("the cursor on the top edge is %v", tt.Cursor())
		}
		tt.Press(x, y)
		tt.Frame()
		for i := 1; i <= 4; i++ {
			tt.Move(x, y+dy*float32(i)/4)
			tt.Frame()
		}
		tt.Release(x, y+dy)
		tt.Frame()
		tt.Frame()
	}
	before := box()
	drag(-120)
	if h := box().H; h < before.H+110 || ta.settings.ComposerHeight == 0 || ta.reported.ComposerHeight != ta.settings.ComposerHeight {
		t.Fatalf("taller: %v → %v, setting %v, reported %v", before.H, h, ta.settings.ComposerHeight, ta.reported.ComposerHeight)
	}
	drag(400)
	if ta.settings.ComposerHeight != composerMinHeight {
		t.Errorf("shorter than two lines: %v", ta.settings.ComposerHeight)
	}
	b := box()
	tt.ClickAt(b.X+b.W/2, b.Y)
	tt.ClickAt(b.X+b.W/2, b.Y)
	tt.Frame()
	if ta.settings.ComposerHeight != 0 || box().H != before.H {
		t.Errorf("after a double click: setting %v, height %v, want %v", ta.settings.ComposerHeight, box().H, before.H)
	}
}
