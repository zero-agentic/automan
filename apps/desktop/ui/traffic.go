package ui

import (
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/traffic"
)

// Read network traffic (docs/notes/traffic-capture.md): a switch per phone
// in Settings › Phones, off by default, that lets agents read the web
// requests the phone makes during their tasks (phone_traffic), through
// Automan's own proxy. With it on, the person can open the phone's setup:
// the proxy setup link (a PAC file), Automan's certificate, the steps on the
// phone and how to undo them, the hosts Automan never decrypts, and on
// Android the switch that routes the phone through its cable. The gateway
// serves the setup files whenever the switch is on, so opening the setup
// changes nothing there.

// trafficSetter is the gateway's part of it.
type trafficSetter interface {
	SetTraffic(deviceID string, on bool) error
	Traffic(deviceID string) bool
}

// trafficSetuper is the gateway's part of the setup.
type trafficSetuper interface {
	TrafficSetup(deviceID string) (gateway.TrafficSetup, error)
	SetTrafficRoute(deviceID string, on bool) error
	SetTrafficBlocklist(deviceID string, hosts []string) ([]string, error)
}

// trafficRow is a phone's "Read network traffic", the default or its own
// on or off, and, with it on, the phone's setup. What the gateway says of
// the phone is read off the main thread as the row shows, again every
// listRefresh, and after a default changes.
func (v *settingsView) trafficRow(d *mg.Store[gateway.DeviceView], last bool) {
	a := v.a
	ts := a.api.(trafficSetter)
	id := d.Peek().Info.ID
	on, busy := mg.NewSignal(false), mg.NewSignal(false)
	seq := 0
	read := func() {
		if !busy.Peek() {
			readOff(a, &seq, func() bool { return ts.Traffic(id) }, func(v bool) {
				if !busy.Peek() {
					on.Set(v)
				}
			})
		}
	}
	readWhileShown(read)
	type follows struct{ def, own bool }
	mg.Watch(func() follows {
		return follows{a.phone.prefs.Get().defaults.Traffic, a.ownsSetting(id, gateway.SettingTraffic)}
	}, func(follows, follows) { read() })
	// change runs a change in the gateway, then shows what it kept, after
	// an error too.
	change := func(set func() error) {
		if busy.Peek() {
			return // the gateway is still at the last change
		}
		busy.Set(true)
		name := d.Peek().Info.Name
		a.async.Go(func() {
			err := set()
			now := ts.Traffic(id)
			a.post(func() {
				busy.Set(false)
				on.Set(now)
				if err != nil {
					a.toast(locales.TrafficChangeFailed(name, err.Error()))
				}
			})
		})
	}
	_, canSetup := a.api.(trafficSetuper)
	ownChoiceRow(locales.TrafficTitle(), locales.TrafficDesc(), last && !canSetup,
		func() string { return onOffWord(a.phone.prefs.Get().defaults.Traffic) },
		func() ownChoice { return ownChoiceOf(a.ownsSetting(id, gateway.SettingTraffic), on.Get()) },
		func(c ownChoice) {
			if c == choiceDefault {
				if pd, ok := a.api.(phoneDefaulter); ok {
					change(func() error { return pd.FollowDefault(id, gateway.SettingTraffic) })
				}
				return
			}
			change(func() error { return ts.SetTraffic(id, c == choiceOn) })
		})
	if !canSetup {
		return
	}
	mg.Show(on, func() {
		open := mg.NewSignal(false)
		groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), false).Children(func() {
			rowWords(mg.Column(), locales.TrafficSetupTitle(), locales.TrafficSetupDesc())
			button("", btnOpt{small: true}).Label(func() string { return trafficSetupLabel(open.Get()) }).
				OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
				mg.Text(func() string { return trafficSetupLabel(open.Get()) }).Style(s.NoWrap(true))
			})
		})
		mg.Show(open, func() { v.trafficSetup(d, last) })
	})
}

// trafficSetupLabel is the button that shows or hides the setup.
func trafficSetupLabel(open bool) string {
	if open {
		return locales.TrafficSetupHide()
	}
	return locales.TrafficSetupShow()
}

// trafficSetup is the open setup: the proxy setup link, the certificate,
// the steps on the phone and how to undo them, Never decrypt and, on
// Android, the cable route. It reads the gateway again every listRefresh
// while it shows: where the proxy listens follows the phone's networks,
// which send no event.
func (v *settingsView) trafficSetup(d *mg.Store[gateway.DeviceView], last bool) {
	a := v.a
	ts := a.api.(trafficSetuper)
	dv := d.Peek()
	id, android := dv.Info.ID, dv.Info.Platform == driver.Android
	type read struct {
		st   gateway.TrafficSetup
		have bool
	}
	setup := mg.NewSignalFunc(read{}, func(x, y read) bool { return x.have == y.have && reflect.DeepEqual(x.st, y.st) })
	st := func() gateway.TrafficSetup { return setup.Get().st }
	seq := 0
	reread := func() {
		readOff(a, &seq, func() read {
			st, err := ts.TrafficSetup(id)
			return read{st, err == nil}
		}, setup.Set)
	}
	readWhileShown(reread)
	// routing and blocking are a SetTrafficRoute and a SetTrafficBlocklist
	// under way.
	routing, blocking := mg.NewSignal(false), mg.NewSignal(false)
	change := func(busy *mg.Signal[bool], edit func(*gateway.TrafficSetup), set func() error, failed func(name, err string) string) {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		if r := setup.Peek(); r.have {
			edit(&r.st)
			setup.Set(r)
		}
		name := d.Peek().Info.Name
		a.async.Go(func() {
			err := set()
			a.post(func() {
				busy.Set(false)
				reread()
				if err != nil {
					a.toast(failed(name, err.Error()))
				}
			})
		})
	}
	setBlocklist := func(hosts []string) {
		change(blocking, func(st *gateway.TrafficSetup) { st.Blocklist = hosts }, func() error {
			_, err := ts.SetTrafficBlocklist(id, hosts)
			return err
		}, locales.TrafficBlockFailed)
	}

	pac := func() string { return st().PACURL }
	cert := func() string { return st().CertURL }
	mg.Show(func() bool { return pac() != "" }, func() {
		copyRow(locales.TrafficPACURL(), pac, locales.TrafficCopyPACURL(), locales.TrafficCopiedPACURL(), false)
	})
	mg.Show(func() bool { return cert() != "" }, func() {
		copyRow(locales.TrafficCertificate(), cert, locales.TrafficCopyCertURL(), locales.TrafficCopiedCertURL(), false)
	})
	groupRow(mg.Column().Style(s.Gap(sp2)), false).Children(func() {
		note := func() string {
			r := setup.Get()
			switch {
			case !r.have:
				return locales.TrafficSetupReading()
			case r.st.Problem != "":
				return trafficProblem(r.st, d.Peek().Info.Name)
			case r.st.PACURL == "" && !r.st.Routed:
				return locales.TrafficSetupWaiting()
			}
			return ""
		}
		mg.Show(func() bool { return note() != "" }, func() {
			mg.Text(note).Style(secondary, s.LineHeight(1.4))
		})
		mg.Show(func() bool { return st().CARenewed }, func() {
			mg.Text(locales.TrafficCARenewed()).Style(secondary, s.LineHeight(1.4), s.TextColor(pal.amber)).Role(mg.RoleStatus)
		})
		ca := func() string {
			st := st()
			if st.CAName == "" {
				return ""
			}
			info := locales.TrafficCAInfo(st.CAName, st.Fingerprint)
			if !st.CAExpires.IsZero() {
				info += " " + locales.TrafficCAExpires(st.CAExpires.Local().Format("2006-01-02"))
			}
			return info
		}
		mg.Show(func() bool { return ca() != "" }, func() {
			mg.Text(ca).Style(secondary, s.LineHeight(1.4)).Selectable()
		})
		steps, remove := locales.TrafficStepsIOS(), locales.TrafficRemoveIOS()
		if android {
			steps, remove = locales.TrafficStepsAndroid(), locales.TrafficRemoveAndroid()
		}
		mg.Text(steps).Style(s.FontSize(fsSmall), s.LineHeight(1.5))
		if android {
			mg.Text(locales.TrafficAndroidAppsWarning()).Style(secondary, s.LineHeight(1.4))
		}
		mg.Text(locales.TrafficOutsideTasks()).Style(secondary, s.LineHeight(1.4))
		mg.Text(remove).Style(secondary, s.LineHeight(1.4))
	})
	canRoute := func() bool { return android && st().CanRoute }
	mg.DynamicOn(canRoute, func(route bool) {
		v.trafficBlockRows(st, blocking, setBlocklist, last && !route)
		if !route {
			return
		}
		on := mg.NewSignal(false)
		mg.Watch(func() bool { return st().Route }, func(x, _ bool) { on.Set(x) })
		desc := func() string {
			return locales.TrafficRouteDesc(strconv.Itoa(trafficPortOf(st()))) + " " + locales.TrafficRouteStranded()
		}
		groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), last).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(locales.TrafficRouteTitle()).Style(s.FontWeight(fwMedium))
				mg.Text(desc).Style(secondary, s.LineHeight(1.4))
			})
			toggle(on, locales.TrafficRouteTitle()).OnChange(func() {
				want := on.Peek()
				change(routing, func(st *gateway.TrafficSetup) { st.Route = want },
					func() error { return ts.SetTrafficRoute(id, want) }, locales.TrafficRouteChangeFailed)
			})
		})
	})
}

// trafficBlockRows are Never decrypt: the hosts the person added, and a
// field to add one.
func (v *settingsView) trafficBlockRows(st func() gateway.TrafficSetup, busy *mg.Signal[bool], set func(hosts []string), last bool) {
	typed, bad := mg.NewSignal(""), mg.NewSignal("")
	hosts := mg.NewMemoFunc(func() []string { return st().Blocklist }, slices.Equal)
	add := func() {
		if busy.Peek() {
			return
		}
		text := strings.TrimSpace(typed.Peek())
		if text == "" {
			return
		}
		h := traffic.CleanHost(text)
		if h == "" || !strings.Contains(h, ".") {
			bad.Set(text)
			return
		}
		bad.Set("")
		typed.Set("")
		if list := hosts.Peek(); !slices.Contains(list, h) {
			set(append(slices.Clone(list), h))
		}
	}
	groupRow(mg.Column().Style(s.Gap(sp2)), last).Children(func() {
		mg.Text(locales.TrafficBlockTitle()).Style(s.FontWeight(fwMedium))
		mg.Text(locales.TrafficBlockDesc()).Style(secondary, s.LineHeight(1.4))
		mg.For(hosts, func(h string) string { return h }, func(h string) {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(h).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Selectable()
				iconButton(icX, locales.TrafficBlockRemove(h), locales.TrafficBlockRemove(h), busy).OnClick(func() {
					set(slices.DeleteFunc(slices.Clone(hosts.Peek()), func(x string) bool { return x == h }))
				})
			})
		})
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.TextInput(typed).Placeholder("bank.example.com").OnSubmit(add).Label(locales.TrafficBlockLabel()).Style(s.Grow(1))
			button(locales.TrafficBlockAdd(), btnOpt{small: true}).Disabled(busy).OnClick(add)
		})
		mg.Show(func() bool { return bad.Get() != "" }, func() {
			mg.Text(func() string { return locales.TrafficBlockInvalid(bad.Get()) }).
				Style(s.FontSize(fsSmall), s.TextColor(pal.amber)).Role(mg.RoleStatus)
		})
	})
}

// trafficPortOf is the port the phone's proxy is set to over its cable,
// or else the port the proxy listens at, from its addresses.
func trafficPortOf(st gateway.TrafficSetup) int {
	if st.Routed && st.RoutePort > 0 {
		return st.RoutePort
	}
	for _, addr := range st.Proxies {
		if _, port, err := net.SplitHostPort(addr); err == nil {
			if n, err := strconv.Atoi(port); err == nil {
				return n
			}
		}
	}
	return gateway.TrafficPort
}

// trafficProblem says a TrafficSetup.Problem in the person's words.
func trafficProblem(st gateway.TrafficSetup, phone string) string {
	switch st.Problem {
	case gateway.TrafficListenFailed:
		host, port, err := net.SplitHostPort(st.ProblemAddr)
		if err != nil {
			host, port = st.ProblemAddr, strconv.Itoa(gateway.TrafficPort)
		}
		return locales.TrafficProblemListenFailed(port, host, phone)
	case gateway.TrafficRouteListenFailed:
		return locales.TrafficProblemRouteListenFailed(phone)
	case gateway.TrafficNoCA:
		return locales.TrafficProblemNoCA()
	case gateway.TrafficRouteFailed:
		return locales.TrafficProblemRouteFailed(phone)
	case gateway.TrafficRouteBusy:
		return locales.TrafficProblemRouteBusy(phone)
	}
	return locales.TrafficProblemNoAddress(phone)
}
