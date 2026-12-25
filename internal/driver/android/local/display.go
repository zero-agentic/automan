package local

import (
	"context"
	"errors"
	"fmt"
	"image"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/driver/android/companion"
	"github.com/zero-agentic/automan/internal/screen"
)

// display is what the kinds of background screens share: a display other
// than the main one that the accessibility service reads and touches by
// its id. What each kind does its own way goes through route.
type display struct {
	d     *Device
	id    int
	w, h  int
	route displayRoute

	mu sync.Mutex
	// The last app started on the display, for launchGrace.
	launchPkg  string
	launchedAt time.Time
	nudges     int
	// readOnce: accessibility read the display's windows once, so it can see
	// the display (see untracked).
	readOnce bool
}

// displayRoute is the part of a background screen that depends on how it
// was opened.
type displayRoute interface {
	// nudge sends nudge step 1 (a key that does nothing) or 2 (a second
	// start of the app); see launchGrace.
	nudge(ctx context.Context, step int)
	// key presses a key on the display.
	key(ctx context.Context, k driver.Key) error
}

// DisplayID is the display's id.
func (b *display) DisplayID() int { return b.id }

func (b *display) Info() driver.Info {
	i := b.d.Info()
	i.Backend = "accessibility+display"
	return i
}

// Observe reads the display's windows.
func (b *display) Observe(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, error) {
	t, err := b.d.c.Dump(ctx, companion.DumpOptions{Display: b.id})
	if err != nil {
		if errors.Is(err, driver.ErrUnsupported) && ctx.Err() == nil && b.untracked(time.Now()) {
			// Not tracked by accessibility yet (see launchGrace): an
			// empty display, not one Automan cannot read.
			b.sendNudge(ctx, time.Now())
			return b.emptyScreen(), nil
		}
		if errors.Is(err, driver.ErrUnsupported) && ctx.Err() == nil && b.wasRead() {
			// Accessibility read the display before and stopped tracking
			// it when its last window went: the app left it (Back from
			// its first screen, a crash, Android stopping it). An empty
			// display, or the gateway would move the task to the phone's
			// own screen.
			return b.emptyScreen(), nil
		}
		return nil, b.d.wrap(err)
	}
	b.mu.Lock()
	b.readOnce = true
	b.mu.Unlock()
	s := agentScreen(t, b.d.app.Package)
	s.CapturedAt = b.d.c.HostTime(t.Time)
	if s.App.Name == "" {
		s.App.Name = b.d.appName(s.App.ID)
	}
	if s.App.ID == "" {
		b.sendNudge(ctx, time.Now())
	}
	return s, nil
}

// Right after an app starts on the display, accessibility may not track
// the display yet (the companion answers unsupported, "not open to
// accessibility services") or show only the splash screen, which it
// leaves out. On the API 36 emulator the first read after the launch
// failed that way, and the gateway then moved the task to the phone's own
// screen for good. As desktop Automan does (internal/driver/android,
// launchGrace), such reads count as an empty display for a while, and
// nudge the display once each: a key that does nothing, then a second
// start of the app.
const (
	launchGrace      = 10 * time.Second
	nudgeKeyAfter    = 1500 * time.Millisecond
	nudgeStartAfter  = 4 * time.Second
	nudgeAfterLaunch = 15 * time.Second
	keycodeUnknown   = 0 // KEYCODE_UNKNOWN: apps ignore it, but it counts as input on the display
)

// untracked reports whether a read that finds the display untracked at
// now means an empty display: before any app was started on it, or
// within launchGrace of the last start.
func (b *display) untracked(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.launchedAt.IsZero() || now.Sub(b.launchedAt) < launchGrace
}

// wasRead reports whether accessibility read the display's windows
// before.
func (b *display) wasRead() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.readOnce
}

// launched notes that pkg was just started on the display.
func (b *display) launched(pkg string) {
	b.mu.Lock()
	b.launchPkg, b.launchedAt, b.nudges = pkg, time.Now(), 0
	b.mu.Unlock()
}

// nudgeDue says which nudge, if any, is due at now for a read that found
// no app on the display: 1 for the key, 2 for starting the app again, 0
// for none. It counts the nudge as sent.
func (b *display) nudgeDue(now time.Time) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.launchedAt.IsZero() || b.launchPkg == "" {
		return 0
	}
	since := now.Sub(b.launchedAt)
	if since >= nudgeAfterLaunch {
		return 0
	}
	switch {
	case b.nudges == 0 && since >= nudgeKeyAfter:
		b.nudges = 1
		return 1
	case b.nudges == 1 && since >= nudgeStartAfter:
		b.nudges = 2
		return 2
	}
	return 0
}

// sendNudge sends the nudge that is due, if any (see launchGrace).
func (b *display) sendNudge(ctx context.Context, now time.Time) {
	if step := b.nudgeDue(now); step != 0 {
		b.route.nudge(ctx, step)
	}
}

// emptyScreen is the display with nothing on it that accessibility shows.
func (b *display) emptyScreen() *screen.Screen {
	o := "portrait"
	if b.w > b.h {
		o = "landscape"
	}
	return &screen.Screen{Width: b.w, Height: b.h, Orientation: o, CapturedAt: time.Now()}
}

// Screenshot is not offered: the core on the phone sends no pictures.
func (b *display) Screenshot(ctx context.Context) (image.Image, error) {
	return nil, fmt.Errorf("local: screenshots of a background display: %w", driver.ErrUnsupported)
}

func (b *display) gesture(ctx context.Context, strokes ...companion.Stroke) error {
	return b.d.wrap(b.d.c.Gesture(ctx, b.id, strokes...))
}

func (b *display) Tap(ctx context.Context, p screen.Point, opt driver.TapOptions) error {
	if opt.LongPress && opt.Taps() > 1 {
		return errors.New("local: a long press taps once")
	}
	dur := tapDuration
	if opt.LongPress {
		dur = longPressDuration
	}
	return b.gesture(ctx, companion.TapStrokes(p, dur, opt.Taps(), driver.MultiTapHold, driver.MultiTapGap)...)
}

func (b *display) Swipe(ctx context.Context, from, to screen.Point, dur time.Duration) error {
	if dur <= 0 {
		dur = swipeDuration
	}
	return b.gesture(ctx, companion.Stroke{Points: []screen.Point{from, to}, Duration: dur})
}

func (b *display) Type(ctx context.Context, text string, opt driver.TypeOptions) error {
	r, err := b.d.c.SetText(ctx, companion.Target{}, text, companion.SetTextOptions{
		Append: opt.Append, Submit: opt.Submit, Display: b.id,
	})
	if err != nil {
		return b.d.wrap(err)
	}
	if opt.Submit && !r.Submitted {
		return b.Key(ctx, driver.KeyEnter)
	}
	return nil
}

func (b *display) Key(ctx context.Context, k driver.Key) error { return b.route.key(ctx, k) }

func (b *display) Apps(ctx context.Context) ([]driver.App, error) { return b.d.Apps(ctx) }

// WaitSettled waits for the service's events to calm down.
func (b *display) WaitSettled(ctx context.Context, max time.Duration) (bool, error) {
	ok, err := b.d.c.WaitSettled(ctx, max)
	return ok, b.d.wrap(err)
}
