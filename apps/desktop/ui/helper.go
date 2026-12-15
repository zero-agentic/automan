package ui

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Installing the Automan helper (WebDriverAgent) on an iPhone from the
// window, on a Mac with Xcode: the same install as automanctl helper
// install, through the gateway (helperInstaller). Add phone's older
// iPhones, the checkup, and the Phone screen when the helper is missing
// or its signature runs out offer it; where Automan cannot install it (not a
// Mac, no Xcode), they keep their link to how to install it by hand.

// helperTimeout is how long an install from the window may take: Xcode
// builds for a minute or two, and may wait for the phone to be unlocked
// and for its passcode.
const helperTimeout = 20 * time.Minute

// helperRun is an install from the window on a phone: the one under way,
// or how the last one ended when it did not work. "" is a phone Add phone
// found no entry for, which Xcode finds by itself. The zero helperRun is
// none.
type helperRun struct {
	running bool
	step    driver.HelperStep
	name    string // the phone's name in the messages
	// lite is the app being installed being the lite build, which needs
	// LocalDevVPN on the phone (driver.HelperLite).
	lite bool
	// After a failure: why, in the person's words; Xcode's or the
	// driver's own words, in small print; the install's log.
	err, detail, log string
	// teams are the teams this Mac can sign for, when it can for several
	// and the person picks one.
	teams []driver.HelperTeam
	// n tells this install from the one before on the phone, and cancel
	// stops it.
	n      int
	cancel context.CancelFunc
}

// helperOpt says how helperInstall shows.
type helperOpt struct {
	again  bool   // Install again: the helper's signature runs out or ran out
	small  bool   // small buttons, as in the checkup's items
	center bool   // centered, as on the Phone screen
	note   bool   // the note on what the install does, under the button
	done   func() // after the helper is installed
	// fit: on a page that does not scroll, the teams to choose from scroll
	// in the room it leaves them, with Cancel under them.
	fit bool
}

// helperEvery is how often what offers the helper's install asks whether
// this computer can install it: Xcode may turn up meanwhile.
const helperEvery = 2 * time.Second

func readCanHelper(api gateway.API) bool {
	hi, ok := api.(helperInstaller)
	return ok && hi.CanInstallHelper()
}

// canInstallHelper reports whether Automan can install the iPhone helper
// from the window, on a Mac with Xcode, as last asked; followed where it
// is read in a binding.
func (a *app) canInstallHelper() bool { return a.link.canHelper.Get() }

// followCanInstallHelper asks every helperEvery, while the component making
// it shows, whether Automan can install the helper from the window.
func (a *app) followCanInstallHelper() {
	hi, ok := a.api.(helperInstaller)
	if !ok {
		return
	}
	poll(a, helperEvery, func(context.Context) bool { return hi.CanInstallHelper() }, a.link.canHelper.Set)
}

// helperRunOf follows the install on the phone id.
func (a *app) helperRunOf(id string) *mg.Memo[helperRun] {
	return mg.NewMemoFunc(func() helperRun { return a.link.helpers.Get()[id] }, func(x, y helperRun) bool {
		x.cancel, y.cancel = nil, nil
		return reflect.DeepEqual(x, y)
	})
}

// helperRunning reports whether Automan installs the helper on the phone
// id; followed where it is read in a binding.
func (a *app) helperRunning(id string) bool { return a.link.helpers.Get()[id].running }

// helperBusy reports whether Automan installs the helper on any phone:
// Xcode installs on one at a time.
func (a *app) helperBusy() bool {
	for _, r := range a.link.helpers.Get() {
		if r.running {
			return true
		}
	}
	return false
}

// setHelperRun keeps the install on a phone; the zero helperRun drops it.
func (a *app) setHelperRun(id string, r helperRun) {
	runs := maps.Clone(a.link.helpers.Peek())
	if r.n == 0 {
		delete(runs, id)
	} else {
		runs[id] = r
	}
	a.link.helpers.Set(runs)
}

// dropHelperRun forgets how the last install on a phone ended, or the
// teams it offered.
func (a *app) dropHelperRun(id string) { a.setHelperRun(id, helperRun{}) }

// startHelperInstall installs the helper on the phone id, named name in
// the messages, signed with team ("" lets Automan choose), in the
// background; done runs once it is installed.
func (a *app) startHelperInstall(id, name, team string, done func()) {
	hi, ok := a.api.(helperInstaller)
	if !ok || a.link.helpers.Peek()[id].running {
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, helperTimeout)
	n := a.link.helpers.Peek()[id].n + 1
	a.setHelperRun(id, helperRun{running: true, step: driver.HelperPreparing, name: name, n: n, cancel: cancel})
	// mine changes the install as it stands, unless another took its place.
	mine := func(fn func(r *helperRun)) {
		r, ok := a.link.helpers.Peek()[id]
		if ok && r.n == n {
			fn(&r)
			a.setHelperRun(id, r)
		}
	}
	a.async.Go(func() {
		defer cancel()
		err := hi.InstallHelper(ctx, id, team, func(st driver.HelperStep) {
			a.post(func() {
				mine(func(r *helperRun) {
					if st == driver.HelperLite {
						r.lite = true // news, not a step: the step before it goes on
						return
					}
					r.step = st
				})
			})
		})
		stopped := errors.Is(err, context.Canceled)
		a.post(func() {
			mine(func(r *helperRun) {
				r.running, r.cancel = false, nil
				switch {
				case err == nil:
					lite := r.lite
					*r = helperRun{}
					a.toast(locales.HelperInstalledToast(name))
					if lite {
						a.link.liteName = name
						a.link.liteOpen.Set(true)
					}
					if done != nil {
						done()
					}
				case stopped:
					*r = helperRun{}
				default:
					var teams *driver.HelperTeamsError
					if errors.As(err, &teams) && len(teams.Teams) > 0 {
						r.teams = teams.Teams
						return
					}
					r.err, r.detail, r.log = helperErrorWords(err, name)
				}
			})
		})
	})
}

// helperErrorWords says why installing the helper on the phone named name
// failed and what to do, with the details in English and the install's
// log, when there is one.
func helperErrorWords(err error, name string) (text, detail, log string) {
	var hie *driver.HelperInstallError
	if errors.Is(err, gateway.ErrPhoneInUse) {
		return locales.HelperErrInUse(name), "", ""
	}
	if !errors.As(err, &hie) {
		return locales.HelperErrOther(name), err.Error(), ""
	}
	if hie.Err != nil {
		// Without Hint, which says what to do on the command line.
		detail = hie.Err.Error()
	}
	switch hie.Fix {
	case driver.HelperFixXcode:
		text = locales.HelperErrXcode()
	case driver.HelperFixPhone:
		text = locales.HelperErrPhone(name)
	case driver.HelperFixDeveloperMode:
		text = locales.HelperErrDeveloperMode(name)
	case driver.HelperFixAppleID:
		text = locales.HelperErrAppleID()
	case driver.HelperFixOtherTeam:
		text = locales.HelperErrOtherTeam(name)
	case driver.HelperFixSigning:
		text = locales.HelperErrSigning(name)
	case driver.HelperFixTrust:
		text = locales.HelperErrTrust(name)
	case driver.HelperFixPasscode:
		text = locales.HelperErrPasscode(name)
	case driver.HelperFixUnlock:
		text = locales.HelperErrUnlock(name)
	case driver.HelperFixDownload:
		text = locales.HelperErrDownload()
	default:
		text = locales.HelperErrOther(name)
	}
	return text, detail, hie.Log
}

// helperStepWords says what the install is doing, and whether it waits
// for the person.
func helperStepWords(step driver.HelperStep, name string) (text string, waits bool) {
	switch step {
	case driver.HelperBuilding:
		return locales.HelperStepBuilding(), false
	case driver.HelperInstalling:
		return locales.HelperStepInstalling(name), false
	case driver.HelperUnlock:
		return locales.HelperStepUnlock(name), true
	}
	return locales.HelperStepPreparing(), false
}

// helperTeamLabel is a team's button: its name and ID, or the ID alone.
func helperTeamLabel(t driver.HelperTeam) string {
	if t.Name == "" {
		return t.ID
	}
	return locales.HelperTeam(t.Name, t.ID)
}

// helperTeamsBar is the width of the scroll bar beside teams that scroll
// (helperOpt.fit), and of the padding at either end of their list, which
// keeps the bar off the ends of their buttons and the buttons centered.
const helperTeamsBar = sp2

// helperInstall is the button that installs the helper on the phone id
// (name in the messages), or the install under way with its step, the
// teams to choose from, and why the last install failed. Where Automan
// cannot install it from the window, byHand says how to install it by
// hand (nil for nothing); it follows Xcode turning up or going.
func (a *app) helperInstall(id, name string, o helperOpt, byHand func()) {
	a.followCanInstallHelper()
	run := a.helperRunOf(id)
	shown := func() bool { return a.canInstallHelper() || run.Get().running }
	if byHand == nil {
		byHand = func() {}
	}
	mg.Show(shown, func() { a.helperInstallFor(id, name, o, run) }, byHand)
}

var (
	helperWordsLeft   = s.Of(s.LineHeight(1.4))
	helperWordsCenter = s.Of(s.LineHeight(1.4), s.TextAlign(s.Center))
)

// helperInstallFor is helperInstall where Automan can install the helper.
func (a *app) helperInstallFor(id, name string, o helperOpt, run *mg.Memo[helperRun]) {
	align, words := s.Start, helperWordsLeft
	if o.center {
		align, words = s.Center, helperWordsCenter
	}
	col := mg.Column().Style(s.Gap(8), s.Align(align), s.Width(s.Fill))
	if o.fit {
		// Lower than the teams take where the page has less room: their
		// list gives it up.
		col.Style(s.MinHeight(0))
	}
	col.Children(func() {
		mg.Dynamic(func() {
			r := run.Get()
			switch {
			case r.running:
				text, waits := helperStepWords(r.step, name)
				mg.ProgressBar(-1).Style(s.Width(s.Fill)).Label(text)
				t := mg.Text(text).Style(words).Role(mg.RoleStatus)
				if waits {
					t.Style(s.FontSize(fsBody), s.FontWeight(fwSemibold))
				} else {
					t.Style(s.FontSize(fsSmall), s.TextColor(pal.ink2))
				}
				if r.cancel != nil {
					quietButton(locales.HelperCancel()).OnClick(r.cancel)
				}
			case len(r.teams) > 0:
				mg.Text(locales.HelperChooseTeam()).Style(words, s.FontSize(fsSmall))
				teams := func() mg.Element {
					return mg.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(align), s.Width(s.Fill)).Children(func() {
						for _, t := range r.teams {
							// No wider than the page: a name wider is cut.
							b := button(helperTeamLabel(t), btnOpt{small: o.small, shrink: true}).
								OnClick(func() { a.startHelperInstall(id, name, t.ID, o.done) })
							if o.fit {
								// The list they scroll in clips what is around them.
								ringInside(b)
							}
						}
					})
				}
				if o.fit {
					// More teams than the page has room for scroll, and
					// Cancel stays in view under them. The list reaches past
					// the page's sides, for its bar.
					mg.ScrollView().Style(s.AlignSelf(s.Stretch), s.MinHeight(0), s.Margin(0, -helperTeamsBar)).KeepScrollbars(true).
						ScrollbarStyle(mg.ScrollbarStyle{TrackWidth: helperTeamsBar}).Children(func() {
						teams().Style(s.Padding(0, helperTeamsBar))
					})
				} else {
					teams()
				}
				quietButton(locales.HelperCancel()).OnClick(func() { a.dropHelperRun(id) })
			default:
				if r.err != "" {
					mg.Text(r.err).Style(words, s.FontSize(fsSmall), s.TextColor(pal.red)).Role(mg.RoleStatus)
					if r.detail != "" {
						mg.Text(clipDetail(r.detail)).Style(words, s.FontSize(fsCaption), s.TextColor(pal.ink3))
					}
				}
				mg.Row().Style(s.Gap(14), s.Wrap(true), s.Align(s.Center), s.Justify(align)).Children(func() {
					label := locales.HelperInstall()
					if o.again {
						label = locales.HelperInstallAgain()
					}
					kind := btnPrimary
					if o.small {
						kind = btnDefault
					}
					button(label, btnOpt{kind: kind, small: o.small}).Disabled(a.helperBusy).
						OnClick(func() { a.startHelperInstall(id, name, "", o.done) })
					if r.log != "" {
						log := r.log
						linkButton(locales.HelperShowLog()).Tooltip(tildePath(log)).OnClick(func() { a.reveal(log) })
					}
				})
				if o.note {
					mg.Text(locales.HelperInstallNote()).Style(words, s.FontSize(fsCaption), s.TextColor(pal.ink3))
				}
			}
		})
	})
}

// helperInstallingPage is the Phone screen's middle while Automan installs
// the helper on the phone: the phone is let go of meanwhile, and looked
// for again after.
func (a *app) helperInstallingPage(d gateway.DeviceView) {
	mg.Column().Style(s.Align(s.Center), s.Gap(sp2), s.Width(420), s.MaxWidth(420)).Children(func() {
		mg.Icon(icIphone).Style(s.FontSize(iconHero), s.TextColor(pal.ink2))
		stateTitle(locales.CheckHelperTitle())
		a.helperInstall(d.Info.ID, d.Info.Name, helperOpt{center: true}, nil)
	})
}

// LocalDevVPN, which Automan's lite iPhone app needs on the phone, and the
// addresses to give it there: as internal/driver/ios says them on the
// command line (LocalDevVPNStore and the rest) and Automan on the iPhone
// shows them (apps/ios/app/App/LocalDevVPN.swift).
const (
	localDevVPNStore    = "https://apps.apple.com/app/localdevvpn/id6755608044"
	localDevVPNTunnelIP = "10.7.0.2/30"
	localDevVPNDeviceIP = "10.7.0.1/32"
)

// liteDialog says what to do on the phone after Automan installed its lite
// app there (driver.HelperLite): install LocalDevVPN from the App Store,
// give it Automan's addresses and connect it. Automan on this computer needs
// none of it; Automan on the iPhone needs it to run tasks by itself.
func (a *app) liteDialog() {
	open := a.link.liteOpen
	sheet(open, func() {
		c := mg.Current()
		name := a.link.liteName
		title := locales.HelperLiteTitle(name)
		mg.Column().Style(s.Width(500), s.Gap(14)).Label(title).Children(func() {
			mg.Text(title).Style(titleText).Role(mg.RoleHeading)
			mg.Text(locales.HelperLiteIntro(name)).Style(secondary, s.LineHeight(1.4))
			mg.Column().Style(s.Gap(8)).Children(func() {
				for i, step := range []string{
					locales.HelperLiteStepInstall(),
					locales.HelperLiteStepAddresses(localDevVPNTunnelIP, localDevVPNDeviceIP),
					locales.HelperLiteStepConnect(),
				} {
					mg.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
						mg.Text(strconv.Itoa(i+1)+".").Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink3))
						mg.Text(step).Style(s.FontSize(fsSmall), s.LineHeight(1.4), s.Grow(1), s.MinWidth(0)).Selectable()
					})
				}
			})
			mg.Row().Style(s.Gap(14), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				linkButton(locales.HelperLiteStore()).Tooltip(localDevVPNStore).OnClick(func() { openURL(c, localDevVPNStore, func(error) {}) })
				button(locales.HelperLiteDone(), btnOpt{kind: btnPrimary}).OnClick(func() { open.Set(false) })
			})
		})
	})
}

// clipDetail keeps the first 400 characters of Xcode's words: the log
// has the rest.
func clipDetail(s string) string {
	if r := []rune(s); len(r) > 400 {
		return string(r[:400]) + "…"
	}
	return s
}
