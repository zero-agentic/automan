package ui

import (
	"context"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/update"
)

// Automan on the phone (the package is app.automan.companion) is the Android
// app that reads the screen and types for Automan. It ships inside Automan;
// a phone without it, or with an older one, gets an Install card on its
// page. Nothing is installed without the person's click, except that with
// Update automatically on Automan updates an older one by itself while the
// phone is free (update.go). One signed with another key only a reinstall
// replaces, which deletes the app's data on the phone: Automan does that
// only once the person confirmed it (companionDialog). Its accessibility
// service is on only while an agent works on the phone: the phone's apps
// can see it then, and banking apps refuse to sign in next to one.

// companionState is what the client knows of each phone's companion app.
type companionState struct {
	// state is what CompanionState last answered, by phone.
	state *mg.Signal[map[string]driver.CompanionState]
	// installing are the installs under way, by when they began.
	installing *mg.Signal[map[string]time.Time]
	// err is why the last install failed, in the person's words; failure
	// is the driver's own words for it, in English, for the diagnostics of
	// Send Feedback: automan.log's line about it may have scrolled out of
	// the last lines.
	err     *mg.Signal[map[string]string]
	failure map[string]string
	// later are the phones whose card the person put off.
	later *mg.Set[string]
	// confirm is the phone whose reinstall companionDialog asks the person
	// to confirm, and confirmOpen shows the dialog.
	confirm     *mg.Signal[string]
	confirmOpen *mg.Signal[bool]
	// reinstalled: phones whose app Automan reinstalled, which deleted its
	// data on the phone; their card says so until the person closes it.
	// removed: phones whose app Automan removed for a reinstall, its data
	// with it, and the new one then did not install; their card says so
	// until an app is back.
	reinstalled, removed *mg.Set[string]
	// byHand: phones that refused a companion build over USB, which Automan
	// leaves to the person, with the APK to install by hand
	// (companionByHand); kept in update.json, so Automan doesn't try the
	// same build again after a restart.
	byHand *mg.Signal[map[string]update.CompanionByHand]
	// checked is when CompanionState was last read, by phone, for
	// companionTick's 10-minute refresh when no view polls the phone.
	checked map[string]time.Time
	// apk and build are the APK Automan installs and its versionCode (0 when
	// unknown), as Options.CompanionAPK found them, once apkRead.
	apk        *mg.Signal[string]
	build      int
	apkRead    bool
	apkReading bool
}

func newCompanionState(updates *update.Updater) *companionState {
	byHand := map[string]update.CompanionByHand{}
	if updates != nil {
		maps.Copy(byHand, updates.State().CompanionByHand)
	}
	return &companionState{
		state:      mg.NewSignalFunc(map[string]driver.CompanionState{}, maps.Equal),
		installing: mg.NewSignalFunc(map[string]time.Time{}, nil),
		err:        mg.NewSignalFunc(map[string]string{}, nil), failure: map[string]string{},
		later: mg.NewSet[string](), confirm: mg.NewSignal(""), confirmOpen: mg.NewSignal(false),
		reinstalled: mg.NewSet[string](), removed: mg.NewSet[string](),
		byHand: mg.NewSignalFunc(byHand, nil), checked: map[string]time.Time{}, apk: mg.NewSignal(""),
	}
}

// companionByHandDocs is how to install the companion app by hand, in the
// README, and companionByHandDocsZh in its Chinese version.
const (
	companionByHandDocs   = "https://github.com/zero-agentic/automan#install-companion-by-hand"
	companionByHandDocsZh = "https://github.com/zero-agentic/automan/blob/main/README.zh-CN.md#install-companion-by-hand"
)

// refusedOverUSB reports whether an install failed because the phone
// refuses installs over USB, or nobody allowed it on the phone in time:
// Xiaomi's Install via USB, for one, which some phones cannot turn on.
func refusedOverUSB(err error) bool {
	return err != nil && strings.Contains(err.Error(), "INSTALL_FAILED_USER_RESTRICTED")
}

// findCompanionAPK is the APK to show for an install by hand, "" when
// there is none, and its build; it reads the disk, so it runs off the main
// thread.
func (a *app) findCompanionAPK() (string, int) {
	if a.opt.CompanionAPK == nil {
		return "", 0
	}
	p, build, err := a.opt.CompanionAPK()
	if err != nil {
		return "", 0
	}
	return p, build
}

// readCompanionAPK has Automan know which companion APK it has, reading it
// in the background the first time.
func (a *app) readCompanionAPK() {
	st := a.phone.comp
	if st.apkRead || st.apkReading || a.opt.CompanionAPK == nil {
		return
	}
	st.apkReading = true
	a.async.Go(func() {
		p, build := a.findCompanionAPK()
		a.post(func() {
			st.build, st.apkRead, st.apkReading = build, true, false
			st.apk.Set(p)
		})
	})
}

// refusals are the phones that refused a companion build over USB;
// followed.
func (a *app) refusals() map[string]update.CompanionByHand { return a.phone.comp.byHand.Get() }

// refusedUSB reports whether a phone refused the companion build Automan has
// over USB, so Automan leaves it to the person. A newer build gets one try:
// the person may have allowed installs over USB since. Followed.
func (a *app) refusedUSB(id string) bool {
	r, ok := a.refusals()[id]
	return ok && (a.phone.comp.build == 0 || r.Build >= a.phone.comp.build)
}

// noteRefused remembers that a phone refused the companion build over USB,
// in update.json too; seen when the person was there to see it (their own
// Update failed), else the sidebar tells them once.
func (a *app) noteRefused(id, name string, seen bool, apk string, build int) {
	st := a.phone.comp
	if apk != "" {
		st.build, st.apkRead = build, true
		st.apk.Set(apk)
	}
	r := update.CompanionByHand{Phone: name, Build: st.build, Seen: seen}
	if old, ok := mg.Untrack(a.refusals)[id]; ok && old.Build == r.Build && old.Seen {
		r.Seen = true // told before about this build
	}
	a.saveRefusal(id, r)
}

// seenRefusal notes that the person dismissed a phone's sidebar card.
func (a *app) seenRefusal(id string) {
	if r, ok := mg.Untrack(a.refusals)[id]; ok {
		r.Seen = true
		a.saveRefusal(id, r)
	}
}

func (a *app) saveRefusal(id string, r update.CompanionByHand) {
	all := maps.Clone(mg.Untrack(a.refusals))
	all[id] = r
	a.phone.comp.byHand.Set(all)
	if a.opt.Updates != nil {
		a.opt.Updates.Change(func(s *update.State) {
			if s.CompanionByHand == nil {
				s.CompanionByHand = map[string]update.CompanionByHand{}
			}
			s.CompanionByHand[id] = r
		})
	}
}

// forgetRefused drops a phone's refusal: it has a current companion, so
// the next build may install over USB, or the person removed the phone.
func (a *app) forgetRefused(id string) {
	if _, ok := mg.Untrack(a.refusals)[id]; !ok {
		return
	}
	a.phone.comp.byHand.Set(without(a.phone.comp.byHand.Peek(), id))
	if a.opt.Updates != nil {
		a.opt.Updates.Change(func(s *update.State) { delete(s.CompanionByHand, id) })
	}
}

// forgetCompanion drops what the client knows of a removed phone's
// companion app.
func (a *app) forgetCompanion(id string) {
	st := a.phone.comp
	for _, m := range []*mg.Signal[map[string]string]{st.err} {
		if _, ok := m.Peek()[id]; ok {
			m.Set(without(m.Peek(), id))
		}
	}
	if _, ok := st.state.Peek()[id]; ok {
		st.state.Set(without(st.state.Peek(), id))
	}
	if _, ok := st.installing.Peek()[id]; ok {
		st.installing.Set(without(st.installing.Peek(), id))
	}
	delete(st.failure, id)
	delete(st.checked, id)
	st.later.Delete(id)
	st.reinstalled.Delete(id)
	st.removed.Delete(id)
	a.forgetRefused(id)
}

// setCompanionState notes what CompanionState answered for a phone.
func (a *app) setCompanionState(id string, cs driver.CompanionState) {
	st := a.phone.comp
	st.checked[id] = time.Now()
	if st.state.Peek()[id] != cs {
		all := maps.Clone(st.state.Peek())
		all[id] = cs
		st.state.Set(all)
	}
	switch cs {
	case driver.CompanionOn, driver.CompanionOff, driver.CompanionReady, driver.CompanionManual, driver.CompanionManualOn:
		a.forgetRefused(id) // installed by hand, or the phone allows installs over USB now
	}
	switch cs {
	case driver.CompanionMissing, driver.CompanionNoAPK:
	default:
		st.removed.Delete(id) // an app is back, installed by hand say
	}
}

// setCompanionErr notes why a phone's install failed, "" for no reason.
func (a *app) setCompanionErr(id, msg string) {
	st := a.phone.comp
	all := maps.Clone(st.err.Peek())
	if msg == "" {
		delete(all, id)
	} else {
		all[id] = msg
	}
	st.err.Set(all)
}

// companionInstalling reports whether an install runs on a phone;
// followed.
func (a *app) companionInstalling(id string) bool {
	_, ok := a.phone.comp.installing.Get()[id]
	return ok
}

// companionByHand offers a phone that refused an install over USB, or
// whose app Automan removed for a reinstall that then did not install, the
// way to install the app by hand: the APK on this computer, and the
// README's steps.
func (a *app) companionByHand(id string) {
	mg.Show(func() bool { return a.refusedUSB(id) || a.phone.comp.removed.Has(id) }, a.companionByHandLinks)
}

// companionByHandLinks are the links to the APK and to the README's steps.
func (a *app) companionByHandLinks() {
	c := mg.Current()
	a.readCompanionAPK()
	apk := a.phone.comp.apk
	mg.Row().Style(s.Gap(16), s.Wrap(true), s.Align(s.Center)).Children(func() {
		mg.Show(func() bool { return apk.Get() != "" }, func() {
			linkButton(locales.CompanionShowAPK()).Tooltip(func() string { return tildePath(apk.Get()) }).
				OnClick(func() { a.reveal(apk.Peek()) })
		})
		linkButton(locales.CompanionByHandHow()).OnClick(func() { openURL(c, companionByHandLink(), func(error) {}) })
	})
}

// companionByHandLink is the README's steps in the app's language: the
// Chinese README in Chinese, else the English one.
func companionByHandLink() string {
	if _, lang, ok := locales.Catalog.Message(i18n.Locale(), "companionByHandHow"); ok && strings.HasPrefix(lang, "zh") {
		return companionByHandDocsZh
	}
	return companionByHandDocs
}

// companionEvery is how often the client asks again while something shows
// a phone's companion app, as the person may install or turn on the app
// on the phone.
const companionEvery = 30 * time.Second

// followCompanion asks the gateway for a phone's companion state every
// companionEvery while the component making it shows, but while an
// install runs.
func (a *app) followCompanion(dev *mg.Memo[gateway.DeviceView]) {
	ci, ok := a.api.(companionInstaller)
	if !ok {
		return
	}
	id := dev.Peek().Info.ID
	mg.Watch(func() bool { return dev.Get().Features.Companion && !a.companionInstalling(id) }, func(on, _ bool) {
		if !on {
			return
		}
		type read struct {
			cs  driver.CompanionState
			err error
		}
		poll(a, companionEvery, func(ctx context.Context) read {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			cs, err := ci.CompanionState(ctx, id)
			return read{cs, err}
		}, func(r read) {
			if r.err == nil {
				a.setCompanionState(id, r.cs)
			}
		})
	})
}

// companionFor is a phone's companion state as last read, "" while
// unknown; followed.
func (a *app) companionFor(d gateway.DeviceView) driver.CompanionState {
	if _, ok := a.api.(companionInstaller); !ok || !d.Features.Companion {
		return ""
	}
	return a.phone.comp.state.Get()[d.Info.ID]
}

// installCompanion installs or updates the phone's companion app and checks
// that its service comes on. The phone may ask the person to allow the
// install, so it can take a while. One signed with another key stays as it
// is, and the person is asked to reinstall it (askReinstall).
func (a *app) installCompanion(d gateway.DeviceView) { a.setUpCompanion(d, false) }

// replaceCompanion is installCompanion for the reinstall the person
// confirmed (companionDialog): one signed with another key is removed, all
// of its data on the phone with it, and the bundled one installed, once
// the phone took the bundled one over USB (driver.CompanionReplacer).
func (a *app) replaceCompanion(d gateway.DeviceView) { a.setUpCompanion(d, true) }

// setUpCompanion is installCompanion, and with replace replaceCompanion.
func (a *app) setUpCompanion(d gateway.DeviceView, replace bool) {
	ci, ok := a.api.(companionInstaller)
	cr, canReplace := a.api.(companionReplacer)
	st := a.phone.comp
	id, name := d.Info.ID, d.Info.Name
	if _, busy := st.installing.Peek()[id]; !ok || replace && !canReplace || busy {
		return
	}
	all := maps.Clone(st.installing.Peek())
	all[id] = time.Now()
	st.installing.Set(all)
	a.setCompanionErr(id, "")
	delete(st.failure, id)
	// The app Automan removed for a reinstall that did not install had its
	// data deleted then: installing it now completes that reinstall.
	removed := st.removed.PeekHas(id)
	family := a.link.checkups.Peek().family[id]
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
		defer cancel()
		var res driver.CompanionReplace
		var err error
		if replace {
			res, err = cr.ReplaceCompanion(ctx, id)
		} else {
			err = ci.InstallCompanion(ctx, id)
		}
		// Only this wait running out means the install did not finish: a
		// shorter wait inside it (the service's) says so itself.
		timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
		cs, serr := ci.CompanionState(ctx, id)
		byHand, apk, build := refusedOverUSB(err), "", 0
		if byHand {
			apk, build = a.findCompanionAPK()
		}
		a.post(func() {
			st.installing.Set(without(st.installing.Peek(), id))
			if byHand {
				a.noteRefused(id, name, true, apk, build) // the card shows why
			}
			if serr == nil {
				a.setCompanionState(id, cs)
			}
			// A checkup that showed the app missing or off is stale now.
			if _, ok := a.link.checkups.Peek().runs[id]; ok {
				if dv := a.device(id); dv != nil {
					a.runCheckup(*dv)
				}
			}
			// The data went with the old app: the phone's card says so until
			// the person closes it, in place of a toast they might miss.
			reinstalled := res.Replaced || removed && err == nil
			switch {
			case res.Removed:
				st.removed.Add(id)
			case reinstalled:
				st.removed.Delete(id)
				st.reinstalled.Add(id)
			}
			switch {
			case errors.Is(err, driver.ErrNewerElsewhere):
				// Newer than the bundled build and signed with another key:
				// nothing replaces it, and Automan removed nothing. Its card
				// says how the person switches (companionCard), also where
				// the state read before the install was older.
				if serr != nil {
					a.setCompanionState(id, driver.CompanionNewerElsewhere)
				}
			case errors.Is(err, driver.ErrNeedsReplace):
				// Signed with another key: only a reinstall, which deletes
				// the app's data, replaces it, so the person decides. The
				// driver put that in automan.log, as it does for every
				// install.
				a.askReinstall(id)
			case err != nil:
				a.setCompanionErr(id, companionError(err, family, timedOut))
				st.failure[id] = err.Error()
			case !reinstalled && replace && res.From != "":
				// The person confirmed a reinstall, which would have deleted
				// the app's data, and the app took the bundled build in place
				// after all (its certificate showed the bundled key), or had
				// it already: nothing was removed, which the toast says.
				a.toast(locales.CompanionKeptToast(name))
			case !reinstalled:
				a.toast(locales.CompanionOnToast(name))
			}
		})
	})
}

// needsReinstall reports whether a phone's companion app is signed with
// another key than the bundled one, which only a reinstall replaces;
// followed.
func (a *app) needsReinstall(id string) bool {
	return a.phone.comp.state.Get()[id] == driver.CompanionSignedElsewhere
}

// canReinstall reports whether Automan offers to reinstall a phone's
// companion app. Not on a phone that refused an install over USB: the
// new app might not install once the old one is gone, so Automan removes
// nothing there, and the person reinstalls it by hand. Followed.
func (a *app) canReinstall(id string) bool {
	_, ok := a.api.(companionReplacer)
	return ok && !a.refusedUSB(id)
}

// askReinstall asks the person to confirm the reinstall of a phone's
// companion app (companionDialog), where Automan offers it.
func (a *app) askReinstall(id string) {
	if mg.Untrack(func() bool { return a.canReinstall(id) }) {
		a.phone.comp.confirm.Set(id)
		a.phone.comp.confirmOpen.Set(true)
	}
}

// companionDialog asks the person to confirm a reinstall of the companion
// app, which deletes its data on the phone.
func (a *app) companionDialog() {
	st := a.phone.comp
	mg.Watch(func() bool {
		id := st.confirm.Get()
		return id != "" && a.deviceOf(id) == nil
	}, func(gone, _ bool) {
		if gone {
			st.confirmOpen.Set(false) // the phone went meanwhile
		}
	})
	mg.AlertDialog(st.confirmOpen, func() string { return locales.CompanionReinstallConfirmTitle(a.phoneName(st.confirm.Get())) },
		locales.CompanionReinstallConfirmMessage(),
		mg.AlertButton{Label: locales.CompanionReinstallCancel()},
		mg.AlertButton{Label: locales.CompanionReinstall(), Destructive: true, OnClick: func() {
			if d := a.device(st.confirm.Peek()); d != nil {
				a.replaceCompanion(*d)
			}
		}})
}

// companionError says why installing the companion app failed and what to
// do, in the steps of the phone's maker (family, as its checkup read it;
// "" when unknown). timedOut: the install's own wait ran out, while the
// phone may have been asking the person to allow it.
func companionError(err error, family string, timedOut bool) string {
	msg := err.Error()
	var start *driver.CompanionStartError
	switch {
	case timedOut:
		return locales.CompanionErrTimeout()
	case strings.Contains(msg, "INSTALL_FAILED_USER_RESTRICTED") && family == "xiaomi":
		return locales.CompanionErrRestrictedXiaomi()
	case strings.Contains(msg, "INSTALL_FAILED_USER_RESTRICTED"):
		return locales.CompanionErrRestricted()
	case strings.Contains(msg, "INSTALL_FAILED_ABORTED"):
		return locales.CompanionErrDeclined()
	// Turning the app's service on writes a secure setting, which Xiaomi
	// phones refuse without USB debugging (Security settings) and ColorOS
	// with permission monitoring on.
	case strings.Contains(msg, "WRITE_SECURE_SETTINGS") && family == "xiaomi":
		return locales.CompanionErrSettingsXiaomi()
	case strings.Contains(msg, "WRITE_SECURE_SETTINGS") && family == "oppo":
		return locales.CompanionErrSettingsOppo()
	case strings.Contains(msg, "WRITE_SECURE_SETTINGS"):
		return locales.CompanionErrSettings(msg)
	case strings.Contains(msg, "INSTALL_FAILED_VERIFICATION_FAILURE") || strings.Contains(msg, "Play Protect"):
		return locales.CompanionErrPlayProtect()
	case strings.Contains(msg, "INSTALL_FAILED_INSUFFICIENT_STORAGE"):
		return locales.CompanionErrStorage()
	case errors.Is(err, driver.ErrOffline):
		return locales.CompanionErrOffline()
	// The app is installed, and its service did not come on.
	case errors.As(err, &start) && start.Reason == driver.CompanionStartUIAutomation:
		return locales.CompanionErrUIAutomation()
	case errors.As(err, &start) && start.Reason == driver.CompanionStartNotUnlocked:
		return locales.CompanionErrNotUnlocked()
	// The phone took the change to its accessibility settings and kept
	// nothing of it (vivo's OriginOS 6): only the person can turn it on.
	case errors.As(err, &start) && start.Reason == driver.CompanionStartSettingIgnored:
		return locales.CompanionErrSettingIgnored()
	case errors.As(err, &start):
		return locales.CompanionErrNoAnswer(start.Detail)
	}
	return locales.CompanionErrOther(msg)
}

// companionCardOf is what the companion card on a phone's page says.
type companionCardOf struct {
	title, body, action, actionLabel string
	// extra are lines after the body, one a line.
	extra string
	// reinstall: the action asks to reinstall; showErr: the last
	// install's error shows; busy: an install runs (auto: Automan updates
	// the app by itself, without the phone asking anything).
	reinstall, showErr, busy, auto bool
	none                           bool
}

// companionCardFor says what the companion card of phone d says; followed.
func (a *app) companionCardFor(d gateway.DeviceView) companionCardOf {
	st := a.phone.comp
	id := d.Info.ID
	cs := a.companionFor(d)
	auto := a.companionUpdating(id)
	busy := a.companionInstalling(id) || auto
	if st.later.Has(id) && !busy {
		return companionCardOf{none: true}
	}
	x := companionCardOf{showErr: true, busy: busy, auto: auto}
	switch cs {
	case driver.CompanionMissing:
		x.title, x.action = locales.CompanionInstallTitle(), locales.CompanionInstall()
		x.actionLabel = locales.CompanionInstallLabel(d.Info.Name)
		x.body = locales.CompanionInstallBody(d.Info.Name)
		if st.removed.Has(id) {
			// Automan removed it for a reinstall, and the new one did not
			// install: the error below says why.
			x.title, x.body = locales.CompanionRemovedTitle(), locales.CompanionRemovedBody()
		}
	case driver.CompanionOutdated:
		x.title, x.action = locales.CompanionUpdateTitle(), locales.CompanionUpdate()
		x.actionLabel = locales.CompanionUpdateLabel(d.Info.Name)
		x.body = locales.CompanionUpdateBody()
		x.extra = a.companionAutoLine(id)
	case driver.CompanionSignedElsewhere:
		// Signed with another key: only a reinstall, which deletes the
		// app's data, replaces it, once the person confirms it.
		x.title, x.body = locales.CompanionReinstallTitle(), locales.CompanionSignedElsewhereBody()
		x.extra = locales.CompanionReinstallDeletes()
		if a.canReinstall(id) {
			x.reinstall, x.action, x.actionLabel = true, locales.CompanionReinstall(), locales.CompanionReinstallLabel(d.Info.Name)
		} else if a.refusedUSB(id) {
			// Its error would say to try again, which Automan does not
			// offer here: this says what to do instead.
			x.extra, x.showErr = x.extra+"\n"+locales.CompanionReinstallRefusedUSB(), false
		}
	case driver.CompanionNewerElsewhere:
		// Signed with another key and newer than the bundled build: Android
		// refuses an older build before any other check, so not even a
		// reinstall can show that the phone takes Automan's, and Automan
		// removes nothing. The body says how the person switches; an
		// Install that ended here would only say the same again.
		x.title, x.body, x.showErr = locales.CompanionNewerElsewhereTitle(), locales.CompanionNewerElsewhereBody(), false
	case driver.CompanionOff:
		x.title, x.action = locales.CompanionTurnOnTitle(), locales.CompanionTurnOn()
		x.actionLabel = locales.CompanionTurnOnLabel(d.Info.Name)
		x.body = locales.CompanionTurnOnBody()
	case driver.CompanionManual:
		// No Turn on: the phone ignores Automan's change, so only the person
		// can, on the phone. The body says why, which the error of an
		// Install that ended here would say again.
		x.title, x.body = locales.CompanionManualTitle(), locales.CompanionManualBody()
		x.extra, x.showErr = companionManualWhere(a.link.checkups.Get().family[id]), false
	default:
		if !busy {
			return companionCardOf{none: true} // on, ready, unknown, or no app to install
		}
		x.title = locales.CompanionInstallingTitle()
	}
	if auto {
		x.title = locales.CompanionUpdatingTitle()
	}
	return x
}

// companionCard offers to install, update, reinstall or turn on the
// companion app on a phone's panel.
func (a *app) companionCard(dev *mg.Memo[gateway.DeviceView]) {
	st := a.phone.comp
	id := dev.Peek().Info.ID
	a.followCompanion(dev)
	mg.Show(func() bool { return st.reinstalled.Has(id) && !a.companionInstalling(id) }, func() {
		a.companionReinstalledCard(id)
	})
	mg.DynamicOn(func() companionCardOf { return a.companionCardFor(dev.Get()) }, func(x companionCardOf) {
		if x.none {
			return
		}
		phoneCard(icAndroid, x.title, func() {
			switch {
			case x.auto:
				mg.ProgressBar(-1).Style(s.Width(s.Fill)).Label(locales.CompanionUpdatingLabel())
				mg.Text(locales.CompanionUpdatingHint()).Style(secondary)
				return
			case x.busy:
				mg.ProgressBar(-1).Style(s.Width(s.Fill)).Label(locales.CompanionInstalling())
				mg.Text(func() string { return a.allowHint(id) }).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold))
				a.stillWaiting(id)
				return
			}
			if x.body != "" {
				mg.Text(x.body).Style(secondary, s.LineHeight(1.4))
			}
			if x.extra != "" {
				for _, line := range strings.Split(x.extra, "\n") {
					mg.Text(line).Style(secondary, s.LineHeight(1.4))
				}
			}
			if x.showErr {
				redText(func() string { return st.err.Get()[id] })
			}
			a.companionByHand(id)
			mg.Row().Style(s.Gap(12), s.Align(s.Center), s.MarginTop(4)).Children(func() {
				if x.action != "" {
					button(x.action, btnOpt{kind: btnPrimary}).Label(x.actionLabel).OnClick(func() {
						if x.reinstall {
							a.askReinstall(id)
						} else {
							a.installCompanion(dev.Peek())
						}
					})
				}
				quietButton(locales.CompanionNotNow()).OnClick(func() { st.later.Add(id) })
			})
			if x.action != "" {
				mg.Text(func() string { return a.allowHint(id) }).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
			}
		}).Label(locales.CompanionCardLabel(dev.Peek().Info.Name))
	})
}

// stillWaiting says, once an install has taken 20 seconds, that Automan
// still waits for the phone.
func (a *app) stillWaiting(id string) {
	c := mg.Current()
	late := mg.NewSignal(false)
	if at, ok := a.phone.comp.installing.Peek()[id]; ok {
		if d := 20*time.Second - time.Since(at); d > 0 {
			mg.OnCleanup(c.After(d, func() { late.Set(true) }))
		} else {
			late = mg.NewSignal(true)
		}
	}
	mg.Show(late.Get, func() { mg.Text(locales.CompanionStillWaiting()).Style(secondary) })
}

// companionReinstalledCard says that Automan reinstalled the app on a
// phone, which deleted its data there, until the person closes it.
func (a *app) companionReinstalledCard(id string) {
	phoneCard(icAndroid, locales.CompanionReplacedTitle(), func() {
		mg.Text(locales.CompanionReplacedBody()).Style(secondary, s.LineHeight(1.4)).Role(mg.RoleStatus)
		mg.Row().Style(s.MarginTop(4)).Children(func() {
			button(locales.CompanionReplacedDismiss(), btnOpt{}).OnClick(func() { a.phone.comp.reinstalled.Delete(id) })
		})
	})
}

// companionWords adds to a checkup's item about the companion app what
// the client knows of the phone's app (checkup.go's linkState hook).
func (a *app) companionWords(d gateway.DeviceView, ck driver.Check, b brand, w *checkWords) {
	st := a.phone.comp
	id := d.Info.ID
	pass := ck.Status == driver.CheckPass
	// keep: an install's error does not replace the note, which says more.
	keep := false
	switch ck.Fix {
	case "":
		if pass && st.state.Get()[id] == driver.CompanionManualOn {
			// On a phone where only the person can turn it on, what they
			// turned on stays on (issue #94).
			w.text = locales.CheckCompanionManualOn()
		}
	case driver.FixUpdateCompanion:
		if a.needsReinstall(id) {
			// Signed with another key: only a reinstall replaces it.
			w.text = locales.CheckCompanionSignedElsewhere()
			w.note = locales.CompanionReinstallDeletes()
			if !a.canReinstall(id) && a.refusedUSB(id) {
				// The error of the refused install would say to try
				// again, which Automan does not offer here.
				w.note, keep = locales.CompanionReinstallRefusedUSB(), true
			}
		}
	case driver.FixTurnOnCompanionByHand, driver.FixReinstallCompanionByHand:
		// The note or the text says what to do, which an install's error
		// would only say again.
		keep = true
	}
	if msg := st.err.Get()[id]; msg != "" && !pass && !keep {
		w.note = msg
	}
}

// companionButtons are a checkup item's buttons for the companion app:
// Install, Turn on, Update or Reinstall, the hint to allow it on the
// phone while it installs, and the way to install it by hand.
func (a *app) companionButtons(d gateway.DeviceView, ck driver.Check) {
	id := d.Info.ID
	// reinstall: signed with another key, which only a reinstall the
	// person confirms replaces (companionDialog).
	reinstall := ck.Fix == driver.FixUpdateCompanion && mg.Untrack(func() bool { return a.needsReinstall(id) })
	label := locales.CompanionInstall()
	switch {
	case ck.Fix == driver.FixTurnOnCompanion:
		label = locales.CompanionTurnOn()
	case reinstall:
		label = locales.CompanionReinstall()
	case ck.Fix == driver.FixUpdateCompanion:
		label = locales.CompanionUpdate()
	}
	busy := func() bool { return a.companionInstalling(id) }
	mg.Show(busy, func() {
		itemAction(func() {
			spinner()
			mg.Text(func() string { return a.allowHint(id) }).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0))
		})
	}, func() {
		mg.Show(func() bool { return !reinstall || a.canReinstall(id) }, func() {
			itemAction(func() {
				button(label, btnOpt{small: true, kind: btnPrimary}).OnClick(func() {
					if reinstall {
						a.askReinstall(id)
					} else {
						a.installCompanion(d)
					}
				})
			})
		})
		a.companionByHand(id)
	})
}

// allowHint says what to do on the phone while Automan installs its app:
// Xiaomi's phones ask for each install and give up after 10 seconds;
// followed.
func (a *app) allowHint(id string) string {
	switch a.link.checkups.Get().family[id] {
	case "xiaomi":
		return locales.CompanionAllowHintXiaomi()
	case "oppo":
		return locales.CompanionAllowHintOppo()
	}
	return locales.CompanionAllowHint()
}

// companionLine is a phone's companion app in Settings › Phones.
func companionLine(cs driver.CompanionState) string {
	switch cs {
	case driver.CompanionOn:
		return locales.CompanionLineOn()
	case driver.CompanionReady:
		return locales.CompanionLineReady()
	case driver.CompanionOff:
		return locales.CompanionLineOff()
	case driver.CompanionManual:
		return locales.CompanionLineManual()
	case driver.CompanionManualOn:
		// The person turned it on, and Automan leaves it on (issue #94).
		return locales.CompanionLineManualOn()
	case driver.CompanionMissing:
		return locales.CompanionLineMissing()
	case driver.CompanionOutdated:
		return locales.CompanionLineOutdated()
	case driver.CompanionSignedElsewhere:
		return locales.CompanionLineSignedElsewhere()
	case driver.CompanionNewerElsewhere:
		return locales.CompanionLineNewerElsewhere()
	case driver.CompanionNoAPK:
		return locales.CompanionLineNoAPK()
	}
	return ""
}
