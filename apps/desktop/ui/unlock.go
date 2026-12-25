package ui

import (
	"errors"
	"maps"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/secret"
)

// Unlocking from this computer. The client saves and removes a phone's PIN
// in phones/pins.json (Options.PINs) and never reads it back: when the
// person clicks Unlock, the gateway reads it and enters it on the phone.
// The PIN being typed lives in its form's field until Save, and the form
// goes with what it is in. A phone whose lock screen asks for nothing
// (DeviceView.LockOpen) unlocks without a PIN.

// pinState is the PINs' part of the client.
type pinState struct {
	// saved is whether a phone has a saved PIN, by id, once looked up;
	// asked the phones looked up.
	saved *mg.Signal[map[string]bool]
	asked map[string]bool
	// editing is the PIN form open, one at a time.
	editing *mg.Signal[pinEdit]
	busy    *mg.Signal[bool] // a PIN is being saved
	// unlocking are the phones being unlocked, and later those whose lock
	// card the person put off.
	unlocking, later *mg.Set[string]
	// wrong holds phones whose saved PIN the phone refused. Automan does not
	// try it again by itself until the phone is seen unlocked or the PIN
	// changes: phones lock out, or erase themselves, after repeated wrong
	// PINs. The person can still try it once more with Try again.
	wrong *mg.Set[string]
}

// pinEdit is the PIN form open: the phone's, and where (pinSettings,
// pinCard, pinLock).
type pinEdit struct{ id, where string }

// Where a PIN form is.
const (
	pinSettings = "settings"
	pinCard     = "card"
	pinLock     = "lock"
)

func newPinState() pinState {
	return pinState{saved: mg.NewSignalFunc(map[string]bool{}, nil), asked: map[string]bool{}, editing: mg.NewSignal(pinEdit{}),
		busy: mg.NewSignal(false), unlocking: mg.NewSet[string](), later: mg.NewSet[string](), wrong: mg.NewSet[string]()}
}

// loadPINs looks up whether the phones it has not seen yet have a saved
// PIN, off the main thread, and lets a phone seen unlocked be tried again.
func (a *app) loadPINs() {
	st := &a.phone.pins
	var ids []string
	for _, d := range a.devices.Peek() {
		if !st.asked[d.Info.ID] {
			st.asked[d.Info.ID] = true
			ids = append(ids, d.Info.ID)
		}
		if d.Status != gateway.DeviceLocked && d.Status != gateway.DeviceNeedsYou {
			st.wrong.Delete(d.Info.ID) // unlocked on the phone: the person may try again
		}
	}
	if len(ids) == 0 {
		return
	}
	store := a.opt.PINs
	a.async.Go(func() {
		has := map[string]bool{}
		for _, id := range ids {
			has[id] = store.Has(id)
		}
		a.post(func() {
			all := maps.Clone(st.saved.Peek())
			maps.Copy(all, has)
			st.saved.Set(all)
		})
	})
}

// setSaved notes whether a phone's PIN is saved.
func (a *app) setSaved(id string, saved bool) {
	st := &a.phone.pins
	all := maps.Clone(st.saved.Peek())
	all[id] = saved
	st.saved.Set(all)
}

// forgetPIN drops what the client knows of a removed phone's PIN and of
// its unlock window, which the gateway ended with the phone.
func (a *app) forgetPIN(id string) {
	st := &a.phone.pins
	if _, ok := st.saved.Peek()[id]; ok {
		st.saved.Set(without(st.saved.Peek(), id))
	}
	delete(st.asked, id)
	st.unlocking.Delete(id)
	st.later.Delete(id)
	st.wrong.Delete(id)
	if st.editing.Peek().id == id {
		st.editing.Set(pinEdit{})
	}
}

// unlockReady reports whether this computer could unlock the phone: its
// driver can, a PIN is saved or the lock asks for none, and the setting is
// on; followed.
func (a *app) unlockReady(id string) bool {
	d := a.deviceOf(id)
	return d != nil && d.Features.Unlock && a.settings.Get().UnlockFromComputer && (d.LockOpen || a.phone.pins.saved.Get()[id])
}

// lockOpen reports whether the phone's lock screen asks for nothing;
// followed.
func (a *app) lockOpen(id string) bool {
	d := a.deviceOf(id)
	return d != nil && d.LockOpen
}

// refusedPIN reports whether the phone refused its saved PIN, which says
// nothing about a lock screen that asks for none.
func (a *app) refusedPIN(id string) bool { return a.phone.pins.wrong.Has(id) && !a.lockOpen(id) }

// canUnlockHere reports whether to offer Unlock: this computer could
// unlock the phone and the phone has not refused its saved PIN.
func (a *app) canUnlockHere(id string) bool { return a.unlockReady(id) && !a.refusedPIN(id) }

// canRetryUnlock reports whether to offer Try again: the phone refused its
// saved PIN, which Automan enters again only when the person asks. A PIN
// that was entered right can still be refused, say when the phone asked
// for a fingerprint first.
func (a *app) canRetryUnlock(id string) bool { return a.refusedPIN(id) && a.unlockReady(id) }

// unlock enters the phone's saved PIN, and says in plain words what went
// wrong.
func (a *app) unlock(id string) {
	st := &a.phone.pins
	if st.unlocking.PeekHas(id) {
		return
	}
	st.unlocking.Add(id)
	name := a.phoneName(id)
	a.call(id, locales.UnlockCallWhat(), func() error {
		err := a.api.Unlock(id)
		a.post(func() {
			st.unlocking.Delete(id)
			switch {
			case err == nil:
				st.wrong.Delete(id)
			case errors.Is(err, driver.ErrLocked):
				st.wrong.Add(id)
			}
			if msg := unlockError(err, name); msg != "" {
				a.toast(msg)
			}
		})
		return nil
	})
}

func unlockError(err error, name string) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, driver.ErrLocked):
		return locales.UnlockErrWrongPIN(name)
	case errors.Is(err, driver.ErrPINNotEntered):
		return locales.UnlockErrNoPad(name)
	case errors.Is(err, secret.ErrNotFound):
		return locales.UnlockErrNoPIN(name)
	case errors.Is(err, gateway.ErrNoUnlock):
		return locales.UnlockErrNoUnlock(name)
	case errors.Is(err, driver.ErrUnsupported):
		return locales.UnlockErrUnsupported(name)
	case errors.Is(err, driver.ErrOffline):
		return locales.UnlockErrOffline(name)
	}
	return locales.UnlockErrOther(name, err.Error())
}

// unlockButton is Unlock from this computer, or Unlock for a lock that asks
// for no PIN, which says when it is at work.
func (a *app) unlockButton(id string) mg.Element {
	busy := func() bool { return a.phone.pins.unlocking.Has(id) }
	label := func() string {
		if busy() {
			return locales.UnlockBusy()
		}
		if a.lockOpen(id) {
			return locales.UnlockOpen()
		}
		return locales.UnlockButton()
	}
	return mg.ButtonBase().Style(buttonStyles[btnPrimary][0][0]).Label(label).Disabled(busy).OnClick(func() { a.unlock(id) }).
		Children(func() {
			mg.Icon(unlockIcon()).Style(s.FontSize(iconBody))
			mg.Text(label).Style(s.NoWrap(true))
		})
}

// retryButton is Try again, which enters the saved PIN once more after the
// phone refused it.
func (a *app) retryButton(id string) mg.Element {
	busy := func() bool { return a.phone.pins.unlocking.Has(id) }
	text := func() string {
		if busy() {
			return locales.UnlockBusy()
		}
		return locales.UnlockTryAgain()
	}
	return mg.ButtonBase().Style(buttonStyles[btnDefault][0][0]).Label(func() string { return locales.UnlockTryAgainLabel(a.phoneName(id)) }).
		Disabled(busy).OnClick(func() { a.unlock(id) }).Children(func() {
		mg.Icon(unlockIcon()).Style(s.FontSize(iconBody))
		mg.Text(text).Style(s.NoWrap(true))
	})
}

// unlockControls are the unlock card's: the Unlock button when the phone
// can be unlocked from here, the PIN form when only its PIN is missing,
// else why it cannot, with Try again when the phone refused its PIN.
func (a *app) unlockControls(n gateway.NeedView) {
	id := n.DeviceID
	mg.Show(func() bool { return a.canUnlockHere(id) }, func() {
		a.unlockButton(id).Style(s.MarginTop(12), s.Width(s.Fill))
		mg.Text(locales.UnlockOrOnPhone()).Style(secondary, s.TextAlign(s.Center), s.MarginTop(8))
		mg.Show(func() bool { return !a.lockOpen(id) }, func() {
			mg.Text(locales.PinKept()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.TextAlign(s.Center), s.MarginTop(6))
		})
	}, func() {
		mg.Text(func() string { return a.unlockElsewhere(id, "") }).Style(secondary, s.MarginTop(10))
		mg.Show(func() bool { return a.canRetryUnlock(id) }, func() {
			a.retryButton(id).Style(s.MarginTop(10), s.Width(s.Fill))
		})
		mg.Show(func() bool { d := a.deviceOf(id); return d != nil && a.pinMissing(*d) }, func() {
			mg.Column().Style(s.MarginTop(10), s.Gap(8)).Children(func() { a.pinForm(a.phoneMemo(id), pinCard) })
		})
	})
}

// pinMissing reports whether saving the phone's PIN is all that keeps it
// from being unlocked from here; followed.
func (a *app) pinMissing(d gateway.DeviceView) bool {
	saved, known := a.phone.pins.saved.Get()[d.Info.ID]
	return d.Features.Unlock && !d.LockOpen && a.settings.Get().UnlockFromComputer && known && !saved
}

// unlockElsewhere says how to unlock a phone that this computer cannot
// unlock, ending with then (", then click Done.", in the app's language)
// when given; followed.
func (a *app) unlockElsewhere(id, then string) string {
	d := a.deviceOf(id)
	st := &a.phone.pins
	saved, known := st.saved.Get()[id]
	end := locales.UnlockEnd()
	if then != "" {
		end = then
	}
	switch {
	case d == nil || !d.Features.Unlock:
		return locales.UnlockOnPhone(end)
	case !a.settings.Get().UnlockFromComputer:
		return locales.UnlockOnPhoneOff(end)
	case a.refusedPIN(id):
		return locales.UnlockOnPhoneWrongPIN(end)
	case known && !saved:
		return locales.UnlockOnPhoneSavePIN(end)
	}
	return locales.UnlockOnPhone(end)
}

// pinForm saves or removes a phone's PIN: a secure field while the person
// types it, "PIN saved" with Change and Remove once it is saved.
func (a *app) pinForm(dev *mg.Memo[gateway.DeviceView], where string) {
	st := &a.phone.pins
	id := dev.Peek().Info.ID
	name := func() string { return dev.Get().Info.Name }
	type form int
	const (
		formNone form = iota
		formOpen
		formSaved
		formSave
	)
	which := func() form {
		saved, known := st.saved.Get()[id]
		switch {
		case !known:
			return formNone
		case st.editing.Get() == pinEdit{id, where}:
			return formOpen
		case saved:
			return formSaved
		}
		return formSave
	}
	open := func() { st.editing.Set(pinEdit{id, where}) }
	mg.DynamicOn(which, func(f form) {
		switch f {
		case formOpen:
			value := mg.NewSignal("")
			failed := mg.NewSignal("")
			save := func() {
				if !st.busy.Peek() && value.Peek() != "" {
					a.savePIN(id, mg.Untrack(name), value, failed)
				}
			}
			in := mg.TextInput(value).Password(true).Placeholder(locales.PinPlaceholder()).OnSubmit(save)
			in.Label(func() string { return locales.PinFieldLabel(name()) }).AutoFocus().Style(s.MaxWidth(260))
			mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				button(locales.PinSave(), btnOpt{kind: btnPrimary}).Disabled(func() bool { return st.busy.Get() || value.Get() == "" }).OnClick(save)
				button(locales.PinCancel(), btnOpt{}).OnClick(func() { st.editing.Set(pinEdit{}) })
				mg.Show(st.busy.Get, func() { spinner() })
			})
			redText(failed)
			mg.Text(locales.PinKept()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
		case formSaved:
			mg.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
				mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					mg.Icon(icLock).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
					mg.Text(locales.PinSaved()).Style(secondary)
				})
				linkButton(locales.PinChange()).Label(func() string { return locales.PinChangeLabel(name()) }).OnClick(open)
				linkButton(locales.PinRemove()).Label(func() string { return locales.PinRemoveLabel(name()) }).
					OnClick(func() { a.removePIN(id, dev.Peek().Info.Name) })
			})
		case formSave:
			button(locales.PinSaveOpen(), btnOpt{small: true}).Label(func() string { return locales.PinSaveLabel(name()) }).
				Style(s.AlignSelf(s.Start)).OnClick(open)
		}
	})
}

// savePIN saves the PIN typed in value and forgets it, or says in failed
// why it did not. The phone's unlock window ends first, as it would go on
// entering the PIN it took (unlockwindow.go).
func (a *app) savePIN(id, name string, value, failed *mg.Signal[string]) {
	st := &a.phone.pins
	pin := value.Peek()
	if len([]rune(pin)) < 4 {
		failed.Set(locales.PinErrShort(name))
		return
	}
	value.Set("")
	failed.Set("")
	st.busy.Set(true)
	store := a.opt.PINs
	end, ended := a.windowEnder(id)
	a.async.Go(func() {
		if end != nil {
			end()
		}
		err := store.Save(id, pin)
		a.post(func() {
			st.busy.Set(false)
			if err != nil {
				failed.Set(locales.PinErrSave(err.Error()))
			} else {
				a.setSaved(id, true)
				st.editing.Set(pinEdit{})
				st.wrong.Delete(id)
				a.toast(locales.PinSavedToast(name))
			}
			if ended {
				a.toast(locales.UnlockWindowEndedToast(name))
			}
		})
	})
}

// removePIN deletes the phone's saved PIN, after ending its unlock window,
// as savePIN does.
func (a *app) removePIN(id, name string) {
	st := &a.phone.pins
	store := a.opt.PINs
	end, ended := a.windowEnder(id)
	a.async.Go(func() {
		if end != nil {
			end()
		}
		err := store.Delete(id)
		a.post(func() {
			if ended {
				a.toast(locales.UnlockWindowEndedToast(name))
			}
			if err != nil && !errors.Is(err, secret.ErrNotFound) {
				a.toast(locales.PinErrRemove(err.Error()))
				return
			}
			a.setSaved(id, false)
			st.wrong.Delete(id)
			if st.editing.Peek().id == id {
				st.editing.Set(pinEdit{})
			}
			a.toast(locales.PinRemovedToast(name))
		})
	})
}

// pinRow is the phone's PIN in Settings › Phones: a saved one can be
// removed even with unlocking turned off.
func (a *app) pinRow(dev *mg.Memo[gateway.DeviceView]) {
	id := dev.Peek().Info.ID
	mg.Show(func() bool {
		return a.phone.pins.saved.Get()[id] || dev.Get().Features.Unlock && a.settings.Get().UnlockFromComputer
	}, func() {
		groupRow(mg.Column().Style(s.Gap(sp2), s.Justify(s.Center)), false).Children(func() {
			mg.Text(locales.SettingsUnlockFromComputer()).Style(s.FontWeight(fwMedium))
			a.pinForm(dev, pinSettings)
		})
	})
}

// lockCard is shown on a locked phone's panel while nothing needs the
// person: it tells them the phone can be unlocked from this computer, and
// offers to save its PIN when none is saved, or to unlock it when one is or
// it needs none. Without the card nobody would know the feature exists until an agent hits the
// lock screen.
func (a *app) lockCard(dev *mg.Memo[gateway.DeviceView]) {
	st := &a.phone.pins
	id := dev.Peek().Info.ID
	type card int
	const (
		cardNone card = iota
		cardWrong
		cardUnlock
		cardPitch
	)
	which := func() card {
		d := dev.Get()
		canUnlock, missing, wrong := a.canUnlockHere(id), a.pinMissing(d), a.refusedPIN(id)
		switch {
		case !canUnlock && !missing && !wrong:
			return cardNone // this computer cannot unlock it: the mirror's lock says enough
		case missing && st.later.Has(id) && st.editing.Get().id != id:
			return cardNone
		case wrong:
			return cardWrong
		case canUnlock:
			return cardUnlock
		}
		return cardPitch
	}
	name := func() string { return dev.Get().Info.Name }
	mg.DynamicOn(which, func(k card) {
		if k == cardNone {
			return
		}
		title := func() string { return locales.UnlockLocked(name()) }
		phoneCard(icLock, title, func() {
			switch k {
			case cardWrong:
				mg.Text(func() string { return a.unlockElsewhere(id, "") }).Style(secondary, s.LineHeight(1.4))
				mg.Show(func() bool { return a.canRetryUnlock(id) }, func() {
					a.retryButton(id).Style(s.MarginTop(4), s.Width(s.Fill))
				})
			case cardUnlock:
				mg.Text(locales.UnlockFromHere()).Style(secondary, s.LineHeight(1.4))
				a.unlockButton(id).Style(s.MarginTop(4), s.Width(s.Fill))
				mg.Show(func() bool { return !a.lockOpen(id) }, func() {
					mg.Text(locales.PinKept()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
				})
			default:
				mg.Text(locales.UnlockPitch()).Style(secondary, s.LineHeight(1.4))
				mg.Column().Style(s.Gap(8), s.MarginTop(4)).Children(func() { a.pinForm(dev, pinLock) })
				mg.Show(func() bool { return st.editing.Get().id != id }, func() {
					quietButton(locales.UnlockNotNow()).Label(func() string { return locales.UnlockNotNowLabel(name()) }).
						Style(s.AlignSelf(s.Start)).OnClick(func() { st.later.Add(id) })
				})
			}
		})
	})
}

// phoneCard is a card about the phone over its box: the lock, Automan on
// the phone, phone tasks. Its icon and title head it; fn makes the rest.
func phoneCard[V mg.StringValue](ic *mg.SVG, title V, fn func()) mg.Element {
	return mg.Column().Style(phoneCardStyle).Label(title).Children(func() {
		mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
			mg.Text(title).Style(headline, s.Grow(1), s.MinWidth(0))
		})
		fn()
	})
}

var phoneCardStyle = s.Of(s.Padding(14), s.Radius(12), s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line), s.Gap(8),
	s.NoShrink(true))
