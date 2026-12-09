package local

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/driver/android/adb"
	"github.com/zero-agentic/automan/internal/driver/android/companion"
	"github.com/zero-agentic/automan/internal/driver/android/scrcpy"
	"github.com/zero-agentic/automan/internal/screen"
)

// Background displays on the phone itself (docs/notes/android-wadb.md):
// with the shell user's adb connection that Wireless debugging gives the
// app (package wadb), the core runs the same scrcpy server as desktop Automan
// to create a virtual display, starts the task's apps there and takes its
// video for the floating window. Reads and input on it go through the
// accessibility service, which takes a display id (FeatureDisplays,
// FeatureDisplayInput), so injected input, which some phones drop on
// virtual displays, is needed only for keys the service has no action for.

// Shell is the shell user's adb connection to the phone's own adbd.
type Shell interface {
	// On reports whether the person turned background displays on: the
	// phone then offers them to the gateway, and Client tries to connect.
	On() bool
	// Client returns an adb client whose Direct reaches the phone's adbd,
	// or an error saying what the person has to do first (pair, turn
	// Wireless debugging on).
	Client(ctx context.Context) (*adb.Client, error)
}

// shellSerial is the serial the adb client is given: Direct ignores it.
const shellSerial = "self"

// minBackgroundSDK is the first Android whose virtual displays stay
// usable while the phone is locked: Android 13.
const minBackgroundSDK = 33

// SetShell gives the phone the shell connection that background displays
// need; nil takes it away.
func (p *Provider) SetShell(s Shell) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shell = s
	if p.dev != nil {
		p.dev.setShell(s)
	}
}

func (d *Device) setShell(s Shell) {
	d.bgMu.Lock()
	d.shell = s
	d.bgMu.Unlock()
}

func (d *Device) shellOn() (Shell, bool) {
	d.bgMu.Lock()
	s := d.shell
	d.bgMu.Unlock()
	return s, s != nil && s.On() && d.sdk >= minBackgroundSDK && d.displayInput
}

// BackgroundSupported implements driver.BackgroundSupporter: while the
// person has background displays on, on Android 13 and later, or the
// overlay display is available (overlay.go).
func (d *Device) BackgroundSupported() bool {
	_, ok := d.shellOn()
	return ok || d.overlayOn()
}

// BackgroundByDefault implements driver.BackgroundDefaulter: turning
// either route on is the person's choice of background displays.
func (d *Device) BackgroundByDefault() bool { return d.BackgroundSupported() }

// OpenBackground implements driver.Backgrounder: over Wireless debugging
// while the person has it on and it connects, else on the overlay display
// while it is available. Errors leave the task on the phone's own screen
// (the gateway says so to the agent).
func (d *Device) OpenBackground(ctx context.Context, opt driver.BackgroundOptions) (driver.Device, error) {
	var shellErr error
	if sh, ok := d.shellOn(); ok {
		cl, err := sh.Client(ctx)
		if err == nil {
			return d.openDisplay(ctx, cl, opt)
		}
		shellErr = err
	}
	if d.overlayOn() {
		if shellErr != nil {
			slog.Info("local: Wireless debugging did not connect, the overlay display instead", "err", shellErr)
		}
		return d.openOverlay(ctx, opt)
	}
	if shellErr != nil {
		return nil, shellErr
	}
	return nil, fmt.Errorf("local: background displays are off: %w", driver.ErrUnsupported)
}

// mainDisplay reads the main display, whose size a background display
// takes so that apps lay out as the person knows them, and whether the
// phone is locked.
func (d *Device) mainDisplay(ctx context.Context) (companion.Display, bool, error) {
	t, err := d.c.Dump(ctx, companion.DumpOptions{MaxNodes: 1})
	if err != nil {
		return companion.Display{}, false, d.wrap(err)
	}
	if t.Display.Width <= 0 || t.Display.Height <= 0 {
		return companion.Display{}, false, errors.New("local: the main display's size is unknown")
	}
	return t.Display, t.Locked, nil
}

// openDisplay opens scrcpy's virtual display over the shell connection.
func (d *Device) openDisplay(ctx context.Context, cl *adb.Client, opt driver.BackgroundOptions) (driver.Device, error) {
	m, _, err := d.mainDisplay(ctx)
	if err != nil {
		return nil, err
	}
	w, h, dpi := m.Width, m.Height, m.DensityDPI
	s, err := scrcpy.Start(ctx, cl, shellSerial, scrcpy.Options{
		// The floating window shows it small; the agent reads the tree.
		MaxSize:      1280,
		MaxFPS:       30,
		VideoBitRate: 4_000_000,
		Virtual:      &scrcpy.VirtualDisplay{Width: w, Height: h, DPI: dpi, NoSystemDecorations: true},
		// The keyboard stays on the display, off the person's screen.
		DisplayIMEPolicy: "local",
	})
	if err != nil {
		return nil, fmt.Errorf("local: background display: %w", err)
	}
	id, err := s.DisplayID(ctx)
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("local: background display: %w", err)
	}
	b := &Background{display: display{d: d, id: id, w: w, h: h}, s: s, done: make(chan struct{})}
	b.route = b
	go b.read()
	if opt.App != "" {
		if err := b.Launch(ctx, opt.App); err != nil {
			b.Close()
			return nil, err
		}
	}
	d.bgMu.Lock()
	d.bg = b
	d.bgMu.Unlock()
	return b, nil
}

// Background is a virtual display the core created for a task, through
// scrcpy's server over Wireless debugging.
type Background struct {
	display
	s *scrcpy.Session

	// Under display.mu.
	vw, vh int     // the video's size
	sub    *stream // the one consumer of the video
	reset  time.Time
	closed bool
	done   chan struct{}
}

// read hands the video to the consumer until the session ends.
func (b *Background) read() {
	defer close(b.done)
	for {
		p, err := b.s.ReadPacket()
		if err != nil {
			b.mu.Lock()
			sub := b.sub
			b.sub = nil
			b.mu.Unlock()
			if sub != nil {
				sub.end(err)
			}
			return
		}
		b.mu.Lock()
		if p.Session {
			b.vw, b.vh = p.Width, p.Height
		}
		sub := b.sub
		b.mu.Unlock()
		if sub != nil && !p.Session {
			sub.push(p)
		}
	}
}

func (b *Background) resetVideo() {
	b.mu.Lock()
	if time.Since(b.reset) < time.Second {
		b.mu.Unlock()
		return
	}
	b.reset = time.Now()
	b.mu.Unlock()
	_ = b.s.Send(scrcpy.ResetVideo())
}

// nudge implements displayRoute.
func (b *Background) nudge(ctx context.Context, step int) {
	switch step {
	case 1:
		if err := b.s.Send(scrcpy.InjectKeycode(scrcpy.ActionDown, keycodeUnknown, 0, 0)); err == nil {
			_ = b.s.Send(scrcpy.InjectKeycode(scrcpy.ActionUp, keycodeUnknown, 0, 0))
		}
	case 2:
		b.mu.Lock()
		pkg := b.launchPkg
		b.mu.Unlock()
		_, _ = b.s.StartApp(ctx, pkg)
	}
}

// Touch implements driver.Toucher for the person's hand in the floating
// window, with scrcpy's injected touches: the point is in the video's
// pixels.
func (b *Background) Touch(ctx context.Context, a driver.TouchAction, p screen.Point) error {
	var action uint8
	switch a {
	case driver.TouchDown:
		action = scrcpy.ActionDown
	case driver.TouchMove:
		action = scrcpy.ActionMove
	case driver.TouchUp:
		action = scrcpy.ActionUp
	default:
		return fmt.Errorf("local: touch %q: %w", a, driver.ErrUnsupported)
	}
	b.mu.Lock()
	vw, vh := b.vw, b.vh
	b.mu.Unlock()
	if vw == 0 || vh == 0 {
		vw, vh = b.w, b.h
	}
	pressure := 1.0
	if a == driver.TouchUp {
		pressure = 0
	}
	pos := scrcpy.Position{X: int32(p.X), Y: int32(p.Y), Width: uint16(vw), Height: uint16(vh)}
	return b.s.Send(scrcpy.InjectTouch(action, scrcpy.PointerGenericFinger, pos, pressure, 0, 0))
}

// key implements displayRoute: back or enter with the service on the
// display, and the other keys with scrcpy's injected key events.
func (b *Background) key(ctx context.Context, k driver.Key) error {
	switch k {
	case driver.KeyBack, driver.KeyEnter:
		err := b.d.c.Global(ctx, b.id, string(k))
		if !companion.IsCode(err, companion.CodeNotFocused) {
			return b.d.wrap(err)
		}
		// Back needs the display to have the phone's focus: inject it.
	}
	code, ok := keycodes[k]
	if !ok {
		return fmt.Errorf("local: key %q: %w", k, driver.ErrUnsupported)
	}
	if err := b.s.Send(scrcpy.InjectKeycode(scrcpy.ActionDown, code, 0, 0)); err != nil {
		return err
	}
	return b.s.Send(scrcpy.InjectKeycode(scrcpy.ActionUp, code, 0, 0))
}

// keycodes are Android's KEYCODE_ values for the keys scrcpy injects.
var keycodes = map[driver.Key]int32{
	driver.KeyBack:    4,
	driver.KeyHome:    3,
	driver.KeyRecents: 187,
	driver.KeyEnter:   66,
}

// Launch starts an app on the display.
func (b *Background) Launch(ctx context.Context, app string) error {
	pkg, err := b.d.resolve(ctx, app)
	if err != nil {
		return err
	}
	started, err := b.s.StartApp(ctx, pkg)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			return fmt.Errorf("local: launch %q: %w", app, driver.ErrNotFound)
		}
		return err
	}
	if started.Display != b.id {
		// The app refused a second display: the gateway moves the task to
		// the phone's own screen.
		return fmt.Errorf("local: %s runs only on the phone's own screen: %w", pkg, driver.ErrUnsupported)
	}
	b.launched(pkg)
	return nil
}

// Stream implements driver.Device: the display's video, for the floating
// window and the recording.
func (b *Background) Stream(ctx context.Context, _ driver.StreamOptions) (driver.Stream, error) {
	st := &stream{b: b, ch: make(chan driver.Packet, streamBuffer), waitStart: true}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, fmt.Errorf("local: the background display closed: %w", driver.ErrOffline)
	}
	old := b.sub
	b.sub = st
	b.mu.Unlock()
	if old != nil {
		old.end(errors.New("local: replaced by a new stream"))
	}
	b.resetVideo()
	return st, nil
}

// Locked implements driver.LockReporter: from Android 13 a virtual display
// works while the phone is locked.
func (b *Background) Locked(ctx context.Context) (bool, error) { return false, nil }

// Done is closed once the display is gone.
func (b *Background) Done() <-chan struct{} { return b.done }

// Close closes the display and the apps on it.
func (b *Background) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.mu.Unlock()
	b.d.bgMu.Lock()
	if b.d.bg == b {
		b.d.bg = nil
	}
	b.d.bgMu.Unlock()
	return b.s.Close()
}

// streamBuffer is how many packets a slow consumer may fall behind before
// packets are dropped until a fresh key frame.
const streamBuffer = 128

// stream is the display's video for one consumer, from a configuration
// packet on, as the desktop driver's.
type stream struct {
	b  *Background
	ch chan driver.Packet

	mu        sync.Mutex
	waitStart bool
	dropping  bool
	closed    bool
	err       error
}

func (st *stream) push(p scrcpy.Packet) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.closed {
		return
	}
	switch {
	case st.dropping:
		if len(st.ch) > cap(st.ch)/2 {
			return
		}
		if !p.Config {
			go st.b.resetVideo()
			return
		}
		st.dropping = false
	case st.waitStart:
		if !p.Config {
			return
		}
		st.waitStart = false
	}
	select {
	case st.ch <- driver.Packet{Data: p.Data, PTS: p.PTS, Config: p.Config, KeyFrame: p.KeyFrame}:
	default:
		st.dropping = true
	}
}

// RequestKeyFrame asks the encoder for a fresh configuration and key frame.
func (st *stream) RequestKeyFrame() { st.b.resetVideo() }

func (st *stream) end(err error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.closed {
		return
	}
	st.closed, st.err = true, err
	close(st.ch)
}

func (st *stream) Codec() driver.Codec {
	switch st.b.s.Codec {
	case scrcpy.CodecH265:
		return driver.HEVC
	}
	return driver.H264
}

func (st *stream) Size() (int, int) {
	st.b.mu.Lock()
	defer st.b.mu.Unlock()
	return st.b.vw, st.b.vh
}

func (st *stream) Packets() <-chan driver.Packet { return st.ch }

func (st *stream) Err() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.err
}

func (st *stream) Close() error {
	st.b.mu.Lock()
	if st.b.sub == st {
		st.b.sub = nil
	}
	st.b.mu.Unlock()
	st.end(nil)
	return nil
}

var (
	_ driver.Backgrounder        = (*Device)(nil)
	_ driver.BackgroundDefaulter = (*Device)(nil)
	_ driver.BackgroundSupporter = (*Device)(nil)
	_ driver.Device              = (*Background)(nil)
	_ driver.Settler             = (*Background)(nil)
	_ driver.LockReporter        = (*Background)(nil)
	_ driver.Toucher             = (*Background)(nil)
)

// BackgroundTouch sends the person's finger on the floating window to the
// background display a task works on; driver.ErrNotFound when none is
// open, driver.ErrUnsupported for one that takes no touches.
func (p *Provider) BackgroundTouch(ctx context.Context, a driver.TouchAction, pt screen.Point) error {
	p.mu.Lock()
	d := p.dev
	p.mu.Unlock()
	if d == nil {
		return fmt.Errorf("local: no background display: %w", driver.ErrNotFound)
	}
	d.bgMu.Lock()
	b := d.bg
	d.bgMu.Unlock()
	if b == nil {
		return fmt.Errorf("local: no background display: %w", driver.ErrNotFound)
	}
	t, ok := b.(driver.Toucher)
	if !ok {
		return fmt.Errorf("local: the background display takes no touches: %w", driver.ErrUnsupported)
	}
	return t.Touch(ctx, a, pt)
}

// Routes to a background display, as BackgroundRoute names them.
const (
	RouteDisplay = "display" // scrcpy's virtual display over Wireless debugging
	RouteOverlay = "overlay" // Android's overlay display
)

// BackgroundRoute reports the route of the background display open now,
// "" when none is.
func (p *Provider) BackgroundRoute() string {
	p.mu.Lock()
	d := p.dev
	p.mu.Unlock()
	if d == nil {
		return ""
	}
	d.bgMu.Lock()
	defer d.bgMu.Unlock()
	switch d.bg.(type) {
	case *Background:
		return RouteDisplay
	case *OverlayBackground:
		return RouteOverlay
	}
	return ""
}
