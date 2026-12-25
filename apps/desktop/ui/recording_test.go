package ui

import (
	"bytes"
	"context"
	"image"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/recording"
	"github.com/zero-agentic/automan/internal/recording/recordingtest"
	"github.com/zero-agentic/automan/internal/video"
)

// lumaYUV is a w×h picture in NV12, in grays luma gives.
func recLumaYUV(w, h int, luma func(x, y int) byte) *video.YUV {
	cw, ch := (w+1)/2, (h+1)/2
	p := &video.YUV{NV12: true, Width: w, Height: h, Strides: [3]int{w, 2 * cw, 0}, FullRange: true}
	p.Planes[0] = make([]byte, w*h)
	for y := range h {
		for x := range w {
			p.Planes[0][y*w+x] = luma(x, y)
		}
	}
	p.Planes[1] = bytes.Repeat([]byte{128}, 2*cw*ch)
	return p
}

func recChecker(x, y int) byte { return byte(255 * ((x + y) & 1)) }

func recGrayRange(img *image.RGBA, r mg.Rect, scale float32) (lo, hi int) {
	lo, hi = 255, 0
	x0, x1 := int((r.X+0.15*r.W)*scale), int((r.X+0.85*r.W)*scale)
	y0, y1 := int((r.Y+0.15*r.H)*scale), int((r.Y+0.85*r.H)*scale)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			for _, v := range img.Pix[img.PixOffset(x, y):][:3] {
				lo, hi = min(lo, int(v)), max(hi, int(v))
			}
		}
	}
	return lo, hi
}

// TestRecordingPlaysAndSeeks plays a fake recording through the real
// decoder: the picture moves on, a step's mark jumps to that step's
// picture (the fake paints each step its own color), and Pause holds it.
func TestRecordingPlaysAndSeeks(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs the ffmpeg command")
	}
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	press(t, tt, "Reorder last week's lunch")
	frameUntil(t, ta, tt, "Watch recording")
	press(t, tt, "Watch recording")
	tt.Frame()
	var pl *recPlayer
	ta.waitFor(t, "the recording to open", func() bool { tt.Frame(); return len(ta.api.RecordingOpens()) > 0 })
	// Wait for the first pictures to play past 300ms (time label moves past 0:00 or player advances).
	r, ok := tt.Find("Recording of Reorder last week's lunch")
	if !ok {
		t.Fatal("no player")
	}
	// Find the mark for "Placed the order".
	recs, err := ta.api.Recordings(context.Background(), "h-lunch")
	if err != nil || len(recs) == 0 {
		t.Fatalf("Recordings: %v, %+v", err, recs)
	}
	var mark gateway.RecordingMark
	idx := -1
	for i, m := range recs[0].Marks {
		if strings.HasPrefix(m.Text, "Placed the order") {
			mark, idx = m, i
		}
	}
	press(t, tt, "Jump to "+clock(mark.At)+": Placed the order")
	// The fake paints step idx in its color; look a little below the
	// status bar, away from the digits.
	want := [][3]int{{38, 70, 140}, {32, 112, 96}, {130, 60, 120}, {150, 92, 30}, {60, 60, 72}, {44, 104, 150}}[idx%6]
	ta.waitFor(t, "the step's color", func() bool {
		tt.Frame()
		img := tt.Image()
		i := img.PixOffset(int(r.X+r.W/2), int(r.Y+r.H*0.15))
		got := [3]int{int(img.Pix[i]), int(img.Pix[i+1]), int(img.Pix[i+2])}
		for k := range got {
			if d := got[k] - want[k]; d > 24 || d < -24 {
				return false
			}
		}
		return true
	})

	_ = pl
	press(t, tt, "Pause")
	tt.Frame()
	frameUntil(t, ta, tt, "Play")
	before := len(ta.api.RecordingOpens())
	press(t, tt, "Play")
	ta.waitFor(t, "the recording to open again", func() bool { tt.Frame(); return len(ta.api.RecordingOpens()) > before })
	opens := ta.api.RecordingOpens()
	if got := opens[len(opens)-1]; got < mark.At {
		t.Errorf("Play went on from %v, before mark %v", got, mark.At)
	}
}

// TestRecordingTimelineSeekWhilePaused clicks the timeline while paused and
// expects playback to open there, not at the start, and to stay paused.
func TestRecordingTimelineSeekWhilePaused(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs the ffmpeg command")
	}
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	ta := newTestApp(t, fakeapi.OnePhone)
	recs, err := ta.api.Recordings(context.Background(), "h-lunch")
	if err != nil || len(recs) == 0 {
		t.Fatalf("Recordings: %v", err)
	}
	pl := newRecPlayer(ta.app, "h-lunch", recs[0])
	t.Cleanup(func() { pl.closed = true; pl.stop() })
	pl.open(0, true)
	tt := newTester(t, func() {
		useTheme()
		ta.recordingView(gateway.TaskView{ID: "h-lunch", Title: "Reorder last week's lunch"}, pl)
	}, 1280, 820)
	ta.waitFor(t, "the first pictures", func() bool {
		tt.Frame()
		return pl.bitmap != nil && pl.pos > 300*time.Millisecond
	})
	press(t, tt, "Pause")
	tt.Frame()
	if pl.state != "paused" {
		t.Fatalf("before the seek: %s", pl.state)
	}
	r, ok := tt.Find(locales.RecordingPosition())
	if !ok {
		t.Fatal("no timeline")
	}
	want := pl.rec.Length * 3 / 4
	before := len(ta.api.RecordingOpens())
	tt.ClickAt(mg.Point{X: r.X + r.W*0.75, Y: r.Y + r.H/2})
	ta.waitFor(t, "the seek", func() bool {
		tt.Frame()
		return len(ta.api.RecordingOpens()) > before
	})
	opens := ta.api.RecordingOpens()
	got := opens[len(opens)-1]
	if got < want-time.Second || got > want+2*time.Second {
		t.Errorf("opened at %v, want about %v", got, want)
	}
	ta.waitFor(t, "the paused picture", func() bool {
		tt.Frame()
		return pl.settled && pl.player == nil
	})
	if pl.state != "paused" || pl.pos < got || pl.pos > got+time.Second {
		t.Errorf("after the seek to %v: %s at %v", got, pl.state, pl.pos)
	}
}

// TestRecordingSeekAgainWhilePaused seeks twice in a row while paused and
// expects the player to stay paused, not to show as playing in between.
func TestRecordingSeekAgainWhilePaused(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs the ffmpeg command")
	}
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	ta := newTestApp(t, fakeapi.OnePhone)
	recs, err := ta.api.Recordings(context.Background(), "h-lunch")
	if err != nil || len(recs) == 0 {
		t.Fatalf("Recordings: %v", err)
	}
	pl := newRecPlayer(ta.app, "h-lunch", recs[0])
	t.Cleanup(func() { pl.closed = true; pl.stop() })
	pl.open(0, true)
	tt := newTester(t, func() {
		useTheme()
		ta.recordingView(gateway.TaskView{ID: "h-lunch", Title: "Reorder last week's lunch"}, pl)
	}, 1280, 820)
	ta.waitFor(t, "the first pictures", func() bool {
		tt.Frame()
		return pl.bitmap != nil && pl.pos > 300*time.Millisecond
	})
	press(t, tt, "Pause")
	tt.Frame()
	r, ok := tt.Find(locales.RecordingPosition())
	if !ok {
		t.Fatal("no timeline")
	}
	for _, frac := range []float32{0.4, 0.7} {
		tt.ClickAt(mg.Point{X: r.X + r.W*frac, Y: r.Y + r.H/2})
		tt.Frame()
		if pl.running() {
			t.Fatalf("after seek at %.0f%%, state %s", frac*100, pl.state)
		}
	}
	ta.waitFor(t, "both seeks", func() bool {
		tt.Frame()
		return pl.state == "paused" && pl.pos >= pl.rec.Length/2
	})
}

// TestRecordingTimelineScrubOffBar presses the timeline, drags off it, and
// releases elsewhere; scrubbing must end and not stick for the next hover.
func TestRecordingTimelineScrubOffBar(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	recs, err := ta.api.Recordings(context.Background(), "h-lunch")
	if err != nil || len(recs) == 0 {
		t.Fatalf("Recordings: %v", err)
	}
	pl := newRecPlayer(ta.app, "h-lunch", recs[0])
	t.Cleanup(func() { pl.closed = true; pl.stop() })
	pl.open(0, true)
	tt := newTester(t, func() {
		useTheme()
		ta.recordingView(gateway.TaskView{ID: "h-lunch", Title: "Reorder last week's lunch"}, pl)
	}, 1280, 820)
	tt.Frame()
	r, ok := tt.Find(locales.RecordingPosition())
	if !ok {
		t.Fatal("no timeline")
	}
	mid := r.X + r.W*0.5
	tt.Press(mg.Point{X: mid, Y: r.Y + r.H/2}, 0)
	ta.waitFor(t, "scrub started", func() bool {
		tt.Frame()
		return pl.scrubbing
	})
	off := r.X + r.W + 40
	tt.MoveTo(mg.Point{X: off, Y: r.Y - 40})
	tt.Release(mg.Point{X: off, Y: r.Y - 40})
	ta.waitFor(t, "scrub ended", func() bool {
		tt.Frame()
		return !pl.scrubbing
	})
	tt.Frame()
	if pl.scrubbing {
		t.Fatal("scrubbing stuck after release off the bar")
	}
	ta.waitFor(t, "seek recorded", func() bool {
		opens := ta.api.RecordingOpens()
		return len(opens) > 0 && opens[len(opens)-1] == pl.rec.Length
	})
}

// fileRecAPI hides the fake's OpenRecording, so the player reads its
// recordings with recording.Open.
type fileRecAPI struct{ gateway.API }

// writeStillRecording records the test stream's first second at 10 frames
// a second, nothing for five seconds, as a still screen sends, and its next
// two seconds: key frames at 0 and 6 s, 8 s long.
func writeStillRecording(t *testing.T) string {
	t.Helper()
	return writeTestRecording(t, func(frame int) time.Duration {
		at := time.Duration(frame) * 100 * time.Millisecond
		if frame >= 10 {
			at += 5 * time.Second
		}
		return at
	}, 8*time.Second)
}

// writeTestRecording records testsrc.h264 (30 frames, 10 a second) at the
// times at(frame) and closes at end.
func writeTestRecording(t *testing.T, at func(frame int) time.Duration, end time.Duration) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.mp4")
	w, err := recording.Create(path, driver.H264)
	if err != nil {
		t.Fatal(err)
	}
	frame := 0
	for _, p := range recordingtest.Packets(driver.H264, recordingtest.H264()) {
		if err := w.Write(p, at(frame)); err != nil {
			t.Fatal(err)
		}
		if !p.Config {
			frame++
		}
	}
	if err := w.Close(end); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestRecordingSeekFromKeyFrame plays a real recording, whose stream opens
// at the key frame before where it seeks and sends the pictures from there
// at once: neither the picture nor the time goes back before the seek, and
// a paused seek stops at once on the picture at the time asked for, though
// the next picture is seconds away.
func TestRecordingSeekFromKeyFrame(t *testing.T) {
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.app.api = fileRecAPI{ta.api}
	pl := newRecPlayer(ta.app, "t", gateway.RecordingView{Path: writeStillRecording(t), Length: 8 * time.Second})
	t.Cleanup(func() { pl.closed = true; pl.stop() })
	pl.open(0, true)
	tt := newTester(t, func() {
		useTheme()
		ta.recordingView(gateway.TaskView{ID: "t"}, pl)
	}, 1280, 820)
	ta.waitFor(t, "the first pictures", func() bool {
		tt.Frame()
		return pl.state == "playing" && pl.pos >= 500*time.Millisecond
	})

	// Playing, to 6.5 s: the stream opens at 6 s.
	pl.seek(6500 * time.Millisecond)
	for start := time.Now(); pl.pos < 7*time.Second; {
		ta.sync()
		tt.Frame()
		if pl.pos < 6500*time.Millisecond {
			t.Fatalf("at %v after a seek to 6.5 s", pl.pos)
		}
		if time.Since(start) > 10*time.Second {
			t.Fatalf("stuck at %v, %s", pl.pos, pl.state)
		}
	}

	// Paused, to 3 s: the stream opens at 0 s, and its next picture after
	// 3 s is at 6 s.
	pl.pause()
	pl.seek(3 * time.Second)
	start := time.Now()
	ta.waitFor(t, "the paused picture", func() bool {
		tt.Frame()
		if pl.pos != 3*time.Second {
			t.Fatalf("at %v during a paused seek to 3 s", pl.pos)
		}
		return pl.settled && pl.player == nil
	})
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the paused seek took %v", took)
	}
	if pl.state != "paused" || pl.pos != 3*time.Second || pl.bitmap == nil {
		t.Errorf("after a paused seek to 3 s: %s at %v", pl.state, pl.pos)
	}

	// Paused, past the last picture, at 7.9 s: the stream ends without one
	// past where it seeks, and the player stays paused there.
	pl.seek(7950 * time.Millisecond)
	ta.waitFor(t, "the last picture", func() bool {
		tt.Frame()
		return pl.settled && pl.player == nil
	})
	if pl.state != "paused" || pl.pos != 7950*time.Millisecond {
		t.Errorf("after a paused seek to 7.95 s: %s at %v", pl.state, pl.pos)
	}
	if pl.pic != 7900*time.Millisecond {
		t.Errorf("picture at %v after a paused seek to 7.95 s, want 7.9 s", pl.pic)
	}
}

// TestRecordingPausedSeekPicture checks which picture a paused seek shows,
// not only the clock: at 10 fps a seek to 1.899 s must show the 1.8 s
// frame, and a seek past the end the last frame, even when ended runs
// before a paint takes it.
func TestRecordingPausedSeekPicture(t *testing.T) {
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	const length = 3 * time.Second
	path := writeTestRecording(t, func(frame int) time.Duration {
		return time.Duration(frame) * 100 * time.Millisecond
	}, length)
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.app.api = fileRecAPI{ta.api}
	pl := newRecPlayer(ta.app, "t", gateway.RecordingView{Path: path, Length: length})
	t.Cleanup(func() { pl.closed = true; pl.stop() })
	pl.open(0, true)
	tt := newTester(t, func() {
		useTheme()
		ta.recordingView(gateway.TaskView{ID: "t"}, pl)
	}, 1280, 820)
	ta.waitFor(t, "the first pictures", func() bool {
		tt.Frame()
		return pl.state == "playing" && pl.pic >= 300*time.Millisecond
	})
	pl.pause()

	pl.seek(1899 * time.Millisecond)
	ta.waitFor(t, "the 1.8 s picture", func() bool {
		tt.Frame()
		return pl.settled && pl.player == nil
	})
	if pl.state != "paused" || pl.pos != 1899*time.Millisecond {
		t.Errorf("after a paused seek to 1.899 s: %s at %v", pl.state, pl.pos)
	}
	if pl.pic != 1800*time.Millisecond {
		t.Errorf("picture at %v after a paused seek to 1.899 s, want 1.8 s", pl.pic)
	}

	pl.seek(length)
	ta.waitFor(t, "the last picture", func() bool {
		tt.Frame()
		return pl.settled && pl.player == nil
	})
	if pl.state != "paused" || pl.pos != length {
		t.Errorf("after a paused seek to the end: %s at %v", pl.state, pl.pos)
	}
	if pl.pic != 2900*time.Millisecond {
		t.Errorf("picture at %v after a paused seek to the end, want 2.9 s", pl.pic)
	}
}

// stallAPI plays recordings from their files, and has each stream stop for
// stall before its picture at the time at, as a busy computer does.
type stallAPI struct {
	gateway.API
	at, stall time.Duration
}

type stallStream struct {
	driver.Stream
	packets chan driver.Packet
}

func (s stallStream) Packets() <-chan driver.Packet { return s.packets }
func (s stallStream) At() time.Duration             { return s.Stream.(interface{ At() time.Duration }).At() }

func (a stallAPI) OpenRecording(ctx context.Context, rec gateway.RecordingView, from time.Duration) (driver.Stream, error) {
	in, err := recording.Open(ctx, rec.Path, from)
	if err != nil {
		return nil, err
	}
	s := stallStream{in, make(chan driver.Packet, 100)}
	go func() {
		defer close(s.packets)
		for p := range in.Packets() {
			if p.PTS == a.at {
				time.Sleep(a.stall)
			}
			s.packets <- p
		}
	}()
	return s, nil
}

// TestRecordingSeekWaitsForPicture has the pictures up to where a paused
// seek goes stop halfway for longer than leadSettle: the player waits for
// the picture at the time asked for, and does not stay on one before it.
func TestRecordingSeekWaitsForPicture(t *testing.T) {
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.app.api = stallAPI{ta.api, 7400 * time.Millisecond, 3 * leadSettle}
	pl := newRecPlayer(ta.app, "t", gateway.RecordingView{Path: writeStillRecording(t), Length: 8 * time.Second})
	t.Cleanup(func() { pl.closed = true; pl.stop() })
	pl.open(0, true)
	tt := newTester(t, func() {
		useTheme()
		ta.recordingView(gateway.TaskView{ID: "t"}, pl)
	}, 1280, 820)
	ta.waitFor(t, "the first pictures", func() bool {
		tt.Frame()
		return pl.state == "playing" && pl.pic >= 300*time.Millisecond
	})
	pl.pause()
	pl.seek(7950 * time.Millisecond)
	ta.waitFor(t, "the last picture", func() bool {
		tt.Frame()
		return pl.settled && pl.player == nil
	})
	if pl.pic != 7900*time.Millisecond || pl.pos != 7950*time.Millisecond {
		t.Errorf("picture at %v, the clock at %v after a paused seek to 7.95 s, want 7.9 s", pl.pic, pl.pos)
	}
}

// recordingScreen returns the recording player's screen, inside its bezel.
func recordingScreen(t *testing.T, tt *mg.Tester, task gateway.TaskView) mg.Rect {
	t.Helper()
	r, ok := tt.Find(locales.RecordingPlayerLabel(task.Title))
	if !ok {
		t.Fatalf("no player: %q", tt.Texts())
	}
	const bezel = 7 // recordingView's
	return mg.Rect{X: r.X + bezel, Y: r.Y + bezel, W: r.W - 2*bezel, H: r.H - 2*bezel}
}

// TestRecordingSmallShowsAverage: the recording player shows a picture of
// the finest detail, squares of a pixel of black and white, as an even
// gray where it shows the picture at half its size or less, as the mirror
// does (#233).
func TestRecordingSmallShowsAverage(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	task := gateway.TaskView{ID: "t", Title: "Checkerboard"}
	for _, tc := range []struct {
		name  string
		w, h  int
		scale float32
		level int
	}{
		{"smaller on 1×", 590, 1280, 1, 1},       // 3.0 times smaller
		{"original on 1×", 1136, 2464, 1, 2},     // 5.8
		{"original on Retina", 1136, 2464, 2, 1}, // 2.9
		{"smaller on Retina", 590, 1280, 2, 0},   // 1.5
	} {
		pl := newRecPlayer(ta.app, task.ID, gateway.RecordingView{Length: time.Second})
		pl.show(&video.Frame{YUV: recLumaYUV(tc.w, tc.h, recChecker), Width: tc.w, Height: tc.h}, 0)
		ta.sync()
		ready := mg.NewSignal(false)
		tt := newTester(t, func() {
			useTheme()
			mg.Show(ready, func() { ta.recordingView(task, pl) })
		}, 1280, 820)
		tt.SetScale(tc.scale)
		ready.Set(true)
		tt.Frame()
		scr := recordingScreen(t, tt, task)
		if k := mirrorLevel(tc.w, tc.h, 0, scr.W, scr.H, tc.scale); k != tc.level {
			t.Fatalf("%s: a screen of %v at %v× halves the picture %d times, want %d", tc.name, scr, tc.scale, k, tc.level)
		}
		for k := range pl.halves.levels {
			// The level shown is made from those above it.
			var made, shown uint64
			if k < tc.level {
				made = 1
			}
			if k == tc.level-1 {
				shown = 1
			}
			if l := &pl.halves.levels[k]; l.pic != made || l.shown != shown {
				t.Errorf("%s: the picture halved %d times: made for picture %d, shown for %d; want %d, %d", tc.name, k+1, l.pic, l.shown, made, shown)
			}
		}
		if tc.level == 0 {
			continue
		}
		if lo, hi := recGrayRange(tt.Image(), scr, tc.scale); lo < 124 || hi > 132 {
			t.Errorf("%s: the checkerboard shows from %d to %d, want an even gray of 128", tc.name, lo, hi)
		}
	}
}

// TestRecordingHalvesOnce: the recording player halves a picture once, as
// it first draws it, and not again as it draws it again.
func TestRecordingHalvesOnce(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	task := gateway.TaskView{ID: "t", Title: "Grays"}
	pl := newRecPlayer(ta.app, task.ID, gateway.RecordingView{Length: 10 * time.Second})
	tt := newTester(t, func() {
		useTheme()
		ta.recordingView(task, pl)
	}, 1280, 820)
	// A picture of a recording at the default size, which the player on a
	// 1× display shows halved once.
	gray := func(v byte) *video.Frame {
		return &video.Frame{YUV: recLumaYUV(590, 1280, func(x, y int) byte { return v }), Width: 590, Height: 1280}
	}
	shows := func(what string, v int) {
		t.Helper()
		ta.sync()
		pl.bump()
		tt.Frame()
		if lo, hi := recGrayRange(tt.Image(), recordingScreen(t, tt, task), 1); lo < v-2 || hi > v+2 {
			t.Errorf("%s: the screen shows %d to %d, want %d", what, lo, hi, v)
		}
	}
	l := &pl.halves.levels[0]

	pl.show(gray(200), 0)
	shows("the first picture", 200)
	if l.pic != 1 || l.shown != 1 || pl.halves.levels[1].pic != 0 {
		t.Fatalf("the picture halved once made for picture %d, shown for %d; halved twice made for %d; want 1, 1, 0", l.pic, l.shown, pl.halves.levels[1].pic)
	}
	// Marked, the planes tell whether they are made again.
	l.planes[l.cur].Planes[0][0] = 7
	for range 3 {
		pl.bump()
		tt.Frame()
	}
	if l.planes[l.cur].Planes[0][0] != 7 || l.pic != 1 {
		t.Error("the picture was halved again as the player drew it again")
	}

	// A paused jump: the picture at the time asked for waits in a copy until
	// the stream has caught up.
	pl.still = true
	pl.keep(gray(60))
	shows("a paused jump, before the stream has caught up", 200)
	pl.settle()
	shows("a paused jump", 60)
	// Another: its picture waits in the other copy, while the screen shows
	// the first, halved from it.
	pl.still = true
	pl.keep(gray(100))
	shows("another paused jump, before the stream has caught up", 60)
	pl.settle()
	shows("another paused jump", 100)
	if pl.shownCopy != 1 || l.pic != 3 || l.shown != 3 {
		t.Errorf("after two paused jumps the player shows copy %d and the picture halved once made for picture %d, shown for %d; want 1, 3, 3", pl.shownCopy, l.pic, l.shown)
	}
}

// continuedLunch is the fake gateway with h-lunch continued once: a
// recording for each stretch.
type continuedLunch struct{ *fakeapi.API }

func (g continuedLunch) Recordings(ctx context.Context, id string) ([]gateway.RecordingView, error) {
	recs, err := g.API.Recordings(ctx, id)
	if err != nil {
		return nil, err
	}
	again := recs[0]
	again.Path, again.Stretch = "again.mp4", again.Stretch.Add(time.Hour)
	return append(recs, again), nil
}

// A continued task offers each stretch's recording, in their order.
func TestRecordingOfEachStretch(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.app.api = continuedLunch{ta.api}
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	press(t, tt, "Reorder last week's lunch")
	frameUntil(t, ta, tt, "Watch recording")
	recs, err := ta.app.api.(recordingFinder).Recordings(context.Background(), "h-lunch")
	if err != nil || len(recs) != 2 {
		t.Fatalf("Recordings: %v, %+v", err, recs)
	}
	press(t, tt, "Watch recording")
	tt.Frame()
	var items []string
	now := ta.mainCtx.Now()
	for i, r := range recs {
		items = append(items, locales.RecordingStretch(i+1, dayLabel(r.Stretch, now)+" "+r.Stretch.Format("15:04")))
	}
	for _, want := range items {
		if !tt.HasText(want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, items[1])
	frameUntil(t, ta, tt, locales.RecordingPanelTitle("Reorder last week's lunch"))
}
