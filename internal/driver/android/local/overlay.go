package local

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/driver/android/companion"
	"github.com/zero-agentic/automan/internal/screen"
)

// Background screens without Wireless debugging
// (docs/notes/android-overlay-display.md): Android's overlay display,
// which the app opens once the person granted it WRITE_SECURE_SETTINGS,
// on Android 16 and later. Android shows it in a window of its own that
// takes no touches, and turns it off with the main display while the
// phone is locked. Apps start there with the app's launch; reads and
// input go through the accessibility service as on scrcpy's display.

// minOverlaySDK is the first Android whose accessibility tracks an overlay
// display: Android 16.
const minOverlaySDK = 36

// overlayOn reports whether the overlay display is available, as the app
// last said (refreshOverlay).
func (d *Device) overlayOn() bool {
	d.bgMu.Lock()
	defer d.bgMu.Unlock()
	return d.displayInput && d.overlay.Available
}

// refreshOverlay asks the app, in the background and one ask at a time,
// whether the overlay display is available. Provider.List calls it, so
// that BackgroundSupported, which runs under the gateway's lock, reads the
// answer without asking; the app answers each connection's requests in
// turn, and List does not wait behind a task's.
func (d *Device) refreshOverlay() {
	if d.sdk < minOverlaySDK || !d.overlayAsking.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer d.overlayAsking.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), overlayAskWait)
		defer cancel()
		d.askOverlay(ctx)
	}()
}

// overlayAskWait bounds one refreshOverlay.
const overlayAskWait = 30 * time.Second

// askOverlay asks the app whether the overlay display is available.
func (d *Device) askOverlay(ctx context.Context) {
	st, err := d.c.OverlayDisplayState(ctx)
	if err != nil {
		st = &companion.OverlayDisplay{}
	}
	d.bgMu.Lock()
	d.overlay = *st
	d.bgMu.Unlock()
}

// openOverlay opens the overlay display at the main display's size.
func (d *Device) openOverlay(ctx context.Context, opt driver.BackgroundOptions) (driver.Device, error) {
	m, locked, err := d.mainDisplay(ctx)
	if err != nil {
		return nil, err
	}
	if locked {
		return nil, fmt.Errorf("local: the overlay display is off while the phone is locked: %w", driver.ErrUnsupported)
	}
	od, err := d.c.OpenOverlayDisplay(ctx, m.Width, m.Height, m.DensityDPI)
	var ce *companion.Error
	if err != nil && !errors.As(err, &ce) {
		// Cancelled or cut off: the app may open it still.
		cctx, cancel := context.WithTimeout(context.Background(), overlayCloseWait)
		if cerr := d.c.CloseOverlayDisplay(cctx, 0); cerr != nil {
			slog.Warn("local: closing the overlay display after a failed open", "err", cerr)
		}
		cancel()
	}
	if companion.IsCode(err, "busy") {
		return nil, fmt.Errorf("local: the developer option Simulate secondary displays is in use: %w", driver.ErrUnsupported)
	}
	if err != nil {
		return nil, fmt.Errorf("local: overlay display: %w", d.wrap(err))
	}
	d.bgMu.Lock()
	d.overlay = *od
	d.bgMu.Unlock()
	b := &OverlayBackground{display: display{d: d, id: od.ID, w: m.Width, h: m.Height}}
	b.route = b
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

// OverlayBackground is the overlay display the app opened for a task.
type OverlayBackground struct {
	display

	// Under display.mu.
	ended  error
	closed bool
}

// errOverlayLocked is why the overlay display ended when the phone locked.
var errOverlayLocked = errors.New("the phone locked, which turns the overlay display off")

// Observe reads the display's windows. A display Android removed, or one
// the phone's lock turned off, ends the background (Ended): the gateway
// then moves the task on, never reading it as empty.
func (b *OverlayBackground) Observe(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, error) {
	s, err := b.display.Observe(ctx, opt)
	if ctx.Err() != nil {
		return s, err
	}
	switch {
	case errors.Is(err, driver.ErrNotFound):
		return nil, b.end(fmt.Errorf("Android removed the overlay display: %w", err))
	case err == nil && s.Locked:
		return nil, b.end(errOverlayLocked)
	case err != nil || s.App.ID == "":
		// Untracked or empty: the lock may have turned it off.
		if locked, lerr := b.d.Locked(ctx); lerr == nil && locked {
			return nil, b.end(errOverlayLocked)
		}
	}
	return s, err
}

func (b *OverlayBackground) end(why error) error {
	b.mu.Lock()
	if b.ended == nil {
		b.ended = why
	}
	b.mu.Unlock()
	return fmt.Errorf("local: %w", why)
}

// Ended implements driver.Ender.
func (b *OverlayBackground) Ended() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ended
}

// nudge implements displayRoute: there is no key that does nothing, so
// only the second start of the app.
func (b *OverlayBackground) nudge(ctx context.Context, step int) {
	if step != 2 {
		return
	}
	b.mu.Lock()
	pkg := b.launchPkg
	b.mu.Unlock()
	_, _ = b.d.c.Launch(ctx, pkg, b.id)
}

// key implements displayRoute: enter with the service on the display.
// Android sends back, home and recents to the main display, the person's.
func (b *OverlayBackground) key(ctx context.Context, k driver.Key) error {
	switch k {
	case driver.KeyEnter:
		return b.d.wrap(b.d.c.Global(ctx, b.id, string(k)))
	case driver.KeyBack, driver.KeyHome, driver.KeyRecents:
		return fmt.Errorf("local: %s on the overlay display would reach the person's screen: use the app's own back or up button: %w",
			k, driver.ErrUnsupported)
	}
	return fmt.Errorf("local: key %q: %w", k, driver.ErrUnsupported)
}

// Launch starts an app on the display.
func (b *OverlayBackground) Launch(ctx context.Context, app string) error {
	pkg, err := b.d.resolve(ctx, app)
	if err != nil {
		return err
	}
	landed, err := b.d.c.Launch(ctx, pkg, b.id)
	if err != nil {
		return fmt.Errorf("local: launch %q: %w", app, b.d.wrap(err))
	}
	if landed == 0 {
		// The app refused a second display: the gateway moves the task to
		// the phone's own screen.
		return fmt.Errorf("local: %s runs only on the phone's own screen: %w", pkg, driver.ErrUnsupported)
	}
	b.launched(pkg)
	return nil
}

// Stream is not offered: Android shows the display itself.
func (b *OverlayBackground) Stream(ctx context.Context, _ driver.StreamOptions) (driver.Stream, error) {
	return nil, fmt.Errorf("local: live video of the overlay display: %w", driver.ErrUnsupported)
}

// MoveAppsToMain implements driver.AppMover. Closing the display moves its
// apps under the main display's, so the app in front is started there
// again, on top; the gateway's Close then finds it closed. Nothing moves,
// and the display stays, without an app in front.
func (b *OverlayBackground) MoveAppsToMain(ctx context.Context) (int, error) {
	t, err := b.d.c.Dump(ctx, companion.DumpOptions{Display: b.id, MaxNodes: 1})
	if errors.Is(err, driver.ErrUnsupported) {
		return 0, nil // accessibility tracks no window there
	}
	if err != nil {
		return 0, b.d.wrap(err)
	}
	front := agentScreen(t, b.d.app.Package).App.ID
	if front == "" {
		return 0, nil
	}
	b.mu.Lock()
	b.launchPkg, b.launchedAt = "", time.Time{} // no more nudges
	b.mu.Unlock()
	if err := b.d.c.CloseOverlayDisplay(ctx, b.id); err != nil {
		return 0, b.d.wrap(err)
	}
	if _, err := b.d.c.Launch(ctx, front, 0); err != nil {
		slog.Warn("local: raising the app from the overlay display", "app", front, "err", err)
	}
	return 1, nil
}

// Close closes the display, not one opened since; Android moves the apps
// on it under the main display's.
func (b *OverlayBackground) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.mu.Unlock()
	d := b.d
	d.bgMu.Lock()
	if d.bg == b {
		d.bg = nil
	}
	d.bgMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), overlayCloseWait)
	defer cancel()
	err := d.c.CloseOverlayDisplay(ctx, b.id)
	d.askOverlay(ctx)
	return d.wrap(err)
}

// overlayCloseWait bounds closing the display.
const overlayCloseWait = 20 * time.Second

var (
	_ driver.Device   = (*OverlayBackground)(nil)
	_ driver.Settler  = (*OverlayBackground)(nil)
	_ driver.Ender    = (*OverlayBackground)(nil)
	_ driver.AppMover = (*OverlayBackground)(nil)
)
