package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/screen"
)

// Settings › Safety lists the authorizations that answer now, with the end of
// each, and Revoke ends one; with none, the group is not there.
func TestSettingsSafetyGrants(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	device := ta.devices.Peek()[0].Info.ID
	j := operator.Job{ID: "job1", Spec: operator.JobSpec{Title: "Check stores", Target: operator.Target{Phones: []string{device}}}}
	p := newFakePilot(t)
	p.jobList = []operator.Job{j}
	p.grants = []operator.Grant{{Job: "job1", Devices: j.Spec.Target.Phones, Clear: true,
		Install: &operator.InstallSpec{App: screen.App{ID: "app.automan.testapp", Name: "Automan Test"}, Version: "1.0 (1)"},
		Expires: time.Now().Add(2 * time.Hour)}}
	ta.opt.Pilot = p
	ta.openSettings(secSafety)
	tt := newTester(t, ta.view, 1280, 1600)
	settle(tt)
	for _, want := range []string{locales.SettingsSafetyGrants(), "Check stores",
		locales.JobsGrantInstall("Automan Test 1.0 (1)") + locales.ListSeparator() + locales.JobsGrantClear("Automan Test")} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.SettingsSafetyGrantRevokeItem("Check stores"))
	ta.waitFor(t, "the grant revoked", func() bool { tt.Frame(); return !tt.HasText(locales.SettingsSafetyGrants()) })
	p.mu.Lock()
	defer p.mu.Unlock()
	if !slices.Equal(p.revoked, []string{"job1"}) {
		t.Errorf("revoked %v", p.revoked)
	}
}
