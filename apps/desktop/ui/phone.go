package ui

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/pngsrgb"
)

// phoneShared is what the Phone screen keeps that other screens, the
// phones' own windows and the menus read: the mirrors, those windows, the
// PINs and unlock windows, background displays, the companion app, the
// phones' battery and rotation, the remove dialog, and the wall's
// selection and group, which the composer reads.
type phoneShared struct {
	mirrors map[string]*mirror   // by phone, and "agent:" and the phone for an agent's display
	wins    map[string]*phoneWin // the phones' own windows (phonewindow.go)
	winTop  map[string]bool      // the phones whose window stays on top of other apps'

	// unlocks are the phones with an open unlock need, by id, as load read
	// them: a handoff on the phone hides the need itself (shownNeeds).
	unlocks *mg.Signal[map[string]bool]

	pins   pinState
	uw     uwState
	bg     bgState
	prefs  *mg.Signal[phonePrefs]
	comp   *companionState
	rot    *rotateState
	vitals *mg.Signal[map[string]gateway.PhoneVitals]
	remove removeAsk
	// tasksSeen says the person put the card about tasks on the phone
	// away (phonetasks.go).
	tasksSeen *mg.Signal[bool]

	wall *wallShared
}

func newPhoneShared(a *app) *phoneShared {
	p := &phoneShared{
		mirrors: map[string]*mirror{}, wins: map[string]*phoneWin{}, winTop: map[string]bool{},
		unlocks: mg.NewSignalFunc(map[string]bool{}, maps.Equal),
		pins:    newPinState(), uw: newUWState(), bg: newBgState(), prefs: newPhonePrefs(), comp: newCompanionState(a.opt.Updates), rot: newRotateState(),
		vitals:    mg.NewSignalFunc(map[string]gateway.PhoneVitals{}, func(a, b map[string]gateway.PhoneVitals) bool { return reflect.DeepEqual(a, b) }),
		remove:    newRemoveAsk(),
		tasksSeen: mg.NewSignal(a.opt.Updates != nil && a.opt.Updates.State().PhoneTasksSeen),
		wall:      newWallShared(),
	}
	a.link.companionWords = a.companionWords
	a.link.companionButtons = a.companionButtons
	return p
}

// without is m without key k, a copy.
func without[K comparable, V any](m map[K]V, k K) map[K]V {
	out := maps.Clone(m)
	delete(out, k)
	return out
}

// noteUnlocks keeps the phones with an open unlock need, read from the
// needs before shownNeeds leaves those under a handoff out.
func (a *app) noteUnlocks(n []gateway.NeedView) {
	u := map[string]bool{}
	for _, x := range n {
		if x.Kind == gateway.NeedUnlock {
			u[x.DeviceID] = true
		}
	}
	a.phone.unlocks.Set(u)
}

// phoneMemo follows the phone of that id as the gateway shows it; a phone
// the gateway does not list is the zero DeviceView.
func (a *app) phoneMemo(id string) *mg.Memo[gateway.DeviceView] {
	return mg.NewMemoFunc(func() gateway.DeviceView {
		for _, d := range a.devices.Get() {
			if d.Info.ID == id {
				return d
			}
		}
		return gateway.DeviceView{}
	}, func(x, y gateway.DeviceView) bool { return reflect.DeepEqual(x, y) })
}

// taskMemo follows a phone's running task, or the one that ended last.
func (a *app) taskMemo(id string) *mg.Memo[*gateway.TaskView] {
	return mg.NewMemoFunc(func() *gateway.TaskView { return taskOf(a.tasks.Get(), id) },
		func(x, y *gateway.TaskView) bool { return reflect.DeepEqual(x, y) })
}

// phonesPage shows the selected phone, with its panel on the right, or all
// of them with the assistant's, or Send task's page while it is open.
func (a *app) phonesPage() {
	mg.Show(func() bool { return len(a.devices.Get()) == 0 }, a.noPhones, func() {
		mg.Show(func() bool { return a.compose.page.Get() && a.batch() }, a.sendPage, func() {
			mg.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
				mg.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					mg.DynamicOn(a.sel.Get, func(id string) {
						if id == allPhones {
							a.allPhonesStage()
							return
						}
						a.phoneStage(id)
					})
				})
				a.rightPanelBeside()
				mg.Show(func() bool { return !a.settings.Get().HideRightPanel && a.sel.Get() == allPhones }, a.assistantPanel)
			})
		})
	})
}

// noPhones is the Phones page before Automan lists a phone.
func (a *app) noPhones() {
	pageHeader(func() { pageTitle(locales.PhonePageTitle()) })
	mg.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(sp3)).Children(func() {
		mg.Show(func() bool { return !a.gw.Get().Loaded }, func() { spinner() }, func() {
			stateTitle(locales.PhoneNoPhones())
			button(locales.PhoneAddPhone(), btnOpt{kind: btnPrimary, icon: icPlus}).OnClick(func() { a.addPhone(addChoose, "") })
		})
	})
}

// rightPanelToggle is the header's button that hides and shows the right
// panel.
func (a *app) rightPanelToggle() {
	label := func() string {
		if a.settings.Get().HideRightPanel {
			return locales.PanelShow()
		}
		return locales.PanelHide()
	}
	button("", btnOpt{icon: icPanel, small: true}).Label(label).Tooltip(label).Style(s.Width(28), s.Padding(0)).
		OnClick(func() { a.hideRightPanel(!a.settings.Peek().HideRightPanel) })
}

// phoneHeader is a page's header beside the right panel, which leaves the
// title bar's buttons room while it shows, or as wide as the window.
func (a *app) phoneHeader(fn func()) {
	bar := mg.Current().TitleBar()
	pageHeaderPad(func() float32 {
		if r := bar.Get().Right; r > 0 && a.settings.Get().HideRightPanel {
			return r + sp3
		}
		return sp6
	}, fn)
}

// phoneStage is the phone shown under its header: its name and how it is
// connected, who has it, its battery; then the phone.
func (a *app) phoneStage(id string) {
	dev := a.phoneMemo(id)
	task := a.taskMemo(id)
	ctl := a.controlMemo(dev)
	m := a.mirrorOf(id, false)
	// held: the picture is not the phone's live video, which the header
	// says and offers to change.
	held := func() bool { return dev.Get().Streaming && m.held() }
	line := func() string {
		d := dev.Get()
		l := connectionLine(d)
		switch {
		case held():
			l += " · " // a trailing space would not show
		case d.Streaming:
			l += " · " + locales.PhoneStreaming()
		}
		return l
	}
	// The header's chip says who has the phone when it offers a button;
	// else the line says an agent works in the background.
	after := func() string {
		t := task.Get()
		if a.backgroundTask(dev.Get(), t) && !ctl.Get().offers() {
			return " · " + locales.PhoneWorksInBackground(agentOrTheAgent(t))
		}
		return ""
	}
	a.phoneHeader(func() {
		// On a line, cut short beside the panel rather than wrapped.
		mg.Row().Style(s.Align(s.Baseline), s.Gap(10), s.Shrink(1), s.MinWidth(0)).Children(func() {
			mg.Text(func() string { return dev.Get().Info.Name }).Style(titleText, s.SingleLine(true), s.MinWidth(0))
			mg.Row().Style(s.Align(s.Center), s.Shrink(2), s.MinWidth(0)).Children(func() {
				mg.Text(line).Style(secondary, s.SingleLine(true), s.MinWidth(0))
				mg.Show(held, func() { a.pictureSource(m, dev) })
				mg.Text(after).Style(secondary, s.SingleLine(true), s.MinWidth(0))
			})
		})
		mg.Spacer()
		mg.Show(func() bool { return ctl.Get().offers() }, func() { a.controlChip(id, ctl) })
		a.phoneAbout(dev)
		a.rightPanelToggle()
	})
	mg.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		a.oneByOneBar(id)
		mg.Column().Style(stageStyle).Children(func() { a.phoneCenter(dev, task, ctl) })
	})
}

var stageStyle = s.Of(s.Grow(1), s.MinHeight(0), s.Padding(stagePad), s.Gap(stageGap), s.Align(s.Center), s.Justify(s.Center))

// phoneView is what the middle of the Phone screen shows of a phone.
type phoneView int

const (
	viewLive phoneView = iota
	viewCheckup
	viewHelper
	viewPaused
	viewConnecting
	viewLockedWiFi
	viewOffline
	viewFound
	viewLost
	viewHotspot
	viewChanged
	viewSetup
)

// phoneViewOf is what the middle of the Phone screen shows of phone d;
// followed.
func (a *app) phoneViewOf(d gateway.DeviceView) phoneView {
	id := d.Info.ID
	switch {
	case a.link.checkupShown.Get() == id:
		return viewCheckup
	case a.helperRunning(id):
		// Automan lets go of the phone while it installs the helper, which
		// would show it offline meanwhile (helper.go).
		return viewHelper
	case d.Paused:
		return viewPaused
	case d.Status == gateway.DeviceConnecting:
		return viewConnecting
	case lockedOnWiFi(d):
		// Locked on Wi-Fi: Automan waits until it is unlocked (wifi.go).
		return viewLockedWiFi
	case d.Status == gateway.DeviceOffline || d.Info.State == driver.StateOffline:
		return viewOffline
	case waitsForUse(d):
		// Found on Wi-Fi, or new, and maybe not the person's (wifi.go).
		return viewFound
	case lostOnWiFi(d):
		// The device service lost it on Wi-Fi (wifi.go).
		return viewLost
	case onOwnHotspot(d):
		// The computer is on the phone's own Personal Hotspot, where the
		// device service does not reach it (wifi.go).
		return viewHotspot
	case changedOnWiFi(d):
		// What answers for it over the network lacks its mark (wifi.go).
		return viewChanged
	case d.Info.State != driver.StateOnline:
		// Connected, and waiting for a step (gateway.DeviceNeedsSetup).
		return viewSetup
	}
	return viewLive
}

// phoneCenter is the middle of the Phone screen: the mirror and the keys
// below it, then unlock without asking's strip while it is on; or, for a
// phone that has no live screen, what it waits for.
func (a *app) phoneCenter(dev *mg.Memo[gateway.DeviceView], task *mg.Memo[*gateway.TaskView], ctl *mg.Memo[control]) {
	id := dev.Peek().Info.ID
	mg.DynamicOn(func() phoneView { return a.phoneViewOf(dev.Get()) }, func(v phoneView) {
		d := dev.Peek()
		switch v {
		case viewCheckup:
			a.checkupPanel(id)
		case viewHelper:
			a.helperInstallingPage(d)
		case viewPaused:
			a.pausedPage(dev)
		case viewConnecting:
			connectingPage(d)
		case viewLockedWiFi:
			mg.Column().Style(s.Align(s.Center), s.Gap(sp2), s.MaxWidth(420)).Children(func() {
				statePhone(icLock, pal.ink3)
				stateTitle(func() string { return locales.PhoneLockedWiFiTitle(dev.Get().Info.Name) })
				stateDetail(locales.PhoneLockedWiFiDetail())
				a.removeLink(dev)
			})
		case viewOffline:
			a.offlinePage(dev)
		case viewFound:
			a.foundPage(d)
		case viewLost:
			a.lostPage(d)
		case viewHotspot:
			hotspotPage(d)
		case viewChanged:
			a.changedPage(d)
		case viewSetup:
			a.setupPage(dev)
		default:
			a.livePhone(dev, task, ctl)
		}
	})
}

// offlinePage is an offline phone's page: why, and Reconnect, Checkup and
// Remove; Restart adb server… instead of Reconnect for a phone the adb
// server cannot reach (adbserver.go), and Start for a virtual one.
func (a *app) offlinePage(dev *mg.Memo[gateway.DeviceView]) {
	d := dev.Peek()
	id := d.Info.ID
	away := func() string {
		if x := dev.Get(); x.Info.Setup == driver.SetupNetworkAway && x.Info.Via == driver.ViaTailscale {
			return a.byHandAway(id)
		}
		return ""
	}
	if d.Info.Setup == driver.SetupNetworkAway && d.Info.Via == driver.ViaTailscale {
		a.awayOf(id)
	}
	mg.Column().Style(s.Align(s.Center), s.Gap(sp2)).Children(func() {
		statePhone(offlineIcon(d), pal.ink3)
		stateTitle(func() string { return locales.PhoneOffline(dev.Get().Info.Name) })
		stateDetail(func() string {
			x := dev.Get()
			detail := x.Info.Detail
			switch {
			case away() != "":
				detail = locales.PhoneByHandAway(x.Info.Name, away())
			case networkOfflineText(x) != "":
				detail = networkOfflineText(x)
			case detail == "" && x.Info.Virtual:
				detail = locales.PhoneVirtualNotRunning()
			case detail == "" && !x.LastSeen.IsZero():
				// Also a phone not back since Automan started
				// (internal/gateway/seen.go).
				detail = locales.PhoneLastConnected(x.LastSeen)
			case detail == "":
				detail = locales.PhoneNotConnected()
			default:
				detail += "."
			}
			return detail
		})
		virt := a.canStartVirtual(d)
		if virt {
			a.startVirtualButton(d)
		}
		// Reconnect and Checkup side by side, then Remove, quieter.
		mg.Row().Style(s.Gap(sp2), s.MarginTop(sp1)).Children(func() {
			restart := serverCutOff(d) && a.serverRestartButton(id, d.Info.Name, false)
			if !restart && !virt {
				button(locales.PhoneReconnect(), btnOpt{kind: btnPrimary}).OnClick(func() { a.reconnect(dev.Peek()) })
			}
			button(locales.PhoneCheckup(), btnOpt{}).OnClick(func() { a.openCheckup(dev.Peek()) })
		})
		a.removeLink(dev)
	})
}

// setupPage is the page of a phone that is connected and waits for a step
// (gateway.DeviceNeedsSetup), which it says as the phone's checkup does.
func (a *app) setupPage(dev *mg.Memo[gateway.DeviceView]) {
	c := mg.Current()
	a.followCanInstallHelper()
	mg.Dynamic(func() {
		d := dev.Get()
		w := a.setupStep(d)
		// An app on the iPhone holds the camera or microphone: nothing to set
		// up or fix in Automan, which connects once it lets go.
		mediaInUse := d.Info.Setup == driver.SetupMediaInUse && w.title != ""
		// No higher than the stage, for the helper's teams to scroll in the
		// room the rest leaves them: the page does not scroll.
		mg.Column().Style(s.Align(s.Center), s.Gap(sp2), s.MaxWidth(420), s.MinHeight(0)).Children(func() {
			stateIcon(icAlert, pal.amberDot)
			if mediaInUse {
				stateTitle(w.title)
			} else {
				stateTitle(locales.PhoneNeedsSetup(d.Info.Name))
			}
			if w.text != "" {
				stateDetail(w.text)
			}
			if w.detail && d.Info.Detail != "" && d.Info.Detail != w.text {
				// What the words leave to the driver: which USB driver to
				// install, why the disk image did not mount.
				mg.Text(d.Info.Detail).Style(stateNote, s.LineHeight(1.4))
			}
			// The way to go on where Automan cannot install the helper from
			// here, and in every other case.
			next := func() {
				switch {
				case d.Info.Virtual && d.Info.Setup == driver.SetupPreparing:
					spinner() // the Simulator helper builds: nothing to fix
				case mediaInUse:
					guideWaiting(w.note)
				default:
					button(locales.PhoneCheckupFix(), btnOpt{kind: btnPrimary}).OnClick(func() { a.openCheckup(dev.Peek()) })
				}
				switch {
				case mediaInUse:
					// No steps to show: the page says what to do.
				case d.Info.Virtual:
					if d.Info.Setup == driver.SetupSimulatorHelper {
						linkButton(locales.CheckSimHelperRetry()).OnClick(func() { a.startVirtualPhone(dev.Peek()) })
					}
				case needsHelper(d):
					linkButton(locales.CheckHelperHow()).OnClick(func() { openURL(c, helperLink(dev.Peek()), func(error) {}) })
				case d.Info.Setup == driver.SetupConnection:
					// The fix is another connection, in Settings › Phones.
					linkButton(locales.ConnectionChoose()).OnClick(func() { a.chooseConnection(d.Info.ID) })
				case d.Info.Platform == driver.IOS:
					// An iPhone's steps are in Add phone, which follows a phone
					// that waits for one (addiphone.go).
					linkButton(locales.PhoneSetUpIPhone()).OnClick(func() { a.addPhone(addIPhone, d.Info.ID) })
				}
			}
			if needsHelper(d) {
				// On a Mac with Xcode, Automan installs a missing helper from
				// here (helper.go), and the checkup is a link below.
				mg.Show(a.canInstallHelper, func() {
					a.helperInstall(d.Info.ID, d.Info.Name, helperOpt{again: !d.Info.HelperExpires.IsZero(), center: true, note: true, fit: true}, nil)
					linkButton(locales.PhoneCheckup()).OnClick(func() { a.openCheckup(dev.Peek()) })
				}, next)
			} else {
				next()
			}
			a.removeLink(dev)
		})
	})
}

// livePhone is a phone's live screen in its bezel, sized to the room the
// window gives it, with the keys under it, then unlock without asking's
// strip while it is on. A reminder that the helper stops working soon has
// its room above the phone.
func (a *app) livePhone(dev *mg.Memo[gateway.DeviceView], task *mg.Memo[*gateway.TaskView], ctl *mg.Memo[control]) {
	id := dev.Peek().Info.ID
	a.helperReminder(id)
	look := newLook()
	sc := mg.NewMemo(func() screenShown { return a.screenFor(dev.Get(), task.Get(), false) })
	// The agent's display is kept wanted while it should show, so that it
	// tries again while the gateway has none open (missing); meanwhile the
	// page shows the phone's own screen.
	a.keepAgentScreen(id, sc)
	agentShown := mg.NewMemo(func() bool { x := sc.Get(); return x.agent && !a.agentMirror(id, x.task).missing() })
	still := mg.NewMemo(func() bool { return a.pageStill(dev.Get(), task.Get(), look) })
	room := mg.Box().Style(s.Grow(1), s.MinHeight(phoneFloor), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center))
	size := room.Size()
	room.Children(func() {
		mg.DynamicOn(agentShown.Get, func(agent bool) {
			m := a.mirrorOf(id, false)
			if agent {
				m = a.agentMirror(id, sc.Peek().task)
			}
			a.useMirror(m, func() mirrorWant {
				if !agent && still.Get() {
					return wantStill
				}
				return wantLive
			})
			// The task whose steps the mirror outlines: the agent's belongs
			// on its display only.
			shown := func() *gateway.TaskView {
				if sc.Get().bg && !agent {
					return nil
				}
				return task.Get()
			}
			a.bezel(m, dev, size, ctl, screenOpt{where: onPage, task: shown, looked: look.input, hover: look.hover})
		})
	})
	a.phoneDock(dev, task, sc, agentShown)
	a.windowStrip(dev)
}

// The bezel's thickness on the Phone screen.
const bezelPad = 9

// bezel is the phone on the Phone screen: its screen in a bezel that takes
// the screen's shape, turned with the phone (bezel.go), as large as room
// allows, never lower than phoneFloor. Its outline says who has the phone,
// in the colors of the requests' cards.
func (a *app) bezel(m *mirror, dev *mg.Memo[gateway.DeviceView], room mg.Reader[mg.Size], ctl *mg.Memo[control], o screenOpt) {
	type fit struct{ w, h, outer, inner float32 }
	f := mg.NewMemo(func() fit {
		aspect := m.aspect(dev.Get())
		r := room.Get()
		ph := min(r.Height, (r.Width-2*bezelPad)/aspect+2*bezelPad)
		ph = max(ph, phoneFloor)
		sw := (ph - 2*bezelPad) * aspect
		outer, inner := bezelRadius(bezelOf(dev.Get()), sw, ph-2*bezelPad, bezelPad)
		return fit{sw + 2*bezelPad, ph, outer, inner}
	})
	o.radius = func() float32 { return f.Get().inner }
	ring := func() s.Attr {
		c := ctl.Get()
		switch {
		case c.holding():
			return ringHold
		case c.state == ctlAnswer:
			return ringAnswer
		case c.state == ctlWaiting && !c.left:
			return ringWaiting
		}
		// The phone's metal edge, which keeps a dark phone apart from a
		// dark page.
		return ringRim
	}
	mg.Box().Style(bezelStyle, s.Width(func() float32 { return f.Get().w }), s.Height(func() float32 { return f.Get().h }),
		s.Radius(func() float32 { return f.Get().outer }), s.Dynamic(ring)).
		Label(func() string { return locales.PhoneScreenLabel(dev.Get().Info.Name) }).Children(func() {
		a.mirrorView(m, dev, o)
	})
}

var (
	bezelStyle = s.Of(s.NoShrink(true), s.Background(pal.phone), s.Padding(bezelPad))
	liftLo     = s.BoxShadow{Y: 2, Blur: 6, Color: pal.shadowLo}
	liftHi     = s.BoxShadow{Y: 18, Blur: 44, Color: pal.shadowHi}
	ringHold   = s.Shadow(liftLo, liftHi, s.BoxShadow{Spread: 2, Color: pal.ink2})
	ringAnswer = s.Shadow(liftLo, liftHi, s.BoxShadow{Spread: 2, Color: pal.amberEdge})
	// ringWaiting is the outline while a handoff waits for the person.
	ringWaiting = s.Shadow(liftLo, liftHi, s.BoxShadow{Spread: 2, Color: pal.accent})
	ringRim     = s.Shadow(liftLo, liftHi, s.BoxShadow{Spread: 1, Color: pal.rim})
)

// keepAgentScreen keeps the agent's display of phone id wanted live while
// the screen it shows is to be the agent's (sc).
func (a *app) keepAgentScreen(id string, sc *mg.Memo[screenShown]) {
	mg.DynamicOn(func() string {
		if x := sc.Get(); x.agent {
			return x.task
		}
		return ""
	}, func(task string) {
		if task != "" {
			a.useMirror(a.agentMirror(id, task), func() mirrorWant { return wantLive })
		}
	})
}

// phoneDock is the keys under the phone: Back, Home and Recents on
// Android, Home on iPhone, after the switch between the agent's screen and
// the phone's own; then ⋯.
func (a *app) phoneDock(dev *mg.Memo[gateway.DeviceView], task *mg.Memo[*gateway.TaskView], sc *mg.Memo[screenShown], agentShown *mg.Memo[bool]) {
	id := dev.Peek().Info.ID
	mg.Row().Style(phoneDockStyle).Children(func() {
		mg.Show(func() bool { return sc.Get().bg && (agentShown.Get() || a.phoneChosen(id, task.Get())) }, func() {
			which := mg.NewSignal(1)
			mg.Watch(func() int {
				if agentShown.Get() {
					return 0
				}
				return 1
			}, func(v, _ int) { which.Set(v) })
			agent := agentOrTheAgent(task.Peek())
			segmented(which, locales.PhoneAgentScreen(agent), locales.PhonePhoneScreen()).Label(locales.PhoneShowOnMirror()).
				OnChange(func() {
					if t := task.Peek(); t != nil {
						chosen := ""
						if which.Peek() == 1 {
							chosen = t.ID
						}
						a.choosePhone(id, chosen)
					}
				})
			dockSeparator()
		})
		off := func() string {
			if agentShown.Get() {
				// Keys act on the phone's own screen, not the agent's.
				return locales.PhoneKeysAgentScreen(agentOrTheAgent(task.Get()))
			}
			return ""
		}
		a.phoneKeys(dev, dockKey, off)
		dockSeparator()
		a.moreControls(dev)
	})
}

var phoneDockStyle = s.Of(s.Height(dockHeight), s.NoShrink(true), s.Padding(sp1), s.Gap(2), s.Align(s.Center), s.Radius(rCard),
	s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line),
	s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: pal.shadowLo}, s.BoxShadow{Y: 4, Blur: 14, Color: pal.lift}))

// phoneKeys are the phone's keys, size DIPs wide: Back, Home and Recents
// on Android, Home on an iPhone or iPad. off, while it says something,
// turns them off and says why.
func (a *app) phoneKeys(dev *mg.Memo[gateway.DeviceView], size float32, off func() string) {
	id := dev.Peek().Info.ID
	key := func(ic *mg.SVG, label string, k driver.Key) {
		tip := func() string { return nonEmpty(off(), label) }
		mg.ButtonBase().Label(label).Tooltip(tip).Disabled(func() bool { return off() != "" }).DimDisabled(false).
			Style(keyStyle, s.Width(size), s.Height(size-4)).
			OnClick(func() { a.call(id, locales.PhonePressKey(label), func() error { return a.api.Key(id, k) }) }).
			Children(func() { mg.Icon(ic).Style(s.FontSize(iconLarge)) })
	}
	ios := dev.Peek().Info.Platform == driver.IOS
	if !ios {
		key(icBack, locales.PhoneKeyBack(), driver.KeyBack)
	}
	key(icHome, locales.PhoneKeyHome(), driver.KeyHome)
	if !ios {
		key(icRecents, locales.PhoneKeyRecents(), driver.KeyRecents)
	}
}

var keyStyle = s.Of(s.Radius(rControl), s.Align(s.Center), s.Justify(s.Center), s.TextColor(pal.ink2), fade,
	s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)), s.Disabled(s.TextColor(pal.ink3), s.Background(s.Transparent)))

// The stage: the room around the phone, the gap between the banner, the
// phone and its keys, the dock of keys under it, and the least height of
// the phone with its bezel, which a window too small for it cuts.
const (
	stagePad   = sp5
	stageGap   = sp4
	dockKey    = 36 // a key's width; its height is 4 less
	dockHeight = dockKey - 4 + 2*sp1 + 2
	phoneFloor = 240
)

// dockSeparator parts the dock's groups of keys.
func dockSeparator() {
	mg.Box().Style(s.Width(1), s.Height(18), s.Background(pal.line2), s.Margin(0, sp1))
}

// moreControls is the ⋯ button under the mirror and its popover.
func (a *app) moreControls(dev *mg.Memo[gateway.DeviceView]) {
	id := dev.Peek().Info.ID
	open := mg.NewSignal(false)
	a.phoneWiFiOf(id) // read before the menu opens, which may offer to move it to Wi-Fi
	b := mg.ButtonBase().Label(locales.PhoneMoreControls()).Tooltip(locales.PhoneMoreControls()).
		Style(keyStyle, s.Width(dockKey), s.Height(dockKey-4), s.When(open.Get, s.Background(pal.bg3), s.TextColor(pal.ink))).
		OnClick(func() { open.Set(!open.Peek()) }).Children(func() { mg.Icon(icMore).Style(s.FontSize(iconLarge)) })
	close := func() { open.Set(false) }
	mg.PopoverBase(b, open, func(panel mg.Element) {
		panel.Style(popPanel, s.Width(300))
		menuItem(icCamera, locales.PhoneTakeScreenshot(), s.Color{}).OnClick(func() {
			close()
			a.saveScreenshot(a.mirrorOf(id, false), dev.Peek().Info.Name)
		})
		menuItem(icWindow, locales.PhoneOpenWindow(), s.Color{}).OnClick(func() {
			close()
			a.openPhoneWindow(id)
		})
		menuItem(icCheckup, locales.PhoneCheckup(), s.Color{}).OnClick(func() {
			close()
			a.openCheckup(dev.Peek())
		})
		a.phoneWiFiMenu(id, close)
		menuItem(icVideo, locales.PhoneRecordScreen(), pal.ink3).Disabled(true).Tooltip(locales.PhoneRecordScreenTooltip())
		a.rotateMenu(dev, close)
		mg.Box().Style(menuLine)
		mg.Row().Style(s.Gap(sp3), s.Padding(sp2, 10), s.Align(s.Center)).Children(func() {
			can := func() bool { return dev.Get().Features.Background }
			mg.Dynamic(func() {
				if can() {
					menuText(icLayer, locales.PhoneWorkInBackground(), locales.PhoneBackgroundDesc(), pal.ink)
				} else {
					menuText(icLayer, locales.PhoneWorkInBackground(), locales.PhoneBackgroundUnsupported(), pal.ink3)
				}
			})
			on, flipped := a.backgroundSwitch(dev)
			toggle(on, locales.PhoneWorkInBackground()).Disabled(func() bool { return !can() }).OnChange(flipped)
		})
		a.windowMenuRow(dev)
		if a.canPause() || a.canRemove() {
			mg.Box().Style(menuLine)
		}
		a.pauseMenuItem(dev, close)
		if a.canRemove() {
			menuItem(icDelete, locales.RemovePhoneMenu(), pal.red).OnClick(func() {
				close()
				a.askRemove(dev.Peek())
			})
		}
	}, mg.Placement{Offset: sp2})
}

// saveScreenshot writes the mirror's last picture to the Desktop (or the
// home folder) as a PNG marked as sRGB, as the phones mark their own.
func (a *app) saveScreenshot(m *mirror, name string) {
	pic, turn := m.lastPicture()
	if pic == nil {
		a.toast(locales.PhoneNoPicture())
		return
	}
	dir, err := mygo.App.Path(mygo.PathDesktop)
	if err != nil || dir == "" {
		dir, _ = os.UserHomeDir()
	}
	now := time.Now()
	path := filepath.Join(dir, locales.PhoneScreenshotName(name, now.Format("2006-01-02"), now.Format("15.04.05"))+".png")
	a.async.Go(func() {
		img := turnRGBA(pic.RGBA(), turn)
		f, err := os.Create(path)
		if err == nil {
			err = pngsrgb.Encode(f, img)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		a.post(func() {
			if err != nil {
				a.toast(locales.PhoneScreenshotFailed(err.Error()))
			} else {
				a.toast(locales.PhoneScreenshotSaved(filepath.Base(path)))
			}
		})
	})
}

// reconnect opens Add phone at the steps for the phone's kind, following
// the phone for an iPhone, rather than at the choice of kind.
func (a *app) reconnect(d gateway.DeviceView) {
	switch {
	case d.Info.Virtual && a.launcher() != nil:
		a.addPhone(addVirtual, "")
	case d.Info.Platform == driver.IOS:
		a.addPhone(addIPhone, d.Info.ID)
	case d.Info.Platform == driver.Android:
		a.addPhone(addAndroid, "")
	default:
		a.addPhone(addChoose, "")
	}
}

// tileStill reports whether a phone's tile in All phones shows the
// phone's last picture instead of its live screen: an iPhone that no task
// runs on and the person does not hold. While a view of an iPhone's
// display stream is open, iOS shows screen sharing and never locks the
// phone by itself, so All phones, Automan's home page, would keep an idle
// iPhone awake for as long as it shows. An Android phone's tile stays
// live: its stream (scrcpy, which does not turn the screen on) costs the
// phone nothing, and the phone sleeps and locks as usual. So does an
// iPhone the person keeps live in Settings › Phones (liveIdle),
// and its page while it is locked. A phone's own window that shows it live
// keeps its one stream open anyway. Followed.
func (a *app) tileStill(d gateway.DeviceView, t *gateway.TaskView) bool {
	if d.Info.Platform != driver.IOS || d.Status == gateway.DeviceInControl || a.liveIdle(d.Info.ID) {
		return false
	}
	if t != nil && running(t.State) {
		return false
	}
	_, handoff := a.handoffFor(d.Info.ID)
	return !handoff
}

// pageLookFor is how long a locked iPhone's page, or an idle iPhone's
// tile, stays live after the pointer leaves or the last input, so manual
// unlocking works without flapping the stream on brief pointer passes.
const pageLookFor = 10 * time.Second

// look follows the person looking at a screen: the pointer on it, or the
// pointer or their input on it less than pageLookFor ago.
type look struct {
	on     *mg.Signal[bool]
	recent *mg.Signal[int]
	c      *mg.Context
	stop   func()
}

func newLook() *look {
	l := &look{on: mg.NewSignal(false), recent: mg.NewSignal(0), c: mg.Current(), stop: func() {}}
	mg.OnCleanup(func() { l.stop() })
	return l
}

// hover takes the pointer coming onto the screen and leaving it.
func (l *look) hover(in bool) {
	l.on.Set(in)
	if !in {
		l.input()
	}
}

// input takes the person's input on the screen.
func (l *look) input() {
	l.stop()
	l.recent.Set(l.recent.Peek() + 1)
	n := l.recent.Peek()
	l.stop = l.c.After(pageLookFor, func() {
		if l.recent.Peek() == n {
			l.recent.Set(-n)
		}
	})
}

// looking reports whether the person looks at the screen; followed.
func (l *look) looking() bool { return l.on.Get() || l.recent.Get() > 0 }

// pageStill reports whether the phone's page shows a still picture instead
// of a live stream: a locked iPhone matching tileStill, with no unlock
// from this computer pending and no recent pointer or input on it. This
// lets a woken lock screen turn off instead of staying lit. Followed.
func (a *app) pageStill(d gateway.DeviceView, t *gateway.TaskView, l *look) bool {
	return d.Status == gateway.DeviceLocked && !a.phone.unlocks.Get()[d.Info.ID] && a.tileStill(d, t) && !l.looking()
}

// offlineIcon is what stands for an offline phone: its screen for a
// virtual one, a cable for one last seen over USB, and no Wi-Fi for one
// last seen over the network.
func offlineIcon(d gateway.DeviceView) *mg.SVG {
	switch {
	case d.Info.Virtual:
		return icMonitor
	case d.Info.Connection == "usb":
		return icCable
	}
	return icWifiOff
}
