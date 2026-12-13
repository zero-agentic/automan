package ui

import (
	"image"
	"os/exec"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/video"
)

// TestTileStill: an iPhone's tile shows a still while no task runs on it
// and the person does not hold it; an Android phone's tile stays live.
func TestTileStill(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	iphone := gateway.DeviceView{Info: driver.Info{ID: "iphone", Platform: driver.IOS, State: driver.StateOnline}, Status: gateway.DeviceIdle}
	android := gateway.DeviceView{Info: driver.Info{ID: "pixel", Platform: driver.Android, State: driver.StateOnline}, Status: gateway.DeviceIdle}
	working := &gateway.TaskView{ID: "t1", State: gateway.TaskWorking}
	paused := &gateway.TaskView{ID: "t2", State: gateway.TaskPaused}
	done := &gateway.TaskView{ID: "t3", State: gateway.TaskDone}
	inControl := iphone
	inControl.Status = gateway.DeviceInControl
	tileStill := func(d gateway.DeviceView, tk *gateway.TaskView) bool {
		return mg.Untrack(func() bool { return ta.tileStill(d, tk) })
	}
	for _, tc := range []struct {
		name string
		d    gateway.DeviceView
		t    *gateway.TaskView
		want bool
	}{
		{"idle iPhone", iphone, nil, true},
		{"iPhone after its task", iphone, done, true},
		{"iPhone with a task", iphone, working, false},
		{"iPhone with a paused task", iphone, paused, false},
		{"iPhone the person holds", inControl, nil, false},
		{"idle Android phone", android, nil, false},
	} {
		if got := tileStill(tc.d, tc.t); got != tc.want {
			t.Errorf("%s: tileStill = %v, want %v", tc.name, got, tc.want)
		}
	}
	ta.gw.Update(func(v *gwView) {
		v.Needs = []gateway.NeedView{{ID: "n1", Kind: gateway.NeedHandoff, DeviceID: "iphone"}}
	})
	if tileStill(iphone, nil) {
		t.Error("an iPhone handed to the person shows a still")
	}
	ta.gw.Update(func(v *gwView) { v.Needs = nil })
	ta.settings.Update(func(s *Settings) { s.LiveIPhones = []string{"iphone"} })
	if tileStill(iphone, nil) {
		t.Error("an iPhone kept live in Settings shows a still")
	}
}

// Settings › Phones keeps an iPhone live while idle; an Android phone has
// no such switch.
func TestLiveIdleSetting(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.page.Set(pageSettings)
	ta.settingsSec.Set(secPhones)
	tt := newTester(t, ta.view, 1280, 2400)
	tt.Frame()
	n := 0
	for _, d := range ta.devices.Peek() {
		if d.Info.Platform == driver.IOS {
			n++
		}
	}
	var switches []mg.AccessInfo
	for _, x := range tt.AccessAll() {
		if x.Role == mg.RoleSwitch && x.Name == locales.SettingsLiveIdle() {
			switches = append(switches, x)
		}
	}
	if n == 0 || len(switches) != n {
		t.Fatalf("%d switches for %d iPhones", len(switches), n)
	}
	tt.ClickAt(switches[0].Bounds.Center())
	tt.Frame()
	live := ta.settings.Peek().LiveIPhones
	if len(live) != 1 || ta.device(live[0]).Info.Platform != driver.IOS {
		t.Errorf("kept live: %v", live)
	}
}

// TestAllPhonesIPhoneStill: All phones shows an iPhone live while its task
// runs, then holds its last picture and lets its stream go, so that the
// phone can lock; its own page opens the stream again. The Android
// phone's tile stays live throughout.
func TestAllPhonesIPhoneStill(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs the ffmpeg command")
	}
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	const iphone, pixel = "iphone-17", "pixel-9"
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.app.videoErr = nil
	t.Cleanup(func() { closeAllMirrors(ta) })
	streaming := func(id string) bool {
		for _, d := range ta.api.Devices() {
			if d.Info.ID == id {
				return d.Streaming
			}
		}
		return false
	}
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()

	// The iPhone's task runs: its tile is live, past stillAfter.
	if tk := taskOf(ta.tasks.Peek(), iphone); tk == nil || !running(tk.State) {
		t.Fatalf("iPhone 17's task: %+v", tk)
	}
	waitMirror(t, ta, tt, "both tiles' pictures", func() bool {
		mi, mp := ta.phone.mirrors[iphone], ta.phone.mirrors[pixel]
		return mi != nil && mi.bitmap != nil && mp != nil && mp.bitmap != nil
	})
	waitMirror(t, ta, tt, "a while after the first picture", func() bool {
		return time.Since(ta.phone.mirrors[iphone].firstAt) > 2*stillAfter
	})
	if m := ta.phone.mirrors[iphone]; m.state.Peek() != mirrorPlaying || !streaming(iphone) {
		t.Fatalf("iPhone 17's tile while its task runs: %v, streaming %v", m.state.Peek(), streaming(iphone))
	}

	// The task ends: the tile keeps the picture and the stream closes.
	if err := ta.api.Stop(iphone); err != nil {
		t.Fatal(err)
	}
	m := ta.phone.mirrors[iphone]
	waitMirror(t, ta, tt, "iPhone 17's still", func() bool {
		return m.state.Peek() == mirrorStill && m.player == nil && !streaming(iphone)
	})
	if ta.phone.mirrors[iphone] != m || m.bitmap == nil {
		t.Fatalf("iPhone 17's still has no picture")
	}
	if mp := ta.phone.mirrors[pixel]; mp.state.Peek() != mirrorPlaying || !streaming(pixel) {
		t.Errorf("Pixel 9's tile: %v, streaming %v", mp.state.Peek(), streaming(pixel))
	}
	for range 5 {
		tt.Frame()
		ta.sync()
	}
	if m.state.Peek() != mirrorStill || streaming(iphone) {
		t.Fatalf("iPhone 17's still opened its stream again: %v", m.state.Peek())
	}

	// The pointer on its tile makes it live, until pageLookFor after it
	// left.
	tile, _ := tt.Find(locales.PhoneShow("iPhone 17"))
	tt.MoveTo(tile.Center())
	waitMirror(t, ta, tt, "iPhone 17's tile live under the pointer", func() bool {
		return m.state.Peek() == mirrorPlaying && streaming(iphone)
	})
	tt.MoveTo(mg.Point{X: 5, Y: 5})
	tt.Frame()
	if m.state.Peek() != mirrorPlaying {
		t.Fatalf("iPhone 17's tile right after the pointer left: %v", m.state.Peek())
	}
	tt.Advance(pageLookFor + time.Second)
	waitMirror(t, ta, tt, "iPhone 17's still after the look", func() bool {
		return m.state.Peek() == mirrorStill && !streaming(iphone)
	})

	// Its own page is live again, and back on All phones it holds.
	ta.selectPhone(iphone)
	waitMirror(t, ta, tt, "iPhone 17's page live", func() bool {
		return m.state.Peek() == mirrorPlaying && m.player != nil && streaming(iphone)
	})
	ta.selectPhone(allPhones)
	waitMirror(t, ta, tt, "iPhone 17's still again", func() bool {
		return ta.phone.mirrors[iphone] == m && m.state.Peek() == mirrorStill && !streaming(iphone)
	})

	// Another page lets go of the streams; the still stays for All phones.
	ta.selectPhone(pixel)
	ta.page.Set(pageActivity)
	waitMirror(t, ta, tt, "the streams closed", func() bool { return !streaming(iphone) && !streaming(pixel) })
	if ta.phone.mirrors[iphone] != m || m.state.Peek() != mirrorStill {
		t.Errorf("iPhone 17's still after another page: %v", ta.phone.mirrors[iphone])
	}
}

// TestStillKeepsItsPicture: a tile's mirror opened again whose stream
// fails, or sends no picture for stillGiveUp, keeps the picture it has
// rather than the stream.
func TestStillKeepsItsPicture(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	pic := mg.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 4)))
	for _, tc := range []struct {
		name  string
		state mirrorState
		ago   time.Duration
		want  mirrorState
	}{
		{"waiting", mirrorConnecting, time.Second, mirrorConnecting},
		{"no picture", mirrorConnecting, stillGiveUp + time.Second, mirrorStill},
		{"failed", mirrorFailed, time.Second, mirrorStill},
	} {
		delete(ta.phone.mirrors, "pixel-9")
		m := ta.mirrorOf("pixel-9", false)
		m.state.Set(tc.state)
		m.bitmap = pic
		m.pic.Set(true)
		m.openedAt = time.Now().Add(-tc.ago)
		m.retry = time.Now().Add(time.Hour)
		m.setWant(1, wantStill)
		if m.state.Peek() != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, m.state.Peek(), tc.want)
		}
		if tc.want == mirrorStill && m.bitmap != pic {
			t.Errorf("%s: the picture went", tc.name)
		}
		m.close()
	}
}
