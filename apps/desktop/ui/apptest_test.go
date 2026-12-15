package ui

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/ui/demogw"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// testApp is the client without windows: its views run in a ui.Tester,
// and what goroutines post runs when the test syncs.
type testApp struct {
	*app
	t      *testing.T
	api    *fakeapi.API
	posted posts
}

// posts is what goroutines posted, for a test to run as the event loop would.
type posts struct {
	mu sync.Mutex
	q  []func()
}

func (p *posts) add(fn func()) {
	p.mu.Lock()
	p.q = append(p.q, fn)
	p.mu.Unlock()
}

// run runs what was posted and says how many.
func (p *posts) run() int {
	p.mu.Lock()
	q := p.q
	p.q = nil
	p.mu.Unlock()
	for _, fn := range q {
		fn()
	}
	return len(q)
}

// runPosted waits for a's work in flight and runs what it posted, until
// there is neither.
func runPosted(t *testing.T, a *app, p *posts) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		for a.async.running() > 0 {
			if time.Now().After(deadline) {
				t.Fatalf("background work still running:\n%s", asyncStacks())
			}
			time.Sleep(time.Millisecond)
		}
		if a.async.running() < 0 {
			t.Fatal("held outside counted work")
		}
		if p.run() == 0 && a.async.running() == 0 {
			return
		}
	}
}

// held waits for an answer the test holds back: the goroutine waiting is
// not in flight meanwhile, so syncing does not wait for the test.
func (g *goroutines) held(wait func()) {
	g.n.Add(-1)
	defer g.n.Add(1)
	wait()
}

func newTestApp(t *testing.T, s fakeapi.Scenario) *testApp {
	return newTestAppTimeout(t, s, time.Minute)
}

func newTestAppTimeout(t *testing.T, s fakeapi.Scenario, timeout time.Duration) *testApp {
	t.Helper()
	return newTestAppWith(t, fakeapi.Options{Scenario: s, Speed: 50, ApprovalTimeout: timeout})
}

func newTestAppWith(t *testing.T, opt fakeapi.Options) *testApp {
	t.Helper()
	if opt.Now == nil {
		opt.Now = testNow // the computer's clock, unless the test sets it (clockAt)
	}
	api := fakeapi.New(opt)
	// After the app has ended (cleanups run last first): the step
	// screenshots the fake wrote for it.
	t.Cleanup(api.Close)
	ta := &testApp{t: t, api: api}
	ta.app = newApp(api, Options{NoTray: true, Shortcut: "-"})
	testHooks(t, ta.app)
	ta.app.videoErr = errors.New("no video in tests") // mirrors show their error instead of streaming
	ta.app.postHook = ta.posted.add
	api.SetHeld(ta.async.held)
	t.Cleanup(ta.app.end)
	return ta
}

// testHooks keeps a test's client off the computer: no power assertions,
// and exports in a temporary folder.
func testHooks(t *testing.T, a *app) {
	a.awake = func(bool) {}
	a.link.awake = func(bool) {}
	dir := t.TempDir()
	a.exportTo = func() (string, error) { return dir, nil }
	a.reveal = func(string) {}
}

// sync waits for the work in flight, runs what it posted, then reads the
// fake's views, as the event loop would.
func (ta *testApp) sync() {
	ta.t.Helper()
	runPosted(ta.t, ta.app, &ta.posted)
	if ta.opt.Pilot != nil {
		ta.pilotChanged() // what the runner changed, as BindRedraw tells it
	}
	devs := ta.api.Devices()
	if prefs, ok := ta.readPhonePrefs(devs); ok {
		ta.phone.prefs.Set(prefs) // as refresh reads them with the devices
	}
	ta.load(devs, ta.api.Tasks(), ta.api.Needs(), true, true, true)
}

// asyncStacks are the stacks of goroutines.Go's goroutines and of the
// call queues.
func asyncStacks() string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "(*goroutines).Go") || strings.Contains(g, "(*app).call.func2") {
			out = append(out, g)
		}
	}
	return strings.Join(out, "\n\n")
}

// waitFor syncs until cond holds.
func (ta *testApp) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for range 1500 { // long enough for go test -race
		ta.sync()
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// approval is the first approval waiting.
func (ta *testApp) approval() (gateway.NeedView, bool) {
	for _, n := range ta.needs.Peek() {
		if n.Kind == gateway.NeedApproval {
			return n, true
		}
	}
	return gateway.NeedView{}, false
}

// newTester runs view in a tester for the rest of the test. The test
// fails if the view read a signal once where it meant to follow it, made
// a Watch or an Effect that follows nothing, or wrote a signal or a store
// where it may not.
func newTester(t *testing.T, view func(), w, h float32) *mg.Tester {
	t.Helper()
	tt := mg.NewTester(view, w, h)
	t.Cleanup(func() {
		for what, at := range map[string][]string{
			"signals read once": tt.Untracked(), "effects following nothing": tt.StaticEffects(),
			"signals written in a view": tt.OwnedWrites(), "stores written outside Update": tt.StoreWrites(),
		} {
			if len(at) > 0 {
				t.Errorf("%s: %v", what, at)
			}
		}
		tt.Close()
	})
	return tt
}

// settle runs the tester's clock on until what moves has come to rest.
func settle(tt *mg.Tester) { tt.Advance(time.Second) }

// press clicks a button or a row by its name.
func press(t *testing.T, tt *mg.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
}

// typeIn replaces the text of the field labelled label with text.
func typeIn(t *testing.T, tt *mg.Tester, label, text string) {
	t.Helper()
	f, ok := tt.AccessByRole(mg.RoleTextField, label)
	if !ok {
		t.Fatalf("no field %q in %q", label, tt.Texts())
	}
	tt.ClickAt(f.Bounds.Center())
	tt.Command("selectAll")
	tt.Type(text)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// shotTester is a tester of the app at 2x in a language and theme.
func shotTester(t *testing.T, ta *testApp, lang string, dark bool, w, h float32) *mg.Tester {
	t.Helper()
	tt := newTester(t, ta.view, w, h)
	tt.SetScale(2)
	tt.SetDark(dark)
	inLanguage(t, lang, tt)
	return tt
}

// shotWriter writes screenshots into the folder AUTOMAN_SCREENSHOTS names,
// or skips the test.
func shotWriter(t *testing.T) func(tt *mg.Tester, name string) {
	t.Helper()
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	return func(tt *mg.Tester, name string) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

// gwApp is the client against the real gateway, on internal/demo's
// phones, with scripted agents calling the gateway as MCP clients do.
type gwApp struct {
	*app
	t      *testing.T
	w      *demogw.World
	posted posts
}

func newGatewayApp(t *testing.T, trust bool, opts ...func(*demogw.Options)) *gwApp {
	t.Helper()
	demogw.Pace = 20 * time.Millisecond
	o := demogw.Options{DataDir: t.TempDir(), TrustNewAgents: trust, MaxBlock: time.Second}
	for _, f := range opts {
		f(&o)
	}
	w, err := demogw.New(o)
	if err != nil {
		t.Fatal(err)
	}
	ga := &gwApp{t: t, w: w}
	ga.app = newApp(w.Gateway, Options{NoTray: true, Shortcut: "-"})
	testHooks(t, ga.app)
	ga.app.videoErr = errors.New("no video in tests")
	ga.app.postHook = ga.posted.add
	t.Cleanup(func() {
		ga.app.end()
		w.Gateway.Close()
	})
	return ga
}

// sync waits for the work in flight, runs what it posted, then reads the
// gateway's views, as the event loop would.
func (ga *gwApp) sync() {
	ga.t.Helper()
	runPosted(ga.t, ga.app, &ga.posted)
	g := ga.w.Gateway
	ga.load(g.Devices(), g.Tasks(), g.Needs(), true, true, true)
}

func (ga *gwApp) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for range 1000 {
		ga.sync()
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; needs %+v, tasks %+v", what, ga.needs.Peek(), ga.tasks.Peek())
}

func (ga *gwApp) need(match func(gateway.NeedView) bool) (gateway.NeedView, bool) {
	for _, n := range ga.needs.Peek() {
		if match(n) {
			return n, true
		}
	}
	return gateway.NeedView{}, false
}

// agent starts a scripted agent and returns where its result arrives.
func (ga *gwApp) agent(t *testing.T, name, device string, run func(*demogw.Agent, context.Context) error) <-chan error {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	ag := ga.w.NewAgent(name, device)
	ag.Log = t.Logf
	go func() {
		defer ag.Close()
		done <- run(ag, ctx)
	}()
	t.Cleanup(cancel)
	return done
}

func wait(t *testing.T, done <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
	return nil
}

func isPayment(n gateway.NeedView) bool { return n.Kind == gateway.NeedApproval && !newAgentNeed(n) }
