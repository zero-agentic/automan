package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// shotWords are the sample task of the wall's screenshots, in each language.
var shotWords = map[string]struct{ task, paste string }{
	"en": {"Search Dinely for {{Store}} and note the average price", "Store,City,Token\nNorth Gate,Shanghai,tk_8f2a9c1e77\nOld Port,Qingdao,tk_19be00d4c2\nLakeside,Hangzhou,tk_77aa01f3e9\n"},
	"zh": {"在 Dinely 搜索 {{门店}}，记下人均价格", "门店,城市,令牌\n北门店,上海,tk_8f2a9c1e77\n老港店,青岛,tk_19be00d4c2\n湖滨店,杭州,tk_77aa01f3e9\n"},
	"ja": {"Dinely で {{店舗}} を検索して平均価格を記録する", "店舗,都市,トークン\n北門店,上海,tk_8f2a9c1e77\n旧港店,青島,tk_19be00d4c2\n湖畔店,杭州,tk_77aa01f3e9\n"},
}

// TestWallScreenshots writes the phone wall of twelve phones in groups, a
// selection with its toolbar, the small tiles of a group, the Add to group
// sheet, Send task's page with pasted data, and a phone's card of the task
// it runs, in each language and theme.
func TestWallScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "wall-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta := newTestApp(t, fakeapi.Fleet)
			fp := newFakePilot(t)
			ta.app.opt.Pilot = fp
			saveTestKey(t, ta, providers.Anthropic)
			useModel(ta, providers.Anthropic, providers.DefaultModel)
			ta.waitFor(t, "the phones", func() bool { return len(ta.devices.Peek()) == 12 })
			ta.selectPhone(allPhones)
			tt := shotTester(t, ta, lang, dark, 1440, 900)
			settle(tt)
			shot(tt, name("fleet"))

			ta.gw.Update(func(v *gwView) {
				v.Needs = []gateway.NeedView{
					{ID: "w1", Kind: gateway.NeedApproval, DeviceID: "pixel-9", DeviceName: "Pixel 9", Agent: "Claude Code", Title: "Pay $8.50?", Rule: "Payments"},
					{ID: "w2", Kind: gateway.NeedHandoff, DeviceID: "iphone-17", DeviceName: "iPhone 17", Agent: "Claude Code", Title: "Sign in, please"},
				}
			})
			ta.phone.wall.size.Set(sizeMedium)
			settle(tt)
			shot(tt, name("needs"))
			ta.gw.Update(func(v *gwView) { v.Needs = nil })
			ta.phone.wall.size.Set(sizeLarge)

			ta.phone.wall.sel.Set([]string{"pixel-8a", "iphone-16e", "east-05", "east-06"})
			settle(tt)
			shot(tt, name("selected"))

			ta.openJoin()
			settle(tt)
			shot(tt, name("join"))
			ta.phone.wall.joinOpen.Set(false)

			w := shotWords[langShort(lang)]
			ta.showGroup("g-east")
			ta.phone.wall.size.Set(sizeSmall)
			settle(tt)
			shot(tt, name("group-small"))
			ta.phone.wall.size.Set(sizeMedium)
			settle(tt)
			shot(tt, name("group-medium"))

			ta.compose.reset()
			ta.compose.text.Set(w.task)
			tbl, err := dataset.ParseText("", []byte(w.paste))
			if err != nil {
				t.Fatal(err)
			}
			ta.useTable(tbl, "")
			ta.openSend()
			settle(tt)
			shot(tt, name("page"))

			fp.mu.Lock()
			fp.jobList = []operator.Job{demoJob("pixel-8a")}
			fp.mu.Unlock()
			ta.compose.page.Set(false)
			ta.selectPhone("pixel-8a")
			refreshJobs(ta, tt)
			settle(tt)
			shot(tt, name("runcard"))
		}
	}
}

// TestScheduleTemplateScreenshots writes the dialog of a template's
// schedule, in each language and theme.
func TestScheduleTemplateScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			ta, sp, _, id := newSchedApp(t)
			tt := shotTester(t, ta, lang, dark, 1280, 900)
			tp, err := sp.templates.Save(operator.Template{Name: shotWords[langShort(lang)].task, Spec: operator.JobSpec{Dist: operator.DistEach,
				Instructions: []operator.Instruction{{Text: "-"}}, Target: operator.Target{Phones: []string{id}}}})
			if err != nil {
				t.Fatal(err)
			}
			ta.newTemplateSchedule(tp)
			settle(tt)
			shot(tt, "sched-template-"+theme+"-"+langShort(lang)+".png")
		}
	}
}
