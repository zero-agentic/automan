package ui

import (
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// A new conversation's mode is the draft's: it follows the default until
// chosen, starts in the choice and leaves the default alone. In a
// conversation a choice is the conversation's, and Follow the default
// drops it. An agent's read-only task has no mode to choose.
func TestComposerMode(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	mode := func() string {
		t.Helper()
		tt.Frame()
		b, ok := tt.AccessByRole(mg.RoleButton, "Permission mode")
		if !ok {
			t.Fatalf("no Permission mode in %q", tt.Texts())
		}
		return strings.TrimPrefix(b.Description, "Permission mode: ")
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if got := mode(); got != "Auto" {
		t.Errorf("a new conversation in %q", got)
	}
	press(t, tt, "Permission mode")
	frameUntil(t, ta, tt, "Following")
	if !hasText(tt, "Default: Auto") || hasText(tt, "Follow the default") {
		t.Errorf("the foot of a mode not chosen: %q", tt.Texts())
	}
	press(t, tt, "Full access")
	if got := mode(); got != "Full access" || ta.settings.Mode != policy.ModeAuto {
		t.Errorf("chose Full access: %q, default %q", got, ta.settings.Mode)
	}
	dr := ta.draftOf(newDraft(id))
	dr.text = "Open Clock"
	ta.startConversation(ta.device(id), dr)
	if len(fp.started) != 1 || fp.started[0].mode != policy.ModeFull || dr.mode != "" {
		t.Fatalf("started %+v, the draft keeps %q", fp.started, dr.mode)
	}

	frameUntil(t, ta, tt, "Message for Automan")
	press(t, tt, "Permission mode")
	frameUntil(t, ta, tt, "Follow the default")
	press(t, tt, "Follow the default")
	ta.waitFor(t, "the mode to follow", func() bool { s, _ := fp.get(id); return !s.ModeSet })
	press(t, tt, "Permission mode")
	frameUntil(t, ta, tt, "Following")
	press(t, tt, "Rules")
	ta.waitFor(t, "Rules", func() bool { s, _ := fp.get(id); return s.ModeSet && s.Mode == policy.ModeRules })

	// Automan's own mode in Settings › Agents is what it follows.
	ta.agents.loaded, ta.agents.list = true, []gateway.AgentView{{Name: "Automan", Approved: true, Mode: policy.ModeReadOnly}}
	ta.newThread(id)
	frameUntil(t, ta, tt, "Task for Automan")
	if got := mode(); got != "Read only" {
		t.Errorf("following Automan's mode: %q", got)
	}

	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Look", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	ta.pickThread(id, threadRef{Conv: "c2"})
	frameUntil(t, ta, tt, "Look")
	if _, ok := tt.AccessByRole(mg.RoleButton, "Permission mode"); ok {
		t.Error("a read-only task offers a mode")
	}
}

// Full access becomes the default only once the person confirms it, and
// Settings › Safety says so while it is.
func TestDefaultFullAccess(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.page, ta.set.sec = pageSettings, secSafety
	tt := mg.NewTester(ta.view, 1280, 2600)
	tt.Frame()
	for _, answer := range []string{"Cancel", "Use Full access"} {
		press(t, tt, "Full access")
		if ta.settings.Mode != policy.ModeAuto || !ta.set.fullAccess {
			t.Fatalf("Full access without asking: %q", ta.settings.Mode)
		}
		press(t, tt, answer)
	}
	tt.Frame()
	if ta.settings.Mode != policy.ModeFull || !hasText(tt, locales.SettingsSafetyFullOn()) {
		t.Errorf("confirmed: %q, %q", ta.settings.Mode, tt.Texts())
	}
	press(t, tt, "Auto")
	if ta.settings.Mode != policy.ModeAuto || hasText(tt, locales.SettingsSafetyFullOn()) {
		t.Errorf("back to Auto: %q", ta.settings.Mode)
	}
}
