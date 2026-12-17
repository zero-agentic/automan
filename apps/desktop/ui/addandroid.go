package ui

import (
	"context"
	"runtime"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Add phone › Android: the steps for the phone's maker, which the person
// picks and Automan switches to once it recognizes the phone, then the
// phone's checkup. Before USB debugging is on, adb cannot see the phone at
// all, so the first steps show until it turns up.

// hostCheckLister is a gateway that says what the computer lacks for each
// platform's phones (gateway.HostChecks).
type hostCheckLister interface {
	HostChecks() map[driver.Platform]driver.HostCheck
}

// hostEvery is how often the steps ask what the computer lacks.
const hostEvery = 2 * time.Second

// hostCheck follows what the computer lacks for a platform's phones,
// asking the gateway off the main thread every hostEvery while the
// component making it shows; again asks at once.
func (a *app) hostCheck(pf driver.Platform) (host *mg.Signal[driver.HostCheck], again func()) {
	host = mg.NewSignal(driver.HostCheck{})
	hc, ok := a.api.(hostCheckLister)
	if !ok {
		return host, func() {}
	}
	again = poll(a, hostEvery, func(context.Context) driver.HostCheck { return hc.HostChecks()[pf] }, host.Set)
	return host, again
}

// noPromptAfter is how long a phone waits for Allow before the steps say
// what to do when the phone shows no prompt.
const noPromptAfter = 12 * time.Second

// beingAdded is the Android phone the steps follow: one that turned up
// since the step began, else one still waiting to be allowed; the zero
// DeviceView for none.
func (v *addView) beingAdded() gateway.DeviceView {
	if d := v.fresh(driver.Android); d != nil {
		return *d
	}
	for _, d := range v.a.devices.Get() {
		if d.Info.Platform == driver.Android && (d.Info.State == driver.StateUnauthorized || d.Info.State == driver.StateNeedsSetup) {
			return d
		}
	}
	return gateway.DeviceView{}
}

// recognize switches the steps to the maker of the phone, once its
// checkup read it.
func (v *addView) recognize(id string) {
	run := v.a.checkupOf(id)
	mg.Watch(func() string {
		r := run.Get()
		if !r.have || r.view.Family+r.view.System == "" {
			return ""
		}
		return brandOfFamily(r.view.Family)
	}, func(b, _ string) {
		if b != "" && v.auto.Peek().id != id {
			v.brand.Set(b)
			v.auto.Set(autoPick{id: id, brand: b})
		}
	})
}

func (v *addView) android() {
	a := v.a
	heading(locales.AddAndroidTitle(), locales.AddAndroidDetail())
	ph := mg.NewMemoFunc(v.beingAdded, samePhone)
	online := mg.NewMemo(func() string {
		if d := ph.Get(); d.Info.State == driver.StateOnline {
			return d.Info.ID
		}
		return ""
	})
	// The phone's checkup, which recognizes its maker.
	mg.DynamicOn(online.Get, func(id string) {
		if id != "" {
			a.keepChecked(id)
			v.recognize(id)
		}
	})
	v.brandPicker()
	// adb that does not work keeps any phone from showing up: say so first,
	// with Restart adb server… under an adb server that cannot reach the
	// network (adbserver.go).
	host, again := a.hostCheck(driver.Android)
	a.afterServerRestart(func() {
		if host.Peek().Missing == "adb_no_network" {
			host.Set(driver.HostCheck{})
		}
		again()
	})
	mg.Show(func() bool { h := host.Get(); return hostWords(h.Missing, h.Detail) != "" }, func() {
		mg.DynamicOn(host.Get, func(h driver.HostCheck) {
			guideProblem(hostWords(h.Missing, h.Detail), h.Detail)
			if h.Missing == "adb_no_network" {
				a.serverRestartAt()
			}
		})
	})
	waiting := map[string]time.Time{}
	mg.Dynamic(func() {
		d, b := ph.Get(), brandByID(v.brand.Get())
		seen, on := d.Info.ID != "", d.Info.State == driver.StateOnline
		before, plug, check := guideNow, guideNow, guideLater
		if seen {
			before = guideDone
		}
		if on {
			plug, check = guideDone, guideNow
		}
		guideSteps(locales.AddAndroidStepsLabel(), func() {
			guideRow(1, locales.AddAndroidStepDev(), before, func() {
				menuPath(b.about(), b.tap())
				guideText(locales.AddAndroidStepDevTap(b.tap()))
				if n := b.aboutNote(); n != "" {
					guideNote(n)
				}
			})
			guideRow(2, locales.AddAndroidStepUSB(), before, func() {
				menuPath(b.dev(), "")
				switchList(b.switches())
				if n := b.note(); n != "" {
					guideNote(n)
				}
			})
			guideRow(3, locales.AddAndroidStepPlug(), plug, func() {
				always, allow := b.prompt()
				guideText(locales.AddAndroidStepPlugDetail(allow))
				allowSketch(always, allow)
				v.plugStatus(d, waiting)
			})
			guideRow(4, locales.AddAndroidStepCheck(), check, func() {
				guideText(locales.AddAndroidStepCheckDetail())
				// Done comes first: the items can be long, and none of them
				// keeps the phone from being added.
				run := a.checkupOf(d.Info.ID)
				mg.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					v.doneButton(func() string { return d.Info.ID })
					button(locales.CheckupAgain(), btnOpt{}).Disabled(func() bool { return run.Get().running }).
						OnClick(func() { a.runCheckup(ph.Peek()) })
				})
				a.checkupList(d.Info.ID, true)
				a.addAndroidWiFi(d.Info.ID)
			})
		})
	})
	mg.Show(func() bool { return online.Get() == "" }, func() {
		mg.Row().Style(s.Gap(18), s.Wrap(true)).Children(func() {
			linkButton(locales.AddPhoneOrWiFi()).OnClick(func() { v.goTo(addQR) })
			// An Android 10 phone cannot pair over Wi-Fi: one switched to
			// Wi-Fi elsewhere is reached by its address.
			if _, ok := a.api.(wifiConnector); ok {
				linkButton(locales.AddAndroidAddress()).OnClick(func() { v.goTo(addAddress) })
			}
			if _, ok := a.api.(tailnetter); ok {
				linkButton(locales.AddAndroidTailnet()).OnClick(func() { v.goTo(addTailnet) })
			}
		})
	})
}

// brandPicker asks which phone it is: the makers, as a row of choices.
func (v *addView) brandPicker() {
	question := locales.AddAndroidBrandQuestion()
	mg.Column().Style(s.Gap(8)).Children(func() {
		mg.Text(question).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold))
		mg.RadioGroup(func() {
			for _, b := range brands() {
				mg.RadioBase(v.brand, b.id).Label(b.name()).Style(brandChoice).Children(func() {
					mg.Text(b.name()).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium))
				})
			}
		}).Style(s.Direction(s.Horizontal), s.Gap(6), s.Wrap(true)).Label(question)
		mg.Show(func() bool { p := v.auto.Get(); return p.id != "" && v.brand.Get() == p.brand }, func() {
			id := v.auto.Peek().id
			run := v.a.checkupOf(id)
			mg.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
				mg.Icon(icCheck).Style(s.FontSize(iconSmall), s.TextColor(pal.green), s.MarginTop(2))
				mg.Text(func() string {
					name := v.a.phoneName(id)
					if sys := run.Get().view.System; sys != "" {
						return locales.AddAndroidRecognized(name, sys)
					}
					return locales.AddAndroidRecognizedPhone(name)
				}).Style(secondary, s.Grow(1), s.MinWidth(0))
			})
		})
		mg.Text(locales.AddAndroidNamesDiffer()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
	})
}

var brandChoice = s.Of(s.Padding(5, 11), s.Radius(14), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(pal.line2),
	s.Background(pal.panel), s.TextColor(pal.ink), fade, s.Hover(s.BorderColor(pal.ink3)),
	s.Checked(s.BorderColor(pal.accent), s.Background(pal.accentTint), s.TextColor(pal.accentInk)))

// switchList is what to turn on in Developer options, one switch a line.
func switchList(sw []brandSwitch) {
	mg.Column().Style(s.Gap(6)).Role(mg.RoleList).Children(func() {
		for _, w := range sw {
			mg.Row().Style(s.Gap(8), s.Align(s.Start)).Role(mg.RoleListItem).Children(func() {
				// A small drawn switch, on or off as the step wants it.
				track := mg.Row().Style(miniTrack)
				if w.off {
					track.Style(s.Background(pal.line2), s.Justify(s.Start))
				}
				track.Children(func() { mg.Box().Style(s.Size(11), s.Radius(6), s.Background(pal.white)) })
				mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					name := locales.AddAndroidTurnOn(w.name)
					if w.off {
						name = locales.AddAndroidTurnOff(w.name)
					}
					mg.Text(name).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold))
					if w.path != "" {
						menuPath(w.path, "")
					}
					if w.why != "" {
						mg.Text(w.why).Style(secondary, s.LineHeight(1.4))
					}
				})
			})
		}
	})
}

var miniTrack = s.Of(s.Width(26), s.Height(15), s.Radius(8), s.Padding(2), s.MarginTop(2), s.NoShrink(true),
	s.Background(pal.accent), s.Justify(s.End))

// plugStatus says what step 3 waits for, and what is wrong when the phone
// turned up but cannot be used. waiting keeps when each phone began to
// wait for the person to allow this computer, to say what to try when no
// prompt shows.
func (v *addView) plugStatus(d gateway.DeviceView, waiting map[string]time.Time) {
	switch {
	case d.Info.ID == "":
		guideWaiting(locales.AddPhoneLooking())
		guideNote(locales.AddAndroidNotSeen())
	case d.Info.State == driver.StateUnauthorized:
		c := mg.Current()
		since, ok := waiting[d.Info.ID]
		if !ok {
			since = c.Now()
			waiting[d.Info.ID] = since
		}
		guideWaiting(locales.AddAndroidFoundAllow(d.Info.Name))
		late := mg.NewSignal(c.Now().Sub(since) > noPromptAfter)
		if !late.Peek() {
			mg.OnCleanup(c.After(noPromptAfter-c.Now().Sub(since)+time.Millisecond, func() { late.Set(true) }))
		}
		mg.Show(late, func() { guideProblem(locales.AddAndroidNoPrompt(), "") })
	case newPhone(d):
		// New, and adding new phones automatically is off: Use or Ignore
		// (wifi.go).
		guideWaiting(locales.AddAndroidFoundNew(d.Info.Name))
		v.a.foundButtons(d, false)
	case d.Info.State == driver.StateNeedsSetup &&
		(d.Info.Setup == driver.SetupUSBPermission || (d.Info.Setup == "" && runtime.GOOS == "linux")):
		guideProblem(locales.CheckUSBPermission(), d.Info.Detail)
		guideNote(locales.CheckUSBPermissionNote())
	case d.Info.State == driver.StateNeedsSetup:
		// Windows lists a phone whose USB debugging has no driver
		// (SetupUSBDriver); the driver says which to install.
		guideProblem(locales.CheckUSBNotReady(), d.Info.Detail)
	case d.Info.State == driver.StateOffline:
		guideProblem(locales.AddAndroidOffline(d.Info.Name), d.Info.Detail)
	}
}

// prompt returns the check box and the button of the brand's "Allow USB
// debugging?" prompt.
func (b brand) prompt() (always, allow string) {
	always, allow = locales.AddAndroidSketchAlways(), locales.AddAndroidSketchAllow()
	if b.promptAlways != nil {
		always = b.promptAlways()
	}
	if b.promptAllow != nil {
		allow = b.promptAllow()
	}
	return always, allow
}

// allowSketch draws the prompt the phone shows, so the person knows it
// when it comes: a drawing, not a screenshot.
func allowSketch(always, allow string) {
	mg.Column().Style(sketchCard).Role(mg.RoleImage).Label(locales.AddAndroidSketchLabel()).Children(func() {
		mg.Text(locales.AddAndroidSketchTitle()).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold))
		mg.Column().Style(s.Gap(4)).Children(func() {
			mg.Box().Style(s.Height(6), s.Width(212), s.Radius(3), s.Background(pal.bg3))
			mg.Box().Style(s.Height(6), s.Width(150), s.Radius(3), s.Background(pal.bg3))
		})
		mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			mg.Box().Style(s.Size(15), s.Radius(4), s.Background(pal.accent), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				mg.Icon(icCheck).Style(s.FontSize(iconMicro), s.TextColor(pal.white))
			})
			mg.Text(always).Style(s.FontSize(fsSmall), s.Grow(1), s.MinWidth(0))
		})
		mg.Row().Style(s.Gap(18), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			mg.Text(locales.AddAndroidSketchCancel()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
			mg.Box().Style(s.Padding(3, 10), s.Radius(8), s.BorderWidth(2), s.BorderColor(pal.brand)).Children(func() {
				mg.Text(allow).Style(s.FontSize(fsSmall), s.FontWeight(fwBold), s.TextColor(pal.accentInk))
			})
		})
	})
}

var sketchCard = s.Of(s.Width(268), s.Padding(14, 16, 10, 16), s.Radius(16), s.Background(pal.panel), s.BorderWidth(1),
	s.BorderColor(pal.line2), s.Gap(8), s.Margin(2, 0))
