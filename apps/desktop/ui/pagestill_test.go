package ui

import (
	"os/exec"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/video"
)

// TestPageStill verifies when a phone's page holds a still picture instead
// of keeping a live stream open.
func TestPageStill(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	locked := gateway.DeviceView{Info: driver.Info{ID: "iphone", Platform: driver.IOS, State: driver.StateOnline}, Status: gateway.DeviceLocked}
	idle := locked
	idle.Status = gateway.DeviceIdle
	android := locked
	android.Info.Platform = driver.Android
	working := &gateway.TaskView{ID: "t1", State: gateway.TaskWorking}
	var lk *look
	tt := newTester(t, func() { lk = newLook() }, 200, 200)
	tt.Frame()
	for _, tc := range []struct {
		name string
		d    gateway.DeviceView
		t    *gateway.TaskView
		want bool
	}{
		{"locked iPhone", locked, nil, true},
		{"unlocked iPhone", idle, nil, false},
		{"locked iPhone with a task", locked, working, false},
		{"locked Android phone", android, nil, false},
	} {
		if got := mg.Untrack(func() bool { return ta.pageStill(tc.d, tc.t, lk) }); got != tc.want {
			t.Errorf("%s: pageStill = %v, want %v", tc.name, got, tc.want)
		}
	}

	ta.phone.unlocks.Set(map[string]bool{"iphone": true})
	if mg.Untrack(func() bool { return ta.pageStill(locked, nil, lk) }) {
		t.Error("pageStill = true while computer unlock is pending, want false")
	}
	ta.phone.unlocks.Set(map[string]bool{})

	lk.hover(true)
	if mg.Untrack(func() bool { return ta.pageStill(locked, nil, lk) }) {
		t.Error("pageStill = true while pointer is on screen, want false")
	}
	lk.hover(false)
	if mg.Untrack(func() bool { return ta.pageStill(locked, nil, lk) }) {
		t.Error("pageStill = true right after pointer left, want false")
	}
	tt.Advance(pageLookFor + time.Second)
	if !mg.Untrack(func() bool { return ta.pageStill(locked, nil, lk) }) {
		t.Error("pageStill = false after pageLookFor elapsed, want true")
	}
}

// TestUnseenOpensNoStream verifies that hidden window builds don't open or
// keep streams running, and reopen them once shown again.
func TestUnseenOpensNoStream(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs the ffmpeg command")
	}
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	const iphone = "iphone-17"
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.app.videoErr = nil
	t.Cleanup(func() { closeAllMirrors(ta) })
	streaming := func() bool {
		for _, d := range ta.api.Devices() {
			if d.Info.ID == iphone {
				return d.Streaming
			}
		}
		return false
	}
	if err := ta.api.Stop(iphone); err != nil {
		t.Fatal(err)
	}
	ta.selectPhone(iphone)
	tt := newTester(t, ta.view, 1280, 820)
	waitMirror(t, ta, tt, "iPhone 17's page live", func() bool {
		m := ta.phone.mirrors[iphone]
		return m != nil && m.state.Peek() == mirrorPlaying && m.bitmap != nil && streaming()
	})

	tt.SetWindowHidden(true)
	waitMirror(t, ta, tt, "the stream let go", func() bool { return !streaming() })
	for range 5 {
		tt.Frame()
		ta.sync()
	}
	if streaming() {
		t.Fatal("hidden window build reopened the stream")
	}
	if m := ta.phone.mirrors[iphone]; m == nil || m.state.Peek() != mirrorStill || m.player != nil {
		t.Fatalf("mirror while hidden = %+v, want still with nil player", m)
	}

	tt.SetWindowHidden(false)
	waitMirror(t, ta, tt, "iPhone 17's page live again", func() bool {
		m := ta.phone.mirrors[iphone]
		return m != nil && m.state.Peek() == mirrorPlaying && streaming()
	})
}

// TestPagePointerBuildsAgain verifies that hover enter/leave on the mirror
// keeps pageStill false while the pointer is on the screen and for
// pageLookFor after it leaves, then flips back to true.
func TestPagePointerBuildsAgain(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	d := gateway.DeviceView{Info: driver.Info{ID: "iphone", Platform: driver.IOS, State: driver.StateOnline}, Status: gateway.DeviceLocked}
	ta.gw.Update(func(v *gwView) { v.Devices = []gateway.DeviceView{d} })
	m := ta.mirrorOf("iphone", false)
	var lk *look
	var still *mg.Memo[bool]
	tt := newTester(t, func() {
		lk = newLook()
		dev := ta.phoneMemo("iphone")
		still = mg.NewMemo(func() bool { return ta.pageStill(dev.Get(), nil, lk) })
		mg.Box().Style(s.Width(200), s.Height(400)).Children(func() {
			ta.mirrorView(m, dev, screenOpt{where: onPage, radius: func() float32 { return 0 }, looked: lk.input, hover: lk.hover})
		})
	}, 400, 600)
	tt.Frame()
	if lk.on.Peek() || !still.Peek() {
		t.Fatalf("initial state: on=%v, still=%v; want false, true", lk.on.Peek(), still.Peek())
	}

	tt.MoveTo(mg.Point{X: 100, Y: 200})
	tt.Frame()
	if !lk.on.Peek() || still.Peek() {
		t.Fatalf("after hover enter: on=%v, still=%v; want true, false", lk.on.Peek(), still.Peek())
	}

	tt.MoveTo(mg.Point{X: 300, Y: 500})
	tt.Frame()
	if lk.on.Peek() || still.Peek() {
		t.Fatalf("after hover leave: on=%v, still=%v; want false, false", lk.on.Peek(), still.Peek())
	}

	tt.Advance(pageLookFor + time.Second)
	tt.Frame()
	if !still.Peek() {
		t.Errorf("after pageLookFor: still=%v; want true", still.Peek())
	}
}
