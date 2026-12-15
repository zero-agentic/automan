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
)

// Removing a phone: Remove this phone… in the ⋯ menu under its mirror, on
// its page while it is offline or needs setup, on its tile in All phones,
// in the sidebar's right-click menu and in Settings › Phones. A dialog
// says what goes, what stays and whether the phone will come back; the
// client then asks the gateway to remove it (its record, settings and,
// when the person checks it, history), and deletes its saved PIN.

// phoneRemover is the gateway's RemoveDevice (internal/gateway/remove.go).
type phoneRemover interface {
	RemoveDevice(ctx context.Context, deviceID string, opt gateway.RemoveOptions) error
}

// removeAsk is the remove dialog's: whether it shows, the phone it asks
// about as it was when it opened, should it go meanwhile, and whether the
// gateway removes it now.
type removeAsk struct {
	open  *mg.Signal[bool]
	phone *mg.Signal[removing]
	busy  *mg.Signal[bool]
}

// removing is the phone the dialog asks about.
type removing struct {
	id, name string
	platform driver.Platform
}

func newRemoveAsk() removeAsk {
	return removeAsk{open: mg.NewSignal(false), phone: mg.NewSignal(removing{}), busy: mg.NewSignal(false)}
}

// canRemove reports whether the gateway removes phones.
func (a *app) canRemove() bool {
	_, ok := a.api.(phoneRemover)
	return ok
}

// askRemove opens the dialog about a phone.
func (a *app) askRemove(d gateway.DeviceView) {
	rm := a.phone.remove
	if !a.canRemove() || rm.busy.Peek() {
		return
	}
	rm.phone.Set(removing{d.Info.ID, d.Info.Name, d.Info.Platform})
	rm.open.Set(true)
}

// removeMenuItem adds Remove this phone… to a phone's context menu, which
// is given only when canRemove.
func (a *app) removeMenuItem(m *mg.Menu, id string) {
	m.Item(locales.RemovePhoneMenu()).OnClick(func() {
		if d := a.device(id); d != nil {
			a.askRemove(*d)
		}
	})
}

// removeLink is Remove this phone on the page of a phone that is offline or
// needs setup, where there is no ⋯ menu.
func (a *app) removeLink(dev *mg.Memo[gateway.DeviceView]) {
	if !a.canRemove() {
		return
	}
	quietButton(locales.RemovePhoneLink()).OnClick(func() { a.askRemove(dev.Peek()) })
}

// removeNotes say what removing the phone does that depends on how it is
// connected now: whether it comes back by itself, and how to add it back.
func removeNotes(d *gateway.DeviceView, platform driver.Platform) []string {
	if d != nil && d.Info.Virtual {
		// It runs on this computer: nothing to trust or unplug.
		return []string{locales.RemovePhoneVirtual()}
	}
	listed := d != nil && d.Status != gateway.DeviceOffline && d.Info.State != driver.StateOffline
	var notes []string
	switch {
	case listed && d.Info.Connection != "wifi":
		notes = append(notes, locales.RemovePhoneCable())
	case listed && platform == driver.IOS:
		notes = append(notes, locales.RemovePhoneWiFiIPhone())
	case listed:
		notes = append(notes, locales.RemovePhoneWiFi())
	case platform == driver.IOS:
		notes = append(notes, locales.RemovePhoneAddBackIPhone())
	default:
		notes = append(notes, locales.RemovePhoneAddBackAndroid())
	}
	return append(notes, locales.RemovePhoneTrust())
}

// removeDialog asks before removing a phone. It stays while the gateway
// removes it, and closes should the phone go meanwhile.
func (a *app) removeDialog() {
	rm := a.phone.remove
	mg.Watch(func() bool {
		ph := rm.phone.Get()
		gone := true
		for _, d := range a.devices.Get() {
			gone = gone && d.Info.ID != ph.id
		}
		return rm.open.Get() && gone && !rm.busy.Get()
	}, func(gone, _ bool) {
		if gone {
			rm.open.Set(false)
		}
	})
	mg.Watch(rm.open.Get, func(open, _ bool) {
		if !open && rm.busy.Peek() {
			rm.open.Set(true) // it closes when the gateway answers
		}
	})
	sheet(rm.open, func() {
		ph := rm.phone.Peek()
		history := mg.NewSignal(false)
		failed := mg.NewSignal("")
		// The notes while busy are as they were when Remove was clicked:
		// the phone leaves the list before the gateway answers.
		kept := mg.NewSignalFunc([]string(nil), nil)
		title := locales.RemovePhoneTitle(ph.name)
		mg.Column().Style(s.Width(480), s.Gap(14)).Label(title).Children(func() {
			mg.Text(title).Style(titleText).Role(mg.RoleHeading)
			mg.Column().Style(s.Gap(6)).Children(func() {
				bullet := func(text func() string) {
					mg.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
						mg.Text("•").Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
						mg.Text(text).Style(secondary, s.Grow(1), s.MinWidth(0))
					})
				}
				bullet(locales.RemovePhoneGoesList)
				bullet(locales.RemovePhoneGoesSettings)
				task := func() *gateway.TaskView {
					if t := taskOf(a.tasks.Get(), ph.id); t != nil && running(t.State) {
						return t
					}
					return nil
				}
				mg.Show(func() bool { return task() != nil }, func() {
					bullet(func() string { t := task(); return locales.RemovePhoneGoesTask(agentOrTheAgent(t), t.Title) })
				})
			})
			mg.Column().Style(s.Gap(4)).Children(func() {
				mg.Checkbox(history, locales.RemovePhoneHistory()).Disabled(rm.busy)
				mg.Show(func() bool { return !history.Get() }, func() {
					mg.Text(locales.RemovePhoneHistoryStays()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.PaddingLeft(26))
				})
			})
			notes := mg.NewMemoFunc(func() []string {
				if k := kept.Get(); k != nil {
					return k
				}
				return removeNotes(a.deviceOf(ph.id), ph.platform)
			}, nil)
			mg.Column().Style(s.Gap(6), s.Padding(10, 12), s.Radius(8), s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line)).Children(func() {
				mg.For(notes, func(n string) string { return n }, func(n string) {
					mg.Text(n).Style(secondary)
				})
			})
			redText(failed)
			mg.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				mg.Show(rm.busy.Get, func() { spinner() })
				button(locales.RemovePhoneCancel(), btnOpt{}).Disabled(rm.busy).OnClick(func() { rm.open.Set(false) })
				label := func() string {
					if rm.busy.Get() {
						return locales.RemovePhoneBusy()
					}
					return locales.RemovePhoneConfirm()
				}
				mg.ButtonBase().Style(buttonStyles[btnRed][0][0]).Label(label).Disabled(rm.busy).OnClick(func() {
					kept.Set(removeNotes(a.device(ph.id), ph.platform))
					failed.Set("")
					a.removePhone(ph, history.Peek(), failed)
				}).Children(func() { mg.Text(label).Style(s.NoWrap(true)) })
			})
		})
	})
}

// removePhone removes the phone the dialog asks about: the gateway forgets
// it, then the client its PIN. Why it failed goes in failed.
func (a *app) removePhone(ph removing, history bool, failed *mg.Signal[string]) {
	rm := a.phone.remove
	r, ok := a.api.(phoneRemover)
	if !ok || rm.busy.Peek() {
		return
	}
	rm.busy.Set(true)
	store := a.opt.PINs
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
		defer cancel()
		err := r.RemoveDevice(ctx, ph.id, gateway.RemoveOptions{History: history})
		removed := err == nil || errors.Is(err, gateway.ErrUnknownDevice) || errors.Is(err, gateway.ErrHistoryNotDeleted)
		var pinErr error
		if removed {
			pinErr = store.Delete(ph.id)
		}
		a.post(func() {
			rm.busy.Set(false)
			if !removed {
				failed.Set(locales.RemovePhoneFailed(ph.name, err.Error()))
				return
			}
			rm.open.Set(false)
			a.forgetPhone(ph.id, history)
			switch {
			case errors.Is(err, gateway.ErrHistoryNotDeleted):
				a.toast(locales.RemovePhoneHistoryFailed(ph.name, err.Error()))
			case pinErr != nil:
				a.toast(locales.RemovePhonePINFailed(ph.name, pinErr.Error()))
			default:
				a.toast(locales.RemovePhoneDone(ph.name))
			}
		})
	})
}

// forgetPhone drops what the client keeps about a removed phone, so it
// starts afresh should it come back.
func (a *app) forgetPhone(id string, history bool) {
	a.forgetPIN(id)
	a.forgetWindow(id)
	bg := &a.phone.bg
	delete(bg.busy, id)
	if _, ok := bg.on.Peek()[id]; ok {
		bg.on.Set(without(bg.on.Peek(), id))
	}
	if _, ok := bg.phone.Peek()[id]; ok {
		bg.phone.Set(without(bg.phone.Peek(), id))
	}
	if _, ok := a.phone.rot.got.Peek()[id]; ok {
		a.phone.rot.setGot(id, "")
	}
	delete(a.phone.winTop, id)
	a.forgetCompanion(id)
	a.forgetLinks(id)
	if history {
		a.history.Set(slices.DeleteFunc(slices.Clone(a.history.Peek()), func(t gateway.TaskView) bool { return t.DeviceID == id }))
	}
}
