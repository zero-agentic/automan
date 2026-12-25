package ui

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/gateway"
)

// confirmQuestion is the assistant's question before it edits a file, with the
// change.
func confirmQuestion(id string, lines int) gateway.NeedView {
	diff := "--- notes.txt\n+++ notes.txt\n@@ -1,3 +1,3 @@\n Shops\n-Oslo\n+Oslo, Rome\n"
	for i := range lines {
		diff += fmt.Sprintf("+line %d\n", i)
	}
	now := time.Now()
	return gateway.NeedView{ID: id, Kind: gateway.NeedApproval, Approval: approval.KindConfirm, TaskID: "c1", Agent: "Automan",
		Title: "Edit notes.txt?", Detail: "/Users/kim/notes.txt", Rule: "Permission mode", Diff: diff, Created: now, Deadline: now.Add(5 * time.Minute)}
}

// A confirm question shows the change and takes Deny or Allow only,
// in the floating panel and on a card, whatever the language; Return
// allows it.
func TestConfirmQuestion(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			inLanguage(t, lang)
			n := confirmQuestion("d-1", 80)
			ta := shotApp(t, gateway.DeviceIdle, n)
			tt := panelTester(t, ta)
			inLanguage(t, lang, tt)
			tt.Frame()
			card := panelBox(t, tt)
			for _, s := range []string{needTitle(n), locales.NeedsDeny(), locales.NeedsAllow()} {
				if r, ok := tt.Find(s); !ok || !within(r, card) {
					t.Errorf("%q at %v (found %v) is not on the panel: %q", s, r, ok, tt.Texts())
				}
			}
			if tt.HasText(locales.NeedsAllowMore()) || !tt.HasText("+Oslo, Rome") || !tt.HasText("Automan") {
				t.Errorf("the panel: %q", tt.Texts())
			}
			ct := newTester(t, func() { ta.cardAlone(n) }, 360, 700)
			inLanguage(t, lang, ct)
			ct.Frame()
			if ct.HasText(locales.NeedsAllowMore()) || !ct.HasText("-Oslo") {
				t.Errorf("the card: %q", ct.Texts())
			}
			tt.Advance(pastGuard)
			press(t, tt, needTitle(n))
			tt.Key(0, mg.KeyEnter)
			if x := ta.float.answers.Peek(); len(x) != 1 || x[0].d != gateway.AllowOnce {
				t.Errorf("Return: %+v", x)
			}
		})
	}
}

// A phone conversation's question shows on its phone's page and not with
// All phones; one of a conversation without a phone shows on both.
func TestConfirmQuestionOnItsPhone(t *testing.T) {
	phone, none := confirmQuestion("d-1", 0), confirmQuestion("d-2", 0)
	phone.DeviceID, phone.DeviceName, phone.Title = "pixel-9", "Pixel 9", "Overwrite a.txt?"
	ta := shotApp(t, gateway.DeviceIdle, phone, none)
	dev := func() *mg.Memo[gateway.DeviceView] {
		return mg.NewMemoFunc(func() gateway.DeviceView { return ta.devices.Get()[0] }, nil)
	}
	dock := newTester(t, func() {
		mg.Column().Style(s.Height(s.Fill)).Children(func() { ta.dock(dev()) })
	}, 400, 900)
	all := newTester(t, ta.allPhonesDock, 400, 900)
	if !dock.HasText(needTitle(phone)) || !dock.HasText(needTitle(none)) {
		t.Errorf("the phone's page: %q", dock.Texts())
	}
	if all.HasText(needTitle(phone)) || !all.HasText(needTitle(none)) {
		t.Errorf("All phones: %q", all.Texts())
	}
}
