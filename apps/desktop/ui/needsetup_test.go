package ui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/demogw"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// stepsProvider lists the phones a test sets, as their driver would while
// they wait for a step, and opens none.
type stepsProvider struct {
	platform driver.Platform
	mu       sync.Mutex
	infos    []driver.Info
}

func (p *stepsProvider) Platform() driver.Platform { return p.platform }

func (p *stepsProvider) List(context.Context) ([]driver.Info, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.infos), nil
}

func (p *stepsProvider) Open(context.Context, string) (driver.Device, error) {
	return nil, driver.ErrOffline
}

// list lists infos from the next discovery on; none unplugs every phone.
func (p *stepsProvider) list(infos ...driver.Info) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.infos = infos
}

// newStepsApp is the client on the real gateway, with phones from ps.
func newStepsApp(t *testing.T, ps ...driver.Provider) *gwApp {
	t.Helper()
	return newStepsAppIn(t, "", ps...)
}

// newStepsAppIn is newStepsApp on a gateway that keeps its data in dir,
// "" for none.
func newStepsAppIn(t *testing.T, dir string, ps ...driver.Provider) *gwApp {
	t.Helper()
	g, err := gateway.New(gateway.Options{Providers: ps, Policy: policy.Default(), DataDir: dir, TrustNewAgents: true,
		DiscoverEvery: 20 * time.Millisecond, NoScreenshots: true})
	if err != nil {
		t.Fatal(err)
	}
	ga := &gwApp{w: &demogw.World{Gateway: g}}
	ga.app = newApp(g, Options{NoTray: true, Shortcut: "-"})
	testHooks(t, ga.app)
	ga.app.videoErr = errors.New("no video in tests")
	ga.app.postHook = func(fn func()) {
		ga.mu.Lock()
		ga.q = append(ga.q, fn)
		ga.mu.Unlock()
	}
	t.Cleanup(func() {
		ga.app.end()
		g.Close()
	})
	return ga
}

// hasElement reports whether the frame has an element showing or labeled s
// exactly, such as a button.
func hasElement(tt *mg.Tester, s string) bool {
	_, ok := tt.Find(s)
	return ok
}

// TestFlyoutPhonesThatNeedSetup: on the real gateway, phones their drivers
// list as waiting for a step show as needing setup in the sidebar and in
// the menu bar flyout (a click selects the phone), in each language.
// (The Phone screen's page and All phones tiles stay in needsetup_pending_test.go
// until S1 moves phone.go/wall.go.)
func TestFlyoutPhonesThatNeedSetup(t *testing.T) {
	droid, ios := &stepsProvider{platform: driver.Android}, &stepsProvider{platform: driver.IOS}
	pixel := driver.Info{ID: "px-8a", Platform: driver.Android, Name: "Pixel 8a", Model: "Pixel 8a", OSVersion: "16",
		Connection: "usb", Backend: "scrcpy", State: driver.StateUnauthorized,
		Detail: "Unlock the phone and allow USB debugging for this computer."}
	iphone := driver.Info{ID: "00008140-0016", Platform: driver.IOS, Name: "iPhone 16", Model: "iPhone 16", OSVersion: "27.1",
		Connection: "usb", Backend: "coredevice", State: driver.StateUnauthorized, Setup: driver.SetupTrust,
		Detail: "Unlock the iPhone and tap Trust on the \"Trust This Computer?\" prompt, then enter its passcode."}
	droid.list(pixel)
	ios.list(iphone)
	ga := newStepsApp(t, droid, ios)
	is := func(id string, st gateway.DeviceStatus) bool {
		d := ga.device(id)
		return d != nil && d.Status == st
	}
	ga.waitFor(t, "both phones", func() bool {
		return is(pixel.ID, gateway.DeviceNeedsSetup) && is(iphone.ID, gateway.DeviceNeedsSetup)
	})

	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		tt := newTester(t, ga.view, 1280, 820)
		inLanguage(t, lang, tt)
		settle(tt)
		status := locales.GwStatusNeedsSetup()
		for _, d := range []driver.Info{pixel, iphone} {
			if _, ok := tt.Find(locales.SidebarPhoneRow(d.Name, status)); !ok {
				t.Errorf("%s: the sidebar does not say %s needs setup: %q", lang, d.Name, tt.Texts())
			}
		}

		// The menu bar flyout: a click on a phone shows its page.
		ft := newTester(t, ga.flyoutView, flyoutW, 500)
		inLanguage(t, lang, ft)
		settle(ft)
		for _, d := range []driver.Info{pixel, iphone} {
			if _, ok := ft.Find(locales.FlyoutPhoneLabel(d.Name, status)); !ok {
				t.Errorf("%s: the flyout does not say %s needs setup: %q", lang, d.Name, ft.Texts())
			}
		}
		press(t, ft, locales.FlyoutPhoneLabel(pixel.Name, status))
		if ga.sel.Peek() != pixel.ID || ga.page.Peek() != pagePhones {
			t.Errorf("%s: the flyout's Pixel 8a selected %q on page %v", lang, ga.sel.Peek(), ga.page.Peek())
		}
	}

	// Unplugged while they wait: offline, without the step.
	droid.list()
	ios.list()
	ga.waitFor(t, "both phones offline", func() bool {
		return is(pixel.ID, gateway.DeviceOffline) && is(iphone.ID, gateway.DeviceOffline)
	})
	inLanguage(t, "en")
	tt := newTester(t, ga.view, 1280, 820)
	settle(tt)
	for _, d := range []driver.Info{pixel, iphone} {
		if _, ok := tt.Find(locales.SidebarPhoneRow(d.Name, locales.GwStatusOffline())); !ok || tt.HasText(locales.GwStatusNeedsSetup()) {
			t.Errorf("the sidebar for the unplugged %s: %q", d.Name, tt.Texts())
		}
	}
}

// TestAgentWaitsForSetupStep: on the real gateway, an agent connects to a
// phone that waits for a step and asks the person to do it. Its task card
// says the phone needs setup, without Take over; the handoff card says the
// agent goes on once the phone is ready, with Done but no Take over. Done
// before the step tells the agent the phone still waits.
func TestAgentWaitsForSetupStep(t *testing.T) {
	droid := &stepsProvider{platform: driver.Android}
	pixel := driver.Info{ID: "px-8a", Platform: driver.Android, Name: "Pixel 8a", Model: "Pixel 8a", OSVersion: "16",
		Connection: "usb", Backend: "scrcpy", State: driver.StateUnauthorized,
		Detail: "Unlock the phone and allow USB debugging for this computer."}
	droid.list(pixel)
	ga := newStepsApp(t, droid)
	ga.waitFor(t, "the phone", func() bool {
		d := ga.device(pixel.ID)
		return d != nil && d.Status == gateway.DeviceNeedsSetup
	})
	ctx := context.Background()
	s := ga.w.Gateway.OpenSession(gateway.AgentInfo{Name: "Claude Code"})
	defer s.Close()
	if res := s.Connect(ctx, gateway.ConnectRequest{Call: gateway.Call{Device: pixel.ID}, Task: "Reorder lunch"}); res.Status != gateway.StatusNeedsSetup {
		t.Fatalf("connecting: %+v", res)
	}
	ga.waitFor(t, "the task", func() bool { return taskOf(ga.tasks.Peek(), pixel.ID) != nil })
	ga.selectPhone(pixel.ID)
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		tt := newTester(t, ga.view, 1280, 820)
		inLanguage(t, lang, tt)
		settle(tt)
		if !tt.HasText(locales.TasksStatusNeedsSetup()) || !tt.HasText(locales.TasksStop()) || hasElement(tt, locales.PhoneTakeOver()) ||
			tt.HasText(locales.TasksStatusWorking()) {
			t.Errorf("%s: the task card: %q", lang, tt.Texts())
		}
	}

	done := make(chan *gateway.Result, 1)
	go func() {
		done <- s.Handoff(ctx, gateway.HandoffRequest{Reason: "Allow USB debugging on the Pixel"})
	}()
	ga.waitFor(t, "the handoff", func() bool { return len(ga.needs.Peek()) > 0 })
	var tt *mg.Tester
	for _, lang := range append(testLanguages()[1:], "en") {
		inLanguage(t, lang)
		tt = newTester(t, ga.view, 1280, 820)
		inLanguage(t, lang, tt)
		settle(tt)
		if !tt.HasText(locales.NeedsHandoffSetup("Claude Code")) || !hasElement(tt, locales.NeedsDone()) || hasElement(tt, locales.PhoneTakeOver()) {
			t.Errorf("%s: the handoff card: %q", lang, tt.Texts())
		}
	}
	press(t, tt, locales.NeedsDone())
	ga.sync()
	select {
	case r := <-done:
		if r.Status != gateway.StatusNeedsSetup || !strings.Contains(r.Message, "still waits") {
			t.Errorf("Done before the step: %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Done did not answer the handoff")
	}
}

// TestPasscodeStepCard shows the card Automan opens by itself while a task
// waits for the person to enter an iPhone's passcode for the helper: in
// the person's language, without buttons, outside the floating panel, in
// All phones' panel, and hidden behind the agent's own handoff for that
// phone.
func TestPasscodeStepCard(t *testing.T) {
	step := gateway.NeedView{ID: "setup:iphone", Kind: gateway.NeedSetup, DeviceID: "iphone", DeviceName: "iPhone 13 mini",
		Agent: "Claude Code", Title: "Enter the passcode on iPhone 13 mini",
		Detail:  "iOS asks for it on the phone before Automan on the iPhone can control it, and stops asking after a while. Claude Code is waiting · Bookkeeping",
		Created: time.Now()}
	ta := shotApp(t, gateway.DeviceNeedsSetup, step)
	if got := panelNeeds(ta.needs.Peek()); len(got) != 0 {
		t.Errorf("the floating panel shows the step: %+v", got)
	}
	ta.sel.Set(allPhones)
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		tt := needCardTester(t, ta, step)
		inLanguage(t, lang, tt)
		settle(tt)
		if !tt.HasText(locales.GwSetupPasscodeTitle("iPhone 13 mini")) || !tt.HasText(locales.GwSetupPasscodeDetail("Claude Code", "Bookkeeping")) {
			t.Errorf("%s: the card lacks its words: %q", lang, tt.Texts())
		}
		if _, ok := tt.Find(locales.NeedsAllow()); ok {
			t.Errorf("%s: the step card has Allow", lang)
		}
	}
	inLanguage(t, "en")
	handoff := gateway.NeedView{ID: "h-1", Kind: gateway.NeedHandoff, DeviceID: "iphone", DeviceName: "iPhone 13 mini",
		Title: "Please enter your passcode on the iPhone", Created: time.Now()}
	ta.show(step, handoff)
	if got := ta.needs.Peek(); len(got) != 1 || got[0].ID != "h-1" {
		t.Errorf("needs with the agent's handoff: %+v", got)
	}
}
