package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Words typed for one phone stay with it: another phone's box neither shows
// nor sends them.
func TestDraftsPerPhone(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	saveTestKey(t, ta, providers.Anthropic)
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	ta.waitFor(t, "the phones", func() bool { return len(ta.devices.Peek()) == 3 })
	if err := ta.api.StopAll(); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the demo tasks to stop", func() bool {
		for _, tk := range ta.tasks.Peek() {
			if running(tk.State) {
				return false
			}
		}
		return true
	})
	var online []string
	for _, d := range ta.devices.Peek() {
		if d.Status != gateway.DeviceOffline {
			online = append(online, d.Info.ID)
		}
	}
	a, b := online[0], online[1]
	tt := newTester(t, ta.view, 1280, 820)
	typeTask := func(phone, task string) {
		t.Helper()
		ta.selectPhone(phone)
		frameUntil(t, ta, tt, "Start")
		if err := tt.Click("Task for Automan"); err != nil {
			t.Fatal(err)
		}
		tt.Type(task)
		tt.Frame()
	}
	typeTask(a, "Open Clock")
	typeTask(b, "Open Maps")
	if ta.draftOf(newDraft(b)).text.Peek() != "Open Maps" {
		t.Errorf("phone b's box holds %q", ta.draftOf(newDraft(b)).text.Peek())
	}
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	if len(fp.started) != 1 || fp.started[0].device != b || fp.started[0].task != "Open Maps" {
		t.Fatalf("started %+v", fp.started)
	}
	ta.selectPhone(a)
	frameUntil(t, ta, tt, "Start")
	if got := ta.draftOf(newDraft(a)).text.Peek(); got != "Open Clock" {
		t.Errorf("phone a's box holds %q", got)
	}
}
