package ui

import (
	"strings"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/update"
)

// Automan's app on a phone (Automan on the phone) also does simple tasks on
// that phone by itself, with the person's own model and key, without this
// computer. Desktop Automan says so where people look: once in the phone's
// panel, until they put the card away, and on each phone in Settings ›
// Phones, with how to set it up (the README) and, for an iPhone on a Mac
// with Xcode, the install of the app.

// phoneTasksDocs is how to set it up, in the README, and phoneTasksDocsZh
// in its Chinese version.
const (
	phoneTasksDocs   = "https://github.com/zero-agentic/automan#automan-on-the-phone"
	phoneTasksDocsZh = "https://github.com/zero-agentic/automan/blob/main/README.zh-CN.md#automan-on-the-phone"
)

func phoneTasksLink() string {
	if _, lang, ok := locales.Catalog.Message(i18n.Locale(), "phoneTasksHow"); ok && strings.HasPrefix(lang, "zh") {
		return phoneTasksDocsZh
	}
	return phoneTasksDocs
}

// phoneTasksSeen reports whether the person put the card away, as
// update.json says; followed.
func (a *app) phoneTasksSeen() bool { return a.phone.tasksSeen.Get() }

func (a *app) putAwayPhoneTasks() {
	a.phone.tasksSeen.Set(true)
	if a.opt.Updates != nil {
		a.opt.Updates.Change(func(s *update.State) { s.PhoneTasksSeen = true })
	}
}

// phoneTasksFor reports whether a phone can have Automan's app do tasks on
// it: a real phone (Simulators run no packet tunnel; the companion on an
// emulator is for testing), and on Android one with the app installed, as
// the companion card offers it otherwise; followed.
func (a *app) phoneTasksFor(d gateway.DeviceView) bool {
	if d.Info.Virtual {
		return false
	}
	switch d.Info.Platform {
	case driver.IOS:
		return true
	case driver.Android:
		switch a.companionFor(d) {
		case driver.CompanionOn, driver.CompanionReady, driver.CompanionManualOn, driver.CompanionOff,
			driver.CompanionManual, driver.CompanionOutdated, driver.CompanionSignedElsewhere,
			driver.CompanionNewerElsewhere:
			return true
		}
	}
	return false
}

// phoneTasksWords is what to do for it on the phone.
func phoneTasksWords(d gateway.DeviceView) string {
	if d.Info.Platform == driver.IOS {
		return locales.PhoneTasksIPhone(d.Info.Name)
	}
	return locales.PhoneTasksAndroid(d.Info.Name)
}

// phoneTasksCard is the card in the phone's panel, while the phone is
// connected and free, with its app's companion card done (Android), and
// until the person puts it away: once for every phone, so it never nags.
func (a *app) phoneTasksCard(dev *mg.Memo[gateway.DeviceView]) {
	id := dev.Peek().Info.ID
	a.followCompanion(dev)
	shown := func() bool {
		d := dev.Get()
		// Not while the app installs: the phone's page shows that, as
		// Automan lets go of the phone meanwhile.
		if a.phoneTasksSeen() || !a.phoneTasksFor(d) || d.Status != gateway.DeviceIdle || a.helperRunning(id) {
			return false
		}
		if d.Info.Platform == driver.Android {
			switch a.companionFor(d) {
			case driver.CompanionOn, driver.CompanionReady, driver.CompanionManualOn:
			default:
				return false // the companion card says what to do first
			}
		}
		return true
	}
	mg.Show(shown, func() {
		ic := icAndroid
		if dev.Peek().Info.Platform == driver.IOS {
			ic = icIphone
		}
		phoneCard(ic, locales.PhoneTasksTitle(), func() {
			mg.Text(func() string { return phoneTasksWords(dev.Get()) }).Style(secondary, s.LineHeight(1.4))
			a.phoneTasksActions(dev, true)
		})
	})
}

// phoneTasksRow is the phone's row in Settings › Phones; it returns whether
// it shows, followed.
func (a *app) phoneTasksRow(dev *mg.Memo[gateway.DeviceView]) (shown func() bool) {
	a.followCompanion(dev)
	shown = func() bool { return a.phoneTasksFor(dev.Get()) }
	mg.Show(shown, func() {
		groupRow(mg.Column().Style(s.Gap(sp2), s.Justify(s.Center)), false).Children(func() {
			mg.Text(locales.PhoneTasksRow()).Style(s.FontWeight(fwMedium))
			mg.Text(func() string { return phoneTasksWords(dev.Get()) }).Style(secondary, s.LineHeight(1.4))
			a.phoneTasksActions(dev, false)
		})
	})
	return shown
}

// phoneTasksActions: an iPhone's install from this Mac, how to set it up,
// and on the card, Got it.
func (a *app) phoneTasksActions(dev *mg.Memo[gateway.DeviceView], card bool) {
	c := mg.Current()
	if d := dev.Peek(); d.Info.Platform == driver.IOS {
		// Shows nothing where Automan cannot build the app (no Mac with
		// Xcode); the README says how then.
		a.helperInstall(d.Info.ID, d.Info.Name, helperOpt{small: true}, nil)
	}
	mg.Row().Style(s.Gap(16), s.Wrap(true), s.Align(s.Center)).Children(func() {
		linkButton(locales.PhoneTasksHow()).OnClick(func() { openURL(c, phoneTasksLink(), func(error) {}) })
		if card {
			quietButton(locales.PhoneTasksGotIt()).OnClick(a.putAwayPhoneTasks)
		}
	})
}
