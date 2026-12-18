package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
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
	ta.waitFor(t, "the phones", func() bool { return len(ta.devices.Peek()) == 12 })
	ta.selectPhone(allPhones)
	return ta, fp
}

// The assistant's box starts a conversation without a phone, with what it is
// about: the phones selected, a file dropped on it, and text pasted past
// the words' limit as a file; the panel then shows the conversation.
func TestAssistantStartsAConversation(t *testing.T) {
	ta, fp := assistantApp(t)
	tt := newTester(t, ta.view, 1440, 900)
	sel := []string{"pixel-8a", "iphone-16e"}
	ta.phone.wall.sel.Replace(sel...)
	ta.sync()
	settle(tt)
	mustHave(t, tt, locales.WallSelected(2), locales.AssistantEmpty())
	file := filepath.Join(t.TempDir(), "stores.csv")
	if err := os.WriteFile(file, []byte("Store\nNorth\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	box, ok := tt.AccessByRole(mg.RoleGroup, locales.AskTitle())
	if !ok {
		t.Fatalf("no box: %q", tt.Texts())
	}
	tt.DropFiles(mg.Point{X: box.Bounds.X + 20, Y: box.Bounds.Y + 20}, file)
	frameUntil(t, ta, tt, "stores.csv")
	typeIn(t, tt, locales.AskSteerField(), "Check these stores")
	tt.SetClipboard(strings.Repeat("x", operator.MaxPastedChars+1))
	tt.Command("paste")
	tt.Frame()
	mustHave(t, tt, locales.ComposerPasted(operator.MaxPastedChars+1))
	press(t, tt, locales.SendSend())
	if len(fp.started) != 1 {
		t.Fatalf("started %+v", fp.started)
	}
	s := fp.started[0]
	if s.device != "" || s.cfg.Agent != operator.AssistantAgent || s.task != "Check these stores" || !slices.Equal(s.extra.Phones, sel) ||
		!slices.Equal(s.extra.Files, []string{file}) || len(s.extra.Pasted) != 1 {
		t.Errorf("started %+v", s)
	}
	ta.sync()
	tt.Frame()
	if ref := mg.Untrack(ta.assistantRef); ref.Conv == "" || tt.HasText("stores.csv ") || ta.draftOf(newDraft(allPhones)).text.Peek() != "" {
		t.Errorf("the panel after Send: %+v, %q", ref, tt.Texts())
	}
	mustHave(t, tt, "Check these stores")

	// New empties the panel; the history opens the conversation again.
	press(t, tt, locales.ThreadNew())
	tt.Frame()
	if mg.Untrack(ta.assistantRef).Conv != "" {
		t.Error("New shows the conversation")
	}
	press(t, tt, locales.AssistantHistory())
	tt.Frame()
	press(t, tt, "Check these stores")
	tt.Frame()
	if mg.Untrack(ta.assistantRef).Conv == "" {
		t.Error("the history did not open it")
	}
}

// A conversation of the assistant's shows its plan card, whose Start confirms
// the batch task, Edit opens Send task's form, which replaces it, and
// Discard stops it; its task card opens the task in its phone's thread.
func TestAssistantCards(t *testing.T) {
	ta, fp := assistantApp(t)
	tt := newTester(t, ta.view, 1440, 900)
	w := assistantShotWords["en"]
	assistantDemo(fp, ta.pilotConfig(), w, []string{"pixel-8a", "iphone-16e"})
	refreshJobs(ta, tt)
	ta.show()
	tt.Frame()
	mustHave(t, tt, w.title, w.reply, "Pixel 8a", w.running)
	press(t, tt, locales.AskStart())
	ta.waitFor(t, "confirm jd1", func() bool { tt.Frame(); return fp.calls() == "confirm jd1" })
	refreshJobs(ta, tt)
	if !tt.HasText(locales.JobsStateRunning()) {
		t.Errorf("no job card once started: %q", tt.Texts())
	}

	fp.setJob("jd1", func(j *operator.Job) { j.State = operator.JobProposed })
	refreshJobs(ta, tt)
	press(t, tt, locales.SettingsEdit())
	tt.Frame()
	if !ta.compose.page.Peek() || ta.compose.replaces != "jd1" || ta.compose.text.Peek() != w.instruction {
		t.Fatalf("Edit: page %v, replaces %q, text %q", ta.compose.page.Peek(), ta.compose.replaces, ta.compose.text.Peek())
	}
	ta.compose.page.Set(false)
	ta.selectPhone(allPhones)
	tt.Frame()
	press(t, tt, locales.JobsDiscard())
	ta.waitFor(t, "stop jd1", func() bool {
		tt.Frame()
		fp.mu.Lock()
		defer fp.mu.Unlock()
		return slices.Contains(fp.jobCalls, "stop jd1")
	})

	press(t, tt, locales.AssistantTaskOn("Pixel 8a"))
	tt.Frame()
	if ta.sel.Peek() != "pixel-8a" || mg.Untrack(func() threadRef { return ta.threadRefOf("pixel-8a") }).Conv != "ct1" {
		t.Errorf("the task card shows %q, thread %+v", ta.sel.Peek(), mg.Untrack(func() threadRef { return ta.threadRefOf("pixel-8a") }))
	}
}

// A running conversation of the assistant's has Stop, and the box takes
// messages for it; without a model the box is the setup card.
func TestAssistantRunsAndStops(t *testing.T) {
	ta, fp := assistantApp(t)
	tt := newTester(t, ta.view, 1440, 900)
	cfg := ta.pilotConfig()
	cfg.Agent = operator.AssistantAgent
	if _, err := fp.Start(cfg, operator.Request{Task: "Tidy the stores list"}); err != nil {
		t.Fatal(err)
	}
	ta.sync()
	ta.show()
	tt.Frame()
	typeIn(t, tt, locales.AskSteerField(), "Keep the phone numbers")
	press(t, tt, locales.AskSend())
	fp.mu.Lock()
	queued := len(fp.status[""].Steering)
	fp.mu.Unlock()
	if queued != 1 {
		t.Errorf("%d queued", queued)
	}
	clickNth(t, tt, locales.TasksStop(), -1)
	if !slices.Contains(fp.stops(), "") {
		t.Errorf("Stop: %v", fp.stops())
	}
	ta.sync()
	tt.Frame()
	if s, _ := fp.Conversation(mg.Untrack(ta.assistantRef).Conv); s.End != runtime.Stopped {
		t.Errorf("after Stop: %+v", s)
	}

	ta.settings.Update(func(s *Settings) { s.PilotModel = "" })
	tt.Frame()
	mustHave(t, tt, locales.AskSetupModel())
}
