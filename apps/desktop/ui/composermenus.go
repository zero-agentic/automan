package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// The box's toolbar and what sits on the box above its words: the menus
// of what goes with a message (pictures, the current screen) and of the
// model, and the chips of what was chosen, each with a × that takes it
// out. The skills menu is composerskills.go.

// composerChips are the draft's pictures, as thumbnails, then the chips of
// the current screen, its schedule and its quotes.
func (a *app) composerChips(dr *draft) {
	mg.Show(func() bool {
		return len(dr.pics.Get()) > 0 || dr.screen.Get() || dr.sched.Get() != nil || len(dr.quotes.Get()) > 0
	}, func() {
		mg.Row().Style(chipsRow).Children(func() {
			mg.For(dr.pics, func(p picture) int64 { return p.id }, func(p picture) {
				name := func() string {
					return locales.ComposerPicture(slices.IndexFunc(dr.pics.Get(), func(x picture) bool { return x.id == p.id }) + 1)
				}
				thumbnail(p, name, func() {
					dr.removePicture(slices.IndexFunc(dr.pics.Peek(), func(x picture) bool { return x.id == p.id }))
				})
			})
			mg.Show(dr.screen, func() {
				draftChip(icAndroid, locales.ComposerScreen(), false, func() { dr.screen.Set(false) })
			})
			mg.Dynamic(func() {
				if sc := dr.sched.Get(); sc != nil {
					draftChip(icClock, a.draftWhen(*sc), false, func() { dr.sched.Set(nil) })
				}
			})
			mg.For(dr.quotes, func(q string) string { return q }, func(q string) {
				quoteChip(q, func() { dr.unquote(q) })
			})
		})
	})
}

// chipHeight is the height of a chip on the box.
const chipHeight = 24

// draftChip is a chip on the box, its icon and words, with a × that runs
// remove.
func draftChip(ic *mg.SVG, text string, mono bool, remove func()) {
	mg.Row().Style(draftChipStyle).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconMicro), s.TextColor(pal.ink2), s.NoShrink(true))
		t := mg.Text(text).Style(caption, s.SingleLine(true), s.MinWidth(0))
		if mono {
			t.Style(s.Font("monospace"))
		}
		chipX(locales.ComposerRemove(text), remove)
	})
}

var draftChipStyle = s.Of(s.Height(chipHeight), s.Padding(0, 2, 0, sp2), s.Radius(rSmall), s.Gap(sp1), s.Align(s.Center),
	s.Background(boxFill), s.MinWidth(0), s.MaxWidth(s.Percent(100)))

// quoteChip is a passage of Automan's reply the draft quotes, on one line
// after the bar of a quote, with a × that runs remove.
func quoteChip(q string, remove func()) {
	mg.Row().Style(draftChipStyle, s.BorderWidth(0, 0, 0, 2), s.BorderColor(pal.accent)).Label(locales.AskQuoted(q)).Children(func() {
		mg.Text(strings.Join(strings.Fields(q), " ")).Style(caption, s.SingleLine(true), s.MinWidth(0))
		chipX(locales.AskQuoteRemoveLabel(clipTask(q)), remove)
	})
}

// chipX is the × of a chip, named label.
func chipX(label string, click func()) {
	mg.ButtonBase().Label(label).Style(chipXStyle).OnClick(click).Children(func() {
		mg.Icon(icX).Style(s.FontSize(iconMicro))
	})
}

var chipXStyle = s.Of(s.Size(18), s.Radius(rSmall), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.TextColor(pal.ink3),
	fade, s.Hover(s.TextColor(pal.ink)))

// thumbnailSize is the side of a picture's thumbnail on the box.
const thumbnailSize = 44

// thumbnail is a picture of the draft, named name, with a × on its corner
// that runs remove.
func thumbnail(p picture, name func() string, remove func()) {
	mg.Box().Style(s.Size(thumbnailSize), s.NoShrink(true)).Label(name).Children(func() {
		if p.bmp != nil {
			mg.Image(p.bmp).Fit(mg.Cover).Style(thumbStyle)
		} else {
			mg.Box().Style(thumbStyle, s.Background(boxFill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				mg.Icon(icPicture).Style(s.FontSize(iconBody), s.TextColor(pal.ink3))
			})
		}
		mg.ButtonBase().Label(func() string { return locales.ComposerRemove(name()) }).Style(thumbX).OnClick(remove).Children(func() {
			mg.Icon(icX).Style(s.FontSize(10), s.TextColor(pal.card))
		})
	})
}

var (
	thumbStyle = s.Of(s.Size(thumbnailSize), s.Radius(rControl), s.BorderWidth(1), s.BorderColor(pal.line), s.Overflow(s.Clip))
	thumbX     = s.Of(s.Position(s.Absolute), s.Top(-5), s.Right(-5), s.Size(16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
		s.Background(pal.ink), s.BorderWidth(1.5), s.BorderColor(pal.card))
)

// The widths of the box's menus.
const (
	attachMenuW = 240
	skillsMenuW = 320
	modelMenuW  = 300
	sendMenuW   = 220
)

// overButton places a menu of the box's toolbar over its button, its start
// with the button's.
var overButton = mg.Placement{Side: mg.SideTop, Align: s.Start, Offset: 6}

// menuFoot is the foot of a menu of the box: a line over its rows.
func menuFoot(fn func()) {
	mg.Box().Style(s.Height(1), s.Background(pal.line), s.Margin(sp1, -6, 0, -6))
	mg.Column().Style(s.Gap(2), s.Padding(6, sp2, 0, sp2)).Children(fn)
}

// menuFootRow is a row of a menu's foot: what it says, and a link that
// runs click.
func menuFootRow[V mg.StringValue](text V, link string, click func()) {
	mg.Row().Style(s.Gap(sp3), s.Align(s.Center), s.MinHeight(22)).Children(func() {
		mg.Text(text).Style(s.FontSize(fsMicro), s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		linkButton(link).Style(s.NoShrink(true)).OnClick(click)
	})
}

// menuSearch is the search field at the top of a menu of the box.
func menuSearch(q *mg.Signal[string], label string) {
	mg.TextInput(q).Placeholder(label).Search().Label(label).AutoFocus().Style(s.FontSize(fsSmall), s.MarginBottom(sp1))
}

// menuRow is a row of a menu of the box: an icon, a name and a line under
// it when there is one, and a check while on (nil for never).
func menuRow[V mg.StringValue, D mg.BoolValue](ic *mg.SVG, name V, desc string, on func() bool, disabled D) mg.Element {
	return mg.ButtonBase().Label(name).Disabled(disabled).Style(menuRowStyle).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(pal.ink2), s.NoShrink(true))
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Text(name).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink), s.SingleLine(true))
			if desc != "" {
				mg.Text(desc).Style(s.FontSize(fsMicro), s.TextColor(pal.ink3), s.SingleLine(true))
			}
		})
		if on != nil {
			mg.Show(on, func() {
				mg.Icon(icCheck).Style(s.FontSize(iconSmall), s.TextColor(pal.accent), s.NoShrink(true))
			})
		}
	})
}

var menuRowStyle = s.Of(s.Padding(sp2, 10), s.Radius(rSmall), s.Gap(menuGap), s.Align(s.Center), s.Justify(s.Start), fade,
	s.Hover(s.Background(pal.bg3)), s.Focused(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)),
	s.Disabled(s.Background(s.Transparent), s.Opacity(0.5)))

// attachButton is the box's paper clip and its menu: pictures from the
// computer, on a phone (dev) its current screen, and files of any kind
// where the conversation takes them (files); disabled while on says the
// box takes none.
func (a *app) attachButton(dev *mg.Memo[gateway.DeviceView], dr *draft, open *mg.Signal[bool], on, files func() bool) {
	b := toolButton(icAttach, locales.ComposerAttach(), open.Get, func() bool { return !on() }).
		OnClick(func() { open.Set(!open.Peek()) })
	mg.PopoverBase(b, open, func(panel mg.Element) {
		panel.Style(popPanel, s.Width(attachMenuW))
		full := func() bool { return len(dr.pics.Get()) >= operator.MaxImages }
		menuRow(icPicture, locales.ComposerPictures(), locales.ComposerPicturesUpTo(operator.MaxImages), nil, full).OnClick(func() {
			open.Set(false)
			a.pickPictures(dr)
		})
		if dev != nil {
			d := dev.Peek()
			menuRow(phoneIcon(d), locales.ComposerScreen(), d.Info.Name, dr.screen.Get, false).OnClick(func() {
				open.Set(false)
				dr.screen.Set(true)
				dr.focus.Set(true)
			})
		}
		mg.Show(files, func() {
			menuRow(icAttach, locales.ComposerFiles(), locales.ComposerFilesUpTo(operator.MaxFileBytes>>20), nil, false).OnClick(func() {
				open.Set(false)
				a.pickFiles(dr)
			})
		})
	}, overButton)
}

// pictureTypes are the files the picker offers.
var pictureTypes = []string{"png", "jpg", "jpeg", "gif", "webp"}

// pictureSeq numbers the pictures added to drafts.
var pictureSeq atomic.Int64

// pickPictures asks for pictures with the system's picker and adds them to
// the draft; the picker and the reading are off the main thread.
func (a *app) pickPictures(dr *draft) {
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	a.async.Go(func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.ComposerPictures(), Multiple: true,
			Filters: []mygo.FileFilter{{Name: locales.ComposerPictures(), Extensions: pictureTypes}}})
		pics, why := readPictures(paths)
		a.post(func() {
			if err != nil {
				dr.err.Set(locales.SettingsErrChange(err.Error()))
				return
			}
			if len(paths) > 0 {
				dr.addPictures(pics, why)
			}
		})
	})
}

// pastePicture adds the picture on the clipboard to the draft, and reports
// whether there was one.
func (a *app) pastePicture(dr *draft) bool {
	png := mygo.Clipboard.ReadImage()
	if png == nil {
		return false
	}
	n := len(dr.pics.Peek()) + 1
	a.async.Go(func() {
		pic, why := loadPicture(locales.ComposerPicture(n), png)
		var pics []picture
		if why == "" {
			pics = append(pics, pic)
		}
		a.post(func() { dr.addPictures(pics, why) })
	})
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

// chipButton is a button of the box's toolbar with words, filled while
// its menu shows (open).
func chipButton[V mg.StringValue](label V, open func() bool) mg.Element {
	return mg.ButtonBase().Label(label).Style(chipBtn, s.When(open, toolOn))
}

var chipBtn = s.Of(s.Height(30), s.Padding(0, 6), s.Radius(rControl), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.Shrink(1),
	s.TextColor(pal.ink2), fade, s.Hover(s.Background(boxFill), s.TextColor(pal.ink)))

// boxConfig is the config the box's model, reasoning and meter show: the
// conversation's it goes on with (conv), else a new one's.
func (a *app) boxConfig(conv *mg.Memo[*operator.Status]) *mg.Memo[operator.Config] {
	return mg.NewMemoFunc(func() operator.Config {
		if c := conv.Get(); c != nil {
			return c.Config
		}
		return a.askConfig()
	}, func(x, y operator.Config) bool { return reflect.DeepEqual(x, y) })
}

// modelChip is the model Automan works with: its provider's logo and its
// name, which opens the menu of the models to choose from, with a new
// task's limits. In a conversation (conv) it is the conversation's model,
// and a choice is that conversation's from its next request; else it is
// Ask Automan's, which a choice sets.
func (a *app) modelChip(conv *mg.Memo[*operator.Status], dr *draft, open *mg.Signal[bool]) {
	cfg := a.boxConfig(conv)
	name := func() string { c := cfg.Get(); return a.modelName(c.Provider, c.Model) }
	b := chipButton(name, open.Get).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		mg.DynamicOn(func() string { return cfg.Get().Provider }, func(id string) {
			if p, ok := a.prov.list.Peek().Find(id); ok {
				provIcon(p, iconBody, 4, 9)
			}
		})
		mg.Text(name).Style(s.FontSize(fsSmall), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
		mg.Icon(icChevD).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3), s.NoShrink(true))
	})
	mg.PopoverBase(b, open, func(panel mg.Element) {
		panel.Style(popPanel, s.Width(modelMenuW))
		q := mg.NewSignal("")
		groups := mg.NewMemoFunc(func() []models.Provider { return modelsMatching(a.pickable(), q.Get()) }, nil)
		pick := func(g models.Provider, m models.Model) {
			open.Set(false)
			if c := conv.Peek(); c != nil {
				a.switchModel(c.ID, dr, g, m)
				return
			}
			a.pickModel(g, m)
		}
		menuSearch(q, locales.ProvidersSearchModels())
		mg.ScrollView().Style(s.MaxHeight(330)).Children(func() {
			mg.For(groups, func(g models.Provider) string { return g.ID }, func(g models.Provider) {
				mg.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(sp2, 10, sp1, 10)).Children(func() {
					provIcon(g, iconSmall, 4, 8)
					mg.Text(ProviderName(g)).Style(s.FontSize(fsMicro), s.FontWeight(fwSemibold), s.TextColor(pal.ink3))
				})
				for _, m := range g.Models {
					chosen := func() bool { c := cfg.Get(); return g.ID == c.Provider && m.ID == c.Model }
					modelRow(g, m, chosen).OnClick(func() { pick(g, m) })
				}
			})
			mg.Show(func() bool { return len(groups.Get()) == 0 }, func() {
				mg.Text(locales.ProvidersNoMatchModels()).Style(caption, s.TextColor(pal.ink3), s.Padding(sp2, 10))
			})
		})
		a.followUsage()
		used := func() bool { _, ok := a.usageToday(); return ok }
		settings := func() {
			open.Set(false)
			a.openAskSettings()
		}
		mg.Show(func() bool { return conv.Get() == nil || used() }, func() {
			menuFoot(func() {
				mg.Show(func() bool { return conv.Get() == nil }, func() {
					menuFootRow(func() string {
						c := cfg.Get()
						return locales.AskTaskLimit(strings.Join([]string{locales.AskSteps(c.MaxSteps), locales.AskMinutes(int(c.MaxTime / time.Minute)),
							limitText(c)}, " · "))
					}, locales.SettingsChange(), settings)
				})
				mg.Show(used, func() {
					menuFootRow(func() string { today, _ := a.usageToday(); return locales.AskToday(today) }, locales.SettingsAskUsage(), settings)
				})
			})
		})
	}, overButton)
}

// switchModel makes a provider's model the conversation's from its next
// request, off the main thread: the runner reads its key. Ask Automan's
// model stays.
func (a *app) switchModel(id string, dr *draft, g models.Provider, m models.Model) {
	dr.err.Set("")
	model := g.LLM(m)
	a.async.Go(func() {
		err := a.opt.Pilot.SetModel(id, model)
		a.post(func() {
			if err != nil {
				dr.err.Set(locales.ComposerErrModel(m.Label(), a.errorText(err)))
			}
			a.pilotChanged()
		})
	})
}

// modelRow is a model of the box's menu: its name; whether it reads
// pictures and reasons, its context window and its price a million tokens
// in and out, the cache's in its tooltip; its ID, and a fill and a check
// at the end on the current one.
func modelRow(g models.Provider, m models.Model, chosen func() bool) mg.Element {
	info := modelInfo(g, m)
	r, priced := models.Rates(info, timeNow())
	b := mg.ButtonBase().Label(m.Label()).AccessSelected(chosen).Style(pickRowStyle, s.When(chosen, pickRowOn))
	if tip := cacheTip(r); priced && tip != "" {
		b.Tooltip(tip)
	}
	if d := capsText(info); d != "" {
		b.Description(d)
	}
	return b.Children(func() {
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				mg.Text(m.Label()).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink), s.SingleLine(true), s.MinWidth(0))
				if m.Name != "" {
					mg.Spacer()
					mg.Text(m.ID).TruncateMiddle().Style(s.Font("monospace"), s.FontSize(fsMicro), s.TextColor(pal.ink3), s.SingleLine(true),
						s.MaxWidth(150), s.Shrink(3), s.MinWidth(0))
				}
			})
			mg.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				modelCaps(info, fsMicro)
				if priced {
					mg.Text(usd(r.Input)+" / "+usd(r.Output)).Style(s.FontSize(fsMicro), s.TextColor(pal.ink3), s.FontFeatures("tnum"),
						s.SingleLine(true), s.MinWidth(0))
				}
			})
		})
		mg.Show(chosen, func() {
			mg.Icon(icCheck).Style(s.FontSize(iconSmall), s.TextColor(pal.accent), s.NoShrink(true))
		})
	})
}

var (
	pickRowStyle = s.Of(s.Padding(6, 10), s.Radius(rSmall), s.Gap(sp2), s.Align(s.Center), s.Justify(s.Start), fade,
		s.Hover(s.Background(pal.bg3)), s.Focused(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)))
	pickRowOn = s.Background(pal.bg3)
)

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
