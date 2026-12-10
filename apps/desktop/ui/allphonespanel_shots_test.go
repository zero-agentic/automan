package ui

import (
	"strconv"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// assistantWords are the words of the assistant's demo conversation, in each
// language.
type assistantWords struct {
	ask, look, plan, started, reply, title, instruction, running, column string
}

var assistantShotWords = map[string]assistantWords{
	"en": {"Check the average lunch price of every store in this file on the selected phones", "I'll look at the file first.",
		"The file has 6 stores. Here is a batch task for the 4 phones you selected:", "Meanwhile I'm trying one store on Pixel 8a.",
		"I proposed a batch task over the 6 stores on 4 phones: start it from its card. The trial on Pixel 8a is running.",
		"Lunch prices", "Search Dinely for {{Store}} and note the average price", "Opened Dinely", "Store"},
	"zh": {"在选中的手机上查一下这个文件里每家门店的午餐人均价格", "我先看一下这个文件。",
		"文件里有 6 家门店。这是给你选中的 4 台手机的任务：", "同时我先在 Pixel 8a 上试一家。",
		"我提出了一个任务，在 4 台手机上查 6 家门店：从卡片上开始即可。Pixel 8a 上的试跑正在进行。",
		"午餐价格", "在 Dinely 搜索 {{门店}}，记下人均价格", "打开了 Dinely", "门店"},
	"ja": {"選択したスマホで、このファイルの各店舗のランチの平均価格を調べて", "まずファイルを確認します。",
		"ファイルには 6 店舗あります。選択した 4 台のスマホ向けのタスクはこちらです：", "並行して Pixel 8a で 1 店舗試しています。",
		"4 台のスマホで 6 店舗を調べるタスクを提案しました。カードから開始してください。Pixel 8a での試行は実行中です。",
		"ランチ価格", "Dinely で {{店舗}} を検索して平均価格を記録する", "Dinely を開いた", "店舗"},
}

// assistantDemo gives the fake an assistant conversation that ended: the person's
// message with a file and four phones selected, Automan reading the file,
// proposing a batch task and starting a task on a phone, and its reply;
// the batch task waits as proposed, the task runs.
func assistantDemo(fp *fakePilot, cfg operator.Config, w assistantWords, phones []string) {
	now := time.Now()
	at := func(m float64) time.Time { return now.Add(-time.Duration(m * float64(time.Minute))) }
	steps := []operator.Step{
		{At: at(6), Tool: gateway.PersonStep, Status: "read", Note: w.ask, Files: []string{"stores.xlsx"}, Phones: len(phones)},
		{At: at(5.8), Tool: "dataset_preview", Intent: "files/stores.xlsx", Status: "done", Note: w.look},
		{At: at(5.5), Tool: "dataset_import", Intent: "files/stores.xlsx", Status: "done"},
		{At: at(5), Tool: "job_propose", Status: "done", Note: w.plan, Job: "jd1"},
		{At: at(4.8), Tool: "subagent", Intent: phones[0], Status: "done", Note: w.started, Call: "c1"},
		{At: at(4.6), Tool: "read", Intent: "files/missing.csv", Status: "not_found"},
	}
	fp.mu.Lock()
	defer fp.mu.Unlock()
	fp.status[""] = operator.Status{ID: "d1", Task: w.ask, Config: cfg, Started: at(6), Resumed: at(6), Ended: at(4.5),
		End: runtime.Done, Summary: w.reply, Continuable: true, Steps: 5, Cost: 0.08, Priced: true, Mode: policy.ModeAuto, Log: steps,
		Tasks:     []operator.Task{{ID: "ct1", Call: "c1", Phone: phones[0], Mode: policy.ModeAuto, Words: w.instruction, State: operator.TaskRunning}},
		Stretches: []runtime.Stretch{{Started: at(6), Ended: at(4.5), End: runtime.Done, Summary: w.reply, Opening: w.ask, Steps: 5, Cost: 0.08}}}
	fp.older = append(fp.older, operator.Status{ID: "d0", Task: "Merge the two contact lists", Started: at(60 * 26), Ended: at(60*26 - 3),
		End: runtime.Done, Continuable: true})
	fp.status[phones[0]] = operator.Status{ID: "ct1", Device: phones[0], Task: w.instruction, Config: cfg, Started: at(4.8), Resumed: at(4.8),
		Steps: 2, Log: []operator.Step{{At: at(4.5), Tool: "phone_app", Intent: w.running, Status: "settled"}}}
	j := operator.Job{ID: "jd1", State: operator.JobProposed, Created: at(5), Config: cfg,
		Spec: operator.JobSpec{Title: w.title, Dist: operator.DistRows, Instructions: []operator.Instruction{{Text: w.instruction}},
			Target: operator.Target{Phones: phones}, Mode: policy.ModeAuto, Outputs: []operator.OutputField{{Name: "price", Type: operator.FieldNumber}},
			Source: operator.Source{Kind: operator.SourceRows, Columns: []string{w.column}}}}
	for i := range 6 {
		j.Rows = append(j.Rows, []string{"Store " + strconv.Itoa(i+1)})
	}
	j.Spec.Source.Rows = j.Rows
	fp.jobList = append([]operator.Job{j}, fp.jobList...)
}

// assistantApp is All phones of Fleet's twelve phones with Ask Automan ready.
func assistantApp(t *testing.T) (*testApp, *fakePilot) {
	t.Helper()
	ta := newTestApp(t, fakeapi.Fleet)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	saveTestKey(t, ta, providers.Anthropic)
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	ta.waitFor(t, "the phones", func() bool { return len(ta.devices) == 12 })
	ta.selectPhone(allPhones)
	return ta, fp
}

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
			ta.grid.sel = sel
			dr := ta.draftOf(newDraft(allPhones))
			dr.text, dr.files = w.ask, []string{"/Users/kim/Documents/stores.xlsx"}
			settle(ta, tt)
			shot(tt, name("new"))

			ta.grid.sel = nil
			dr.text, dr.files = "", nil
			assistantDemo(fp, ta.pilotConfig(), w, sel)
			refreshJobs(ta, tt)
			ta.setNeeds(nil)
			tt.Frame()
			tt.Frame()
			shot(tt, name("conversation"))

			pp := ta.right.phone(allPhones)
			pp.open["c:d1/run:0"] = true
			pp.scroll.Y, pp.atEnd = 0, false
			tt.Frame()
			pp.scroll.Y, pp.atEnd = 0, false
			tt.Frame()
			shot(tt, name("run"))
			pp.open["c:d1/run:0"] = false

			fp.mu.Lock()
			s := fp.status[""]
			s.Ended, s.End, s.Continuable, s.Waiting = time.Time{}, "", false, operator.WaitApproval
			s.Stretches[0].Ended, s.Stretches[0].End = time.Time{}, ""
			s.Steering = []runtime.Message{{ID: "q1", Text: w.instruction}}
			fp.status[""] = s
			fp.mu.Unlock()
			n := confirmQuestion("d-1", 3)
			n.TaskID = "d1"
			ta.setNeeds([]gateway.NeedView{n})
			tt.Frame()
			tt.Frame()
			shot(tt, name("question"))
			ta.setNeeds(nil)
			ta.draftOf("d1").text = w.instruction
			tt.Frame()
			tt.Frame()
			shot(tt, name("steer"))
			ta.draftOf("d1").text = ""

			pp.sheet = sheetHistory
			tt.Frame()
			shot(tt, name("history"))
			pp.sheet = ""

			ta.settings.PilotModel = ""
			ta.newThread(allPhones)
			tt.Frame()
			tt.Frame()
			shot(tt, name("setup"))
		}
	}
}
