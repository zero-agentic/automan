package ui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// The box under a thread, a phone's or All phones': a message to Automan
// with the pictures, the screen, the files and the long pasted text that go
// with it, and on All phones what it is about (the phones selected, the
// group the wall shows) as chips. What a message carries besides words and
// pictures follows the definition of the conversation it goes to (takes).
// While the conversation runs it is pi's editor.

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
	modeHandBack                       // a note as the person hands the phone back
	modeDone                           // a reply as the person answers the agent's handoff
	modeAnswer                         // a reason as the person denies the approval that waits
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

// composerFor is the box's mode on a thread of phone d (nil on All
// phones), its draft, and why it cannot start when it cannot. While the
// person holds the phone during a task, or the agent waits for them on it,
// the box is for their note, whoever's the task and whatever the thread
// shows.
func (a *app) composerFor(d *gateway.DeviceView, th thread) (mode composerMode, dr *draft, why string) {
	key := allPhones
	if d != nil {
		key = d.Info.ID
		switch ctl := a.controlAt(*d); {
		case ctl.state == ctlInControl:
			return modeHandBack, a.backDraft(key, ctl), ""
		case ctl.state == ctlWaiting:
			return modeDone, a.backDraft(key, ctl), ""
		case ctl.state == ctlAnswer && a.approvalOn(key):
			return modeAnswer, a.backDraft(key, ctl), ""
		}
	}
	ready, known := a.askReady()
	in := composerIn{
		Pilot:    a.pilotOn(),
		Model:    !a.pilotConfig().NoModel(),
		KeyKnown: known,
		Key:      ready,
		Thread:   th.conv != nil,
	}
	if th.conv != nil {
		in.Running, in.Continuable = th.conv.Running(), th.conv.Continuable
	}
	if d != nil {
		why = a.busyWhy(*d, th)
	}
	in.Busy = why != ""
	mode = chooseMode(in)
	switch {
	case mode == modeRunning || mode == modeContinue:
		return mode, a.draftOf(th.conv.ID), ""
	case mode == modeBlocked && in.Continuable:
		return mode, a.draftOf(th.conv.ID), why
	}
	return mode, a.draftOf(newDraft(key)), why
}

// busyWhy is why the box cannot start or continue on phone d: another
// task runs on it, or it is offline; "" when it can.
func (a *app) busyWhy(d gateway.DeviceView, th thread) string {
	if t := a.taskOf(d.Info.ID); t != nil && running(t.State) {
		return locales.AskBusy(nonEmpty(t.Agent, locales.AskAnotherAgent()), d.Info.Name)
	}
	if s, ok := a.activeConv(d.Info.ID); ok && (th.conv == nil || s.ID != th.conv.ID) {
		return locales.AskBusy("Automan", d.Info.Name)
	}
	if d.Status == gateway.DeviceOffline {
		return locales.PhoneOffline(d.Info.Name)
	}
	return ""
}

// activeConv is the conversation that runs on a phone.
func (a *app) activeConv(device string) (operator.Status, bool) {
	if a.opt.Pilot == nil {
		return operator.Status{}, false
	}
	return a.opt.Pilot.Active(device)
}

// takes is what a message to a conversation carries besides its words,
// quotes and pictures, as the conversation's definition takes it: files
// and pasted text (files, datasets), and what it is about (subagent, jobs).
type takes struct{ files, selection bool }

// takesOf is what a message to a conversation of the agent named takes.
func (a *app) takesOf(agent string) takes {
	if a.opt.Pilot == nil || a.opt.Pilot.Definitions() == nil {
		return takes{}
	}
	a.readDefs()
	for _, d := range a.defs.list {
		if d.Name == agent {
			return takes{files: a.opt.Pilot.TakesFiles(d), selection: a.opt.Pilot.TakesSelection(d)}
		}
	}
	return takes{}
}

// boxAgent is the agent the box's message goes to: the conversation's,
// unless it starts one (first), which on a phone runs Ask Automan's agent
// and on All phones the one chosen.
func (a *app) boxAgent(d *gateway.DeviceView, th thread, first bool, dr *draft) string {
	switch {
	case !first && th.conv != nil:
		return th.conv.Config.AgentName()
	case d == nil:
		return a.assistantAgentOf(dr)
	}
	return a.pilotConfig().AgentName()
}

// boxStop is what the box's Stop stops, named who: on a phone, Automan's
// conversation or an outside agent's task that runs on it, whichever
// thread shows; on All phones, the conversation shown while it runs. ok is
// false when nothing runs.
func (a *app) boxStop(d *gateway.DeviceView, th thread) (who string, stop func(), ok bool) {
	if d == nil {
		if th.conv == nil || !th.conv.Running() {
			return "", nil, false
		}
		id := th.conv.ID
		return "Automan", func() { a.opt.Pilot.Stop(id) }, true
	}
	id := d.Info.ID
	stop = func() { a.stop(id) }
	if _, ok := a.activeConv(id); ok {
		return "Automan", stop, true
	}
	if t := a.taskOf(id); t != nil && running(t.State) {
		return nonEmpty(t.Agent, locales.AgentGenericStart()), stop, true
	}
	return "", nil, false
}

// composer is the box under a thread of phone d (nil on All phones): a
// message that starts a conversation, a message to the one that runs, or
// the next once it ended.
func (a *app) composer(c *mg.Context, d *gateway.DeviceView, th thread) {
	a.recheckKey(th)
	mode, dr, why := a.composerFor(d, th)
	if th.conv != nil {
		// A Continue that waited for its conversation to open goes on.
		if cd := a.drafts[th.conv.ID]; cd != nil && cd.again {
			cd.again = false
			if mode == modeContinue {
				a.send(mode, d, th, cd)
			}
		}
		// What a stop gave back comes into the box.
		if len(th.conv.Returned) > 0 {
			a.takeReturned(th.conv.ID)
		}
	}
	p := pal(c)
	who, stop, stops := a.boxStop(d, th)
	switch mode {
	case modeNone:
		if stops {
			// No box, as Ask Automan is off: Stop alone.
			mg.Row(c).Shrink(0).Padding(sp2, sp3, sp3, sp3).Children(func() {
				mg.Spacer(c)
				if stopControl(c, mg.Element{}, true, who) {
					stop()
				}
			})
			return
		}
		mg.Box(c).Height(sp3).Shrink(0) // the dock's bottom edge
		return
	case modeSetupModel, modeSetupKey:
		a.setupCard(c, mode)
		return
	}
	blocked := mode == modeBlocked
	// back: the box holds the note of a hand-back or of Done, or the
	// reason of a Deny.
	back := mode == modeHandBack || mode == modeDone || mode == modeAnswer
	// cont: the box is for the next message of the thread's conversation.
	cont := mode == modeContinue || blocked && th.conv != nil && th.conv.Continuable
	// first: what the box sends starts a conversation, which alone takes a
	// schedule.
	first := mode != modeRunning && !cont && !back
	tk := a.takesOf(a.boxAgent(d, th, first, dr))
	note := func(ic *mg.SVG, text string, col mg.Color) {
		mg.Row(c).Gap(6).AlignItems(mg.Center).Margin(sp2, 14, 0, 14).Role(mg.RoleStatus).Children(func() {
			if ic != nil {
				mg.Icon(c, ic).FontSize(iconSmall).TextColor(col)
			}
			mg.Text(c, text).FontSize(fsCaption).LineHeight(1.4).TextColor(col).Grow(1).MinWidth(0)
		})
	}
	if why != "" {
		note(icAlert, why, p.ink2)
	}
	if dr.err != "" {
		note(nil, dr.err, p.red)
	}
	if mode == modeNewOnly {
		note(nil, locales.ComposerNewOnly(), p.ink2)
	}
	label, placeholder, action := locales.AskSteerField(), locales.AssistantPlaceholder(), locales.SendSend()
	if d != nil {
		label, placeholder, action = locales.AskField(), locales.AskPlaceholder(d.Info.Name), locales.AskStart()
	}
	switch {
	case back:
		ctl := a.controlAt(*d)
		label, placeholder, action = locales.NeedsNoteFor(ctl.who), locales.ComposerHandBackPlaceholder(ctl.who), locales.PhoneHandBack()
		switch {
		case mode == modeAnswer:
			placeholder, action = locales.ComposerDenyPlaceholder(ctl.who), locales.NeedsDeny()
		case ctl.done: // a handoff waits, held or not
			placeholder, action = locales.ComposerReplyPlaceholder(ctl.who), locales.NeedsDone()
		}
	case mode == modeRunning:
		label, placeholder, action = locales.AskSteerField(), locales.AskSteerPlaceholder(), locales.AskSend()
	case cont:
		label, placeholder, action = locales.AskContinueField(), locales.AskContinuePlaceholder(), locales.AskContinue()
	case dr.sched != nil:
		action = locales.ComposerSchedule()
	case dr.screen:
		action = locales.ComposerAsk()
	}
	if dr.screen && !back {
		placeholder = locales.ComposerScreenPlaceholder()
	}
	// The box never changes what it does silently: words typed for one
	// thing that would now do another say so.
	if strings.TrimSpace(dr.text) == "" || dr.text != dr.typed {
		dr.typedIn, dr.typed = mode, dr.text
	}
	if dr.typedIn != mode && !blocked {
		note(nil, locales.ComposerKeysNow(sendKeys(), action), p.accentInk)
	}
	attach := !blocked && !back && dr.sched == nil
	menus := a.ask.menuOpen()
	var area mg.Element
	box := mg.Column(c.Key("composer")).Label(locales.AskTitle()).Role(mg.RoleGroup).Margin(sp2, sp3, sp3, sp3).Padding(sp2).Radius(rSheet).Border(1, p.line2).Background(p.card)
	if box.FocusWithin() || menus {
		box.BorderColor(p.accent).Shadow(0, 0, 0, 3, p.accent.Alpha(0.15))
	}
	if attach {
		if files := box.DroppedFiles(); files != nil {
			a.addDropped(dr, files, tk.files)
		}
		if box.FileDragOver() {
			box.Border(2, p.accent)
		}
	}
	if blocked {
		box.Background(p.bg2)
	}
	box.Children(func() {
		if mode == modeRunning {
			a.queuedRows(c, th, dr)
		}
		if !back {
			a.contextChips(c, dr, tk)
			a.composerChips(c, dr)
		}
		area = mg.TextArea(c.Key("text-"+dr.key+"-"+strconv.Itoa(dr.gen)), &dr.text).Label(label).Placeholder(placeholder).PlaceholderColor(p.hint).MinHeight(0).
			Background(mg.Transparent).Border(0, mg.Transparent).Padding(sp1).FocusRing(false).FontSize(fsBody).LineHeight(1.5).Disabled(blocked)
		a.composerSize(c, area)
		if attach {
			area.OnPaste(func(text string) bool {
				if text == "" {
					return a.pastePicture(dr)
				}
				if tk.files && utf8.RuneCountInString(text) > operator.MaxPastedChars {
					dr.pasted = append(slices.Clone(dr.pasted), text)
					return true
				}
				return false
			})
		}
		enterSends(area, dr)
		if dr.focus {
			area.Focus()
			dr.focus = false
		}
		if mode == modeRunning && area.Shortcut(mg.Alt, mg.KeyUp) {
			a.editQueued(th.conv.ID, dr)
		}
		mg.Row(c).AlignItems(mg.Center).Margin(6, 0, 0, 0).Children(func() {
			if back {
				// The card and the header have the answer without words;
				// the box sends it with them.
				mg.Spacer(c)
				words := strings.TrimSpace(dr.text) != ""
				if stops && !words && stopControl(c, area, menus, who) {
					stop()
				}
				if !stops || words {
					b := sendButton(c, action, action+"  "+sendKeys(), false, words)
					if enter := dr.takeEnter(); words && (b.Clicked() || enter || area.Shortcut(mg.Cmd, mg.KeyEnter)) {
						a.send(mode, d, th, dr)
					}
				}
				return
			}
			a.attachButton(c, d, dr, attach, tk.files)
			// conv is the conversation the box goes on with: its skills, model
			// and reasoning, else a new conversation's.
			conv := th.conv
			if first {
				conv = nil
			}
			a.skillsButton(c, dr, conv, attach || conv != nil)
			a.reasonButton(c, conv)
			a.modeButton(c, dr, conv)
			switch {
			case first && d == nil:
				a.assistantAgentButton(c, dr)
			case first && a.schedOn():
				on := dr.sched != nil
				b := toolButton(c, "sched", icClock, locales.SchedButton(), false, blocked || dr.screen || len(dr.pics) > 0 || len(dr.files)+len(dr.pasted) > 0, 0)
				if on {
					b.TextColor(p.accent)
				}
				if b.Clicked() {
					a.scheduleDraft(d.Info.ID, dr)
				}
			}
			laid := a.ask.laid
			a.ask.laid = a.ask.fit
			name, need := a.modelChip(c, conv, a.ask.fit > 0)
			share := a.contextMeter(c, conv, a.ask.fit > 1)
			gap := mg.Spacer(c)
			if fit := toolbarFit(laid, name.Bounds().W+gap.Bounds().W, need, share); fit != a.ask.fit {
				a.ask.fit = fit
				c.AnimationFrame()
			}
			if stops && stopControl(c, area, menus, who) {
				stop()
			}
			if blocked && stops {
				return // another's task runs: Stop alone
			}
			choice := a.sendControl(c, area, dr.takeEnter(), action, dr.sched != nil, !blocked && a.canSend(dr), mode == modeRunning)
			if choice != sendNot && tk.files && dr.sched == nil {
				dr.keepLong() // a schedule keeps its words
			}
			switch choice {
			case sendNow:
				a.send(mode, d, th, dr)
			case sendWhenDone:
				a.queue(th, dr, a.boxExtra(dr, tk), a.opt.Pilot.FollowUp)
			}
		})
		a.composerGrip(c, area)
	})
}

// setupCard is what the box shows while Ask Automan has no model or no key.
func (a *app) setupCard(c *mg.Context, mode composerMode) {
	p := pal(c)
	card(c, mg.Column(c.Key("composer")).Padding(sp3)).Margin(sp2, sp3, sp3, sp3).Gap(sp1).Label(locales.AskTitle()).Children(func() {
		mg.Text(c, locales.AskTitle()).FontSize(fsSmall).FontWeight(fwSemibold)
		mg.Text(c, locales.AskSetup()).FontSize(fsSmall).LineHeight(1.4).TextColor(p.ink2)
		if mode == modeSetupModel {
			if linkButton(c, locales.AskSetupModel()).AlignSelf(mg.Start).Margin(sp1, 0, 0, 0).Clicked() {
				a.openAskSettings()
			}
		} else if linkButton(c, locales.AskSetupKey()).AlignSelf(mg.Start).Margin(sp1, 0, 0, 0).Clicked() {
			a.openProvider(a.pilotConfig().Provider)
		}
	})
}

// contextChips are what the message is about where the conversation takes
// that: the phones selected, else the group the wall shows, each with a ×
// that clears it; then the files and the pasted text that go with it.
func (a *app) contextChips(c *mg.Context, dr *draft, tk takes) {
	var sel []string
	g, group := a.groupNamed(a.grid.group)
	if tk.selection {
		sel = a.wallSelection()
	} else {
		group = false
	}
	if len(sel) == 0 && !group && len(dr.files) == 0 && len(dr.pasted) == 0 {
		return
	}
	mg.Row(c).Wrap().Gap(6).AlignItems(mg.Center).Margin(sp1, sp1, sp2, sp1).Children(func() {
		switch {
		case len(sel) > 0:
			if draftChip(c, "sel", icGrid, locales.WallSelected(len(sel)), false) {
				a.grid.sel, a.grid.anchor = nil, ""
			}
		case group:
			if draftChip(c, "group", icGrid, g.Name, false) {
				a.showGroup("")
			}
		}
		for i, f := range dr.files {
			if draftChip(c, "file-"+strconv.Itoa(i), icAttach, filepath.Base(f), false) {
				dr.files = slices.Delete(slices.Clone(dr.files), i, i+1)
			}
		}
		for i, t := range dr.pasted {
			if draftChip(c, "pasted-"+strconv.Itoa(i), icAttach, locales.ComposerPasted(utf8.RuneCountInString(t)), false) {
				dr.pasted = slices.Delete(slices.Clone(dr.pasted), i, i+1)
			}
		}
	})
}

// pickFiles asks for files with the system's picker and adds them to the
// draft, off the main thread.
func (a *app) pickFiles(dr *draft) {
	if a.ask.picking {
		return
	}
	a.ask.picking = true
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	go func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.ComposerFiles(), Multiple: true})
		files, why := checkFiles(paths)
		a.post(func() {
			a.ask.picking = false
			if err != nil {
				dr.err = locales.SettingsErrChange(err.Error())
				return
			}
			dr.addFiles(files, why)
		})
	}()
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
	go func() {
		pp, pwhy := readPictures(pics)
		ff, fwhy := checkFiles(others)
		a.post(func() {
			dr.addPictures(pp, pwhy)
			if len(others) > 0 {
				dr.addFiles(ff, nonEmpty(fwhy, pwhy))
			}
		})
	}()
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

// addFiles adds files to the draft, operator.MaxFiles at most with the
// pasted text, and says why one was not.
func (d *draft) addFiles(paths []string, why string) {
	d.err = why
	for _, p := range paths {
		if len(d.files)+len(d.pasted) >= operator.MaxFiles {
			d.err = locales.ComposerFilesMax(operator.MaxFiles)
			break
		}
		if !slices.Contains(d.files, p) {
			d.files = append(slices.Clone(d.files), p)
		}
	}
	d.focus = true
}

// keepLong makes words longer than a message's pasted text, which the
// conversation keeps as a file.
func (d *draft) keepLong() {
	if utf8.RuneCountInString(d.text) > operator.MaxPastedChars {
		d.pasted, d.text = append(slices.Clone(d.pasted), d.text), ""
		d.gen++
	}
}

// assistantAgents are the agents without a phone, Automan's assistant first.
func (a *app) assistantAgents() []string {
	if a.opt.Pilot.Definitions() == nil {
		return []string{assistantAgent}
	}
	a.readDefs()
	var out []string
	for _, d := range a.defs.list {
		if !d.HasPhone() {
			out = append(out, d.Name)
		}
	}
	return out
}

// assistantAgentOf is the agent a new conversation of dr runs: the one chosen,
// while it is there, else the first.
func (a *app) assistantAgentOf(dr *draft) string {
	switch agents := a.assistantAgents(); {
	case slices.Contains(agents, dr.agent):
		return dr.agent
	case len(agents) > 0:
		return agents[0]
	}
	return assistantAgent
}

// assistantAgentButton chooses the agent of a new conversation, when there is
// more than one without a phone.
func (a *app) assistantAgentButton(c *mg.Context, dr *draft) {
	agents := a.assistantAgents()
	if len(agents) < 2 {
		return
	}
	cur := a.assistantAgentOf(dr)
	button(c, cur, btnOpt{small: true}).Tooltip(locales.AssistantAgent()).PopoverMenuButton(func(m *mg.Menu) {
		for _, name := range agents {
			if m.Item(name).Checked(name == cur).Chosen() {
				dr.agent = name
			}
		}
	})
}

// boxExtra is what goes with the box's message: its screen, pictures, files
// and pasted text, and what it is about where the conversation takes that.
func (a *app) boxExtra(dr *draft, tk takes) operator.Extra {
	x := dr.extra()
	if tk.selection {
		x.Phones, x.Group = a.wallSelection(), a.grid.group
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

// enterSends has Enter in the box send it, read at the next frame
// (takeEnter); Shift+Enter and Alt (Option)+Enter break the line, and an
// input method's Enter stays its own.
func enterSends(area mg.Element, dr *draft) {
	area.OnTextKey(func(k mg.TextKey) bool {
		if k.Key != mg.KeyEnter || k.Mods != 0 {
			return false
		}
		dr.enter = true
		return true
	})
	if area.Shortcut(mg.Alt, mg.KeyEnter) { // the text area breaks the line on Shift+Enter only
		from, to := area.TextSelection()
		area.ReplaceText(from, to, "\n")
	}
}

// takeEnter reports whether Enter was pressed in the box since the last
// frame.
func (dr *draft) takeEnter() bool {
	e := dr.enter
	dr.enter = false
	return e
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
func boxFill(p *palette) mg.Color {
	if p.dark {
		return p.sel
	}
	return p.bg3
}

// toolButton is an icon button of the box's toolbar, filled while its menu
// shows, named in its tooltip, with a count on it when there is one.
func toolButton(c *mg.Context, key string, ic *mg.SVG, label string, open, disabled bool, count int) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key(key)).Size(28, 30).Radius(rControl).Center().Label(label).Tooltip(label).Disabled(disabled).Shrink(0)
	ink := p.ink2
	if !disabled && (open || b.Hovered()) {
		b.Background(boxFill(p))
		ink = p.ink
	}
	if count > 0 {
		b.ZIndex(1) // the count sticks out over the next button
	}
	fillFade(b).TextColor(ink).Children(func() {
		mg.Icon(c, ic).FontSize(iconBody)
		if count > 0 {
			countBadge(c, count, p.card)
		}
	})
	return b
}

// sendButton sends what the box holds: an arrow, or a clock when it
// schedules, named action, with tip as its tooltip.
func sendButton(c *mg.Context, action, tip string, sched, can bool) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key("send")).Size(32, 32).Radius(rControl).Center().Label(action).Tooltip(tip).Disabled(!can).DimDisabled(false).Shrink(0)
	bg, ink := p.accentBtn, p.white
	switch {
	case !can:
		bg, ink = boxFill(p), p.ink3
	case b.Pressed():
		bg = bg.Mix(mg.RGB(0, 0, 0), 0.12)
	case b.Hovered():
		bg = bg.Mix(mg.RGB(255, 255, 255), 0.08)
	}
	ic := icSendUp
	if sched {
		ic = icClock
	}
	fillFade(b.Background(bg)).TextColor(ink).Children(func() { mg.Icon(c, ic).FontSize(iconBody) })
	return b
}

// stopControl is the round Stop that holds the send button's place while
// Automan's conversation runs, as in pi's composer: it reports a click, or
// Esc in the box while none of its menus shows.
func stopControl(c *mg.Context, area mg.Element, menus bool, who string) bool {
	p := pal(c)
	b := mg.ButtonBase(c.Key("stop")).Size(32, 32).Radius(16).Center().Label(locales.TasksStop()).Tooltip(locales.DockStop(who) + "  " + stopKeys).Shrink(0)
	bg := p.card
	switch {
	case b.Pressed():
		bg = p.redTint.Mix(p.redLine, 0.5)
	case b.Hovered():
		bg = p.redTint
	}
	fillFade(b.Background(bg).Border(1, p.redLine)).TextColor(p.red).Children(func() { mg.Icon(c, icStopBox).FontSize(iconBody) })
	return b.Clicked() || !menus && area.Shortcut(0, mg.KeyEscape)
}

// stopKeys is the key that stops the conversation from the box.
const stopKeys = "Esc"

// sendChoice is what the person chose to do with the box's message.
type sendChoice uint8

const (
	sendNot      sendChoice = iota
	sendNow                 // Send, or Send now while the conversation runs
	sendWhenDone            // a follow-up, read when the agent would stop
)

// sendControl is the send button, and Enter (enter) or ⌘↩. While the
// conversation runs it shows only once the box holds something, beside
// Stop, and opens a menu of both ways to send on a right-click or ↑ while
// it has the focus, as pi's Send does; ⌥⌘↩ sends when done.
func (a *app) sendControl(c *mg.Context, area mg.Element, enter bool, action string, sched, can, running bool) sendChoice {
	choice := sendNot
	if can && (enter || area.Shortcut(mg.Cmd, mg.KeyEnter)) {
		choice = sendNow
	}
	more := running && can
	if more && area.Shortcut(mg.Cmd|mg.Alt, mg.KeyEnter) {
		choice = sendWhenDone
	}
	if !more {
		a.ask.sendMenu = false
	}
	if running && !can {
		return choice
	}
	tip := action + "  " + sendKeys()
	if more {
		tip = locales.AskSendMoreTip(action, sendKeys())
	}
	b := sendButton(c, action, tip, sched, can)
	if running {
		b.Margin(0, 0, 0, 6)
	}
	if b.Clicked() {
		choice = sendNow
	}
	if !more {
		return choice
	}
	b.Expanded(a.ask.sendMenu)
	opened := false
	if b.RightClicked() || b.Shortcut(0, mg.KeyUp) {
		a.ask.sendMenu, opened = a.ask.closeMenus(false), true
	}
	mg.PopoverBase(c, b, &a.ask.sendMenu, func(panel mg.Element) {
		menuPanel(c, panel).AttachTo(b, mg.AnchorBottomRight, mg.AnchorTopRight).Top(-6).Width(sendMenuW).Label(locales.AskSendMore())
		now := menuRow(c, "send-now", icSendUp, action, sendKeys(), false, false)
		if opened {
			now.Focus()
		}
		if now.Clicked() {
			a.ask.sendMenu, choice = false, sendNow
		}
		if menuRow(c, "when-done", icClock, locales.AskSendWhenDone(), whenDoneKeys(), false, false).Clicked() {
			a.ask.sendMenu, choice = false, sendWhenDone
		}
	})
	return choice
}

// phoneIcon is a phone's icon by its platform.
func phoneIcon(d gateway.DeviceView) *mg.SVG {
	if d.Info.Platform == "ios" {
		return icIphone
	}
	return icAndroid
}

// canSend says whether the box holds something to send: words, quotes,
// the screen or pictures. A schedule needs words.
func (a *app) canSend(dr *draft) bool {
	words := strings.TrimSpace(dr.text) != ""
	if dr.sched != nil {
		return words
	}
	return words || len(dr.quotes) > 0 || dr.screen || len(dr.pics) > 0 || len(dr.files)+len(dr.pasted) > 0
}

// send does what the box is for: starts a conversation or schedules it,
// steers the one that runs, or continues the one that ended.
func (a *app) send(mode composerMode, d *gateway.DeviceView, th thread, dr *draft) {
	switch mode {
	case modeHandBack, modeDone:
		a.giveBack(d.Info.ID, a.controlAt(*d))
	case modeAnswer:
		for _, n := range a.needs {
			if n.DeviceID == d.Info.ID && n.Kind == gateway.NeedApproval {
				a.denyNeed(n)
				break
			}
		}
	case modeRunning:
		a.queue(th, dr, a.boxExtra(dr, a.takesOf(th.conv.Config.AgentName())), a.opt.Pilot.Steer)
	case modeContinue:
		err := a.opt.Pilot.Continue(th.conv.ID, dr.words(), dr.quotes, a.boxExtra(dr, a.takesOf(th.conv.Config.AgentName())))
		switch {
		case err == nil:
			dr.sent()
		case errors.Is(err, operator.ErrNotLoaded):
			dr.again = true
			a.openConv(th.conv.ID)
		default:
			dr.err = locales.AskErrSend(a.errorText(err))
		}
	default:
		if dr.sched != nil {
			a.saveDraftSchedule(d.Info.ID, dr)
			return
		}
		a.startConversation(d, dr)
	}
}

// startConversation starts the conversation typed in dr, a new
// conversation's draft: on phone d with Ask Automan's agent, or on All
// phones (nil) with the agent chosen, with what goes with it: the skills
// it may use, its mode, and what the message carries.
func (a *app) startConversation(d *gateway.DeviceView, dr *draft) {
	cfg, key, device := a.pilotConfig(), allPhones, ""
	if d != nil {
		key, device = d.Info.ID, d.Info.ID
	} else {
		cfg.Agent = a.assistantAgentOf(dr)
	}
	x := a.boxExtra(dr, a.takesOf(cfg.AgentName()))
	id, err := a.opt.Pilot.Start(cfg, operator.Request{Device: device, Task: strings.TrimSpace(dr.words()), Skills: dr.skills, Mode: dr.mode, Extra: x})
	var noSkill *operator.NoSkillError
	switch {
	case err == nil:
		dr.sent()
		a.pickThread(key, threadRef{Conv: id})
	case errors.Is(err, operator.ErrNoTask):
	case errors.Is(err, operator.ErrNoModel):
		a.openAskSettings()
	case errors.As(err, &noSkill):
		a.toasts = append(a.toasts, locales.AskErrNoSkill(noSkill.Name))
	default:
		dr.err = locales.AskErrStart(a.errorText(err))
	}
}

// queue sends the box's message with x to the running conversation, now
// (Steer) or for when it would stop (FollowUp).
func (a *app) queue(th thread, dr *draft, x operator.Extra, add func(id, text string, quotes []string, x operator.Extra) (hrt.Message, error)) {
	_, err := add(th.conv.ID, dr.words(), dr.quotes, x)
	switch {
	case err == nil:
		dr.sent()
	case errors.Is(err, operator.ErrNotRunning):
		// The task ended meanwhile: the words wait for Continue.
		dr.err = ""
	case errors.Is(err, operator.ErrEmpty):
	default:
		dr.err = locales.AskErrSend(err.Error())
	}
}

// queuedRows shows the messages that wait for the running conversation above
// the box's words, one line each, as pi's editor shows them, and the link
// that takes the person's own back into the box.
func (a *app) queuedRows(c *mg.Context, th thread, dr *draft) {
	s := th.conv
	if len(s.Steering)+len(s.FollowUp) == 0 {
		return
	}
	p := pal(c)
	mine := false
	mg.Column(c.Key("queued")).Gap(2).Padding(sp1, sp1, sp2, sp1).Role(mg.RoleList).Label(locales.AskQueued()).Children(func() {
		for _, q := range []struct {
			label string
			ms    []hrt.Message
		}{{locales.AskSend(), s.Steering}, {locales.AskSendWhenDone(), s.FollowUp}} {
			for _, m := range q.ms {
				mine = mine || m.From == ""
				text := strings.Join(strings.Fields(m.Text), " ")
				if m.From != "" {
					text = m.From + ": " + text
				}
				mg.Row(c.Key("q-" + m.ID)).Gap(6).AlignItems(mg.Center).Role(mg.RoleListItem).Children(func() {
					mg.Text(c, q.label).FontSize(fsCaption).TextColor(p.ink3).Shrink(0)
					mg.Text(c, "·").FontSize(fsCaption).TextColor(p.ink3).Shrink(0)
					mg.Text(c, text).FontSize(fsCaption).TextColor(p.ink2).MaxLines(1).Grow(1).MinWidth(0)
				})
			}
		}
		if mine {
			mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
				mg.Text(c, "↳ "+editQueuedKeys()).FontSize(fsCaption).TextColor(p.ink3)
				if quietLink(c, locales.AskEditQueued()).Clicked() {
					a.editQueued(s.ID, dr)
				}
			})
		}
	})
}

// editQueued takes the person's queued messages back into the box, as
// pi's Alt+Up does: their words, joined by blank lines, before what the box
// holds, and their quotes, pictures and question about the screen with it.
// Messages of others stay queued.
func (a *app) editQueued(id string, dr *draft) {
	a.intoBox(dr, a.opt.Pilot.ClearQueue(id))
}

// takeReturned takes what a stopped conversation gave back into its box,
// off the main thread, once at a time.
func (a *app) takeReturned(id string) {
	if a.ask.taking == nil {
		a.ask.taking = map[string]bool{}
	}
	if a.ask.taking[id] {
		return
	}
	a.ask.taking[id] = true
	pilot := a.opt.Pilot
	go func() {
		ms, err := pilot.TakeReturned(id)
		a.post(func() {
			a.ask.taking[id] = false
			dr := a.draftOf(id)
			if err != nil {
				dr.err = locales.AskErrSend(err.Error())
				return
			}
			a.intoBox(dr, ms)
		})
	}()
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
		dr.screen = dr.screen || operator.AsksScreen(m)
		for _, im := range m.Images {
			if pic, bad := loadPicture(locales.ComposerPicture(len(pics)+1), im.Data); bad != "" {
				why = bad
			} else {
				pics = append(pics, pic)
			}
		}
	}
	if t := strings.TrimSpace(dr.text); t != "" {
		texts = append(texts, dr.text)
	}
	dr.text = strings.Join(texts, "\n\n")
	dr.gen++
	dr.addPictures(pics, why)
}

// recheckKey has the key looked up again, once, after the thread's
// conversation ended for want of a working key: the key may have changed
// since.
func (a *app) recheckKey(th thread) {
	s := th.conv
	if s == nil || s.End != hrt.NoKey && s.End != hrt.BadKey || s.Ended.Equal(a.ask.rechecked) {
		return
	}
	a.ask.rechecked = s.Ended
	a.forgetKey(s.Config.KeyName())
}

// askKey reports whether an API key is saved under a name
// (operator.Config.KeyName), and whether that is known yet: auth.json is
// read once, off the main thread.
func (a *app) askKey(name string) (has, known bool) {
	st := &a.ask
	if st.keys == nil {
		st.keys, st.checking = map[string]bool{}, map[string]bool{}
	}
	if has, ok := st.keys[name]; ok {
		return has, true
	}
	if !st.checking[name] {
		st.checking[name] = true
		store := a.opt.Auth
		go func() {
			has := store.Has(name)
			a.post(func() {
				st.checking[name] = false
				st.keys[name] = has
			})
		}()
	}
	return false, false
}

// forgetKey has the key looked up again, as after the API refused the
// key or found none.
func (a *app) forgetKey(name string) {
	if a.ask.keys != nil && !a.ask.checking[name] {
		delete(a.ask.keys, name)
	}
}

// askReady reports whether Ask Automan can start a task: a model is
// picked and on, and its provider has the key it needs. known is false
// while the key was not looked up yet.
func (a *app) askReady() (ready, known bool) {
	cfg := a.pilotConfig()
	if cfg.NoModel() {
		return false, true
	}
	if cfg.KeyOptional() {
		return true, true
	}
	return a.askKey(cfg.KeyName())
}

// openAskSettings shows Ask Automan's part of Settings › Agents.
func (a *app) openAskSettings() {
	a.page, a.set.sec = pageSettings, secAgents
	a.ask.scroll = true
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
func quoteText(c *mg.Context, q string, size float32, lines int) mg.Element {
	p := pal(c)
	t := mg.Text(c, q).FontSize(size).LineHeight(1.4).TextColor(p.ink2).Label(locales.AskQuoted(q)).
		Padding(0, 0, 0, sp2).BorderWidth(0, 0, 0, 2).BorderColor(p.accent.Alpha(0.4))
	if lines > 0 {
		t.MaxLines(lines)
	}
	return t
}

// limitText is a task's cost limit: in dollars, or in tokens for a model
// whose prices Automan does not know.
func limitText(cfg operator.Config) string {
	if !cfg.Priced() {
		return locales.AskTokens(int(cfg.TokenLimit()))
	}
	return dollars(cfg.MaxCost)
}

// dollars is v in US dollars with two decimals; a cost above zero that
// would round to nothing reads "<US$0.01", not "US$0.00".
func dollars(v float64) string {
	if v > 0 && v < 0.005 {
		return "<" + locales.AskDollars("0.01")
	}
	return locales.AskDollars(strconv.FormatFloat(v, 'f', 2, 64))
}

// pilotEnd is how a task of Automan's own agent ended, in the language
// shown: a title ("Stopped") and, when there is more to say, why.
func pilotEnd(s operator.Status) (title, reason string) {
	return pilotEndIn(locales.In(i18n.Locale()), s)
}

func pilotEndIn(m locales.Messages, s operator.Status) (title, reason string) {
	switch s.End {
	case hrt.Done:
		return m.AskEndDone(), s.Summary
	case hrt.Stopped:
		return m.AskEndStopped(), ""
	case hrt.StepLimit:
		return m.AskEndStopped(), m.AskLimitSteps(s.Config.MaxSteps)
	case hrt.TimeLimit:
		return m.AskEndStopped(), m.AskLimitTime(int(s.Config.MaxTime / time.Minute))
	case hrt.CostLimit:
		if s.Priced {
			return m.AskEndStopped(), m.AskLimitCost(m.AskDollars(strconv.FormatFloat(s.Config.MaxCost, 'f', 2, 64)))
		}
		return m.AskEndStopped(), m.AskLimitTokens(int(s.Config.TokenLimit()))
	case hrt.Refused:
		return m.AskEndFailed(), m.AskRefused()
	case hrt.NoKey:
		return m.AskEndNotStarted(), m.AskNoKey()
	case hrt.BadKey:
		return m.AskEndNotStarted(), m.AskBadKey()
	case operator.Cancelled:
		return m.AskEndStopped(), m.AskCancelled(s.By)
	case hrt.Interrupted:
		return m.AskEndInterrupted(), ""
	}
	return m.AskEndFailed(), s.Summary
}

// DescribePilot is the line Automan's own agent leaves in Activity for a
// task it ends itself, in the app's language (operator.Options.Describe).
func DescribePilot(s operator.Status) string {
	m := locales.In(i18n.Locale())
	title, reason := pilotEndIn(m, s)
	if reason == "" {
		return title
	}
	return m.AskEndLine(title, reason)
}

// chevronW is the width the model chip's chevron takes, with its gap.
const chevronW = iconMicro + 6

// toolbarFit is how much the toolbar gives up for the model's name to show
// whole: 0 nothing, 1 the model chip's chevron, 2 the context meter's share
// too. room is the width the name had in the last frame, laid out at level
// laid, with the space left over; need is the width it takes whole, and
// share the meter's share's.
func toolbarFit(laid int, room, need, share float32) int {
	if room <= 0 {
		return laid
	}
	saved := []float32{0, chevronW, chevronW + share}
	base := room - saved[laid]
	for l, s := range saved {
		if base+s >= need-0.5 {
			return l
		}
	}
	return len(saved) - 1
}

// composerMinHeight is the height of two lines of the box's words, the
// least the person drags them to.
const composerMinHeight = 2*fsBody*1.5 + 2*sp1

// composerFit keeps a height of the box's words within two lines and most
// of the window.
func composerFit(c *mg.Context, h float32) float32 {
	_, wh := c.Size()
	return clampF(h, composerMinHeight, max(composerMinHeight, wh*0.6))
}

// composerSize gives the box's words the height the person dragged them
// to, else grows them with the text from two lines to six.
func (a *app) composerSize(c *mg.Context, area mg.Element) {
	if h := a.settings.ComposerHeight; h > 0 {
		area.Height(composerFit(c, h))
		return
	}
	area.Lines(2, 6)
}

// composerGrip is the box's top edge, which the pointer drags to make its
// words taller or shorter; a grip shows on it under the pointer, and a
// double click gives the words back their own height.
func (a *app) composerGrip(c *mg.Context, area mg.Element) {
	p := pal(c)
	edge := mg.Box(c.Key("grip")).Absolute().Left(rSheet).Right(rSheet).Top(-6).Height(12).Cursor(mg.CursorResizeNS).
		Center().Tooltip(locales.ComposerResize())
	pressed := edge.Pressed()
	if edge.Hovered() || pressed {
		ink := p.line2
		if pressed {
			ink = p.accent
		}
		edge.Children(func() { mg.Box(c).Width(36).Height(4).Radius(2).Background(ink) })
	}
	if _, dy, ok := edge.Dragged(); ok && dy != 0 {
		h := area.Bounds().H // as the text grew them
		if a.settings.ComposerHeight > 0 {
			h = composerFit(c, a.settings.ComposerHeight)
		}
		a.settings.ComposerHeight = composerFit(c, h-dy)
	}
	if _, _, ended := edge.DragEnded(); ended {
		a.changed()
	}
	if edge.DoubleClicked() && a.settings.ComposerHeight > 0 {
		a.settings.ComposerHeight = 0
		a.changed()
	}
}
