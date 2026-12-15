package ui

import (
	"context"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Add phone › Virtual phone: the iOS Simulators and Android emulators on
// this computer (gateway.VirtualPhones). The person starts one here, and
// Automan uses it as a phone once it runs. Agents have no tool for this.

// virtualLauncher is a gateway that lists, starts and shuts down virtual
// phones (gateway.VirtualPhones).
type virtualLauncher interface {
	VirtualPhones(ctx context.Context) ([]driver.VirtualPhones, error)
	StartVirtual(ctx context.Context, platform driver.Platform, id string) error
	StopVirtual(ctx context.Context, platform driver.Platform, id string) error
}

// virtList is the virtual phones as last listed.
type virtList struct {
	list   []driver.VirtualPhones
	err    string    // why the last listing failed
	at     time.Time // when the listing shown began
	loaded bool
}

// virtAct is a Start or Shut down the person clicked.
type virtAct struct {
	op   string    // "start" or "stop"
	done time.Time // when the gateway answered; zero while it works
	err  string
}

// virtualRows is how many virtual phones of a platform show before Show
// all.
const virtualRows = 6

// virtualBoot is how long a virtual phone that started shows Starting…
// while it runs but Automan does not use it yet, as an emulator booting.
const virtualBoot = 3 * time.Minute

// virtualEvery is how often the virtual phones are listed while they show.
const virtualEvery = 2 * time.Second

func virtKey(pf driver.Platform, id string) string { return string(pf) + "/" + id }

// launcher returns the gateway's virtual phones, nil when it has none.
func (a *app) launcher() virtualLauncher {
	l, _ := a.api.(virtualLauncher)
	return l
}

// pollVirtual lists the virtual phones off the main thread every
// virtualEvery while the component making it shows, and at once after a
// Start or Shut down.
func (a *app) pollVirtual(l virtualLauncher) {
	type answer struct {
		list  []driver.VirtualPhones
		err   error
		asked time.Time
	}
	again := poll(a, virtualEvery, func(ctx context.Context) answer {
		asked := time.Now()
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		list, err := l.VirtualPhones(ctx)
		return answer{list, err, asked}
	}, func(r answer) {
		v := a.link.virt.Peek()
		v.at, v.loaded = r.asked, true
		if r.err != nil {
			v.err = r.err.Error()
		} else {
			v.list, v.err = r.list, ""
		}
		a.link.virt.Set(v)
	})
	onChange(a.link.virtKick.Get, again)
}

func (v *addView) virtual() {
	a := v.a
	detail := locales.AddVirtualDetailPC()
	if guideOS == "darwin" {
		detail = locales.AddVirtualDetailMac()
	}
	heading(locales.AddVirtualTitle(), detail)
	l := a.launcher()
	if l == nil {
		return
	}
	a.pollVirtual(l)
	mg.DynamicOn(func() int {
		switch st := a.link.virt.Get(); {
		case !st.loaded:
			return 0
		case len(st.list) == 0 && st.err != "":
			return 1
		}
		return 2
	}, func(k int) {
		switch k {
		case 0:
			statusBox(func() {
				spinner()
				mg.Text(locales.AddVirtualLooking())
			})
		case 1:
			statusBox(func() {
				mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amberDot), s.NoShrink(true))
				statusText(func() string { return locales.AddVirtualListFailed(a.link.virt.Get().err) })
			})
		default:
			// iOS first.
			platforms := mg.NewMemoFunc(func() []driver.Platform {
				var out []driver.Platform
				for _, vp := range a.link.virt.Get().list {
					out = append(out, vp.Platform)
				}
				slices.SortStableFunc(out, func(x, y driver.Platform) int {
					switch {
					case x == y || x != driver.IOS && y != driver.IOS:
						return 0
					case x == driver.IOS:
						return -1
					}
					return 1
				})
				return out
			}, slices.Equal)
			mg.For(platforms, func(pf driver.Platform) driver.Platform { return pf }, a.virtualSection)
		}
	})
}

// virtualSection is one platform's virtual phones, or what the computer
// lacks for them.
func (a *app) virtualSection(pf driver.Platform) {
	section := mg.NewMemoFunc(func() driver.VirtualPhones {
		for _, vp := range a.link.virt.Get().list {
			if vp.Platform == pf {
				return vp
			}
		}
		return driver.VirtualPhones{Platform: pf}
	}, func(x, y driver.VirtualPhones) bool {
		return x.Missing == y.Missing && x.Detail == y.Detail && x.Where == y.Where && slices.Equal(x.Phones, y.Phones)
	})
	all := mg.NewSignal(false)
	phones := mg.NewMemoFunc(func() []driver.VirtualPhone {
		ps := section.Get().Phones
		if len(ps) > virtualRows && !all.Get() {
			ps = ps[:virtualRows]
		}
		return ps
	}, slices.Equal)
	title := locales.AddVirtualAndroid()
	if pf == driver.IOS {
		title = locales.AddVirtualIOS()
	}
	mg.Column().Style(s.Gap(8)).Label(title).Children(func() {
		mg.Text(title).Style(eyebrow)
		mg.Show(func() bool { return virtualMissing(section.Get()) != "" }, func() {
			mg.Row().Style(statusStyle, s.Align(s.Start)).Role(mg.RoleStatus).Children(func() {
				mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amberDot), s.NoShrink(true), s.MarginTop(1))
				statusText(func() string { return virtualMissing(section.Get()) }).Style(s.FontSize(fsBody))
			})
		}, func() {
			first := mg.NewMemo(func() string {
				if ps := phones.Get(); len(ps) > 0 {
					return ps[0].ID
				}
				return ""
			})
			group().Children(func() {
				// A phone's row is made anew as the listing changes it.
				mg.For(phones, func(v driver.VirtualPhone) driver.VirtualPhone { return v }, func(v driver.VirtualPhone) {
					a.virtualRow(pf, v, first)
				})
			})
			mg.Show(func() bool { return len(section.Get().Phones) > virtualRows && !all.Get() }, func() {
				mg.Row().Children(func() {
					linkButton(locales.AddVirtualShowAll(len(section.Peek().Phones))).OnClick(func() { all.Set(true) })
				})
			})
			if pf == driver.IOS {
				mg.Text(locales.AddVirtualHelperNote()).Style(secondary)
			}
		})
	})
}

// virtualMissing puts into words why a platform has no virtual phones to
// show; "" when it has some.
func virtualMissing(vp driver.VirtualPhones) string {
	switch vp.Missing {
	case "":
	case "xcode":
		return locales.AddVirtualNoXcode()
	case "android_sdk":
		return locales.AddVirtualNoSDK()
	case "emulator":
		return locales.AddVirtualNoEmulator(vp.Where)
	default:
		return vp.Detail
	}
	switch {
	case len(vp.Phones) > 0:
		return ""
	case vp.Detail != "":
		return locales.AddVirtualListFailed(vp.Detail)
	case vp.Platform == driver.IOS:
		return locales.AddVirtualNoSimulators()
	default:
		return locales.AddVirtualNoAVDs()
	}
}

// virtState is where a virtual phone's row stands: what the person did to
// it, and what Automan makes of it.
type virtState struct {
	act                           virtAct
	acted                         bool
	inAutoman, starting, stopping bool
}

// virtStateOf follows where a virtual phone stands. An act waits until a
// listing that began after the gateway answered shows what it did.
func (a *app) virtStateOf(pf driver.Platform, v driver.VirtualPhone) *mg.Memo[virtState] {
	return mg.NewMemo(func() virtState {
		act, acted := a.link.virtActs.Get()[virtKey(pf, v.ID)]
		at := a.link.virt.Get().at
		st := virtState{act: act, acted: acted}
		if v.DeviceID != "" {
			for _, d := range a.devices.Get() {
				if d.Info.ID == v.DeviceID && d.Info.State != driver.StateOffline {
					st.inAutoman = true
				}
			}
		}
		waiting := acted && act.err == "" && (act.done.IsZero() || !at.After(act.done))
		started := acted && act.op == "start" && act.err == ""
		st.starting = v.Starting || started && waiting ||
			started && v.Running && !st.inAutoman && time.Since(act.done) < virtualBoot
		st.stopping = acted && act.op == "stop" && waiting
		return st
	})
}

// virtualRow is one virtual phone: its name, what it is, and Start, Use,
// Open or Shut down.
func (a *app) virtualRow(pf driver.Platform, v driver.VirtualPhone, first *mg.Memo[string]) {
	st := a.virtStateOf(pf, v)
	row := mg.Row().Style(s.Gap(sp3), s.Padding(10, sp4), s.MinHeight(52), s.Align(s.Center)).Role(mg.RoleListItem).Label(v.Name)
	// The line between rows is inset from both sides, as a group's.
	row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
		if first.Peek() != v.ID {
			pt.Fill(mg.Rect{X: r.X + sp4, Y: r.Y, W: r.W - 2*sp4, H: 1}, pal.line, 0)
		}
	})
	mg.Effect(func() {
		first.Get()
		row.Repaint()
	})
	row.Children(func() {
		ic := icAndroid
		if pf == driver.IOS {
			ic = icIphone
		}
		mg.Icon(ic).Style(s.FontSize(iconLarge), s.TextColor(pal.ink2), s.NoShrink(true))
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(v.Name).Style(s.FontWeight(fwSemibold))
			mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if v.Running {
					dot(pal.green, still)
				}
				mg.Text(virtualLine(pf, v)).Style(secondary)
			})
			mg.Dynamic(func() {
				x := st.Get()
				switch {
				case v.Unavailable != "" && !v.Running:
					mg.Text(locales.AddVirtualCantStart(v.Unavailable)).Style(s.FontSize(fsSmall), s.TextColor(pal.amber))
				case x.act.err != "":
					mg.Text(x.act.err).Style(s.FontSize(fsSmall), s.TextColor(pal.red)).Role(mg.RoleStatus)
				case v.Failed != "" && !x.starting:
					mg.Text(locales.AddVirtualStartFailed(v.Name, v.Failed)).Style(s.FontSize(fsSmall), s.TextColor(pal.red)).Role(mg.RoleStatus)
				}
			})
		})
		mg.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mg.DynamicOn(func() int {
				x := st.Get()
				switch {
				case x.stopping:
					return 1
				case x.starting:
					return 2
				case x.inAutoman:
					return 3
				case v.Running:
					return 4
				case v.Unavailable == "":
					return 5
				}
				return 0
			}, func(k int) {
				stop := func() {
					quietButton(locales.AddVirtualShutDown()).OnClick(func() { a.virtualAct(pf, v, "stop") })
				}
				switch k {
				case 1:
					spinner()
				case 2:
					spinner()
					mg.Text(locales.AddVirtualStarting()).Style(secondary)
				case 3:
					stop()
					button(locales.AddVirtualOpen(), btnOpt{kind: btnPrimary, small: true}).OnClick(func() { a.selectPhone(v.DeviceID) })
				case 4:
					stop()
					button(locales.AddVirtualUse(), btnOpt{kind: btnPrimary, small: true}).OnClick(func() { a.virtualAct(pf, v, "start") })
				case 5:
					button(locales.AddVirtualStart(), btnOpt{small: true}).OnClick(func() { a.virtualAct(pf, v, "start") })
				}
			})
		})
	})
}

// virtualLine is what a virtual phone is: "iPhone 17 · iOS 26.5 ·
// Running".
func virtualLine(pf driver.Platform, v driver.VirtualPhone) string {
	sys := "Android"
	if pf == driver.IOS {
		sys = "iOS"
	}
	s := v.Model
	if v.OSVersion != "" {
		if s != "" {
			s += " · "
		}
		s += sys + " " + v.OSVersion
	}
	if v.Running {
		if s != "" {
			s += " · "
		}
		s += locales.AddVirtualRunning()
	}
	return s
}

// setVirtAct keeps what the person did to a virtual phone.
func (a *app) setVirtAct(key string, act virtAct) {
	acts := make(map[string]virtAct, len(a.link.virtActs.Peek())+1)
	for k, v := range a.link.virtActs.Peek() {
		acts[k] = v
	}
	acts[key] = act
	a.link.virtActs.Set(acts)
}

// virtualAct starts (or uses) or shuts down a virtual phone off the main
// thread, with what failed under its row.
func (a *app) virtualAct(pf driver.Platform, v driver.VirtualPhone, op string) {
	l := a.launcher()
	if l == nil {
		return
	}
	key := virtKey(pf, v.ID)
	a.setVirtAct(key, virtAct{op: op})
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
		var err error
		if op == "stop" {
			err = l.StopVirtual(ctx, pf, v.ID)
		} else {
			err = l.StartVirtual(ctx, pf, v.ID)
		}
		cancel()
		a.post(func() {
			act := virtAct{op: op, done: time.Now()}
			switch {
			case err == nil:
			case op == "stop":
				act.err = locales.AddVirtualStopFailed(v.Name, err.Error())
			default:
				act.err = locales.AddVirtualStartFailed(v.Name, err.Error())
			}
			a.setVirtAct(key, act)
			bump(a.link.virtKick) // list them again now
		})
	})
}

// canStartVirtual reports whether a phone's page can start the virtual
// phone it is.
func (a *app) canStartVirtual(d gateway.DeviceView) bool {
	return d.Info.Virtual && a.launcher() != nil && (d.Info.VirtualID != "" || d.Info.Platform == driver.IOS)
}

// virtualID is the id a virtual phone's page starts it by: its VirtualID,
// or a Simulator's UDID.
func virtualID(d gateway.DeviceView) string { return nonEmpty(d.Info.VirtualID, d.Info.ID) }

// startVirtualPhone starts the virtual phone a phone's page shows, or has
// a booted Simulator's helper built again.
func (a *app) startVirtualPhone(d gateway.DeviceView) {
	a.virtualAct(d.Info.Platform, driver.VirtualPhone{ID: virtualID(d), Name: d.Info.Name}, "start")
}

// startVirtualButton is Start on the page of a virtual phone that is not
// running, then Starting… until it runs, virtualBoot passes or a listing
// says it quit while it started.
func (a *app) startVirtualButton(d gateway.DeviceView) {
	c := mg.Current()
	key := virtKey(d.Info.Platform, virtualID(d))
	type state struct {
		starting bool
		err      string
	}
	// now moves on as a start's time to boot runs out.
	now := mg.NewSignal(time.Now())
	st := mg.NewMemo(func() state {
		act, acted := a.link.virtActs.Get()[key]
		list := a.link.virt.Get()
		starting := acted && act.op == "start" && act.err == "" && (act.done.IsZero() || now.Get().Sub(act.done) < virtualBoot)
		failed := ""
		if v, ok := listedVirtual(list.list, d.Info.Platform, virtualID(d)); ok && acted && !act.done.IsZero() && list.at.After(act.done) && !v.Starting && !v.Running {
			starting, failed = false, v.Failed
		}
		switch {
		case acted && act.err != "":
			return state{starting: starting, err: act.err}
		case failed != "":
			return state{starting: starting, err: locales.AddVirtualStartFailed(d.Info.Name, failed)}
		}
		return state{starting: starting}
	})
	mg.Column().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		mg.DynamicOn(func() bool { return st.Get().starting }, func(starting bool) {
			if !starting {
				button(locales.AddVirtualStart(), btnOpt{kind: btnPrimary}).OnClick(func() { a.startVirtualPhone(d) })
				mg.Show(func() bool { return st.Get().err != "" }, func() {
					mg.Text(func() string { return st.Get().err }).Style(s.FontSize(fsSmall), s.TextColor(pal.red), s.TextAlign(s.Center)).
						Role(mg.RoleStatus)
				})
				return
			}
			mg.Row().Style(s.Gap(8), s.Align(s.Center)).Role(mg.RoleStatus).Children(func() {
				spinner()
				mg.Text(locales.AddVirtualStarting()).Style(secondary)
			})
			if l := a.launcher(); l != nil {
				a.pollVirtual(l)
			}
			mg.OnCleanup(c.After(virtualBoot, func() { now.Set(time.Now()) }))
		})
	})
}

// listedVirtual is the virtual phone as a listing has it.
func listedVirtual(list []driver.VirtualPhones, pf driver.Platform, id string) (driver.VirtualPhone, bool) {
	for _, vp := range list {
		if vp.Platform != pf {
			continue
		}
		for _, v := range vp.Phones {
			if v.ID == id {
				return v, true
			}
		}
	}
	return driver.VirtualPhone{}, false
}
