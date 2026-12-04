package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/internal/harness"
)

func TestChooseMode(t *testing.T) {
	ready := composerIn{Pilot: true, Model: true, KeyKnown: true, Key: true}
	with := func(f func(*composerIn)) composerIn { in := ready; f(&in); return in }
	for _, tc := range []struct {
		name string
		in   composerIn
		want composerMode
	}{
		{"off", composerIn{}, modeNone},
		{"new", ready, modeNew},
		{"no model", with(func(in *composerIn) { in.Model, in.Key = false, false }), modeSetupModel},
		{"no key", with(func(in *composerIn) { in.Key = false }), modeSetupKey},
		{"keychain not yet", with(func(in *composerIn) { in.KeyKnown, in.Key = false, false }), modeNone},
		{"busy", with(func(in *composerIn) { in.Busy = true }), modeBlocked},
		{"running", with(func(in *composerIn) { in.Thread, in.Running = true, true }), modeSteer},
		{"running without a key", with(func(in *composerIn) { in.Thread, in.Running, in.Key, in.Model = true, true, false, false }), modeSteer},
		{"ended", with(func(in *composerIn) { in.Thread, in.Continuable = true, true }), modeContinue},
		{"ended on a busy phone", with(func(in *composerIn) { in.Thread, in.Continuable, in.Busy = true, true, true }), modeBlocked},
		{"cannot go on", with(func(in *composerIn) { in.Thread = true }), modeNewOnly},
		{"off while running", composerIn{Thread: true, Running: true}, modeNone},
	} {
		if got := chooseMode(tc.in); got != tc.want {
			t.Errorf("%s: mode %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestDraftsStayWithTheirConversation: words typed for one conversation
// never show in another's box, nor in a new conversation's.
func TestDraftsStayWithTheirConversation(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	field := func(name string) string {
		t.Helper()
		x, ok := tt.AccessByRole(mg.RoleTextField, name)
		if !ok {
			t.Fatalf("no %q in %q", name, tt.Texts())
		}
		return x.Value
	}
	typeIn := func(name, text string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Type(text)
		tt.Frame()
	}
	a, err := fp.Start(ta.pilotConfig(), harness.Request{Device: id, Task: "Open Clock"})
	if err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	typeIn("Message for Automan", "for Clock")

	// Words typed while it ran wait for Continue once it ended.
	fp.Stop(id)
	frameUntil(t, ta, tt, "Next message for Automan")
	if v := field("Next message for Automan"); v != "for Clock" {
		t.Errorf("once Open Clock ended, the box holds %q", v)
	}

	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if v := field("Task for Automan"); v != "" {
		t.Errorf("the new conversation's box holds %q", v)
	}
	typeIn("Task for Automan", "a new task")

	ta.pickThread(id, threadRef{Conv: a})
	frameUntil(t, ta, tt, "Next message for Automan")
	if v := field("Next message for Automan"); v != "for Clock" {
		t.Errorf("back on Open Clock, the box holds %q", v)
	}

	if _, err := fp.Start(ta.pilotConfig(), harness.Request{Device: id, Task: "Open Maps"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Open Maps")
	if v := field("Message for Automan"); v != "" {
		t.Errorf("another conversation's box holds %q", v)
	}
	fp.Stop(id)
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if v := field("Task for Automan"); v != "a new task" {
		t.Errorf("the new conversation's box holds %q, not what was typed for it", v)
	}
}
