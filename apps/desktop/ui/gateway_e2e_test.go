package ui

import (
	"context"
	"errors"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/demogw"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/video"
)

// The client against the real gateway, on internal/demo's phones, with
// scripted agents calling the gateway as MCP clients do: the prototype's
// flows end to end.

// waitingStep reports whether the task has a step that waits for an
// approval.
func (ga *gwApp) waitingStep(taskID string) bool {
	for _, tk := range ga.tasks.Peek() {
		if tk.ID != taskID {
			continue
		}
		for _, s := range tk.Steps {
			if s.Status == string(gateway.StatusPending) {
				return true
			}
		}
	}
	return false
}

func (ga *gwApp) devView(id string) gateway.DeviceView {
	if d := ga.device(id); d != nil {
		return *d
	}
	return gateway.DeviceView{}
}

// TestGatewayLunch is the main flow: the first-agent approval, the payment
// approval with its screenshot, a takeover by touching the mirror, hand
// back, the payment again, and the finished task in Activity with its
// screenshots.
func TestGatewayLunch(t *testing.T) {
	ga := newGatewayApp(t, false)
	done := ga.agent(t, "Claude Code", pixel, (*demogw.Agent).ReorderLunch)
	tt := newTester(t, ga.view, 1280, 820)

	// The first connection asks.
	ga.waitFor(t, "the New agent approval", func() bool { _, ok := ga.need(newAgentNeed); return ok })
	tt.Frame()
	for _, want := range []string{"Let Claude Code use your phones?", "First connection", "Let Claude Code", "All apps except blocked ones", "Allow"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	tt.Advance(pastGuard)
	press(t, tt, "Allow")

	// The payment asks, with the screen. The gateway opens the approval a
	// moment before it adds the task's "Waiting for you" step (it keeps the
	// screenshot in between), so wait for both.
	var pay gateway.NeedView
	ga.waitFor(t, "the payment approval and its step", func() (ok bool) {
		pay, ok = ga.need(isPayment)
		return ok && ga.waitingStep(pay.TaskID)
	})
	if pay.Screenshot == nil || pay.Target.Empty() || !strings.Contains(pay.Title, "$12.80") {
		t.Fatalf("payment approval = %+v", pay)
	}
	tt.Frame()
	if !tt.HasText(pay.Title) || !tt.HasText("Waiting for you: tap") {
		t.Errorf("no payment card or waiting step in %q", tt.Texts())
	}

	// The person touches the mirror: the agent pauses and waits.
	d := ga.devView(pixel)
	m := ga.mirrorOf(pixel, false)
	m.shape.Set(picShape{w: 1080, h: 2400})
	tt.Frame()
	r, ok := tt.Find(locales.MirrorScreenLabel(d.Info.Name))
	if !ok {
		t.Fatalf("no mirror screen %q in %q", locales.MirrorScreenLabel(d.Info.Name), tt.Texts())
	}
	tt.ClickAt(mg.Point{X: r.X + 20, Y: r.Y + 20})
	// The agent then waits with phone_handoff, which the gateway ranks
	// above the person's control.
	ga.waitFor(t, "the agent to wait for the person", func() bool {
		return mg.Untrack(func() bool { _, ok := ga.handoffFor(pixel); return ok })
	})
	tt.Frame()
	// Handing back answers the handoff: Done, not Hand back.
	for _, want := range []string{"You're in control · Claude Code is paused · Hand the phone back when you're done", "Done", "Claude Code asks you to use the phone"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("Take over") || tt.HasText("Hand back") {
		t.Errorf("Take over or Hand back shows while a handoff waits for the person in control: %q", tt.Texts())
	}
	if _, ok := ga.need(isPayment); ok {
		t.Error("the payment approval is still open after the takeover")
	}

	// Done hands back at once; the agent looks again and asks again.
	press(t, tt, "Done")
	ga.waitFor(t, "the payment approval again", func() (ok bool) { pay, ok = ga.need(isPayment); return })
	settle(tt)
	press(t, tt, "Allow")
	if err := wait(t, done, "the agent"); err != nil {
		t.Fatalf("agent: %v", err)
	}
	ga.waitFor(t, "the task to finish", func() bool {
		ts := ga.tasks.Peek()
		return len(ts) > 0 && ts[len(ts)-1].State == gateway.TaskDone
	})
	if got := ga.devView(pixel).Status; got != gateway.DeviceIdle {
		t.Errorf("Pixel is %q after the task", got)
	}

	// Activity lists the task, with screenshots behind its steps.
	ga.page.Set(pageActivity)
	tt.Frame()
	ga.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ga.history.Peek()) > 0 })
	task := ga.history.Peek()[0]
	if task.Title != "Reorder last week's lunch" {
		t.Fatalf("Activity's first task is %q", task.Title)
	}
	press(t, tt, "Reorder last week's lunch")
	shots := 0
	for _, s := range task.Steps {
		if s.After != "" || s.Before != "" {
			shots++
		}
	}
	if shots == 0 {
		t.Fatalf("no step has a screenshot: %+v", task.Steps)
	}
	tt.Frame()
	ga.waitFor(t, "the thumbnails", func() bool {
		tt.Frame()
		for _, s := range task.Steps {
			id := nonEmpty(s.After, s.Before)
			if id == "" {
				continue
			}
			if e := ga.media.entries[id]; e != nil && e.now.Peek().pic != nil {
				return true
			}
		}
		return false
	})
	for _, want := range []string{"Reorder last week's lunch", "Watch replay"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in Activity: %q", want, tt.Texts())
		}
	}
	press(t, tt, "Watch replay")
	tt.Frame()
	if !tt.HasText("Step 1 of") {
		t.Errorf("no replay: %q", tt.Texts())
	}
}

// scopeRecorder is the gateway, with the calls that answer a first
// connection recorded in order, and an optional InstalledApps override for
// tests of the apps picker.
type scopeRecorder struct {
	*gateway.Gateway
	mu      sync.Mutex
	calls   []string
	appsFn  func(context.Context) []gateway.InstalledApp
	touches int
}

func (r *scopeRecorder) SetAgentScope(name string, scope gateway.Scope) {
	r.mu.Lock()
	r.calls = append(r.calls, "scope "+name+" "+scope.String())
	r.mu.Unlock()
	r.Gateway.SetAgentScope(name, scope)
}

func (r *scopeRecorder) Decide(id string, d gateway.Decision, note string) error {
	r.mu.Lock()
	r.calls = append(r.calls, "decide "+string(d))
	r.mu.Unlock()
	return r.Gateway.Decide(id, d, note)
}

func (r *scopeRecorder) InstalledApps(ctx context.Context) []gateway.InstalledApp {
	r.mu.Lock()
	fn := r.appsFn
	r.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return r.Gateway.InstalledApps(ctx)
}

func (r *scopeRecorder) Touch(deviceID string, a driver.TouchAction, p screen.Point) error {
	r.mu.Lock()
	r.touches++
	r.mu.Unlock()
	return r.Gateway.Touch(deviceID, a, p)
}

func (r *scopeRecorder) touchCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.touches
}

// pickerAppList is what the phones list in the tests of the list of apps
// under "Only the apps I choose": more than the list shows without a field
// to narrow it, an app with another name, and one a rule blocks.
func pickerAppList() []gateway.InstalledApp {
	var list []gateway.InstalledApp
	for _, name := range []string{"Calendar", "Chatter", "Clock", "Dinely", "Mail", "Maps", "Notes", "Tally", "Weather"} {
		list = append(list, gateway.InstalledApp{ID: "app." + strings.ToLower(name), Name: name})
	}
	list[1].Aliases = []string{"Talk"}
	list = append(list, gateway.InstalledApp{ID: "app.paywell", Name: "Paywell", Blocked: true})
	return list
}

// TestGatewayAgentScope approves a first connection with a narrower scope
// chosen in the card: the client sets the scope, then allows, so the
// gateway keeps the person's choice as the agent picks up the answer.
func TestGatewayAgentScope(t *testing.T) {
	ga := newGatewayApp(t, false)
	rec := &scopeRecorder{
		Gateway: ga.w.Gateway,
		appsFn:  func(context.Context) []gateway.InstalledApp { return nil },
	}
	ga.app.api = rec
	ga.agent(t, "Codex", pixel, (*demogw.Agent).ReorderLunch)
	var n gateway.NeedView
	ga.waitFor(t, "the New agent approval", func() (ok bool) { n, ok = ga.need(newAgentNeed); return })
	tt := newTester(t, ga.view, 1280, 820)
	tt.Advance(pastGuard)
	chooseOption(t, tt, locales.NeedsLetAgent("Codex"), locales.ScopeApps())
	ga.waitFor(t, "the typed apps field", func() bool { tt.Frame(); return tt.HasText(locales.SettingsSafetyAppsNoPhone()) })
	ga.agents.cardFor(n).scope.apps.Set("Dinely, Chatter")
	tt.Frame()
	if !tt.HasText("Only the apps I choose") {
		t.Fatalf("no scope picker: %q", tt.Texts())
	}
	press(t, tt, "Allow")
	ga.waitFor(t, "the agent to connect", func() bool {
		ts := ga.tasks.Peek()
		return len(ts) > 0 && ts[0].Agent == "Codex"
	})
	want := gateway.Scope{Mode: gateway.ScopeApps, Apps: []string{"Dinely", "Chatter"}}
	rec.mu.Lock()
	calls := strings.Join(rec.calls, "; ")
	rec.mu.Unlock()
	if calls != "scope Codex "+want.String()+"; decide allow_once" {
		t.Errorf("calls = %q", calls)
	}

	// Settings › Agents lists it with its scope. Until the gateway keeps a
	// scope set before the answer, the agent picking it up may replace
	// it, so it is set again here.
	ga.w.Gateway.SetAgentScope("Codex", want)
	ga.openSettings(secAgents)
	ga.waitFor(t, "the agent list", func() bool {
		tt.Frame()
		return ga.agents.gw.Peek().Loaded && tt.HasText("Can use Dinely and Chatter")
	})

	// Save takes no list without an app, as Approve on the card: the
	// editor stays open and the scope is what it was.
	press(t, tt, locales.SettingsAgentsChangeLabel("Codex"))
	ga.waitFor(t, "the editor's typed apps field", func() bool { tt.Frame(); return tt.HasText(locales.SettingsSafetyAppsNoPhone()) })
	typeIn(t, tt, locales.SettingsAgentsApps(), "")
	tt.Frame()
	_ = tt.Click(locales.SettingsSave())
	tt.Frame()
	if !tt.HasText(locales.SettingsSave()) {
		t.Fatal("Save took a list with no app")
	}
	typeIn(t, tt, locales.SettingsAgentsApps(), "Dinely")
	tt.Frame()
	press(t, tt, locales.SettingsSave())
	narrow := gateway.Scope{Mode: gateway.ScopeApps, Apps: []string{"Dinely"}}
	ga.waitFor(t, "the narrower scope", func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		return len(rec.calls) > 0 && rec.calls[len(rec.calls)-1] == "scope Codex "+narrow.String()
	})
}

// TestGatewayAgentAppsPicker answers a first connection with "Only the
// apps I choose": the card lists the phones' apps to tick, with those the
// agent named for its task ticked already, by name, by another name of the
// app and by id; a name that is no app on the phones is shown and not
// chosen, and an app a rule blocks cannot be ticked.
func TestGatewayAgentAppsPicker(t *testing.T) {
	ga := newGatewayApp(t, false)
	rec := &scopeRecorder{
		Gateway: ga.w.Gateway,
		appsFn:  func(context.Context) []gateway.InstalledApp { return pickerAppList() },
	}
	ga.app.api = rec
	n := firstConnection(t, ga, "Dinely", "Talk", "app.tally", "Lunchbox")
	if strings.Join(n.Apps, ",") != "Dinely,Talk,app.tally,Lunchbox" {
		t.Fatalf("the need names %q", n.Apps)
	}
	tt := newTester(t, ga.view, 1280, 1100) // the card whole in the dock under the thread
	if tt.HasText("Calendar") {
		t.Fatalf("apps listed under another choice: %q", tt.Texts())
	}
	chosen := func() string { return ga.agents.cardFor(n).scope.apps.Peek() }
	frames := func() { tt.Frame(); tt.Frame() }
	click := func(s string) {
		t.Helper()
		press(t, tt, s)
		frames()
	}
	tt.Advance(pastGuard)
	chooseOption(t, tt, locales.NeedsLetAgent("Codex"), locales.ScopeApps())
	ga.waitFor(t, "the apps list", func() bool { tt.Frame(); return tt.HasText("Calendar") })
	frames()
	if chosen() != "Dinely, Chatter, Tally" {
		t.Fatalf("the apps the agent named: chosen %q", chosen())
	}
	for _, s := range []string{"Asked for", "Lunchbox", "No app by this name", "Calendar", "3 apps chosen"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	click("Calendar")
	click("Tally")
	if chosen() != "Dinely, Chatter, Calendar" {
		t.Fatalf("after a tick and an untick: chosen %q", chosen())
	}

	// The count shows the apps chosen alone, and back.
	click("3 apps chosen")
	if tt.HasText("Notes") || tt.HasText("Lunchbox") || !tt.HasText("Calendar") || !tt.HasText("Show all apps") {
		t.Fatalf("the apps chosen alone: %q", tt.Texts())
	}
	click("Show all apps")
	if !tt.HasText("Notes") {
		t.Fatalf("every app again: %q", tt.Texts())
	}

	// The field narrows the list down; a blocked app is there, greyed.
	typeIn(t, tt, locales.SettingsAgentsAppsSearch(), "pay")
	frames()
	if tt.HasText("Dinely") || !tt.HasText("Paywell") || !tt.HasText("Blocked") {
		t.Fatalf("narrowed to pay: %q", tt.Texts())
	}
	_ = tt.Click("Paywell") // a disabled box takes no click
	frames()
	if chosen() != "Dinely, Chatter, Calendar" {
		t.Fatalf("a blocked app was ticked: chosen %q", chosen())
	}
	typeIn(t, tt, locales.SettingsAgentsAppsSearch(), "zzz")
	frames()
	if !tt.HasText("No app on your phones matches.") {
		t.Fatalf("nothing matches: %q", tt.Texts())
	}
	typeIn(t, tt, locales.SettingsAgentsAppsSearch(), "")
	frames()

	click("Allow")
	want := gateway.Scope{Mode: gateway.ScopeApps, Apps: []string{"Dinely", "Chatter", "Calendar"}}
	ga.waitFor(t, "the answer", func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		return strings.Join(rec.calls, "; ") == "scope Codex "+want.String()+"; decide allow_once"
	})
}

// TestGatewayAgentAppsWait checks that while the phones' apps are being
// read under "Only the apps I choose", the picker shows the wait message
// and not the field for typed names (which the list would replace a moment
// later), keeps what is chosen intact, and falls back to the typed field
// when no phone lists an app.
func TestGatewayAgentAppsWait(t *testing.T) {
	ga := newGatewayApp(t, false)
	release := make(chan struct{})
	var reply []gateway.InstalledApp
	var mu sync.Mutex
	rec := &scopeRecorder{
		Gateway: ga.w.Gateway,
		appsFn: func(ctx context.Context) []gateway.InstalledApp {
			ga.async.held(func() {
				select {
				case <-release:
				case <-ctx.Done():
				}
			})
			if ctx.Err() != nil {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			return reply
		},
	}
	ga.app.api = rec
	n := firstConnection(t, ga, "Dinely")
	tt := newTester(t, ga.view, 1280, 1100)
	frames := func() { tt.Frame(); tt.Frame() }

	tt.Advance(pastGuard)
	chooseOption(t, tt, locales.NeedsLetAgent("Codex"), locales.ScopeApps())
	frames()
	// The field for typed names and the list both go by the name Apps.
	const waitMsg, noPhone = "Looking for the apps on your phones…", "Connect a phone to pick from its apps"
	hasApps := func() bool { _, ok := tt.Find("Apps"); return ok }
	if hasApps() || !tt.HasText(waitMsg) {
		t.Fatalf("while the apps are read: %q", tt.Texts())
	}
	if got := ga.agents.cardFor(n).scope.apps.Peek(); got != "Dinely" {
		t.Fatalf("the wait changed what is chosen to %q", got)
	}

	// The answer: the list, with the app the agent named ticked.
	mu.Lock()
	reply = pickerAppList()
	mu.Unlock()
	close(release)
	ga.waitFor(t, "the apps list", func() bool { tt.Frame(); return tt.HasText("Calendar") })
	frames()
	if !hasApps() || !tt.HasText("Asked for") || !tt.HasText("Calendar") || tt.HasText(waitMsg) {
		t.Fatalf("after the apps were read: %q", tt.Texts())
	}

	// No phone lists an app: switching away and back reads again and shows the typed field.
	mu.Lock()
	reply = nil
	mu.Unlock()
	chooseOption(t, tt, locales.NeedsLetAgent("Codex"), locales.ScopeEverything())
	frames()
	tt.Advance(pastGuard)
	chooseOption(t, tt, locales.NeedsLetAgent("Codex"), locales.ScopeApps())
	ga.waitFor(t, "the typed fallback", func() bool { tt.Frame(); return tt.HasText(noPhone) })
	frames()
	if !hasApps() || !tt.HasText(noPhone) || tt.HasText("Asked for") {
		t.Fatalf("no field for typed names without a list: %q", tt.Texts())
	}
}

// A first-connection card left unanswered is denied, and an agent that
// asks again gets another: what the person chose on the first goes to it.
// A card the person answered is forgotten.
func TestGatewayAgentCardKeepsChoice(t *testing.T) {
	ga := newGatewayApp(t, false, func(o *demogw.Options) { o.ApprovalTimeout, o.NewAgentTimeout = time.Second, time.Second })
	rec := &scopeRecorder{
		Gateway: ga.w.Gateway,
		appsFn:  func(context.Context) []gateway.InstalledApp { return pickerAppList() },
	}
	ga.app.api = rec
	n := firstConnection(t, ga, "Dinely")
	tt := newTester(t, ga.view, 1280, 1100) // the card whole in the dock under the thread
	tt.Advance(pastGuard)
	chooseOption(t, tt, locales.NeedsLetAgent("Codex"), locales.ScopeApps())
	ga.waitFor(t, "the apps list", func() bool { tt.Frame(); return tt.HasText("Notes") })
	press(t, tt, "Notes")
	tt.Frame()
	if got := ga.agents.cardFor(n).scope.apps.Peek(); got != "Dinely, Notes" {
		t.Fatalf("chosen %q", got)
	}
	ga.waitFor(t, "the card to run out", func() bool { tt.Frame(); _, ok := ga.need(newAgentNeed); return !ok })

	again := firstConnection(t, ga, "Dinely")
	ga.waitFor(t, "the second card's apps", func() bool { tt.Frame(); return tt.HasText("2 apps chosen") })
	settle(tt)
	if _, kept := ga.agents.cards[n.ID]; again.ID == n.ID || kept {
		t.Fatalf("the first card %s is still held; the second is %s", n.ID, again.ID)
	}
	ch := ga.agents.cardFor(again).scope
	if ch.mode.Peek() != gateway.ScopeApps || ch.apps.Peek() != "Dinely, Notes" || !tt.HasText("2 apps chosen") {
		t.Fatalf("the second card: choice %q, chosen %q: %q", ch.mode.Peek(), ch.apps.Peek(), tt.Texts())
	}
	press(t, tt, "Deny")
	ga.waitFor(t, "the answer", func() bool { tt.Frame(); _, ok := ga.need(newAgentNeed); return !ok })

	third := firstConnection(t, ga, "Dinely")
	tt.Frame()
	if ga.agents.cardFor(third).scope.mode.Peek() != gateway.ScopeEverything || tt.HasText("Notes") {
		t.Fatalf("the card after a Deny: choice %q: %q", ga.agents.cardFor(third).scope.mode.Peek(), tt.Texts())
	}
}

// Settings › Agents › Change lists the apps of the agent's scope ticked. A
// name in it that is no app on the phones, typed before or of a phone that
// is not connected, stays chosen until it is unticked. While no phone lists
// its apps the names are typed, as before.
func TestSettingsAgentAppsPicker(t *testing.T) {
	ga := newGatewayApp(t, true)
	var mu sync.Mutex
	apps := pickerAppList()
	rec := &scopeRecorder{
		Gateway: ga.w.Gateway,
		appsFn: func(context.Context) []gateway.InstalledApp {
			mu.Lock()
			defer mu.Unlock()
			return apps
		},
	}
	ga.app.api = rec
	ga.w.Gateway.SetAgentScope("Codex", gateway.Scope{Mode: gateway.ScopeApps, Apps: []string{"Dinely", "Oldapp"}})
	ga.openSettings(secAgents)
	tt := newTester(t, ga.view, 1280, 1100)
	ga.waitFor(t, "the agent list", func() bool {
		tt.Frame()
		return ga.agents.gw.Peek().Loaded && tt.HasText("Can use Dinely and Oldapp")
	})
	last := func() string {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		if len(rec.calls) == 0 {
			return ""
		}
		return rec.calls[len(rec.calls)-1]
	}
	openEditor := func(waitFor string) {
		t.Helper()
		settle(tt) // a sheet closing still covers the button
		press(t, tt, locales.SettingsAgentsChangeLabel("Codex"))
		ga.waitFor(t, waitFor, func() bool { tt.Frame(); return tt.HasText(waitFor) })
		tt.Frame()
	}
	click := func(s string) {
		t.Helper()
		press(t, tt, s)
		tt.Frame()
	}
	openEditor("2 apps chosen")
	if !tt.HasText("No app by this name") || !tt.HasText("2 apps chosen") {
		t.Fatalf("the editor did not open with old app: %q", tt.Texts())
	}
	click("Calendar")
	click(locales.SettingsSave())
	ga.waitFor(t, "the scope with the old name kept", func() bool {
		tt.Frame()
		return last() == "scope Codex apps:Dinely,Oldapp,Calendar" && tt.HasText("Can use Dinely, Oldapp and Calendar")
	})
	// Opening the editor again starts fresh (empty search, not filtered to chosen only).
	openEditor("Notes")
	// Narrowing brings the unknown name into view so it can be unticked.
	typeIn(t, tt, locales.SettingsAgentsAppsSearch(), "old")
	tt.Frame()
	click("Oldapp")
	typeIn(t, tt, locales.SettingsAgentsAppsSearch(), "")
	tt.Frame()
	click(locales.SettingsSave())
	ga.waitFor(t, "the scope without the old name", func() bool { return last() == "scope Codex apps:Dinely,Calendar" })

	// No phone lists its apps: the names are typed.
	mu.Lock()
	apps = nil
	mu.Unlock()
	openEditor(locales.SettingsSafetyAppsNoPhone())
	if tt.HasText("apps chosen") || !tt.HasText(locales.SettingsSafetyAppsNoPhone()) {
		t.Fatalf("no phone lists apps: %q", tt.Texts())
	}
	typeIn(t, tt, locales.SettingsAgentsApps(), "Tally")
	tt.Frame()
	click(locales.SettingsSave())
	ga.waitFor(t, "the typed scope", func() bool { return last() == "scope Codex apps:Tally" })
}

// TestGatewayHandoff answers phone_handoff with Done and a note.
func TestGatewayHandoff(t *testing.T) {
	ga := newGatewayApp(t, true)
	done := ga.agent(t, "Claude Code", "fake-iphone-17", (*demogw.Agent).SignIn)
	ga.waitFor(t, "the handoff", func() bool {
		_, ok := ga.need(func(n gateway.NeedView) bool { return n.Kind == gateway.NeedHandoff })
		return ok
	})
	ga.selectPhone("fake-iphone-17")
	tt := newTester(t, ga.view, 1280, 820)
	for _, want := range []string{"Sign in to Dinely, please", "Claude Code asks you to use the phone", "Done"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	for _, not := range []string{"Take over", "Decline", "Add a note"} {
		if tt.HasText(not) {
			t.Errorf("%q shows while the agent waits for the person: %q", not, tt.Texts())
		}
	}
	// What the box holds goes with the card's Done.
	typeIn(t, tt, "Note for Claude Code", "Signed in as Kim")
	tt.Frame()
	press(t, tt, "Done")
	if err := wait(t, done, "the agent"); err != nil {
		t.Fatalf("agent: %v", err)
	}
	ga.waitFor(t, "the task to finish", func() bool {
		ts := ga.tasks.Peek()
		return len(ts) > 0 && ts[len(ts)-1].State == gateway.TaskDone
	})
	ts := ga.tasks.Peek()
	tk := ts[len(ts)-1]
	var handoff, sub string
	for i, s := range tk.Steps {
		if s.Tool == "phone_handoff" {
			handoff, sub, _ = stepDisplay(tk, i)
		}
	}
	if handoff != "You handed it back" || sub != "Asked: “Sign in to Dinely, please”" {
		t.Errorf("handoff step reads %q / %q", handoff, sub)
	}
}

// TestGatewayLockedHandoff shows a handoff on a locked phone as one card.
// Demo phones can be unlocked from the computer (driver.Unlocker), so
// without a saved PIN the card offers to save one.
func TestGatewayLockedHandoff(t *testing.T) {
	ga := newGatewayApp(t, true)
	ga.w.IPhone.SetLocked(true)
	ga.agent(t, "Claude Code", "fake-iphone-17", func(ag *demogw.Agent, ctx context.Context) error {
		if err := ag.Connect(ctx, "Check Dinely's saved address"); err != nil {
			return err
		}
		return ag.WaitForPerson(ctx, "Unlock the phone, please")
	})
	ga.waitFor(t, "the handoff", func() bool {
		_, ok := ga.need(func(n gateway.NeedView) bool { return n.Kind == gateway.NeedHandoff })
		return ok && ga.phone.unlocks.Peek()["fake-iphone-17"]
	})
	for _, n := range ga.needs.Peek() {
		if n.Kind == gateway.NeedUnlock {
			t.Errorf("a separate unlock card shows: %+v", n)
		}
	}
	ga.selectPhone("fake-iphone-17")
	tt := newTester(t, ga.view, 1280, 820)
	for _, want := range []string{"Unlock the phone, please",
		"The phone is locked. Save the phone's PIN to unlock it from this computer, or unlock it on the phone, then click Done.",
		"Save PIN…", "Done"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if label := locales.UnlockButton(); tt.HasText(label) {
		t.Errorf("an unlock button shows for a phone without a saved PIN: %q", tt.Texts())
	}
}

// TestGatewayStopAndStopAll stops one task, then every task.
func TestGatewayStopAndStopAll(t *testing.T) {
	ga := newGatewayApp(t, true)
	lunch := ga.agent(t, "Claude Code", pixel, (*demogw.Agent).ReorderLunch)
	ga.waitFor(t, "the task", func() bool {
		ts := ga.tasks.Peek()
		return len(ts) > 0 && running(ts[0].State)
	})
	ga.selectPhone(pixel)
	tt := newTester(t, ga.view, 1280, 820)
	press(t, tt, "Stop")
	if err := wait(t, lunch, "the stopped agent"); !errors.Is(err, demogw.ErrEnded) {
		t.Errorf("stopped agent returned %v", err)
	}
	ga.waitFor(t, "the stopped task", func() bool {
		ts := ga.tasks.Peek()
		return len(ts) > 0 && ts[0].State == gateway.TaskStopped
	})

	signIn := ga.agent(t, "Claude Code", "fake-iphone-17", (*demogw.Agent).SignIn)
	ga.waitFor(t, "the handoff", func() bool {
		_, ok := ga.need(func(n gateway.NeedView) bool { return n.Kind == gateway.NeedHandoff })
		return ok
	})
	tt.Frame()
	press(t, tt, "Stop all")
	if err := wait(t, signIn, "the agent after Stop all"); !errors.Is(err, demogw.ErrEnded) {
		t.Errorf("agent after Stop all returned %v", err)
	}
	ga.waitFor(t, "no needs", func() bool { return len(ga.needs.Peek()) == 0 })
}

// TestGatewayInControlWithoutTask hands back a phone the person kept after
// the agent left.
func TestGatewayInControlWithoutTask(t *testing.T) {
	ga := newGatewayApp(t, true)
	ga.waitFor(t, "the phones", func() bool { return ga.devView(pixel).Status == gateway.DeviceIdle })
	if err := ga.w.Gateway.TakeOver(pixel); err != nil {
		t.Fatal(err)
	}
	ga.waitFor(t, "control", func() bool { return ga.devView(pixel).Status == gateway.DeviceInControl })
	ga.selectPhone(pixel)
	tt := newTester(t, ga.view, 1280, 820)
	if !tt.HasText("You're in control") || tt.HasText("is paused") {
		t.Errorf("banner reads %q", tt.Texts())
	}
	press(t, tt, "Hand back")
	ga.waitFor(t, "the phone to be idle", func() bool { return ga.devView(pixel).Status == gateway.DeviceIdle })
}

// TestGatewayInControlAfterTheAgentLeft: the person took over during a
// task and the agent ended it. The phone stays theirs, "You're in control"
// with no task, and both its page and All phones offer Hand back.
func TestGatewayInControlAfterTheAgentLeft(t *testing.T) {
	ga := newGatewayApp(t, true)
	ga.waitFor(t, "the phones", func() bool { return ga.devView(pixel).Status == gateway.DeviceIdle })
	tookOver := make(chan struct{})
	done := ga.agent(t, "Claude Code", pixel, func(ag *demogw.Agent, ctx context.Context) error {
		if err := ag.Connect(ctx, "Look at the home screen"); err != nil {
			return err
		}
		<-tookOver
		ag.Release(ctx, "done", "The person took the phone.")
		return nil
	})
	ga.waitFor(t, "the task", func() bool { return ga.devView(pixel).Status == gateway.DeviceWorking })
	ga.takeOver(pixel)
	ga.waitFor(t, "control", func() bool { return ga.devView(pixel).Status == gateway.DeviceInControl })
	close(tookOver)
	if err := wait(t, done, "the agent"); err != nil {
		t.Fatal(err)
	}
	ga.waitFor(t, "the task to end", func() bool { tk := taskOf(ga.tasks.Peek(), pixel); return tk != nil && !running(tk.State) })
	if d := ga.devView(pixel); d.Status != gateway.DeviceInControl || d.TaskID != "" {
		t.Fatalf("after the agent left, the Pixel is %q with task %q", d.Status, d.TaskID)
	}

	ga.selectPhone(pixel)
	tt := newTester(t, ga.view, 1280, 820)
	if !tt.HasText("You're in control") || tt.HasText("is paused") || tt.HasText("Tell Claude Code") {
		t.Errorf("banner reads %q", tt.Texts())
	}
	ga.sel.Set(allPhones)
	tt.Frame()
	if !tt.HasText("You're in control") || !tt.HasText("Hand back") {
		t.Errorf("All phones: %q", tt.Texts())
	}
	ga.selectPhone(pixel)
	tt.Frame()
	press(t, tt, "Hand back")
	ga.waitFor(t, "the phone to be idle", func() bool { return ga.devView(pixel).Status == gateway.DeviceIdle })
}

// TestGatewayScreenshots renders the flows above in light and dark into
// $AUTOMAN_SCREENSHOTS, for the notes. Tests have no video, so the mirrors
// show still screenshots of the demo phones.
func TestGatewayScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	ga := newGatewayApp(t, false)
	stills := func() {
		for _, dev := range []*demo.Device{ga.w.Pixel, ga.w.IPhone} {
			img, err := dev.Screenshot(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			b := img.Bounds()
			m := ga.mirrorOf(dev.Info().ID, false)
			m.state.Set(mirrorPlaying)
			m.bitmap = mg.NewBitmap(img)
			m.shape.Set(picShape{w: b.Dx(), h: b.Dy()})
			m.pic.Set(true)
		}
	}
	shoot := func(view func(), w, h int, name string, prep func(*mg.Tester)) {
		t.Helper()
		for _, dark := range []bool{false, true} {
			stills()
			tt := newTester(t, view, float32(w), float32(h))
			tt.SetScale(2)
			tt.SetDark(dark)
			tt.Frame()
			stills()
			if prep != nil {
				prep(tt)
			}
			settle(tt)
			file := name + "-light.png"
			if dark {
				file = name + "-dark.png"
			}
			f, err := os.Create(filepath.Join(dir, file))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
	ga.agent(t, "Claude Code", pixel, (*demogw.Agent).ReorderLunch)
	var n gateway.NeedView
	ga.waitFor(t, "the New agent approval", func() (ok bool) { n, ok = ga.need(newAgentNeed); return })
	ga.selectPhone(pixel)
	shoot(ga.view, 1280, 820, "gateway-new-agent", nil)
	ga.openSettings(secAgents)
	shoot(ga.view, 1280, 820, "settings-agent-request", nil)
	ga.page.Set(pagePhones)
	ga.approveAgent(n, gateway.Scope{Mode: gateway.ScopeEverything}, "")

	ga.waitFor(t, "the payment approval", func() bool { _, ok := ga.need(isPayment); return ok })
	shoot(ga.view, 1280, 820, "gateway-payment", nil)

	ga.agent(t, "Claude Code", "fake-iphone-17", (*demogw.Agent).SignIn)
	ga.waitFor(t, "the handoff", func() bool {
		return mg.Untrack(func() bool { _, ok := ga.handoffFor("fake-iphone-17"); return ok })
	})
	ga.selectPhone("fake-iphone-17")
	shoot(ga.view, 1280, 820, "handoff", nil)
	ga.front.Set(false)
	for i, x := range panelNeeds(ga.needs.Peek()) {
		if x.Kind == gateway.NeedHandoff {
			ga.float.at.Set(i)
		}
	}
	shoot(ga.panelView, panelW, 420, "handoff-panel", nil)

	pay, _ := ga.need(isPayment)
	ga.decide(pay, gateway.AllowOnce, "")
	var ho gateway.NeedView
	mg.Untrack(func() bool {
		ho, _ = ga.handoffFor("fake-iphone-17")
		return true
	})
	ga.decide(ho, gateway.AllowOnce, "")
	ga.waitFor(t, "both tasks to finish", func() bool {
		done := 0
		for _, tk := range ga.tasks.Peek() {
			if tk.State == gateway.TaskDone {
				done++
			}
		}
		return done == 2
	})
	ga.openSettings(secAgents)
	tt := newTester(t, ga.view, 1280, 820)
	ga.waitFor(t, "the agent list", func() bool {
		tt.Frame()
		gw := ga.agents.gw.Peek()
		return gw.Loaded && len(gw.List) > 0 && gw.List[0].Approved
	})
	shoot(ga.view, 1280, 820, "settings-agents", func(tt *mg.Tester) {
		_ = tt.Click(locales.SettingsAgentsChangeLabel("Claude Code"))
		tt.Frame()
	})

	ga.page.Set(pageActivity)
	ga.waitFor(t, "Activity", func() bool { tt.Frame(); return tt.HasText("Reorder last week's lunch") })
	var lunch gateway.TaskView
	for _, tk := range ga.history.Peek() {
		if tk.Title == "Reorder last week's lunch" {
			lunch = tk
		}
	}
	press(t, tt, "Reorder last week's lunch")
	ga.waitFor(t, "the screenshots", func() bool {
		tt.Frame()
		for _, s := range lunch.Steps {
			id := nonEmpty(s.After, s.Before)
			if id == "" {
				continue
			}
			if e := ga.media.entries[id]; e == nil || e.now.Peek().pic == nil {
				return false
			}
		}
		return true
	})
	shoot(ga.view, 1280, 820, "activity-shots", func(tt *mg.Tester) {
		_ = tt.Click("Reorder last week's lunch")
		tt.Frame()
	})
}

// newMirrorApp opens the demo's Pixel on the Phone screen, with the demo's
// video or none.
func newMirrorApp(t *testing.T, withVideo bool) (*gwApp, *scopeRecorder, *mg.Tester) {
	t.Helper()
	if withVideo {
		if _, err := exec.LookPath("ffmpeg"); err != nil {
			t.Skip("needs the ffmpeg command")
		}
		if err := video.Load(); err != nil {
			t.Skip(err)
		}
	}
	w, err := demogw.New(demogw.Options{DataDir: t.TempDir(), Video: withVideo, TrustNewAgents: true})
	if err != nil {
		t.Fatal(err)
	}
	rec := &scopeRecorder{Gateway: w.Gateway}
	ga := &gwApp{t: t, w: w}
	ga.app = newApp(rec, Options{NoTray: true, Shortcut: "-"})
	testHooks(t, ga.app)
	ga.app.postHook = ga.posted.add
	t.Cleanup(func() {
		for _, m := range ga.phone.mirrors {
			m.close()
		}
		ga.app.end()
		w.Gateway.Close()
	})
	ga.waitFor(t, "the phones", func() bool { return ga.devView(pixel).Status == gateway.DeviceIdle })
	ga.selectPhone(pixel)
	return ga, rec, newTester(t, ga.view, 1280, 820)
}

// TestMirrorFirstPicture checks that the first picture clears "Connecting…"
// once the player's posted take updates m.pic, even on a still phone that
// sends nothing else.
func TestMirrorFirstPicture(t *testing.T) {
	ga, _, tt := newMirrorApp(t, true)
	ga.waitFor(t, "the stream", func() bool {
		tt.Frame()
		m := ga.phone.mirrors[pixel]
		return m != nil && m.state.Peek() == mirrorPlaying
	})
	m := ga.phone.mirrors[pixel]
	if !m.pic.Peek() && !tt.HasText("Connecting…") {
		t.Fatalf("no Connecting before the first picture: %q", tt.Texts())
	}
	ga.waitFor(t, "the first picture", func() bool {
		tt.Frame()
		return m.bitmap != nil && m.pic.Peek()
	})
	tt.Frame()
	if tt.HasText("Connecting…") {
		t.Errorf("Connecting… over the live picture: %q", tt.Texts())
	}
}

// TestMirrorHeldBackBanner checks that the banner's buttons take their
// clicks, a click on its words goes to the phone, a closed banner stays
// closed, and the header's picture source menu offers the live video again.
func TestMirrorHeldBackBanner(t *testing.T) {
	ga, rec, tt := newMirrorApp(t, true)
	ga.waitFor(t, "the stream", func() bool {
		tt.Frame()
		m := ga.phone.mirrors[pixel]
		return m != nil && m.state.Peek() == mirrorPlaying
	})
	m := ga.phone.mirrors[pixel]
	ga.waitFor(t, "the first picture", func() bool {
		tt.Frame()
		return m.bitmap != nil && m.pic.Peek()
	})
	m.degraded.Set(driver.DegradedVideoHeldBack)
	tt.Frame()
	tt.Frame()
	shot := func(name string) {
		dir := os.Getenv("AUTOMAN_SCREENSHOTS")
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	shot("held-back-banner")

	r, ok := tt.Find(locales.MirrorVideoHeldBack())
	if !ok {
		t.Fatalf("no banner: %q", tt.Texts())
	}
	before := rec.touchCount()
	tt.ClickAt(mg.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	ga.waitFor(t, "the touch through the banner", func() bool { return rec.touchCount() > before })

	before = rec.touchCount()
	press(t, tt, locales.MirrorHeldBackClose())
	tt.Frame()
	ga.sync()
	if tt.HasText(locales.MirrorVideoHeldBack()) || rec.touchCount() != before {
		t.Fatalf("closing the banner: still there %v, touches %d->%d", tt.HasText(locales.MirrorVideoHeldBack()), before, rec.touchCount())
	}
	if tt.HasText(locales.PhoneStreaming()) {
		t.Error("the header says the phone streams its screen while it shows screenshots")
	}
	press(t, tt, locales.PhonePictureScreenshots())
	tt.Frame()
	if !tt.HasText(locales.PhonePictureRecheck()) {
		t.Fatalf("no picture source menu: %q", tt.Texts())
	}
	shot("held-back-source-menu")
	press(t, tt, locales.PhonePictureRecheck())
	tt.Frame()
	if !m.rechecking.Peek() {
		t.Error("Try the live video again did not try it")
	}
	ga.waitFor(t, "the try", func() bool { return !m.rechecking.Peek() })
	tt.Frame()
	if !m.stillHeld.Peek() || !tt.HasText(locales.PhonePictureStillHeld()) {
		t.Errorf("after a try that did not bring the video back: %q", tt.Texts())
	}
	// Close the picture source popover before checking the banner again.
	tt.Key(0, mg.KeyEscape)
	tt.Frame()

	m.degraded.Set(driver.DegradedUSBCaptureFailed)
	tt.Frame()
	if !tt.HasText(locales.MirrorUSBCaptureDidNotStart()) {
		t.Error("a closed banner did not come back for a failure after")
	}
	if runtime.GOOS != "darwin" {
		return
	}
	m.degraded.Set(driver.DegradedVideoHeldBack)
	m.bannerShut.Set("")
	tt.Frame()
	before = rec.touchCount()
	press(t, tt, locales.MirrorUSBCaptureStart())
	tt.Frame()
	if !m.usbBusy.Peek() && m.usbErr.Peek() == "" {
		t.Error("the button did not turn USB screen capture on")
	}
	ga.sync()
	if rec.touchCount() != before {
		t.Error("the button's click reached the phone")
	}
}

// TestMirrorRetryKeepsError checks that trying a failed stream again keeps
// showing why it failed: a phone without a picture used to flip to the
// Connecting spinner every few seconds.
func TestMirrorRetryKeepsError(t *testing.T) {
	ga, _, tt := newMirrorApp(t, false) // no video: Stream fails
	ga.waitFor(t, "the failure", func() bool {
		tt.Frame()
		m := ga.phone.mirrors[pixel]
		return m != nil && m.state.Peek() == mirrorFailed && !m.opening
	})
	if !tt.HasText("This phone has no live picture.") {
		t.Fatalf("no reason shown: %q", tt.Texts())
	}
	m := ga.phone.mirrors[pixel]
	m.retry = time.Now().Add(-time.Second)
	m.reconcile() // the retry is due: opens the stream again
	if !m.opening {
		t.Fatal("the stream was not tried again")
	}
	if m.state.Peek() != mirrorFailed || tt.HasText("Connecting…") {
		t.Errorf("while trying again: state %v, texts %q", m.state.Peek(), tt.Texts())
	}
	tt.Frame()
	ga.waitFor(t, "the second failure", func() bool { return !m.opening })
	tt.Frame()
	if !tt.HasText("This phone has no live picture.") || tt.HasText("Connecting…") {
		t.Errorf("after trying again: %q", tt.Texts())
	}
}

// TestGatewayRound3 runs the round-three controls against the real
// gateway on the demo phones: the controls follow the phones' features,
// Activity offers the task's recording or its replay, Export all writes the
// gateway's report, and pairing over Wi-Fi says why it is unavailable (the
// demo has no Pairer).
func TestGatewayRound3(t *testing.T) {
	ga := newGatewayApp(t, true)
	var revealed []string
	ga.reveal = func(p string) { revealed = append(revealed, p) }
	ga.applySettings() // the stubs take them without complaint
	done := ga.agent(t, "Claude Code", pixel, func(ag *demogw.Agent, ctx context.Context) error {
		if err := ag.Connect(ctx, "Look at the home screen"); err != nil {
			return err
		}
		if err := ag.Observe(ctx); err != nil {
			return err
		}
		ag.Release(ctx, "done", "Looked at the home screen.")
		return nil
	})
	if err := wait(t, done, "the agent"); err != nil {
		t.Fatal(err)
	}
	ga.waitFor(t, "the phones", func() bool { return ga.devView(pixel).Status == gateway.DeviceIdle })
	if f := ga.devView(pixel).Features; f != (gateway.Features{Unlock: true, Background: true, Files: true, Pinch: true, Rotate: true}) {
		t.Errorf("the demo Pixel has features %+v", f)
	}
	ga.selectPhone(pixel)
	tt := newTester(t, ga.view, 1280, 820)
	tt.Frame()
	if tt.HasText("Install Automan on the phone") {
		t.Errorf("a companion card for a phone without one: %q", tt.Texts())
	}

	ga.openPhoneSettings(pixel, tabUnlock)
	tt.Frame()
	if !tt.HasText("Unlock from this computer") {
		t.Errorf("Settings › Phones lacks controls the phone has: %q", tt.Texts())
	}
	ga.phonePage.Set(int(tabPhoneTasks))
	tt.Frame()
	if !tt.HasText("Work in the background") {
		t.Errorf("Settings › Phones lacks controls the phone has: %q", tt.Texts())
	}

	ga.page.Set(pageActivity)
	ga.waitFor(t, "the task in Activity", func() bool { tt.Frame(); return len(ga.history.Peek()) > 0 })
	press(t, tt, "Look at the home screen")
	ga.waitFor(t, "the recording or replay button", func() bool {
		tt.Frame()
		return tt.HasText("Watch replay") || tt.HasText("Watch recording")
	})
	press(t, tt, "Export all")
	ga.waitFor(t, "the export", func() bool { return len(revealed) == 1 })
	if filepath.Ext(revealed[0]) != ".html" {
		t.Errorf("exported %v", revealed)
	}
	data, err := os.ReadFile(revealed[0])
	if err != nil || !strings.Contains(string(data), "Look at the home screen") {
		t.Errorf("the client's report: %v\n%s", err, data)
	}

	ga.addPhone(addQR, "")
	ga.waitFor(t, "the pairing to fail", func() bool {
		tt.Frame()
		return tt.HasText("can't pair phones over Wi-Fi")
	})
}
