package ui

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
)

// redAt reports how red the picture is at x, y: 1 for the box's red over
// white, 0 for white.
func redAt(tt *mg.Tester, x, y int) float64 {
	c := tt.Image().RGBAAt(x, y)
	return 1 - float64(c.G)/255
}

// motionView shows a red box with the style st once on is true.
func motionView(on *mg.Signal[bool], st s.Attr) func() {
	return func() {
		mg.Current().Root().Style(s.Background(s.RGB(255, 255, 255)))
		mg.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			mg.Show(on, func() {
				mg.Box().Style(s.Size(80), s.Background(s.RGB(255, 0, 0)), st)
			})
		})
	}
}

func TestSwapInFadesIn(t *testing.T) {
	on := mg.NewSignal(false)
	tt := newTester(t, motionView(on, swapIn), 200, 200)
	on.Set(true)
	tt.Frame()
	if r := redAt(tt, 40, 40); r > 0.5 {
		t.Fatalf("the box shows whole at once (red %.2f), not fading in", r)
	}
	tt.Advance(motionShort + 50*time.Millisecond)
	if r := redAt(tt, 40, 40); r < 0.99 {
		t.Fatalf("the box is not whole after the fade (red %.2f)", r)
	}
}

// Under the system's reduced motion an arriving card fades in its place:
// it never shows away from it.
func TestCardInStaysPutWithReducedMotion(t *testing.T) {
	// Coming from 6 points above, the box leaves its last rows white
	// early on; in place, its bottom row is as red as its top.
	moved := func(reduce bool) bool {
		on := mg.NewSignal(false)
		tt := mg.NewTesterWith(motionView(on, cardIn), 200, 200, mg.TesterOptions{ReduceMotion: reduce})
		defer tt.Close()
		on.Set(true)
		tt.Frame()
		tt.Advance(30 * time.Millisecond)
		return redAt(tt, 40, 78) < redAt(tt, 40, 2)-0.05
	}
	if !moved(false) {
		t.Fatal("the card does not come down to its place with motion on")
	}
	if moved(true) {
		t.Fatal("the card moves under reduced motion")
	}
}
