package ui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/tailnet"
)

// Phones away from this computer's network, through Tailscale: the Add
// phone › Android step that connects to a phone on the tailnet, the Use
// away from home row of each Android phone in Settings › Phones with the
// dialog that turns it on, and keeping the computer awake while a phone
// is connected that way.

// tailnetter is a gateway that reaches phones through Tailscale
// (gateway.Tailnet and the rest).
type tailnetter interface {
	Tailnet(ctx context.Context) (driver.TailnetStatus, error)
	ConnectTailnet(ctx context.Context, addr string) (driver.Info, error)
	Away(ctx context.Context, deviceID string) (driver.Away, error)
	SetAway(ctx context.Context, deviceID string, on bool) (driver.Away, error)
	SetAwayAt(ctx context.Context, deviceID, addr string) (driver.Away, error)
}

// tailscaleDownload is where Tailscale's apps are.
const tailscaleDownload = "https://tailscale.com/download"

// tailnetRead is what the gateway last said about Tailscale, and why the
// last reading failed.
type tailnetRead struct {
	st   driver.TailnetStatus
	have bool
	err  string
}

// tailnetEvery is how often what shows the tailnet reads it again.
const tailnetEvery = 3 * time.Second

// pollTailnet reads what the gateway says about Tailscale off the main
// thread every tailnetEvery while the component making it shows, and at
// once after a connection through it.
func (a *app) pollTailnet() {
	tn, ok := a.api.(tailnetter)
	if !ok {
		return
	}
	type read struct {
		st  driver.TailnetStatus
		err error
	}
	again := poll(a, tailnetEvery, func(ctx context.Context) read {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		st, err := tn.Tailnet(ctx)
		return read{st, err}
	}, func(r read) {
		t := a.link.tailnet.Peek()
		if r.err != nil {
			t.err = r.err.Error()
		} else {
			t = tailnetRead{st: r.st, have: true}
		}
		if !reflect.DeepEqual(t, a.link.tailnet.Peek()) {
			a.link.tailnet.Set(t)
		}
	})
	onChange(a.link.tailnetKick.Get, again)
}

// tailnetSteps is what the steps of Connect through Tailscale go by.
type tailnetSteps struct {
	state, detail, name, self string
	phones                    bool
}

// tailnet is Add phone › Android › Connect through Tailscale.
func (v *addView) tailnet() {
	a := v.a
	heading(locales.TailnetTitle(), locales.TailnetDetail())
	a.pollTailnet()
	mg.Show(func() bool { return a.link.tailnet.Get().have }, func() {
		mg.DynamicOn(func() tailnetSteps {
			st := a.link.tailnet.Get().st
			return tailnetSteps{state: st.State, detail: st.Detail, name: st.Tailnet, self: st.Self, phones: len(st.Phones) > 0}
		}, v.tailnetSteps)
		guideNote(locales.TailnetSafety())
	}, func() {
		mg.Show(func() bool { return a.link.tailnet.Get().err != "" }, func() {
			mg.DynamicOn(func() string { return a.link.tailnet.Get().err }, func(err string) {
				guideProblem(locales.TailnetReadFailed(), err)
			})
		}, func() { guideWaiting(locales.TailnetReading()) })
	})
}

func (v *addView) tailnetSteps(st tailnetSteps) {
	a := v.a
	running := st.state == driver.TailnetRunning
	here, phone, connect := guideNow, guideLater, guideLater
	if running {
		here, phone = guideDone, guideNow
		if st.phones {
			phone, connect = guideDone, guideNow
		}
	}
	guideSteps(locales.TailnetStepsLabel(), func() {
		guideRow(1, locales.TailnetStepHere(), here, func() { tailnetHere(st) })
		if running {
			// Done shows what it is connected to.
			mg.Text(locales.TailnetHereRunning(st.name, st.self)).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Margin(-8, 0, 0, 36))
		}
		guideRow(2, locales.TailnetStepPhone(), phone, func() {
			guideText(locales.TailnetPhoneSteps())
			guideNote(locales.AwayOneVPN())
			guideWaiting(locales.TailnetPhoneNone())
		})
		guideRow(3, locales.TailnetStepConnect(), connect, func() {
			guideText(locales.TailnetConnectDetail())
			phones := mg.NewMemoFunc(func() []string {
				var out []string
				for _, ph := range a.link.tailnet.Get().st.Phones {
					out = append(out, ph.Addr)
				}
				return out
			}, func(x, y []string) bool { return reflect.DeepEqual(x, y) })
			mg.For(phones, func(addr string) string { return addr }, v.tailnetPhoneRow)
		})
	})
}

// tailnetHere says what to do about Tailscale on this computer.
func tailnetHere(st tailnetSteps) {
	c := mg.Current()
	text, open, get := "", false, false
	switch st.state {
	case driver.TailnetNotInstalled:
		text, get = locales.TailnetHereNotInstalled(), true
	case driver.TailnetNeedsLogin:
		text, open = locales.TailnetHereNeedsLogin(), true
	case driver.TailnetStopped:
		text, open = locales.TailnetHereStopped(), true
	case driver.TailnetStarting:
		guideWaiting(locales.TailnetHereStarting())
		return
	default:
		text, open = locales.TailnetHereNotRunning(), true
	}
	if runtime.GOOS == "linux" && open {
		// No app to open: tailscaled runs as a service.
		text, open = locales.TailnetHereLinux("sudo tailscale up"), false
	}
	guideText(text)
	if st.detail != "" && st.state != driver.TailnetNotInstalled {
		guideNote(st.detail)
	}
	mg.Row().Style(s.Gap(10)).Children(func() {
		if get {
			button(locales.TailnetGet(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() { openURL(c, tailscaleDownload, func(error) {}) })
		}
		if open {
			button(locales.TailnetOpen(), btnOpt{small: true, kind: btnPrimary}).OnClick(openTailscale)
		}
	})
}

// openTailscale opens Tailscale's app, where the person signs in or turns
// it on.
func openTailscale() {
	path := "/Applications/Tailscale.app"
	if runtime.GOOS == "windows" {
		path = `C:\Program Files\Tailscale\tailscale-ipn.exe`
	}
	go mygo.Shell.OpenPath(path)
}

// tailnetConn is connecting to a phone on the tailnet, from its row: while
// it runs, and what went wrong, in the person's words; whether the phone's
// adb does not listen there, or the adb server cannot reach the network
// (driver.ErrPairNoNetwork).
type tailnetConn struct {
	busy           bool
	err            string
	refused, noNet bool
}

// tailnetPhoneRow is a phone on the tailnet, with what Automan can do about
// it.
func (v *addView) tailnetPhoneRow(addr string) {
	a := v.a
	ph := mg.NewMemoFunc(func() driver.TailnetPhone {
		for _, p := range a.link.tailnet.Get().st.Phones {
			if p.Addr == addr {
				return p
			}
		}
		return driver.TailnetPhone{Addr: addr}
	}, func(x, y driver.TailnetPhone) bool { return reflect.DeepEqual(x, y) })
	known := mg.NewMemo(func() string {
		if id := ph.Get().ID; id != "" {
			for _, d := range a.devices.Get() {
				if d.Info.ID == id {
					return id
				}
			}
		}
		return ""
	})
	name := func() string {
		if id := known.Get(); id != "" {
			return a.phoneName(id)
		}
		return ph.Get().Name
	}
	conn := mg.NewSignal(tailnetConn{})
	port := mg.NewSignal("")
	a.afterServerRestart(func() {
		if conn.Peek().noNet {
			conn.Set(tailnetConn{})
		}
	})
	mg.Column().Style(s.Gap(8), s.Padding(10, 12), s.Radius(10), s.BorderWidth(1), s.BorderColor(pal.line)).Children(func() {
		mg.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			mg.DynamicOn(func() bool { return ph.Get().Online }, func(on bool) {
				if on {
					dot(pal.green, still)
				} else {
					hollowDot()
				}
			})
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(name).Style(s.FontWeight(fwSemibold))
				mg.Text(func() string {
					p := ph.Get()
					switch {
					case p.Connected && p.Relayed:
						return p.Addr + " · " + locales.TailnetPhoneRelayed()
					case p.Connected:
						return p.Addr + " · " + locales.TailnetPhoneConnected()
					case p.Online:
						return p.Addr + " · " + locales.TailnetPhoneOnline()
					}
					return p.Addr + " · " + locales.TailnetPhoneOffline()
				}).Style(secondary)
			})
			mg.DynamicOn(func() int {
				p := ph.Get()
				switch {
				case conn.Get().busy:
					return 1
				case p.Connected && known.Get() != "":
					return 2
				case p.Online:
					return 3
				}
				return 0
			}, func(k int) {
				switch k {
				case 1:
					spinner()
				case 2:
					button(locales.TailnetShow(), btnOpt{small: true}).OnClick(func() { a.selectPhone(known.Peek()) })
				case 3:
					button(locales.TailnetConnect(), btnOpt{small: true, kind: btnPrimary}).
						OnClick(func() { a.connectTailnet(addr, addr, name(), conn) })
				}
			})
		})
		mg.Dynamic(func() {
			x := conn.Get()
			switch {
			case x.err == "":
			case x.refused:
				n := name()
				guideProblem(locales.TailnetNotListening(n), locales.TailnetNotListeningDetail())
				v.tailnetPortForm(addr, n, port, conn)
			case x.noNet:
				// Restart adb server…, and Connect again (adbserver.go).
				guideProblem(x.err, "")
				a.serverRestartAt()
			default:
				guideProblem(x.err, "")
			}
		})
	})
}

// tailnetPortForm connects at the port Wireless debugging shows, which a
// phone on Wi-Fi with it on takes through Tailscale too.
func (v *addView) tailnetPortForm(addr, name string, port *mg.Signal[string], conn *mg.Signal[tailnetConn]) {
	n := func() int {
		n, err := strconv.Atoi(strings.TrimSpace(port.Get()))
		if err != nil || n <= 0 || n >= 65536 {
			return 0
		}
		return n
	}
	connect := func() {
		if p := n(); p != 0 && !conn.Peek().busy {
			v.a.connectTailnet(addr, addr+":"+strconv.Itoa(p), name, conn)
		}
	}
	mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		mg.TextInput(port).Placeholder("37123").OnSubmit(connect).Label(locales.TailnetPortField()).Style(s.MaxWidth(120))
		button(locales.TailnetConnect(), btnOpt{small: true}).Label(locales.TailnetConnectPort()).
			Disabled(func() bool { return n() == 0 || conn.Get().busy }).OnClick(connect)
	})
}

// connectTailnet connects to a phone on the tailnet, at its address (with
// the port Automan sets phones up with) or at addr's port, and tells conn
// how it went.
func (a *app) connectTailnet(key, addr, name string, conn *mg.Signal[tailnetConn]) {
	tn, ok := a.api.(tailnetter)
	if !ok || conn.Peek().busy {
		return
	}
	conn.Set(tailnetConn{busy: true})
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		info, err := tn.ConnectTailnet(ctx, addr)
		var devs []gateway.DeviceView
		if err == nil {
			devs = a.api.Devices()
		}
		a.post(func() {
			bump(a.link.tailnetKick) // read the tailnet again
			if err != nil {
				conn.Set(tailnetConn{err: tailnetError(err, name), refused: errors.Is(err, driver.ErrNotListening),
					noNet: errors.Is(err, driver.ErrPairNoNetwork)})
				return
			}
			conn.Set(tailnetConn{})
			a.load(devs, nil, nil, true, false, false)
			if info.State == driver.StateUnauthorized {
				conn.Set(tailnetConn{err: locales.TailnetAllow(name)})
				return
			}
			a.selectPhone(info.ID)
			a.toast(locales.TailnetConnected(nonEmpty(info.Name, name)))
			if d := a.device(info.ID); d != nil {
				a.openCheckup(*d)
			}
		})
	})
}

// tailnetError says in plain words why connecting through Tailscale failed.
func tailnetError(err error, name string) string {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, driver.ErrNotListening):
		return locales.TailnetNotListening(name)
	case errors.Is(err, driver.ErrPairNoNetwork):
		return locales.PairingErrNoNetwork()
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "timed out") || strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "no route") || strings.Contains(msg, "unreachable"):
		return locales.TailnetUnreachable(name)
	}
	return locales.TailnetConnectFailed(name, err.Error())
}

// awayEvery is how often Settings › Phones reads a phone's Use away from
// home again while it shows.
const awayEvery = 10 * time.Second

// awayKey is what a reading of a phone's Use away from home depends on that
// the client sees of the phone: whether it is offline, when Away has nothing
// to ask, and whether it is reached through Tailscale (Info.Via). Not its
// whole status, which changes with every task.
type awayKey struct {
	offline bool
	via     string
}

func awayKeyOf(d gateway.DeviceView) awayKey {
	if d.Info.ID == "" {
		return awayKey{offline: true}
	}
	return awayKey{offline: d.Status == gateway.DeviceOffline, via: d.Info.Via}
}

// awayRun is a phone's Use away from home: what the gateway last said of
// it, and the phone as it was then; whether a change is on its way, and
// why the last one failed.
type awayRun struct {
	aw   driver.Away
	have bool
	key  awayKey
	busy bool
	err  string
}

// awayView is a phone's Use away from home as it shows: fresh is false
// until a reading of the phone as it is now is in.
type awayView struct {
	awayRun
	fresh bool
}

// updateAway changes what the client keeps of a phone's Use away from home.
func (a *app) updateAway(id string, fn func(r *awayRun)) {
	all := maps.Clone(a.link.away.Peek())
	r := all[id]
	fn(&r)
	all[id] = r
	a.link.away.Set(all)
}

// awayOf follows a phone's Use away from home, which it reads off the main
// thread every awayEvery while the component making it shows, and at once
// when the phone came online, went offline or moved to or from Tailscale
// (awayKey).
func (a *app) awayOf(id string) *mg.Memo[awayView] {
	ph := a.phoneOf(id)
	key := mg.NewMemo(func() awayKey { return awayKeyOf(ph.Get()) })
	view := mg.NewMemoFunc(func() awayView {
		r := a.link.away.Get()[id]
		return awayView{awayRun: r, fresh: r.have && r.key == key.Get()}
	}, func(x, y awayView) bool { return x == y })
	tn, ok := a.api.(tailnetter)
	if !ok {
		return view
	}
	type read struct {
		aw  driver.Away
		err error
	}
	again := poll(a, awayEvery, func(ctx context.Context) read {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		aw, err := tn.Away(ctx, id)
		return read{aw, err}
	}, func(r read) {
		if r.err != nil || a.link.away.Peek()[id].busy {
			return
		}
		a.updateAway(id, func(x *awayRun) { x.aw, x.have, x.key = r.aw, true, key.Peek() })
	})
	onChange(key.Get, again)
	onChange(a.link.awayKick.Get, again)
	return view
}

// awayRow is a phone's Use away from home in Settings › Phones; it returns
// whether it shows, followed.
func (a *app) awayRow(id string) (shown func() bool) {
	ph := a.phoneOf(id)
	if d := ph.Peek(); d.Info.Platform != driver.Android || d.Info.Virtual {
		return func() bool { return false }
	}
	aw := a.awayOf(id)
	shown = func() bool { return aw.Get().have }
	mg.Show(shown, func() {
		groupRow(mg.Column().Style(s.Gap(sp1), s.Justify(s.Center)), false).Children(func() {
			mg.Dynamic(func() { a.awayLine(ph.Get(), aw.Get()) })
		})
	})
	return shown
}

// awayLine is what Use away from home says of a phone, and what can be
// done about it.
func (a *app) awayLine(d gateway.DeviceView, v awayView) {
	id, name := d.Info.ID, d.Info.Name
	aw := v.aw
	var desc, note, offer string
	var action func()
	// setUp opens Add phone › Android › Use Tailscale, the steps for
	// Tailscale on both sides.
	setUp := func() {
		button(locales.AwayHowTo(), btnOpt{small: true}).OnClick(func() { a.addPhone(addTailnet, "") })
	}
	turnOff := func() {
		button(locales.AwayTurnOff(), btnOpt{small: true}).OnClick(func() { a.setAway(id, name, false) })
	}
	// orByHand is setUp with Enter address… next to it, which starts from
	// addr.
	orByHand := func(addr string) func() {
		return func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				setUp()
				button(locales.AwayByHandButton(), btnOpt{small: true}).OnClick(func() {
					a.link.handAddr = addr
					a.link.handAsk.ask(id, name)
				})
			})
		}
	}
	onDesc := locales.AwayOnDesc(name, aw.Addr)
	if aw.Manual {
		// Automan does not check the route, nor encrypt adb: say so for as
		// long as it is on.
		onDesc, note = locales.AwayOnByHandDesc(name, aw.Addr), locales.AwayByHandPrivacy()
	}
	switch {
	case v.busy:
		desc, note = locales.AwayBusy(), ""
	case aw.On && (aw.Listening || !v.fresh):
		// Not any connection through Tailscale: one at the port Wireless
		// debugging shows says nothing of adb listening at 5555, which
		// stops when the phone restarts. Nor a reading from before the
		// phone came online, went offline or moved: one taken while it was
		// offline says adb doesn't listen. Until awayOf has read it again,
		// the phone shows on, as a kept phone shows while offline, and
		// the row stays.
		desc, action = onDesc, turnOff
	case aw.On && d.Status != gateway.DeviceOffline && aw.Missing == "":
		desc = locales.AwayStoppedDesc(name)
		action = func() {
			button(locales.AwayTurnOnAgain(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() { a.setAway(id, name, true) })
		}
	case aw.On:
		desc, action = onDesc, turnOff
	case aw.Missing == driver.AwayNoTailscaleHere && d.Status != gateway.DeviceOffline:
		// Or this computer reaches the tailnet another way: the phone's
		// address, entered by hand.
		desc, note = locales.AwayNoTailscaleHere(), locales.AwayByHandOffer(name)
		action = orByHand(aw.Addr)
	case aw.Missing == driver.AwayNoTailscaleHere:
		desc, action = locales.AwayNoTailscaleHere(), setUp
	case aw.Missing == driver.AwayNoTailscaleThere:
		// Tailscale may be installed and signed in, and off because
		// another VPN took its place.
		desc, note, action = locales.AwayNoTailscalePhone(name), locales.AwayOneVPN(), setUp
		if d.Status != gateway.DeviceOffline && d.Info.Via != driver.ViaTailscale {
			// Or it runs Tailscale without the VPN, which nothing on the
			// phone shows: its address, entered by hand over the cable or
			// this network. aw.Addr is another VPN's here: start empty.
			offer, action = locales.AwayByHandPhoneOffer(name), orByHand("")
		}
	case aw.Missing == driver.AwayOtherTailnet:
		desc, action = locales.AwayOtherTailnet(name), setUp
	case aw.Missing == driver.AwayNotConnected:
		desc = locales.AwayNotConnected(name)
	default:
		desc = locales.AwayOffDesc(name)
		action = func() {
			button(locales.AwayTurnOn(), btnOpt{small: true}).OnClick(func() { a.link.awayAsk.ask(id, name) })
		}
	}
	settingLine(locales.AwayTitle(), desc, strings.Join(nonBlank(note, offer), "\n"), func() {
		if v.busy {
			spinner()
		} else if action != nil {
			action()
		}
	})
	if v.err != "" {
		mg.Text(v.err).Style(s.FontSize(fsSmall), s.TextColor(pal.red)).Role(mg.RoleStatus)
	}
}

// setAway turns a phone's Use away from home on or off.
func (a *app) setAway(id, name string, on bool) {
	tn, ok := a.api.(tailnetter)
	if !ok || a.link.away.Peek()[id].busy {
		return
	}
	a.updateAway(id, func(r *awayRun) { r.busy, r.err = true, "" })
	key := awayKey{offline: true}
	if d := a.device(id); d != nil {
		key = awayKeyOf(*d)
	}
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		aw, err := tn.SetAway(ctx, id, on)
		a.post(func() {
			if err != nil {
				a.updateAway(id, func(r *awayRun) { r.busy, r.err = false, locales.AwayFailed(name, err.Error()) })
				return
			}
			a.updateAway(id, func(r *awayRun) { r.busy, r.aw, r.have, r.key = false, aw, true, key })
			if on {
				a.toast(locales.AwayTurnedOn(name))
			} else {
				a.toast(locales.AwayTurnedOff(name))
			}
		})
	})
}

// awayDialog asks before a phone's adb listens on the network.
func (a *app) awayDialog() {
	q := a.link.awayAsk
	sheet(q.open, func() {
		id, name := q.id, q.name
		title := locales.AwayDialogTitle(name)
		mg.Column().Style(s.Width(480), s.Gap(14)).Label(title).Children(func() {
			mg.Text(title).Style(titleText).Role(mg.RoleHeading)
			mg.Text(locales.AwayDialogWhat()).Style(secondary)
			mg.Column().Style(awayNotes).Children(func() {
				for _, note := range []string{locales.AwayDialogExposure(), locales.AwayDialogUntil(), locales.AwayDialogDrop()} {
					mg.Text(note).Style(secondary)
				}
			})
			mg.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				button(locales.AwayDialogCancel(), btnOpt{}).OnClick(func() { q.open.Set(false) })
				button(locales.AwayDialogConfirm(), btnOpt{kind: btnPrimary}).OnClick(func() {
					q.open.Set(false)
					if a.device(id) != nil {
						a.setAway(id, name, true)
					}
				})
			})
		})
	})
}

var awayNotes = s.Of(s.Gap(6), s.Padding(10, 12), s.Radius(8), s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line))

// awayByHandDialog turns Use away from home on at a tailnet address the
// person enters, for a computer that reaches the tailnet without
// Tailscale's app (a proxy with a Tailscale outbound, say), or a phone
// that runs Tailscale without Android's VPN. It says plainly what Automan
// cannot vouch for: the route, and adb's own connection, which is not
// encrypted.
func (a *app) awayByHandDialog() {
	q := a.link.handAsk
	sheet(q.open, func() {
		id, name := q.id, q.name
		addr := mg.NewSignal(a.link.handAddr)
		busy := mg.NewSignal(false)
		// failed is why the address failed, while it is the one typed.
		type failed struct{ msg, addr string }
		fail := mg.NewSignal(failed{})
		problem := func() string {
			typed := addr.Get()
			if f := fail.Get(); f.msg != "" && f.addr == typed {
				return f.msg
			}
			if strings.TrimSpace(typed) == "" {
				return ""
			}
			return byHandProblem(typed)
		}
		ok := func() bool {
			typed := addr.Get()
			return strings.TrimSpace(typed) != "" && byHandProblem(typed) == "" && !busy.Get()
		}
		turnOn := func() {
			if !ok() || a.device(id) == nil {
				return
			}
			typed := addr.Peek()
			busy.Set(true)
			a.setAwayAt(id, name, typed, func(msg string) {
				busy.Set(false)
				if msg == "" {
					q.open.Set(false)
					return
				}
				fail.Set(failed{msg, typed})
			})
		}
		title := locales.AwayByHandTitle(name)
		mg.Column().Style(s.Width(480), s.Gap(14)).Label(title).Children(func() {
			mg.Text(title).Style(titleText).Role(mg.RoleHeading)
			mg.Text(locales.AwayByHandWhat(name)).Style(secondary)
			mg.TextInput(addr).Placeholder("100.101.2.2").OnSubmit(turnOn).Label(locales.AwayByHandField()).AutoFocus()
			redText(problem)
			mg.Column().Style(awayNotes).Children(func() {
				mg.Text(locales.AwayByHandPrivacy()).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink))
				for _, note := range []string{locales.AwayByHandChecks(name), locales.AwayByHandExposure(), locales.AwayDialogUntil(), locales.AwayDialogDrop()} {
					mg.Text(note).Style(secondary)
				}
			})
			mg.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				mg.Show(busy, func() { spinner() })
				button(locales.AwayDialogCancel(), btnOpt{}).OnClick(func() { q.open.Set(false) })
				button(locales.AwayDialogConfirm(), btnOpt{kind: btnPrimary}).Disabled(func() bool { return !ok() }).OnClick(turnOn)
			})
		})
	})
}

// byHandProblem says what is wrong with a tailnet address as typed, ""
// when nothing is: it must be an IP address in Tailscale's ranges (the
// driver checks again, and more).
func byHandProblem(addr string) string {
	host := strings.TrimSpace(addr)
	if h, port, err := net.SplitHostPort(host); err == nil && port == "5555" {
		host = h
	}
	ip, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"))
	if err != nil || ip.Zone() != "" {
		return locales.AwayByHandNotAddr()
	}
	if !tailnet.Contains(ip) {
		return locales.AwayByHandRange(ip.Unmap().String())
	}
	return ""
}

// byHandError says in plain words why turning Use away from home on at an
// address entered by hand failed.
func byHandError(err error, name, addr string) string {
	switch {
	case errors.Is(err, driver.ErrNotTailnetAddr):
		return locales.AwayByHandRange(addr)
	case errors.Is(err, driver.ErrAddrNotOnPhone):
		return locales.AwayByHandNotOnPhone(name, addr)
	case errors.Is(err, driver.ErrAddrUnreachable):
		return locales.AwayByHandUnreachable(name, addr)
	case errors.Is(err, driver.ErrNotThePhone):
		return locales.AwayByHandNotThePhone(name, addr)
	case errors.Is(err, driver.ErrNotListening):
		return locales.AwayByHandNotListening(name, addr)
	case errors.Is(err, driver.ErrOffline):
		return locales.AwayNotConnected(name)
	}
	return locales.AwayFailed(name, err.Error())
}

// setAwayAt turns a phone's Use away from home on at a tailnet address
// entered by hand; done gets why it failed, "" once it is on.
func (a *app) setAwayAt(id, name, addr string, done func(msg string)) {
	tn, ok := a.api.(tailnetter)
	if !ok || a.link.away.Peek()[id].busy {
		done(locales.AwayBusy())
		return
	}
	addr = strings.TrimSpace(addr)
	a.updateAway(id, func(r *awayRun) { r.busy, r.err = true, "" })
	key := awayKey{offline: true}
	if d := a.device(id); d != nil {
		key = awayKeyOf(*d)
	}
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		aw, err := tn.SetAwayAt(ctx, id, addr)
		a.post(func() {
			if err != nil {
				a.updateAway(id, func(r *awayRun) { r.busy = false })
				done(byHandError(err, name, addr))
				return
			}
			a.updateAway(id, func(r *awayRun) { r.busy, r.aw, r.have, r.key = false, aw, true, key })
			done("")
			a.toast(locales.AwayTurnedOn(name))
		})
	})
}

// byHandAway is the tailnet address a phone is set up at by hand, "" when
// it is not, as awayOf last read it; followed where it is read in a
// binding.
func (a *app) byHandAway(id string) string {
	if r := a.link.away.Get()[id]; r.have && r.aw.On && r.aw.Manual {
		return r.aw.Addr
	}
	return ""
}

// anyByHand reports whether a phone is set up at a tailnet address entered
// by hand, as far as Settings › Phones last read.
func (a *app) anyByHand() bool {
	for _, r := range a.link.away.Get() {
		if r.aw.On && r.aw.Manual {
			return true
		}
	}
	return false
}

// anyAway reports whether a phone is connected through Tailscale, which
// the driver uses only while the phone has no connection on this
// computer's network: the phone is away.
func anyAway(devs []gateway.DeviceView) bool {
	for _, d := range devs {
		if d.Info.Via == driver.ViaTailscale && d.Status != gateway.DeviceOffline && d.Info.State == driver.StateOnline {
			return true
		}
	}
	return false
}

// setAwayAwake keeps the computer from idle sleep while a phone is away
// and the person wants that (Settings › Phones).
func (a *app) setAwayAwake(on bool) {
	if on == a.link.awakeOn || a.link.awake == nil {
		return
	}
	a.link.awakeOn = on
	a.link.awake(on)
}

// awayKeepAwakeShown reports whether Settings › Phones shows Keep this
// computer awake for phones away: once Tailscale is on this computer.
// Followed where it is read in a binding, beside pollTailnet.
func (a *app) awayKeepAwakeShown() bool {
	t := a.link.tailnet.Get()
	return t.have && t.st.State != driver.TailnetNotInstalled || a.anyByHand()
}

// tailnetDiagnostics are Tailscale's lines in the diagnostics: whether it
// runs on this computer, the Android devices on its tailnet, and each
// Android phone's Use away from home. Tailnet and device names stay out:
// the Redactor takes out e-mail addresses, but not a tailnet named after a
// domain or a GitHub account, nor what someone called a device. Automan's
// phones go by model, as the diagnostics' list of phones has them.
func tailnetDiagnostics(ctx context.Context, tn tailnetter, phones []driver.Info) []string {
	st, err := tn.Tailnet(ctx)
	if errors.Is(err, gateway.ErrNoTailnet) {
		return nil
	}
	if err != nil {
		return []string{"Tailscale: couldn't read its status: " + err.Error()}
	}
	model := map[string]string{}
	for _, p := range phones {
		model[p.ID] = nonEmpty(p.Model, string(p.Platform))
	}
	head := "Tailscale: " + strings.ReplaceAll(st.State, "_", " ")
	if st.Detail != "" {
		head += " (" + st.Detail + ")"
	}
	if st.State == driver.TailnetRunning {
		head += " · tailnet name not shown · Android devices on it: " + strconv.Itoa(len(st.Phones))
	}
	lines := []string{head}
	for i, ph := range st.Phones {
		parts := []string{"offline"}
		if ph.Online {
			parts[0] = "online"
		} else if !ph.LastSeen.IsZero() {
			parts[0] += ", last seen " + ph.LastSeen.UTC().Format(time.DateTime) + " UTC"
		}
		switch m, known := model[ph.ID]; {
		case known:
			parts = append(parts, "Automan's "+m)
		case ph.ID != "":
			parts = append(parts, "a phone Automan has seen")
		default:
			parts = append(parts, "not one of Automan's phones")
		}
		switch {
		case ph.Connected && ph.Relayed:
			parts = append(parts, "connected through a relay")
		case ph.Connected:
			parts = append(parts, "connected")
		}
		lines = append(lines, fmt.Sprintf("Tailscale: Android device %d: %s", i+1, strings.Join(parts, " · ")))
	}
	for _, p := range phones {
		if p.Platform != driver.Android {
			continue
		}
		aw, err := tn.Away(ctx, p.ID)
		if err != nil {
			lines = append(lines, fmt.Sprintf("Use away from home on %s: %v", model[p.ID], err))
			continue
		}
		parts := []string{"off"}
		if aw.On {
			parts[0] = "on"
		}
		if aw.Manual {
			parts = append(parts, "at a tailnet address entered by hand")
		}
		if aw.Listening {
			parts = append(parts, "adb listens on the network")
		}
		if aw.Missing != "" {
			parts = append(parts, "missing "+aw.Missing)
		}
		lines = append(lines, fmt.Sprintf("Use away from home on %s: %s", model[p.ID], strings.Join(parts, " · ")))
	}
	return lines
}
