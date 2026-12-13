package ui

import (
	"image/color"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
)

// TestMirrorShowsWaitingDrag: while a drag waits for the person, the live
// mirror shows its route, as the approval card does, and not only the
// outline of the icon it presses: the main window's card has no
// screenshot while the mirror shows the phone.
func TestMirrorShowsWaitingDrag(t *testing.T) {
	created := time.Now()
	icon := screen.Rect{X: 314, Y: 1483, W: 205, H: 273}
	press, drop := screen.Point{X: 416, Y: 1587}, screen.Point{X: 900, Y: 1587}
	drag := gateway.NeedView{ID: "a1", Kind: gateway.NeedApproval, DeviceID: "pixel-9", TaskID: "t1", Created: created,
		Target: icon, Point: press, To: drop, Path: []screen.Point{press, drop}}
	tap := gateway.NeedView{ID: "a2", Kind: gateway.NeedApproval, DeviceID: "pixel-9", TaskID: "t2", Created: created,
		Target: icon, Point: press}
	ta := shotApp(t, gateway.DeviceWorking, drag, tap)
	step := gateway.StepView{Tool: "phone_drag", Text: "Waiting for you: Dragged “Gmail”", Status: "approval_pending",
		At: created, Target: icon, Point: press}
	task := &gateway.TaskView{ID: "t1", DeviceID: "pixel-9", State: gateway.TaskWorking, Steps: []gateway.StepView{step}}
	shown, kind, ok := overlayStep(task)
	if !ok || kind != stepWait {
		t.Fatalf("overlay step %+v %v %v", shown, kind, ok)
	}
	way := waitingWay(ta.needs.Peek(), task, shown)
	if r := way.route(); !way.swipe() || len(r) != 2 || r[0] != press || r[1] != drop {
		t.Fatalf("way %+v", way)
	}
	other := &gateway.TaskView{ID: "t2", DeviceID: "pixel-9", State: gateway.TaskWorking, Steps: []gateway.StepView{step}}
	if w := waitingWay(ta.needs.Peek(), other, step); w.swipe() {
		t.Fatalf("a tap shows a route: %+v", w)
	}

	// Drawn on a 270 × 600 mirror of a 1080 × 2400 screen, the line
	// passes halfway between the press and the drop.
	with := mg.NewSignalFunc(shotMarks{}, nil)
	tt := newTester(t, func() {
		box := mg.Box().Style(s.Size(270, 600), s.Background(s.Hex("#000000"))).Draw(func(pt *mg.Painter, r mg.Rect) {
			drawOverlay(pt, r, overlay{step: shown, kind: kind, way: with.Peek()}, 1080, 2400, false)
		})
		mg.Effect(func() { with.Get(); box.Repaint() })
	}, 270, 600)
	at := func() color.RGBA {
		tt.Frame()
		x, y := (press.X+drop.X)/2/4, press.Y/4
		return color.RGBAModel.Convert(tt.Image().At(x, y)).(color.RGBA)
	}
	if c := at(); c.R+c.G+c.B > 30 {
		t.Fatalf("something drawn without a way: %v", c)
	}
	with.Set(way)
	if c := at(); c.B < 150 || c.R > 160 {
		t.Fatalf("no route on the mirror: %v", c)
	}
}
