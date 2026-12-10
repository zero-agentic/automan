package ui

import (
	"fmt"
	"testing"
	"time"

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
			ta := shotApp(t, n)
			h := panelHeight(n)
			tt := mg.NewTester(ta.panelView, panelW, h)
			inLanguage(t, lang, tt)
			tt.Frame()
			for _, s := range []string{needTitle(n), locales.NeedsDeny(), locales.NeedsAllow()} {
				if r, ok := tt.Find(s); !ok || !within(r, panelW, float32(h)) {
					t.Errorf("%q at %v (found %v) is not in the panel: %q", s, r, ok, tt.Texts())
				}
			}
			if hasText(tt, locales.NeedsAllowMore()) || !hasText(tt, "+Oslo, Rome") || !hasText(tt, "Automan") {
				t.Errorf("the panel: %q", tt.Texts())
			}
			card := mg.NewTester(func(c *mg.Context) { ta.needCard(c, n, false) }, 360, 700)
			inLanguage(t, lang, card)
			card.Frame()
			if hasText(card, locales.NeedsAllowMore()) || !hasText(card, "-Oslo") {
				t.Errorf("the card: %q", card.Texts())
			}
			tt.Key(0, mg.KeyEnter)
			tt.Frame()
			if len(ta.answered) != 1 || ta.answered[0].d != gateway.AllowOnce {
				t.Errorf("Return: %+v", ta.answered)
			}
		})
	}
}

// A phone conversation's question shows on its phone's page and not with
// All phones; one of a conversation without a phone shows on both.
func TestConfirmQuestionOnItsPhone(t *testing.T) {
	phone, none := confirmQuestion("d-1", 0), confirmQuestion("d-2", 0)
	phone.DeviceID, phone.DeviceName, phone.Title = "pixel-9", "Pixel 9", "Overwrite a.txt?"
	ta := shotApp(t, phone, none)
	dock := mg.NewTester(func(c *mg.Context) { ta.dock(c, ta.devices[0]) }, 400, 900)
	dock.Frame()
	all := mg.NewTester(ta.allPhonesDock, 400, 900)
	all.Frame()
	if !hasText(dock, needTitle(phone)) || !hasText(dock, needTitle(none)) {
		t.Errorf("the phone's page: %q", dock.Texts())
	}
	if hasText(all, needTitle(phone)) || !hasText(all, needTitle(none)) {
		t.Errorf("All phones: %q", all.Texts())
	}
}
