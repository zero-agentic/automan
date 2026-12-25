package gateway

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/screen"
)

// Unlock without asking (issue #231). The person unlocks a phone from the
// computer with a button (wake.go). For long tasks they may instead let
// Automan unlock one phone for agents' tasks for 1, 4, 8, 12 or 24 hours: an
// unlock window, per phone and off by default.
//
// Opening one (OpenUnlockWindow) takes the phone's saved PIN from
// Options.PIN. The gateway keeps the PIN as bytes in memory only: never on disk,
// in the log or in a step. The window ends, and the bytes are zeroed, when
// it runs out; when the person ends it (EndUnlockWindow); when they turn
// Settings › Unlock from this computer off (EndUnlockWindows) or change or
// delete the phone's PIN (the client ends the window then); when the phone
// is removed; when Automan stops (Close; an automatic update waits for the
// window to end, apps/desktop/ui/update.go); and when the phone does not accept the PIN.
//
// It is used in one case only: an agent's step needs the phone's own
// screen and finds it locked, where the agent got device_locked before.
// Automan enters the PIN there and goes on with the step; a phone_handoff
// that asks for nothing but the unlock (unlockOnly) is answered the same
// way, at once. Tasks of Ask Automan count as any agent's, and so does every
// agent the person lets use the phone: an agent's name is what its client
// says, so the window is the phone's, not an agent's. It is not used while
// no task runs on the phone, while the person has taken it over or paused
// it, while an approval waits for them on it, for a task on a background
// display (background.go), or for a run
// nobody started (a schedule's, AgentInfo.Unattended): a window never
// unlocks a phone for a schedule. The PIN goes in as from the computer: only on
// the lock screen, with no agent action meanwhile and nothing of the PIN
// pad recorded. Every unlock, done or failed, is a step of the task. A
// phone that does not accept the PIN is never tried again, since phones
// lock out or wipe after repeated failures: the window ends at once and the
// unlock card shows (Needs). The phone is not kept awake: it locks as it
// would, and the next step unlocks it again. The first unlock after the
// phone restarts stays the person's: on an Android phone that has not been
// unlocked since it started (driver.BootUnlockReporter), the window enters
// nothing and stays open, the agent gets device_locked, and the unlock card
// shows until the person unlocks the phone, on it or from the computer. An
// iPhone that just restarted is not ready for Automan until it is unlocked on
// it.
//
// Auto and Full access unlock the same way (Full access 2026-12-09, Auto
// 2026-12-15): a lease whose mode unlocks (modeOf, policy.Mode.Unlocks)
// gets its locked phone unlocked as if a window were open.
// The PIN is read for each unlock (Options.PIN, which answers only while Settings › Unlock from this computer is on and a PIN is
// saved) and forgotten after it. Every rule above holds but two: it also
// unlocks for a run nobody started, since the person chose its mode for
// it, and there is no window to end. A phone where an unlock failed, or whose
// PIN could not be read, is left to the person instead (modeOff) until it is
// seen unlocked, and a PIN the phone refused is never entered again
// (pinRefused). An open window goes first.

// UnlockWindowLengths are the lengths an unlock window may have.
var UnlockWindowLengths = []time.Duration{time.Hour, 4 * time.Hour, 8 * time.Hour, 12 * time.Hour, 24 * time.Hour}

// ErrUnlockWindowEnded is returned by OpenUnlockWindow when the window was
// ended, or the phone removed, while it was opening.
var ErrUnlockWindowEnded = errors.New("unlock without asking was turned off, or the phone removed, while it was turning on")

// windowActWait bounds how long an unlock waits for an action that still
// runs on the phone, for a gate that does not hold the action lock.
const windowActWait = 10 * time.Second

// windowFailedNote tells the agent why it got device_locked although an
// unlock window was open.
const windowFailedNote = "Automan could not unlock the phone with its saved PIN, so unlocking without asking has ended."

// modeFailedNote tells the agent why it got device_locked although the
// task's mode unlocks.
const modeFailedNote = "Automan could not unlock the phone with its saved PIN, so it will not try again until the phone is unlocked."

// windowRestartNote tells the agent why it got device_locked although an
// unlock window is open or the task's mode unlocks.
const windowRestartNote = "The phone has not been unlocked since it restarted, and that first unlock is the person's, so Automan did not unlock it."

// bootCheckWait bounds asking the phone whether it was unlocked since it
// started.
const bootCheckWait = 5 * time.Second

// errFirstUnlock stands, in recordWindowUnlock, for a phone that has not
// been unlocked since it restarted.
var errFirstUnlock = errors.New("the phone has not been unlocked since it restarted")

// windowStaleMessage answers an action that was about to run when the
// phone locked, and that an unlock window unlocked (windowStale).
const windowStaleMessage = "The phone locked just before the action, and Automan unlocked it with its saved PIN, as the person allows for now. Nothing was done. Look at the screen and decide again."

// unlockWindow is a phone's open unlock window. Guarded by g.mu.
type unlockWindow struct {
	dev *device
	pin []byte
	// until has no monotonic reading, so it compares by the wall clock: a
	// computer that slept does not stretch the window.
	until time.Time
	timer *time.Timer
}

// windowResult is what an unlock window, or the task's mode, did for a locked
// phone.
type windowResult int

const (
	windowUnused    windowResult = iota // nothing unlocks without asking: the phone stays locked
	windowUnlocked                      // Automan entered the window's PIN and the phone is unlocked
	modeUnlocked                        // Automan entered the PIN the task's mode read and the phone is unlocked
	windowNoNeed                        // the phone turned out to be unlocked already: nothing was entered
	windowFailed                        // the phone stayed locked, and the window ended
	modeFailed                          // the phone stayed locked, and the mode leaves it to the person
	windowRestarted                     // the phone has not been unlocked since it started, which is the person's to do: nothing was entered, and the window stays open
	windowOpened                        // the lock screen asked for nothing and Automan opened it, without a window (openlock.go)
)

// unlocked reports whether the phone is unlocked after r.
func (r windowResult) unlocked() bool {
	return r == windowUnlocked || r == modeUnlocked || r == windowNoNeed || r == windowOpened
}

// windowUse says how a gate may use an unlock window.
type windowUse int

const (
	windowTake  windowUse = iota // the caller does not hold d.act: the unlock takes it
	windowHeld                   // the caller holds d.act
	windowStale                  // the caller holds d.act for an action aimed at a screen read before the lock: it does not run
	windowNone                   // no unlock window
)

// OpenUnlockWindow opens an unlock window of length for the phone, one of
// UnlockWindowLengths, in place of one that is open. It returns ErrNoUnlock
// for a phone Automan cannot unlock from the computer, and the PIN source's
// error, such as secret.ErrNotFound.
func (g *Gateway) OpenUnlockWindow(deviceID string, length time.Duration) error {
	if !slices.Contains(UnlockWindowLengths, length) {
		return fmt.Errorf("unlock without asking lasts 1, 4, 8, 12 or 24 hours, not %s", length)
	}
	d, err := g.device(deviceID)
	if err != nil {
		return err
	}
	if g.opt.PIN == nil {
		return ErrNoUnlock
	}
	dev := g.driverOf(d)
	if dev == nil {
		return driver.ErrOffline
	}
	if _, ok := dev.(driver.Unlocker); !ok {
		return fmt.Errorf("%w (%s cannot enter a PIN from the computer)", ErrNoUnlock, d.name())
	}
	g.mu.Lock()
	epoch := g.windowEpoch
	g.mu.Unlock()
	pctx, cancel := context.WithTimeout(g.ctx, unlockPINTimeout)
	pin, err := g.opt.PIN(pctx, deviceID)
	cancel()
	if err != nil {
		return err
	}
	w := &unlockWindow{dev: d, pin: []byte(pin), until: time.Now().Add(length).Round(0)}
	pin = ""
	g.mu.Lock()
	if g.closed || d.removed || g.devices[deviceID] != d || g.windowEpoch != epoch {
		g.mu.Unlock()
		clear(w.pin)
		return ErrUnlockWindowEnded
	}
	g.endWindowLocked(deviceID, "replaced")
	w.timer = time.AfterFunc(length, func() { g.expireWindow(deviceID, w) })
	g.windows[deviceID] = w
	delete(g.pinRefused, deviceID)
	g.mu.Unlock()
	g.log.Info("unlock without asking: on", "device", deviceID, "until", w.until.Format(time.RFC3339))
	g.emit(Event{Kind: EventDevices, DeviceID: deviceID})
	g.emit(Event{Kind: EventNeeds, DeviceID: deviceID})
	return nil
}

// EndUnlockWindow ends the phone's unlock window, also one opening right
// now. A phone without one is no error.
func (g *Gateway) EndUnlockWindow(deviceID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.windowEpoch++
	g.endWindowLocked(deviceID, "ended by the person")
	delete(g.pinRefused, deviceID)
	return nil
}

// EndUnlockWindows ends every phone's unlock window, also the ones
// opening: Settings › Unlock from this computer was turned off.
func (g *Gateway) EndUnlockWindows() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.endWindowsLocked("unlocking from this computer was turned off")
}

// endWindowsLocked ends every unlock window and the ones opening.
func (g *Gateway) endWindowsLocked(why string) {
	g.windowEpoch++
	for id := range g.windows {
		g.endWindowLocked(id, why)
	}
}

// expireWindow ends w when it runs out, unless another window replaced it.
func (g *Gateway) expireWindow(id string, w *unlockWindow) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.windows[id] == w {
		g.endWindowLocked(id, "it ran out")
	}
}

// expireWindowsLocked ends the windows that ran out by the wall clock,
// which their timers miss while the computer sleeps (pollLocks).
func (g *Gateway) expireWindowsLocked(now time.Time) {
	for id, w := range g.windows {
		if !now.Before(w.until) {
			g.endWindowLocked(id, "it ran out")
		}
	}
}

// endWindowLocked ends the phone's unlock window, if it has one, and zeroes
// its PIN. why goes to the log.
func (g *Gateway) endWindowLocked(id, why string) {
	w := g.windows[id]
	if w == nil {
		return
	}
	delete(g.windows, id)
	clear(w.pin)
	w.pin = nil
	if w.timer != nil {
		w.timer.Stop()
	}
	g.log.Info("unlock without asking: off", "device", id, "why", why)
	g.emit(Event{Kind: EventDevices, DeviceID: id})
	g.emit(Event{Kind: EventNeeds, DeviceID: id})
}

// dropWindowLocked forgets the window of a phone that leaves the list.
func (g *Gateway) dropWindowLocked(id string) {
	g.endWindowLocked(id, "the phone was removed")
	delete(g.pinRefused, id)
	delete(g.modeOff, id)
}

// autoUnlockLocked reports whether the lease's locked phone may be unlocked
// with a PIN without asking now, and how: with its unlock window's (w), or,
// with w nil, as the lease's mode lets it (byMode: its mode unlocks), with
// the PIN Options.PIN reads. approvalID is as for unlockableLocked.
func (g *Gateway) autoUnlockLocked(l *lease, approvalID string, byMode bool) (w *unlockWindow, ok bool) {
	if !g.unlockableLocked(l, approvalID) {
		return nil, false
	}
	if w = g.windowOpenForLocked(l); w != nil {
		return w, true
	}
	id := l.dev.id
	return nil, byMode && g.opt.PIN != nil && !g.modeOff[id] && !g.pinRefused[id]
}

// unlocksItselfLocked reports whether the next step of the lease unlocks
// its locked phone without asking, for the unlock card: by the task's mode
// as last resolved (task.mode), since modeOf does not run under g.mu.
func (g *Gateway) unlocksItselfLocked(l *lease) bool {
	_, ok := g.autoUnlockLocked(l, "", l.task.mode.Unlocks())
	return ok
}

// windowOpenForLocked returns the phone's unlock window when it is open and
// may unlock the phone for the lease; nil otherwise. A window never unlocks
// for a run nobody started.
func (g *Gateway) windowOpenForLocked(l *lease) *unlockWindow {
	d := l.dev
	w := g.windows[d.id]
	if w == nil || w.dev != d {
		return nil
	}
	if !time.Now().Before(w.until) {
		g.endWindowLocked(d.id, "it ran out")
		return nil
	}
	if l.session.agent.Unattended {
		return nil
	}
	return w
}

// unlockableLocked reports whether anything may unlock the lease's phone
// without asking now, by a PIN or because the lock asks for nothing
// (openlock.go): the lease is the phone's and works on its own screen, the
// person does not hold the phone, and its driver unlocks. approvalID is the
// approval the call holds, if any: an approval that waits for the person on
// the phone keeps it locked, the call's own once the person answered it
// does not.
func (g *Gateway) unlockableLocked(l *lease, approvalID string) bool {
	if l == nil {
		return false
	}
	d := l.dev
	switch {
	case l.ended, d.lease != l, d.person, g.paused[d.id], !d.online, d.dev == nil, l.session == nil:
		return false
	case l.background():
		// The task works on a background display, which the lock does not
		// hold up.
		return false
	}
	if _, ok := d.dev.(driver.Unlocker); !ok {
		return false
	}
	busy, ok := g.approvals.Busy(d.id)
	return !ok || busy.ID == approvalID && busy.State != approval.Open
}

// windowUnlock enters the saved PIN on the lease's locked phone, when its
// unlock window or the lease's mode may unlock it now
// (autoUnlockLocked). held says whether the caller holds d.act; without it
// the unlock waits for the action that runs, as long as windowActWait. The
// PIN goes in only on the lock screen, once: a phone that does not take it
// ends the window, and the mode leaves it to the person (modeOff). It
// never goes in for the first unlock after the phone restarts
// (firstUnlockWaits). A lock screen that asks for nothing is opened first,
// with no window needed (openLock).
func (g *Gateway) windowUnlock(l *lease, approvalID string, held bool) windowResult {
	if r := g.openLock(l, approvalID, held); r.unlocked() {
		return r
	}
	d := l.dev
	byMode := l.session != nil && g.modeUnlocks(l)
	g.mu.Lock()
	w, ok := g.autoUnlockLocked(l, approvalID, byMode)
	dev := d.dev
	g.mu.Unlock()
	if !ok {
		return windowUnused
	}
	// Asked first, so that a phone left to the person gets no input and the
	// step does not wait for the action that runs.
	if g.firstUnlockWaits(l, dev, w) {
		return windowRestarted
	}
	var modePIN string
	if w == nil {
		// The mode reads the PIN for this unlock only.
		var err error
		if modePIN, err = g.modePIN(d); err != nil {
			return windowUnused
		}
	}
	r, err := g.unlockFor(l, held, "unlock without asking", func() (string, bool) {
		now, ok := g.autoUnlockLocked(l, approvalID, byMode)
		if !ok || (now == nil) != (w == nil) {
			return "", false
		}
		if w = now; w != nil {
			return string(w.pin), true
		}
		return modePIN, true
	}, func(start time.Time, err error) { g.recordWindowUnlock(l, start, w, err) })
	modePIN = ""
	if err != nil {
		g.mu.Lock()
		if errors.Is(err, driver.ErrLocked) {
			// The unlock card says the phone did not take the PIN.
			g.pinRefused[d.id] = true
		}
		// Never again with this PIN: the window ends, whichever it is now,
		// and the mode leaves the phone to the person.
		g.endWindowLocked(d.id, "the unlock failed")
		g.modeOff[d.id] = true
		g.mu.Unlock()
		g.emit(Event{Kind: EventNeeds, DeviceID: d.id})
		if errors.Is(err, driver.ErrLocked) {
			g.setLocked(d, true)
		}
	}
	switch {
	case w == nil && r == windowUnlocked:
		return modeUnlocked
	case w == nil && r == windowFailed:
		return modeFailed
	}
	return r
}

// unlockFor unlocks the lease's phone for its agent: windowUnlocked, or
// windowFailed with the error. pin is asked once no other action runs on
// the phone, with g.mu held, for the PIN to enter, "" for a lock that asks
// for none; false leaves the phone alone (windowUnused). record adds the
// unlock, done or failed, to the task, and what names it in the log. held
// is as for windowUnlock.
func (g *Gateway) unlockFor(l *lease, held bool, what string, pin func() (string, bool), record func(start time.Time, err error)) (windowResult, error) {
	d := l.dev
	release := func() {}
	if !held {
		if !lockWithin(l.ctx, &d.act, windowActWait) {
			return windowUnused, nil
		}
		release = d.act.Unlock
	}
	// As for Unlock: the phone's own screen shows the PIN pad, so nothing
	// of it is recorded, and no agent action runs meanwhile.
	g.mu.Lock()
	enter, ok := pin()
	if !ok {
		g.mu.Unlock()
		release()
		return windowUnused, nil
	}
	dev := d.dev
	u := dev.(driver.Unlocker) // unlockableLocked checked
	g.inputLocked(d)
	if l.bg == nil {
		g.pauseVideoLocked(d)
	}
	// No phone_batch step starts from a read made before the unlock.
	l.after, l.afterAt = nil, time.Time{}
	g.mu.Unlock()
	// Not the lease's context: a task that ends meanwhile does not cut the
	// PIN off halfway.
	ctx, cancel := context.WithTimeout(g.ctx, unlockTimeout)
	defer cancel()
	// Only a lock screen gets the PIN: a phone unlocked meanwhile would
	// take it as typing in whatever app is in front.
	if locked, known := g.lockedNow(ctx, dev); known && !locked {
		enter = ""
		release()
		g.log.Info(what+": the phone is already unlocked", "device", d.id)
		g.setLocked(d, false)
		g.answerUnlockHandoffs(d)
		return windowNoNeed, nil
	}
	start := time.Now()
	err := u.Unlock(ctx, enter)
	enter = ""
	if err == nil {
		g.mu.Lock()
		// The next action waits for the screen to settle after the lock
		// screen went (settleOwed).
		g.oweSettleLocked(d, time.Now())
		g.mu.Unlock()
	}
	release()
	if err != nil {
		// Drivers never put the PIN in their errors.
		g.log.Info(what, "device", d.id, "ok", false, "err", err.Error())
	} else {
		g.log.Info(what, "device", d.id, "ok", true)
	}
	record(start, err)
	if err != nil {
		return windowFailed, err
	}
	// First, so a gate that runs again sees the phone unlocked.
	g.setLocked(d, false)
	g.checkLock(ctx, d)
	g.answerUnlockHandoffs(d)
	return windowUnlocked, nil
}

// modePIN reads the saved PIN of d for one unlock by the task's mode. A
// phone whose PIN cannot be read (none is saved, Settings › Unlock from
// this computer is off) is left to the person until it is seen unlocked
// (modeOff), and the unlock card shows.
func (g *Gateway) modePIN(d *device) (string, error) {
	ctx, cancel := context.WithTimeout(g.ctx, unlockPINTimeout)
	pin, err := g.opt.PIN(ctx, d.id)
	cancel()
	if err == nil {
		return pin, nil
	}
	g.log.Info("unlock by mode: no PIN", "device", d.id, "err", err.Error())
	g.mu.Lock()
	g.modeOff[d.id] = true
	g.mu.Unlock()
	g.emit(Event{Kind: EventNeeds, DeviceID: d.id})
	return "", err
}

// firstUnlockWaits reports whether the lease's phone has not been unlocked
// since it started (driver.BootUnlockReporter), an unlock that unlocking
// without asking leaves to the person. It keeps the answer on the device,
// where it shows the unlock card although the phone would unlock itself
// otherwise, and the first time it finds the phone so also adds a step to
// the task, for the window w or, w nil, the task's mode. A phone that cannot
// tell counts as unlocked since then: refusing there would keep unlocking
// without asking from ever working on it.
func (g *Gateway) firstUnlockWaits(l *lease, dev driver.Device, w *unlockWindow) bool {
	br, ok := dev.(driver.BootUnlockReporter)
	if !ok {
		return false
	}
	d := l.dev
	ctx, cancel := context.WithTimeout(l.ctx, bootCheckWait)
	since, err := br.UnlockedSinceBoot(ctx)
	cancel()
	if err != nil {
		g.log.Info("unlock without asking: cannot tell whether the phone was unlocked since it started", "device", d.id, "err", err.Error())
		return false
	}
	g.mu.Lock()
	changed := d.firstUnlock == since
	d.firstUnlock = !since
	g.mu.Unlock()
	if changed {
		g.emit(Event{Kind: EventNeeds, DeviceID: d.id})
		if !since {
			g.log.Info("unlock without asking: the phone has not been unlocked since it started; that unlock is the person's", "device", d.id)
			g.recordWindowUnlock(l, time.Now(), w, errFirstUnlock)
		}
	}
	return !since
}

// windowEnd says when an unlock window ends, for the step of an unlock at
// start: the time, and the date before it when the window ends on another
// day, as a 12 or 24 hour one often does. The step is read later, in the
// person's language (gwtext), so the words stay free of "tomorrow".
func windowEnd(start, until time.Time) string {
	start, until = start.Local(), until.Local()
	y1, m1, d1 := start.Date()
	y2, m2, d2 := until.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return until.Format("15:04")
	}
	return until.Format("2006-01-02 15:04")
}

// recordWindowUnlock adds an unlock without asking to the lease's task: by
// the window w, or, w nil, by the task's mode.
func (g *Gateway) recordWindowUnlock(l *lease, start time.Time, w *unlockWindow, err error) {
	st := StepView{At: start, Elapsed: time.Since(start)}
	if w == nil {
		st.Text, st.Status = modeUnlockStep(err)
	} else {
		st.Text, st.Status = windowUnlockStep(start, w.until, err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if l.ended {
		return
	}
	g.addStepLocked(l.task, st, "", "")
}

// windowUnlockStep is the text and status of the step of a window's unlock
// at start that ended with err.
func windowUnlockStep(start, until time.Time, err error) (text, status string) {
	switch {
	case errors.Is(err, driver.ErrLocked):
		return "Unlocking without asking failed: the phone did not accept the saved PIN. Unlock without asking has ended", "wrong_pin"
	case errors.Is(err, driver.ErrPINNotEntered):
		return "Unlocking without asking failed: Automan could not get to the passcode screen and entered nothing. Unlock without asking has ended", "pin_not_entered"
	case errors.Is(err, errFirstUnlock):
		return "Did not unlock without asking: the phone has not been unlocked since it restarted, and that first unlock is yours", string(StatusLocked)
	case err != nil:
		return "Unlocking without asking failed. Unlock without asking has ended", string(ErrInternal)
	}
	return fmt.Sprintf("Unlocked without asking (until %s)", windowEnd(start, until)), string(StatusSettled)
}

// modeUnlockStep is the text and status of the step of an unlock in Full
// access that ended with err.
func modeUnlockStep(err error) (text, status string) {
	switch {
	case errors.Is(err, driver.ErrLocked):
		return "Unlocking (Auto or Full access) failed: the phone did not accept the saved PIN. Automan will not enter it again until the phone is unlocked", "wrong_pin"
	case errors.Is(err, driver.ErrPINNotEntered):
		return "Unlocking (Auto or Full access) failed: Automan could not get to the passcode screen and entered nothing. It will not try again until the phone is unlocked", "pin_not_entered"
	case errors.Is(err, errFirstUnlock):
		return "Did not unlock (Auto or Full access): the phone has not been unlocked since it restarted, and that first unlock is yours", string(StatusLocked)
	case err != nil:
		return "Unlocking (Auto or Full access) failed. Automan will not try again until the phone is unlocked", string(ErrInternal)
	}
	return "Unlocked (Auto or Full access)", string(StatusSettled)
}

// windowRead unlocks the phone when cur, a read of its own screen, shows it
// locked and an unlock window or the task's mode may unlock it (windowUnlock), and then reads
// it again with read. It returns the screen to go on with: cur when the
// phone stayed locked.
func (g *Gateway) windowRead(l *lease, approvalID string, held bool, cur *screen.Screen,
	read func() (*screen.Screen, error)) (*screen.Screen, windowResult, error) {
	if cur == nil || !cur.Locked {
		return cur, windowUnused, nil
	}
	r := g.windowUnlock(l, approvalID, held)
	if !r.unlocked() {
		return cur, r, nil
	}
	again, err := read()
	return again, r, err
}

// lockedNote is msg, the agent's word that the phone is locked, with why
// the unlock window or the task's mode did not help when it failed or left the
// unlock to the person.
func lockedNote(r windowResult, msg string) string {
	switch r {
	case windowFailed:
		return windowFailedNote + " " + msg
	case modeFailed:
		return modeFailedNote + " " + msg
	case windowRestarted:
		return windowRestartNote + " " + msg
	}
	return msg
}
