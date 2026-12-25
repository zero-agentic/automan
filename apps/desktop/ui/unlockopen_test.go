package ui

import (
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// TestUnlockWithoutPIN: a phone whose lock screen asks for nothing gets a
// plain Unlock on every card, with no word of a PIN, even once it refused
// one. Settings › Safety › Unlock from this computer still switches it off.
func TestUnlockWithoutPIN(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	d := ta.devices.Peek()[0]
	id := d.Info.ID
	d.Status, d.Features.Unlock, d.LockOpen = gateway.DeviceLocked, true, true
	phone := func(open bool) {
		d.LockOpen = open
		ta.load([]gateway.DeviceView{d}, nil, nil, true, false, true)
	}
	phone(true)
	ta.setSaved(id, false)
	ta.phone.unlocks.Set(map[string]bool{id: true})
	unlock := gateway.NeedView{ID: "unlock:" + id, Kind: gateway.NeedUnlock, DeviceID: id, Agent: "Automan"}
	handoff := gateway.NeedView{ID: "handoff-1", Kind: gateway.NeedHandoff, DeviceID: id, Agent: "Claude Code",
		Title: "Unlock the phone", EndsOnUnlock: true}
	for name, card := range map[string]func(){
		"the phone's page": func() { ta.lockCard(ta.phoneMemo(id)) },
		"the unlock card":  func() { ta.unlockControls(unlock) },
		"a handoff":        func() { ta.handoffControls(handoff) },
	} {
		t.Run(name, func(t *testing.T) {
			tt := newTester(t, func() { useTheme(); card() }, 420, 400)
			has := func(s string) bool { return slices.Contains(tt.Texts(), s) }
			for _, refused := range []bool{false, true} {
				if refused {
					ta.phone.pins.wrong.Add(id)
				}
				tt.Frame()
				if !has(locales.UnlockOpen()) || has(locales.UnlockButton()) || tt.HasText("PIN") || has(locales.UnlockTryAgain()) {
					t.Errorf("a PIN refused %v: %q", refused, tt.Texts())
				}
			}
			ta.phone.pins.wrong.Delete(id)
			ta.settings.Update(func(s *Settings) { s.UnlockFromComputer = false })
			tt.Frame()
			if has(locales.UnlockOpen()) {
				t.Errorf("Unlock while the setting is off: %q", tt.Texts())
			}
			ta.settings.Update(func(s *Settings) { s.UnlockFromComputer = true })
		})
	}

	tt := newTester(t, func() { useTheme(); ta.lockCard(ta.phoneMemo(id)) }, 420, 400)
	phone(false)
	tt.Frame()
	if !tt.HasText(locales.PinSaveOpen()) {
		t.Errorf("a phone with a PIN: %q", tt.Texts())
	}
	phone(true)
	tt.Frame()
	press(t, tt, locales.UnlockOpen())
	ta.waitFor(t, "the unlock", func() bool { return !mg.Untrack(func() bool { return ta.phone.pins.unlocking.Has(id) }) })
}
