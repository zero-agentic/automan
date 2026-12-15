package ui

import (
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// phonePrefs is the gateway's phone settings with a default
// (docs/notes/gateway.md, "Phone settings"): the defaults, and by phone the
// settings it has its own value for. The live picture while idle is this
// app's (Settings.LiveIdle, LiveOwn).
type phonePrefs struct {
	defaults gateway.PhoneDefaults
	own      map[string][]gateway.PhoneSetting
}

func newPhonePrefs() *mg.Signal[phonePrefs] {
	return mg.NewSignalFunc(phonePrefs{}, func(x, y phonePrefs) bool { return reflect.DeepEqual(x, y) })
}

// readPhonePrefs reads them off the main thread, with Devices.
func (a *app) readPhonePrefs(devs []gateway.DeviceView) (phonePrefs, bool) {
	pd, ok := a.api.(phoneDefaulter)
	if !ok {
		return phonePrefs{}, false
	}
	out := phonePrefs{defaults: pd.PhoneDefaults(), own: map[string][]gateway.PhoneSetting{}}
	for _, d := range devs {
		if own := pd.OwnSettings(d.Info.ID); len(own) > 0 {
			out.own[d.Info.ID] = own
		}
	}
	return out, true
}

// ownsSetting reports whether a phone has its own value of a setting;
// followed.
func (a *app) ownsSetting(id string, set gateway.PhoneSetting) bool {
	return slices.Contains(a.phone.prefs.Get().own[id], set)
}

// followDefault has a phone follow the default of a setting again.
func (a *app) followDefault(d gateway.DeviceView, set gateway.PhoneSetting) {
	a.changeDefault(func(pd phoneDefaulter) error { return pd.FollowDefault(d.Info.ID, set) })
}

// changeDefault runs a change off the main thread, as one may reconnect
// phones.
func (a *app) changeDefault(change func(pd phoneDefaulter) error) {
	pd, ok := a.api.(phoneDefaulter)
	if !ok {
		return
	}
	a.async.Go(func() {
		if err := change(pd); err != nil {
			a.post(func() { a.toast(locales.SettingsErrChange(err.Error())) })
		}
	})
}

// liveIdle reports whether an iPhone shows its live picture while idle;
// followed.
func (a *app) liveIdle(id string) bool {
	st := a.settings.Get()
	if on, own := st.LiveOwn[id]; own {
		return on
	}
	return st.LiveIdle
}

// ownChoice is a phone setting on a phone: the default, or its own.
type ownChoice int

const (
	choiceDefault ownChoice = iota
	choiceOn
	choiceOff
)

var ownChoices = []ownChoice{choiceDefault, choiceOn, choiceOff}

func ownChoiceOf(own, on bool) ownChoice {
	switch {
	case !own:
		return choiceDefault
	case on:
		return choiceOn
	}
	return choiceOff
}

func onOffWord(on bool) string {
	if on {
		return locales.SettingsPhoneOn()
	}
	return locales.SettingsPhoneOff()
}

// ownChoiceRow is a setting row with a select of the default (def says
// what it is) and the phone's own on and off.
func ownChoiceRow(title, desc string, last bool, def func() string, cur func() ownChoice, pick func(ownChoice)) mg.Element {
	return settingRow(title, desc, last, func() {
		mg.DynamicOn(def, func(def string) {
			name := func(c ownChoice) string {
				if c == choiceDefault {
					return locales.SettingsPhoneDefault(def)
				}
				return onOffWord(c == choiceOn)
			}
			choiceSelect(title, ownChoices, name, cur, pick).Style(s.NoShrink(true))
		})
	})
}
