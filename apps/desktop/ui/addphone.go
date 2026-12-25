package ui

import (
	"reflect"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Add phone: a card of steps over the wings' gray, from the choice of kind
// to the phone working. Over USB a step finds the new phone by watching
// the phones for one it did not know as the step began; over Wi-Fi the
// gateway's pairing says which phone paired. The steps are the page's
// own: they start afresh each time the page shows, and when Add phone is
// chosen again (addPhone).

// linkState is what adding and connecting phones keeps that more than one
// screen reads: the Phone screen and Settings read the checkups, the
// helper's installs, the virtual phones, the restarts of the adb server
// and the device service, the phones found on Wi-Fi, the Wi-Fi switch and
// Use away from home as Add phone does.
type linkState struct {
	// addFrom is where Add phone starts; a new one makes its steps anew.
	addFrom *mg.Signal[addStart]
	// pairing is on while a QR pairing waits for a phone: an automatic
	// update waits for it (update.go).
	pairing bool

	checkups     *mg.Signal[checkups] // checkup.go
	checkupShown *mg.Signal[string]   // the phone whose checkup shows in place of its mirror
	// companionWords adds to a checkup's item about the companion app what
	// the companion's part of the client knows of the phone's app, and
	// companionButtons makes the item's buttons (companion.go); nil leaves
	// the item as the checkup says it, without buttons.
	companionWords   func(d gateway.DeviceView, ck driver.Check, b brand, w *checkWords)
	companionButtons func(d gateway.DeviceView, ck driver.Check)

	helpers *mg.Signal[map[string]helperRun] // helper.go
	// canHelper is whether Automan can install the helper from the
	// window, as last asked (followCanInstallHelper).
	canHelper *mg.Signal[bool]
	liteOpen  *mg.Signal[bool]
	liteName  string

	virt     *mg.Signal[virtList] // addvirtual.go
	virtActs *mg.Signal[map[string]virtAct]
	virtKick *mg.Signal[int] // lists the virtual phones again at once

	// The adb server's restart, and how many it has had (adbserver.go).
	serverRestarting *mg.Signal[bool]
	serverRestarts   *mg.Signal[int]

	foundBusy         *mg.Set[string] // wifi.go
	serviceRestarting *mg.Signal[bool]
	quiet             *mg.Signal[quietState]

	wifi    *mg.Signal[map[string]phoneWiFi] // wifiswitch.go
	wifiAsk *asked

	tailnet     *mg.Signal[tailnetRead] // tailnet.go
	tailnetKick *mg.Signal[int]
	away        *mg.Signal[map[string]awayRun]
	awayKick    *mg.Signal[int] // reads Use away from home again at once
	awayAsk     *asked
	handAsk     *asked
	handAddr    string // the address handAsk's dialog starts from

	// awake keeps the computer from idle sleep while a phone is away;
	// tests replace it.
	awake   func(on bool)
	awakeOn bool
}

func newLinkState(api gateway.API) *linkState {
	return &linkState{
		addFrom:      mg.NewSignal(addStart{}),
		checkups:     mg.NewSignalFunc(checkups{}, nil),
		checkupShown: mg.NewSignal(""),
		helpers:      mg.NewSignalFunc(map[string]helperRun{}, nil),
		canHelper:    mg.NewSignal(readCanHelper(api)),
		liteOpen:     mg.NewSignal(false),
		virt:         mg.NewSignalFunc(virtList{}, nil),
		virtActs:     mg.NewSignalFunc(map[string]virtAct{}, nil),
		virtKick:     mg.NewSignal(0),

		serverRestarting: mg.NewSignal(false),
		serverRestarts:   mg.NewSignal(0),

		foundBusy:         mg.NewSet[string](),
		serviceRestarting: mg.NewSignal(false),
		quiet:             mg.NewSignal(readQuiet(api)),

		wifi:    mg.NewSignalFunc(map[string]phoneWiFi{}, func(a, b map[string]phoneWiFi) bool { return reflect.DeepEqual(a, b) }),
		wifiAsk: newAsked(),

		tailnet:     mg.NewSignalFunc(tailnetRead{}, nil),
		tailnetKick: mg.NewSignal(0),
		away:        mg.NewSignalFunc(map[string]awayRun{}, nil),
		awayKick:    mg.NewSignal(0),
		awayAsk:     newAsked(),
		handAsk:     newAsked(),

		awake: keepAwakeAway,
	}
}

// asked is a dialog about one phone: whether it shows, and the phone.
type asked struct {
	open     *mg.Signal[bool]
	id, name string
}

func newAsked() *asked { return &asked{open: mg.NewSignal(false)} }

func (q *asked) ask(id, name string) {
	q.id, q.name = id, name
	q.open.Set(true)
}

// linkView is what adding and connecting phones adds to the main window:
// its dialogs, and the computer kept awake while a phone is away.
func (a *app) linkView() {
	mg.Watch(func() bool { return a.settings.Get().KeepAwakeAway && anyAway(a.devices.Get()) }, func(on, _ bool) {
		a.setAwayAwake(on)
	})
	a.liteDialog()
	a.phoneWiFiDialog()
	a.awayDialog()
	a.awayByHandDialog()
}

// phoneOf follows the phone of that id as the gateway shows it: what it
// is and its status, not what changes with each step of a task. A phone
// the gateway does not list is the zero DeviceView.
func (a *app) phoneOf(id string) *mg.Memo[gateway.DeviceView] {
	return mg.NewMemoFunc(func() gateway.DeviceView {
		for _, d := range a.devices.Get() {
			if d.Info.ID == id {
				return d
			}
		}
		return gateway.DeviceView{}
	}, samePhone)
}

// samePhone reports whether two views of a phone show it alike: what it
// is and its status, not what changes with each step of a task.
func samePhone(x, y gateway.DeviceView) bool {
	return x.Status == y.Status && x.Paused == y.Paused && reflect.DeepEqual(x.Info, y.Info)
}

// addStep is a step of Add phone.
type addStep int

const (
	addChoose addStep = iota
	addAndroid
	addQR      // pairing.go
	addAddress // Connect by IP address (pairing.go)
	addTailnet // tailnet.go
	addIPhone  // addiphone.go
	addVirtual // addvirtual.go
)

// addStart is where Add phone starts: its step, and the iPhone the Phone
// screen sent the person there for. n tells one start from the next.
type addStart struct {
	step  addStep
	focus string
	n     int
}

// addPhone shows Add phone, afresh, at step, following the iPhone focus.
func (a *app) addPhone(step addStep, focus string) {
	a.link.addFrom.Set(addStart{step: step, focus: focus, n: a.link.addFrom.Peek().n + 1})
	a.page.Set(pageAddPhone)
}

// addView is Add phone's steps while they show.
type addView struct {
	a     *app
	step  *mg.Signal[addStep]
	focus string
	// known are the phones there were as the step began.
	known map[string]bool
	// brand is the maker whose Android steps show, which the Wi-Fi
	// pairing's path shows too; auto is the phone whose checkup picked it,
	// and what it picked.
	brand *mg.Signal[string]
	auto  *mg.Signal[autoPick]
}

// autoPick is the maker a phone's checkup picked for the Android steps.
type autoPick struct{ id, brand string }

func (a *app) newAddView(from addStart) *addView {
	step := from.step
	if step == addVirtual && a.launcher() == nil {
		step = addChoose
	}
	v := &addView{a: a, step: mg.NewSignal(step), focus: from.focus, brand: mg.NewSignal("other"), auto: mg.NewSignal(autoPick{})}
	v.snapshot()
	return v
}

// goTo shows a step, which follows the phones that arrive from now on.
func (v *addView) goTo(step addStep) {
	v.snapshot()
	v.step.Set(step)
}

func (v *addView) snapshot() {
	v.known = map[string]bool{}
	for _, d := range v.a.devices.Peek() {
		v.known[d.Info.ID] = true
	}
}

// fresh returns the newest phone of the platform that was not there as
// the step began; followed where it is read in a binding.
func (v *addView) fresh(pf driver.Platform) *gateway.DeviceView {
	var out *gateway.DeviceView
	devs := v.a.devices.Get()
	for i := range devs {
		if d := &devs[i]; !v.known[d.Info.ID] && d.Info.Platform == pf {
			out = d
		}
	}
	return out
}

// done shows the phone added, which ends Add phone.
func (v *addView) done(id string) { v.a.selectPhone(id) }

// addPhonePage is Add phone. As in the prototype it has no header: a
// strip at the top drags the window, and steps taller than the window
// scroll inside the card.
func (a *app) addPhonePage() {
	size := mg.Current().Size()
	mg.Row().Style(s.Height(32), s.NoShrink(true), s.Background(pal.bg2)).DragWindow()
	mg.Column().Style(addPage).Children(func() {
		mg.ScrollView().Style(addCard, s.MaxHeight(func() s.Length { return s.Px(max(size.Get().Height-64, 240)) })).
			Label(locales.AddPhoneLabel()).Children(func() {
			mg.DynamicOn(a.link.addFrom.Get, func(from addStart) { a.newAddView(from).view() })
		})
	})
}

var (
	addPage = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(0, sp6, sp8, sp6), s.Background(pal.bg2))
	addCard = s.Of(s.Width(s.Fill), s.MaxWidth(480), s.Padding(sp8), s.Radius(rSheet), s.Background(pal.panel),
		s.BorderWidth(1), s.BorderColor(pal.line), s.Gap(sp5), floating)
)

func (v *addView) view() {
	a := v.a
	phones := func() bool { return len(a.devices.Get()) > 0 }
	// Back and Cancel, on a row of their own where there is one of them:
	// the first step of a first phone has neither, and an empty row would
	// leave a gap over its title.
	mg.Show(func() bool { return v.step.Get() != addChoose || phones() }, func() {
		mg.Row().Style(s.MinHeight(22), s.Align(s.Center), s.MarginBottom(-6)).Children(func() {
			mg.Show(func() bool { return v.step.Get() != addChoose }, func() {
				linkButton(locales.AddPhoneBack()).OnClick(v.back)
			})
			mg.Spacer()
			mg.Show(phones, func() {
				quietButton(locales.AddPhoneCancel()).OnClick(func() { a.page.Set(pagePhones) })
			})
		})
	})
	// Each step fades in where the last one was.
	mg.DynamicOn(v.step.Get, func(step addStep) {
		mg.Column().Style(s.Gap(sp5), swapIn).Children(func() {
			switch step {
			case addAndroid:
				v.android()
			case addQR:
				v.qr()
			case addAddress:
				v.address()
			case addTailnet:
				v.tailnet()
			case addIPhone:
				v.iphone()
			case addVirtual:
				v.virtual()
			default:
				v.choose()
			}
		})
	})
}

// back goes to the step before: the Android steps from their ways over
// the network, the choice of kind from the others.
func (v *addView) back() {
	switch v.step.Peek() {
	case addQR, addAddress, addTailnet:
		v.goTo(addAndroid)
	default:
		v.goTo(addChoose)
	}
}

// heading is a step's title and what it is about.
func heading(title, desc string) {
	mg.Column().Children(func() {
		mg.Text(title).Style(s.FontSize(fsTitle2), s.FontWeight(fwSemibold)).Role(mg.RoleHeading)
		mg.Text(desc).Style(s.FontSize(fsBody), s.LineHeight(1.5), s.TextColor(pal.ink2), s.MarginTop(6))
	})
}

// statusBox is the prototype's role=status line.
func statusBox(fn func()) mg.Element {
	return mg.Row().Style(statusStyle).Role(mg.RoleStatus).Children(fn)
}

var statusStyle = s.Of(s.Gap(10), s.Padding(sp3, 14), s.Radius(rControl), s.Background(pal.bg2), s.Align(s.Center))

// statusText is the words of a statusBox, which give way to what is beside
// them.
func statusText[V mg.StringValue](text V) mg.Element {
	return mg.Text(text).Style(s.Grow(1), s.MinWidth(0))
}

func (v *addView) choose() {
	heading(locales.AddPhoneChooseTitle(), locales.AddPhoneChooseDetail())
	mg.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(sp3)).Children(func() {
		v.choice(icAndroid, "Android", locales.AddPhoneChooseAndroid(), addAndroid)
		v.choice(icIphone, "iPhone / iPad", locales.AddPhoneChooseIPhone(), addIPhone)
	})
	if v.a.launcher() == nil {
		return
	}
	// Virtual phones: a row under the two, as fewer people want one.
	title, desc := locales.AddPhoneChooseVirtual(), locales.AddPhoneChooseVirtualPC()
	if guideOS == "darwin" {
		desc = locales.AddPhoneChooseVirtualMac()
	}
	mg.ButtonBase().Label(title).Style(choiceRow).OnClick(func() { v.goTo(addVirtual) }).Children(func() {
		tileIcon(icMonitor)
		mg.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0), s.Align(s.Start)).Children(func() {
			mg.Text(title).Style(headline)
			mg.Text(desc).Style(choiceDesc)
		})
	})
}

// choice is a kind of phone to add, as a tile.
func (v *addView) choice(ic *mg.SVG, title, desc string, step addStep) {
	mg.ButtonBase().Label(title).Style(choiceTile).OnClick(func() { v.goTo(step) }).Children(func() {
		tileIcon(ic).Style(s.MarginBottom(sp2))
		mg.Text(title).Style(headline)
		mg.Text(desc).Style(choiceDesc)
	})
}

var (
	choiceLook = s.Of(s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line2), s.Background(pal.panel), fade,
		s.Hover(s.BorderColor(pal.accent), s.Shadow(s.BoxShadow{Spread: 1, Color: pal.accent})))
	choiceTile = s.Of(choiceLook, s.Direction(s.Vertical), s.Padding(sp4), s.Gap(sp1), s.Align(s.Start), s.Justify(s.Start))
	choiceRow  = s.Of(choiceLook, s.Padding(sp3, sp4), s.Gap(sp3), s.Align(s.Center), s.Justify(s.Start))
	choiceDesc = s.Of(s.FontSize(fsSmall), s.LineHeight(1.4), s.TextColor(pal.ink2))
)

// tileIcon is the icon of a choice of Add phone, on a square of its own
// so that the choices' titles line up whatever the icon's shape.
func tileIcon(ic *mg.SVG) mg.Element {
	return mg.Box().Style(tileIconBox).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconLarge), s.TextColor(pal.ink2))
	})
}

var tileIconBox = s.Of(s.Size(36), s.Radius(rControl), s.Background(pal.bg3), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))

// doneButton is Done under a phone that is ready: it shows the phone.
func (v *addView) doneButton(id func() string) mg.Element {
	return button(locales.AddPhoneDone(), btnOpt{kind: btnPrimary}).OnClick(func() { v.done(id()) })
}

// bump counts one more of what n counts, as a restart.
func bump(n *mg.Signal[int]) { n.Set(n.Peek() + 1) }

// onChange runs fn each time what get reads changes, while the component
// making it shows.
func onChange[T comparable](get func() T, fn func()) {
	first := true
	mg.Watch(get, func(T, T) {
		if first {
			first = false
			return
		}
		fn()
	})
}
