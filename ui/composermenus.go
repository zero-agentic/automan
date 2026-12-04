package ui

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// The box's toolbar and what sits on the box above its words: the menus
// of what goes with a new conversation's first message (pictures, the
// current screen), of the person's skills and of the model, and the chips
// of what was chosen, each with a × that takes it out.

// composerChips are the draft's pictures, as thumbnails, then the chips of
// the current screen, its skills, its schedule and its quotes. Only a new
// conversation's draft (first) has the first four.
func (a *app) composerChips(c *mg.Context, dr *draft, first bool) {
	if !first && len(dr.quotes) == 0 || first && len(dr.pics) == 0 && !dr.screen && len(dr.skills) == 0 && dr.sched == nil && len(dr.quotes) == 0 {
		return
	}
	mg.Row(c).Wrap().Gap(6).AlignItems(mg.Center).Margin(sp1, sp1, sp2, sp1).Children(func() {
		if first {
			for i, pic := range dr.pics {
				if thumbnail(c, i, pic) {
					dr.removePicture(i)
				}
			}
			if dr.screen && draftChip(c, "screen", icAndroid, locales.ComposerScreen(), false) {
				dr.screen = false
			}
			for _, s := range dr.skills {
				if draftChip(c, "skill-"+s, icSkill, s, true) {
					dr.toggleSkill(s)
				}
			}
			if dr.sched != nil && draftChip(c, "sched", icClock, a.draftWhen(*dr.sched), false) {
				dr.sched = nil
			}
		}
		for _, q := range dr.quotes {
			if quoteChip(c, q) {
				dr.unquote(q)
			}
		}
	})
}

// chipHeight is the height of a chip on the box.
const chipHeight = 24

// draftChip is a chip on the box, its icon and words, and reports a click on
// its ×.
func draftChip(c *mg.Context, key string, ic *mg.SVG, text string, mono bool) bool {
	p := pal(c)
	removed := false
	mg.Row(c.Key("chip-"+key)).Height(chipHeight).Padding(0, 2, 0, sp2).Radius(rSmall).Gap(sp1).AlignItems(mg.Center).
		Background(boxFill(p)).MinWidth(0).MaxWidthPercent(100).Children(func() {
		mg.Icon(c, ic).FontSize(iconMicro).TextColor(p.ink2).Shrink(0)
		t := mg.Text(c, text).FontSize(fsCaption).TextColor(p.ink2).SingleLine().MinWidth(0)
		if mono {
			t.Font("monospace")
		}
		removed = chipX(c, locales.ComposerRemove(text))
	})
	return removed
}

// quoteChip is a passage of Automan's reply the draft quotes, on one line
// after the bar of a quote.
func quoteChip(c *mg.Context, q string) bool {
	p := pal(c)
	removed := false
	mg.Row(c.Key("quote-"+q)).Height(chipHeight).Padding(0, 2, 0, sp2).Radius(rSmall).Gap(sp1).AlignItems(mg.Center).
		Background(boxFill(p)).BorderWidth(0, 0, 0, 2).BorderColor(p.accent).Label(locales.AskQuoted(q)).MinWidth(0).MaxWidthPercent(100).Children(func() {
		mg.Text(c, strings.Join(strings.Fields(q), " ")).FontSize(fsCaption).TextColor(p.ink2).SingleLine().MinWidth(0)
		removed = chipX(c, locales.AskQuoteRemoveLabel(clipTask(q)))
	})
	return removed
}

// chipX is the × of a chip, named label.
func chipX(c *mg.Context, label string) bool {
	p := pal(c)
	b := mg.ButtonBase(c).Size(18, 18).Radius(rSmall).Center().Label(label).Shrink(0)
	ink := p.ink3
	if b.Hovered() {
		ink = p.ink
	}
	b.TextColor(ink).Children(func() { mg.Icon(c, icX).FontSize(iconMicro) })
	return b.Clicked()
}

// thumbnailSize is the side of a picture's thumbnail on the box.
const thumbnailSize = 44

// thumbnail is the i-th picture of the draft, with a × on its corner, and
// reports a click on it.
func thumbnail(c *mg.Context, i int, pic picture) bool {
	p := pal(c)
	removed := false
	name := locales.ComposerPicture(i + 1)
	mg.Box(c.Key("pic-"+strconv.Itoa(i))).Size(thumbnailSize, thumbnailSize).Shrink(0).Label(name).Children(func() {
		mg.Image(c, pic.bmp).Size(thumbnailSize, thumbnailSize).Fit(mg.Cover).Radius(rControl).Border(1, p.line)
		x := mg.ButtonBase(c).Absolute().Top(-5).Right(-5).Size(16, 16).Radius(8).Center().Background(p.ink).
			Border(1.5, p.card).Label(locales.ComposerRemove(name))
		x.Children(func() { mg.Icon(c, icX).FontSize(10).TextColor(p.card) })
		removed = x.Clicked()
	})
	return removed
}

// overButton places a menu of the box's toolbar over its button, w wide,
// left-aligned with it, moved left only as far as the box's right edge
// needs.
func overButton(c *mg.Context, panel, anchor, box mg.Element, w float32) mg.Element {
	bb, ab := box.LayoutBounds(), anchor.LayoutBounds()
	w = min(w, bb.W)
	left := min(0, bb.X+bb.W-(ab.X+w))
	return menuPanel(c, panel).AttachTo(anchor, mg.AnchorTopLeft, mg.AnchorBottomLeft).Left(left).Top(-6).Width(w)
}

// The widths of the box's menus.
const (
	attachMenuW = 240
	skillsMenuW = 280
	modelMenuW  = 300
)

// menuFoot is the foot of a menu of the box: a line over its rows.
func menuFoot(c *mg.Context, fn func()) {
	p := pal(c)
	mg.Box(c).Height(1).Background(p.line).Margin(sp1, -6, 0, -6)
	mg.Column(c).Gap(2).Padding(6, sp2, 0, sp2).Children(fn)
}

// menuFootRow is a row of a menu's foot: what it says, and a link.
func menuFootRow(c *mg.Context, text, link string) bool {
	p := pal(c)
	clicked := false
	mg.Row(c).Gap(sp3).AlignItems(mg.Center).MinHeight(22).Children(func() {
		mg.Text(c, text).FontSize(fsMicro).TextColor(p.ink3).FontFeatures("tnum").SingleLine().Grow(1).MinWidth(0)
		clicked = linkButton(c.Key("foot-"+link), link).Shrink(0).Clicked()
	})
	return clicked
}

// menuSearch is the search field at the top of a menu of the box.
func menuSearch(c *mg.Context, key string, q *string, label string) {
	mg.TextInput(c.Key(key), q).Placeholder(label).PlaceholderColor(pal(c).hint).Label(label).Search().AutoFocus().FontSize(fsSmall).Margin(0, 0, sp1, 0)
}

// attachButton is the box's paper clip and its menu: pictures from the
// computer, and the current screen; disabled where the box takes neither.
func (a *app) attachButton(c *mg.Context, box mg.Element, d gateway.DeviceView, dr *draft, on bool) {
	b := toolButton(c, "attach", icAttach, locales.ComposerAttach(), a.ask.attach, !on, 0).Expanded(a.ask.attach)
	if b.Clicked() && on {
		a.ask.attach = a.ask.closeMenus(a.ask.attach)
	}
	if !on {
		a.ask.attach = false
		return
	}
	mg.PopoverBase(c, b, &a.ask.attach, func(panel mg.Element) {
		overButton(c, panel, b, box, attachMenuW)
		full := len(dr.pics) >= operator.MaxImages
		if menuRow(c, "pictures", icPicture, locales.ComposerPictures(), locales.ComposerPicturesUpTo(operator.MaxImages), false, full).Clicked() && !full {
			a.ask.attach = false
			a.pickPictures(dr)
		}
		if menuRow(c, "screen", phoneIcon(d), locales.ComposerScreen(), d.Info.Name, dr.screen, false).Clicked() {
			a.ask.attach = false
			dr.screen, dr.focus = true, true
		}
	})
}

// menuRow is a row of a menu of the box: an icon, a name and a line under
// it, and a check when on.
func menuRow(c *mg.Context, key string, ic *mg.SVG, name, desc string, on, disabled bool) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key("row-"+key)).Label(name).Padding(sp2, 10).Radius(rSmall).Gap(menuGap).AlignItems(mg.Center).Justify(mg.Start).Disabled(disabled)
	switch {
	case disabled:
	case b.Pressed():
		b.Background(p.sel)
	case b.Hovered() || b.Focused():
		b.Background(p.bg3)
	}
	fillFade(b).Children(func() {
		mg.Icon(c, ic).FontSize(iconBody).TextColor(p.ink2).Shrink(0)
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Text(c, name).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.ink).SingleLine()
			mg.Text(c, desc).FontSize(fsMicro).TextColor(p.ink3).SingleLine()
		})
		if on {
			mg.Icon(c, icCheck).FontSize(iconSmall).TextColor(p.accent).Shrink(0)
		}
	})
	return b
}

// closeMenus closes the box's menus, and returns the state that toggles
// the one that was open, for its button.
func (st *askState) closeMenus(open bool) bool {
	st.model, st.reason, st.skills, st.attach = false, false, false, false
	return !open
}

// pictureTypes are the files the picker offers.
var pictureTypes = []string{"png", "jpg", "jpeg", "gif", "webp"}

// pickPictures asks for pictures with the system's picker and adds them to
// the draft; the picker and the reading are off the main thread.
func (a *app) pickPictures(dr *draft) {
	if a.ask.picking {
		return
	}
	a.ask.picking = true
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	go func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.ComposerPictures(), Multiple: true,
			Filters: []mygo.FileFilter{{Name: locales.ComposerPictures(), Extensions: pictureTypes}}})
		pics, why := readPictures(paths)
		a.post(func() {
			a.ask.picking = false
			if err != nil {
				dr.err = locales.SettingsErrChange(err.Error())
				return
			}
			if len(paths) > 0 {
				dr.addPictures(pics, why)
			}
		})
	}()
}

// addPictureFiles adds files dropped on the box to the draft, read off
// the main thread.
func (a *app) addPictureFiles(dr *draft, paths []string) {
	go func() {
		pics, why := readPictures(paths)
		a.post(func() { dr.addPictures(pics, why) })
	}()
}

// pastePicture adds the picture on the clipboard to the draft, and reports
// whether there was one.
func (a *app) pastePicture(dr *draft) bool {
	png := mygo.Clipboard.ReadImage()
	if png == nil {
		return false
	}
	go func() {
		pic, why := loadPicture(locales.ComposerPicture(len(dr.pics)+1), png)
		var pics []picture
		if why == "" {
			pics = append(pics, pic)
		}
		a.post(func() { dr.addPictures(pics, why) })
	}()
	return true
}

// readPictures reads files as pictures, the first operator.MaxImages of
// them, and says why the first that is not one is not.
func readPictures(paths []string) ([]picture, string) {
	var pics []picture
	why := ""
	for _, path := range paths[:min(len(paths), operator.MaxImages)] {
		name := filepath.Base(path)
		var pic picture
		bad := locales.ComposerPictureBad(name)
		if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() && fi.Size() <= operator.MaxImageBytes {
			if data, err := os.ReadFile(path); err == nil {
				pic, bad = loadPicture(name, data)
			}
		}
		if bad != "" {
			if why == "" {
				why = bad
			}
			continue
		}
		pics = append(pics, pic)
	}
	if len(paths) > operator.MaxImages && why == "" {
		why = locales.ComposerPicturesMax(operator.MaxImages)
	}
	return pics, why
}

// skillsButton is the box's skills and their menu, with how many the
// draft asks for. It shows where the runner keeps skills, disabled where
// the box takes none.
func (a *app) skillsButton(c *mg.Context, box mg.Element, dr *draft, on bool) {
	if a.opt.Pilot.Skills() == nil {
		return
	}
	n := 0
	if on {
		n = len(dr.skills)
	}
	b := toolButton(c, "skills", icSkill, locales.ComposerSkills(), a.ask.skills, !on, n).Expanded(a.ask.skills)
	if b.Clicked() && on {
		a.ask.skills, a.ask.sq = a.ask.closeMenus(a.ask.skills), ""
	}
	if !on {
		a.ask.skills = false
		return
	}
	mg.PopoverBase(c, b, &a.ask.skills, func(panel mg.Element) {
		p := pal(c)
		overButton(c, panel, b, box, skillsMenuW)
		a.readSkills()
		var list []skills.Skill
		for _, sk := range a.skills.list {
			if sk.On {
				list = append(list, sk)
			}
		}
		menuSearch(c, "skills-q", &a.ask.sq, locales.SettingsSkillsSearch())
		q := strings.ToLower(strings.TrimSpace(a.ask.sq))
		mg.Scroll(c).MaxHeight(280).Children(func() {
			n := 0
			for _, sk := range list {
				if q != "" && !strings.Contains(strings.ToLower(sk.Name+" "+sk.Description), q) {
					continue
				}
				n++
				chosen := slices.Contains(dr.skills, sk.Name)
				full := !chosen && len(dr.skills) >= skills.MaxAsked
				if skillItem(c, sk, chosen, full).Clicked() && !full {
					dr.toggleSkill(sk.Name)
					a.ask.skills = false
				}
			}
			if n == 0 && q != "" {
				mg.Text(c, locales.ComposerNoMatchSkills()).FontSize(fsCaption).TextColor(p.ink3).Padding(sp2, 10)
			}
		})
		menuFoot(c, func() {
			if menuFootRow(c, locales.ComposerSkillsCount(len(list)), locales.ComposerManage()) {
				a.ask.skills = false
				a.page, a.set.sec, a.agents.tab = pageSettings, secAgents, tabSkills
			}
		})
	})
}

// skillItem is a skill of the menu: its name and what it is for, filled and
// checked when the draft asks for it.
func skillItem(c *mg.Context, sk skills.Skill, chosen, disabled bool) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key("skill-"+sk.Name)).Label(sk.Name).Padding(6, 10).Radius(rSmall).Gap(sp2).AlignItems(mg.Center).Justify(mg.Start).
		Disabled(disabled).Selected(chosen)
	switch {
	case disabled:
	case b.Pressed():
		b.Background(p.sel)
	case chosen || b.Hovered() || b.Focused():
		b.Background(p.bg3)
	}
	fillFade(b).Children(func() {
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Text(c, sk.Name).Font("monospace").FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.ink).SingleLine()
			if sk.Description != "" {
				mg.Text(c, sk.Description).FontSize(fsMicro).TextColor(p.ink3).SingleLine()
			}
		})
		if chosen {
			mg.Icon(c, icCheck).FontSize(iconSmall).TextColor(p.accent).Shrink(0)
		}
	})
	return b
}

// chipButton is a button of the box's toolbar with words: the model, and
// on All phones the phone.
func chipButton(c *mg.Context, key, label string, open bool) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key(key)).Height(30).Padding(0, sp2).Radius(rControl).Gap(6).AlignItems(mg.Center).Label(label).
		MinWidth(0).Shrink(1).Expanded(open)
	ink := p.ink2
	if open || b.Hovered() {
		b.Background(boxFill(p))
		ink = p.ink
	}
	return fillFade(b).TextColor(ink)
}

// modelChip is the model Automan works with: its provider's logo and its
// name, which opens the menu of the models to choose from, with a new
// task's limits and today's use. In a conversation (conv) it is the
// conversation's model, and a choice is that conversation's from its next
// request; else it is Ask Automan's, which a choice sets.
func (a *app) modelChip(c *mg.Context, box mg.Element, conv *operator.Status) {
	p := pal(c)
	cfg := a.pilotConfig()
	if conv != nil {
		cfg = conv.Config
	}
	name := a.modelName(cfg.Provider, cfg.Model)
	b := chipButton(c, "model", name, a.ask.model)
	if b.Clicked() {
		a.ask.model, a.ask.mq = a.ask.closeMenus(a.ask.model), ""
	}
	b.Children(func() {
		if i := a.prov.find(cfg.Provider); i >= 0 {
			provIcon(c, a.prov.list[i], iconBody, 4, 9)
		}
		mg.Text(c, name).FontSize(fsSmall).SingleLine().MinWidth(0)
		mg.Icon(c, icChevD).FontSize(iconMicro).TextColor(p.ink3).Shrink(0)
	})
	mg.PopoverBase(c, b, &a.ask.model, func(panel mg.Element) {
		overButton(c, panel, b, box, modelMenuW)
		menuSearch(c, "models-q", &a.ask.mq, locales.ProvidersSearchModels())
		mg.Scroll(c).MaxHeight(330).Children(func() {
			n := 0
			for _, g := range modelsMatching(a.pickable(), a.ask.mq) {
				mg.Row(c).Gap(6).AlignItems(mg.Center).Padding(sp2, 10, sp1, 10).Children(func() {
					provIcon(c, g, iconSmall, 4, 8)
					mg.Text(c, provName(g)).FontSize(fsMicro).FontWeight(fwSemibold).TextColor(p.ink3)
				})
				for _, m := range g.Models {
					n++
					if modelRow(c, g, m, g.ID == cfg.Provider && m.ID == cfg.Model).Clicked() {
						a.ask.model = false
						if conv != nil {
							a.switchModel(conv.ID, g, m)
						} else {
							a.pickModel(g, m)
						}
					}
				}
			}
			if n == 0 {
				mg.Text(c, locales.ProvidersNoMatchModels()).FontSize(fsCaption).TextColor(p.ink3).Padding(sp2, 10)
			}
		})
		today, used := a.usageToday()
		if conv != nil && !used {
			return
		}
		menuFoot(c, func() {
			if conv == nil {
				limits := []string{locales.AskSteps(cfg.MaxSteps), locales.AskMinutes(int(cfg.MaxTime / time.Minute)), limitText(cfg)}
				if menuFootRow(c, locales.AskTaskLimit(strings.Join(limits, " · ")), locales.SettingsChange()) {
					a.ask.model = false
					a.openAskSettings()
				}
			}
			if used && menuFootRow(c, locales.AskToday(today), locales.SettingsAskUsage()) {
				a.ask.model = false
				a.openAskSettings()
			}
		})
	})
}

// switchModel makes a provider's model the conversation's from its next
// request, off the main thread: the runner asks the keychain for its key.
// Ask Automan's model stays.
func (a *app) switchModel(id string, g models.Provider, m models.Model) {
	dr := a.draftOf(id)
	dr.err = ""
	model := g.LLM(m)
	go func() {
		err := a.opt.Pilot.SetModel(id, model)
		if err != nil {
			a.post(func() { dr.err = locales.ComposerErrModel(m.Label(), a.errorText(err)) })
		}
	}()
}

// modelRow is a model of the box's menu: its name; whether it reads
// pictures and reasons, its context window and its price a million tokens
// in and out, the cache's in its tooltip; its ID, and a check and a fill on
// the current one.
func modelRow(c *mg.Context, g models.Provider, m models.Model, chosen bool) mg.Element {
	p := pal(c)
	info := modelInfo(g, m)
	r, priced := ratesOf(info)
	b := mg.ButtonBase(c.Key("model-"+g.ID+"/"+m.ID)).Label(m.Label()).Padding(6, 10, 6, sp1).Radius(rSmall).Gap(sp1).AlignItems(mg.Start).
		Justify(mg.Start).Selected(chosen)
	if tip := cacheTip(r); priced && tip != "" {
		b.Tooltip(tip)
	}
	if d := capsText(info); d != "" {
		b.Description(d)
	}
	switch {
	case b.Pressed():
		b.Background(p.sel)
	case chosen || b.Hovered() || b.Focused():
		b.Background(p.bg3)
	}
	fillFade(b).Children(func() {
		mg.Box(c).Size(iconBody, 18).Center().Shrink(0).Children(func() {
			if chosen {
				mg.Icon(c, icCheck).FontSize(iconMicro).TextColor(p.accent)
			}
		})
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).MinWidth(0).Children(func() {
				mg.Text(c, m.Label()).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.ink).SingleLine().MinWidth(0)
				if m.Name != "" {
					mg.Spacer(c)
					mg.Text(c, m.ID).Font("monospace").FontSize(fsMicro).TextColor(p.ink3).SingleLine().TruncateMiddle().MaxWidth(150).Shrink(3).MinWidth(0)
				}
			})
			mg.Row(c).Gap(6).AlignItems(mg.Center).MinWidth(0).Children(func() {
				modelCaps(c, info, fsMicro)
				if priced {
					mg.Text(c, usd(r.Input)+" / "+usd(r.Output)).FontSize(fsMicro).TextColor(p.ink3).FontFeatures("tnum").SingleLine().MinWidth(0)
				}
			})
		})
	})
	return b
}

// modelCaps are, on the line under a model's name, whether it reads
// pictures and reasons, and its context window; capsText says them.
func modelCaps(c *mg.Context, info ai.Model, size float32) {
	p := pal(c)
	if readsPictures(info) {
		mg.Icon(c, icPicture).FontSize(iconMicro).TextColor(p.ink3).Shrink(0)
	}
	if info.Reasoning {
		mg.Icon(c, icBulb).FontSize(iconMicro).TextColor(p.ink3).Shrink(0)
	}
	if info.ContextWindow > 0 {
		mg.Text(c, tokenCount(int64(info.ContextWindow))).FontSize(size).TextColor(p.ink3).FontFeatures("tnum").SingleLine().Shrink(0)
	}
}

// capsText is what modelCaps shows, in words.
func capsText(info ai.Model) string {
	var parts []string
	if readsPictures(info) {
		parts = append(parts, locales.ProvidersModelPictures())
	}
	if info.Reasoning {
		parts = append(parts, locales.ProvidersModelReasoning())
	}
	if info.ContextWindow > 0 {
		parts = append(parts, locales.ProvidersModelWindow(tokenCount(int64(info.ContextWindow))))
	}
	return strings.Join(parts, " · ")
}

func readsPictures(m ai.Model) bool { return slices.Contains(m.Input, ai.InputImage) }

// cacheTip is what a model's cache costs a million tokens, read and
// written; empty when it costs nothing.
func cacheTip(r ai.ModelCostRates) string {
	var parts []string
	if r.CacheRead > 0 {
		parts = append(parts, locales.ProvidersCacheRead(usd(r.CacheRead)))
	}
	if r.CacheWrite > 0 {
		parts = append(parts, locales.ProvidersCacheWrite(usd(r.CacheWrite)))
	}
	return strings.Join(parts, " · ")
}

// tokenCount is a number of tokens, short: 1M, 1.5M, 272K, 900.
func tokenCount(n int64) string {
	switch {
	case n >= 999_500:
		return strconv.FormatFloat(math.Round(float64(n)/1e5)/10, 'f', -1, 64) + "M"
	case n >= 1000:
		return strconv.FormatInt((n+500)/1000, 10) + "K"
	}
	return strconv.FormatInt(n, 10)
}
