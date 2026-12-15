package ui

import (
	"context"
	"errors"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Pairing an Android phone over Wi-Fi, by QR code or by pairing code
// (Developer options › Wireless debugging). The gateway's StartPairing
// gives the text of the QR code and waits for the phone; PairWithCode
// pairs with the address and code the phone shows. A phone that paired
// but that Automan cannot find on the network gets a connect step, which
// takes the address Wireless debugging shows (ConnectWiFi). Connect by IP
// address is that form without a pairing, for a phone whose adb already
// listens on the network.

// pairVia is how a phone was added on the Add phone page: what paired
// says when it fails or succeeds depends on it.
type pairVia int

const (
	viaQR      pairVia = iota // the QR code
	viaCode                   // the pairing-code form
	viaConnect                // the connect step of a phone that paired
	viaAddress                // Connect by IP address, where nothing paired
)

// pairStuckAfter is how long a QR pairing waits for the phone before the
// page says what may be wrong and offers the pairing code instead.
const pairStuckAfter = 30 * time.Second

// qrState is a QR pairing: "" before it starts, "starting" while the
// gateway makes the code, "waiting" while the code shows, "failed".
type qrState struct {
	state string
	code  *qr.Code
	err   string
	// errCode: pairing with a code may get past what went wrong, so the
	// failed pairing offers it. noNet: the adb server could not reach the
	// network (driver.ErrPairNoNetwork), so it offers Restart adb server….
	errCode, noNet bool
	since          time.Time // when the code showed
}

// pairProgress is what a pairing reports (driver.PairingReporter), and
// when the phone showed up on the network.
type pairProgress struct {
	driver.PairingProgress
	foundAt time.Time
}

// pairing is a step that pairs or connects a phone over Wi-Fi: the QR
// code, the pairing-code form and its connect step, or Connect by IP
// address.
type pairing struct {
	v *addView
	a *app
	c *mg.Context

	qr   *mg.Signal[qrState]
	prog *mg.Signal[pairProgress]
	// now ticks every second while the code shows: the progress has no
	// events.
	now      *mg.Signal[time.Time]
	progress func() driver.PairingProgress
	cancel   context.CancelFunc
	// seq counts the pairings, so that a stale one's answer is dropped.
	seq int

	// The pairing-code form, and its connect step: the address and code
	// typed, the address typed in the connect step, and how it went.
	form, connect, busy, noNet *mg.Signal[bool]
	addr, pin, connAddr, err   *mg.Signal[string]
	// direct is Connect by IP address, where nothing pairs.
	direct bool
}

func (v *addView) newPairing(direct bool) *pairing {
	c := mg.Current()
	p := &pairing{
		v: v, a: v.a, c: c, direct: direct,
		qr: mg.NewSignal(qrState{}), prog: mg.NewSignal(pairProgress{}), now: mg.NewSignal(c.Now()),
		form: mg.NewSignal(direct), connect: mg.NewSignal(direct), busy: mg.NewSignal(false), noNet: mg.NewSignal(false),
		addr: mg.NewSignal(""), pin: mg.NewSignal(""), connAddr: mg.NewSignal(""), err: mg.NewSignal(""),
	}
	// A QR pairing lasts while its step shows.
	mg.OnCleanup(p.halt)
	// Once the adb server restarted, what it could not do may work.
	v.a.afterServerRestart(func() {
		if q := p.qr.Peek(); q.state == "failed" && q.noNet {
			p.stop()
		}
		if p.noNet.Peek() {
			p.err.Set("")
			p.noNet.Set(false)
		}
	})
	return p
}

// qr is Add phone › Android › Pair over Wi-Fi: the QR code, or the
// pairing code, and the phone once it paired.
func (v *addView) qr() {
	if _, ok := v.a.api.(pairer); !ok {
		heading(locales.PairingTitle(), locales.PairingUnsupported())
		v.pairLinks(nil)
		return
	}
	p := v.newPairing(false)
	// The code is asked for as the QR code shows, and again after a
	// pairing stopped, as after the adb server restarted.
	mg.Watch(func() bool { return !p.form.Get() && p.qr.Get().state == "" }, func(start, _ bool) {
		if start {
			p.start()
		}
	})
	mg.Watch(func() bool { return p.qr.Get().state == "waiting" }, func(on, _ bool) {
		if on {
			p.tick()
		}
	})
	mg.DynamicOn(p.mode, func(m pairMode) {
		switch m {
		case pairConnect:
			heading(locales.PairingConnectTitle(), locales.PairingConnectDetail())
			p.connectForm("192.168.1.20:41234")
		case pairCode:
			heading(locales.PairingCodeTitle(), locales.PairingCodeDetail())
			v.wirelessPath()
			p.codeForm()
		default:
			heading(locales.PairingTitle(), locales.PairingQRDetail())
			v.wirelessPath()
			p.qrCode()
			p.qrStatus()
		}
	})
	stuck := p.stuck()
	mg.Show(func() bool { return stuck.Get().title != "" }, func() { p.stuckCard(stuck) })
	// found is the phone that turned up, once it is online.
	type phone struct{ id, name string }
	found := mg.NewMemo(func() phone {
		if d := v.fresh(driver.Android); d != nil && d.Info.State == driver.StateOnline {
			return phone{d.Info.ID, d.Info.Name}
		}
		return phone{}
	})
	mg.Show(func() bool { return found.Get().id != "" }, func() {
		statusBox(func() {
			dot(pal.green, still)
			mg.Text(func() string { return locales.AddPhoneFound(found.Get().name) }).Style(s.FontWeight(fwSemibold))
		})
		mg.Row().Children(func() {
			v.doneButton(func() string { return found.Peek().id })
		})
	}, func() {
		v.pairLinks(func() {
			// A stuck pairing offers the pairing code in its note, a
			// failed one next to Try again.
			mg.Show(func() bool {
				q := p.qr.Get()
				return p.form.Get() || stuck.Get().title == "" && !(q.state == "failed" && q.errCode)
			}, func() {
				mg.DynamicOn(p.form.Get, func(form bool) {
					text := locales.PairingUseCode()
					if form {
						text = locales.PairingUseQR()
					}
					linkButton(text).OnClick(p.toggleForm)
				})
			})
		})
	})
}

// pairLinks are the ways to the other steps under a pairing: what other
// makes, then Use a USB cable.
func (v *addView) pairLinks(other func()) {
	mg.Row().Style(s.Gap(16), s.Wrap(true)).Children(func() {
		if other != nil {
			other()
		}
		linkButton(locales.PairingUseUSB()).OnClick(func() { v.goTo(addAndroid) })
	})
}

// pairMode is what the QR step shows: the code, the pairing-code form, or
// the connect step of a phone that paired.
type pairMode int

const (
	pairQR pairMode = iota
	pairCode
	pairConnect
)

func (p *pairing) mode() pairMode {
	switch {
	case p.form.Get() && p.connect.Get():
		return pairConnect
	case p.form.Get():
		return pairCode
	}
	return pairQR
}

// toggleForm goes from the QR code to the pairing-code form, or back.
func (p *pairing) toggleForm() {
	if p.form.Peek() {
		p.form.Set(false)
		p.connect.Set(false)
		p.err.Set("")
		return
	}
	p.useCode()
}

// useCode stops the QR pairing for the pairing-code form.
func (p *pairing) useCode() {
	p.stop()
	p.err.Set("")
	p.form.Set(true)
}

// qrCode is the QR code on white, or what stands for it while it is made.
func (p *pairing) qrCode() {
	mg.Box().Style(qrFrame).Children(func() {
		mg.DynamicOn(func() *qr.Code { return p.qr.Get().code }, func(code *qr.Code) {
			if code != nil {
				qrView(code, 208)
				return
			}
			mg.Column().Style(s.Size(208), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(16)).Children(func() {
				mg.Show(func() bool { return p.qr.Get().state == "failed" }, func() {
					mg.Icon(icAlert).Style(s.FontSize(iconHero), s.TextColor(s.Hex("#975800")))
					mg.Text(locales.PairingNoCode()).Style(s.FontSize(fsSmall), s.TextColor(s.Hex("#5b5b64")))
				}, func() { spinner() })
			})
		})
	})
}

var qrFrame = s.Of(s.AlignSelf(s.Center), s.Padding(6), s.Radius(16), s.Background(pal.white), s.BorderWidth(1), s.BorderColor(pal.line))

// qrStatus says how the QR pairing goes; once it failed, why, with what to
// do next under it: the code where it may help, Restart adb server…
// where the server could not reach the network (adbserver.go), and a new
// QR code.
func (p *pairing) qrStatus() {
	mg.Show(func() bool { return p.qr.Get().state == "failed" }, func() {
		mg.Column().Style(s.Gap(10), s.Padding(sp3, 14), s.Radius(rControl), s.Background(pal.bg2)).Role(mg.RoleStatus).Children(func() {
			mg.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
				mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amberDot), s.NoShrink(true))
				statusText(func() string { return p.qr.Get().err })
			})
			mg.Row().Style(s.Gap(10), s.Justify(s.End), s.Wrap(true)).Children(func() {
				mg.Show(func() bool { return p.qr.Get().noNet }, func() { p.a.serverRestartAt() })
				mg.Show(func() bool { return p.qr.Get().errCode }, func() {
					button(locales.PairingUseCode(), btnOpt{small: true}).OnClick(p.useCode)
				})
				button(locales.AddPhoneTryAgain(), btnOpt{small: true}).OnClick(p.start)
			})
		})
	}, func() {
		statusBox(func() {
			spinner()
			statusText(func() string {
				if p.qr.Get().state != "waiting" {
					return locales.PairingGettingCode()
				}
				switch pr := p.prog.Get(); {
				case pr.Paired:
					return locales.PairingConnecting()
				case pr.Found:
					return locales.PairingFound()
				}
				return locales.PairingWaiting()
			})
		})
	})
}

// codeForm is Pair device with pairing code: the address and port, and the
// six-digit code.
func (p *pairing) codeForm() {
	mg.Column().Style(s.Gap(12)).Children(func() {
		formField(locales.PairingAddrField(), func() {
			mg.TextInput(p.addr).Placeholder("192.168.1.20:37123").OnSubmit(p.pairWithCode).Label(locales.PairingAddrField()).AutoFocus()
		})
		formField(locales.PairingCodeField(), func() {
			mg.OneTimeCodeInput(p.pin).OnSubmit(p.pairWithCode).Label(locales.PairingCodeField()).Style(s.AlignSelf(s.Start))
		})
		ready := func() bool { return !p.busy.Get() && len(p.pin.Get()) == 6 && p.addr.Get() != "" }
		p.submitRow(locales.PairingPair(), locales.PairingBusy(), ready, p.pairWithCode)
		p.formErr()
	})
}

// connectForm is the form of the connect step, the address and port at
// the top of Wireless debugging for a phone that paired but that Automan
// could not find on the network, and of Connect by IP address.
// placeholder is an address of the kind to type.
func (p *pairing) connectForm(placeholder string) {
	mg.Column().Style(s.Gap(12)).Children(func() {
		formField(locales.PairingAddrField(), func() {
			mg.TextInput(p.connAddr).Placeholder(placeholder).OnSubmit(p.connectWiFi).Label(locales.PairingAddrField()).AutoFocus()
		})
		ready := func() bool { return !p.busy.Get() && strings.TrimSpace(p.connAddr.Get()) != "" }
		p.submitRow(locales.PairingConnect(), locales.PairingConnectBusy(), ready, p.connectWiFi)
		p.formErr()
	})
}

// formField is a field of a pairing form: its label over it.
func formField(label string, fn func()) {
	mg.Column().Style(s.Gap(6)).Children(func() {
		mg.Text(label).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold))
		fn()
	})
}

// submitRow is a form's button, and what it is doing while it works.
func (p *pairing) submitRow(label, busy string, ready func() bool, submit func()) {
	mg.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		button(label, btnOpt{kind: btnPrimary}).Disabled(func() bool { return !ready() }).OnClick(submit)
		mg.Show(p.busy, func() {
			spinner()
			mg.Text(busy).Style(secondary)
		})
	})
}

// formErr is why the form's pairing or connection failed, with Restart adb
// server… where the server could not reach the network.
func (p *pairing) formErr() {
	mg.Show(func() bool { return p.err.Get() != "" }, func() {
		mg.Text(p.err).Style(s.FontSize(fsBody), s.TextColor(pal.red)).Role(mg.RoleStatus)
		mg.Show(p.noNet, func() { p.a.serverRestartAt() })
	})
}

// address is Connect by IP address: the connect step's form without a
// pairing, for a phone whose adb already listens on the network. An
// Android 10 phone has no Wireless debugging to pair with: after adb tcpip,
// or Use Wi-Fi instead… in Automan on another computer, it listens at port
// 5555, and a computer with no cable to it, such as a virtual machine,
// reaches it only by its address. It also adds back a phone the person
// removed, which adb connect in a terminal does not: that connects the adb
// server, and Automan keeps a removed phone off its list whatever other
// tools do with it (GitHub zero-agentic/automan#296).
func (v *addView) address() {
	heading(locales.AddAndroidAddressTitle(), locales.AddAndroidAddressDetail())
	v.newPairing(true).connectForm("192.168.1.20:5555")
}

// wirelessPath shows where Wireless debugging is on the brand of phone the
// Android steps show.
func (v *addView) wirelessPath() {
	b := brandByID(nonEmpty(v.brand.Peek(), "other"))
	menuPath(b.dev()+" › "+locales.GuideWirelessDebugging(), "")
}

// start asks the gateway for a QR code and waits for the phone in the
// background, until it pairs or the person leaves the step.
func (p *pairing) start() {
	pr, ok := p.a.api.(pairer)
	if !ok {
		return
	}
	p.halt()
	seq := p.seq
	ctx, cancel := context.WithCancel(p.a.ctx)
	p.cancel = cancel
	p.a.link.pairing = true
	p.qr.Set(qrState{state: "starting"})
	p.a.async.Go(func() {
		pg, err := pr.StartPairing(ctx)
		if err != nil {
			p.a.post(func() {
				if p.seq == seq {
					p.qr.Set(qrState{state: "failed", err: pairError(err, true), noNet: errors.Is(err, driver.ErrPairNoNetwork)})
				}
			})
			return
		}
		text := pg.QR()
		code, qerr := qr.Encode(text, qr.M)
		var progress func() driver.PairingProgress
		if r, ok := pg.(driver.PairingReporter); ok {
			progress = r.Progress
		}
		p.a.post(func() {
			if p.seq != seq {
				return
			}
			if qerr != nil {
				p.qr.Set(qrState{state: "failed", err: locales.PairingQRDrawError(qerr.Error())})
				return
			}
			p.progress = progress
			p.prog.Set(pairProgress{})
			p.qr.Set(qrState{state: "waiting", code: code, since: p.c.Now()})
		})
		if qerr != nil {
			pg.Close()
			return
		}
		go func() { // until the phone pairs: not counted as in flight
			defer pg.Close()
			info, err := pg.Wait(ctx)
			if ctx.Err() != nil {
				return // the person left
			}
			p.paired(seq, info, err, viaQR)
		}()
	})
}

// tick reads the pairing's progress every second while its code shows.
func (p *pairing) tick() {
	var next func()
	var read func()
	read = func() {
		if p.qr.Peek().state != "waiting" {
			return
		}
		now := p.c.Now()
		p.now.Set(now)
		if p.progress != nil {
			pr := pairProgress{PairingProgress: p.progress(), foundAt: p.prog.Peek().foundAt}
			if pr.Found && pr.foundAt.IsZero() {
				pr.foundAt = now
			}
			p.prog.Set(pr)
		}
		next = p.c.After(time.Second, read)
	}
	read()
	mg.OnCleanup(func() {
		if next != nil {
			next()
		}
	})
}

// halt ends a QR pairing the person walked away from.
func (p *pairing) halt() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.seq++
	p.progress = nil
	p.a.link.pairing = false
}

// stop ends a QR pairing, and its step shows no code.
func (p *pairing) stop() {
	p.halt()
	p.qr.Set(qrState{})
}

// pairWithCode pairs with the address and code the phone shows under Pair
// device with pairing code.
func (p *pairing) pairWithCode() {
	pr, ok := p.a.api.(pairer)
	if !ok || p.busy.Peek() {
		return
	}
	p.noNet.Set(false)
	addr := strings.TrimSpace(p.addr.Peek())
	if msg := checkPairAddr(addr); msg != "" {
		p.err.Set(msg)
		return
	}
	code := p.pin.Peek()
	if len(code) != 6 {
		p.err.Set(locales.PairingCodeIncomplete())
		return
	}
	p.busy.Set(true)
	p.err.Set("")
	seq := p.seq
	p.a.async.Go(func() {
		ctx, cancel := context.WithTimeout(p.a.ctx, 45*time.Second)
		defer cancel()
		info, err := pr.PairWithCode(ctx, addr, code)
		p.paired(seq, info, err, viaCode)
	})
}

// connectWiFi connects at the address typed in the connect step, to a
// phone that paired but that Automan could not find on the network, or in
// Connect by IP address, where an IP address without a port gets adb's
// 5555, as adb connect gives it.
func (p *pairing) connectWiFi() {
	wc, ok := p.a.api.(wifiConnector)
	if !ok || p.busy.Peek() {
		return
	}
	p.noNet.Set(false)
	via := viaConnect
	addr := strings.TrimSpace(p.connAddr.Peek())
	if p.direct {
		via, addr = viaAddress, withADBPort(addr)
	}
	if msg := checkPairAddr(addr); msg != "" {
		if p.direct {
			msg = locales.AddAndroidAddressInvalid()
		}
		p.err.Set(msg)
		return
	}
	p.busy.Set(true)
	p.err.Set("")
	seq := p.seq
	p.a.async.Go(func() {
		ctx, cancel := context.WithTimeout(p.a.ctx, 45*time.Second)
		defer cancel()
		info, err := wc.ConnectWiFi(ctx, addr)
		p.paired(seq, info, err, via)
	})
}

// withADBPort adds adb's port, 5555, to an IP address typed without one.
func withADBPort(addr string) string {
	if net.ParseIP(addr) == nil {
		return addr
	}
	return net.JoinHostPort(addr, "5555")
}

// paired finishes a pairing, or a connection by address: on success it
// reads the phones again and shows the new one, with its checkup, the
// last step of adding a phone. A phone that paired but did not show up on
// the network gets the connect step.
func (p *pairing) paired(seq int, info driver.Info, err error, via pairVia) {
	a := p.a
	var devs []gateway.DeviceView
	if err == nil {
		devs = a.api.Devices()
	}
	form := via != viaQR
	a.post(func() {
		if form {
			p.busy.Set(false)
		}
		if errors.Is(err, driver.ErrPairedNotFound) && via != viaAddress && (form || p.seq == seq) {
			if _, ok := a.api.(wifiConnector); ok {
				if !form {
					p.stop()
				}
				p.form.Set(true)
				p.connect.Set(true)
				p.err.Set("")
				return
			}
		}
		if err != nil {
			noNet := errors.Is(err, driver.ErrPairNoNetwork)
			msg := ""
			switch {
			case via == viaAddress:
				msg = connectError(err, true)
			case via == viaConnect:
				msg = connectError(err, false)
			case form:
				msg = pairError(err, false)
			case p.seq == seq:
				p.qr.Set(qrState{state: "failed", err: pairError(err, true), errCode: pairCodeHelps(err), noNet: noNet})
				return
			default:
				return
			}
			p.err.Set(msg)
			p.noNet.Set(noNet)
			return
		}
		a.load(devs, nil, nil, true, false, false)
		id := info.ID
		if a.device(id) == nil {
			if d := p.v.fresh(driver.Android); d != nil {
				id = d.Info.ID
			}
		}
		p.halt()
		name := info.Name
		a.selectPhone(id)
		if d := a.device(id); d != nil {
			name = d.Info.Name
			a.openCheckup(*d)
		}
		a.toast(pairedToast(via, name))
	})
}

// pairedToast is the notice once a phone paired, or connected by its
// address, where nothing paired. name is "" when it is unknown.
func pairedToast(via pairVia, name string) string {
	switch {
	case via == viaAddress && name != "":
		return locales.AddAndroidAddressDone(name)
	case via == viaAddress:
		return locales.AddAndroidAddressDonePhone()
	case name != "":
		return locales.PairingPaired(name)
	}
	return locales.PairingPairedPhone()
}

// checkPairAddr says what is wrong with an address typed for pairing, or
// "" when it is an IP address (or name) and port.
func checkPairAddr(addr string) string {
	want := locales.PairingAddrInvalid()
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return want
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return want
	}
	return ""
}

// pairError says in plain words why pairing failed, by QR code (qr) or by
// pairing code, from the reason the driver gives (driver.ErrPairRejected
// and the rest). A QR pairing never blames a code: Automan made it.
func pairError(err error, qr bool) string {
	msg := strings.ToLower(err.Error())
	pick := func(code, scan string) string {
		if qr {
			return scan
		}
		return code
	}
	switch {
	case errors.Is(err, gateway.ErrNoPairing) || strings.Contains(msg, "adb server not running"):
		return locales.PairingErrNoAdb()
	case errors.Is(err, driver.ErrPairOldTool):
		return locales.CheckHostADBOld()
	case errors.Is(err, driver.ErrPairNoNetwork):
		return locales.PairingErrNoNetwork()
	case errors.Is(err, driver.ErrPairRejected):
		return pick(locales.PairingErrRejected(), locales.PairingErrQRRejected())
	case errors.Is(err, driver.ErrPairNotListening):
		return pick(locales.PairingErrNotListening(), locales.PairingErrQRNotListening())
	case errors.Is(err, driver.ErrPairUnreachable):
		return pick(locales.PairingErrUnreachable(), locales.PairingErrQRUnreachable())
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out"):
		return locales.PairingErrTimeout()
	case errors.Is(err, driver.ErrUnsupported):
		return locales.PairingErrUnsupported()
	case strings.Contains(msg, "refused") || strings.Contains(msg, "unreachable") || strings.Contains(msg, "no route"):
		return pick(locales.PairingErrUnreachable(), locales.PairingErrQRUnreachable())
	}
	return locales.PairingErrOther(err.Error())
}

// pairCodeHelps reports whether pairing with a code may succeed where a
// QR pairing failed: not when adb cannot pair at all, nor when the network
// keeps the phone out of reach, which a code does not change.
func pairCodeHelps(err error) bool {
	switch {
	case errors.Is(err, gateway.ErrNoPairing), errors.Is(err, driver.ErrPairOldTool),
		errors.Is(err, driver.ErrPairUnreachable), errors.Is(err, driver.ErrUnsupported),
		errors.Is(err, driver.ErrPairNoNetwork):
		return false
	}
	return true
}

// connectError says in plain words why connecting at an address failed:
// in the connect step of a phone that paired, or, direct, in Connect by IP
// address, where the address is not the one Wireless debugging shows and
// a wait that runs out means nothing answered there.
func connectError(err error, direct bool) string {
	msg := strings.ToLower(err.Error())
	unreachable := locales.PairingConnectErrUnreachable()
	if direct {
		unreachable = locales.AddAndroidAddressErrUnreachable()
	}
	switch {
	case errors.Is(err, gateway.ErrNoPairing) || strings.Contains(msg, "adb server not running"):
		return locales.PairingErrNoAdb()
	case errors.Is(err, driver.ErrPairNoNetwork):
		return locales.PairingErrNoNetwork()
	case errors.Is(err, driver.ErrOffline):
		// adb connected, but the phone did not come online: most often it
		// waits for the person to allow this computer, whose adb key an
		// Android 10 phone switched to Wi-Fi elsewhere does not know.
		return locales.PairingConnectErrOffline()
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out"):
		if direct {
			return unreachable
		}
		return locales.PairingErrTimeout()
	case strings.Contains(msg, "refused") || strings.Contains(msg, "unreachable") || strings.Contains(msg, "no route") ||
		strings.Contains(msg, "failed to connect") || strings.Contains(msg, "reset"):
		return unreachable
	}
	return locales.PairingConnectErrOther(err.Error())
}

// localNetworkSettings is System Settings › Privacy & Security › Local
// Network.
const localNetworkSettings = "x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork"

// stuckWords are what the QR step says once its pairing has waited long:
// what may be wrong, and whether a Mac's Local Network settings are the
// fix. The zero stuckWords: it is not stuck.
type stuckWords struct {
	title, text string
	settings    bool
}

// stuck follows whether the QR pairing has waited long, and why.
func (p *pairing) stuck() *mg.Memo[stuckWords] {
	return mg.NewMemo(func() stuckWords {
		q, pr, now := p.qr.Get(), p.prog.Get(), p.now.Get()
		if q.state != "waiting" || q.since.IsZero() || p.form.Get() {
			return stuckWords{}
		}
		switch {
		case pr.Paired:
			return stuckWords{} // connecting ends by itself, in 30 s at most
		case pr.Found:
			if pr.foundAt.IsZero() || now.Sub(pr.foundAt) < pairStuckAfter/2 {
				return stuckWords{}
			}
			return stuckWords{title: locales.PairingStuckPairingTitle(), text: locales.PairingStuckPairing()}
		case now.Sub(q.since) < pairStuckAfter:
			return stuckWords{}
		case pr.NotAllowed:
			if runtime.GOOS == "darwin" {
				return stuckWords{title: locales.PairingStuckNotAllowedTitle(), text: locales.PairingStuckNotAllowedMac(), settings: true}
			}
			return stuckWords{title: locales.PairingStuckNotAllowedTitle(), text: locales.PairingStuckNotAllowed()}
		case pr.SearchErr != "":
			return stuckWords{title: locales.PairingStuckNoSearchTitle(), text: locales.PairingStuckNoSearch(pr.SearchErr)}
		}
		return stuckWords{title: locales.PairingStuckNotSeenTitle(), text: locales.PairingStuckNotSeen()}
	})
}

// stuckCard says what may be wrong with a pairing that waited long, with
// buttons for the pairing code and, on a Mac that keeps Automan off the
// local network, its settings.
func (p *pairing) stuckCard(stuck *mg.Memo[stuckWords]) {
	c := p.c
	mg.Column().Style(amberCardStyle).Role(mg.RoleStatus).Children(func() {
		mg.Text(func() string { return stuck.Get().title }).Style(headline)
		mg.Text(func() string { return stuck.Get().text }).Style(s.FontSize(fsBody), s.LineHeight(1.45))
		mg.Row().Style(s.Gap(10), s.Wrap(true)).Children(func() {
			// Allowing Automan is the fix there; the code goes around it.
			mg.Show(func() bool { return stuck.Get().settings }, func() {
				button(locales.PairingOpenLocalNetwork(), btnOpt{small: true, kind: btnPrimary}).
					OnClick(func() { openURL(c, localNetworkSettings, func(error) {}) })
			})
			button(locales.PairingUseCode(), btnOpt{small: true}).OnClick(p.useCode)
		})
	})
}

// qrGeometry places a QR code of size modules in r, with 4 modules of
// quiet zone around it: where its first module starts and how wide each
// is, in whole pixels at scale s, so the code stays sharp.
func qrGeometry(r mg.Rect, s float32, size int) (ox, oy, cell float32) {
	if s <= 0 {
		s = 1
	}
	n := size + 8
	px := float32(int(min(r.W, r.H) * s / float32(n)))
	if px < 1 {
		px = 1
	}
	cell = px / s
	ox = float32(int((r.X+(r.W-cell*float32(n))/2)*s+0.5))/s + 4*cell
	oy = float32(int((r.Y+(r.H-cell*float32(n))/2)*s+0.5))/s + 4*cell
	return ox, oy, cell
}

// qrView draws a QR code with its quiet zone, its modules snapped to whole
// pixels so the code stays sharp at any scale.
func qrView(code *qr.Code, size float32) mg.Element {
	black := s.Hex("#000000")
	return mg.Box().Style(s.Size(size), s.Radius(12), s.Background(pal.white), s.NoShrink(true)).Role(mg.RoleImage).
		Label(locales.PairingQRLabel()).Draw(func(pt *mg.Painter, r mg.Rect) {
		ox, oy, cell := qrGeometry(r, pt.Scale(), code.Size)
		for y := 0; y < code.Size; y++ {
			// One rectangle per run of dark modules, so no seams show.
			for x := 0; x < code.Size; {
				if !code.Black(x, y) {
					x++
					continue
				}
				x0 := x
				for x < code.Size && code.Black(x, y) {
					x++
				}
				pt.Fill(mg.Rect{X: ox + float32(x0)*cell, Y: oy + float32(y)*cell, W: float32(x-x0) * cell, H: cell}, black, 0)
			}
		}
	})
}
