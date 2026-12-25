package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/screen"
)

// controlCase is a phone in one state of control, set on the app.
type controlCase struct {
	name   string
	status gateway.DeviceStatus
	task   gateway.TaskState // "" for no task
	need   gateway.NeedKind  // "" for none
	unlock bool              // the lock card shows
	held   bool              // the person holds it, whatever the status says
	left   bool              // the agent's session closed (TaskView.AgentLeft)
	conv   *operator.Status
	// What controlOf says.
	state                          controlState
	bold, rest                     string
	takeOver, done, handBack, stop bool
}

func controlCases() []controlCase {
	const reason = "Sign in to Dinely, please."
	automan := &operator.Status{ID: "c1", TaskID: "t1"}
	return []controlCase{
		{name: "idle", status: gateway.DeviceIdle, state: ctlNone},
		{name: "working", status: gateway.DeviceWorking, task: gateway.TaskWorking,
			state: ctlWorking, bold: "Claude Code is working", takeOver: true, stop: true},
		{name: "Automan working", status: gateway.DeviceWorking, task: gateway.TaskWorking, conv: automan,
			state: ctlWorking, bold: "Automan is working", takeOver: true, stop: true},
		{name: "approval", status: gateway.DeviceNeedsYou, task: gateway.TaskWaiting, need: gateway.NeedApproval,
			state: ctlAnswer, bold: "Claude Code waits for your answer", takeOver: true, stop: true},
		{name: "Automan asks, no task yet", status: gateway.DeviceIdle, conv: &operator.Status{ID: "c2", Waiting: operator.WaitApproval},
			state: ctlAnswer, bold: "Automan waits for your answer", stop: true},
		{name: "waiting for you", status: gateway.DeviceNeedsYou, task: gateway.TaskWaiting, need: gateway.NeedHandoff,
			state: ctlWaiting, bold: "Claude Code needs you: ", rest: strings.TrimSuffix(reason, "."), done: true, stop: true},
		{name: "needs setup", status: gateway.DeviceNeedsSetup, task: gateway.TaskWaiting, need: gateway.NeedHandoff,
			state: ctlSetup, bold: "Phone needs setup", stop: true},
		{name: "in control", status: gateway.DeviceInControl, task: gateway.TaskPaused,
			state: ctlInControl, bold: "You're in control", rest: " · Claude Code is paused", handBack: true, stop: true},
		{name: "in control, a handoff open", status: gateway.DeviceNeedsYou, task: gateway.TaskPaused, need: gateway.NeedHandoff,
			state: ctlInControl, bold: "You're in control", rest: " · Claude Code is paused · " + strings.TrimSuffix(reason, "."), done: true, stop: true},
		{name: "waiting for you, the agent left", status: gateway.DeviceNeedsYou, task: gateway.TaskWaiting, need: gateway.NeedHandoff, left: true,
			state: ctlWaiting, bold: "Claude Code left", rest: " · hand back and it can continue when it returns", done: true, stop: true},
		{name: "handed back, the agent left", status: gateway.DeviceWorking, task: gateway.TaskWorking, left: true,
			state: ctlWorking, bold: "Claude Code left", rest: " · it can continue when it returns", takeOver: true, stop: true},
		{name: "in control, the agent left", status: gateway.DeviceNeedsYou, task: gateway.TaskPaused, need: gateway.NeedHandoff, left: true,
			state: ctlInControl, bold: "You're in control", rest: " · Claude Code left · " + strings.TrimSuffix(reason, "."), done: true, stop: true},
		{name: "in control, no task", status: gateway.DeviceInControl,
			state: ctlInControlIdle, bold: "You're in control", handBack: true},
		{name: "locked", status: gateway.DeviceLocked, task: gateway.TaskWorking, unlock: true,
			state: ctlLocked, bold: "Locked", stop: true},
		{name: "in control, locked", status: gateway.DeviceLocked, task: gateway.TaskPaused, unlock: true, held: true,
			state: ctlInControl, bold: "You're in control", rest: " · Claude Code is paused", handBack: true, stop: true},
		{name: "in control, no task, locked", status: gateway.DeviceLocked, held: true,
			state: ctlInControlIdle, bold: "You're in control", handBack: true},
		{name: "offline", status: gateway.DeviceOffline, task: gateway.TaskWorking,
			state: ctlWorking, bold: "Claude Code is working", stop: true},
	}
}

// set puts the phone d of the app in the case's state, and returns its
// task.
func (cc controlCase) set(ta *testApp, d *gateway.DeviceView) *gateway.TaskView {
	id := d.Info.ID
	d.Status, d.InControl = cc.status, cc.held || cc.status == gateway.DeviceInControl
	if cc.status == gateway.DeviceOffline {
		d.Info.State = driver.StateOffline
	}
	tasks := slices.DeleteFunc(slices.Clone(ta.tasks.Peek()), func(t gateway.TaskView) bool { return t.DeviceID == id })
	needs := slices.DeleteFunc(slices.Clone(ta.needs.Peek()), func(n gateway.NeedView) bool { return n.DeviceID == id })
	var tk *gateway.TaskView
	if cc.task != "" {
		tasks = append(tasks, gateway.TaskView{ID: "t1", DeviceID: id, Agent: "Claude Code", Title: "Reorder lunch", State: cc.task, Started: time.Now(),
			AgentLeft: cc.left})
		tcopy := tasks[len(tasks)-1]
		tk = &tcopy
	}
	if cc.need != "" {
		needs = append(needs, gateway.NeedView{ID: "n1", Kind: cc.need, DeviceID: id, DeviceName: d.Info.Name, Agent: "Claude Code", TaskID: "t1",
			Title: "Sign in to Dinely, please.", Created: time.Now(), Deadline: time.Now().Add(time.Hour)})
	}
	devs := slices.Clone(ta.devices.Peek())
	for i := range devs {
		if devs[i].Info.ID == id {
			devs[i] = *d
		}
	}
	ta.load(devs, tasks, needs, true, true, true)
	u := map[string]bool{}
	if cc.unlock {
		u[id] = true
	}
	ta.phone.unlocks.Set(u)
	return tk
}

func TestControlOf(t *testing.T) {
	inLanguage(t, "en")
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices.Peek()) == 1 })
	base := ta.devices.Peek()[0]
	for _, cc := range controlCases() {
		t.Run(cc.name, func(t *testing.T) {
			d := base
			tk := cc.set(ta, &d)
			got := mg.Untrack(func() control { return ta.controlOf(d, tk, cc.conv) })
			if got.state != cc.state || got.text.bold != cc.bold || got.text.rest != cc.rest {
				t.Errorf("state %d %q %q, want %d %q %q", got.state, got.text.bold, got.text.rest, cc.state, cc.bold, cc.rest)
			}
			if got.takeOver != cc.takeOver || got.done != cc.done || got.handBack != cc.handBack || got.stop != cc.stop {
				t.Errorf("take over %v, done %v, hand back %v, stop %v; want %v %v %v %v",
					got.takeOver, got.done, got.handBack, got.stop, cc.takeOver, cc.done, cc.handBack, cc.stop)
			}
		})
	}
}

// TestHandoffCardAgentLeft: when the agent's session closed while its
// handoff waits, the handoff card and the head of its run say that it left
// instead of how to answer and that it works, in each language.
func TestHandoffCardAgentLeft(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices.Peek()) == 1 })
	base := ta.devices.Peek()[0]
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		d := base
		cc := controlCase{status: gateway.DeviceNeedsYou, task: gateway.TaskWaiting, need: gateway.NeedHandoff, left: true}
		tk := cc.set(ta, &d)
		n := ta.needs.Peek()[0]
		card := newTester(t, func() {
			useTheme()
			mg.Column().Children(func() { ta.cardAlone(n) })
		}, 420, 400)
		inLanguage(t, lang, card)
		card.Frame()
		if !card.HasText(locales.ControlLeft("Claude Code")) || !card.HasText(locales.ControlLeftShort()) || card.HasText(locales.NeedsAskEyebrow("Claude Code")) {
			t.Errorf("%s: the card reads %q, want %q and %q", lang, card.Texts(), locales.ControlLeft("Claude Code"), locales.ControlLeftShort())
		}
		th := thread{ref: threadRef{Task: tk.ID}, task: tk}
		run := newTester(t, func() {
			useTheme()
			dev := ta.phoneMemo(d.Info.ID)
			thMemo := mg.NewMemoFunc(func() thread { return th }, sameThread)
			mg.Column().Children(func() { ta.threadPane(ta.right.phone(d.Info.ID), dev, thMemo) })
		}, 400, 500)
		inLanguage(t, lang, run)
		run.Frame()
		if want := "Claude Code " + locales.TasksStatusLeft() + " · "; !run.HasText(want) || run.HasText(locales.TasksStatusWaiting()) {
			t.Errorf("%s: the run reads %q, want %q", lang, run.Texts(), want)
		}
	}
}

// TestControlSameButtonsEverywhere: in each state the header's chip, the
// phone's window, the tile and the job row offer the same of
// Take over, Done and Hand back.
func TestControlSameButtonsEverywhere(t *testing.T) {
	inLanguage(t, "en")
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices.Peek()) == 1 })
	base := ta.devices.Peek()[0]
	ta.phone.wall.size.Set(sizeLarge)
	shown := func(t *testing.T, view func(), w, h float32) []string {
		t.Helper()
		tt := newTester(t, func() {
			useTheme()
			view()
		}, w, h)
		tt.Frame()
		var out []string
		for _, name := range []string{locales.PhoneTakeOver(), locales.NeedsDone(), locales.PhoneHandBack()} {
			if _, ok := tt.AccessNamed(name); ok {
				out = append(out, name)
			}
		}
		return out
	}
	for _, cc := range controlCases() {
		if cc.status == gateway.DeviceOffline || cc.conv != nil {
			continue // no live surface, or no task to show on all of them
		}
		t.Run(cc.name, func(t *testing.T) {
			d := base
			cc.set(ta, &d)
			var want []string
			for _, b := range []struct {
				on   bool
				name string
			}{{cc.takeOver, locales.PhoneTakeOver()}, {cc.done, locales.NeedsDone()}, {cc.handBack, locales.PhoneHandBack()}} {
				if b.on {
					want = append(want, b.name)
				}
			}
			ctl := mg.Untrack(func() control { return ta.controlAt(d) })
			pw := &phoneWin{top: mg.NewSignal(false)}
			surfaces := map[string][]string{
				"tile": shown(t, func() {
					sh := mg.NewMemoFunc(func() []gateway.DeviceView { return ta.devices.Get() }, nil)
					ta.phoneTile(d.Info.ID, func() float32 { return 320 }, sh)
				}, 400, 700),
				"window": shown(t, func() {
					dev := ta.phoneMemo(d.Info.ID)
					ta.phoneWindowBar(pw, dev, func() bool { return true })
				}, 600, 60),
			}
			if ctl.offers() {
				surfaces["chip"] = shown(t, func() {
					dev := ta.phoneMemo(d.Info.ID)
					ta.controlChip(d.Info.ID, ta.controlMemo(dev))
				}, 500, 60)
			}
			if cc.task != "" {
				ta.jobs.row.Set(1)
				rows := []jobRow{{n: 1, kind: rowRunning, sub: operator.SubTask{Device: d.Info.ID, DeviceName: d.Info.Name}}}
				surfaces["job row"] = shown(t, func() {
					v := &jobView{
						a:    ta.app,
						id:   "j1",
						c:    mg.Current(),
						job:  mg.NewMemoFunc(func() operator.Job { return operator.Job{ID: "j1"} }, nil),
						rows: mg.NewMemoFunc(func() []jobRow { return rows }, nil),
					}
					v.drawer()
				}, 900, 700)
			}
			for where, got := range surfaces {
				if where == "window" && !ctl.offers() {
					continue // the window's bar shows the control's buttons only
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s shows %q, want %q", where, got, want)
				}
			}
		})
	}
}

// TestHandBackWithANote: while the person holds the phone during an outside
// agent's task, the box under the thread hands back with its words as the
// note; Hand back hands back at once.
func TestHandBackWithANote(t *testing.T) {
	inLanguage(t, "en")
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the payment approval", func() bool { _, ok := ta.approval(); return ok })
	id := ta.devices.Peek()[0].Info.ID
	tt := newTester(t, ta.view, 1280, 820)
	ta.takeOver(id)
	ta.waitFor(t, "control", func() bool { return ta.devices.Peek()[0].Status == gateway.DeviceInControl })
	tt.Frame()
	if _, ok := tt.AccessNamed("Note for Claude Code"); !ok {
		t.Fatalf("no box for the note: %q", tt.Texts())
	}
	steps := func() string {
		var out []string
		for _, s := range taskOf(ta.tasks.Peek(), id).Steps {
			out = append(out, s.Text)
		}
		return strings.Join(out, "\n")
	}

	// The person writes and hands back with Enter; Shift+Enter and
	// Alt+Enter break the line.
	if err := tt.Click("Note for Claude Code"); err != nil {
		t.Fatal(err)
	}
	tt.Type("I changed the note to “no onions”")
	tt.Frame()
	for _, m := range []mg.Modifiers{mg.Shift, mg.Alt} { // they break the line
		tt.Key(m, mg.KeyEnter)
		tt.Frame()
		if dr := ta.draftOf(newDraft(id)); !strings.HasSuffix(dr.text.Peek(), "\n") || ta.devices.Peek()[0].Status != gateway.DeviceInControl {
			t.Fatalf("%v+Enter: the box holds %q, the phone is %v", m, dr.text.Peek(), ta.devices.Peek()[0].Status)
		}
		tt.Key(0, mg.KeyBackspace)
		tt.Frame()
	}
	tt.Compose("hao", 3) // an input method's Enter is its own
	tt.Key(0, mg.KeyEnter)
	tt.Frame()
	if ta.devices.Peek()[0].Status != gateway.DeviceInControl {
		t.Fatal("Enter while an input method composed handed back")
	}
	tt.Compose("", 0)
	tt.Advance(pastGuard)
	tt.Key(0, mg.KeyEnter)
	ta.waitFor(t, "the hand-back", func() bool { return ta.devices.Peek()[0].Status != gateway.DeviceInControl })
	if s := steps(); !strings.Contains(s, "Your note: “I changed the note to “no onions””") {
		t.Errorf("the task's steps: %s", s)
	}
	if dr := ta.draftOf(newDraft(id)); dr.text.Peek() != "" {
		t.Errorf("the box kept %q", dr.text.Peek())
	}

	// Hand back, with an empty box, hands back at once.
	ta.takeOver(id)
	ta.waitFor(t, "control again", func() bool { return ta.devices.Peek()[0].Status == gateway.DeviceInControl })
	tt.Frame()
	if err := tt.Click(locales.PhoneHandBack()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the second hand-back", func() bool { return ta.devices.Peek()[0].Status != gateway.DeviceInControl })
}

// TestComposerTurnsToHandBack: a touch on the mirror takes the phone over
// while Automan's message is in the box: the words stay, the box is for the
// note now and says that Enter hands back, which sends no message to Automan.
func TestComposerTurnsToHandBack(t *testing.T) {
	inLanguage(t, "en")
	ta, fp, tt := newAskApp(t, false, true)
	id := ta.devices.Peek()[0].Info.ID
	ta.waitFor(t, "the demo task", func() bool { tk := taskOf(ta.tasks.Peek(), id); return tk != nil && running(tk.State) })
	now := time.Now()
	fp.mu.Lock()
	fp.status[id] = operator.Status{ID: "c1", Device: id, Task: "Reorder lunch", Started: now, Resumed: now, TaskID: taskOf(ta.tasks.Peek(), id).ID,
		Stretches: []hrt.Stretch{{Started: now, Opening: "Reorder lunch"}}}
	fp.mu.Unlock()
	frameUntil(t, ta, tt, "Automan")
	if err := tt.Click("Message for Automan"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Type("Use the red one")
	tt.Frame()
	now2 := locales.ComposerKeysNow(sendKeys(), locales.PhoneHandBack())
	if tt.HasText(now2) {
		t.Fatalf("the line shows before the takeover: %q", tt.Texts())
	}

	if err := ta.api.Touch(id, driver.TouchDown, screen.Point{X: 10, Y: 10}); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the takeover", func() bool { return ta.devices.Peek()[0].Status == gateway.DeviceInControl })
	tt.Frame()
	if _, ok := tt.AccessNamed("Note for Automan"); !ok {
		t.Fatalf("the box is not for the note: %q", tt.Texts())
	}
	if !tt.HasText(now2) {
		t.Errorf("no %q in %q", now2, tt.Texts())
	}
	if dr := ta.draftOf("c1"); dr.text.Peek() != "Use the red one" {
		t.Errorf("the box holds %q", dr.text.Peek())
	}
	// The box sends its words with Hand back; Stop takes the send
	// button's place once it is empty.
	if _, ok := tt.AccessByRole(mg.RoleButton, locales.PhoneHandBack()); !ok {
		t.Errorf("no Hand back in the box: %q", tt.Texts())
	}
	if _, ok := tt.AccessNamed(locales.DockStop("Automan")); ok {
		t.Errorf("a bar with Stop: %q", tt.Texts())
	}
	tt.Advance(pastGuard)
	tt.Key(0, mg.KeyEnter)
	ta.waitFor(t, "the hand-back", func() bool { return ta.devices.Peek()[0].Status != gateway.DeviceInControl })
	var steps []string
	for _, s := range taskOf(ta.tasks.Peek(), id).Steps {
		steps = append(steps, s.Text)
	}
	if !strings.Contains(strings.Join(steps, "\n"), "Your note: “Use the red one”") {
		t.Errorf("the task's steps: %q", steps)
	}
	if len(fp.extras) != 0 {
		t.Errorf("Automan was sent a message: %d", len(fp.extras))
	}
}

// TestComposerAnswersAHandoff: while the agent waits for the person, the
// box's Done answers the handoff with the words as the note.
func TestComposerAnswersAHandoff(t *testing.T) {
	inLanguage(t, "en")
	ta := newTestAppTimeout(t, fakeapi.Handoff, 10*time.Minute)
	ta.waitFor(t, "the handoff", func() bool {
		return mg.Untrack(func() bool { _, ok := ta.handoffFor("pixel-9"); return ok })
	})
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	if err := tt.Click("Note for Claude Code"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Type("Signed in as Ann")
	tt.Advance(pastGuard)
	tt.Key(0, mg.KeyEnter)
	ta.waitFor(t, "the handoff to end", func() bool {
		return !mg.Untrack(func() bool { _, ok := ta.handoffFor("pixel-9"); return ok })
	})
	var steps []string
	for _, s := range taskOf(ta.tasks.Peek(), "pixel-9").Steps {
		steps = append(steps, s.Text)
	}
	if !strings.Contains(strings.Join(steps, "\n"), "Signed in as Ann") {
		t.Errorf("the task's steps: %q", steps)
	}
}
