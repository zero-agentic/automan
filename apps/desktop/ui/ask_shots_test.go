package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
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
	"github.com/zero-agentic/automan/internal/schedule"
)

// panelWords are what the person, Automan and the phone say in the panel's
// screenshots, in each language.
type panelWords struct {
	task, reply, steer, more, agentSays, memory, kept, failed string
	question, waiting                                         string
	sched, schedReply, photos                                 string
	steps                                                     []string
	skills                                                    [][2]string // a name and what the skill is for
}

var shotPanelWords = map[string]panelWords{
	"en": {
		task:       "Add English as a language",
		reply:      "English is added under Settings › General › Language & Region. The system language is still Chinese, and apps keep their own languages.",
		steer:      "Set the region to the United States too",
		more:       "Tell me when it is done",
		kept:       "Look for language options under General in Settings",
		question:   "Make English the main language?",
		waiting:    "Asking you: Make English the main language?",
		agentSays:  "Keep the system language as it is",
		memory:     "This phone's system language is Chinese",
		failed:     "This phone's Settings has no Language & Region.",
		photos:     "Clear the screenshots in Photos",
		sched:      "Check whether it will rain tomorrow, and remind me to take an umbrella if it will",
		schedReply: "Cloudy turning to light rain tomorrow, 70% chance after 3 pm. The condition held, so you are told.",
		steps:      []string{"Opened Settings", "Tapped General", "Tapped Language & Region", "Tapped Add Language…", "Searched for “English”", "Chose English (US)"},
		skills:     [][2]string{{"dinely-signin", "Sign in to Dinely and pick the usual address"}, {"weekly-report", "Put this week's calendar into one message"}, {"clear-notifications", "Clear notifications and note the important ones"}},
	},
	"zh": {
		task:       "添加英文语言",
		reply:      "已在 设置 › 通用 › 语言与地区 中添加英文。系统语言仍是中文，各个 App 保留自己的语言。",
		steer:      "顺便把地区改成美国",
		more:       "弄好了告诉我",
		kept:       "在“设置”中找语言选项时先进“通用”",
		question:   "要把 English 设为主语言吗？",
		waiting:    "询问你：要把 English 设为主语言吗？",
		agentSays:  "系统语言保持不变",
		memory:     "这台手机的系统语言是中文",
		failed:     "这台手机的设置里没有“语言与地区”。",
		photos:     "清理相册里的截图",
		sched:      "看看明天会不会下雨，会下雨就提醒我带伞",
		schedReply: "明天多云转小雨，下午 3 点后降雨概率 70%。条件成立，已经通知你。",
		steps:      []string{"打开了 设置", "点了 通用", "点了 语言与地区", "点了 添加语言…", "搜索了“English”", "选了 English (US)"},
		skills:     [][2]string{{"dinely-signin", "登录 Dinely 并选择常用地址"}, {"weekly-report", "把这周的日程整理成一条消息"}, {"clear-notifications", "清空通知并记下重要的几条"}},
	},
	"ja": {
		task:       "英語を言語に追加して",
		reply:      "設定 › 一般 › 言語と地域 に英語を追加しました。システムの言語は中国語のままで、アプリはそれぞれの言語のままです。",
		steer:      "ついでに地域をアメリカにして",
		more:       "終わったら教えて",
		kept:       "設定の言語は「一般」の中にある",
		question:   "English をメインの言語にしますか？",
		waiting:    "確認中：English をメインの言語にしますか？",
		agentSays:  "システムの言語はそのままにして",
		memory:     "このスマホのシステム言語は中国語",
		failed:     "このスマホの設定には「言語と地域」がありません。",
		photos:     "写真のスクリーンショットを整理して",
		sched:      "明日雨が降るか確認して、降るなら傘を持つよう知らせて",
		schedReply: "明日はくもりのち小雨、午後 3 時以降の降水確率は 70% です。条件を満たしたのでお知らせします。",
		steps:      []string{"設定を開きました", "一般をタップしました", "言語と地域をタップしました", "言語を追加…をタップしました", "「English」を検索しました", "English (US) を選びました"},
		skills:     [][2]string{{"dinely-signin", "Dinely にサインインしていつもの住所を選ぶ"}, {"weekly-report", "今週の予定を 1 つのメッセージにまとめる"}, {"clear-notifications", "通知を消して大事なものをメモする"}},
	},
}

// panelShooter writes the right panel, or the whole window, in a language
// and both themes into the folder AUTOMAN_SCREENSHOTS names.
type panelShooter struct {
	t    *testing.T
	dir  string
	lang string
}

// take draws ta a few frames in each theme, running what the views post
// (and reading the fake again when live), and writes the panel, or the
// window when whole.
func (ps panelShooter) take(ta *testApp, name string, live, whole bool) {
	ps.t.Helper()
	ps.shoot(ta, name, live, whole, "")
}

// hover is take with the pointer resting on the button named button, its
// tooltip showing.
func (ps panelShooter) hover(ta *testApp, name, button string) {
	ps.t.Helper()
	ps.shoot(ta, name, false, false, button)
}

func (ps panelShooter) shoot(ta *testApp, name string, live, whole bool, hover string) {
	t := ps.t
	t.Helper()
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		tt := shotTester(t, ta, ps.lang, dark, 1280, 820)
		for i := 0; i < 8; i++ {
			if live {
				ta.sync()
			} else {
				ta.drain()
			}
			tt.Frame()
			time.Sleep(10 * time.Millisecond)
		}
		if hover != "" {
			b, ok := tt.AccessByRole(mg.RoleButton, hover)
			if !ok {
				t.Fatalf("no %q in %q", hover, tt.Texts())
			}
			tt.Move(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			tt.Frame()
		}
		var img image.Image = tt.Image()
		if !whole {
			b := img.Bounds()
			img = tt.Image().SubImage(image.Rect(b.Max.X-b.Dx()*rightPanelWidth/1280, b.Min.Y, b.Max.X, b.Max.Y))
		}
		f, err := os.Create(filepath.Join(ps.dir, "thread-"+name+"-"+theme+"-"+langShort(ps.lang)+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

// panelApp is Pixel 9 with Automan's model and key ready and the demo
// agent's task stopped: each state sets what the panel shows.
func panelApp(t *testing.T) (*testApp, *fakePilot, string) {
	t.Helper()
	ta, fp, tt := newAskApp(t, true, true)
	ta.frameUntil(t, tt, "the key", func() bool { ready, _ := ta.askReady(); return ready })
	ta.tasksTip.loaded, ta.tasksTip.seen = true, true
	return ta, fp, ta.devices[0].Info.ID
}

// readyApp is a scenario of the fake with Automan's model and key ready.
func readyApp(t *testing.T, s fakeapi.Scenario) (*testApp, *fakePilot) {
	t.Helper()
	ta := newTestApp(t, s)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	saveTestKey(t, ta, providers.Anthropic)
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.frameUntil(t, tt, "the key", func() bool { ready, _ := ta.askReady(); return ready })
	ta.tasksTip.loaded, ta.tasksTip.seen = true, true
	return ta, fp
}

// showConv makes s the phone's conversation and shows it, its run's steps
// those given: the gateway's task of the run, which it lists while it runs.
func showConv(ta *testApp, fp *fakePilot, s operator.Status, steps []gateway.StepView) {
	fp.mu.Lock()
	if s.Config.Model == "" {
		s.Config = ta.pilotConfig()
	}
	fp.status[s.Device] = s
	fp.mu.Unlock()
	ta.tasks = slices.DeleteFunc(ta.tasks, func(t gateway.TaskView) bool { return t.DeviceID == s.Device })
	if s.TaskID != "" {
		v := gateway.TaskView{ID: s.TaskID, DeviceID: s.Device, DeviceName: "Pixel 9", Agent: "Automan", Title: s.Task,
			State: gateway.TaskDone, Started: s.Started, Ended: s.Ended, Steps: steps}
		switch {
		case s.Waiting != "":
			v.State = gateway.TaskWaiting
		case s.Running():
			v.State = gateway.TaskWorking
		}
		if s.Running() {
			ta.tasks = append(ta.tasks, v)
		} else {
			if ta.right.tasks == nil {
				ta.right.tasks = map[string]*taskRead{}
			}
			ta.right.tasks[s.TaskID] = &taskRead{ok: true, version: s.Version, view: v}
		}
	}
	ta.pickThread(s.Device, threadRef{Conv: s.ID})
}

// convSteps are the steps of a run that started at start, a few seconds
// apart, and the person's message among them when said is set.
func convSteps(w panelWords, start time.Time, said string, from string) []gateway.StepView {
	var out []gateway.StepView
	for i, s := range w.steps {
		out = append(out, gateway.StepView{Index: i, Text: s, Tool: "phone_tap", Args: fmt.Sprintf(`{"x":540,"y":%d}`, 400+i*180), Status: "settled",
			At: start.Add(time.Duration(i+1) * 6 * time.Second), Elapsed: time.Second})
		if i == 2 && said != "" {
			out = append(out, gateway.StepView{Index: 100, Tool: gateway.PersonStep, Text: said,
				Args: `{"text":` + quoteJSON(said) + `,"from":` + quoteJSON(from) + `}`, At: start.Add(20 * time.Second)})
		}
	}
	return out
}

// TestThreadScreenshots writes every state of the right panel in the
// mockup (docs/notes/mockups/chat-panel.html), in each language and theme,
// to the folder AUTOMAN_SCREENSHOTS names: thread-<state>-<theme>-<lang>.png,
// the panel alone, or the window for a dialog. The model is the fake one
// of ask_test.go, the phones the fake gateway's.
func TestThreadScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		ps := panelShooter{t: t, dir: dir, lang: lang}
		w := shotPanelWords[langShort(lang)]
		now := time.Now()

		// The box: a new conversation, its examples, the card about
		// Automan on the phone, the model's menu, about the screen, a
		// start that failed, and a question about the screen asked.
		ta, fp, id := panelApp(t)
		ta.newThread(id)
		ta.tasksTip.seen = false
		ps.take(ta, "phonetasks", false, false)
		ta.tasksTip.seen = true
		dr := ta.draftOf(newDraft(id))
		composerShots(t, ps, ta, fp, dr, w)
		dr.screen = true
		ps.take(ta, "askscreen", false, false)
		dr.screen = false
		fp.startErr = errors.New("the phone did not answer")
		dr.text = w.task
		ta.startConversation(ta.device(id), dr)
		ps.take(ta, "starterr", false, false)
		fp.startErr = nil
		dr.text, dr.err, dr.screen = "", "", true
		ta.startConversation(ta.device(id), dr)
		ps.take(ta, "askscreen-sent", false, false)

		// No agent connected yet, no model, no key.
		ta, _, id = panelApp(t)
		ta.newThread(id)
		ta.app.api = noAgents{ta.api}
		ta.opt.AgentSetup = &fakeSetup{}
		ta.setup.loaded, ta.setup.list, ta.agents.list, ta.tasks, ta.act.tasks = true, nil, nil, nil, nil
		ps.take(ta, "noagent", false, false)
		ta, _, _ = panelApp(t)
		ta.newThread(id)
		ta.settings.PilotModel = ""
		ps.take(ta, "nomodel", false, false)
		ta, _, tt := newAskApp(t, true, false)
		ta.tasksTip.loaded, ta.tasksTip.seen = true, true
		useModel(ta, providers.Anthropic, providers.DefaultModel)
		ta.newThread(id)
		ta.frameUntil(t, tt, "the keychain", func() bool { _, known := ta.askReady(); return known })
		ps.take(ta, "nokey", false, false)

		// A conversation of Automan's: running, then the person's message
		// it did not read yet, Attach and a message with pictures and the
		// screen, then one an agent handed over.
		ta, fp, id = panelApp(t)
		run := operator.Status{ID: "c-run", Device: id, Task: w.task, Started: now.Add(-40 * time.Second), Steps: 6, Cost: 0.04,
			Priced: true, TaskID: "t-run", Version: 1}
		showConv(ta, fp, run, convSteps(w, run.Started, "", ""))
		ps.take(ta, "running", false, false)
		ta.right.phone(id).open[threadRef{Conv: "c-run"}.key()+"/run:0"] = true
		ps.take(ta, "running-open", false, false)
		ta.settings.DeveloperMode = true
		ta.right.phone(id).tech[threadRef{Conv: "c-run"}.key()+"/run:0"] = true
		ps.take(ta, "devmode", false, false)
		ta.settings.DeveloperMode = false
		// In Full access, changed while it runs: the mode's step and a
		// step that ran without asking.
		full := run
		full.ID, full.TaskID, full.Mode, full.ModeSet = "c-full", "t-full", policy.ModeFull, true
		fullSteps := convSteps(w, run.Started, "", "")[:4]
		fullSteps = append(fullSteps, gateway.StepView{Index: 4, Text: "Changed the mode to Full access", Status: "settled", At: now.Add(-9 * time.Second)},
			gateway.StepView{Index: 5, Text: "Tapped “Pay”\nFull access: “Payments” not asked", Tool: "phone_tap", Args: `{"x":540,"y":1600}`, Status: "settled",
				At: now.Add(-4 * time.Second), Elapsed: time.Second})
		showConv(ta, fp, full, fullSteps)
		ta.right.phone(id).open[threadRef{Conv: "c-full"}.key()+"/run:0"] = true
		ps.take(ta, "perm-thread", false, false)
		// An agent with the file tools: the file its first message
		// attached, its file steps among the phone's, a question with the
		// change it would make, and the box with a file and pasted text.
		writeFiler(t, fp)
		files := run
		files.ID, files.TaskID, files.Files, files.Config = "c-files", "t-files", []string{"stores.csv"}, ta.pilotConfig()
		files.Config.Agent = "filer"
		files.Log = []operator.Step{{At: run.Started.Add(9 * time.Second), Tool: "read", Intent: "files/stores.csv", Status: "done"},
			{At: run.Started.Add(21 * time.Second), Tool: "write", Intent: "out/prices.csv", Status: "done"}}
		showConv(ta, fp, files, convSteps(w, run.Started, "", "")[:4])
		ta.right.phone(id).open[threadRef{Conv: "c-files"}.key()+"/run:0"] = true
		q := confirmQuestion("files-1", 3)
		q.TaskID = "c-files"
		ta.setNeeds([]gateway.NeedView{q})
		ps.take(ta, "files", false, false)
		ta.setNeeds(nil)
		fdr := ta.draftOf("c-files")
		fdr.files, fdr.pasted = []string{"/Users/kim/Documents/stores.xlsx"}, []string{strings.Repeat("x", operator.MaxPastedChars+1)}
		ta.ask.attach = true
		ps.take(ta, "files-box", false, false)
		ta.ask.attach = false
		fdr.files, fdr.pasted = nil, nil
		run.Version, run.Steering = 2, []runtime.Message{{ID: "m1", Text: w.more, At: now}}
		run.FollowUp = []runtime.Message{{ID: "m2", Text: w.reply, At: now}}
		showConv(ta, fp, run, convSteps(w, run.Started, w.steer, ""))
		ps.take(ta, "steer", false, false)
		ta.draftOf("c-run").text = w.more
		ps.take(ta, "steer-typing", false, false)
		ps.hover(ta, "steer-send-tip", locales.AskSend())
		ps.hover(ta, "steer-stop-tip", locales.TasksStop())
		ta.ask.sendMenu = true
		ps.take(ta, "steer-menu", false, false)
		ta.ask.sendMenu = false
		ta.draftOf("c-run").text = ""
		threeProviders(t, ta)
		ta.ask.model = true
		ps.take(ta, "steer-model", false, false)
		ta.ask.model = false
		ta.ask.attach = true
		ps.take(ta, "steer-attach", false, false)
		ta.ask.attach = false
		cd := ta.draftOf("c-run")
		cd.text, cd.screen, cd.pics = w.more, true, shotPictures(t)
		ps.take(ta, "steer-chips", false, false)
		cd.sent()
		said := convSteps(w, run.Started, w.steer, "")
		said[3].Args = `{"text":` + quoteJSON(w.steer) + `,"pictures":2}`
		run.Version, run.Steering, run.FollowUp = 3, []runtime.Message{{ID: "m1", Text: w.more, At: now, Details: json.RawMessage(`{"screen":true}`)}}, nil
		showConv(ta, fp, run, said)
		ps.take(ta, "steer-pictures", false, false)
		run.Version, run.Steering, run.By = 4, nil, "Claude Code"
		showConv(ta, fp, run, convSteps(w, run.Started, w.agentSays, "Claude Code"))
		ps.take(ta, "byagent", false, false)

		// How Automan's conversations end: its reply and a note to keep,
		// the reply quoted, and every other end.
		done := operator.Status{ID: "c-done", Device: id, Task: w.task, Started: now.Add(-3 * time.Minute), Ended: now.Add(-2 * time.Minute),
			End: runtime.Done, Summary: w.reply, Steps: 6, Cost: 0.05, Priced: true, Continuable: true, TaskID: "t-done", Version: 1,
			Suggested: []operator.Suggestion{{Kind: operator.Learned, Text: w.memory},
				{Kind: operator.Learned, Text: w.kept, Kept: &operator.Memory{Kind: operator.Learned, Text: w.kept}}}}
		showConv(ta, fp, done, convSteps(w, done.Started, "", ""))
		ps.take(ta, "done", false, false)
		dr = ta.draftOf(idOf(done))
		dr.quote(w.reply)
		ps.take(ta, "quote", false, false)
		dr.quotes = nil
		ta.ask.model = true
		ps.take(ta, "continue-model", false, false)
		ta.ask.model = false
		if err := fp.SetModel(idOf(done), ta.prov.list[ta.prov.find("deepseek")].LLM(ta.prov.list[ta.prov.find("deepseek")].Models[0])); err != nil {
			t.Fatal(err)
		}
		ps.take(ta, "switched", false, false)
		for _, e := range []struct {
			name    string
			end     runtime.End
			summary string
		}{{"stopped", runtime.Stopped, ""}, {"limit", runtime.StepLimit, ""}, {"refused", runtime.Refused, w.failed},
			{"failed", runtime.Failed, w.failed}, {"badkey", runtime.BadKey, "invalid x-api-key"},
			{"interrupted", runtime.Interrupted, ""}, {"cancelled", operator.Cancelled, ""}} {
			s := done
			s.ID, s.TaskID, s.End, s.Summary, s.Suggested = "c-"+e.name, "t-"+e.name, e.end, e.summary, nil
			steps := convSteps(w, done.Started, "", "")[:3]
			switch e.end {
			case runtime.BadKey:
				s.Continuable, s.Steps, s.Cost, s.Priced, steps = false, 0, 0, false, nil
			case operator.Cancelled:
				s.By = "Claude Code"
			}
			showConv(ta, fp, s, steps)
			ps.take(ta, e.name, false, false)
		}

		// A row of a batch task.
		fp.jobList = []operator.Job{{ID: "job1", Spec: operator.JobSpec{Title: "Check stores"}, State: operator.JobRunning}}
		ta.jobs.read = time.Time{}
		showConv(ta, fp, operator.Status{ID: "c-job", Device: id, Task: w.task, Job: "job1", Row: 3, Name: "East Dock",
			Started: now.Add(-time.Minute), Ended: now, End: runtime.Failed, Summary: w.failed}, nil)
		ps.take(ta, "job", false, false)

		// What a conversation asks of the person, in front of the box:
		// a question, and an app the rules block.
		ta, fp, id = panelApp(t)
		ask := operator.Status{ID: "c-ask", Device: id, Task: w.task, Started: now.Add(-66 * time.Second), Steps: 7, Cost: 0.03,
			Priced: true, TaskID: "t-ask", Version: 1, Waiting: operator.WaitApproval}
		steps := convSteps(w, ask.Started, "", "")
		steps = append(steps, gateway.StepView{Index: 50, Text: w.waiting, Tool: "ask_person", Status: "approval_pending", At: now})
		showConv(ta, fp, ask, steps)
		ta.setNeeds([]gateway.NeedView{{ID: "q1", Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", Agent: "Automan",
			TaskID: "t-ask", Title: w.question, Detail: "Automan · " + w.task, Rule: "Agent request",
			Created: now, Deadline: now.Add(time.Minute)}})
		ps.take(ta, "question", false, false)
		ta.setNeeds([]gateway.NeedView{{ID: "ub", Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", App: "Wise",
			Agent: "Claude Code", Title: "Open Wise?", Detail: "Claude Code · Bookkeeping", Rule: "Finance apps", Unblock: true,
			AllowTask: true, Created: now, Deadline: now.Add(time.Minute)}})
		ps.take(ta, "unblock", false, false)

		// A locked phone with nothing waiting: its PIN not saved, then
		// saved.
		ta, _, id = panelApp(t)
		ta.newThread(id)
		ta.devices[0].Status = gateway.DeviceLocked
		ps.take(ta, "locked-nopin", false, false)
		if err := ta.opt.PINs.Save(id, "2468"); err != nil {
			t.Fatal(err)
		}
		ta.pin.saved[id] = true
		ps.take(ta, "locked", false, false)

		// An outside agent's task: working, waiting for an approval, its
		// steps, the person's note to a denial, the answer, and how the
		// task ended after it.
		ta, _ = readyApp(t, fakeapi.OnePhone)
		ta.waitFor(t, "the task", func() bool { return ta.anyRunning() && len(ta.tasks[0].Steps) >= 2 })
		ps.take(ta, "busy", true, false)
		ta.waitFor(t, "the approval", func() bool { _, ok := ta.approval(); return ok })
		ps.take(ta, "approval", true, false)
		openRuns(ta.app, ta.sel)
		ps.take(ta, "ext-waiting", true, false)
		th := ta.threadOf(ta.sel)
		if th.task != nil {
			for _, s := range th.task.Steps {
				if ta.hasShot(s) {
					ta.previews[th.ref.key()+"/run:0/"+itoa(int64(s.Index))] = true
				}
			}
		}
		ps.take(ta, "shots", true, false)
		n, _ := ta.approval()
		ta.backDraft(ta.sel, ta.controlAt(*ta.device(ta.sel))).text = "Order the green one"
		ps.take(ta, "deny-note", true, false)
		clear(ta.previews)
		ta.decide(n, gateway.Deny, "")
		ta.waitFor(t, "the end", func() bool { tk := ta.taskOf(ta.sel); return tk != nil && !running(tk.State) })
		ps.take(ta, "ext-denied", true, false)

		ta, _ = readyApp(t, fakeapi.OnePhone)
		ta.waitFor(t, "the approval", func() bool { _, ok := ta.approval(); return ok })
		n, _ = ta.approval()
		ta.decide(n, gateway.AllowOnce, "")
		ps.take(ta, "answered", true, false)

		// An outside agent's task that failed, its steps' results, and
		// one that reads only.
		ta, _, id = panelApp(t)
		ext := gateway.TaskView{ID: "t-ext", DeviceID: id, DeviceName: "Pixel 9", Agent: "Claude Code", Title: w.task,
			State: gateway.TaskFailed, Started: now.Add(-2 * time.Minute), Ended: now.Add(-time.Minute)}
		for i, st := range []string{"settled", "uncertain", "blocked_by_policy", "approval_denied", "error"} {
			ext.Steps = append(ext.Steps, gateway.StepView{Index: i, Text: w.steps[i], Tool: "phone_tap", Status: st,
				At: ext.Started.Add(time.Duration(i+1) * 5 * time.Second)})
		}
		ta.tasks = append(ta.tasks, ext)
		ta.pickThread(id, threadRef{Task: ext.ID})
		openRuns(ta.app, id)
		ps.take(ta, "ext-failed", false, false)
		ro := ext
		ro.ID, ro.State, ro.Ended, ro.Steps = "t-ro", gateway.TaskWorking, time.Time{}, ext.Steps[:2]
		ro.Mode, ro.ModeFrom = policy.ModeReadOnly, policy.ModeFromTask
		ta.tasks = append(ta.tasks, ro)
		ta.pickThread(id, threadRef{Task: ro.ID})
		openRuns(ta.app, id)
		ps.take(ta, "readonly", false, false)

		// The phone's conversations.
		ta.right.phone(id).sheet = sheetHistory
		ps.take(ta, "history", true, false)

		// Three phones: a request of this phone and the line of another's,
		// the other phones' tasks, All phones, and a phone that is offline.
		ta, _ = readyApp(t, fakeapi.ThreePhones)
		ta.waitFor(t, "two approvals", func() bool { return len(ta.approvals()) == 2 })
		ps.take(ta, "multi", true, false)
		ps.take(ta, "others", true, false)
		ta.right.phone(ta.sel).othersOpen = true
		ps.take(ta, "others-open", true, false)
		sel := ta.sel
		ta.sel = allPhones
		ps.take(ta, "allphones", true, false)
		for _, d := range ta.devices {
			if d.Status == gateway.DeviceOffline {
				ta.sel = d.Info.ID
			}
		}
		ps.take(ta, "offline", true, false)
		ta.sel = sel

		// The person in control, a handoff, a new agent, and a phone
		// to unlock.
		for _, s := range []struct {
			name  string
			sc    fakeapi.Scenario
			ready func(ta *testApp) bool
		}{
			{"paused", fakeapi.Takeover, func(ta *testApp) bool { return len(ta.devices) > 0 && ta.devices[0].Status == "in_control" }},
			{"handoff", fakeapi.Handoff, func(ta *testApp) bool { return len(ta.needs) > 0 }},
			{"newagent", fakeapi.NewAgent, func(ta *testApp) bool { return len(ta.needs) > 0 }},
			{"unlock", fakeapi.Locked, func(ta *testApp) bool { return len(ta.needs) > 0 }},
		} {
			ta, _ = readyApp(t, s.sc)
			ta.waitFor(t, s.name, func() bool { return s.ready(ta) })
			ps.take(ta, s.name, true, false)
		}

		// Schedules: the list, a new one from the box's draft, one with
		// its last runs, and a run in the thread.
		ta, sp, _, id := newSchedApp(t)
		ta.tasksTip.loaded, ta.tasksTip.seen = true, true
		store := ta.opt.Schedules
		if _, err := store.Save(schedule.Schedule{Task: w.photos, Device: id, Repeat: schedule.Weekly,
			Days: []int{1}, Times: []string{"21:00"}, Paused: true}, now); err != nil {
			t.Fatal(err)
		}
		s, err := store.Save(schedule.Schedule{Task: w.sched, Device: id, Repeat: schedule.Daily, Times: []string{"08:00"},
			Condition: "it will rain tomorrow"}, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := ta.sched.sc.RunNow(s.ID, now, schedHost{ta.app}); err != nil {
			t.Fatal(err)
		}
		ta.waitFor(t, "the scheduled task", func() bool { return sp.running(id) })
		met := true
		sp.end(id, runtime.Done, w.schedReply, &met)
		sp.mu.Lock()
		st := sp.status[id]
		st.Continuable = true
		sp.status[id] = st
		sp.mu.Unlock()
		ta.waitFor(t, "the run", func() bool {
			s, _ := store.Get(s.ID)
			return len(s.Runs) > 0 && s.Runs[0].End != schedule.Running
		})
		ta.readSchedules()
		ps.take(ta, "sched-run", false, false)
		ta.right.phone(id).sheet = sheetSchedules
		ps.take(ta, "sched-list", false, false)
		ta.right.phone(id).sheet = ""
		ta.openSchedule(s.ID)
		ps.take(ta, "sched-edit", false, true)
		ta.sched.open = false
		ta.newThread(id)
		dr = ta.draftOf(newDraft(id))
		dr.text = w.sched
		ta.scheduleDraft(id, dr)
		ps.take(ta, "sched-new", false, true)
		ta.setDraftSchedule()
		ps.take(ta, "scheduled", false, false)
	}
}

// TestAskScreenshots writes Ask Automan's part of Settings › Agents and
// Providers, in each language and theme, to the folder AUTOMAN_SCREENSHOTS
// names.
func TestAskScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "ask-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, _, _ := newAskApp(t, true, true)
			// In a window tall enough to show all of it.
			tall := shotTester(t, ta, lang, dark, 1280, 1500)
			ta.openAskSettings()
			tall.Frame()
			tall.Frame()
			shot(tall, name("settings"))
			ta.openProvider(providers.Anthropic)
			tall.Frame()
			tall.Frame()
			shot(tall, name("providers"))
		}
	}
}

// threeProviders turns on Anthropic's, DeepSeek's and OpenAI's models, with
// keys, for the model's menu; Ask Automan's model stays.
func threeProviders(t *testing.T, ta *testApp) {
	t.Helper()
	cur := ta.settings.PilotModel
	for _, id := range []string{providers.Anthropic, "deepseek", "openai"} {
		saveTestKey(t, ta, id)
		pr := &ta.prov.list[ta.prov.find(id)]
		pr.On = true
		for i := range pr.Models {
			pr.Models[i].On = true
		}
	}
	ta.settings.PilotModel = cur
}

// composerShots draws the box of a new conversation on Pixel 9: empty, its
// model's menu with three providers' models and searched, its skills' menu
// without and with the person's skills, one of them unchecked, Attach's
// menu, and with pictures and the current screen.
func composerShots(t *testing.T, ps panelShooter, ta *testApp, fp *fakePilot, dr *draft, w panelWords) {
	t.Helper()
	threeProviders(t, ta)
	ta.ask.skills = true
	ps.take(ta, "skills-menu-none", false, false)
	ta.ask.skills = false
	for _, sk := range w.skills {
		writeSkill(t, fp, sk[0], sk[1], "Body.\n")
	}
	ta.skills.read = time.Time{}
	ps.take(ta, "idle", false, false)
	ta.ask.model = true
	ps.take(ta, "model-menu", false, false)
	ta.ask.mq = "gpt"
	ps.take(ta, "model-search", false, false)
	ta.ask.model, ta.ask.mq = false, ""
	ta.ask.skills = true
	ps.take(ta, "skills-menu", false, false)
	dr.skills = []string{w.skills[0][0]}
	ps.take(ta, "skills-menu-some", false, false)
	ta.ask.skills, dr.skills = false, nil
	ta.ask.attach = true
	ps.take(ta, "attach-menu", false, false)
	ta.ask.attach = false
	// The permission mode: its menu while the draft follows the default,
	// the button in each mode, and the menu with Full access chosen and
	// two ask rules.
	ta.ask.mode = true
	ps.take(ta, "perm", false, false)
	ta.ask.mode = false
	for _, m := range policy.Modes {
		dr.mode = m
		ps.take(ta, "perm-"+string(m), false, false)
	}
	base := ta.api.Rules().File
	if err := ta.api.SetRules(base, append(slices.Clone(base), ta.api.Rules().Templates[:2]...)); err != nil {
		t.Fatal(err)
	}
	ta.rules.lastLoad = time.Time{}
	ta.ask.mode = true
	ps.take(ta, "perm-full", false, false)
	ta.ask.mode, dr.mode = false, ""
	dr.text, dr.screen, dr.pics = w.task, true, shotPictures(t)
	ps.take(ta, "typing", false, false)
	dr.sent()
}

// shotPictures are two pictures of gradients on a draft.
func shotPictures(t *testing.T) []picture {
	t.Helper()
	var out []picture
	for i, from := range [][2]color.RGBA{{{255, 210, 122, 255}, {255, 122, 154, 255}}, {{122, 215, 255, 255}, {122, 140, 255, 255}}} {
		pic, why := loadPicture("pic"+itoa(int64(i)), gradientPNG(t, from[0], from[1]))
		if why != "" {
			t.Fatal(why)
		}
		out = append(out, pic)
	}
	return out
}

// gradientPNG is a picture of a gradient from one color to another, as a
// person's photo stands in for in the screenshots.
func gradientPNG(t *testing.T, from, to color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			f := float64(x+y) / 238
			mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-f) + float64(b)*f) }
			img.SetRGBA(x, y, color.RGBA{mix(from.R, to.R), mix(from.G, to.G), mix(from.B, to.B), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// quoteJSON is s as a JSON string.
func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
