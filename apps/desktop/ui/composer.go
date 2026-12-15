package ui

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// The box under a thread, a phone's or All phones': a message to Automan
// with the pictures, the screen, the files and the long pasted text that go
// with it. What a message carries besides words and pictures follows the
// definition of the conversation it goes to (takes). While the
// conversation runs it is pi's editor.

// composerMode is what the box under a thread does.
type composerMode uint8

const (
	modeNone       composerMode = iota // no box: Ask Automan is off, or the key was not looked up yet
	modeSetupModel                     // no model is chosen
	modeSetupKey                       // the model's provider has no key
	modeNew                            // starts a conversation
	modeRunning                        // a message the running conversation reads now or when done
	modeContinue                       // carries the ended conversation on
	modeNewOnly                        // the thread cannot go on: starts a conversation
	modeBlocked                        // the phone is busy or away
	modeHandBack                       // the person holds the phone during a task: their note on Hand back
	modeDone                           // a handoff waits: their note on Done
	modeAnswer                         // an approval waits on this phone: their reason on Deny
)

// composerIn is what decides the box's mode.
type composerIn struct {
	Pilot    bool // Ask Automan is on
	Model    bool // a model is chosen
	KeyKnown bool // the key was looked up
	Key      bool // the model's provider has the key it needs
	// Thread says the thread shows a conversation of Automan's (an outside
	// agent's task was never one to go on); Running that it runs,
	// Continuable that it ended and can go on.
	Thread      bool
	Running     bool
	Continuable bool
	Busy        bool // another task runs on the phone, or it is offline
}

// chooseMode is the box's mode: a running conversation takes messages
// whatever the settings; else Automan needs a model and a key, and a phone
// nobody else uses, to start or continue.
func chooseMode(in composerIn) composerMode {
	switch {
	case !in.Pilot:
		return modeNone
	case in.Running:
		return modeRunning
	case !in.Model:
		return modeSetupModel
	case !in.KeyKnown:
		return modeNone
	case !in.Key:
		return modeSetupKey
	case in.Busy:
		return modeBlocked
	case in.Continuable:
		return modeContinue
	case in.Thread:
		return modeNewOnly
	}
	return modeNew
}

// boxState is what the box does, the key of its draft, and why it cannot
// start when it cannot.
type boxState struct {
	mode composerMode
	key  string
	why  string
}

// boxMode is the box's state on a thread of phone dev (nil on All
// phones), followed. While the person holds the phone during a task, or the
// agent waits for them on it, the box is for their note, whoever's the task
// and whatever the thread shows.
func (a *app) boxMode(dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread]) boxState {
	if dev != nil {
		d := dev.Get()
		key := d.Info.ID
		switch ctl := a.controlAt(d); {
		case ctl.state == ctlInControl:
			return boxState{modeHandBack, a.backDraft(key, ctl).key, ""}
		case ctl.state == ctlWaiting:
			return boxState{modeDone, a.backDraft(key, ctl).key, ""}
		case ctl.state == ctlAnswer && a.approvalOn(key):
			return boxState{modeAnswer, a.backDraft(key, ctl).key, ""}
		}
	}
	t := th.Get()
	ready, known := a.askReady()
	in := composerIn{Pilot: a.pilotOn(), Model: !a.askConfig().NoModel(), KeyKnown: known, Key: ready, Thread: t.conv != nil}
	if t.conv != nil {
		in.Running, in.Continuable = t.conv.Running(), t.conv.Continuable
	}
	key, why := allPhones, ""
	if dev != nil {
		d := dev.Get()
		key, why = d.Info.ID, a.busyWhy(d, t)
	}
	in.Busy = why != ""
	mode := chooseMode(in)
	switch {
	case mode == modeRunning || mode == modeContinue:
		return boxState{mode, t.conv.ID, ""}
	case mode == modeBlocked && in.Continuable:
		return boxState{mode, t.conv.ID, why}
	}
	return boxState{mode, newDraft(key), why}
}

// busyWhy is why the box cannot start or continue on phone d: another
// task runs on it, or it is offline; "" when it can. Followed.
func (a *app) busyWhy(d gateway.DeviceView, th thread) string {
	if t := taskOf(a.tasks.Get(), d.Info.ID); t != nil && running(t.State) {
		return locales.AskBusy(nonEmpty(t.Agent, locales.AskAnotherAgent()), d.Info.Name)
	}
	if st, ok := a.activeConv(d.Info.ID); ok && (th.conv == nil || st.ID != th.conv.ID) {
		return locales.AskBusy("Automan", d.Info.Name)
	}
	if d.Status == gateway.DeviceOffline {
		return locales.PhoneOffline(d.Info.Name)
	}
	return ""
}

// activeConv is the conversation that runs on a phone, followed.
func (a *app) activeConv(device string) (operator.Status, bool) {
	if a.opt.Pilot == nil {
		return operator.Status{}, false
	}
	a.pilot.Get()
	return a.opt.Pilot.Active(device)
}

// askConfig is the operator.Config of a new conversation, followed.
func (a *app) askConfig() operator.Config {
	return a.settings.Get().PilotConfig(a.prov.list.Get())
}

// takes is what a message to a conversation carries besides its words,
// quotes and pictures, as the conversation's definition takes it: files
// and pasted text (files, datasets), and what it is about (subagent, jobs).
type takes struct{ files, selection bool }

// takesOf is what a message to a conversation of the agent named takes,
// of the definitions defs.
func (a *app) takesOf(defs []operator.Definition, agent string) takes {
	for _, d := range defs {
		if d.Name == agent {
			return takes{files: a.opt.Pilot.TakesFiles(d), selection: a.opt.Pilot.TakesSelection(d)}
		}
	}
	return takes{}
}

// assistantAgents are the agents without a phone of defs, Automan's
// assistant first.
func assistantAgents(defs []operator.Definition) []string {
	var out []string
	for _, d := range defs {
		if !d.HasPhone() {
			out = append(out, d.Name)
		}
	}
	if len(out) == 0 {
		return []string{assistantAgent}
	}
	return out
}

// assistantAgent is the assistant's definition.
const assistantAgent = "assistant"

// assistantAgentOf is the agent a new conversation of dr runs: the one
// chosen, while it is there, else the first.
func assistantAgentOf(defs []operator.Definition, chosen string) string {
	agents := assistantAgents(defs)
	if slices.Contains(agents, chosen) {
		return chosen
	}
	return agents[0]
}

// boxAgent is the agent the box's message goes to: the conversation's,
// unless it starts one (first), which on a phone runs Ask Automan's agent
// and on All phones the one chosen.
func (a *app) boxAgent(defs []operator.Definition, onPhone bool, th thread, first bool, dr *draft) string {
	switch {
	case !first && th.conv != nil:
		return th.conv.Config.AgentName()
	case !onPhone:
		return assistantAgentOf(defs, dr.agent.Get())
	}
	return a.askConfig().AgentName()
}

// boxStop is who the box's Stop stops, followed: on a phone, Automan's
// conversation or an outside agent's task that runs on it, whichever
// thread shows; on All phones, the conversation shown while it runs. ""
// when nothing runs.
func (a *app) boxStop(dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread]) string {
	if dev == nil {
		if c := th.Get().conv; c != nil && c.Running() {
			return "Automan"
		}
		return ""
	}
	id := dev.Get().Info.ID
	if _, ok := a.activeConv(id); ok {
		return "Automan"
	}
	if t := taskOf(a.tasks.Get(), id); t != nil && running(t.State) {
		return nonEmpty(t.Agent, locales.AgentGenericStart())
	}
	return ""
}

// stopBox stops what the box's Stop stops.
func (a *app) stopBox(dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread]) {
	if dev == nil {
		if c := th.Peek().conv; c != nil {
			a.opt.Pilot.Stop(c.ID)
		}
		return
	}
	a.stop(dev.Peek().Info.ID)
}

// composer is the box under a thread of phone dev (nil on All phones): a
// message that starts a conversation, a message to the one that runs, or
// the next once it ended.
func (a *app) composer(dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread]) {
	box := mg.NewMemo(func() boxState { return a.boxMode(dev, th) })
	who := mg.NewMemo(func() string { return a.boxStop(dev, th) })
	a.recheckKey(th)
	// A Continue that waited for its conversation to open goes on as the
	// runner tells it opened, though the thread may read as it did; what a
	// stop gave back comes into the box. The box may have been made again
	// meanwhile, for another draft while the conversation was opening.
	type told struct {
		th thread
		n  int
	}
	mg.WatchFunc(func() told { return told{th.Get(), a.pilot.Get()} }, func(x, _ told) {
		if x.th.conv == nil {
			return
		}
		b := box.Peek()
		if dr := a.draftOf(x.th.conv.ID); dr.again && b.mode == modeContinue {
			dr.again = false
			a.send(b.mode, dev, th, dr, a.kit.defs.Peek().List)
		}
		if len(x.th.conv.Returned) > 0 {
			a.takeReturned(x.th.conv.ID)
		}
	}, func(x, y told) bool { return x.n == y.n && sameThread(x.th, y.th) })
	type shape struct {
		kind composerMode
		key  string
	}
	mg.DynamicOn(func() shape {
		b := box.Get()
		switch b.mode {
		case modeNone, modeSetupModel, modeSetupKey:
			return shape{b.mode, ""}
		}
		return shape{modeNew, b.key}
	}, func(sh shape) {
		switch sh.kind {
		case modeNone:
			mg.Show(func() bool { return who.Get() != "" }, func() {
				// No box, as Ask Automan is off: Stop alone.
				mg.Row().Style(s.NoShrink(true), s.Padding(sp2, sp3, sp3, sp3), s.Justify(s.End)).Children(func() {
					stopButton(who.Get).OnClick(func() { a.stopBox(dev, th) })
				})
			}, func() {
				mg.Box().Style(s.Height(sp3), s.NoShrink(true)) // the dock's bottom edge
			})
		case modeSetupModel, modeSetupKey:
			a.setupCard(sh.kind)
		default:
			a.composerBox(dev, th, box, who, a.draftOf(sh.key))
		}
	})
}

// composerBox is the box itself, writing to the draft dr.
func (a *app) composerBox(dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread], box *mg.Memo[boxState], who *mg.Memo[string], dr *draft) {
	c := mg.Current()
	readWhileShown(a.readDefs)
	defs := func() []operator.Definition { return a.kit.defs.Get().List }
	defsNow := func() []operator.Definition { return a.kit.defs.Peek().List }
	mode := func() composerMode { return box.Get().mode }
	blocked := func() bool { return mode() == modeBlocked }
	// back: the box holds the note of a hand-back or of Done, or the reason of a Deny.
	back := func() bool { m := mode(); return m == modeHandBack || m == modeDone || m == modeAnswer }
	// cont: the box is for the next message of the thread's conversation;
	// first: what it sends starts a conversation.
	cont := func() bool {
		cv := th.Get().conv
		return mode() == modeContinue || blocked() && cv != nil && cv.Continuable
	}
	first := func() bool { return mode() != modeRunning && !cont() && !back() }
	// conv is the conversation the box goes on with: its skills, model and
	// reasoning, else a new conversation's.
	conv := mg.NewMemoFunc(func() *operator.Status {
		if first() {
			return nil
		}
		return th.Get().conv
	}, func(x, y *operator.Status) bool { return reflect.DeepEqual(x, y) })
	tk := mg.NewMemo(func() takes {
		return a.takesOf(defs(), a.boxAgent(defs(), dev != nil, th.Get(), first(), dr))
	})
	stops := func() bool { return who.Get() != "" }
	words := mg.NewMemo(func() boxWords { return a.boxWordsOf(dev, mode(), cont(), dr.screen.Get(), dr.sched.Get() != nil) })
	menus := newBoxMenus()
	attach := func() bool { return !blocked() && !back() && dr.sched.Get() == nil }
	canSend := func() bool {
		if back() {
			return strings.TrimSpace(dr.text.Get()) != ""
		}
		return !blocked() && dr.canSend()
	}
	send := func() { a.send(mode(), dev, th, dr, defsNow()) }
	// typedIn is what the box did when its words were last typed: words
	// typed for one thing that would now do another say so.
	typedIn := mg.NewSignal(box.Peek().mode)
	mg.Watch(dr.text.Get, func(string, string) { typedIn.Set(box.Peek().mode) })
	mg.Watch(mode, func(m, _ composerMode) {
		if strings.TrimSpace(dr.text.Peek()) == "" {
			typedIn.Set(m)
		}
	})
	note := func(ic *mg.SVG, text func() string, col s.Color) {
		mg.Show(func() bool { return text() != "" }, func() {
			mg.Row().Style(s.Gap(6), s.Align(s.Center), s.Margin(sp2, 14, 0, 14)).Role(mg.RoleStatus).Children(func() {
				if ic != nil {
					mg.Icon(ic).Style(s.FontSize(iconSmall), s.TextColor(col))
				}
				mg.Text(text).Style(caption, s.LineHeight(1.4), s.TextColor(col), s.Grow(1), s.MinWidth(0))
			})
		})
	}
	note(icAlert, func() string { return box.Get().why }, pal.ink2)
	note(nil, dr.err.Get, pal.red)
	note(nil, func() string {
		if mode() == modeNewOnly {
			return locales.ComposerNewOnly()
		}
		return ""
	}, pal.ink2)
	note(nil, func() string {
		if typedIn.Get() != mode() && !blocked() {
			return locales.ComposerKeysNow(sendKeys(), words.Get().action)
		}
		return ""
	}, pal.accentInk)

	mg.Show(func() bool { return mode() == modeRunning }, func() { a.queuedTray(th, dr) })
	var area *mg.TextAreaElement
	mg.Column().Label(locales.AskTitle()).Role(mg.RoleGroup).Style(composerStyle,
		s.When(menus.any, composerFocus), s.When(blocked, s.Background(pal.bg2))).
		OnFileDrop(func(files []string) {
			if attach() {
				a.addDropped(dr, files, tk.Peek().files)
			}
		}).Children(func() {
		mg.Show(func() bool { return !back() }, func() {
			a.contextChips(dr, tk)
			a.composerChips(dr)
		})
		area = mg.TextArea(dr.text).Placeholder(func() string { return words.Get().placeholder }).
			OnSubmit(func() {
				if mg.Untrack(canSend) {
					send()
				}
			}).
			OnTextKey(func(k mg.TextKey) bool {
				switch {
				case k.Key == mg.KeyEnter && k.Mods == 0:
					if mg.Untrack(canSend) {
						send()
					}
					return true
				case k.Key == mg.KeyEnter && k.Mods == mg.Alt:
					// The text area breaks the line on Shift+Enter alone.
					from, to := area.TextSelection()
					area.ReplaceText(from, to, "\n")
					return true
				case k.Key == mg.KeyEnter && k.Mods == mg.Cmd|mg.Alt && mode() == modeRunning:
					if mg.Untrack(canSend) {
						a.followUp(th, dr, defsNow())
					}
					return true
				case k.Key == mg.KeyEscape && k.Mods == 0 && who.Peek() != "":
					a.stopBox(dev, th)
					return true
				case k.Key == mg.KeyUp && k.Mods == mg.Alt && mode() == modeRunning:
					a.editQueued(th.Peek().conv.ID, dr)
					return true
				}
				return false
			}).
			OnPaste(func(text string) bool {
				if !attach() {
					return false
				}
				if text == "" {
					return a.pastePicture(dr)
				}
				if tk.Peek().files && utf8.RuneCountInString(text) > operator.MaxPastedChars {
					dr.pasted.Set(append(slices.Clone(dr.pasted.Peek()), text))
					return true
				}
				return false
			})
		dragH := mg.NewSignal(float32(-1))
		area.Label(func() string { return words.Get().label }).Disabled(blocked).Style(composerText)
		a.composerSize(area, dragH)
		var stopFocus func()
		mg.OnCleanup(func() {
			if stopFocus != nil {
				stopFocus()
			}
		})
		mg.Watch(dr.focus.Get, func(on, _ bool) {
			if on {
				dr.focus.Set(false)
				if stopFocus != nil {
					stopFocus()
				}
				stopFocus = c.After(0, func() { area.Focus() })
			}
		})
		mg.Row().Style(s.Align(s.Center), s.MarginTop(6), s.Gap(2)).Children(func() {
			mg.Show(back, func() {
				// The card and the header have the answer without words;
				// the box sends it with them.
				mg.Spacer()
				hasWords := func() bool { return strings.TrimSpace(dr.text.Get()) != "" }
				mg.Show(func() bool { return stops() && !hasWords() }, func() {
					stopButton(who.Get).OnClick(func() { a.stopBox(dev, th) })
				})
				mg.Show(func() bool { return !stops() || hasWords() }, func() {
					action := func() string { return words.Get().action }
					tip := func() string { return action() + "  " + sendKeys() }
					sendButton(action, tip, never, hasWords).OnClick(send)
				})
			}, func() {
				a.attachButton(dev, dr, menus.attach, attach, func() bool { return tk.Get().files })
				a.skillsButton(dr, conv, menus.skills, func() bool { return attach() || conv.Get() != nil })
				a.reasonButton(conv, dr, menus.reason)
				a.modeButton(dr, conv, menus.mode)
				mg.Show(func() bool { return first() && dev == nil }, func() {
					a.assistantAgentButton(dr)
				})
				mg.Show(func() bool { return first() && dev != nil && a.schedOn() }, func() {
					on := func() bool { return dr.sched.Get() != nil }
					dis := func() bool {
						return blocked() || dr.screen.Get() || len(dr.pics.Get()) > 0 || len(dr.files.Get())+len(dr.pasted.Get()) > 0
					}
					toolButton(icClock, locales.SchedButton(), never, dis).
						Style(s.When(on, s.TextColor(pal.accent))).
						OnClick(func() { a.scheduleDraft(dev.Peek().Info.ID, dr) })
				})
				a.modelChip(conv, dr, menus.model)
				a.contextMeter(conv, menus.meter)
				mg.Spacer()
				mg.Show(stops, func() {
					stopButton(who.Get).OnClick(func() { a.stopBox(dev, th) })
				})
				mg.Show(func() bool { return !(blocked() && stops()) }, func() {
					a.sendControl(dr, menus.send, words, func() bool { return dr.sched.Get() != nil }, canSend,
						func() bool { return mode() == modeRunning }, send, func() { a.followUp(th, dr, defsNow()) })
				})
			})
		})
		a.composerGrip(area, dragH)
	})
}

var (
	composerStyle = s.Of(s.Margin(sp2, sp3, sp3, sp3), s.Padding(sp2), s.Radius(rSheet), s.BorderWidth(1), s.BorderColor(pal.line2),
		s.Background(pal.card), s.NoShrink(true), mg.Animate(&mg.Transition{Colors: true, Shadow: true, Animation: mg.Animation{Duration: motionQuick}}),
		s.FocusWithin(composerFocus))
	composerFocus = s.Of(s.BorderColor(pal.accent), s.Shadow(s.BoxShadow{Spread: 3, Color: pal.accent.Alpha(0.15)}))
	// queueTray sits on the box's top edge, inset from its sides, as a
	// tray the box holds up.
	queueTray = s.Of(s.Margin(sp2, sp3+sp3, -sp2-1, sp3+sp3), s.Padding(sp2, sp2, sp2+sp2, sp2), s.Gap(4), s.NoShrink(true),
		s.Radius(rCard, rCard, 0, 0), s.BorderWidth(1, 1, 0, 1), s.BorderColor(pal.line2), s.Background(pal.bg2))
	queueItem = s.Of(s.Gap(sp2), s.Align(s.Center), s.MinHeight(30), s.Padding(2, 4, 2, sp2), s.Radius(rControl), s.Background(pal.card),
		s.BorderWidth(1), s.BorderColor(pal.line))
	queueTag     = s.Of(s.FontSize(fsCaption), s.Padding(1, 6), s.Radius(5), s.NoShrink(true), s.SingleLine(true))
	queueKey     = s.Of(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Padding(0, 4), s.Radius(4), s.BorderWidth(1), s.BorderColor(pal.line))
	queueActs    = s.Of(s.Gap(2), s.Align(s.Center), s.NoShrink(true), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusWithin(s.Opacity(1)), fade)
	composerText = s.Of(s.MinHeight(0), s.Background(s.Transparent), s.BorderWidth(0), s.Padding(sp1), s.FontSize(fsBody), s.LineHeight(1.5))
)

// boxMenus are the box's menus, whether each shows.
type boxMenus struct {
	attach, skills, reason, mode, model, meter, send *mg.Signal[bool]
}

func newBoxMenus() boxMenus {
	n := func() *mg.Signal[bool] { return mg.NewSignal(false) }
	return boxMenus{n(), n(), n(), n(), n(), n(), n()}
}

// any says a menu of the box shows.
func (m boxMenus) any() bool {
	return m.attach.Get() || m.skills.Get() || m.reason.Get() || m.mode.Get() || m.model.Get() || m.meter.Get() || m.send.Get()
}

// boxWords are the box's field's name and placeholder, and what its send
// button does.
type boxWords struct {
	label, placeholder, action string
}

func (a *app) boxWordsOf(dev *mg.Memo[gateway.DeviceView], mode composerMode, cont, screen, sched bool) boxWords {
	w := boxWords{locales.AskSteerField(), locales.AssistantPlaceholder(), locales.SendSend()}
	if dev != nil {
		w = boxWords{locales.AskField(), locales.AskPlaceholder(dev.Get().Info.Name), locales.AskStart()}
	}
	back := mode == modeHandBack || mode == modeDone || mode == modeAnswer
	switch {
	case back && dev != nil:
		ctl := a.controlAt(dev.Get())
		w = boxWords{locales.NeedsNoteFor(ctl.who), locales.ComposerHandBackPlaceholder(ctl.who), locales.PhoneHandBack()}
		switch {
		case mode == modeAnswer:
			w.placeholder, w.action = locales.ComposerDenyPlaceholder(ctl.who), locales.NeedsDeny()
		case ctl.done: // a handoff waits, held or not
			w.placeholder, w.action = locales.ComposerReplyPlaceholder(ctl.who), locales.NeedsDone()
		}
	case mode == modeRunning:
		w = boxWords{locales.AskSteerField(), locales.AskSteerPlaceholder(), locales.AskSend()}
	case cont:
		w = boxWords{locales.AskContinueField(), locales.AskContinuePlaceholder(), locales.AskContinue()}
	case sched:
		w.action = locales.ComposerSchedule()
	case screen:
		w.action = locales.ComposerAsk()
	}
	if screen && !back {
		w.placeholder = locales.ComposerScreenPlaceholder()
	}
	return w
}

// canSendNow says whether the box can send what it holds now.
func (a *app) canSendNow(dr *draft, blocked func() bool) bool {
	return mg.Untrack(func() bool { return !blocked() && dr.canSend() })
}

// setupCard is what the box shows while Ask Automan has no model or no key.
func (a *app) setupCard(mode composerMode) {
	mg.Column().Style(card, s.Padding(sp3), s.Margin(sp2, sp3, sp3, sp3), s.Gap(sp1), s.NoShrink(true)).Label(locales.AskTitle()).Children(func() {
		mg.Text(locales.AskTitle()).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold))
		mg.Text(locales.AskSetup()).Style(secondary, s.LineHeight(1.4))
		if mode == modeSetupModel {
			linkButton(locales.AskSetupModel()).Style(s.AlignSelf(s.Start), s.MarginTop(sp1)).OnClick(a.openAskSettings)
			return
		}
		linkButton(locales.AskSetupKey()).Style(s.AlignSelf(s.Start), s.MarginTop(sp1)).OnClick(func() {
			a.openProvider(a.pilotConfig().Provider)
		})
	})
}

// contextChips are what the message is about where the conversation takes
// that (the phones selected, else the group the wall shows), then the files
// and the pasted text that go with the message, each with a × that takes it out.
func (a *app) contextChips(dr *draft, tk *mg.Memo[takes]) {
	type chipKind uint8
	const (
		chipFile chipKind = iota
		chipPasted
		chipSel
		chipGroup
	)
	type chip struct {
		key, text string
		kind      chipKind
		i         int
	}
	chips := mg.NewMemoFunc(func() []chip {
		var out []chip
		if tk.Get().selection {
			if sel := a.wallSelection(); len(sel) > 0 {
				out = append(out, chip{key: "sel", text: locales.WallSelected(len(sel)), kind: chipSel})
			} else if gid := a.phone.wall.group.Get(); gid != "" {
				a.devices.Get()
				if g, ok := a.groupNamed(gid); ok {
					out = append(out, chip{key: "group:" + g.ID, text: g.Name, kind: chipGroup})
				}
			}
		}
		for i, f := range dr.files.Get() {
			out = append(out, chip{"f:" + f, filepath.Base(f), chipFile, i})
		}
		for i, t := range dr.pasted.Get() {
			out = append(out, chip{"p:" + strings.Repeat("|", i), locales.ComposerPasted(utf8.RuneCountInString(t)), chipPasted, i})
		}
		return out
	}, nil)
	mg.Show(func() bool { return len(chips.Get()) > 0 }, func() {
		mg.Row().Style(chipsRow).Children(func() {
			mg.For(chips, func(c chip) string { return c.key }, func(c chip) {
				ic := icAttach
				if c.kind == chipSel || c.kind == chipGroup {
					ic = icGrid
				}
				draftChip(ic, c.text, false, func() {
					switch c.kind {
					case chipSel:
						a.clearWallSelection()
					case chipGroup:
						a.showGroup("")
					case chipFile:
						if l := dr.files.Peek(); c.i < len(l) {
							dr.files.Set(slices.Delete(slices.Clone(l), c.i, c.i+1))
						}
					case chipPasted:
						if l := dr.pasted.Peek(); c.i < len(l) {
							dr.pasted.Set(slices.Delete(slices.Clone(l), c.i, c.i+1))
						}
					}
				})
			})
		})
	})
}

var chipsRow = s.Of(s.Wrap(true), s.Gap(6), s.Align(s.Center), s.Margin(sp1, sp1, sp2, sp1))

// pickFiles asks for files with the system's picker and adds them to the
// draft, off the main thread.
func (a *app) pickFiles(dr *draft) {
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	a.async.Go(func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.ComposerFiles(), Multiple: true})
		files, why := checkFiles(paths)
		a.post(func() {
			if err != nil {
				dr.err.Set(locales.SettingsErrChange(err.Error()))
				return
			}
			dr.addFiles(files, why)
		})
	})
}

// addDropped adds files dropped on the box: pictures as pictures, and the
// others as files where the conversation takes them (files), else as
// pictures, which they are not.
func (a *app) addDropped(dr *draft, paths []string, files bool) {
	var pics, others []string
	for _, p := range paths {
		if files && !slices.Contains(pictureTypes, strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")) {
			others = append(others, p)
		} else {
			pics = append(pics, p)
		}
	}
	a.async.Go(func() {
		pp, pwhy := readPictures(pics)
		ff, fwhy := checkFiles(others)
		a.post(func() {
			dr.addPictures(pp, pwhy)
			if len(others) > 0 {
				dr.addFiles(ff, nonEmpty(fwhy, pwhy))
			}
		})
	})
}

// checkFiles keeps the paths of the files a message takes, and says why
// the first it does not take is not.
func checkFiles(paths []string) ([]string, string) {
	var out []string
	why := ""
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > operator.MaxFileBytes {
			if why == "" {
				why = locales.ComposerFileBad(filepath.Base(p), operator.MaxFileBytes>>20)
			}
			continue
		}
		out = append(out, p)
	}
	return out, why
}

// boxExtra is what goes with the box's message: its screen, pictures, files
// and pasted text, and what it is about where the conversation takes that.
func (a *app) boxExtra(dr *draft, tk takes) operator.Extra {
	x := dr.extra()
	if tk.selection {
		x.Phones, x.Group = a.wallSelectionPeek(), a.phone.wall.group.Peek()
	}
	return x
}

// sendKeys are the keys that send what the box holds.
func sendKeys() string {
	if runtime.GOOS == "darwin" {
		return "↩"
	}
	return "Enter"
}

// whenDoneKeys are the keys that queue the box's message for when the
// running conversation would stop.
func whenDoneKeys() string {
	if runtime.GOOS == "darwin" {
		return "⌥⌘↩"
	}
	return "Ctrl+Alt+Enter"
}

// editQueuedKeys are the keys that take the queued messages back into the
// box.
func editQueuedKeys() string {
	if runtime.GOOS == "darwin" {
		return "⌥↑"
	}
	return "Alt+Up"
}

// boxFill is the fill of what sits on the box and of its buttons' hover:
// a gray a step off the card, which dark mode's card is too close to bg3
// for.
var boxFill = s.LightDark(s.Hex("#efeff2"), s.Hex("#323238"))

// toolButton is an icon button of the box's toolbar, filled while its menu
// shows (open), named in its tooltip.
func toolButton[V mg.StringValue, D mg.BoolValue](ic *mg.SVG, label V, open func() bool, disabled D) mg.Element {
	return mg.ButtonBase().Label(label).Tooltip(label).Disabled(disabled).DimDisabled(false).
		Style(toolBtn, s.When(open, toolOn)).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody))
	})
}

var (
	toolBtn = s.Of(s.Width(28), s.Height(30), s.Radius(rControl), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.TextColor(pal.ink2), fade, s.Hover(s.Background(boxFill), s.TextColor(pal.ink)),
		s.Disabled(s.Background(s.Transparent), s.TextColor(pal.ink3), s.Opacity(0.5)))
	toolOn = s.Of(s.Background(boxFill), s.TextColor(pal.ink))
)

// sendButton sends what the box holds, named action, with tip as its
// tooltip; dimmed while can says it holds nothing to send.
func sendButton[V mg.StringValue](action, tip V, sched, can func() bool) mg.Element {
	return mg.ButtonBase().Label(action).Tooltip(tip).Disabled(func() bool { return !can() }).DimDisabled(false).Style(sendBtn).
		Children(func() {
			mg.Icon(func() *mg.SVG { return pick(sched(), icClock, icSendUp) }).Style(s.FontSize(iconBody))
		})
}

var sendBtn = s.Of(s.Size(32), s.Radius(rControl), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
	s.Background(pal.accentBtn), s.TextColor(pal.white), fade,
	s.Hover(s.Background(primaryHover)), s.Pressed(s.Background(primaryPressed)),
	s.Disabled(s.Background(boxFill), s.TextColor(pal.ink3)))

// stopButton is the red Stop that holds the send button's place, in its
// shape, while something runs; Esc in the box stops too.
func stopButton(who func() string) mg.Element {
	return mg.ButtonBase().Label(locales.TasksStop()).Tooltip(func() string { return locales.DockStop(who()) + "  " + stopKeys }).
		Style(stopBtn).Children(func() { mg.Box().Style(s.Size(10), s.Radius(2.5), s.Background(pal.white)) })
}

var stopBtn = s.Of(s.Size(32), s.Radius(rControl), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(pal.redBtn), fade,
	s.Hover(s.Background(redBtnHover)), s.Pressed(s.Background(redBtnPressed)))

// stopKeys is the key that stops the conversation from the box.
const stopKeys = "Esc"

// sendControl is the send button. While the conversation runs (running)
// it shows only once the box holds something, beside Stop, and opens a
// menu of both ways to send on a right-click or ↑ while it has the focus,
// as pi's Send does.
func (a *app) sendControl(dr *draft, open *mg.Signal[bool], words *mg.Memo[boxWords], sched, can, running func() bool, now, whenDone func()) {
	action := func() string { return words.Get().action }
	mg.Show(func() bool { return !running() || can() }, func() {
		tip := func() string {
			if running() {
				return locales.AskSendMoreTip(action(), sendKeys())
			}
			return action() + "  " + sendKeys()
		}
		b := sendButton(action, tip, sched, can).Style(s.When(running, s.MarginLeft(6))).OnClick(now)
		more := func() {
			if mg.Untrack(running) {
				open.Set(true)
			}
		}
		b.OnPointer(func(ev mg.PointerEvent) {
			if ev.Kind == mg.PointerPress && ev.Button == 1 {
				more()
			}
		}).OnShortcut(0, mg.KeyUp, more)
		mg.PopoverBase(b, open, func(panel mg.Element) {
			panel.Style(popPanel, s.Width(sendMenuW)).Label(locales.AskSendMore())
			menuRow(icSendUp, action, sendKeys(), nil, false).AutoFocus().OnClick(func() { open.Set(false); now() })
			menuRow(icClock, locales.AskSendWhenDone(), whenDoneKeys(), nil, false).OnClick(func() { open.Set(false); whenDone() })
		}, mg.Placement{Side: mg.SideTop, Align: s.End, Offset: 6})
	})
}

// phoneIcon is a phone's icon by its platform.
func phoneIcon(d gateway.DeviceView) *mg.SVG {
	if d.Info.Platform == "ios" {
		return icIphone
	}
	return icAndroid
}

// send does what the box is for: starts a conversation, steers the one
// that runs, or continues the one that ended.
func (a *app) send(mode composerMode, dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread], dr *draft, defs []operator.Definition) {
	t := th.Peek()
	x := a.sendExtra(defs, dev != nil, t, mode != modeRunning && mode != modeContinue, dr)
	switch mode {
	case modeHandBack, modeDone:
		if dev != nil {
			d := dev.Peek()
			a.giveBack(d.Info.ID, mg.Untrack(func() control { return a.controlAt(d) }))
		}
	case modeAnswer:
		if dev != nil {
			id := dev.Peek().Info.ID
			for _, n := range a.needs.Peek() {
				if n.DeviceID == id && n.Kind == gateway.NeedApproval {
					a.denyNeed(n)
					break
				}
			}
		}
	case modeRunning:
		a.queue(t, dr, x, a.opt.Pilot.Steer)
	case modeContinue:
		a.continueConv(t, dr, x)
	case modeNew, modeNewOnly:
		var d *gateway.DeviceView
		if dev != nil {
			v := dev.Peek()
			d = &v
		}
		if d != nil && dr.sched.Peek() != nil {
			a.saveDraftSchedule(d.Info.ID, dr)
			return
		}
		a.startConversation(d, dr, defs, x)
	}
}

// sendExtra is what goes with the box's message as it goes: long words
// become pasted text where the conversation takes files.
func (a *app) sendExtra(defs []operator.Definition, onPhone bool, th thread, first bool, dr *draft) operator.Extra {
	tk := a.takesOf(defs, mg.Untrack(func() string { return a.boxAgent(defs, onPhone, th, first, dr) }))
	if tk.files && dr.sched.Peek() == nil {
		dr.keepLong()
	}
	return a.boxExtra(dr, tk)
}

// followUp sends the box's message to the running conversation for when it
// would stop.
func (a *app) followUp(th *mg.Memo[thread], dr *draft, defs []operator.Definition) {
	t := th.Peek()
	if t.conv == nil {
		return
	}
	a.queue(t, dr, a.sendExtra(defs, true, t, false, dr), a.opt.Pilot.FollowUp)
}

// continueConv goes on with the thread's conversation, which ended, with
// the box's message; one the runner does not hold yet goes on once it
// opens.
func (a *app) continueConv(th thread, dr *draft, x operator.Extra) {
	err := a.opt.Pilot.Continue(th.conv.ID, dr.words(), dr.quotes.Peek(), x)
	switch {
	case err == nil:
		dr.sent()
		a.pilotChanged()
	case errors.Is(err, operator.ErrNotLoaded):
		dr.again = true
		a.right.opening[th.conv.ID] = true
		a.opt.Pilot.Open(th.conv.ID)
	default:
		dr.err.Set(locales.AskErrSend(a.errorText(err)))
	}
}

// startConversation starts the conversation typed in dr, a new
// conversation's draft: on phone d with Ask Automan's agent, or on All
// phones (nil) with the agent chosen, with what goes with it: the skills
// it may use, its mode, and what the message carries.
func (a *app) startConversation(d *gateway.DeviceView, dr *draft, defs []operator.Definition, x operator.Extra) {
	cfg, key, device := a.pilotConfig(), allPhones, ""
	if d != nil {
		key, device = d.Info.ID, d.Info.ID
	} else {
		cfg.Agent = assistantAgentOf(defs, dr.agent.Peek())
	}
	id, err := a.opt.Pilot.Start(cfg, operator.Request{Device: device, Task: strings.TrimSpace(dr.words()), Skills: dr.skills.Peek(),
		Mode: dr.mode.Peek(), Extra: x})
	var noSkill *operator.NoSkillError
	switch {
	case err == nil:
		dr.sent()
		a.pickThread(key, threadRef{Conv: id})
		a.pilotChanged()
	case errors.Is(err, operator.ErrNoTask):
	case errors.Is(err, operator.ErrNoModel):
		a.openAskSettings()
	case errors.As(err, &noSkill):
		a.toast(locales.AskErrNoSkill(noSkill.Name))
	default:
		dr.err.Set(locales.AskErrStart(a.errorText(err)))
	}
}

// queue sends the box's message with x to the running conversation, now
// (Steer) or for when it would stop (FollowUp).
func (a *app) queue(th thread, dr *draft, x operator.Extra, add func(id, text string, quotes []string, x operator.Extra) (hrt.Message, error)) {
	_, err := add(th.conv.ID, dr.words(), dr.quotes.Peek(), x)
	switch {
	case err == nil:
		dr.sent()
		a.pilotChanged()
	case errors.Is(err, operator.ErrNotRunning):
		// The task ended meanwhile: the words wait for Continue.
		dr.err.Set("")
	case errors.Is(err, operator.ErrEmpty):
	default:
		dr.err.Set(locales.AskErrSend(err.Error()))
	}
}

// queued is a message that waits for the running conversation: read with
// its next request (next) or when it would stop.
type queued struct {
	id, text   string
	next, mine bool
}

// queuedTray shows the messages that wait for the running conversation in
// a tray over the box, one line each with when Automan reads it; each of
// the person's own goes back into the box to edit, or is withdrawn, and
// Take all back (Alt+Up) takes them all, as pi's editor does. Another's
// only shows.
func (a *app) queuedTray(th *mg.Memo[thread], dr *draft) {
	rows := mg.NewMemoFunc(func() []queued {
		c := th.Get().conv
		if c == nil {
			return nil
		}
		var out []queued
		for _, q := range []struct {
			next bool
			ms   []hrt.Message
		}{{true, c.Steering}, {false, c.FollowUp}} {
			for _, m := range q.ms {
				text := strings.Join(strings.Fields(m.Text), " ")
				if m.From != "" {
					text = m.From + ": " + text
				}
				out = append(out, queued{m.ID, text, q.next, m.From == ""})
			}
		}
		return out
	}, func(x, y []queued) bool { return slices.Equal(x, y) })
	mine := func() bool { return slices.ContainsFunc(rows.Get(), func(q queued) bool { return q.mine }) }
	take := func(q queued, edit bool) {
		c := th.Peek().conv
		if c == nil {
			return
		}
		if m, ok := a.opt.Pilot.TakeQueued(c.ID, q.id); ok && edit {
			a.intoBox(dr, []hrt.Message{m})
		}
		a.pilotChanged()
	}
	mg.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		mg.Column().Style(queueTray, bannerIn).Role(mg.RoleList).Label(locales.AskQueued()).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Padding(0, 2, 2, 2)).Children(func() {
				mg.Text(func() string { return locales.AskQueuedCount(len(rows.Get())) }).Style(caption, s.TextColor(pal.ink2), s.Grow(1), s.MinWidth(0))
				mg.Show(mine, func() {
					quietLink(locales.AskQueueTakeAll()).Tooltip(editQueuedKeys()).OnClick(func() {
						if c := th.Peek().conv; c != nil {
							a.editQueued(c.ID, dr)
						}
					})
					mg.Text(editQueuedKeys()).Style(queueKey)
				})
			})
			mg.For(rows, func(q queued) string { return q.id }, func(q queued) {
				mg.Row().Style(queueItem).Group().Role(mg.RoleListItem).Children(func() {
					tag, ink, fill := locales.AskQueueWhenDone(), pal.ink2, pal.bg3
					if q.next {
						tag, ink, fill = locales.AskQueueNext(), pal.accentInk, pal.accentTint
					}
					mg.Text(tag).Style(queueTag, s.TextColor(ink), s.Background(fill))
					mg.Text(q.text).Style(secondary, s.MaxLines(1), s.Grow(1), s.MinWidth(0), s.When(func() bool { return !q.mine }, s.TextColor(pal.ink3)))
					if !q.mine {
						return
					}
					mg.Row().Style(queueActs).Children(func() {
						quietLink(locales.AskQueueEdit()).OnClick(func() { take(q, true) })
						iconButton(icX, locales.AskQueueWithdraw(), locales.AskQueueWithdraw(), false).Style(s.Size(22)).OnClick(func() { take(q, false) })
					})
				})
			})
		})
	})
}

// editQueued takes the person's queued messages back into the box, as
// pi's Alt+Up does: their words, joined by blank lines, before what the box
// holds, and their quotes, pictures and question about the screen with it.
// Messages of others stay queued.
func (a *app) editQueued(id string, dr *draft) {
	a.intoBox(dr, a.opt.Pilot.ClearQueue(id))
	a.pilotChanged()
}

// takeReturned takes what a stopped conversation gave back into its box,
// off the main thread, once at a time.
func (a *app) takeReturned(id string) {
	if a.right.taking[id] {
		return
	}
	a.right.taking[id] = true
	dr := a.draftOf(id)
	pilot := a.opt.Pilot
	a.async.Go(func() {
		ms, err := pilot.TakeReturned(id)
		a.post(func() {
			delete(a.right.taking, id)
			if err != nil {
				dr.err.Set(locales.AskErrSend(err.Error()))
				return
			}
			a.intoBox(dr, ms)
		})
	})
}

// intoBox puts messages back into a draft, before what it holds.
func (a *app) intoBox(dr *draft, ms []hrt.Message) {
	if len(ms) == 0 {
		return
	}
	var texts []string
	var pics []picture
	why := ""
	for _, m := range ms {
		if t := strings.TrimSpace(m.Text); t != "" {
			texts = append(texts, t)
		}
		for _, q := range m.Quotes {
			dr.quote(q)
		}
		if operator.AsksScreen(m) {
			dr.screen.Set(true)
		}
		for _, im := range m.Images {
			if pic, bad := loadPicture(locales.ComposerPicture(len(pics)+1), im.Data); bad != "" {
				why = bad
			} else {
				pics = append(pics, pic)
			}
		}
	}
	if t := strings.TrimSpace(dr.text.Peek()); t != "" {
		texts = append(texts, dr.text.Peek())
	}
	dr.text.Set(strings.Join(texts, "\n\n"))
	dr.addPictures(pics, why)
}

// recheckKey has the key looked up again, once, after the thread's
// conversation ended for want of a working key: the key may have changed
// since.
func (a *app) recheckKey(th *mg.Memo[thread]) {
	type end struct {
		key string
		at  time.Time
	}
	mg.Watch(func() end {
		st := th.Get().conv
		if st == nil || st.End != hrt.NoKey && st.End != hrt.BadKey {
			return end{}
		}
		return end{st.Config.KeyName(), st.Ended}
	}, func(e, _ end) {
		if e.key != "" {
			a.forgetKey(e.key)
		}
	})
}

// askReady reports whether Ask Automan can start a task, followed: a model
// is picked and on, and its provider has the key it needs. known is false
// while the key was not looked up yet.
func (a *app) askReady() (ready, known bool) {
	cfg := a.askConfig()
	if cfg.NoModel() {
		return false, true
	}
	if cfg.KeyOptional() {
		return true, true
	}
	return a.askKey(cfg.KeyName())
}

// selectedQuote is the text a selection holds, its paragraphs' parts
// joined by newlines, "" when it is only space.
func selectedQuote(parts []mg.SelectedText) string {
	var out []string
	for _, p := range parts {
		r := []rune(p.Text)
		from, to := min(max(p.Start, 0), len(r)), min(max(p.End, 0), len(r))
		if from < to {
			out = append(out, string(r[from:to]))
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// quoteText is a passage of Automan's reply the person quoted, as a quote:
// dimmed, after a bar down its left side, in at most lines lines (all for
// 0), and named as a quote for assistive technology.
func quoteText(q string, size float32, lines int) mg.Element {
	t := mg.Text(q).Label(locales.AskQuoted(q)).Style(quoteStyle, s.FontSize(size))
	if lines > 0 {
		t.Style(s.MaxLines(lines))
	}
	return t
}

var quoteStyle = s.Of(s.LineHeight(1.4), s.TextColor(pal.ink2), s.PaddingLeft(sp2), s.BorderWidth(0, 0, 0, 2), s.BorderColor(pal.accent.Alpha(0.4)))

// limitText is a task's cost limit: in dollars, or in tokens for a model
// whose prices Automan does not know.
func limitText(cfg operator.Config) string {
	if !cfg.Priced() {
		return locales.AskTokens(int(cfg.TokenLimit()))
	}
	return dollars(cfg.MaxCost)
}

// composerMinHeight is the height of two lines of the box's words, the
// least the person drags them to.
const composerMinHeight = 2*fsBody*1.5 + 2*sp1

// composerFit keeps a height of the box's words within two lines and most
// of the window, wh high.
func composerFit(h, wh float32) float32 {
	return clampF(h, composerMinHeight, max(composerMinHeight, wh*0.6))
}

// composerSize gives the box's words the height the person dragged them
// to, else grows them with the text from two lines to six. While dragging,
// dragH overrides ComposerHeight without mutating global settings on every
// PointerMove.
func (a *app) composerSize(area *mg.TextAreaElement, dragH *mg.Signal[float32]) {
	size := mg.Current().Size()
	area.Lines(2, 6)
	fit := mg.NewMemo(func() float32 {
		h := dragH.Get()
		if h < 0 {
			h = a.settings.Get().ComposerHeight
		}
		if h <= 0 {
			return 0
		}
		return composerFit(h, size.Get().Height)
	})
	sizeLen := func() s.Length {
		if h := fit.Get(); h > 0 {
			return s.Px(h)
		}
		return s.Auto
	}
	minLen := func() s.Length {
		if h := fit.Get(); h > 0 {
			return s.Px(h)
		}
		return s.Px(0)
	}
	area.Style(
		s.Height(sizeLen),
		s.MinHeight(minLen),
		s.MaxHeight(sizeLen),
	)
}

// composerGrip is the box's top edge, which the pointer drags to make its
// words taller or shorter; a grip shows on it under the pointer, and a
// double click gives the words back their own height.
func (a *app) composerGrip(area *mg.TextAreaElement, dragH *mg.Signal[float32]) {
	size := mg.Current().Size()
	var from, start float32
	dragging := mg.NewSignal(false)
	mg.Box().Group().Style(gripEdge).Tooltip(locales.ComposerResize()).OnPointer(func(ev mg.PointerEvent) {
		switch ev.Kind {
		case mg.PointerPress:
			if ev.Clicks == 2 {
				dragH.Set(-1)
				a.changeSettings(func(st *Settings) { st.ComposerHeight = 0 })
				return
			}
			from, start = ev.Window.Y, area.Bounds().H
			if h := a.settings.Peek().ComposerHeight; h > 0 {
				start = composerFit(h, size.Peek().Height)
			}
			dragging.Set(true)
		case mg.PointerMove:
			if dragging.Peek() {
				dragH.Set(composerFit(start-(ev.Window.Y-from), size.Peek().Height))
			}
		case mg.PointerRelease, mg.PointerCancel:
			if dragging.Peek() {
				if h := dragH.Peek(); h >= 0 {
					a.changeSettings(func(st *Settings) { st.ComposerHeight = h })
				}
				dragH.Set(-1)
			}
			dragging.Set(false)
		}
	}).Children(func() {
		mg.Box().Style(gripBar, s.When(dragging, s.Opacity(1), s.Background(pal.accent)))
	})
}

var (
	gripEdge = s.Of(s.Position(s.Absolute), s.Left(rSheet), s.Right(rSheet), s.Top(-6), s.Height(12), s.Cursor(s.CursorResizeNS),
		s.Align(s.Center), s.Justify(s.Center))
	gripBar = s.Of(s.Width(36), s.Height(4), s.Radius(2), s.Background(pal.line2), s.Opacity(0), fade, s.GroupHover(s.Opacity(1)))
)
