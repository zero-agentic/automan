package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/driver/android/companion"
)

// overlayPhone speaks the companion's protocol for the overlay display:
// one display at a time, 5 and then 6, that open adds and close removes;
// launch lands where landOn says; tree reads main, or the display's tree
// while it is open.
type overlayPhone struct {
	ln   net.Listener
	opMu sync.Mutex // the app opens and closes one at a time

	mu      sync.Mutex
	busy    bool
	open    bool
	id      int // the display open, or the last one
	locked  bool
	landOn  int              // where launch lands; -1 leaves it out
	main    *companion.Tree  // the main display
	display *companion.Tree  // the overlay display; nil: not tracked
	got     []map[string]any // requests other than tree
	// opening, when set, hears of the next open, which then waits for a
	// close to arrive, as an open the caller gave up on; opened hears it
	// end.
	opening, opened chan struct{}
	closing         chan struct{}
}

const overlayID = 5

func newOverlayPhone(t *testing.T) (*overlayPhone, *Device) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	p := &overlayPhone{ln: ln, id: overlayID - 1, landOn: overlayID, main: settings(), display: settings()}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go p.handle(c)
		}
	}()
	c := companion.New(p)
	t.Cleanup(func() { c.Close() })
	d := &Device{c: c, app: companion.Release, sdk: 36, displayInput: true,
		overlay: companion.OverlayDisplay{Available: true},
		apps:    []driver.App{{ID: "com.android.settings", Name: "Settings"}}, appsAt: time.Now()}
	return p, d
}

func (p *overlayPhone) answer(req map[string]any) (any, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if req["cmd"] != "tree" {
		p.got = append(p.got, req)
	}
	switch req["cmd"] {
	case "tree":
		if req["display"] == nil {
			t := *p.main
			t.Locked = p.locked
			return t, ""
		}
		switch {
		case !p.open:
			return nil, "not_found"
		case p.display == nil:
			return nil, "unsupported"
		}
		t := *p.display
		t.Locked = p.locked
		return t, ""
	case "overlay_display":
		switch req["op"] {
		case "open":
			if p.busy {
				return nil, "busy"
			}
			if !p.open {
				p.open = true
				p.id++
			}
		case "close":
			if id, ok := req["display"].(float64); !ok || int(id) == p.id {
				p.open = false
			}
		}
		r := map[string]any{"available": true}
		if p.open {
			r["display"] = p.id
		}
		return r, ""
	case "launch":
		r := map[string]any{"package": req["package"]}
		if req["display"] != nil && p.landOn >= 0 {
			r["display"] = p.landOn
		}
		return r, ""
	case "global":
		return map[string]any{}, ""
	}
	return nil, "unknown_command"
}

func (p *overlayPhone) handle(c net.Conn) {
	defer c.Close()
	rd := bufio.NewReader(c)
	for {
		line, err := rd.ReadBytes('\n')
		if err != nil {
			return
		}
		var req map[string]any
		if json.Unmarshal(line, &req) != nil {
			return
		}
		var result any
		var code string
		if req["cmd"] == "overlay_display" {
			result, code = p.overlayOp(req)
		} else {
			result, code = p.answer(req)
		}
		resp := map[string]any{"id": req["id"], "ok": true, "result": result}
		if code != "" {
			resp = map[string]any{"id": req["id"], "ok": false, "error": map[string]string{"code": code, "message": code}}
		}
		b, _ := json.Marshal(resp)
		if _, err := c.Write(append(b, '\n')); err != nil {
			return
		}
	}
}

func (p *overlayPhone) overlayOp(req map[string]any) (any, string) {
	p.mu.Lock()
	if req["op"] == "close" && p.closing != nil {
		close(p.closing)
		p.closing = nil
	}
	opening, opened := p.opening, p.opened
	var closing chan struct{}
	if req["op"] == "open" && opening != nil {
		p.opening, p.opened = nil, nil
		closing = make(chan struct{})
		p.closing = closing
	}
	p.mu.Unlock()
	p.opMu.Lock()
	defer p.opMu.Unlock()
	if closing != nil {
		opening <- struct{}{}
		select {
		case <-closing:
		case <-time.After(2 * time.Second):
		}
		defer close(opened)
	}
	return p.answer(req)
}

func (p *overlayPhone) set(f func(p *overlayPhone)) {
	p.mu.Lock()
	f(p)
	p.mu.Unlock()
}

func (p *overlayPhone) isOpen() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open
}

// sent returns the requests of cmd the phone got, oldest first.
func (p *overlayPhone) sent(cmd string) []map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []map[string]any
	for _, r := range p.got {
		if r["cmd"] == cmd {
			out = append(out, r)
		}
	}
	return out
}

func (p *overlayPhone) Shell(context.Context, string) (string, error) { return "", nil }
func (p *overlayPhone) Forward(context.Context, string) (string, error) {
	return p.ln.Addr().String(), nil
}
func (p *overlayPhone) RemoveForward(context.Context, string) error { return nil }
func (p *overlayPhone) Install(context.Context, string) error       { return nil }

// With Wireless debugging on but not connecting, the task goes to the
// overlay display, with its app there.
func TestOverlayWhenWirelessDebuggingFails(t *testing.T) {
	p, d := newOverlayPhone(t)
	d.setShell(&fakeShell{on: true})
	if !d.BackgroundSupported() {
		t.Fatal("not supported with the overlay display available")
	}
	bg, err := d.OpenBackground(context.Background(), driver.BackgroundOptions{App: "Settings"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bg.(*OverlayBackground); !ok {
		t.Fatalf("opened %T", bg)
	}
	if l := p.sent("launch"); len(l) != 1 || l[0]["display"] != float64(overlayID) {
		t.Fatalf("launches %v", l)
	}
	if r := (&Provider{dev: d}).BackgroundRoute(); r != RouteOverlay {
		t.Errorf("route %q", r)
	}
	if err := bg.Close(); err != nil {
		t.Fatal(err)
	}
	if r := (&Provider{dev: d}).BackgroundRoute(); r != "" || p.isOpen() {
		t.Errorf("after close: route %q, display open %v", r, p.isOpen())
	}
}

// An open the caller gave up on, which the app finishes after, is closed.
func TestOverlayOpenCancelled(t *testing.T) {
	p, d := newOverlayPhone(t)
	opening, opened := make(chan struct{}), make(chan struct{})
	p.set(func(p *overlayPhone) { p.opening, p.opened = opening, opened })
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-opening
		cancel()
	}()
	if _, err := d.OpenBackground(ctx, driver.BackgroundOptions{}); err == nil {
		t.Fatal("opened after the call was cancelled")
	}
	<-opened
	if p.isOpen() {
		t.Fatal("the display stayed open")
	}
}

// Closing a background closes its own display, not one opened since.
func TestOverlayCloseOwnDisplay(t *testing.T) {
	p, d := newOverlayPhone(t)
	first, err := d.OpenBackground(context.Background(), driver.BackgroundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := first.(driver.AppMover).MoveAppsToMain(context.Background()); n != 1 || err != nil {
		t.Fatalf("moved %d, %v", n, err)
	}
	second, err := d.OpenBackground(context.Background(), driver.BackgroundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	if !p.isOpen() {
		t.Fatal("the first background closed the second's display")
	}
	if err := second.Close(); err != nil || p.isOpen() {
		t.Fatalf("close: %v, display open %v", err, p.isOpen())
	}
}

// The overlay display does not open while the person uses the developer
// option, nor while the phone is locked, which turns it off.
func TestOverlayRefusedToOpen(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(p *overlayPhone)
		want string
	}{
		{"busy", func(p *overlayPhone) { p.busy = true }, "Simulate secondary displays"},
		{"locked", func(p *overlayPhone) { p.locked = true }, "locked"},
	} {
		p, d := newOverlayPhone(t)
		p.set(c.set)
		_, err := d.OpenBackground(context.Background(), driver.BackgroundOptions{})
		if !errors.Is(err, driver.ErrUnsupported) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if p.isOpen() {
			t.Errorf("%s: the display stayed open", c.name)
		}
	}
}

// Back, home and recents would reach the person's screen; enter goes to
// the display.
func TestOverlayKeys(t *testing.T) {
	p, d := newOverlayPhone(t)
	bg, err := d.OpenBackground(context.Background(), driver.BackgroundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []driver.Key{driver.KeyBack, driver.KeyHome, driver.KeyRecents} {
		if err := bg.Key(context.Background(), k); !errors.Is(err, driver.ErrUnsupported) {
			t.Errorf("%s: %v", k, err)
		}
	}
	if err := bg.Key(context.Background(), driver.KeyEnter); err != nil {
		t.Fatal(err)
	}
	if g := p.sent("global"); len(g) != 1 || g[0]["action"] != "enter" || g[0]["display"] != float64(overlayID) {
		t.Fatalf("globals %v", g)
	}
}

// An app that lands on the phone's own screen refused the display: the
// gateway moves the task there. One whose window did not show in time
// counts as on the display.
func TestOverlayLaunchLanding(t *testing.T) {
	p, d := newOverlayPhone(t)
	bg, err := d.OpenBackground(context.Background(), driver.BackgroundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p.set(func(p *overlayPhone) { p.landOn = 0 })
	if err := bg.Launch(context.Background(), "Settings"); !errors.Is(err, driver.ErrUnsupported) {
		t.Fatalf("landed on 0: %v", err)
	}
	p.set(func(p *overlayPhone) { p.landOn = -1 })
	if err := bg.Launch(context.Background(), "Settings"); err != nil {
		t.Fatalf("landing unknown: %v", err)
	}
}

// A display Android removed, or one the lock turned off, ends the
// background instead of reading as empty.
func TestOverlayEnds(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(p *overlayPhone)
	}{
		{"removed", func(p *overlayPhone) { p.open = false }},
		{"locked", func(p *overlayPhone) { p.locked = true }},
		{"locked and untracked", func(p *overlayPhone) { p.locked, p.display = true, nil }},
	} {
		p, d := newOverlayPhone(t)
		bg, err := d.OpenBackground(context.Background(), driver.BackgroundOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := bg.Observe(context.Background(), driver.ObserveOptions{}); err != nil {
			t.Fatalf("%s: first read: %v", c.name, err)
		}
		p.set(c.set)
		s, err := bg.Observe(context.Background(), driver.ObserveOptions{})
		if err == nil || bg.(driver.Ender).Ended() == nil {
			t.Errorf("%s: read %+v, %v; ended %v", c.name, s, err, bg.(driver.Ender).Ended())
		}
	}
}

// Moving the apps for a handoff closes the display, which puts its apps
// under the main display's, and starts the app in front on top. With no
// app in front nothing moves and the display stays.
func TestOverlayMoveAppsToMain(t *testing.T) {
	p, d := newOverlayPhone(t)
	bg, err := d.OpenBackground(context.Background(), driver.BackgroundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m := bg.(driver.AppMover)
	p.set(func(p *overlayPhone) { p.display = nil })
	if n, err := m.MoveAppsToMain(context.Background()); n != 0 || err != nil || !p.isOpen() {
		t.Fatalf("no app: moved %d, %v", n, err)
	}
	p.set(func(p *overlayPhone) { p.display = settings() })
	if n, err := m.MoveAppsToMain(context.Background()); n != 1 || err != nil || p.isOpen() {
		t.Fatalf("Settings in front: moved %d, %v", n, err)
	}
	l := p.sent("launch")
	if len(l) != 1 || l[0]["package"] != "com.android.settings" || l[0]["display"] != nil {
		t.Fatalf("launches %v", l)
	}
}
