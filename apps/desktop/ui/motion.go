package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
)

// The app's motion: short, calm changes, easing out, that show what
// changed. A page, a Settings section or a step of Add phone fades in
// where the last one was; a card or a row arrives and leaves; a fill
// follows the pointer. Nothing bounces or loops for decoration, and
// nothing waits: what arrives takes clicks from its first frame, so an
// approval's buttons and Stop answer as soon as they show.
//
// While the system asks for less motion (Preferences.ReduceMotion), MyGo
// shows moves at once and only fades, in place. Tests settle what moves by
// advancing the tester's clock (settle).
const (
	motionQuick = 120 * time.Millisecond // a fill under the pointer
	motionShort = 160 * time.Millisecond // a page, a section, a step
	motionMove  = 200 * time.Millisecond // a card or a row coming and going
)

var (
	// fade fades an element's fill, border and text as hover and press
	// change them.
	fade = mg.Animate(&mg.Transition{Colors: true, Animation: mg.Animation{Duration: motionQuick}})

	// swapIn fades in content that takes the place of other content,
	// rising a little: a page, a Settings section, a step of Add phone.
	// What it replaces goes at once, so the two never show together.
	swapIn = s.Of(
		mg.Animate(&mg.Transition{Opacity: true, Pose: true, Animation: mg.Animation{Duration: motionShort}}),
		s.Enter(s.Opacity(0), s.Y(4)),
	)

	// cardIn is a card that arrives in a list, as an approval in Needs
	// you: it fades in, coming down a little to its place, while the cards
	// after it slide down to make room; it collapses as it goes, and they
	// close up.
	cardIn = s.Of(
		mg.Animate(&mg.Transition{Opacity: true, Pose: true, Position: true, Animation: mg.Animation{Duration: motionMove}}),
		s.Enter(s.Opacity(0), s.Y(-6)),
		s.Exit(s.Opacity(0), s.Collapse(true)),
	)

	// rowIn is a row that joins or leaves a list, as a step of a task or
	// a phone in the sidebar: it grows in and collapses out, fading, and
	// the rows after it move with it. Its fill follows the pointer too.
	rowIn = s.Of(
		mg.Animate(&mg.Transition{Colors: true, Opacity: true, Position: true, Animation: mg.Animation{Duration: motionMove}}),
		s.Enter(s.Opacity(0), s.Collapse(true)),
		s.Exit(s.Opacity(0), s.Collapse(true)),
	)

	// slide moves an element to its new place, as a section under a list
	// that grew.
	slide = mg.Animate(&mg.Transition{Position: true, Animation: mg.Animation{Duration: motionMove}})

	// bannerIn is a strip that comes and goes, as the unlock window's: it
	// fades in, coming down a little.
	bannerIn = s.Of(
		mg.Animate(&mg.Transition{Opacity: true, Pose: true, Animation: mg.Animation{Duration: motionMove}}),
		s.Enter(s.Opacity(0), s.Y(-6)),
	)
)

// textSwap fades a short text between its old and new words, as a status
// line does when the status changes.
func textSwap(e mg.Element) mg.Element {
	return e.ContentTransition(mg.ContentTransition{Animation: mg.Animation{Duration: motionMove}})
}
