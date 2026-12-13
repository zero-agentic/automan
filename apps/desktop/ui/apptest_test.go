package ui

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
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
	api *fakeapi.API
	mu  sync.Mutex
	q   []func()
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
	ta := &testApp{api: api}
	ta.app = newApp(api, Options{NoTray: true, Shortcut: "-"})
	testHooks(t, ta.app)
	ta.app.videoErr = errors.New("no video in tests") // mirrors show their error instead of streaming
	ta.app.postHook = func(fn func()) {
		ta.mu.Lock()
		ta.q = append(ta.q, fn)
		ta.mu.Unlock()
	}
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

// sync runs what was posted, then reads the fake's views, as the event
// loop would.
func (ta *testApp) sync() {
	ta.mu.Lock()
	q := ta.q
	ta.q = nil
	ta.mu.Unlock()
	for _, fn := range q {
		fn()
	}
	if ta.opt.Pilot != nil {
		ta.pilotChanged() // what the runner changed, as BindRedraw tells it
	}
	ta.load(ta.api.Devices(), ta.api.Tasks(), ta.api.Needs(), true, true, true)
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
	w  *demogw.World
	mu sync.Mutex
	q  []func()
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
	ga := &gwApp{w: w}
	ga.app = newApp(w.Gateway, Options{NoTray: true, Shortcut: "-"})
	testHooks(t, ga.app)
	ga.app.videoErr = errors.New("no video in tests")
	ga.app.postHook = func(fn func()) {
		ga.mu.Lock()
		ga.q = append(ga.q, fn)
		ga.mu.Unlock()
	}
	t.Cleanup(func() {
		ga.app.end()
		w.Gateway.Close()
	})
	return ga
}

// sync runs what was posted, then reads the gateway's views, as the
// event loop would.
func (ga *gwApp) sync() {
	ga.mu.Lock()
	q := ga.q
	ga.q = nil
	ga.mu.Unlock()
	for _, fn := range q {
		fn()
	}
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
