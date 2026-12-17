package ui

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A phone's checkup: item by item, what Automan needs on the phone and on
// this computer, checked for real by the gateway and the phone's driver,
// with what to do about each item that does not work. It shows on the
// phone's page in place of the mirror (from ⋯, Settings › Phones, or a
// phone that is not connected), and as the last step of Add phone.

// checkupRunner runs a phone's checkup (gateway.Checkup).
type checkupRunner interface {
	Checkup(ctx context.Context, deviceID string) (gateway.CheckupView, error)
}

// checkups are the phones' last checkups, and the maker's system each
// phone ran at its last checkup while online, for the steps of a phone
// that is not connected now.
type checkups struct {
	runs   map[string]checkupRun
	family map[string]string
}

// checkupRun is a phone's last checkup. The zero checkupRun is one not
// begun yet.
type checkupRun struct {
	view    gateway.CheckupView
	err     error
	have    bool // view holds a finished checkup
	running bool
	state   driver.State // the phone's state when it ran
	seq     int
}

// errNoCheckup: the gateway runs no checkups.
var errNoCheckup = errors.New("no checkups")

var icCheckup = mingcute("pro/list_check_4_line")
var icMinus = mingcute("minimize_line")

// setCheckup keeps a phone's checkup.
func (a *app) setCheckup(id string, run checkupRun, family string) {
	c := a.link.checkups.Peek()
	runs, fam := maps.Clone(c.runs), maps.Clone(c.family)
	if runs == nil {
		runs, fam = map[string]checkupRun{}, map[string]string{}
	}
	runs[id] = run
	if family != "" {
		fam[id] = family
	}
	a.link.checkups.Set(checkups{runs: runs, family: fam})
}

// checkupOf follows a phone's last checkup.
func (a *app) checkupOf(id string) *mg.Memo[checkupRun] {
	return mg.NewMemoFunc(func() checkupRun { return a.link.checkups.Get().runs[id] }, func(x, y checkupRun) bool {
		return reflect.DeepEqual(x, y)
	})
}

// runCheckup checks the phone again in the background, unless a checkup
// of it is under way.
func (a *app) runCheckup(d gateway.DeviceView) {
	id := d.Info.ID
	run := a.link.checkups.Peek().runs[id]
	cr, ok := a.api.(checkupRunner)
	if !ok {
		run.state, run.err = d.Info.State, errNoCheckup
		a.setCheckup(id, run, "")
		return
	}
	if run.running {
		return
	}
	run.running, run.state = true, d.Info.State
	run.seq++
	seq := run.seq
	a.setCheckup(id, run, "")
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		v, err := cr.Checkup(ctx, id)
		a.post(func() {
			run, ok := a.link.checkups.Peek().runs[id]
			if !ok || run.seq != seq {
				return
			}
			run.running, run.err = false, err
			if err == nil || len(v.Checks) > 0 {
				run.view, run.have = v, true
			}
			family := ""
			if err == nil && v.Family+v.System != "" {
				family = v.Family
			}
			a.setCheckup(id, run, family)
		})
	})
}

// keepChecked runs a phone's checkup, while the component making it shows,
// when it has none yet, and again when the phone's connection changed
// since (it came online, it went away).
func (a *app) keepChecked(id string) {
	ph := a.phoneOf(id)
	mg.Watch(func() driver.State { return ph.Get().Info.State }, func(st, _ driver.State) {
		d := ph.Peek()
		if d.Info.ID == "" {
			return
		}
		run, ok := a.link.checkups.Peek().runs[id]
		if !ok || !run.running && run.state != st {
			a.runCheckup(d)
		}
	})
}

// openCheckup shows the phone's checkup on its page, checking it afresh.
func (a *app) openCheckup(d gateway.DeviceView) {
	a.selectPhone(d.Info.ID)
	a.link.checkupShown.Set(d.Info.ID)
	a.runCheckup(d)
}

// checkupPanel is the phone page's middle while its checkup shows: the
// heading with its buttons, and the items, which scroll.
func (a *app) checkupPanel(id string) {
	a.keepChecked(id)
	ph := a.phoneOf(id)
	run := a.checkupOf(id)
	title := func() string { return locales.CheckupFor(ph.Get().Info.Name) }
	mg.Column().Style(s.Width(s.Fill), s.MaxWidth(560), s.Grow(1), s.MinHeight(0), s.Gap(14)).Label(title).Children(func() {
		mg.Row().Style(s.Gap(12), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mg.Icon(icCheckup).Style(s.FontSize(iconBig), s.TextColor(pal.ink2))
			mg.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				mg.Text(title).Style(s.FontSize(fsTitle2), s.FontWeight(fwSemibold)).Role(mg.RoleHeading)
				mg.Text(locales.CheckupIntro()).Style(secondary)
			})
		})
		mg.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			button(locales.CheckupBack(), btnOpt{icon: icChevL}).OnClick(func() { a.link.checkupShown.Set("") })
			button(locales.CheckupAgain(), btnOpt{}).Disabled(func() bool { return run.Get().running }).
				OnClick(func() { a.runCheckup(ph.Peek()) })
		})
		mg.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(14), s.Padding(0, 4, 16, 0)).Children(func() {
			a.checkupList(id, false)
		})
	})
}

// checkupList shows a phone's checkup: a summary line, then each item.
// Compact, items that passed show their name alone.
func (a *app) checkupList(id string, compact bool) {
	ph := a.phoneOf(id)
	run := a.checkupOf(id)
	devMode := mg.NewMemo(func() bool { return a.settings.Get().DeveloperMode })
	mg.Dynamic(func() {
		d, r, dev := ph.Get(), run.Get(), devMode.Get()
		if r.seq == 0 && r.err == nil || !r.have && r.running {
			statusBox(func() {
				spinner()
				statusText(locales.CheckupRunning())
			})
			return
		}
		if !r.have {
			msg := locales.CheckupUnsupported()
			if r.err != nil && !errors.Is(r.err, errNoCheckup) {
				msg = locales.CheckupFailed(errText(r.err))
			}
			statusBox(func() {
				mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amberDot))
				statusText(msg)
			})
			return
		}
		v := r.view
		checks := sortedChecks(v.Checks)
		fix := 0
		for _, ck := range checks {
			if ck.Status == driver.CheckFail {
				fix++
			}
		}
		statusBox(func() {
			switch {
			case r.running:
				spinner()
				statusText(locales.CheckupRunning())
			case r.err != nil:
				mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amberDot))
				statusText(locales.CheckupFailed(errText(r.err)))
			case fix > 0:
				dot(pal.amberDot, still)
				statusText(locales.CheckupToFix(fix)).Style(s.FontWeight(fwSemibold))
			case d.Info.State != driver.StateOnline:
				dot(pal.amberDot, still)
				statusText(locales.CheckupWaitOnline())
			default:
				dot(pal.green, still)
				statusText(locales.CheckupAllGood()).Style(s.FontWeight(fwSemibold))
			}
		})
		if v.System != "" {
			mg.Text(locales.CheckupSystem(v.System)).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.MarginTop(-8))
		}
		mg.Column().Style(s.Gap(2)).Role(mg.RoleList).Label(locales.CheckupFor(d.Info.Name)).Children(func() {
			for i, ck := range checks {
				a.checkItem(d, v, ck, i == len(checks)-1, compact && ck.Status == driver.CheckPass, dev)
			}
		})
		if d.Info.State != driver.StateOnline && fix > 0 {
			mg.Text(locales.CheckupWaitOnline()).Style(secondary)
		}
	})
}

// iphoneWiFiText says what an iPhone's Wi-Fi item found.
func iphoneWiFiText(d gateway.DeviceView, ck driver.Check) string {
	switch {
	case ck.Status == driver.CheckPass && d.Info.Connection == "wifi":
		return locales.CheckConnectionWiFi()
	case ck.Status == driver.CheckPass:
		return locales.CheckWiFiIPhoneSeen()
	case ck.Fix == driver.FixSameNetwork:
		return locales.CheckWiFiIPhoneNotSeen()
	case ck.Fix == driver.FixWiFiSetting:
		return locales.CheckWiFiIPhoneOff()
	case ck.Status == driver.CheckFail:
		return locales.CheckWiFiIPhoneFail()
	default:
		return locales.CheckWiFiIPhoneUnknown()
	}
}

// checkOrder is the order items show in; others follow.
var checkOrder = []string{driver.CheckHost, driver.CheckADB, driver.CheckConnection, driver.CheckAuthorized, driver.CheckCompanion,
	driver.CheckDeveloperMode, driver.CheckDiskImage, driver.CheckHelper,
	driver.CheckInput, driver.CheckScreen, driver.CheckReading, driver.CheckBackground, driver.CheckWiFi, driver.CheckLocalNetwork}

func sortedChecks(in []driver.Check) []driver.Check {
	rank := func(id string) int {
		for i, o := range checkOrder {
			if o == id {
				return i
			}
		}
		return len(checkOrder)
	}
	out := append([]driver.Check(nil), in...)
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i].ID) < rank(out[j].ID) })
	return out
}

// checkItem is one item: its mark, its name, what Automan found and, for one
// that failed or has a limit, what to do. dev shows the driver's words of
// an item that passed too (Settings › Developer mode).
func (a *app) checkItem(d gateway.DeviceView, v gateway.CheckupView, ck driver.Check, last, short, dev bool) {
	words := a.checkWords(d, v, ck)
	pad := float32(10)
	if short {
		words, pad = checkWords{title: words.title}, 6
	}
	row := mg.Row().Style(s.Gap(12), s.Align(s.Start), s.Padding(pad, 2)).Role(mg.RoleListItem).Label(words.title)
	if !last {
		row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line))
	}
	row.Children(func() {
		checkMark(ck.Status)
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			mg.Text(words.title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold))
			if words.text != "" {
				t := mg.Text(words.text).Style(s.FontSize(fsBody), s.LineHeight(1.4))
				if ck.Status == driver.CheckPass || ck.Status == driver.CheckSkip {
					t.Style(s.TextColor(pal.ink2))
				}
			}
			for _, step := range words.steps {
				mg.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
					mg.Text("•").Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
					mg.Text(step).Style(s.FontSize(fsBody), s.LineHeight(1.4), s.Grow(1), s.MinWidth(0))
				})
			}
			if words.path != "" {
				menuPath(words.path, "")
			}
			if words.note != "" {
				mg.Text(words.note).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.LineHeight(1.4))
			}
			if ck.Detail != "" && (ck.Status == driver.CheckFail || dev) && words.detail {
				mg.Text(ck.Detail).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3)).Selectable()
			}
			a.checkAction(d, ck)
		})
	})
}

// checkMark is an item's mark: a check, a cross, a warning or a dash.
func checkMark(st driver.CheckStatus) {
	box := mg.Box().Style(markBox)
	switch st {
	case driver.CheckPass:
		box.Style(s.Background(pal.green)).Label(locales.CheckupPassLabel()).Children(func() {
			mg.Icon(icCheck).Style(s.FontSize(iconMicro), s.TextColor(pal.white))
		})
	case driver.CheckFail:
		box.Style(s.Background(pal.red)).Label(locales.CheckupFailLabel()).Children(func() {
			mg.Icon(icX).Style(s.FontSize(iconMicro), s.TextColor(pal.white))
		})
	case driver.CheckWarn:
		box.Style(s.Background(pal.amberTint), s.BorderWidth(1), s.BorderColor(pal.amberLine)).Label(locales.CheckupWarnLabel()).Children(func() {
			mg.Icon(icAlert).Style(s.FontSize(iconMicro), s.TextColor(pal.amberDot))
		})
	default:
		box.Style(s.BorderWidth(1), s.BorderColor(pal.line2)).Label(locales.CheckupSkipLabel()).Children(func() {
			mg.Icon(icMinus).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3))
		})
	}
}

var markBox = s.Of(s.Size(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.MarginTop(1))

// checkWords is an item in the person's words.
type checkWords struct {
	title string
	text  string   // what Automan found
	steps []string // what to do, in order
	path  string   // where, as a menu path
	note  string
	// detail shows the driver's own words under a failed item, where the
	// client's do not say it all.
	detail bool
}

// checkWords puts an item into words, with the steps of the phone's maker.
func (a *app) checkWords(d gateway.DeviceView, v gateway.CheckupView, ck driver.Check) checkWords {
	if d.Info.Platform == driver.IOS {
		if w, ok := a.iphoneCheckWords(d, ck); ok {
			return w // checkup_iphone.go
		}
	}
	android := d.Info.Platform == driver.Android
	b := brandByID(brandOfFamily(a.familyOf(d.Info.ID, v)))
	w := checkWords{title: checkTitle(ck.ID), detail: true}
	pass := ck.Status == driver.CheckPass
	switch ck.ID {
	case driver.CheckHost:
		if android {
			w.title = locales.CheckADBTitle()
		}
		w.text = hostWords(ck.Fix, ck.Detail)
		if w.text == "" {
			w.text, w.detail = ck.Detail, false
		}
	case driver.CheckADB:
		if pass {
			w.text, w.detail = locales.CheckADBPass(), false
		} else {
			w.text = locales.CheckADBFail()
		}
	case driver.CheckConnection:
		switch {
		case pass && d.Info.Virtual:
			w.text = locales.CheckConnectionVirtual()
		case pass && d.Info.Via == driver.ViaTailscale:
			w.text = locales.CheckConnectionTailscale()
		case pass && d.Info.Connection == "wifi":
			w.text = locales.CheckConnectionWiFi()
		case pass:
			w.text = locales.CheckConnectionUSB()
		case d.Info.Virtual:
			w.text, w.detail = locales.PhoneVirtualNotRunning(), false
		case android:
			w.text = locales.CheckConnectionAndroidFail(d.Info.Name)
			w.steps = []string{locales.CheckConnectionAndroidStepCable(), locales.CheckConnectionAndroidStepDebugging()}
			if port := heldPort(v.Checks); port != "" {
				// Another adb server holds a phone on a cable, which may be
				// this one: that first.
				w.steps = append([]string{locales.CheckConnectionAndroidStepOtherServer(port)}, w.steps...)
			}
			w.path = b.dev()
			w.note = locales.CheckConnectionAndroidNote()
		default:
			w.text = locales.CheckConnectionFail(d.Info.Name)
		}
	case driver.CheckAuthorized:
		switch {
		case pass:
			w.text, w.detail = locales.CheckAuthorizedPass(), false
		case ck.Status == driver.CheckSkip:
			w.text, w.detail = locales.CheckAuthorizedSkip(), false
		case android && ck.Fix == driver.FixAuthorize:
			w.text, w.detail = locales.CheckAuthorizedAndroidFail(), false
			w.note = locales.AddAndroidNoPrompt()
		case ck.Fix == driver.SetupConfirmWiFi || ck.Fix == driver.SetupConfirmNew:
			// Connected over the network, or new, and not yet the person's
			// (wifi.go).
			w.text, w.detail = foundDetail(d), false
		case ck.Fix == driver.SetupPhoneChanged:
			// What answers over the network lacks the phone's mark (wifi.go).
			w.text, w.detail = locales.ChangedDetail(d.Info.Name), false
			w.note = locales.ChangedTrustNote(d.Info.Name)
		case ck.Fix == driver.FixUSBPermission || (android && ck.Fix == "" && runtime.GOOS == "linux"):
			// Android lists a phone as needing setup when the computer may
			// not open its USB device (Linux without udev rules)…
			w.text = locales.CheckUSBPermission()
			w.note = locales.CheckUSBPermissionNote()
		case android:
			// …or, on Windows, when its USB debugging has no driver
			// (FixUSBDriver): the driver says which to install.
			w.text = locales.CheckUSBNotReady()
		default:
			w.text = nonEmpty(ck.Detail, locales.CheckAuthorizedFail())
			w.detail = false
		}
	case driver.CheckCompanion:
		switch ck.Fix {
		case "":
			if pass {
				w.text, w.detail = locales.CheckCompanionPass(), false
			} else {
				w.text = locales.CheckCompanionNone()
			}
		case driver.FixInstallCompanion:
			w.text, w.detail = locales.CheckCompanionMissing(), false
		case driver.FixTurnOnCompanion:
			w.text, w.detail = locales.CheckCompanionOff(), false
			switch b.id {
			case "xiaomi":
				w.note = locales.CheckCompanionOffXiaomi()
			case "oppo":
				w.note = locales.CheckCompanionOffOppo()
			case "vivo":
				w.note = locales.CheckCompanionOffVivo()
			case "huawei", "honor":
				w.note = locales.CheckCompanionOffHuawei()
			default:
				w.note = locales.CheckCompanionOffOther()
			}
		case driver.FixUpdateCompanion:
			w.text, w.detail = locales.CheckCompanionOutdated(), false
		case driver.FixTurnOnCompanionByHand:
			// The phone ignores Automan's change to its accessibility
			// settings (vivo's OriginOS 6): the text says so and the note
			// says where the switch is.
			w.text, w.detail = locales.CheckCompanionManual(), false
			w.note = companionManualWhere(b.id)
		case driver.FixReinstallCompanionByHand:
			// Newer than the bundled build and signed with another key: no
			// button, as nothing Automan does replaces it (checkAction); the
			// text says how the person switches.
			w.text, w.detail = locales.CheckCompanionNewerElsewhere(), false
		}
		if words := a.link.companionWords; words != nil {
			words(d, ck, b, &w)
		}
	case driver.CheckInput:
		switch {
		case pass:
			w.text, w.detail = locales.CheckInputPass(), false
		case ck.Fix == driver.FixInputPermission:
			w.text = locales.CheckInputRefused()
			w.steps, w.path, w.note = inputSteps(b)
		case ck.Fix == driver.FixRestart:
			w.text = locales.CheckInputRefused()
			w.steps = []string{locales.CheckInputRestart()}
		default:
			w.text = locales.CheckInputFail()
		}
	case driver.CheckScreen:
		switch {
		case pass:
			w.text, w.detail = locales.CheckScreenPass(), false
		case ck.Fix == driver.FixVideoEncoder:
			w.text = locales.CheckScreenNoVideo()
		default:
			w.text = locales.CheckScreenFail()
		}
	case driver.CheckBackground:
		switch {
		case pass:
			w.text, w.detail = locales.CheckBackgroundPass(), false
		case ck.Fix == driver.FixUnlockedOnly:
			w.text, w.detail = locales.CheckBackgroundUnlocked(), false
		case ck.Fix == driver.FixNewerAndroid:
			w.text, w.detail = locales.CheckBackgroundOld(d.Info.OSVersion), false
		default:
			w.text = locales.CheckBackgroundFail()
		}
	case driver.CheckWiFi:
		if d.Info.Platform == driver.IOS {
			// From what Automan knows of the phone's Wi-Fi connection
			// (gateway.WiFiCheck).
			w.text, w.detail = iphoneWiFiText(d, ck), true
			if d.Info.WiFi.Connections == driver.WiFiConnectionsTurnedOn && ck.Status != driver.CheckFail {
				w.note = locales.CheckWiFiIPhoneTurnedOn()
			}
			break
		}
		switch {
		case pass && d.Info.Via == driver.ViaTailscale:
			w.text, w.detail = locales.CheckConnectionTailscale(), false
		case pass && d.Info.Connection == "wifi":
			w.text, w.detail = locales.CheckConnectionWiFi(), false
		case pass:
			w.text, w.detail = locales.CheckWiFiPass(), false
		case ck.Fix == driver.FixNewerAndroid:
			w.text, w.detail = locales.CheckWiFiOld(d.Info.OSVersion), false
		default:
			w.text = locales.CheckWiFiFail()
		}
	case driver.CheckLocalNetwork:
		switch {
		case pass:
			w.text, w.detail = locales.CheckLocalNetworkPass(), false
		case ck.Fix == driver.FixLocalNetwork:
			w.text, w.detail = locales.CheckLocalNetworkFail(), false
			w.note = locales.CheckLocalNetworkNote()
		default:
			w.text = locales.CheckLocalNetworkUnknown()
		}
	default:
		w.title = nonEmpty(ck.ID, "?")
		w.text, w.detail = ck.Detail, false
	}
	return w
}

// setupStep is the step a phone that is connected but not online waits
// for, in the words its checkup gives the step (the "authorized" item,
// whose fix is the step): an iPhone's setup steps (setupWords), allowing
// USB debugging, the computer's access to the phone over USB; the
// driver's words for a step the client has none for.
func (a *app) setupStep(d gateway.DeviceView) checkWords {
	for _, ck := range gateway.ConnectionChecks(d.Info) {
		if ck.ID == driver.CheckAuthorized {
			return a.checkWords(d, gateway.CheckupView{DeviceID: d.Info.ID, Platform: d.Info.Platform}, ck)
		}
	}
	return checkWords{text: d.Info.Detail}
}

// hostWords says what the computer lacks for Android phones, by the
// Android driver's HostCheck codes and, for some, its Detail; "" for
// codes of other platforms.
func hostWords(missing, detail string) string {
	switch missing {
	case "adb_other_server":
		if port := otherServerPort(detail); port != "" {
			return locales.CheckHostADBOtherServer(port)
		}
	case "adb":
		return locales.CheckHostNoADB()
	case "adb_server":
		return locales.CheckHostADBServer()
	case "adb_old":
		return locales.CheckHostADBOld()
	case "adb_restarts":
		return locales.CheckHostADBRestarts()
	case "adb_no_network":
		return locales.CheckHostADBNoNetwork()
	case driver.FixLocalNetwork:
		return locales.CheckHostLocalNetwork()
	}
	return ""
}

// otherServerPort is the port of the other program's adb server in the
// Detail of the Android driver's "adb_other_server", which begins
// "Another program's adb server, on port <port>,"; "" when it has none.
func otherServerPort(detail string) string {
	if m := reOtherServerPort.FindStringSubmatch(detail); m != nil {
		return m[1]
	}
	return ""
}

var reOtherServerPort = regexp.MustCompile(`^Another program's adb server, on port (\d+),`)

// heldPort is the port of the other adb server that holds a phone on a
// cable, from a checkup's host item; "" when there is none.
func heldPort(checks []driver.Check) string {
	for _, ck := range checks {
		if ck.ID == driver.CheckHost && ck.Fix == "adb_other_server" {
			return otherServerPort(ck.Detail)
		}
	}
	return ""
}

// familyOf is the maker's system of the phone, from this checkup, or the
// last one that read it.
func (a *app) familyOf(id string, v gateway.CheckupView) string {
	if v.Family != "" || v.System != "" {
		return v.Family
	}
	return a.link.checkups.Peek().family[id]
}

// inputSteps says how to let the computer tap on a maker's phones.
func inputSteps(b brand) (steps []string, path, note string) {
	switch b.id {
	case "xiaomi":
		return []string{locales.CheckInputXiaomi()}, b.dev(), locales.CheckInputXiaomiNote()
	case "oppo":
		return []string{locales.CheckInputOppo()}, b.dev(), ""
	}
	return []string{locales.CheckInputOther()}, b.dev(), locales.CheckInputOtherNote()
}

func checkTitle(id string) string {
	switch id {
	case driver.CheckHost:
		return locales.CheckHostTitle()
	case driver.CheckADB:
		return locales.CheckADBTitle()
	case driver.CheckConnection:
		return locales.CheckConnectionTitle()
	case driver.CheckAuthorized:
		return locales.CheckAuthorizedTitle()
	case driver.CheckCompanion:
		return locales.CheckCompanionTitle()
	case driver.CheckInput:
		return locales.CheckInputTitle()
	case driver.CheckScreen:
		return locales.CheckScreenTitle()
	case driver.CheckBackground:
		return locales.CheckBackgroundTitle()
	case driver.CheckWiFi:
		return locales.CheckWiFiTitle()
	case driver.CheckLocalNetwork:
		return locales.CheckLocalNetworkTitle()
	}
	if t := iphoneCheckTitle(id); t != "" {
		return t
	}
	return id
}

// checkAction is an item's button, where Automan can fix it.
func (a *app) checkAction(d gateway.DeviceView, ck driver.Check) {
	if d.Info.Platform == driver.IOS && a.iphoneCheckAction(d, ck) {
		return // checkup_iphone.go
	}
	switch ck.Fix {
	case driver.FixInstallCompanion, driver.FixTurnOnCompanion, driver.FixUpdateCompanion:
		if buttons := a.link.companionButtons; buttons != nil {
			buttons(d, ck)
		}
	case driver.FixLocalNetwork:
		if runtime.GOOS == "darwin" {
			c := mg.Current()
			itemAction(func() {
				button(locales.PairingOpenLocalNetwork(), btnOpt{small: true}).OnClick(func() { openURL(c, localNetworkSettings, func(error) {}) })
			})
		}
	case "adb_no_network":
		// The computer's adb server cannot reach phones on the network
		// that Automan reaches (hostWords): Restart adb server…, as on an
		// offline phone's page (adbserver.go).
		if ck.ID == driver.CheckHost {
			a.serverRestartButton(d.Info.ID, d.Info.Name, true)
		}
	}
}

// itemAction is the row of an item's buttons, under its words.
func itemAction(fn func()) mg.Element {
	return mg.Row().Style(s.MarginTop(4), s.Gap(10), s.Align(s.Center)).Children(fn)
}

// menuPath draws a menu path as chips joined by arrows: the way through
// Settings, without a screenshot. tap, when set, is the item at its end to
// tap 7 times.
func menuPath(path, tap string) {
	parts := pathParts(path)
	all := parts
	if tap != "" {
		all = append(append([]string(nil), parts...), tap)
	}
	mg.Row().Style(s.Gap(4), s.Wrap(true), s.Align(s.Center)).Role(mg.RoleGroup).Label(strings.Join(all, " › ")).Children(func() {
		for i, part := range all {
			if i > 0 {
				mg.Icon(icChevR).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3))
			}
			if tap != "" && i == len(all)-1 {
				mg.Row().Style(pathChip, s.Background(pal.accentTint), s.BorderWidth(1), s.BorderColor(pal.accent)).Children(func() {
					mg.Text(part).Style(pathText, s.TextColor(pal.accentInk))
					mg.Text(locales.GuideTapTimes()).Style(s.FontSize(fsCaption), s.FontWeight(fwBold), s.TextColor(pal.accentInk))
				})
				continue
			}
			mg.Row().Style(pathChip).Children(func() { mg.Text(part).Style(pathText) })
		}
	})
}

var (
	pathChip = s.Of(s.Gap(5), s.Padding(3, 8), s.Radius(6), s.Align(s.Center), s.Background(pal.bg3))
	pathText = s.Of(s.FontSize(fsSmall), s.FontWeight(fwSemibold))
)

// errText is an error for a status line, without a final period; "" for
// none.
func errText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return locales.CheckupTimeout()
	}
	return strings.TrimSuffix(err.Error(), ".")
}
