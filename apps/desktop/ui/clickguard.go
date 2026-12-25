package ui

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/internal/gateway"
)

// clickGuard is how long an approval takes no click after it came or moved:
// as long as a double-click takes at most, and enough to see it. The web
// console (GUARD in needs.js) and Android (TouchGuard) wait as long.
const clickGuard = 500 * time.Millisecond

// guardClicks, called last in a card, keeps the pointer off it for
// clickGuard once it shows and each time what changes: what it asks, and
// what is before it. Such a click was meant for what was there before, as
// the second one of a double-click. The keyboard and assistive technology
// reach it all along.
func guardClicks(what func() string) { guardClicksUnless(still, what) }

// guardClicksUnless is guardClicks, but where chosen says the person brought
// the card up themself. It returns whether it keeps the pointer off now.
func guardClicksUnless(chosen func() bool, what func() string) func() bool {
	held := heldAfter(what, func(_, _ string) bool { return !chosen() })
	mg.Show(held.Get, func() { mg.Box().Style(guardOver).OnPointer(func(mg.PointerEvent) {}) })
	return held.Peek
}

// heldAfter is true for clickGuard from the start and from each change of
// what that holds, given what it is and was (the zero value at the start).
func heldAfter[T comparable](what func() T, holds func(now, was T) bool) *mg.Signal[bool] {
	c := mg.Current()
	held := mg.NewSignal(false)
	mg.Watch(what, func(now, was T) {
		hold := holds(now, was)
		held.Set(hold)
		if hold {
			mg.OnCleanup(c.After(clickGuard, func() { held.Set(false) }))
		}
	})
	return held
}

var guardOver = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0))

// upTo is the ids of needs through id, all of them for "": what a card
// among them stands after.
func upTo(needs []gateway.NeedView, id string) string {
	var b strings.Builder
	for _, n := range needs {
		b.WriteString(n.ID)
		if n.ID == id {
			break
		}
		b.WriteByte('\n')
	}
	return b.String()
}
