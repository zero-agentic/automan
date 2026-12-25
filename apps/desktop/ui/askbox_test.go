package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// The box of Ask Automan and its conversations, with the fixture in
// ask_test.go.

// newAskApp is the demo with one phone and Ask Automan; idle stops the demo
// agent's task first, so that the phone is free, and keyed saves an API key
// for Anthropic before the first frame asks the keychain.
func newAskApp(t *testing.T, idle, keyed bool) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta := newTestApp(t, fakeapi.OnePhone)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices.Peek()) == 1 })
	if idle {
		id := ta.devices.Peek()[0].Info.ID
		if err := ta.api.Stop(id); err != nil {
			t.Fatal(err)
		}
		ta.waitFor(t, "the demo task to stop", func() bool {
			tk := taskOf(ta.tasks.Peek(), id)
			return tk == nil || !running(tk.State)
		})
	}
	if keyed {
		saveTestKey(t, ta, providers.Anthropic)
		useModel(ta, providers.Anthropic, providers.DefaultModel)
	}
	return ta, fp, newTester(t, ta.view, 1280, 820)
}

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

// showConv makes s the phone's conversation and shows it, its run's steps
// those given: the gateway's task of the run, as a thread reads it.
func showConv(ta *testApp, fp *fakePilot, s operator.Status, steps []gateway.StepView) {
	fp.mu.Lock()
	if s.Config.Model == "" {
		s.Config = ta.pilotConfig()
	}
	fp.status[s.Device] = s
	fp.mu.Unlock()
	if s.TaskID != "" {
		v := gateway.TaskView{ID: s.TaskID, DeviceID: s.Device, DeviceName: "Pixel 9", Agent: "Automan", Title: s.Task,
			State: gateway.TaskDone, Started: s.Started, Ended: s.Ended, Steps: steps}
		switch {
		case s.Waiting != "":
			v.State = gateway.TaskWaiting
		case s.Running():
			v.State = gateway.TaskWorking
		}
		ta.right.reads[s.TaskID] = &taskRead{ok: true, version: s.Version, view: v}
		ta.right.read.Set(ta.right.read.Peek() + 1)
	}
	ta.pilotChanged()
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

// quoteJSON is s as a JSON string.
func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestAskAutomanSetupAndKey(t *testing.T) {
	ta, _, tt := newAskApp(t, true, false)
	// No model: the box sends the person to choose one.
	frameUntil(t, ta, tt, "Choose a model in Settings › Agents")
	if tt.HasText("Start") {
		t.Errorf("Start shows without a model: %q", tt.Texts())
	}
	if err := tt.Click("Choose a model in Settings › Agents"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.page.Peek() != pageSettings || ta.settingsSec.Peek() != secAgents {
		t.Fatalf("the setup link opened page %v, section %v", ta.page, ta.settingsSec.Peek())
	}
	frameUntil(t, ta, tt, "No models available")

	// A model without its key: the box sends the person to the provider.
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	ta.page.Set(pagePhones)
	frameUntil(t, ta, tt, "Add an API key in Settings › Providers")
	if err := tt.Click("Add an API key in Settings › Providers"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.page.Peek() != pageSettings || ta.settingsSec.Peek() != secProviders || ta.prov.shown.Peek() != providers.Anthropic {
		t.Fatalf("the setup link opened page %v, section %v, provider %q", ta.page, ta.settingsSec.Peek(), ta.prov.shown.Peek())
	}
	ta.waitFor(t, "the key's field", func() bool {
		ta.sync()
		tt.Frame()
		_, ok := tt.AccessNamed("API key")
		return ok
	})
	if err := tt.Click("API key"); err != nil {
		t.Fatal(err)
	}
	tt.Type("sk-ant-secret")
	tt.Frame()
	if tt.HasText("sk-ant-secret") {
		t.Errorf("the key shows as typed: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEnter)
	frameUntil(t, ta, tt, "Saved")
	key, err := ta.opt.Auth.Get(context.Background(), providers.Anthropic)
	if err != nil || key != "sk-ant-secret" {
		t.Fatalf("keychain has %q, %v", key, err)
	}

	// Back on the phone, the box offers to start, with the model whose menu
	// says a task's limits.
	ta.page.Set(pagePhones)
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("Claude Opus 5.6"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Up to 100 steps · 20 minutes · US$2.00 a task")
	tt.Key(0, mg.KeyEscape)

	// Turning the provider off leaves no model.
	ta.setProviderOn(providers.Anthropic, false)
	frameUntil(t, ta, tt, "Choose a model in Settings › Agents")
}

func TestAskAutomanStartAndStop(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	ta.settings.Update(func(s *Settings) { s.PilotMaxSteps = 50 })
	id := ta.devices.Peek()[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Check the battery level")
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(fp.started) != 1 {
		t.Fatalf("started %v", fp.started)
	}
	st := fp.started[0]
	if st.device != id || st.task != "Check the battery level" || st.cfg.API != ai.APIAnthropicMessages ||
		st.cfg.Model != providers.DefaultModel || st.cfg.MaxSteps != 50 || st.cfg.MaxTime != operator.DefaultMaxTime {
		t.Errorf("started %+v", st)
	}
	if nd := ta.draftOf(newDraft(id)); nd.text.Peek() != "" {
		t.Errorf("the field kept %q", nd.text.Peek())
	}
	for _, want := range []string{"Message for Automan", "3 steps · US$0.12", "Check the battery level"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	// Esc in the box stops it, as its Stop does.
	if err := tt.Click("Message for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, mg.KeyEscape)
	ta.waitFor(t, "the pilot to stop", func() bool { return len(fp.stops()) == 1 })
	frameUntil(t, ta, tt, "Stopped")
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if tt.HasText("Stopped") || !ta.threadOf(id).ref.empty() {
		t.Errorf("New conversation left the task: %q", tt.Texts())
	}
}

// Current screen, in Attach, makes the box ask about what the phone shows:
// the screen explained when the box is empty, else what was typed.
func TestAskAutomanAboutTheScreen(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	screen := func() {
		t.Helper()
		frameUntil(t, ta, tt, "Attach")
		if err := tt.Click("Attach"); err != nil {
			t.Fatal(err)
		}
		frameUntil(t, ta, tt, "Current screen")
		if err := tt.Click("Current screen"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("Ask"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	screen()
	if len(fp.started) != 1 || !fp.started[0].extra.Screen || fp.started[0].task != "Explain what the phone shows." {
		t.Fatalf("started %+v", fp.started)
	}
	frameUntil(t, ta, tt, "About the screen") // the chip on the question
	fp.stop(id)
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Which order is the cheapest?")
	tt.Frame()
	screen()
	if len(fp.started) != 2 || !fp.started[1].extra.Screen || fp.started[1].task != "Which order is the cheapest?" {
		t.Fatalf("started %+v", fp.started)
	}
	if nd := ta.draftOf(newDraft(id)); nd.text.Peek() != "" || nd.screen.Peek() {
		t.Errorf("the box kept %q, screen %v", nd.text.Peek(), nd.screen.Peek())
	}
}

func TestAskAutomanStopAllStopsIt(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	ta.stopAll()
	ta.waitFor(t, "Stop all to reach the pilot", func() bool { return len(fp.stops()) == 1 })
}

// The box of another thread has the Stop of the conversation that runs on
// the phone.
func TestAskAutomanStopFromAnotherThread(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, locales.AskBusy("Automan", ta.devices.Peek()[0].Info.Name))
	if err := tt.Click(locales.TasksStop()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the pilot to stop", func() bool { return len(fp.stops()) == 1 })
}

// TestAskAutomanWaitsForAnotherAgent: while another agent's task runs on
// the phone, the box says so and offers that task's Stop, not Start.
func TestAskAutomanWaitsForAnotherAgent(t *testing.T) {
	ta, _, tt := newAskApp(t, false, true)
	ta.draftOf(newDraft(ta.devices.Peek()[0].Info.ID)).text.Set("Open Clock")
	frameUntil(t, ta, tt, "is using Pixel 9 now")
	if _, ok := tt.AccessNamed("Start"); ok {
		t.Errorf("Start while another agent works: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(mg.RoleButton, locales.TasksStop()); !ok {
		t.Errorf("no Stop of the other agent's task: %q", tt.Texts())
	}
}

func TestAskAutomanOff(t *testing.T) {
	ta, _, tt := newAskApp(t, true, true)
	frameUntil(t, ta, tt, "Start")
	ta.settings.Update(func(s *Settings) { s.AskAutoman = false })
	tt.Frame()
	if tt.HasText("Task for Automan") || tt.HasText("Ask Automan") {
		t.Errorf("the box shows while off: %q", tt.Texts())
	}
}

func TestAskAutomanSteerAndContinue(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Pick a color")
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")

	// A message while it works waits above the box, sent now or when done,
	// until Automan reads it; ⌥↑ takes the person's back into the box.
	if err := tt.Click("Message for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Use the red one")
	tt.Frame()
	if err := tt.Click("Send now"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Use the red one")
	s, _ := fp.get(id)
	dr := ta.draftOf(s.ID)
	if len(s.Steering) != 1 || s.Steering[0].Text != "Use the red one" || dr.text.Peek() != "" {
		t.Fatalf("steering: %+v, box %q", s.Steering, dr.text.Peek())
	}
	dr.text.Set("Then say which")
	tt.Frame()
	// Send's right-click offers the other way to send.
	send, ok := tt.AccessByRole(mg.RoleButton, "Send now")
	if !ok {
		t.Fatalf("no Send now in %q", tt.Texts())
	}
	tt.RightClickAt(mg.Point{X: send.Bounds.X + send.Bounds.W/2, Y: send.Bounds.Y + send.Bounds.H/2})
	tt.Frame()
	if err := tt.Click("Send when done"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, locales.AskQueueTakeAll())
	if s, _ := fp.get(id); len(s.FollowUp) != 1 || s.FollowUp[0].Text != "Then say which" {
		t.Fatalf("follow-up: %+v", s.FollowUp)
	}
	dr.text.Set("draft")
	tt.Frame()
	if err := tt.Click(locales.AskQueueTakeAll()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s, _ := fp.get(id); len(s.Steering)+len(s.FollowUp) != 0 || dr.text.Peek() != "Use the red one\n\nThen say which\n\ndraft" {
		t.Fatalf("after Take all back: %+v, box %q", s, dr.text.Peek())
	}
	dr.text.Set("Use the blue one")
	tt.Frame()
	if err := tt.Click("Send now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Stop gives the person's queued message back to the box.
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the pilot to stop", func() bool { return len(fp.stops()) == 1 })
	ta.waitFor(t, "the message back in the box", func() bool { tt.Frame(); return dr.text.Peek() == "Use the blue one" })
	if s, _ := fp.get(id); len(s.Returned) != 0 {
		t.Fatalf("returned after the box took them: %+v", s.Returned)
	}
	dr.text.Set("")

	// Once it stopped, Continue goes on with the same task.
	frameUntil(t, ta, tt, "Next message for Automan")
	if err := tt.Click("Next message for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Now the green one")
	tt.Frame()
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	if len(fp.cont) != 1 || fp.cont[0] != "Now the green one" {
		t.Fatalf("continued with %q", fp.cont)
	}
}

// TestAskAutomanQuote: on a task that ended, the menu of Automan's reply has
// Quote, which needs a selection, before Copy and Select All. The passages
// it quotes wait above Continue's field, each with a button that takes it
// out, and go with Continue, even without words; they stay with their
// conversation. Automan's own words about a limit or an error offer
// no Quote, and neither does a runner that takes no quotes.
func TestAskAutomanQuote(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	const reply = "Battery at 82%, charging. Low Power Mode is off."
	ended := func(end runtime.End, shown string) {
		t.Helper()
		if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Check the battery level"}); err != nil {
			t.Fatal(err)
		}
		fp.end(id, end, reply)
		frameUntil(t, ta, tt, shown)
	}
	menuOn := func(s string) []string {
		t.Helper()
		if err := tt.RightClick(s); err != nil {
			t.Fatal(err)
		}
		return tt.Menu()
	}
	quote := func() {
		t.Helper()
		if m := menuOn(reply); len(m) == 0 || m[0] != "Quote" {
			t.Fatalf("menu %q", m)
		}
		if err := tt.ChooseMenuItem("Quote"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	selectAll := func() {
		t.Helper()
		if m := menuOn(reply); len(m) == 0 {
			t.Fatal("no menu on the reply")
		}
		if err := tt.ChooseMenuItem("Select All"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	quoted := func() []string {
		var out []string
		for _, s := range tt.Texts() {
			if q, ok := strings.CutPrefix(s, "Quoted from Automan's reply: "); ok {
				out = append(out, q)
			}
		}
		return out
	}
	ended(runtime.Done, reply)

	// Without a selection, Quote is there but cannot be chosen.
	if m := menuOn(reply); !slices.Equal(m, []string{"Quote", "-", "Copy", "-", "Select All"}) {
		t.Fatalf("menu %q", m)
	}
	if err := tt.ChooseMenuItem("Quote"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("Quote without a selection: %v", err)
	}
	if err := tt.ChooseMenuItem("Select All"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Quote takes what is selected above the field, which takes the focus
	// for the words that go with it.
	quote()
	if q := quoted(); !slices.Equal(q, []string{reply}) {
		t.Fatalf("quoted %q", q)
	}
	if !tt.Focused("Next message for Automan") {
		t.Error("Continue's field is not focused after Quote")
	}
	if _, ok := tt.AccessNamed("Remove quote “" + reply + "”"); !ok {
		t.Errorf("no Remove quote button for %q", reply)
	}

	// A passage dragged over is another quote; the same passage again is not.
	r, ok := tt.Find(reply)
	if !ok {
		t.Fatalf("no reply in %q", tt.Texts())
	}
	y := r.Y + 6
	tt.Press(mg.Point{X: r.X + 1, Y: y}, 0)
	tt.MoveTo(mg.Point{X: r.X + r.W/3, Y: y})
	tt.Release(mg.Point{X: r.X + r.W/3, Y: y})
	tt.Frame()
	tt.RightClickAt(mg.Point{X: r.X + 4, Y: y}) // in the selection, which stays
	if err := tt.ChooseMenuItem("Quote"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	q := quoted()
	if len(q) != 2 || q[0] != reply || q[1] == "" || q[1] == reply || !strings.HasPrefix(reply, q[1]) {
		t.Fatalf("quoted %q after a drag", q)
	}
	part := q[1]
	selectAll()
	quote()
	if q := quoted(); !slices.Equal(q, []string{reply, part}) {
		t.Fatalf("quoted %q after the reply again", q)
	}

	// Its button takes a passage out.
	if err := tt.Click("Remove quote “" + part + "”"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if q := quoted(); !slices.Equal(q, []string{reply}) {
		t.Fatalf("quoted %q after Remove", q)
	}

	// Continue goes on with the quotes alone, and drops them.
	if b, ok := tt.AccessNamed("Continue"); !ok || b.Disabled {
		t.Fatalf("Continue with a quote and no words: %+v, %v", b, ok)
	}
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	if texts, quotes := fp.continued(); !slices.Equal(texts, []string{""}) || len(quotes) != 1 || !slices.Equal(quotes[0], []string{reply}) {
		t.Fatalf("continued with %q and %q", texts, quotes)
	}
	if s, _ := fp.get(id); len(ta.draftOf(s.ID).quotes.Peek()) != 0 {
		t.Fatalf("quotes after Continue: %q", ta.draftOf(s.ID).quotes.Peek())
	}

	// With words, Continue takes both.
	fp.end(id, runtime.Done, reply)
	frameUntil(t, ta, tt, reply)
	if len(quoted()) != 0 {
		t.Fatalf("a new reply shows the last one's quotes: %q", quoted())
	}
	selectAll()
	quote()
	tt.Type("Is that enough for today?")
	tt.Frame()
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	if texts, quotes := fp.continued(); len(texts) != 2 || texts[1] != "Is that enough for today?" || !slices.Equal(quotes[1], []string{reply}) {
		t.Fatalf("continued with %q and %q", texts, quotes)
	}

	// They stay with their conversation: a new one, and another task, show
	// none.
	selectAndQuote := func() {
		t.Helper()
		selectAll()
		quote()
		if len(quoted()) != 1 {
			t.Fatalf("quoted %q", quoted())
		}
	}
	fp.end(id, runtime.Done, reply)
	frameUntil(t, ta, tt, reply)
	selectAndQuote()
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if len(quoted()) != 0 {
		t.Fatalf("a new conversation shows the last one's quotes: %q", quoted())
	}
	ended(runtime.Failed, reply)
	selectAndQuote()
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Check the storage"}); err != nil {
		t.Fatal(err)
	}
	fp.end(id, runtime.Done, reply)
	frameUntil(t, ta, tt, "Check the storage")
	if len(quoted()) != 0 {
		t.Fatalf("another task shows the last one's quotes: %q", quoted())
	}

	// Automan's own words about a limit or an error are no reply to quote.
	for _, c := range []struct {
		end   runtime.End
		shown string
	}{
		{runtime.StepLimit, locales.AskLimitSteps(ta.pilotConfig().MaxSteps)},
		{runtime.Error, reply},
	} {
		ended(c.end, c.shown)
		if m := menuOn(c.shown); slices.Contains(m, "Quote") {
			t.Errorf("%s: menu %q", c.end, m)
		}
		tt.CloseMenu()
	}
}

// TestQuotedStep: the step of a message that quoted Automan's reply shows the
// passages above the message on the task card; a message of quotes alone
// says the person quoted the reply. quotedstep_test.go has Activity and
// Watch replay.
func TestQuotedStep(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	const q1, q2 = "Battery at 82%, charging.", "Low Power Mode is off."
	tv := quotedTask(q1, q2)
	tt := newTester(t, func() {
		ta.runSteps(func() ([]stepEntry, int) { return ta.stepEntries(tv, nil, true, nil) }, tv.ID, mg.NewSet[string](), func() bool { return false })
	}, 900, 900)
	tt.Frame()
	quoteAbove(t, tt, q1, "You said: “Is that enough?”")
	quoteAbove(t, tt, q2, "You quoted Automan's reply")
	if n := strings.Count(strings.Join(tt.Texts(), "\n"), "Quoted from Automan's reply: "+q1); n != 2 {
		t.Errorf("%q quoted %d times, want 2: %q", q1, n, tt.Texts())
	}
}

// quotedTask is a task with two messages that quoted Automan's reply.
func quotedTask(q1, q2 string) gateway.TaskView {
	return gateway.TaskView{ID: "t1", Title: "Check the battery level", State: gateway.TaskDone, Agent: "Automan",
		Started: time.Now().Add(-time.Minute), Steps: []gateway.StepView{
			{Index: 1, Tool: "phone_observe", Text: "Looked at the screen", Status: "settled"},
			{Index: 2, Tool: gateway.PersonStep, Text: "You said: “Is that enough?”", Status: "settled", Quotes: []string{q1}},
			{Index: 3, Tool: gateway.PersonStep, Text: "You quoted Automan's reply", Status: "settled", Quotes: []string{q1, q2}},
		}}
}

// quoteAbove checks that a quote shows above the text of its message.
func quoteAbove(t *testing.T, tt *mg.Tester, quote, text string) {
	t.Helper()
	qr, ok := tt.Find("Quoted from Automan's reply: " + quote)
	tr, ok2 := tt.Find(text)
	if !ok || !ok2 {
		t.Fatalf("no %q or %q in %q", quote, text, tt.Texts())
	}
	if qr.Y+qr.H > tr.Y+1 {
		t.Errorf("the quote %q (%v) is not above %q (%v)", quote, qr, text, tr)
	}
}

func TestAskAutomanServices(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, false)
	today := time.Now().Format(time.DateOnly)
	cp := &checkingPilot{fakePilot: fp, rows: []runtime.UsageRow{
		{Day: today, Provider: "deepseek", Model: "deepseek-flash", Requests: 3, Input: 40_000, Output: 1_000, Cost: 0.0123},
	}}
	ta.app.opt.Pilot = cp
	saveTestKey(t, ta, "deepseek")
	useModel(ta, "deepseek", "deepseek-flash")

	// The box names the model, and its menu the provider and what it used
	// today.
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("deepseek-flash"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Today: 41,000 tokens · US$0.012")
	if !tt.HasText("DeepSeek") {
		t.Errorf("no provider: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)

	// Settings › Agents: the model picked, with its provider, and usage.
	ta.openAskSettings()
	frameUntil(t, ta, tt, "Usage")
	for _, want := range []string{"deepseek-flash", "Last 7 days", "3 requests · 41,000 tokens · US$0.012"} {
		if !tt.HasText(want) {
			t.Errorf("no %q: %q", want, tt.Texts())
		}
	}
}

// TestComposerToolbarFits: the box's toolbar keeps its buttons in one row
// inside the box in every language and at every width, the model's long
// name cut short rather than pushing Start out: 開始 (Start) once went past
// the box's right edge in Japanese.
func TestComposerToolbarFits(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(langShort(lang), func(t *testing.T) {
			ta, _, tt, _ := newSchedApp(t) // with Schedule…, as most have it
			inLanguage(t, lang, tt)
			model := "a-model-automan-has-no-prices-for-with-a-long-name"
			useModel(ta, providers.Anthropic, model)
			for _, w := range []int{1040, 1280, 1920} {
				tt.Resize(float32(w), 900)
				frameUntil(t, ta, tt, locales.AskStart())
				box, ok := tt.AccessByRole(mg.RoleGroup, locales.AskTitle())
				if !ok {
					t.Fatalf("width %d: no box", w)
				}
				var prev mg.Rect
				for _, name := range []string{locales.ComposerAttach(), locales.ComposerSkills(), locales.SchedButton(), model, locales.AskStart()} {
					b, ok := tt.AccessByRole(mg.RoleButton, name)
					switch {
					case !ok:
						t.Errorf("width %d: no %q", w, name)
					case b.Bounds.X+b.Bounds.W > box.Bounds.X+box.Bounds.W || b.Bounds.X < prev.X+prev.W:
						t.Errorf("width %d: %q %v is not after %v inside the box %v", w, name, b.Bounds, prev, box.Bounds)
					case prev.W > 0 && b.Bounds.Y != prev.Y && b.Bounds.Y+b.Bounds.H/2 != prev.Y+prev.H/2:
						t.Errorf("width %d: %q %v is not in the row of %v", w, name, b.Bounds, prev)
					}
					prev = b.Bounds
				}
			}
		})
	}
}

// TestAskAutomanInterrupted: a task that Automan's closing cut short shows
// as Interrupted, a title with no reason, and goes on with Continue, or a
// new conversation takes its place.
func TestAskAutomanInterrupted(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	now := time.Now()
	fp.mu.Lock()
	fp.status[id] = operator.Status{Device: id, Task: "Check the battery level", Config: ta.pilotConfig(),
		Started: now, Ended: now, End: runtime.Interrupted, Continuable: true, TaskID: "t1"}
	fp.mu.Unlock()
	frameUntil(t, ta, tt, "Interrupted")
	frameUntil(t, ta, tt, "Next message for Automan")
	frameUntil(t, ta, tt, "Continue")
	if title, reason := pilotEnd(operator.Status{End: runtime.Interrupted}); title != "Interrupted" || reason != "" {
		t.Errorf("title %q, reason %q", title, reason)
	}
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Start")
	if tt.HasText("Interrupted") {
		t.Errorf("Interrupted in a new conversation: %q", tt.Texts())
	}
}

// Automan's reply reads as Markdown; Copy under it copies its source and
// says Copied for a moment.
func TestReplyCopy(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	frameUntil(t, ta, tt, "Start")
	const reply = "Battery at **82%**, charging."
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Check the battery level"}); err != nil {
		t.Fatal(err)
	}
	fp.end(id, runtime.Done, reply)
	frameUntil(t, ta, tt, "Battery at 82%, charging.")
	if tt.HasText(reply) {
		t.Errorf("the reply shows its Markdown: %q", tt.Texts())
	}
	press(t, tt, "Copy")
	tt.Frame()
	if _, ok := tt.AccessByRole(mg.RoleButton, "Copied"); !ok || tt.Clipboard() != reply {
		t.Fatalf("copied %q, Copied shown %v", tt.Clipboard(), ok)
	}
	tt.Advance(copiedFor)
	tt.Frame()
	if _, ok := tt.AccessByRole(mg.RoleButton, "Copy"); !ok {
		t.Error("Copy does not come back")
	}
}

// TestComposerResize: dragging the box's top edge makes its words taller
// or shorter, within two lines and most of the window, and keeps the
// height in the settings; a double click gives them their own height back.
func TestComposerResize(t *testing.T) {
	ta, _, tt := newAskApp(t, true, true)
	frameUntil(t, ta, tt, locales.AskStart())
	box := func() mg.Rect {
		t.Helper()
		b, ok := tt.AccessByRole(mg.RoleGroup, locales.AskTitle())
		if !ok {
			t.Fatal("no box")
		}
		return b.Bounds
	}
	drag := func(dy float32) {
		t.Helper()
		b := box()
		x, y := b.X+b.W/2, b.Y
		tt.MoveTo(mg.Point{X: x, Y: y})
		tt.Frame()
		if tt.Cursor() != s.CursorResizeNS {
			t.Fatalf("the cursor on the top edge is %v", tt.Cursor())
		}
		tt.Press(mg.Point{X: x, Y: y}, 0)
		tt.Frame()
		for i := 1; i <= 4; i++ {
			tt.MoveTo(mg.Point{X: x, Y: y + dy*float32(i)/4})
			tt.Frame()
		}
		tt.Release(mg.Point{X: x, Y: y + dy})
		tt.Frame()
		tt.Frame()
	}
	var reported Settings
	ta.opt.OnSettings = func(_, s Settings) { reported = s }
	fieldH := func() float32 {
		t.Helper()
		f, ok := tt.AccessByRole(mg.RoleTextField, locales.AskField())
		if !ok {
			t.Fatal("no text field")
		}
		return f.Bounds.H
	}
	if h := fieldH(); h < composerMinHeight-2 {
		t.Fatalf("default composer text area height = %v, want at least ~%v (two lines)", h, composerMinHeight)
	}
	before := box()
	drag(-120)
	if h := box().H; h < before.H+110 || ta.settings.Peek().ComposerHeight == 0 || reported.ComposerHeight != ta.settings.Peek().ComposerHeight {
		t.Fatalf("taller: %v → %v, setting %v, reported %v", before.H, h, ta.settings.Peek().ComposerHeight, reported.ComposerHeight)
	}
	drag(400)
	if ta.settings.Peek().ComposerHeight != composerMinHeight {
		t.Errorf("shorter than two lines: %v", ta.settings.Peek().ComposerHeight)
	}
	b := box()
	tt.ClickAt(mg.Point{X: b.X + b.W/2, Y: b.Y})
	tt.ClickCount(mg.Point{X: b.X + b.W/2, Y: b.Y}, 2)
	tt.Frame()
	if ta.settings.Peek().ComposerHeight != 0 || box().H != before.H {
		t.Errorf("after a double click: setting %v, height %v, want %v", ta.settings.Peek().ComposerHeight, box().H, before.H)
	}
}
