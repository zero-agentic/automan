package ui

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// TestAssistantScreenshots writes All phones with the assistant's panel: a new
// conversation with phones selected and a file attached, the conversation
// with its plan, task and reply, its run opened, a question with its
// change while it runs, its history, and the box without a model, in each
// language and theme.
func TestAssistantScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "assistant-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			w := assistantShotWords[langShort(lang)]
			ta, fp := assistantApp(t)
			sel := []string{"pixel-8a", "iphone-16e", "east-05", "east-06"}
			tt := shotTester(t, ta, lang, dark, 1440, 900)
			ta.phone.wall.sel.Replace(sel...)
			dr := ta.draftOf(newDraft(allPhones))
			dr.text.Set(w.ask)
			dr.files.Set([]string{"/Users/kim/Documents/stores.xlsx"})
			ta.sync()
			settle(tt)
			shot(tt, name("new"))

			ta.phone.wall.sel.Clear()
			dr.text.Set("")
			dr.files.Set(nil)
			assistantDemo(fp, ta.pilotConfig(), w, sel)
			refreshJobs(ta, tt)
			ta.gw.Update(func(v *gwView) { v.Needs = nil })
			ta.pilotChanged()
			settle(tt)
			shot(tt, name("conversation"))

			pp := ta.right.phone(allPhones)
			pp.open.Add("c:d1/run:0")
			settle(tt)
			shot(tt, name("run"))
			pp.open.Delete("c:d1/run:0")

			fp.mu.Lock()
			s := fp.status[""]
			s.Ended, s.End, s.Continuable, s.Waiting = time.Time{}, "", false, operator.WaitApproval
			s.Stretches[0].Ended, s.Stretches[0].End = time.Time{}, ""
			s.Steering = []runtime.Message{{ID: "q1", Text: w.instruction}}
			fp.status[""] = s
			fp.mu.Unlock()
			n := confirmQuestion("d-1", 3)
			n.TaskID = "d1"
			ta.gw.Update(func(v *gwView) { v.Needs = []gateway.NeedView{n} })
			ta.pilotChanged()
			settle(tt)
			shot(tt, name("question"))
			ta.gw.Update(func(v *gwView) { v.Needs = nil })
			ta.draftOf("d1").text.Set(w.instruction)
			settle(tt)
			shot(tt, name("steer"))
			ta.draftOf("d1").text.Set("")

			pp.sheet.Set(sheetHistory)
			settle(tt)
			shot(tt, name("history"))
			pp.sheet.Set("")

			ta.settings.Update(func(s *Settings) { s.PilotModel = "" })
			ta.newThread(allPhones)
			settle(tt)
			shot(tt, name("setup"))
		}
	}
}
