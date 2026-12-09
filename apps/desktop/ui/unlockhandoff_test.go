package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// TestLockedHandoffCard: on a locked phone this computer can unlock, a
// handoff card says the phone is locked and has Unlock; Done beside it
// unless unlocking is all the agent asked for, which hands the phone back.
func TestLockedHandoffCard(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the phones and the keychain probe", func() bool { return ta.pin.ready && len(ta.devices) > 0 })
	d := ta.devices[0]
	d.Status, d.Features.Unlock = gateway.DeviceLocked, true
	ta.devices[0] = d
	ta.settings.UnlockFromComputer = true
	ta.pin.saved[d.Info.ID] = true
	ta.unlocks = map[string]bool{d.Info.ID: true}
	if !ta.canUnlockHere(d.Info.ID) {
		t.Fatal("the phone cannot be unlocked from here")
	}
	label, _ := unlockWords()
	n := gateway.NeedView{ID: "handoff-1", Kind: gateway.NeedHandoff, DeviceID: d.Info.ID, Agent: "Claude Code",
		Title: "Unlock the phone, then unblock Wise in Settings"}
	for _, ends := range []bool{false, true} {
		n.EndsOnUnlock = ends
		tt := mg.NewTester(func(ctx *mg.Context) { ta.handoffControls(ctx, n) }, 420, 400)
		tt.Frame()
		if !hasText(tt, locales.NeedsLockedState()) || !hasText(tt, label) || hasText(tt, locales.NeedsDone()) == ends {
			t.Errorf("EndsOnUnlock %v: the card reads %q", ends, tt.Texts())
		}
	}
}
