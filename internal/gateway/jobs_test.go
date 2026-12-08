package gateway

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

// The tests of a job's rows type and mask these: distinct enough that any
// copy of them, anywhere, is a leak.
const (
	jobToken    = "tok_live_9f2c1d77ab"
	jobPassword = "Zebra-Quartz-8841!"
)

// fakeJobs is the job runner the gateway asks: one job, its table's cells
// by column, and the apps its grant covers.
type fakeJobs struct {
	mu    sync.Mutex
	job   string
	cells map[string]string // column -> text
	apps  map[string]bool   // app ids the grant covers
	asks  func(job, device string, ask Ask) bool
	seen  []Ask // what Covers was asked
	// allows answers Allowed; allowedAsked is what it was asked.
	allows       func(row int, ask Ask) bool
	allowedAsked []Ask
	// left is how many times Secret answers before the grant ends; negative
	// is for ever.
	left int
}

func newFakeJobs() *fakeJobs {
	return &fakeJobs{job: "j1", cells: map[string]string{"API Token": jobToken, "Password": jobPassword},
		apps: map[string]bool{demo.Dinely: true}, left: -1}
}

func (f *fakeJobs) Secret(job string, _ int, column, _ string, app screen.App) (secret.Value, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	text, ok := f.cells[column]
	if job != f.job || !ok || !f.apps[app.ID] || f.left == 0 {
		return secret.Value{}, false
	}
	if f.left > 0 {
		f.left--
	}
	return secret.NewValue(column, text), true
}

func (f *fakeJobs) Masks(job string) []Mask {
	f.mu.Lock()
	defer f.mu.Unlock()
	if job != f.job {
		return nil
	}
	var out []Mask
	for col, text := range f.cells {
		out = append(out, Mask{Label: col, Value: secret.NewValue(col, text)})
	}
	// Longest first.
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j].Value.Len() > out[i].Value.Len() {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func (f *fakeJobs) Covers(job, device string, ask Ask) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, ask)
	return job == f.job && f.asks != nil && f.asks(job, device, ask)
}

func (f *fakeJobs) Allowed(job string, row int, device string, ask Ask) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allowedAsked = append(f.allowedAsked, ask)
	return job == f.job && f.allows != nil && f.allows(row, ask)
}

// jobSession is a session of one row of a job, on a gateway whose Dinely
// shows a token field and a password field that echo nothing.
func jobSession(t *testing.T, g *Gateway, row int) *Session {
	t.Helper()
	s := g.OpenSession(AgentInfo{Name: "Automan", Client: "automan test", Trusted: true, Pilot: true, Job: "j1", Row: row})
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(context.Background(), ConnectRequest{Task: fmt.Sprintf("Row %d", row)}), StatusSettled)
	return s
}

// jobGateway is a gateway with fake jobs, every screen showing a token
// field and a password field that echo nothing, and the log it wrote.
func jobGateway(t *testing.T, opts ...func(*Options)) (*Gateway, *hookDev, *fakeJobs, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	g, hd := newHookGateway(t, append([]func(*Options){func(o *Options) {
		o.Policy = loadPolicy(t, t.TempDir())
		o.DataDir = t.TempDir()
		o.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}}, opts...)...)
	hd.setObserve(func(sc *screen.Screen) {
		sc.Elements = append(sc.Elements,
			screen.Element{Role: screen.RoleInput, Label: "Token", Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: 1000, W: 800, H: 120}},
			screen.Element{Role: screen.RoleInput, Label: "Password", Source: screen.SourceTree,
				States: []string{screen.StatePassword}, Bounds: screen.Rect{X: 100, Y: 1300, W: 800, H: 120}})
	})
	f := newFakeJobs()
	g.SetJobs(f)
	return g, hd, f, &logs
}

// typedTexts are the texts the phone was asked to type.
func typedTexts(hd *hookDev) []string {
	var out []string
	for _, in := range hd.Inputs() {
		if in.Kind == "type" {
			out = append(out, in.Text)
		}
	}
	return out
}

// Action's rules for a column, before any phone is touched.
func TestActionColumnArguments(t *testing.T) {
	for _, c := range []struct {
		name string
		a    Action
		ok   bool
	}{
		{"column", Action{Tool: "type", Column: "API Token"}, true},
		{"column and submit", Action{Tool: "type", Column: "API Token", Submit: true}, true},
		{"text", Action{Tool: "type", Text: "hi"}, true},
		{"neither", Action{Tool: "type"}, false},
		{"both", Action{Tool: "type", Text: "hi", Column: "API Token"}, false},
		{"on a tap", Action{Tool: "tap", Ref: 1, Column: "API Token"}, false},
	} {
		if res := c.a.check(); (res == nil) != c.ok {
			t.Errorf("%s: %+v", c.name, res)
		}
	}
	// The digest an approval is bound to tells columns apart.
	a, b := Action{Tool: "type", Ref: 3, Column: "API Token"}, Action{Tool: "type", Ref: 3, Column: "Password"}
	if a.digest() == b.digest() || a.digest() == (Action{Tool: "type", Ref: 3}).digest() {
		t.Error("columns share a digest")
	}
}

// A column is typed only in a job's session, in an app and for a column
// the grant covers; every other call is refused with nothing typed and no
// card.
func TestColumnRefusals(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		job    bool // the session is a job's
		jobs   bool // the gateway has a job runner
		app    string
		column string
		text   string
		status Status
		errc   ErrorCode
	}{
		{"not a job's session", false, true, "Dinely", "API Token", "", "", ErrInvalidArgument},
		{"no job runner", true, false, "Dinely", "API Token", "", "", ErrInvalidArgument},
		{"with text", true, true, "Dinely", "API Token", "hello", "", ErrInvalidArgument},
		{"a column the grant lacks", true, true, "Dinely", "Other", "", StatusBlocked, ""},
		{"an app the grant lacks", true, true, "Chatter", "API Token", "", StatusBlocked, ""},
	} {
		g, hd, _, _ := jobGateway(t)
		if !c.jobs {
			g.SetJobs(nil)
		}
		var s *Session
		if c.job {
			s = jobSession(t, g, 1)
		} else {
			s = pilotSession(t, g, "Type")
		}
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: c.app}), StatusSettled)
		res := s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, s.Observe(ctx, ObserveRequest{}), "Token"), Column: c.column, Text: c.text})
		if res.Status != c.status || res.Error != c.errc {
			t.Errorf("%s: status %q error %q: %s", c.name, res.Status, res.Error, res.Message)
		}
		if got := typedTexts(hd); len(got) != 0 {
			t.Errorf("%s: typed %q", c.name, got)
		}
		if n := len(g.Needs()); n != 0 {
			t.Errorf("%s: %d cards opened", c.name, n)
		}
	}
}

// A column's cell reaches the phone and nothing else: the step in Activity
// and in history, the call's arguments, the intent, a card and the log hold
// the column's name.
func TestColumnTypesTheCellAndKeepsItsName(t *testing.T) {
	ctx := context.Background()
	g, hd, _, logs := jobGateway(t)
	s := jobSession(t, g, 2)
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	obs := s.Observe(ctx, ObserveRequest{})
	res := s.Act(ctx, Call{Intent: "Paste the API Token"}, Action{Tool: "type", Ref: ref(t, obs, "Token"), Column: "API Token"})
	mustStatus(t, res, StatusSettled)
	if got := typedTexts(hd); len(got) != 1 || got[0] != jobToken {
		t.Fatalf("the phone was asked to type %q", got)
	}
	if res.Secret {
		t.Error("a typed column is marked as carrying secret text")
	}
	// A batch: a column step beside a plain one.
	obs = s.Observe(ctx, ObserveRequest{})
	br := s.Batch(ctx, BatchRequest{Call: Call{Intent: "Paste it"}, Steps: []Action{
		{Tool: "type", Ref: ref(t, obs, "Token"), Column: "API Token", Submit: true}, {Tool: "key", Key: "back"}}})
	mustStatus(t, br, StatusSettled)
	if got := typedTexts(hd); len(got) != 2 || got[1] != jobToken {
		t.Fatalf("the phone was asked to type %q", got)
	}

	live := taskSteps(g, s)
	var typed []string
	for _, st := range live {
		if st.Tool == "phone_type" {
			typed = append(typed, st.Text)
		}
	}
	if want := []string{"Typed 🔒API Token into “Token”", "Typed 🔒API Token into “Token” and submitted"}; fmt.Sprint(typed) != fmt.Sprint(want) {
		t.Errorf("steps %q, want %q", typed, want)
	}
	s.Release(ctx, ReleaseRequest{})
	g.Flush()
	tasks, err := g.History(ctx, HistoryQuery{})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("history: %v %v", tasks, err)
	}
	steps, err := g.store.Steps(ctx, tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	var kept strings.Builder
	for _, st := range steps {
		fmt.Fprintf(&kept, "%s\n%s\n%s\n%s\n%s\n", st.Text, st.Args, st.Intent, st.ScreenText, st.Status)
		if st.Tool == "phone_type" && !strings.Contains(st.Args, `"column":"API Token"`) {
			t.Errorf("history args %s", st.Args)
		}
	}
	for _, st := range live {
		fmt.Fprintf(&kept, "%s\n%s\n", st.Text, st.Args)
	}
	fmt.Fprint(&kept, logs.String())
	if strings.Contains(kept.String(), jobToken) {
		t.Errorf("the cell is in what Automan keeps:\n%s", kept.String())
	}
}

// A password field is the credentials rule's, as for any agent: refused
// while passwords are not allowed on phones, asked about when they are,
// with the card naming the column.
func TestColumnIntoAPasswordField(t *testing.T) {
	ctx := context.Background()
	g, hd, _, _ := jobGateway(t)
	s := jobSession(t, g, 1)
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	pw := ref(t, s.Observe(ctx, ObserveRequest{}), "Password")
	res := s.Act(ctx, Call{}, Action{Tool: "type", Ref: pw, Column: "Password"})
	if res.Status != StatusBlocked || res.Rule != "credentials" || len(typedTexts(hd)) != 0 {
		t.Fatalf("passwords off: %+v, typed %q", res, typedTexts(hd))
	}

	if err := g.Policy().SetPhoneCredentials(true); err != nil {
		t.Fatal(err)
	}
	answer(t, g, AllowOnce, func(n NeedView) {
		if n.Title != "Type 🔒Password into “Password”?" || strings.Contains(n.Title+n.Detail, jobPassword) {
			t.Errorf("card %q · %q", n.Title, n.Detail)
		}
	})
	res = s.Act(ctx, Call{Intent: "Sign in"}, Action{Tool: "type", Ref: pw, Column: "Password"})
	if res.Status != StatusSettled || fmt.Sprint(typedTexts(hd)) != "["+jobPassword+"]" {
		t.Fatalf("allowed: %+v, typed %q", res, typedTexts(hd))
	}
}

// What the cell becomes when the typing fails: a grant that ended before the
// driver call types nothing, and a driver error that quotes the text shows
// the mask.
func TestColumnTypingFails(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		setup func(hd *hookDev, f *fakeJobs)
		want  string
	}{
		{"the grant ends before the driver call", func(_ *hookDev, f *fakeJobs) { f.left = 1 }, "authorization ended"},
		{"the driver quotes the text", func(hd *hookDev, _ *fakeJobs) {
			hd.mu.Lock()
			hd.onType = func(text string) error { return fmt.Errorf("the keyboard rejected %q", text) }
			hd.mu.Unlock()
		}, "🔒API Token"},
	} {
		g, hd, f, logs := jobGateway(t)
		c.setup(hd, f)
		s := jobSession(t, g, 1)
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
		res := s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, s.Observe(ctx, ObserveRequest{}), "Token"), Column: "API Token"})
		if !strings.Contains(res.Message, c.want) || strings.Contains(res.Message+logs.String(), jobToken) {
			t.Errorf("%s: %q", c.name, res.Message)
		}
		if got := typedTexts(hd); len(got) != 0 && c.want == "authorization ended" {
			t.Errorf("%s: typed %q", c.name, got)
		}
	}
}

// A batch with a column step outside a job's session is refused whole: the
// steps before it do not run.
func TestColumnInABatchOutsideAJobRefusesTheBatch(t *testing.T) {
	ctx := context.Background()
	g, hd, _, _ := jobGateway(t)
	s := pilotSession(t, g, "Type")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	before := len(hd.Inputs())
	res := s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "key", Key: "back"}, {Tool: "type", Column: "API Token"}}})
	if res.Error != ErrInvalidArgument || !strings.HasPrefix(res.Message, "step 2: ") || len(hd.Inputs()) != before {
		t.Errorf("%+v, %d inputs after, %d before", res, len(hd.Inputs()), before)
	}
}
