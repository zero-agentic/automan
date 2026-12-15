package ui

import (
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Phone settings with a default for every phone (docs/notes/gateway.md,
// "Phone settings"): the gateway keeps background work, network traffic and
// the connection; the live picture while idle, which only this app shows,
// is kept in Settings (LiveIdle, LiveOwn).

// phonePrefs is what the gateway says of its phone settings: the defaults,
// and by phone the settings it has its own value for.
type phonePrefs struct {
	defaults gateway.PhoneDefaults
	own      map[string][]gateway.PhoneSetting
}

func newPhonePrefs() *mg.Signal[phonePrefs] {
	return mg.NewSignalFunc(phonePrefs{}, func(x, y phonePrefs) bool { return reflect.DeepEqual(x, y) })
}

// readPhonePrefs asks the gateway, off the main thread, as Devices is
// read; ok is false where the gateway has no defaults.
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
	pd, ok := a.api.(phoneDefaulter)
	if !ok {
		return
	}
	a.async.Go(func() {
		if err := pd.FollowDefault(d.Info.ID, set); err != nil {
			a.post(func() { a.toast(locales.SettingsErrChange(err.Error())) })
		}
	})
}

// changeDefault runs a change of a default off the main thread, as one
// may reconnect phones, and says why it failed.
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

// liveIdle reports whether an iPhone shows its live picture while idle:
// its own choice, else the default; followed.
func (a *app) liveIdle(id string) bool {
	st := a.settings.Get()
	if on, own := st.LiveOwn[id]; own {
		return on
	}
	return st.LiveIdle
}

// ownChoice is what a phone setting with a default is on a phone: the
// default, or the phone's own on or off.
type ownChoice int

const (
	choiceDefault ownChoice = iota
	choiceOn
	choiceOff
)

var ownChoices = []ownChoice{choiceDefault, choiceOn, choiceOff}

// ownChoiceOf is the choice of a phone that owns the setting or not, with
// the value it has.
func ownChoiceOf(own, on bool) ownChoice {
	switch {
	case !own:
		return choiceDefault
	case on:
		return choiceOn
	}
	return choiceOff
}

// onOffWord is a setting's value in words.
func onOffWord(on bool) string {
	if on {
		return locales.SettingsPhoneOn()
	}
	return locales.SettingsPhoneOff()
}

// ownChoiceRow is a phone's setting with a default: its words, and a
// select of the default (with what it is, def) and the phone's own on and
// off, at cur; pick runs with the one the person picks.
func ownChoiceRow(title, desc string, last bool, def func() string, cur func() ownChoice, pick func(ownChoice)) mg.Element {
	return settingRow(title, desc, last, func() {
		mg.DynamicOn(def, func(def string) {
			name := func(c ownChoice) string {
				switch c {
				case choiceOn:
					return locales.SettingsPhoneOn()
				case choiceOff:
					return locales.SettingsPhoneOff()
				}
				return locales.SettingsPhoneDefault(def)
			}
			choiceSelect(title, ownChoices, name, cur, pick).Style(s.NoShrink(true))
		})
	})
}
