package ui

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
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
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/schedule"
)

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
	ps.shoot(ta, name, live, whole, "", nil)
}

// takeAfter is take with a callback run on the tester after initial frames
// (for opening component-local popovers/menus before capturing).
func (ps panelShooter) takeAfter(ta *testApp, name string, live, whole bool, after func(tt *mg.Tester)) {
	ps.t.Helper()
	ps.shoot(ta, name, live, whole, "", after)
}

// hover is take with the pointer resting on the button named button, its
// tooltip showing.
func (ps panelShooter) hover(ta *testApp, name, button string) {
	ps.t.Helper()
	ps.shoot(ta, name, false, false, button, nil)
}

func (ps panelShooter) shoot(ta *testApp, name string, live, whole bool, hover string, after func(tt *mg.Tester)) {
	t := ps.t
	t.Helper()
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		tt := shotTester(t, ta, ps.lang, dark, 1280, 820)
		for range 8 {
			if live {
				ta.sync()
			} else {
				ta.drain()
			}
			tt.Frame()
			time.Sleep(10 * time.Millisecond)
		}
		if after != nil {
			after(tt)
			if live {
				ta.sync()
			} else {
				ta.drain()
			}
			settle(tt)
		}
		if hover != "" {
			b, ok := tt.AccessByRole(mg.RoleButton, hover)
			if !ok {
				t.Fatalf("no %q in %q", hover, tt.Texts())
			}
			tt.MoveTo(b.Bounds.Center())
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
	ta.waitFor(t, "the key", func() bool { tt.Frame(); return mg.Untrack(func() bool { ready, _ := ta.askReady(); return ready }) })
	ta.phone.tasksSeen.Set(true)
	return ta, fp, ta.devices.Peek()[0].Info.ID
}

// readyApp is a scenario of the fake with Automan's model and key ready.
func readyApp(t *testing.T, s fakeapi.Scenario) (*testApp, *fakePilot) {
	t.Helper()
	ta := newTestApp(t, s)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	saveTestKey(t, ta, providers.Anthropic)
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the key", func() bool { tt.Frame(); return mg.Untrack(func() bool { ready, _ := ta.askReady(); return ready }) })
	ta.phone.tasksSeen.Set(true)
	return ta, fp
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
		ta.phone.tasksSeen.Set(false)
		ps.take(ta, "phonetasks", false, false)
		ta.phone.tasksSeen.Set(true)
		dr := ta.draftOf(newDraft(id))
		composerShots(t, ps, ta, fp, dr, w)
		dr.screen.Set(true)
		ps.take(ta, "askscreen", false, false)
		dr.screen.Set(false)
		fp.startErr = errors.New("the phone did not answer")
		dr.text.Set(w.task)
		ta.startConversation(ta.device(id), dr, nil, dr.extra())
		ps.take(ta, "starterr", false, false)
		fp.startErr = nil
		dr.text.Set("")
		dr.err.Set("")
		dr.screen.Set(true)
		ta.startConversation(ta.device(id), dr, nil, dr.extra())
		ps.take(ta, "askscreen-sent", false, false)

		// No agent connected yet, no model, no key.
		ta, _, id = panelApp(t)
		ta.newThread(id)
		ta.app.api = noAgents{ta.api}
		ta.opt.AgentSetup = &fakeSetup{}
		ta.agents.setup.Set(setupList{Loaded: true})
		ta.agents.gw.Set(agentList{Loaded: true})
		ta.load(nil, nil, nil, false, true, false)
		ta.history.Set(nil)
		ps.take(ta, "noagent", false, false)
		ta, _, _ = panelApp(t)
		ta.newThread(id)
		ta.settings.Update(func(s *Settings) { s.PilotModel = "" })
		ps.take(ta, "nomodel", false, false)
		ta, _, tt := newAskApp(t, true, false)
		ta.phone.tasksSeen.Set(true)
		useModel(ta, providers.Anthropic, providers.DefaultModel)
		ta.newThread(id)
		ta.waitFor(t, "the keychain", func() bool { tt.Frame(); return mg.Untrack(func() bool { _, known := ta.askReady(); return known }) })
		ps.take(ta, "nokey", false, false)

		// A conversation of Automan's: running, then the person's message
		// it did not read yet, Attach and a message with pictures and the
		// screen, then one an agent handed over.
		ta, fp, id = panelApp(t)
		run := operator.Status{ID: "c-run", Device: id, Task: w.task, Started: now.Add(-40 * time.Second), Steps: 6, Cost: 0.04,
			Priced: true, TaskID: "t-run", Version: 1}
		showConv(ta, fp, run, convSteps(w, run.Started, "", ""))
		ps.take(ta, "running", false, false)
		ta.right.phone(id).open.Add(threadRef{Conv: "c-run"}.key() + "/run:0")
		ps.take(ta, "running-open", false, false)
		ta.settings.Update(func(s *Settings) { s.DeveloperMode = true })
		ta.right.phone(id).tech.Add(threadRef{Conv: "c-run"}.key() + "/run:0")
		ps.take(ta, "devmode", false, false)
		ta.settings.Update(func(s *Settings) { s.DeveloperMode = false })
		// In Full access, changed while it runs: the mode's step and a
		// step that ran without asking.
		full := run
		full.ID, full.TaskID, full.Mode, full.ModeSet = "c-full", "t-full", policy.ModeFull, true
		fullSteps := convSteps(w, run.Started, "", "")[:4]
		fullSteps = append(fullSteps, gateway.StepView{Index: 4, Text: "Changed the mode to Full access", Status: "settled", At: now.Add(-9 * time.Second)},
			gateway.StepView{Index: 5, Text: "Tapped “Pay”\nFull access: “Payments” not asked", Tool: "phone_tap", Args: `{"x":540,"y":1600}`, Status: "settled",
				At: now.Add(-4 * time.Second), Elapsed: time.Second})
		showConv(ta, fp, full, fullSteps)
		ta.right.phone(id).open.Add(threadRef{Conv: "c-full"}.key() + "/run:0")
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
		ta.right.phone(id).open.Add(threadRef{Conv: "c-files"}.key() + "/run:0")
		q := confirmQuestion("files-1", 3)
		q.TaskID = "c-files"
		ta.show(q)
		ps.take(ta, "files", false, false)
		ta.show()
		fdr := ta.draftOf("c-files")
		fdr.files.Set([]string{"/Users/kim/Documents/stores.xlsx"})
		fdr.pasted.Set([]string{strings.Repeat("x", operator.MaxPastedChars+1)})
		ps.takeAfter(ta, "files-box", false, false, func(tt *mg.Tester) { press(t, tt, locales.ComposerAttach()) })
		fdr.files.Set(nil)
		fdr.pasted.Set(nil)
		run.Version, run.Steering = 2, []runtime.Message{{ID: "m1", Text: w.more, At: now}}
		run.FollowUp = []runtime.Message{{ID: "m2", Text: w.reply, At: now}}
		showConv(ta, fp, run, convSteps(w, run.Started, w.steer, ""))
		ps.take(ta, "steer", false, false)
		ta.draftOf("c-run").text.Set(w.more)
		ps.take(ta, "steer-typing", false, false)
		ps.hover(ta, "steer-send-tip", locales.AskSend())
		ps.hover(ta, "steer-stop-tip", locales.TasksStop())
		ps.takeAfter(ta, "steer-menu", false, false, func(tt *mg.Tester) {
			b, ok := tt.AccessByRole(mg.RoleButton, locales.AskSend())
			if ok {
				tt.RightClickAt(b.Bounds.Center())
			}
		})
		ta.draftOf("c-run").text.Set("")
		threeProviders(t, ta)
		ps.takeAfter(ta, "steer-model", false, false, func(tt *mg.Tester) {
			press(t, tt, ta.modelName(ta.pilotConfig().Provider, ta.pilotConfig().Model))
		})
		ps.takeAfter(ta, "steer-attach", false, false, func(tt *mg.Tester) { press(t, tt, locales.ComposerAttach()) })
		cd := ta.draftOf("c-run")
		cd.text.Set(w.more)
		cd.screen.Set(true)
		cd.pics.Set(shotPictures(t))
		ps.take(ta, "steer-chips", false, false)
		cd.sent()
		said := convSteps(w, run.Started, w.steer, "")
		said[3].Args = `{"text":` + strconv.Quote(w.steer) + `,"pictures":2}`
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
		dr = ta.draftOf(done.ID)
		dr.quote(w.reply)
		ps.take(ta, "quote", false, false)
		dr.quotes.Set(nil)
		ps.takeAfter(ta, "continue-model", false, false, func(tt *mg.Tester) {
			press(t, tt, ta.modelName(ta.pilotConfig().Provider, ta.pilotConfig().Model))
		})
		ds, _ := ta.prov.list.Peek().Find("deepseek")
		if err := fp.SetModel(done.ID, ds.LLM(ds.Models[0])); err != nil {
			t.Fatal(err)
		}
		ta.pilotChanged()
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
		fp.mu.Lock()
		fp.jobList = []operator.Job{{ID: "job1", Spec: operator.JobSpec{Title: "Check stores"}, State: operator.JobRunning}}
		fp.mu.Unlock()
		ta.readJobs()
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
		ta.show(gateway.NeedView{ID: "q1", Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", Agent: "Automan",
			TaskID: "t-ask", Title: w.question, Detail: "Automan · " + w.task, Rule: "Agent request",
			Created: now, Deadline: now.Add(time.Minute)})
		ps.take(ta, "question", false, false)
		ta.show(gateway.NeedView{ID: "ub", Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", App: "Wise",
			Agent: "Claude Code", Title: "Open Wise?", Detail: "Claude Code · Bookkeeping", Rule: "Finance apps", Unblock: true,
			AllowTask: true, Created: now, Deadline: now.Add(time.Minute)})
		ps.take(ta, "unblock", false, false)

		// A locked phone with nothing waiting: its PIN not saved, then
		// saved.
		ta, _, id = panelApp(t)
		ta.newThread(id)
		ta.gw.Update(func(v *gwView) { v.Devices[0].Status = gateway.DeviceLocked })
		ps.take(ta, "locked-nopin", false, false)
		if err := ta.opt.PINs.Save(id, "2468"); err != nil {
			t.Fatal(err)
		}
		ta.setSaved(id, true)
		ps.take(ta, "locked", false, false)

		// An outside agent's task: working, waiting for an approval, its
		// steps, the person's note to a denial, the answer, and how the
		// task ended after it.
		ta, _ = readyApp(t, fakeapi.OnePhone)
		ta.waitFor(t, "the task", func() bool { ts := ta.tasks.Peek(); return ta.anyRunning() && len(ts) > 0 && len(ts[0].Steps) >= 2 })
		ps.take(ta, "busy", true, false)
		ta.waitFor(t, "the approval", func() bool { _, ok := ta.approval(); return ok })
		ps.take(ta, "approval", true, false)
		openRuns(ta.app, ta.sel.Peek())
		ps.take(ta, "ext-waiting", true, false)
		th := mg.Untrack(func() thread { return ta.threadOf(ta.sel.Peek()) })
		if th.task != nil {
			for _, st := range th.task.Steps {
				if ta.hasShots() && (st.After != "" || st.Before != "") {
					ta.right.previews.Add(th.ref.key() + "/run:0/" + strconv.Itoa(st.Index))
				}
			}
		}
		ps.take(ta, "shots", true, false)
		n, _ := ta.approval()
		selID := ta.sel.Peek()
		ta.backDraft(selID, mg.Untrack(func() control { return ta.controlAt(*ta.device(selID)) })).text.Set("Order the green one")
		ps.take(ta, "deny-note", true, false)
		ta.right.previews.Clear()
		ta.decide(n, gateway.Deny, "")
		ta.waitFor(t, "the end", func() bool { tk := taskOf(ta.tasks.Peek(), ta.sel.Peek()); return tk != nil && !running(tk.State) })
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
		ta.gw.Update(func(v *gwView) { v.Tasks = append(v.Tasks, ext) })
		ta.pickThread(id, threadRef{Task: ext.ID})
		openRuns(ta.app, id)
		ps.take(ta, "ext-failed", false, false)
		ro := ext
		ro.ID, ro.State, ro.Ended, ro.Steps = "t-ro", gateway.TaskWorking, time.Time{}, ext.Steps[:2]
		ro.Mode, ro.ModeFrom = policy.ModeReadOnly, policy.ModeFromTask
		ta.gw.Update(func(v *gwView) { v.Tasks = append(v.Tasks, ro) })
		ta.pickThread(id, threadRef{Task: ro.ID})
		openRuns(ta.app, id)
		ps.take(ta, "readonly", false, false)

		// The phone's conversations.
		ta.right.phone(id).sheet.Set(sheetHistory)
		ps.take(ta, "history", true, false)

		// Three phones: a request of this phone and the line of another's,
		// the other phones' tasks, All phones, and a phone that is offline.
		ta, _ = readyApp(t, fakeapi.ThreePhones)
		ta.waitFor(t, "two approvals", func() bool { return len(panelNeeds(ta.needs.Peek())) == 2 })
		ps.take(ta, "multi", true, false)
		ps.take(ta, "others", true, false)
		ta.right.phone(ta.sel.Peek()).othersOpen.Set(true)
		ps.take(ta, "others-open", true, false)
		sel := ta.sel.Peek()
		ta.sel.Set(allPhones)
		ps.take(ta, "allphones", true, false)
		for _, d := range ta.devices.Peek() {
			if d.Status == gateway.DeviceOffline {
				ta.sel.Set(d.Info.ID)
			}
		}
		ps.take(ta, "offline", true, false)
		ta.sel.Set(sel)

		// The person in control, a handoff, a new agent, and a phone
		// to unlock.
		for _, s := range []struct {
			name  string
			sc    fakeapi.Scenario
			ready func(ta *testApp) bool
		}{
			{"paused", fakeapi.Takeover, func(ta *testApp) bool { ds := ta.devices.Peek(); return len(ds) > 0 && ds[0].Status == "in_control" }},
			{"handoff", fakeapi.Handoff, func(ta *testApp) bool { return len(ta.needs.Peek()) > 0 }},
			{"newagent", fakeapi.NewAgent, func(ta *testApp) bool { return len(ta.needs.Peek()) > 0 }},
			{"unlock", fakeapi.Locked, func(ta *testApp) bool { return len(ta.needs.Peek()) > 0 }},
		} {
			ta, _ = readyApp(t, s.sc)
			ta.waitFor(t, s.name, func() bool { return s.ready(ta) })
			ps.take(ta, s.name, true, false)
		}

		// Schedules: the list, a new one from the box's draft, one with
		// its last runs, and a run in the thread.
		ta, sp, _, id := newSchedApp(t)
		ta.phone.tasksSeen.Set(true)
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
		ta.right.phone(id).sheet.Set(sheetSchedules)
		ps.take(ta, "sched-list", false, false)
		ta.right.phone(id).sheet.Set("")
		ta.openSchedule(s.ID)
		ps.take(ta, "sched-edit", false, true)
		ta.sched.open.Set(false)
		ta.newThread(id)
		dr = ta.draftOf(newDraft(id))
		dr.text.Set(w.sched)
		ta.scheduleDraft(id, dr)
		ps.take(ta, "sched-new", false, true)
		ta.sched.open.Set(false)
		dr.sched.Set(&schedule.Schedule{Repeat: schedule.Daily, Times: []string{"08:00"}})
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
			settle(tall)
			shot(tall, name("settings"))
			ta.openProvider(providers.Anthropic)
			settle(tall)
			shot(tall, name("providers"))
		}
	}
}

// threeProviders turns on Anthropic's, DeepSeek's and OpenAI's models, with
// keys, for the model's menu; Ask Automan's model stays.
func threeProviders(t *testing.T, ta *testApp) {
	t.Helper()
	cur := ta.settings.Peek().PilotModel
	for _, id := range []string{providers.Anthropic, "deepseek", "openai"} {
		saveTestKey(t, ta, id)
	}
	list := ta.prov.list.Peek().Clone()
	for _, id := range []string{providers.Anthropic, "deepseek", "openai"} {
		if i := slices.IndexFunc(list, func(p models.Provider) bool { return p.ID == id }); i >= 0 {
			list[i].On = true
			for j := range list[i].Models {
				list[i].Models[j].On = true
			}
		}
	}
	ta.prov.list.Set(list)
	ta.settings.Update(func(s *Settings) { s.PilotModel = cur })
}

// composerShots draws the box of a new conversation on Pixel 9: empty, its
// model's menu with three providers' models and searched, its skills' menu
// without and with the person's skills, one of them unchecked, Attach's
// menu, and with pictures and the current screen.
func composerShots(t *testing.T, ps panelShooter, ta *testApp, fp *fakePilot, dr *draft, w panelWords) {
	t.Helper()
	threeProviders(t, ta)
	ps.takeAfter(ta, "skills-menu-none", false, false, func(tt *mg.Tester) { press(t, tt, locales.ComposerSkills()) })
	for _, sk := range w.skills {
		writeSkill(t, fp, sk[0], sk[1], "Body.\n")
	}
	ta.readSkills()
	ps.take(ta, "idle", false, false)
	modelLabel := ta.modelName(ta.pilotConfig().Provider, ta.pilotConfig().Model)
	ps.takeAfter(ta, "model-menu", false, false, func(tt *mg.Tester) { press(t, tt, modelLabel) })
	ps.takeAfter(ta, "model-search", false, false, func(tt *mg.Tester) {
		press(t, tt, modelLabel)
		tt.Frame()
		typeIn(t, tt, locales.ProvidersSearchModels(), "gpt")
	})
	ps.takeAfter(ta, "skills-menu", false, false, func(tt *mg.Tester) { press(t, tt, locales.ComposerSkills()) })
	dr.skills.Set([]string{w.skills[0][0]})
	ps.takeAfter(ta, "skills-menu-some", false, false, func(tt *mg.Tester) { press(t, tt, locales.ComposerSkills()) })
	dr.skills.Set(nil)
	ps.takeAfter(ta, "attach-menu", false, false, func(tt *mg.Tester) { press(t, tt, locales.ComposerAttach()) })
	// The permission mode: its menu while the draft follows the default,
	// the button in each mode, and the menu with Full access chosen and
	// two ask rules.
	ps.takeAfter(ta, "perm", false, false, func(tt *mg.Tester) { press(t, tt, locales.ComposerMode()) })
	for _, m := range policy.Modes {
		dr.mode.Set(m)
		ps.take(ta, "perm-"+string(m), false, false)
	}
	base := ta.api.Rules().File
	if err := ta.api.SetRules(base, append(slices.Clone(base), ta.api.Rules().Templates[:2]...)); err != nil {
		t.Fatal(err)
	}
	ta.readRules()
	ps.takeAfter(ta, "perm-full", false, false, func(tt *mg.Tester) { press(t, tt, locales.ComposerMode()) })
	dr.mode.Set("")
	dr.text.Set(w.task)
	dr.screen.Set(true)
	dr.pics.Set(shotPictures(t))
	ps.take(ta, "typing", false, false)
	dr.sent()
}

// shotPictures are two pictures of gradients on a draft.
func shotPictures(t *testing.T) []picture {
	t.Helper()
	var out []picture
	for i, from := range [][2]color.RGBA{{{255, 210, 122, 255}, {255, 122, 154, 255}}, {{122, 215, 255, 255}, {122, 140, 255, 255}}} {
		pic, why := loadPicture("pic"+strconv.Itoa(i), gradientPNG(t, from[0], from[1]))
		if why != "" {
			t.Fatal(why)
		}
		out = append(out, pic)
	}
	return out
}

// TestQueueTrayScreenshots captures the tray of queued messages over the
// box, light and dark.
func TestQueueTrayScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, dark := range []bool{false, true} {
		ta, fp, _ := newAskApp(t, true, true)
		tt := shotTester(t, ta, "zh-Hans", dark, 1280, 820)
		id := ta.devices.Peek()[0].Info.ID
		conv, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "在地图里找附近的咖啡店"})
		if err != nil {
			t.Fatal(err)
		}
		fp.Steer(conv, "不是让你施肥，是找咖啡店", nil, operator.Extra{})
		fp.FollowUp(conv, "再把前三家的评分记下来", nil, operator.Extra{})
		ta.pilotChanged()
		frameUntil(t, ta, tt, locales.AskQueuedCount(2))
		settle(tt)
		theme := "light"
		if dark {
			theme = "dark"
		}
		shot(tt, "queue-tray-"+theme+".png")
	}
}
