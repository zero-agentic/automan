package ui

import (
	"context"
	"errors"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/update"
)

// companionUpdater updates a phone's companion app without asking
// (Gateway.UpdateCompanion).
type companionUpdater interface {
	UpdateCompanion(ctx context.Context, deviceID string) (driver.CompanionUpdate, error)
}

// compAuto is the automatic companion update of one phone.
type compAuto struct {
	running  bool
	needsYou bool      // the phone would ask its owner: the card's Update button
	failedAt time.Time // the last failure; tried again hours later
}

// companionByHandCards tell the person, once for each companion build,
// that a phone refused Automan's automatic update over USB, and how to
// install the build by hand.
func (a *app) companionByHandCards() {
	ids := mg.NewMemoFunc(func() []string {
		var out []string
		for id, r := range a.refusals() {
			if !r.Seen && a.refusedUSB(id) {
				out = append(out, id)
			}
		}
		slices.Sort(out)
		return out
	}, slices.Equal)
	mg.For(ids, func(id string) string { return id }, func(id string) {
		title := locales.UpdateCompanionByHandTitle()
		sideCard(title, func() {
			mg.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				mg.Icon(icAndroid).Style(s.FontSize(iconBody), s.TextColor(pal.accentInk))
				mg.Text(title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0))
				mg.ButtonBase().Label(locales.UpdateCompanionByHandDismissLabel()).Tooltip(locales.UpdateNewsDismiss()).Style(cardX).
					OnClick(func() { a.seenRefusal(id) }).Children(func() { mg.Icon(icX).Style(s.FontSize(iconMicro)) })
			})
			mg.Text(func() string {
				return locales.UpdateCompanionByHandCard(a.refusals()[id].Phone)
			}).Style(secondary)
			a.companionByHandLinks()
		})
	})
}

// --- the companion app ---

// companionTick updates the companion app on Android phones that have an
// older one and are free: no task, request or person at them, and none
// for a while, so the driver's own use of the app has ended.
func (a *app) companionTick(now time.Time) {
	cu, ok := a.api.(companionUpdater)
	if !ok {
		return
	}
	if a.upd.comp == nil {
		a.upd.comp = map[string]*compAuto{}
	}
	comp := a.phone.comp
	for _, d := range a.devices.Peek() {
		id := d.Info.ID
		if !d.Features.Companion || d.Status == gateway.DeviceOffline || d.Info.State != driver.StateOnline {
			continue
		}
		ca := a.upd.comp[id]
		if ca == nil {
			ca = &compAuto{}
			a.upd.comp[id] = ca
		}
		if ca.running || ca.needsYou || now.Sub(ca.failedAt) < 6*time.Hour || !comp.installing.Peek()[id].IsZero() {
			continue
		}
		if time.Since(comp.checked[id]) > 10*time.Minute {
			a.checkCompanionOnce(id) // asks in the background; a later tick acts on it
			continue
		}
		// A phone that refused this build over USB would refuse again, or
		// ask on its screen with nobody there: it waits for the person, for
		// a version they installed by hand (setCompanionState), or for a
		// newer build, which gets one try.
		if _, ok := comp.byHand.Peek()[id]; ok && !comp.apkRead {
			a.readCompanionAPK()
			continue // which build it refused is compared once the APK is read
		}
		if mg.Untrack(func() bool { return a.refusedUSB(id) }) {
			continue
		}
		// Only an older build: one signed with another key only a
		// reinstall replaces, which deletes the app's data, so the person
		// decides on the phone's card (companionCard).
		if comp.state.Peek()[id] != driver.CompanionOutdated || !a.phoneFree(d, now) {
			continue
		}
		a.updateCompanion(cu, d, ca)
	}
}

// checkCompanionOnce reads a phone's companion state off the main thread
// for companionTick when no view is polling it.
func (a *app) checkCompanionOnce(id string) {
	ci, ok := a.api.(companionInstaller)
	if !ok {
		return
	}
	a.phone.comp.checked[id] = time.Now()
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		cs, err := ci.CompanionState(ctx, id)
		if err != nil {
			return
		}
		a.post(func() { a.setCompanionState(id, cs) })
	})
}

// phoneFree reports whether a phone has nothing going on that a companion
// update could disturb.
func (a *app) phoneFree(d gateway.DeviceView, now time.Time) bool {
	switch d.Status {
	case gateway.DeviceWorking, gateway.DeviceNeedsYou, gateway.DeviceInControl:
		return false
	}
	if len(needsOf(a.needs.Peek(), d.Info.ID)) > 0 || a.phone.pins.unlocking.PeekHas(d.Info.ID) {
		return false
	}
	if t := taskOf(a.tasks.Peek(), d.Info.ID); t != nil && (running(t.State) || now.Sub(t.Ended) < 2*time.Minute) {
		return false
	}
	return true
}

func (a *app) updateCompanion(cu companionUpdater, d gateway.DeviceView, ca *compAuto) {
	ci, _ := a.api.(companionInstaller)
	id, name := d.Info.ID, d.Info.Name
	ca.running = true
	a.upd.compVer.Set(a.upd.compVer.Peek() + 1)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
		defer cancel()
		res, err := cu.UpdateCompanion(ctx, id)
		var cs driver.CompanionState
		serr := errors.New("no installer")
		if ci != nil {
			cs, serr = ci.CompanionState(ctx, id)
		}
		apk, build := "", 0
		if refusedOverUSB(err) {
			apk, build = a.findCompanionAPK()
		}
		a.post(func() {
			ca.running = false
			if serr == nil {
				a.setCompanionState(id, cs)
			}
			// automan.log already says what each update did, also when it did
			// nothing or failed: the driver logs each one it runs, and the
			// gateway each one that never reached it.
			switch {
			case errors.Is(err, driver.ErrNeedsPerson):
				ca.needsYou = true
			case refusedOverUSB(err):
				// Trying this build again would not help: the sidebar tells
				// the person once how to install it by hand, and the phone's
				// card offers their Update too.
				a.noteRefused(id, name, false, apk, build)
			case errors.Is(err, driver.ErrNeedsReplace):
				// Signed with another key, though Android did not show it
				// before: the phone's card now asks the person to reinstall
				// it (signed_elsewhere), which Automan never does by itself.
				ca.failedAt = time.Now()
			case err != nil:
				ca.failedAt = time.Now()
			case res.Updated:
				a.toast(locales.UpdateCompanionToast(name))
				a.changeUpdate(func(st *update.State) {
					st.Changes = append(st.Changes, update.Change{Kind: "companion", Device: name, From: res.From, To: res.To, At: time.Now()})
				})
			}
			a.upd.compVer.Set(a.upd.compVer.Peek() + 1)
		})
	})
}

// companionUpdating reports whether Automan is updating a phone's companion
// by itself, for its card; followed.
func (a *app) companionUpdating(id string) bool {
	a.upd.compVer.Get()
	ca := a.upd.comp[id]
	return ca != nil && ca.running
}

// companionAutoLine is the outdated companion card's extra line; followed.
func (a *app) companionAutoLine(id string) string {
	a.upd.compVer.Get()
	if a.refusedUSB(id) {
		if a.phone.comp.err.Get()[id] != "" {
			return "" // the person's Update failed, and its error says what to do
		}
		return locales.UpdateCompanionByHand()
	}
	if a.opt.Updates == nil || !a.settings.Get().AutoUpdate {
		return ""
	}
	if ca := a.upd.comp[id]; ca != nil && ca.needsYou {
		return locales.UpdateCompanionNeedsYou()
	}
	if _, ok := a.api.(companionUpdater); !ok {
		return ""
	}
	return locales.UpdateCompanionAuto()
}
