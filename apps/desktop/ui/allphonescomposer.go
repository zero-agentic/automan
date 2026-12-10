package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// The assistant's box: a message to Automan, with what it is about (the phones
// selected, the group the wall shows) as chips, and the files, pictures
// and long pasted text that go with it. While the conversation runs it is
// pi's editor, as a phone's box is.

// assistantMode is the assistant box's mode and its draft.
func (a *app) assistantMode(th thread) (composerMode, *draft) {
	ready, known := a.askReady()
	in := composerIn{Pilot: a.pilotOn(), Model: !a.pilotConfig().NoModel(), KeyKnown: known, Key: ready, Thread: th.conv != nil}
	if th.conv != nil {
		in.Running, in.Continuable = th.conv.Running(), th.conv.Continuable
	}
	mode := chooseMode(in)
	if mode == modeRunning || mode == modeContinue {
		return mode, a.draftOf(th.conv.ID)
	}
	return mode, a.draftOf(newDraft(allPhones))
}

// assistantComposer is the assistant's box under its thread.
func (a *app) assistantComposer(c *mg.Context, th thread) {
	a.recheckKey(th)
	mode, dr := a.assistantMode(th)
	if th.conv != nil {
		if cd := a.drafts[th.conv.ID]; cd != nil && cd.again {
			cd.again = false
			if mode == modeContinue {
				a.assistantSend(mode, th, cd)
			}
		}
		if len(th.conv.Returned) > 0 {
			a.takeReturned(th.conv.ID)
		}
	}
	p := pal(c)
	switch mode {
	case modeNone:
		mg.Box(c).Height(sp3).Shrink(0)
		return
	case modeSetupModel, modeSetupKey:
		a.setupCard(c, mode)
		return
	}
	note := func(text string, col mg.Color) {
		mg.Text(c, text).FontSize(fsCaption).LineHeight(1.4).TextColor(col).Margin(sp2, 14, 0, 14).Role(mg.RoleStatus)
	}
	if dr.err != "" {
		note(dr.err, p.red)
	}
	if mode == modeNewOnly {
		note(locales.ComposerNewOnly(), p.ink2)
	}
	placeholder, action := locales.AssistantPlaceholder(), locales.SendSend()
	switch mode {
	case modeRunning:
		placeholder, action = locales.AskSteerPlaceholder(), locales.AskSend()
	case modeContinue:
		placeholder = locales.AskContinuePlaceholder()
	}
	if strings.TrimSpace(dr.text) == "" || dr.text != dr.typed {
		dr.typedIn, dr.typed = mode, dr.text
	}
	if dr.typedIn != mode {
		note(locales.ComposerKeysNow(sendKeys(), action), p.accentInk)
	}
	menus := a.ask.menuOpen()
	var area mg.Element
	box := mg.Column(c.Key("composer")).Label(locales.AskTitle()).Role(mg.RoleGroup).Margin(sp2, sp3, sp3, sp3).Padding(sp2).Radius(rSheet).Border(1, p.line2).Background(p.card)
	if box.FocusWithin() || menus {
		box.BorderColor(p.accent).Shadow(0, 0, 0, 3, p.accent.Alpha(0.15))
	}
	if files := box.DroppedFiles(); files != nil {
		a.addAssistantFiles(dr, files)
	}
	if box.FileDragOver() {
		box.Border(2, p.accent)
	}
	box.Children(func() {
		if mode == modeRunning {
			a.queuedRows(c, th, dr)
		}
		a.contextChips(c, dr)
		a.composerChips(c, dr)
		area = mg.TextArea(c.Key("text-"+dr.key+"-"+strconv.Itoa(dr.gen)), &dr.text).Label(locales.AskSteerField()).Placeholder(placeholder).PlaceholderColor(p.hint).
			MinHeight(0).Background(mg.Transparent).Border(0, mg.Transparent).Padding(sp1).FocusRing(false).FontSize(fsBody).LineHeight(1.5)
		a.composerSize(c, area)
		area.OnPaste(func(text string) bool {
			if text == "" {
				return a.pastePicture(dr)
			}
			if utf8.RuneCountInString(text) > operator.MaxPastedChars {
				dr.pasted = append(slices.Clone(dr.pasted), text)
				return true
			}
			return false
		})
		enterSends(area, dr)
		if dr.focus {
			area.Focus()
			dr.focus = false
		}
		if mode == modeRunning && area.Shortcut(mg.Alt, mg.KeyUp) {
			a.editQueued(th.conv.ID, dr)
		}
		mg.Row(c).AlignItems(mg.Center).Margin(6, 0, 0, 0).Children(func() {
			a.assistantAttachButton(c, dr)
			conv := th.conv
			if mode != modeRunning && mode != modeContinue {
				conv = nil
			}
			a.skillsButton(c, dr, conv, true)
			a.reasonButton(c, conv)
			a.modeButton(c, dr, conv)
			if conv == nil {
				a.assistantAgentButton(c, dr)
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
			running := mode == modeRunning
			if running && stopControl(c, area, menus, "Automan") {
				a.opt.Pilot.Stop(th.conv.ID)
			}
			switch a.sendControl(c, area, dr.takeEnter(), action, false, a.canSend(dr), running) {
			case sendNow:
				a.assistantSend(mode, th, dr)
			case sendWhenDone:
				a.queue(th, dr, a.assistantExtra(dr), a.opt.Pilot.FollowUp)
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

// contextChips are what the message is about: the phones selected, else
// the group the wall shows, each with a × that clears it; then the files
// and the pasted text that go with it.
func (a *app) contextChips(c *mg.Context, dr *draft) {
	sel := a.wallSelection()
	g, group := a.groupNamed(a.grid.group)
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
			if draftChip(c, "pasted-"+strconv.Itoa(i), icAttach, locales.AssistantPasted(utf8.RuneCountInString(t)), false) {
				dr.pasted = slices.Delete(slices.Clone(dr.pasted), i, i+1)
			}
		}
	})
}

// assistantAttachButton is the assistant box's paper clip: pictures, and files of
// any kind.
func (a *app) assistantAttachButton(c *mg.Context, dr *draft) {
	b := toolButton(c, "attach", icAttach, locales.ComposerAttach(), a.ask.attach, false, 0).Expanded(a.ask.attach)
	if b.Clicked() {
		a.ask.attach = a.ask.closeMenus(a.ask.attach)
	}
	mg.PopoverBase(c, b, &a.ask.attach, func(panel mg.Element) {
		overButton(c, panel, b, attachMenuW)
		full := len(dr.pics) >= operator.MaxImages
		if menuRow(c, "pictures", icPicture, locales.ComposerPictures(), locales.ComposerPicturesUpTo(operator.MaxImages), false, full).Clicked() && !full {
			a.ask.attach = false
			a.pickPictures(dr)
		}
		if menuRow(c, "files", icAttach, locales.AssistantFiles(), locales.AssistantFilesUpTo(operator.MaxFileBytes>>20), false, false).Clicked() {
			a.ask.attach = false
			a.pickFiles(dr)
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
		paths, err := open(mygo.OpenDialogOptions{Title: locales.AssistantFiles(), Multiple: true})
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

// addAssistantFiles adds files dropped on the assistant's box: pictures as pictures,
// the others as files.
func (a *app) addAssistantFiles(dr *draft, paths []string) {
	var pics, files []string
	for _, p := range paths {
		if slices.Contains(pictureTypes, strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")) {
			pics = append(pics, p)
		} else {
			files = append(files, p)
		}
	}
	go func() {
		pp, pwhy := readPictures(pics)
		ff, fwhy := checkFiles(files)
		a.post(func() {
			dr.addPictures(pp, pwhy)
			dr.addFiles(ff, nonEmpty(fwhy, pwhy))
		})
	}()
}

// checkFiles keeps the paths of files the assistant takes, and says why the
// first it does not take is not.
func checkFiles(paths []string) ([]string, string) {
	var out []string
	why := ""
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > operator.MaxFileBytes {
			if why == "" {
				why = locales.AssistantFileBad(filepath.Base(p), operator.MaxFileBytes>>20)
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
			d.err = locales.AssistantFilesMax(operator.MaxFiles)
			break
		}
		if !slices.Contains(d.files, p) {
			d.files = append(slices.Clone(d.files), p)
		}
	}
	d.focus = true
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

// assistantExtra is what goes with the assistant's message: its pictures, files and
// pasted text, and what it is about.
func (a *app) assistantExtra(dr *draft) operator.Extra {
	x := dr.extra()
	x.Screen = false
	x.Files, x.Pasted = slices.Clone(dr.files), slices.Clone(dr.pasted)
	x.Phones, x.Group = a.wallSelection(), a.grid.group
	return x
}

// assistantSend does what the assistant's box is for: starts a conversation, sends
// the one that runs a message, or continues the one that ended.
func (a *app) assistantSend(mode composerMode, th thread, dr *draft) {
	if utf8.RuneCountInString(dr.text) > operator.MaxPastedChars {
		dr.pasted, dr.text = append(slices.Clone(dr.pasted), dr.text), ""
		dr.gen++
	}
	x := a.assistantExtra(dr)
	switch mode {
	case modeRunning:
		a.queue(th, dr, x, a.opt.Pilot.Steer)
	case modeContinue:
		err := a.opt.Pilot.Continue(th.conv.ID, dr.words(), dr.quotes, x)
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
		cfg := a.pilotConfig()
		cfg.Agent = a.assistantAgentOf(dr)
		id, err := a.opt.Pilot.Start(cfg, operator.Request{Task: strings.TrimSpace(dr.words()), Skills: dr.skills, Mode: dr.mode, Extra: x})
		switch {
		case err == nil:
			dr.sent()
			a.pickThread(allPhones, threadRef{Conv: id})
		case errors.Is(err, operator.ErrNoModel):
			a.openAskSettings()
		default:
			dr.err = locales.AskErrStart(a.errorText(err))
		}
	}
}
