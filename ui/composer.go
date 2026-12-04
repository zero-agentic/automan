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
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/harness"
	"github.com/zero-agentic/automan/internal/secret"
)

// composerMode is what the box under a thread does.
type composerMode uint8

const (
	modeNone       composerMode = iota // no box: Ask Automan is off, or the keychain has not answered
	modeSetupModel                     // no model is chosen
	modeSetupKey                       // the model's provider has no key
	modeNew                            // starts a conversation
	modeSteer                          // a message the running conversation reads at its next step
	modeContinue                       // carries the ended conversation on
	modeNewOnly                        // the thread cannot go on: starts a conversation
	modeBlocked                        // the phone is busy or away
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
		return modeSteer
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
// cannot start when it cannot.
func (a *app) composerFor(d gateway.DeviceView, th thread) (mode composerMode, dr *draft, why string) {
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
	if mode == modeSteer || mode == modeContinue {
		return mode, a.draftOf(th.conv.ID), ""
	}
	return mode, a.draftOf(newDraft(d.Info.ID)), why
}

// activeConv is the conversation that runs on a phone.
func (a *app) activeConv(device string) (harness.Status, bool) {
	if a.opt.Pilot == nil {
		return harness.Status{}, false
	}
	return a.opt.Pilot.Active(device)
}

// composer is the box under the thread: a task for Automan, a message to
// the task it runs, or the next message once it ended.
func (a *app) composer(c *mg.Context, d *gateway.DeviceView, th thread) {
	picker := d == nil
	if picker {
		dv, ok := a.askPhone()
		if !ok {
			mg.Box(c).Height(sp3).Shrink(0) // the dock's bottom edge
			return
		}
		d = &dv
	}
	a.recheckKey(th)
	mode, dr, why := a.composerFor(*d, th)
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
				a.openProvider(a.pilotConfig().Service)
			}
		})
		return
	}
	id := d.Info.ID
	blocked := mode == modeBlocked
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
	label, placeholder, action := locales.AskField(), locales.AskPlaceholder(d.Info.Name), locales.AskStart()
	switch {
	case mode == modeSteer:
		label, placeholder, action = locales.AskSteerField(), locales.AskSteerPlaceholder(), locales.AskSend()
	case mode == modeContinue:
		label, placeholder, action = locales.AskContinueField(), locales.AskContinuePlaceholder(), locales.AskContinue()
	case dr.screen:
		placeholder, action = locales.ComposerScreenPlaceholder(), locales.ComposerAsk()
	}
	var area mg.Element
	box := mg.Column(c.Key("composer")).Label(locales.AskTitle()).Role(mg.RoleGroup).Margin(sp2, sp3, sp1, sp3).Padding(sp2, sp2, 6, sp3).Radius(14).Border(1, p.line2).Background(p.card)
	focused := box.FocusWithin()
	if focused {
		box.BorderColor(p.accent).Shadow(0, 0, 0, 3, p.accent.Alpha(0.15))
	}
	if blocked {
		box.Background(p.bg2)
	}
	box.Children(func() {
		if len(dr.quotes) > 0 {
			mg.Column(c).Gap(sp1).Margin(0, 0, 6, 0).Children(func() {
				for _, q := range dr.quotes {
					mg.Row(c.Key("quote-"+q)).Gap(6).AlignItems(mg.Start).Padding(5, 6, 5, sp2).Radius(rControl).Background(p.bg2).Children(func() {
						quoteText(c, q, fsCaption, 3).Grow(1).MinWidth(0)
						if iconButton(c, icX, locales.AskQuoteRemoveLabel(clipTask(q)), locales.AskQuoteRemove(), false).Size(20, 20).Shrink(0).Clicked() {
							dr.unquote(q)
						}
					})
				}
			})
		}
		area = mg.TextArea(c.Key("text-"+dr.key+"-"+strconv.Itoa(dr.gen)), &dr.text).Label(label).Placeholder(placeholder).Lines(2, 6).
			Background(mg.Transparent).Border(0, mg.Transparent).Padding(0).FocusRing(false).FontSize(fsBody).Disabled(blocked)
		if dr.focus {
			area.Focus()
			dr.focus = false
		}
		mg.Row(c).Gap(2).AlignItems(mg.Center).Margin(sp1, 0, 0, 0).Children(func() {
			if mode == modeSteer {
				mg.Text(c, locales.AskPendingNote()).FontSize(fsCaption).TextColor(p.ink3).Padding(0, 0, 0, 2).SingleLine().MinWidth(0)
			} else {
				if picker {
					a.phonePill(c, *d)
				}
				a.modelPill(c)
				if mode != modeContinue {
					eye := pill(c, icEye, locales.AskScreen(), !picker, dr.screen).Tooltip(locales.AskScreenTooltip()).Disabled(blocked)
					if eye.Clicked() && !blocked {
						dr.screen = !dr.screen
						dr.focus = true
					}
				}
				if a.schedOn() && pill(c, icClock, locales.SchedButton(), false, false).Tooltip(locales.SchedButton()).Clicked() {
					a.newSchedule(id, dr.text)
				}
			}
			mg.Spacer(c)
			if mode != modeSteer && !picker {
				mg.Text(c, sendKeys()).FontSize(fsCaption).TextColor(p.ink3).Margin(0, sp1, 0, 0)
			}
			can := !blocked && a.canSend(mode, dr, th)
			send := button(c, action, btnOpt{small: true, kind: btnPrimary}).Disabled(!can)
			if can && (send.Clicked() || area.Shortcut(mg.Cmd, mg.KeyEnter)) {
				a.send(mode, *d, th, dr)
			}
		})
	})
	if mode == modeSteer {
		mg.Box(c).Height(sp2).Shrink(0)
		return
	}
	cfg := a.pilotConfig()
	mg.Row(c).Gap(sp2).Justify(mg.SpaceBetween).Margin(0, sp4, 10, sp4).Children(func() {
		mg.Text(c, locales.AskTaskLimit(limitText(cfg))).FontSize(fsCaption - 1).TextColor(p.ink3).FontFeatures("tnum").SingleLine()
		if today, ok := a.usageToday(); ok {
			mg.Text(c, locales.AskToday(today)).FontSize(fsCaption - 1).TextColor(p.ink3).FontFeatures("tnum").SingleLine().MinWidth(0)
		}
	})
}

// sendKeys are the keys that send what the box holds.
func sendKeys() string {
	if runtime.GOOS == "darwin" {
		return "⌘↩"
	}
	return "Ctrl+Enter"
}

// pill is a small button of the box's toolbar: an icon and, with label, its
// words; on, it is filled.
func pill(c *mg.Context, ic *mg.SVG, text string, label, on bool) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key("pill-"+text)).Height(24).Padding(0, 7).Radius(7).Gap(sp1).AlignItems(mg.Center).Label(text)
	ink := p.ink2
	switch {
	case on:
		b.Background(p.accentTint)
		ink = p.accentInk
	case b.Hovered():
		b.Background(p.bg3)
	}
	if on {
		b.Checked(true)
	}
	b.Children(func() {
		if ic != nil {
			mg.Icon(c, ic).FontSize(iconMicro + 1).TextColor(ink)
		}
		if label {
			mg.Text(c, text).FontSize(fsCaption).TextColor(ink).NoWrap()
		}
	})
	return b
}

// modelPill is the model Automan works with, which opens on its limits and
// today's use, and the way to Settings.
func (a *app) modelPill(c *mg.Context) {
	p := pal(c)
	cfg := a.pilotConfig()
	name := a.modelName(cfg.Service, cfg.Model)
	b := mg.ButtonBase(c.Key("model")).Height(24).Padding(0, 7).Radius(7).Gap(sp1).AlignItems(mg.Center).Label(name).MinWidth(0).Shrink(1)
	if b.Hovered() || a.ask.model {
		b.Background(p.bg3)
	}
	if b.Clicked() {
		a.ask.model = !a.ask.model
	}
	b.Children(func() {
		mg.Text(c, name).FontSize(fsCaption).TextColor(p.ink2).SingleLine().MinWidth(0)
		mg.Icon(c, icChevD).FontSize(iconMicro - 1).TextColor(p.ink3).Shrink(0)
	})
	mg.PopoverBase(c, b, &a.ask.model, func(panel mg.Element) {
		menuPanel(c, panel).Width(300).Margin(sp2, 0, 0, 0)
		mg.Column(c).Padding(6, 9).Gap(2).Children(func() {
			mg.Text(c, a.modelLine(cfg)).FontSize(fsSmall).FontWeight(fwSemibold)
			limits := []string{locales.AskSteps(cfg.MaxSteps), locales.AskMinutes(int(cfg.MaxTime / time.Minute)), limitText(cfg)}
			mg.Text(c, locales.AskTaskLimit(strings.Join(limits, " · "))).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
			if today, ok := a.usageToday(); ok {
				mg.Text(c, locales.AskToday(today)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
			}
		})
		mg.Box(c).Height(1).Background(p.line).Margin(4, 4)
		if menuItem(c, icSliders, locales.ComposerChangeModel(), mg.Color{}).Clicked() {
			a.ask.model = false
			a.openAskSettings()
		}
		if menuItem(c, icHistory, locales.ComposerSeeUsage(), mg.Color{}).Clicked() {
			a.ask.model = false
			a.openAskSettings()
		}
	})
}

// phonePill chooses the phone on All phones.
func (a *app) phonePill(c *mg.Context, d gateway.DeviceView) {
	p := pal(c)
	ic := icAndroid
	if d.Info.Platform == "ios" {
		ic = icIphone
	}
	b := mg.ButtonBase(c.Key("phone")).Height(24).Padding(0, 7).Radius(7).Gap(sp1).AlignItems(mg.Center).Label(locales.AskPhone()).MinWidth(0).Shrink(1)
	if b.Hovered() || a.ask.phones {
		b.Background(p.bg3)
	}
	if b.Clicked() {
		a.ask.phones = !a.ask.phones
	}
	b.Children(func() {
		mg.Icon(c, ic).FontSize(iconMicro + 1).TextColor(p.ink2).Shrink(0)
		mg.Text(c, d.Info.Name).FontSize(fsCaption).TextColor(p.ink2).SingleLine().MinWidth(0)
		mg.Icon(c, icChevD).FontSize(iconMicro - 1).TextColor(p.ink3).Shrink(0)
	})
	mg.PopoverBase(c, b, &a.ask.phones, func(panel mg.Element) {
		menuPanel(c, panel).Width(260).Margin(sp2, 0, 0, 0)
		for _, o := range a.devices {
			ic := icAndroid
			if o.Info.Platform == "ios" {
				ic = icIphone
			}
			if menuItem(c.Key("phone-"+o.Info.ID), ic, o.Info.Name, mg.Color{}).Clicked() {
				a.ask.device, a.ask.phones = o.Info.ID, false
			}
		}
	})
}

// canSend says whether the box holds something to send: words, or for a
// question about the screen nothing at all, or for Continue the unread
// messages and the quotes alone.
func (a *app) canSend(mode composerMode, dr *draft, th thread) bool {
	if strings.TrimSpace(dr.text) != "" || len(dr.quotes) > 0 {
		return true
	}
	switch mode {
	case modeNew, modeNewOnly:
		return dr.screen
	case modeContinue:
		return len(th.conv.Pending) > 0
	}
	return false
}

// send does what the box is for: starts a conversation, steers the one that
// runs, or continues the one that ended.
func (a *app) send(mode composerMode, d gateway.DeviceView, th thread, dr *draft) {
	switch mode {
	case modeSteer:
		_, err := a.opt.Pilot.Steer(th.conv.ID, dr.text, dr.quotes)
		switch {
		case err == nil:
			dr.sent()
		case errors.Is(err, harness.ErrNotRunning):
			// The task ended meanwhile: the words wait for Continue.
			dr.err = ""
		case errors.Is(err, harness.ErrEmpty):
		default:
			dr.err = locales.AskErrSend(err.Error())
		}
	case modeContinue:
		err := a.opt.Pilot.Continue(th.conv.ID, dr.text, dr.quotes)
		switch {
		case err == nil:
			dr.sent()
		case errors.Is(err, harness.ErrNotLoaded):
			a.opt.Pilot.Open(th.conv.ID)
		default:
			dr.err = locales.AskErrSend(err.Error())
		}
	default:
		a.askStart(d.Info.ID)
	}
}

// askStart starts the task typed in the phone's new conversation; for a
// question about the screen, the screen explained when the box is empty.
func (a *app) askStart(device string) {
	nd := a.draftOf(newDraft(device))
	task, screen := nd.text, nd.screen
	if screen && strings.TrimSpace(task) == "" {
		task = locales.AskScreenDefault()
	}
	id, err := a.opt.Pilot.Start(a.pilotConfig(), harness.Request{Device: device, Task: task, Extra: harness.Extra{Screen: screen}})
	var noSkill *harness.NoSkillError
	switch {
	case err == nil:
		nd.sent()
		if screen {
			if a.right.screen == nil {
				a.right.screen = map[string]bool{}
			}
			a.right.screen[id] = true
		}
		a.pickThread(device, threadRef{Conv: id})
	case errors.Is(err, harness.ErrNoTask):
	case errors.Is(err, harness.ErrNoModel):
		a.openAskSettings()
	case errors.As(err, &noSkill):
		a.toasts = append(a.toasts, locales.AskErrNoSkill(noSkill.Name))
	default:
		nd.err = locales.AskErrStart(a.errorText(err))
	}
}

// editPending changes a message Automan has not read; empty text withdraws
// it.
func (a *app) editPending(s harness.Status, id, text string) {
	cd := a.draftOf(s.ID)
	var err error
	if strings.TrimSpace(text) == "" {
		err = a.opt.Pilot.Withdraw(s.ID, id)
	} else {
		_, err = a.opt.Pilot.Edit(s.ID, id, text)
	}
	cd.editID, cd.edit = "", ""
	switch {
	case err == nil, errors.Is(err, harness.ErrNoMessage):
		cd.err = ""
	case errors.Is(err, harness.ErrRead):
		cd.err = locales.AskRead()
	default:
		cd.err = locales.AskErrSend(err.Error())
	}
}

// recheckKey has the keychain asked again, once, after the thread's
// conversation ended for want of a working key: the key may have changed
// since.
func (a *app) recheckKey(th thread) {
	s := th.conv
	if s == nil || s.End != harness.NoKey && s.End != harness.BadKey || s.Ended.Equal(a.ask.rechecked) {
		return
	}
	a.ask.rechecked = s.Ended
	a.forgetKey(s.Config.KeyName())
}

// askKey reports whether an API key is saved under a name
// (harness.Config.KeyName), and whether that is known yet: the keychain is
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

// askPhone is the phone the box gives a task to on All phones: the one
// chosen there, else the first.
func (a *app) askPhone() (gateway.DeviceView, bool) {
	if d := a.device(a.ask.device); d != nil {
		return *d, true
	}
	if len(a.devices) == 0 {
		return gateway.DeviceView{}, false
	}
	a.ask.device = a.devices[0].Info.ID
	return a.devices[0], true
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

// usageText is how much a task did and used: "12 steps · US$0.18 · 2 min".
func usageText(s harness.Status, now time.Time) string {
	parts := []string{locales.AskSteps(s.Steps)}
	switch {
	case s.Priced:
		parts = append(parts, dollars(s.Cost))
	case s.Tokens > 0:
		parts = append(parts, locales.AskTokens(int(s.Tokens)))
	}
	return strings.Join(append(parts, elapsed(s.Elapsed(now))), " · ")
}

// limitText is a task's cost limit: in dollars, or in tokens for a model
// whose prices Automan does not know.
func limitText(cfg harness.Config) string {
	if !cfg.Priced() {
		return locales.AskTokens(int(cfg.TokenLimit()))
	}
	return dollars(cfg.MaxCost)
}

func dollars(v float64) string { return locales.AskDollars(strconv.FormatFloat(v, 'f', 2, 64)) }

// pilotEnd is how a task of Automan's own agent ended, in the language
// shown: a title ("Stopped") and, when there is more to say, why.
func pilotEnd(s harness.Status) (title, reason string) {
	return pilotEndIn(locales.In(i18n.Locale()), s)
}

func pilotEndIn(m locales.Messages, s harness.Status) (title, reason string) {
	switch s.End {
	case harness.Done:
		return m.AskEndDone(), s.Summary
	case harness.Stopped:
		return m.AskEndStopped(), ""
	case harness.StepLimit:
		return m.AskEndStopped(), m.AskLimitSteps(s.Config.MaxSteps)
	case harness.TimeLimit:
		return m.AskEndStopped(), m.AskLimitTime(int(s.Config.MaxTime / time.Minute))
	case harness.CostLimit:
		if s.Priced {
			return m.AskEndStopped(), m.AskLimitCost(m.AskDollars(strconv.FormatFloat(s.Config.MaxCost, 'f', 2, 64)))
		}
		return m.AskEndStopped(), m.AskLimitTokens(int(s.Config.TokenLimit()))
	case harness.Refused:
		return m.AskEndFailed(), m.AskRefused()
	case harness.NoKey:
		return m.AskEndNotStarted(), m.AskNoKey()
	case harness.BadKey:
		return m.AskEndNotStarted(), m.AskBadKey()
	case harness.Cancelled:
		return m.AskEndStopped(), m.AskCancelled(s.By)
	case harness.Interrupted:
		return m.AskEndInterrupted(), ""
	}
	return m.AskEndFailed(), s.Summary
}

// DescribePilot is the line Automan's own agent leaves in Activity for a
// task it ends itself, in the app's language (harness.Options.Describe).
func DescribePilot(s harness.Status) string {
	m := locales.In(i18n.Locale())
	title, reason := pilotEndIn(m, s)
	if reason == "" {
		return title
	}
	return m.AskEndLine(title, reason)
}
