package ui

import (
	"errors"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/secret"
)

// composerMode is what the box under a thread does.
type composerMode uint8

const (
	modeNone       composerMode = iota // no box: Ask Automan is off, or the keychain has not answered
	modeSetupModel                     // no model is chosen
	modeSetupKey                       // the model's provider has no key
	modeNew                            // starts a conversation
	modeRunning                        // a message the running conversation reads now or when done
	modeContinue                       // carries the ended conversation on
	modeNewOnly                        // the thread cannot go on: starts a conversation
	modeBlocked                        // the phone is busy or away
	modeHandBack                       // a note as the person hands the phone back
	modeDone                           // a note as the person answers the agent's handoff
)

// composerIn is what decides the box's mode.
type composerIn struct {
	Pilot    bool // Ask Automan is on
	Model    bool // a model is chosen
	KeyKnown bool // the keychain answered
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

// composerFor is the box's mode on a phone's thread, its draft, and why it
// cannot start when it cannot. While the person holds the phone during a
// task, or the agent waits for them on it, the box is for their note,
// whoever's the task and whatever the thread shows.
func (a *app) composerFor(d gateway.DeviceView, th thread) (mode composerMode, dr *draft, why string) {
	switch ctl := a.controlAt(d); ctl.state {
	case ctlInControl:
		return modeHandBack, a.backDraft(d.Info.ID, ctl), ""
	case ctlWaiting:
		return modeDone, a.backDraft(d.Info.ID, ctl), ""
	}
	ready, known := a.askReady()
	in := composerIn{
		Pilot:    a.opt.Pilot != nil && a.settings.AskAutoman,
		Model:    !a.pilotConfig().NoModel(),
		KeyKnown: known,
		Key:      ready,
		Thread:   th.conv != nil,
	}
	if th.conv != nil {
		in.Running, in.Continuable = th.conv.Running(), th.conv.Continuable
	}
	if t := a.taskOf(d.Info.ID); t != nil && running(t.State) {
		why = locales.AskBusy(nonEmpty(t.Agent, locales.AskAnotherAgent()), d.Info.Name)
	} else if s, ok := a.activeConv(d.Info.ID); ok && (th.conv == nil || s.ID != th.conv.ID) {
		why = locales.AskBusy("Automan", d.Info.Name)
	} else if d.Status == gateway.DeviceOffline {
		why = locales.PhoneOffline(d.Info.Name)
	}
	in.Busy = why != ""
	mode = chooseMode(in)
	switch {
	case mode == modeRunning || mode == modeContinue:
		return mode, a.draftOf(th.conv.ID), ""
	case mode == modeBlocked && in.Continuable:
		return mode, a.draftOf(th.conv.ID), why
	}
	return mode, a.draftOf(newDraft(d.Info.ID)), why
}

// activeConv is the conversation that runs on a phone.
func (a *app) activeConv(device string) (operator.Status, bool) {
	if a.opt.Pilot == nil {
		return operator.Status{}, false
	}
	return a.opt.Pilot.Active(device)
}

// composer is the box under the thread: a task for Automan, a message to
// the task it runs, or the next message once it ended.
func (a *app) composer(c *mg.Context, d gateway.DeviceView, th thread) {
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
	switch mode {
	case modeNone:
		mg.Box(c).Height(sp3).Shrink(0) // the dock's bottom edge
		return
	case modeSetupModel, modeSetupKey:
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
		return
	}
	blocked := mode == modeBlocked
	// back: the box holds the note of a hand-back or of Done.
	back := mode == modeHandBack || mode == modeDone
	// cont: the box is for the next message of the thread's conversation.
	cont := mode == modeContinue || blocked && th.conv != nil && th.conv.Continuable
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
	// first: what the box sends starts a conversation, which alone takes a
	// schedule.
	first := mode != modeRunning && !cont && !back
	label, placeholder, action := locales.AskField(), locales.AskPlaceholder(d.Info.Name), locales.AskStart()
	switch {
	case back:
		ctl := a.controlAt(d)
		label, placeholder, action = locales.NeedsNoteFor(ctl.who), locales.ComposerHandBackPlaceholder(ctl.who), locales.PhoneHandBack()
		if mode == modeDone {
			placeholder, action = locales.NeedsHandoffNotePlaceholder(), locales.NeedsDone()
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
	var area mg.Element
	box := mg.Column(c.Key("composer")).Label(locales.AskTitle()).Role(mg.RoleGroup).Margin(sp2, sp3, sp3, sp3).Padding(sp2).Radius(rSheet).Border(1, p.line2).Background(p.card)
	if box.FocusWithin() || a.ask.model || a.ask.reason || a.ask.mode || a.ask.skills || a.ask.attach || a.ask.meter || a.ask.whenDone {
		box.BorderColor(p.accent).Shadow(0, 0, 0, 3, p.accent.Alpha(0.15))
	}
	if attach {
		if files := box.DroppedFiles(); files != nil {
			a.addPictureFiles(dr, files)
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
			a.composerChips(c, dr)
		}
		area = mg.TextArea(c.Key("text-"+dr.key+"-"+strconv.Itoa(dr.gen)), &dr.text).Label(label).Placeholder(placeholder).PlaceholderColor(p.hint).Lines(2, 6).MinHeight(0).
			Background(mg.Transparent).Border(0, mg.Transparent).Padding(sp1).FocusRing(false).FontSize(fsBody).LineHeight(1.5).Disabled(blocked)
		if attach {
			area.OnPaste(func(text string) bool { return text == "" && a.pastePicture(dr) })
		}
		if dr.focus {
			area.Focus()
			dr.focus = false
		}
		if mode == modeRunning && area.Shortcut(mg.Alt, mg.KeyUp) {
			a.editQueued(th.conv.ID, dr)
		}
		mg.Row(c).AlignItems(mg.Center).Margin(6, 0, 0, 0).Children(func() {
			if back {
				mg.Spacer(c)
				if button(c.Key("send"), action, btnOpt{small: true, kind: btnPrimary}).Tooltip(action+"  "+sendKeys()).Clicked() || area.Shortcut(mg.Cmd, mg.KeyEnter) {
					a.send(mode, d, th, dr)
				}
				return
			}
			a.attachButton(c, d, dr, attach)
			// conv is the conversation the box goes on with: its skills, model
			// and reasoning, else a new conversation's.
			conv := th.conv
			if first {
				conv = nil
			}
			a.skillsButton(c, dr, conv, attach || conv != nil)
			a.reasonButton(c, conv)
			a.modeButton(c, dr, conv)
			if first && a.schedOn() {
				on := dr.sched != nil
				b := toolButton(c, "sched", icClock, locales.SchedButton(), false, blocked || dr.screen || len(dr.pics) > 0, 0)
				if on {
					b.TextColor(p.accent)
				}
				if b.Clicked() {
					a.scheduleDraft(d.Info.ID, dr)
				}
			}
			mg.Box(c).Size(1, sp4).Background(p.line).Margin(0, 6).Shrink(0)
			laid := a.ask.laid
			a.ask.laid = a.ask.fit
			name, need := a.modelChip(c, conv, a.ask.fit > 0)
			share := a.contextMeter(c, conv, a.ask.fit > 1)
			gap := mg.Spacer(c)
			if fit := toolbarFit(laid, name.Bounds().W+gap.Bounds().W, need, share); fit != a.ask.fit {
				a.ask.fit = fit
				c.AnimationFrame()
			}
			can := !blocked && a.canSend(dr)
			if sendButton(c, action, dr.sched != nil, can).Clicked() || can && area.Shortcut(mg.Cmd, mg.KeyEnter) {
				a.send(mode, d, th, dr)
			}
			if !can {
				a.ask.whenDone = false
			}
			if mode == modeRunning && can && (a.whenDoneButton(c) || area.Shortcut(mg.Cmd|mg.Alt, mg.KeyEnter)) {
				a.queue(th, dr, a.opt.Pilot.FollowUp)
			}
		})
	})
}

// sendKeys are the keys that send what the box holds.
func sendKeys() string {
	if runtime.GOOS == "darwin" {
		return "⌘↩"
	}
	return "Ctrl+Enter"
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
	fillFade(b).TextColor(ink).Children(func() {
		mg.Icon(c, ic).FontSize(iconBody)
		if count > 0 {
			countBadge(c, count, p.card)
		}
	})
	return b
}

// sendButton sends what the box holds: an arrow, or a clock when it
// schedules; its name and tooltip say what it does.
func sendButton(c *mg.Context, action string, sched, can bool) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key("send")).Size(32, 32).Radius(rControl).Center().Label(action).Tooltip(action + "  " + sendKeys()).Disabled(!can).DimDisabled(false).Shrink(0)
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

// whenDoneButton is the send button's menu while a conversation runs and
// the box holds something to send: it reports whether the person chose to
// send the message when the agent is done.
func (a *app) whenDoneButton(c *mg.Context) bool {
	b := toolButton(c, "send-more", icChevD, locales.AskSendMore(), a.ask.whenDone, false, 0).Size(18, 32).Expanded(a.ask.whenDone)
	if b.Clicked() {
		a.ask.whenDone = a.ask.closeMenus(a.ask.whenDone)
	}
	chosen := false
	mg.PopoverBase(c, b, &a.ask.whenDone, func(panel mg.Element) {
		menuPanel(c, panel).AttachTo(b, mg.AnchorBottomRight, mg.AnchorTopRight).Top(-6).Width(whenDoneMenuW)
		if menuRow(c, "when-done", icClock, locales.AskSendWhenDone(), whenDoneKeys(), false, false).Clicked() {
			a.ask.whenDone, chosen = false, true
		}
	})
	return chosen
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
	return words || len(dr.quotes) > 0 || dr.screen || len(dr.pics) > 0
}

// send does what the box is for: starts a conversation or schedules it,
// steers the one that runs, or continues the one that ended.
func (a *app) send(mode composerMode, d gateway.DeviceView, th thread, dr *draft) {
	switch mode {
	case modeHandBack, modeDone:
		a.giveBack(d.Info.ID, a.controlAt(d))
	case modeRunning:
		a.queue(th, dr, a.opt.Pilot.Steer)
	case modeContinue:
		err := a.opt.Pilot.Continue(th.conv.ID, dr.words(), dr.quotes, dr.extra())
		switch {
		case err == nil:
			dr.sent()
		case errors.Is(err, operator.ErrNotLoaded):
			dr.again = true
			a.openConv(th.conv.ID)
		default:
			dr.err = locales.AskErrSend(err.Error())
		}
	default:
		if dr.sched != nil {
			a.saveDraftSchedule(d.Info.ID, dr)
			return
		}
		a.askStart(d.Info.ID)
	}
}

// askStart starts the task typed in the phone's new conversation, with
// what goes with it: the skills it may use, its mode, and the screen or
// pictures it asks about.
func (a *app) askStart(device string) {
	nd := a.draftOf(newDraft(device))
	id, err := a.opt.Pilot.Start(a.pilotConfig(), operator.Request{Device: device, Task: strings.TrimSpace(nd.words()), Skills: nd.skills, Mode: nd.mode, Extra: nd.extra()})
	var noSkill *operator.NoSkillError
	switch {
	case err == nil:
		nd.sent()
		a.pickThread(device, threadRef{Conv: id})
	case errors.Is(err, operator.ErrNoTask):
	case errors.Is(err, operator.ErrNoModel):
		a.openAskSettings()
	case errors.As(err, &noSkill):
		a.toasts = append(a.toasts, locales.AskErrNoSkill(noSkill.Name))
	default:
		nd.err = locales.AskErrStart(a.errorText(err))
	}
}

// queue sends the box's message to the running conversation, now (Steer)
// or for when it would stop (FollowUp).
func (a *app) queue(th thread, dr *draft, add func(id, text string, quotes []string, x operator.Extra) (hrt.Message, error)) {
	_, err := add(th.conv.ID, dr.words(), dr.quotes, dr.extra())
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

// recheckKey has the keychain asked again, once, after the thread's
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
// (operator.Config.KeyName), and whether that is known yet: the keychain is
// asked once, off the main thread.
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
		store := a.secrets()
		go func() {
			has := store.Has(secret.ModelKeyAccount(name))
			a.post(func() {
				st.checking[name] = false
				st.keys[name] = has
			})
		}()
	}
	return false, false
}

// forgetKey has the keychain asked again, as after the API refused the
// key or found none.
func (a *app) forgetKey(name string) {
	if a.ask.keys != nil && !a.ask.checking[name] {
		delete(a.ask.keys, name)
	}
}

// askReady reports whether Ask Automan can start a task: a model is
// picked and on, and its provider has the key it needs. known is false
// while the keychain has not answered.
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

func dollars(v float64) string { return locales.AskDollars(strconv.FormatFloat(v, 'f', 2, 64)) }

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
