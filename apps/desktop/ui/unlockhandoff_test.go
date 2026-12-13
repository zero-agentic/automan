package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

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
	ta.waitFor(t, "the phones and their PINs", func() bool {
		ds := ta.devices.Peek()
		if len(ds) == 0 {
			return false
		}
		_, known := ta.phone.pins.saved.Peek()[ds[0].Info.ID]
		return known
	})
	d := ta.devices.Peek()[0]
	d.Status, d.Features.Unlock = gateway.DeviceLocked, true
	ta.load([]gateway.DeviceView{d}, nil, nil, true, false, false)
	ta.settings.Update(func(s *Settings) { s.UnlockFromComputer = true })
	ta.setSaved(d.Info.ID, true)
	ta.phone.unlocks.Set(map[string]bool{d.Info.ID: true})
	if !mg.Untrack(func() bool { return ta.canUnlockHere(d.Info.ID) }) {
		t.Fatal("the phone cannot be unlocked from here")
	}
	label := locales.UnlockButton()
	n := gateway.NeedView{ID: "handoff-1", Kind: gateway.NeedHandoff, DeviceID: d.Info.ID, Agent: "Claude Code",
		Title: "Unlock the phone, then unblock Wise in Settings"}
	for _, ends := range []bool{false, true} {
		n.EndsOnUnlock = ends
		tt := newTester(t, func() {
			useTheme()
			mg.Column().Children(func() { ta.handoffControls(n) })
		}, 420, 400)
		tt.Frame()
		if !tt.HasText(locales.NeedsLockedState()) || !tt.HasText(label) || tt.HasText(locales.NeedsDone()) == ends {
			t.Errorf("EndsOnUnlock %v: the card reads %q", ends, tt.Texts())
		}
	}
}

// TestHandoffBannerWithChineseReason shows an agent's reason written in
// Chinese whole, in the English UI and in the Chinese one: the banner
// lowers an English reason's first letter, which once cut a Chinese
// character in half.
func TestHandoffBannerWithChineseReason(t *testing.T) {
	// "You took over the phone. Hand control back when you're done."
	const reason = "\u4f60\u63a5\u7ba1\u4e86\u624b\u673a\u3002\u5904\u7406\u5b8c\u540e\u8bf7\u4ea4\u8fd8\u63a7\u5236\u6743\u3002"
	shown := strings.TrimSuffix(reason, "\u3002")
	ta := newTestAppTimeout(t, fakeapi.Handoff, 10*time.Minute)
	ta.waitFor(t, "the handoff", func() bool {
		for _, n := range ta.needs.Peek() {
			if n.Kind == gateway.NeedHandoff {
				return true
			}
		}
		return false
	})
	needs := slices.Clone(ta.needs.Peek())
	for i := range needs {
		if needs[i].Kind == gateway.NeedHandoff {
			needs[i].Title = reason
		}
	}
	ta.show(needs...)
	for _, lang := range testLanguages() {
		tt := newTester(t, ta.view, 1280, 820)
		inLanguage(t, lang, tt)
		tt.Frame()
		if !tt.HasText(shown) {
			t.Errorf("%s: the banner and the card do not show the reason whole: %q", lang, tt.Texts())
		}
		if tt.HasText("\ufffd") {
			t.Errorf("%s: a character was cut: %q", lang, tt.Texts())
		}
	}
}
