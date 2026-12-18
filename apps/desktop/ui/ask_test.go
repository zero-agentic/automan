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

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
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
	flows       *store.Store
	genSpec     spec.Flow
	genErr      error
	genReqs     []operator.FlowGenRequest
	genHold     *goroutines    // non-nil: GenerateFlow answers only when its context ends (holdGen)
	genStopped  int            // the held ones whose context ended
	jobs        []fakeJob      // the batch tasks StartJob accepted
	jobList     []operator.Job // the runner's jobs, newest first: StartJob adds, tests set
	jobCalls    []string       // what the person did to them: "pause j1", "retry j1 4,5"
	resumeErr   error          // what ResumeJob answers, when set
	writeErr    error          // what WriteBack answers, when set
	confirmErr  error          // what ConfirmJob answers, when set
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
}

// fakeJob is a batch task StartJob accepted.
type fakeJob struct {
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
		datasets: dataset.Open(filepath.Join(dir, "datasets")), datasetsDir: filepath.Join(dir, "datasets"),
		templates: templates, flows: store.OpenStore(filepath.Join(dir, "rpa"))}
}

func (f *fakePilot) Memories() *operator.Memories { return f.mem }

func (f *fakePilot) Skills() *skills.Store { return f.skills }

func (f *fakePilot) Definitions() *operator.Definitions { return f.defs }

// offering answers TakesFiles and TakesSelection as the app's runner does,
// which offers every capability.
var offering = operator.New(operator.Options{Extensions: operator.Capabilities()})

func (f *fakePilot) TakesFiles(def operator.Definition) bool { return offering.TakesFiles(def) }

func (f *fakePilot) TakesSelection(def operator.Definition) bool { return offering.TakesSelection(def) }

func (f *fakePilot) Datasets() *dataset.Store { return f.datasets }

func (f *fakePilot) Templates() *operator.Templates { return f.templates }

func (f *fakePilot) RPA() *store.Store { return f.flows }

// holdGen makes GenerateFlow answer only when its context ends, or no longer.
func (f *fakePilot) holdGen(ta *testApp, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.genHold = nil
	if on {
		f.genHold = &ta.async
	}
}

func (f *fakePilot) GenerateFlow(ctx context.Context, _ operator.Config, req operator.FlowGenRequest) (spec.Flow, error) {
	f.mu.Lock()
	f.genReqs = append(f.genReqs, req)
	hold := f.genHold
	f.mu.Unlock()
	if hold != nil {
		hold.held(func() { <-ctx.Done() })
		f.mu.Lock()
		f.genStopped++
		f.mu.Unlock()
		return spec.Flow{}, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.genErr != nil {
		return spec.Flow{}, f.genErr
	}
	return f.genSpec.Clone(), nil
}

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
	r := operator.New(operator.Options{Datasets: f.datasets, RPA: f.flows})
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
	r := operator.New(operator.Options{Datasets: f.datasets, RPA: f.flows})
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

// setJob changes the job with that id, as the runner does on its own: in
// rows of its own, as the jobs handed out keep theirs.
func (f *fakePilot) setJob(id string, change func(*operator.Job)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.jobList {
		if f.jobList[i].ID == id {
			f.jobList[i].Subs = slices.Clone(f.jobList[i].Subs)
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
		Mode: cmp.Or(req.Mode, policy.ModeAuto), ModeSet: req.Mode != "", ReadOnly: req.ReadOnly}
	return id, nil
}

// Conversations are those on phones, or the assistant's, the latest of
// which is under the empty device.
func (f *fakePilot) Conversations(hasPhone bool) []operator.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []operator.Status
	for d, s := range f.status {
		if (d != "") == hasPhone {
			s.ID = idOf(s)
			out = append(out, s)
		}
	}
	for i := len(f.older) - 1; i >= 0; i-- {
		if f.older[i].HasPhone() == hasPhone {
			out = append(out, f.older[i])
		}
	}
	return out
}

func (f *fakePilot) byIDLocked(id string) (string, operator.Status, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byID(id)
}

func (f *fakePilot) Stop(id string) {
	if d, _, ok := f.byIDLocked(id); ok {
		f.stop(d)
	}
}

// stop stops the conversation of a phone, as Stop does.
func (f *fakePilot) stop(device string) {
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
		f.stop(id)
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

// TakeQueued takes one of the person's queued messages, as the runner does.
func (f *fakePilot) TakeQueued(id, msgID string) (runtime.Message, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, s, ok := f.byID(id)
	if !ok {
		return runtime.Message{}, false
	}
	var out runtime.Message
	found := false
	take := func(ms []runtime.Message) []runtime.Message {
		var kept []runtime.Message
		for _, m := range ms {
			if m.ID == msgID && m.From == "" {
				out, found = m, true
				continue
			}
			kept = append(kept, m)
		}
		return kept
	}
	s.Steering = take(s.Steering)
	s.FollowUp = take(s.FollowUp)
	f.status[d] = s
	return out, found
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
