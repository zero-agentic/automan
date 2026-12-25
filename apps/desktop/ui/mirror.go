package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/video"
)

// A mirror is a phone's live screen: its stream, decoded on a goroutine of
// its own by a video.Player, and the person's input on it. There is one per
// phone (and one per agent's background display), kept in a.phone.mirrors
// and shown by the Phone screen, a tile of All phones and the phone's own
// window, each a screen that draws its bitmap.
//
// Each picture reaches the screens without running a binding: the player
// tells of it on its goroutine (onFrame), the main thread takes it into the
// bitmap (take), and the screens showing the mirror paint again (Repaint).
// Only what changes the layout or the words over the screen, the first
// picture and a new shape, goes through signals.
//
// Whether the stream is open follows what the screens want (useMirror):
// live, the last picture held (a still), or nothing, as while their window
// is hidden, minimized or covered. A mirror no screen wants holds its
// picture, so that it shows again at once, or closes when it has none, its
// phone went, or it is an agent's display.
type mirror struct {
	a     *app
	id    string
	key   string // its key in a.phone.mirrors
	agent bool   // the display an agent works on in the background, which takes no input
	// task is an agent's display's task, and ownTask a task found working
	// on the phone's own screen (gateway.ErrOwnScreen): not asked for
	// again during it.
	task, ownTask string

	gen     int
	cancel  context.CancelFunc
	player  *video.Player
	queued  atomic.Bool // a take is posted for the pictures that came
	opening bool        // a try to open the stream is under way
	closed  bool
	err     error
	retry   time.Time
	// recheck cancels the timer that looks again at what the screens want
	// once a still may hold its picture.
	recheck func()

	bitmap  *mg.Bitmap   // the picture at its own size
	frame   *video.Frame // the picture the bitmap shows
	visible video.YUV    // the frame without the stream's padding, sharing its planes
	// screenW, screenH are the screen's size before rotation, without the
	// stream's padding (driver.ScreenSizer); zero when unknown.
	screenW, screenH int
	// halves are the picture halved, once and more, for the screens that
	// show it at half its size or less (mirrorLevel), made as they paint.
	halves halvings

	openedAt time.Time // when the stream was last opened
	firstAt  time.Time // when this stream's first picture came, zero before it
	lateAt   time.Time // when a late picture was last logged
	// stalls counts the times the decoder gave no picture for what came
	// (video.ErrStalled); from the second on, or after one that hung
	// (video.ErrHung), it decodes in software.
	stalls int

	// views are the screens that draw the mirror, which paint again with
	// each picture, and wants what each user wants of it.
	views map[int]mg.Element
	wants map[int]mirrorWant
	users int // counts the users and the views, which it keys

	state *mg.Signal[mirrorState]
	// failure says why the stream failed, while state is mirrorFailed.
	failure *mg.Signal[string]
	// shape is the picture's size the right way up, in the device's
	// pixels, and the turn that puts it so; zero before the first.
	shape *mg.Signal[picShape]
	// pic says the mirror has a picture to show.
	pic *mg.Signal[bool]

	// degraded is driver.DegradedStream's reason, and bannerShut the reason
	// the person closed the held-back banner at.
	degraded, bannerShut *mg.Signal[string]
	usbBusy              *mg.Signal[bool]   // USB screen capture is turning on or off
	usbErr               *mg.Signal[string] // why it last failed to, in the person's words
	rechecking           *mg.Signal[bool]   // the live video is being tried again
	stillHeld            *mg.Signal[bool]   // the last try found it still held back

	// compose is what an input method composes on one of the screens.
	compose *mg.Signal[composing]

	// The person's input, in the device's pixels: the screen's size where
	// it comes from, a touch down, a wheel or touchpad scroll, a pinch.
	boxW, boxH float32
	down       bool
	lastMove   time.Time
	scrolling  bool
	scrollAt   screen.Point
	scrollPos  [2]float64
	scrollSeq  int
	wheel      *wheelGlide
	wheelSent  [2]float64
	wheelTick  bool
	pinch      *mirrorPinch
	// fingers says a pinch's fingers show, which the screens draw.
	fingers *mg.Signal[int]
}

// mirrorState is where a mirror's stream is.
type mirrorState uint8

const (
	mirrorStill      mirrorState = iota // no stream: the last picture held, or none
	mirrorConnecting                    // the stream opens
	mirrorPlaying                       // pictures come
	mirrorFailed                        // it failed; a try again comes
)

// mirrorWant is what a screen wants of a mirror.
type mirrorWant uint8

const (
	wantNone  mirrorWant = iota // nothing: its window does not show
	wantStill                   // the phone's last picture (gateway.TileLive)
	wantLive                    // the live screen
)

// picShape is a picture's size the right way up, and the quarter turns
// clockwise that put it so (driver.Packet.Turn).
type picShape struct{ w, h, turn int }

// composing is what an input method composes, and on which screen.
type composing struct {
	text  string
	where surface
}

// surface is where a mirror shows. One mirror, and its one stream, may show
// on the phone's page and in the phone's own window at once.
type surface int

const (
	onPage   surface = iota // the phone's page in the main window
	onTile                  // a tile of All phones, which takes no input
	onWindow                // the phone's own window (phonewindow.go)
)

// mirrorOf returns the mirror of a phone, or of the display an agent works
// on in the background (agent), made the first time with no stream: the
// screens that show it open it (useMirror).
func (a *app) mirrorOf(id string, agent bool) *mirror {
	key := id
	if agent {
		key = "agent:" + id
	}
	if m := a.phone.mirrors[key]; m != nil {
		return m
	}
	m := &mirror{a: a, id: id, key: key, agent: agent, views: map[int]mg.Element{}, wants: map[int]mirrorWant{},
		state: mg.NewSignal(mirrorStill), failure: mg.NewSignal(""), shape: mg.NewSignal(picShape{}), pic: mg.NewSignal(false),
		degraded: mg.NewSignal(""), bannerShut: mg.NewSignal(""), usbBusy: mg.NewSignal(false), usbErr: mg.NewSignal(""),
		rechecking: mg.NewSignal(false), stillHeld: mg.NewSignal(false), compose: mg.NewSignal(composing{}), fingers: mg.NewSignal(0)}
	a.phone.mirrors[key] = m
	return m
}

// useMirror has the component making it show m as want says, while its
// window shows: the mirror's stream is open while one of its screens
// wants it live.
func (a *app) useMirror(m *mirror, want func() mirrorWant) {
	hidden := mg.Current().WindowHidden()
	m.users++
	u := m.users
	mg.Watch(func() mirrorWant {
		if hidden.Get() {
			return wantNone
		}
		return want()
	}, func(w, _ mirrorWant) { m.setWant(u, w) })
	mg.OnCleanup(func() {
		delete(m.wants, u)
		m.reconcile()
	})
}

func (m *mirror) setWant(u int, w mirrorWant) {
	m.wants[u] = w
	m.reconcile()
}

// want is what the mirror's screens want of it, the most of them.
func (m *mirror) want() mirrorWant {
	w := wantNone
	for _, x := range m.wants {
		w = max(w, x)
	}
	return w
}

// stillAfter is how long a screen that shows a still waits after its
// stream's first picture before it lets the stream go: a screen that was
// changing as the stream opened settles meanwhile.
const stillAfter = time.Second

// stillGiveUp is how long a screen that holds a picture waits for its
// reopened stream's first before it keeps the picture it has.
const stillGiveUp = 10 * time.Second

// reconcile opens or lets go of the stream as the screens want: open while
// one wants it live; for a still, open until a picture came and then held;
// for none, held, or closed and forgotten when nothing shows the mirror and
// its picture could not show again.
func (m *mirror) reconcile() {
	if m.closed {
		return
	}
	if m.recheck != nil {
		m.recheck()
		m.recheck = nil
	}
	st := m.state.Peek()
	switch m.want() {
	case wantLive:
		if st == mirrorStill || m.retryDue() {
			m.open()
		}
	case wantStill:
		if st == mirrorStill && m.bitmap != nil {
			return
		}
		if m.bitmap == nil {
			if st == mirrorStill || m.retryDue() {
				m.open()
			}
			return
		}
		// A still opened again (its page, a task) whose stream fails or
		// sends no new picture keeps the one it has.
		since, wait := m.firstAt, stillAfter
		if since.IsZero() {
			since, wait = m.openedAt, stillGiveUp
		}
		if wait -= time.Since(since); wait > 0 && st != mirrorFailed {
			gen := m.gen
			t := time.AfterFunc(wait, func() {
				m.a.post(func() {
					if m.gen == gen {
						m.reconcile()
					}
				})
			})
			m.recheck = func() { t.Stop() }
			return
		}
		m.hold()
	default:
		if len(m.wants) == 0 && !m.keeps() {
			m.close()
			return
		}
		if st != mirrorStill {
			m.hold()
		}
	}
}

// retryDue reports whether a failed stream may be tried again now: not
// before its retry, not for a missing decoder, and not for an agent's
// display during a task that works on the phone's own screen.
func (m *mirror) retryDue() bool {
	own := m.agent && errors.Is(m.err, gateway.ErrOwnScreen) && m.ownTask == m.task
	return m.state.Peek() == mirrorFailed && !m.opening && !own && m.a.videoErr == nil && time.Now().After(m.retry)
}

// keeps reports whether a mirror nothing shows keeps its picture, for All
// phones or the page to show again without opening the stream for it:
// a phone's own, with a picture, while the phone is online.
func (m *mirror) keeps() bool {
	if m.agent || m.bitmap == nil {
		return false
	}
	d := m.a.device(m.id)
	return d != nil && d.Info.State == driver.StateOnline && d.Status != gateway.DeviceOffline
}

// dropMirrors forgets the mirrors nothing shows whose phone went or went
// offline: their pictures would not show again.
func (a *app) dropMirrors() {
	for _, m := range a.phone.mirrors {
		if len(m.wants) == 0 && !m.keeps() {
			m.close()
		}
	}
}

func (m *mirror) open() {
	if m.cancel != nil {
		m.cancel()
	}
	if p := m.player; p != nil {
		go p.Close()
		m.player = nil
	}
	a := m.a
	if a.videoErr != nil {
		m.fail(a.videoErr)
		return
	}
	m.gen++
	gen := m.gen
	ctx, cancel := context.WithCancel(a.ctx)
	m.cancel = cancel
	// A retry keeps showing why the last try failed until this one is
	// done, rather than a spinner every few seconds for a phone that has
	// no picture.
	if m.state.Peek() != mirrorFailed {
		m.state.Set(mirrorConnecting)
	}
	m.opening = true
	m.openedAt, m.firstAt = time.Now(), time.Time{}
	task, software := m.task, m.stalls > 1
	a.async.Go(func() {
		logf("automan: mirror %s: opening the stream (gen %d, agent %v)", m.id, gen, m.agent)
		if m.agent {
			a.logInfo(fmt.Sprintf("automan: mirror %s: opening the stream", m.id), "agent", true)
		} else {
			a.logInfo(fmt.Sprintf("automan: mirror %s: opening the stream", m.id))
		}
		var st driver.Stream
		var err error
		if m.agent {
			if as, ok := a.api.(agentStreamer); ok {
				st, err = as.AgentStream(ctx, m.id, driver.StreamOptions{})
			} else {
				err = fmt.Errorf("agent displays: %w", driver.ErrNotFound)
			}
		} else {
			st, err = a.api.Stream(ctx, m.id, driver.StreamOptions{})
		}
		var p *video.Player
		degraded := ""
		if ds, ok := st.(driver.DegradedStream); ok && err == nil {
			degraded = ds.Degraded()
		}
		var screenW, screenH int
		if ss, ok := st.(driver.ScreenSizer); ok && err == nil {
			screenW, screenH = ss.ScreenSize()
		}
		if err == nil {
			p, err = video.NewPlayer(st, video.PlayerOptions{YUV: true, SkipRepeats: true, OnFrame: m.onFrame,
				StallAfter: mirrorStallAfter, Decoder: video.DecoderOptions{Software: software}})
			if err != nil {
				st.Close()
			}
		}
		if err != nil {
			logf("automan: mirror %s: could not open the stream (gen %d): %v", m.id, gen, err)
			a.logInfo(fmt.Sprintf("automan: mirror %s: could not open the stream", m.id), "err", err)
		} else {
			logf("automan: mirror %s: stream opened (gen %d)", m.id, gen)
			a.logInfo(fmt.Sprintf("automan: mirror %s: stream opened", m.id))
		}
		a.post(func() {
			if m.closed || m.gen != gen {
				if p != nil {
					go p.Close()
				}
				return
			}
			m.opening = false
			if err != nil {
				m.openFailed(err, task)
				return
			}
			m.player = p
			m.screenW, m.screenH = screenW, screenH
			m.state.Set(mirrorPlaying)
			m.degraded.Set(degraded)
			if degraded == "" {
				m.bannerShut.Set("")
				m.stillHeld.Set(false)
			}
			go func() {
				<-p.Done()
				a.post(func() {
					if m.player == p && !m.closed {
						m.ended(p.Err())
					}
				})
			}()
		})
	})
}

// openFailed takes a stream that would not open: the mirror tries again in
// a few seconds, but for a missing decoder and an agent's display that
// works on the phone's own screen during the task.
func (m *mirror) openFailed(err error, task string) {
	const wait = 3 * time.Second
	m.fail(err)
	m.retry = time.Now().Add(wait)
	switch {
	case errors.Is(err, video.ErrNotFound):
		m.a.videoErr = err
		m.logFailed(err, 0) // no retry: the decoder is missing
	case m.agent && errors.Is(err, gateway.ErrOwnScreen):
		m.ownTask = task
		m.logFailed(err, 0) // no retry during this task (agentMirror)
	default:
		m.retryLater()
		m.logFailed(err, wait)
	}
}

// fail shows why the stream failed.
func (m *mirror) fail(err error) {
	m.err = err
	m.failure.Set(mirrorError(err))
	m.state.Set(mirrorFailed)
}

// mirrorStallAfter is how long a mirror's decoder may take the stream's
// packets without giving a picture before the mirror opens the stream again
// (video.PlayerOptions.StallAfter).
const mirrorStallAfter = 3 * time.Second

// mirrorLate is how long a picture may wait to be taken before the mirror
// logs it: the main thread did not get to the pictures as they came.
const mirrorLate = 2 * time.Second

// ended records that the mirror's stream ended after it played, and writes
// it to the log: the mirror tries again in two seconds. A decoder that
// stalled is no failure of the stream: the mirror opens it again at once,
// with a new decoder, and shows its picture meanwhile; from the second
// stall on, the decoder works in software, and so it does at once after a
// decoder that hung (video.ErrHung): a hardware decoder stuck in the GPU's
// driver may well take the next one down with it.
func (m *mirror) ended(err error) {
	if errors.Is(err, video.ErrStalled) {
		m.stalls++
		if errors.Is(err, video.ErrHung) {
			m.stalls = max(m.stalls, 2)
		}
		m.a.logInfo(fmt.Sprintf("automan: mirror %s: the picture stalled; opening the stream again", m.id),
			"err", err, "stalls", m.stalls, "software", m.stalls > 1)
		m.open()
		return
	}
	const wait = 2 * time.Second
	m.player = nil
	m.fail(err)
	m.retry = time.Now().Add(wait)
	m.logFailed(err, wait)
	m.retryLater()
}

// logFailed writes that the mirror's stream failed, with the error and how
// long the mirror waits before it tries again: the line that shows an
// unstable picture in the person's log. No wait means the mirror will not
// try again.
func (m *mirror) logFailed(err error, wait time.Duration) {
	args := []any{"err", err}
	if wait > 0 {
		args = append(args, "retry_in", wait)
	}
	m.a.logInfo(fmt.Sprintf("automan: mirror %s: stream failed", m.id), args...)
}

// retryLater opens the stream again once its retry is due, while a screen
// still wants it.
func (m *mirror) retryLater() {
	gen := m.gen
	time.AfterFunc(max(time.Until(m.retry), 0), func() {
		m.a.post(func() {
			if !m.closed && m.gen == gen && m.state.Peek() == mirrorFailed && !m.opening && m.a.videoErr == nil && m.want() != wantNone {
				m.open()
			}
		})
	})
}

// missing reports an agent's display that the gateway says is not open,
// as before a background task starts it.
func (m *mirror) missing() bool {
	return m.state.Get() == mirrorFailed && m.failure.Get() != "" && errors.Is(m.err, driver.ErrNotFound)
}

// hold lets the mirror's stream go and keeps its picture: a still, until a
// screen wants it live again. A stream still opening is dropped.
func (m *mirror) hold() {
	logf("automan: mirror %s: holding its picture", m.id)
	m.a.logInfo(fmt.Sprintf("automan: mirror %s: holding its picture", m.id))
	m.stop()
	m.state.Set(mirrorStill)
}

// stop ends the stream, or the try to open it.
func (m *mirror) stop() {
	m.gen++
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if p := m.player; p != nil {
		m.player = nil
		go p.Close()
	}
	m.opening = false
}

// close ends the stream and forgets the mirror.
func (m *mirror) close() {
	logf("automan: mirror %s: closed", m.id)
	m.a.logInfo(fmt.Sprintf("automan: mirror %s: closed", m.id))
	m.stop()
	m.closed = true
	if m.recheck != nil {
		m.recheck()
		m.recheck = nil
	}
	if m.a.phone.mirrors[m.key] == m {
		delete(m.a.phone.mirrors, m.key)
	}
}

// onFrame is the player's OnFrame, on its goroutine: the main thread takes
// the newest picture, once for all that came meanwhile.
func (m *mirror) onFrame() {
	if m.queued.CompareAndSwap(false, true) {
		m.a.post(m.take)
	}
}

// take shows the player's newest picture.
func (m *mirror) take() {
	m.queued.Store(false)
	if m.player == nil {
		return
	}
	if f := m.player.Take(); f != nil {
		m.show(f)
	}
}

// show puts a picture in the mirror's bitmap, whose planes it shows: those
// of the one before go back to the player, which writes them again. The
// screens showing the mirror paint it again; the halvings are made as they
// paint (halvings). Only the first picture, and one of another shape, run
// bindings.
func (m *mirror) show(f *video.Frame) {
	if late := time.Since(f.Ready); !f.Ready.IsZero() && late >= mirrorLate && time.Since(m.lateAt) >= time.Minute {
		m.lateAt = time.Now()
		m.a.logInfo(fmt.Sprintf("automan: mirror %s: painted a picture late", m.id), "waited", late.Round(100*time.Millisecond))
	}
	// An iPhone's stream pads the screen at the right and bottom.
	m.frame = f
	m.visible = *f.YUV
	if m.screenW > 0 && m.screenH > 0 && m.screenW <= f.YUV.Width && m.screenH <= f.YUV.Height {
		m.visible.Width, m.visible.Height = m.screenW, m.screenH
	}
	m.bitmap = showPlanes(m.bitmap, &m.visible)
	m.halves.next(&m.visible)
	w, h := m.visible.Width, m.visible.Height
	if f.Turn%2 == 1 {
		w, h = h, w
	}
	if sh := (picShape{w, h, f.Turn}); sh != m.shape.Peek() {
		m.shape.Set(sh)
	}
	if !m.pic.Peek() {
		m.pic.Set(true)
	}
	if m.firstAt.IsZero() {
		// A screen waiting to hold its picture waits from now.
		m.firstAt = time.Now()
		m.reconcile()
	}
	for _, el := range m.views {
		el.Repaint()
	}
}

// aspect is the screen's width over its height the right way up, from the
// stream once it plays (landscape when the phone is turned), else the
// phone's usual portrait (bezel.go); followed.
func (m *mirror) aspect(d gateway.DeviceView) float32 {
	if sh := m.shape.Get(); sh.w > 0 && sh.h > 0 {
		return float32(sh.w) / float32(sh.h)
	}
	return bezelOf(d).defaultAspect()
}

// lastPicture copies the picture the mirror shows, for a screenshot: the
// player writes its planes again. turn puts it the right way up.
func (m *mirror) lastPicture() (pic *video.YUV, turn int) {
	if m.frame == nil || m.frame.YUV == nil {
		return nil, 0
	}
	return m.visible.Clone(), m.frame.Turn
}

// toPicture turns a point of the upright picture back into the picture as
// the stream sends it, where the phone takes touches.
func (m *mirror) toPicture(p screen.Point) screen.Point {
	sh := m.shape.Peek()
	return turnPoint(p, sh.w, sh.h, (4-sh.turn&3)&3)
}

// turnPoint returns where the pixel at p of a w×h picture lands when the
// picture turns q quarter turns clockwise.
func turnPoint(p screen.Point, w, h, q int) screen.Point {
	switch q & 3 {
	case 1:
		return screen.Point{X: h - 1 - p.Y, Y: p.X}
	case 2:
		return screen.Point{X: w - 1 - p.X, Y: h - 1 - p.Y}
	case 3:
		return screen.Point{X: p.Y, Y: w - 1 - p.X}
	}
	return p
}

// overlayStep is the step whose target the mirror outlines: the one in
// progress or waiting for the person.
func overlayStep(t *gateway.TaskView) (gateway.StepView, stepKind, bool) {
	if t == nil || len(t.Steps) == 0 || !running(t.State) || t.State == gateway.TaskPaused {
		return gateway.StepView{}, 0, false
	}
	i := len(t.Steps) - 1
	st := t.Steps[i]
	k := kindOf(*t, i)
	if (k != stepNow && k != stepWait) || (st.Target.Empty() && st.Point == (screen.Point{})) {
		return gateway.StepView{}, 0, false
	}
	return st, k, true
}

// agentOrTheAgent names a task's agent, for labels.
func agentOrTheAgent(t *gateway.TaskView) string {
	if t != nil && t.Agent != "" {
		return t.Agent
	}
	return locales.AgentGenericStart()
}

// overlay is what the mirror draws over the picture for the step in
// progress or waiting: its target, where the agent touches, and the way a
// finger would move for a step that waits to be allowed.
type overlay struct {
	on   bool
	step gateway.StepView
	kind stepKind
	way  shotMarks
}

// screenOpt says how a mirror's screen shows: where, with what corners,
// the task whose step it outlines (nil for none), and what the pointer and
// the person's input on it tell (nil for nothing).
type screenOpt struct {
	where  surface
	radius func() float32
	task   func() *gateway.TaskView
	looked func()
	hover  func(in bool)
}

// mirrorView is a mirror's screen, in a phone's bezel or in the phone's own
// window: the picture, the agent's overlay and the lock, and the person's
// input but on a tile.
func (a *app) mirrorView(m *mirror, dev *mg.Memo[gateway.DeviceView], o screenOpt) {
	tile := o.where == onTile
	locked := func() bool { return !m.agent && a.isLocked(dev.Get()) }
	screenOff := func() bool { return !m.agent && dev.Get().ScreenOff }
	ov := mg.NewMemoFunc(func() overlay {
		var t *gateway.TaskView
		if o.task != nil {
			t = o.task()
		}
		st, kind, on := overlayStep(t)
		if !on {
			return overlay{}
		}
		x := overlay{on: true, step: st, kind: kind}
		if kind == stepWait {
			x.way = waitingWay(a.needs.Get(), t, st)
		}
		return x
	}, func(x, y overlay) bool { return reflect.DeepEqual(x, y) })
	var scr mg.Element
	mg.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		scr = mg.Box().Style(screenStyle, s.Radius(o.radius)).Group().Children(func() {
			a.screenOver(m, dev, o, locked, screenOff)
		})
		// The banner is outside the screen, whose input would take its clicks.
		if !tile && !m.agent {
			mg.Show(func() bool { return m.held() && m.pic.Get() && m.bannerShown() && !locked() && !screenOff() }, func() {
				a.heldBackBanner(m, dev)
			})
		}
	})
	switch {
	case m.agent:
		scr.Label(func() string {
			var t *gateway.TaskView
			if o.task != nil {
				t = o.task()
			}
			return locales.MirrorAgentScreenLabel(agentOrTheAgent(t), dev.Get().Info.Name)
		})
	case !tile:
		scr.Focusable().FocusRing(false).Style(s.Cursor(s.CursorPointer)).
			Label(func() string { return locales.MirrorScreenLabel(dev.Get().Info.Name) })
		a.mirrorInput(scr, m, dev, o)
	}
	scr.Draw(func(pt *mg.Painter, r mg.Rect) {
		radius := o.radius()
		sh := m.shape.Peek()
		if m.bitmap != nil && m.state.Peek() != mirrorFailed {
			// A still, or a still opening its stream again, shows the
			// picture it holds: halved as often as this screen's pixels
			// need.
			bm, src := m.halves.pictureFor(m.bitmap, sh.turn, r, pt.Scale())
			pt.Clip(r, radius, func() { drawTurned(pt, bm, src, r, sh.turn) })
		}
		if x := ov.Peek(); x.on && sh.w > 0 && !mg.Untrack(locked) {
			// Clipped to the screen: targets are in screen pixels, which on
			// an iPhone differ from the picture's by about 1%, so an
			// outline at the edge may reach a little past it.
			pt.Clip(r, radius, func() { drawOverlay(pt, r, x, float32(sh.w), float32(sh.h), tile) })
		}
		if !tile {
			drawFingers(pt, r, m)
		}
	})
	// The screen is drawn anew with each picture (mirror.show), and as what
	// it draws besides changes.
	m.users++
	n := m.users
	m.views[n] = scr
	mg.OnCleanup(func() { delete(m.views, n) })
	mg.Effect(func() {
		m.state.Get()
		m.shape.Get()
		m.fingers.Get()
		ov.Get()
		locked()
		scr.Repaint()
	})
}

var screenStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip), s.Background(s.Hex("#000000")))

// screenOver is what shows over a mirror's picture: the lock, the screen
// off, Connecting, why it failed, a tile's still, and what an input method
// composes.
func (a *app) screenOver(m *mirror, dev *mg.Memo[gateway.DeviceView], o screenOpt, locked, screenOff func() bool) {
	tile := o.where == onTile
	type over int
	const (
		overNone over = iota
		overLock
		overOff
		overStill
		overWait
		overFailed
	)
	which := func() over {
		st := m.state.Get()
		switch {
		case locked():
			return overLock
		case screenOff():
			return overOff
		case tile && st == mirrorStill && m.pic.Get():
			return overStill
		case (st == mirrorConnecting || st == mirrorPlaying) && !m.pic.Get():
			return overWait
		case st == mirrorFailed:
			return overFailed
		}
		return overNone
	}
	mg.DynamicOn(which, func(w over) {
		switch w {
		case overLock:
			// The lock: the screen dimmed, and a pill naming it. On the
			// Phone screen both give way while the pointer is on the
			// mirror, which then shows the lock screen as it is, for the
			// person to unlock by hand: the pill sits where the PIN pad
			// comes up. Clicks go through them either way.
			mg.Box().Style(dimStyle, s.When(func() bool { return !tile }, lockAway)).PassThrough(true)
			pillOver(icLock, func() string {
				if tile {
					return locales.MirrorLockedTile()
				}
				return locales.MirrorLocked(dev.Get().Info.Name)
			}, tile, "").Style(s.When(func() bool { return !tile }, lockAway))
		case overOff:
			// The phone's own screen is off without a lock screen (an
			// Android TV in standby): it sends no picture until it wakes,
			// so the mirror says so instead of seeming to connect. A click
			// or a key on the mirror wakes it (mirrorInput).
			mg.Box().Style(dimStyle).PassThrough(true)
			hint := ""
			if _, canWake := a.api.(screenWaker); canWake && !tile {
				hint = locales.MirrorScreenOffWake()
			}
			pillOver(icMoon, func() string {
				if tile {
					return locales.MirrorScreenOffTile()
				}
				return locales.MirrorScreenOff(dev.Get().Info.Name)
			}, tile, hint)
		case overStill:
			// An idle iPhone's tile holds its last picture
			// (gateway.TileLive): say so, or the phone seems to have frozen
			// while it goes on changing.
			mg.Row().Style(fullOver, s.Align(s.End), s.Justify(s.Center), s.PaddingBottom(10)).PassThrough(true).Children(func() {
				mg.Text(locales.MirrorNotLiveTile()).Style(stillTag).PassThrough(true)
			})
		case overWait:
			mg.Column().Style(fullOver, s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).PassThrough(true).Children(func() {
				spinner()
				if !tile {
					mg.Text(locales.MirrorConnecting()).Style(s.FontSize(fsSmall), s.TextColor(s.Hex("#a3a3ad")))
				}
			})
		case overFailed:
			mg.Column().Style(fullOver, s.Align(s.Center), s.Justify(s.Center), s.Gap(sp2), s.Padding(sp5)).PassThrough(true).Children(func() {
				mg.Icon(icAlert).Style(s.FontSize(iconBig), s.TextColor(s.Hex("#f7a74e")))
				if !tile {
					mg.Text(m.failure).Style(s.FontSize(fsSmall), s.TextColor(s.Hex("#d0d0d8")), s.TextAlign(s.Center), s.MaxWidth(240))
				}
			})
		}
	})
	if !tile {
		mg.Show(func() bool { c := m.compose.Get(); return c.text != "" && c.where == o.where }, func() {
			mg.Row().Style(fullOver, s.Align(s.End), s.Justify(s.Center), s.PaddingBottom(28), s.PaddingX(sp4)).PassThrough(true).Children(func() {
				mg.Text(func() string { return m.compose.Get().text }).Style(composeTag).PassThrough(true)
			})
		})
	}
}

// pillOver is the pill in the middle of the screen, a little below it as
// on the prototype's lock screen, with a hint under it.
func pillOver[V mg.StringValue](ic *mg.SVG, text V, tile bool, hint string) mg.Element {
	col := mg.Column().Style(fullOver, s.Align(s.Center), s.Justify(s.Center), s.Gap(sp2), s.PaddingTop(sp8)).PassThrough(true)
	col.Children(func() {
		mg.Row().Style(pillStyle, s.When(func() bool { return tile }, pillSmall)).PassThrough(true).Children(func() {
			mg.Icon(ic).Style(s.FontSize(iconBody))
			mg.Text(text).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.NoWrap(true))
		})
		if hint != "" {
			mg.Text(hint).Style(s.FontSize(fsSmall), s.TextColor(s.Hex("#d0d0d8"))).PassThrough(true)
		}
	})
	return col
}

var (
	fullOver = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0))
	dimStyle = s.Of(fullOver, s.Background(s.RGBA(10, 12, 18, 0.62)))
	// lockAway is the lock giving way while the pointer is on the screen.
	lockAway = s.Of(mg.Animate(&mg.Transition{Opacity: true, Animation: mg.Animation{Duration: 150 * time.Millisecond}}),
		s.GroupHover(s.Opacity(0)))
	pillStyle = s.Of(s.Gap(sp2), s.Align(s.Center), s.Padding(9, 14), s.Radius(999), s.Background(s.RGBA(255, 255, 255, 0.14)),
		s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.22)), s.TextColor(s.Hex("#ffffff")))
	pillSmall = s.Of(s.Padding(6, 10), s.Gap(6))
	stillTag  = s.Of(s.Padding(3, 8), s.Radius(999), s.Background(s.RGBA(20, 20, 24, 0.72)), s.TextColor(s.Hex("#ffffff")),
		s.FontSize(fsSmall), s.NoWrap(true))
	composeTag = s.Of(s.Padding(6, 10), s.Radius(8), s.Background(s.RGBA(20, 20, 24, 0.9)), s.TextColor(s.Hex("#ffffff")),
		s.FontSize(fsBody), s.Underline(true))
)

// held reports whether the picture is not the phone's live video
// (driver.DegradedStream); followed.
func (m *mirror) held() bool { return m.state.Get() == mirrorPlaying && m.degraded.Get() != "" }

// bannerShown reports whether the held-back banner shows: until the person
// closes it, and again for a failure that came after; followed.
func (m *mirror) bannerShown() bool {
	deg, shut := m.degraded.Get(), m.bannerShut.Get()
	failed := deg == driver.DegradedUSBCaptureFailed
	return shut == "" || (failed && shut != deg) || m.usbErr.Get() != ""
}

// heldBackBanner says why the picture is not the phone's live video, and
// offers USB screen capture on a Mac with the phone on a cable. Clicks but
// the buttons' go to the phone.
func (a *app) heldBackBanner(m *mirror, dev *mg.Memo[gateway.DeviceView]) {
	can := func() bool { return a.canUSBCapture(m, dev.Get()) }
	usb := func() bool { return m.degraded.Get() == driver.DegradedUSBCapture }
	mg.Row().Style(fullOver, s.Justify(s.Center), s.PaddingTop(10), s.PaddingX(sp3)).PassThrough(true).Children(func() {
		mg.Column().Style(bannerStyle).PassThrough(true).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Start), s.Width(s.Fill)).PassThrough(true).Children(func() {
				mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(s.Hex("#f7a74e")), s.MarginTop(1)).PassThrough(true)
				mg.Text(func() string {
					if usb() {
						return locales.MirrorUSBCaptureOn()
					}
					return locales.MirrorVideoHeldBack()
				}).Style(s.FontSize(fsSmall), s.Grow(1), s.Shrink(1), s.MinWidth(0)).PassThrough(true)
				mg.ButtonBase().Label(locales.MirrorHeldBackClose()).Tooltip(locales.MirrorHeldBackClose()).Style(bannerX).
					OnClick(func() {
						m.bannerShut.Set(m.degraded.Peek())
						m.usbErr.Set("")
					}).Children(func() { mg.Icon(icX).Style(s.FontSize(iconSmall)) })
			})
			mg.Show(func() bool { return can() && !usb() }, func() {
				mg.Text(locales.MirrorUSBCaptureHint()).Style(s.FontSize(fsSmall), s.TextColor(s.Hex("#d0d0d8"))).PassThrough(true)
			})
			mg.Show(func() bool { return m.degraded.Get() == driver.DegradedUSBCaptureFailed }, func() {
				mg.Text(locales.MirrorUSBCaptureDidNotStart()).Style(bannerErr).PassThrough(true)
			})
			mg.Show(func() bool { return m.usbErr.Get() != "" }, func() {
				mg.Text(m.usbErr).Style(bannerErr).PassThrough(true)
			})
			mg.Show(can, func() {
				mg.DynamicOn(usb, func(on bool) {
					label, kind := locales.MirrorUSBCaptureStart, btnPrimary
					if on {
						label, kind = locales.MirrorUSBCaptureStop, btnDefault
					}
					text := func() string {
						if m.usbBusy.Get() {
							return locales.MirrorUSBCaptureSwitching()
						}
						return label()
					}
					mg.ButtonBase().Style(buttonStyles[kind][1][0]).Label(text).Disabled(m.usbBusy).
						OnClick(func() { a.setUSBCapture(m, !on) }).Children(func() {
						mg.Text(text).Style(s.NoWrap(true))
					})
				})
			})
		})
	})
}

var (
	bannerStyle = s.Of(s.MaxWidth(s.Percent(100)), s.Gap(sp2), s.Padding(sp2, sp2, sp2, sp3), s.Radius(10), s.Align(s.Start),
		s.Background(s.RGBA(20, 20, 24, 0.86)), s.TextColor(s.Hex("#ffffff")))
	bannerX = s.Of(s.Size(20), s.Radius(rSmall), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.TextColor(s.Hex("#a3a3ad")), fade,
		s.Hover(s.Background(s.RGBA(255, 255, 255, 0.14)), s.TextColor(s.Hex("#ffffff"))))
	bannerErr = s.Of(s.FontSize(fsSmall), s.TextColor(s.Hex("#ffb4a8")))
)

// canUSBCapture reports whether the person can show the phone over USB
// screen capture: on a Mac, with the phone on a cable.
func (a *app) canUSBCapture(m *mirror, d gateway.DeviceView) bool {
	_, ok := a.api.(usbCapturer)
	return ok && !m.agent && runtime.GOOS == "darwin" && d.Info.Connection == "usb"
}

// pictureSource is the header's word for where a held-back phone's picture
// comes from, and its menu: USB screen capture, screenshots, and the live
// video tried again.
func (a *app) pictureSource(m *mirror, dev *mg.Memo[gateway.DeviceView]) {
	open := mg.NewSignal(false)
	usb := func() bool { return m.degraded.Get() == driver.DegradedUSBCapture }
	label := func() string {
		if usb() {
			return locales.PhonePictureUSB()
		}
		return locales.PhonePictureScreenshots()
	}
	b := mg.ButtonBase().Label(func() string { return locales.PhonePictureSourceLabel(label()) }).
		Style(sourceBtn, s.When(open.Get, s.Background(pal.bg3), s.TextColor(pal.ink))).
		OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		mg.Text(label).Style(s.FontSize(fsSmall))
		mg.Icon(icChevD).Style(s.FontSize(iconSmall))
	})
	mg.PopoverBase(b, open, func(panel mg.Element) {
		panel.Style(popPanel, s.Width(280))
		choice := func(name string, desc func() string, on func() bool, pick func()) {
			mg.ButtonBase().Label(name).Style(sourceRow).OnClick(func() {
				if !on() && !m.usbBusy.Peek() {
					open.Set(false)
					pick()
				}
			}).Children(func() {
				mg.Icon(icCheck).Style(s.FontSize(iconBody), s.TextColor(pal.accent), s.MarginTop(1), s.When(func() bool { return !on() }, s.Opacity(0)))
				mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					mg.Text(name).Style(s.FontSize(fsBody), s.TextColor(pal.ink))
					mg.Text(desc).Style(s.FontSize(fsCaption), s.LineHeight(1.4), s.TextColor(pal.ink2))
				})
			})
		}
		mg.Show(func() bool { return a.canUSBCapture(m, dev.Get()) || usb() }, func() {
			choice(locales.PhonePictureUSBItem(), func() string {
				if m.usbBusy.Get() {
					return locales.MirrorUSBCaptureSwitching()
				}
				return locales.PhonePictureUSBDesc()
			}, usb, func() { a.setUSBCapture(m, true) })
		})
		choice(locales.PhonePictureScreenshotsItem(), locales.PhonePictureScreenshotsDesc, func() bool { return !usb() },
			func() { a.setUSBCapture(m, false) })
		if _, ok := a.api.(videoRechecker); !ok {
			return
		}
		mg.Box().Style(menuLine)
		mg.ButtonBase().Label(locales.PhonePictureRecheck()).Style(sourceRow).Disabled(m.rechecking).DimDisabled(false).
			OnClick(func() { a.recheckVideo(m) }).Children(func() {
			mg.Dynamic(func() {
				desc := locales.PhonePictureRecheckDesc()
				switch {
				case m.rechecking.Get():
					desc = locales.PhonePictureRechecking()
				case m.stillHeld.Get():
					desc = locales.PhonePictureStillHeld()
				}
				menuText(icRetry, locales.PhonePictureRecheck(), desc, pal.ink)
			})
		})
	}, mg.Placement{Align: s.Start, Offset: sp2})
}

var (
	sourceBtn = s.Of(s.Gap(2), s.Align(s.Center), s.Padding(4, 6), s.Margin(-4, -6), s.Radius(rSmall), s.TextColor(pal.ink2), fade,
		s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)))
	sourceRow = s.Of(s.Padding(sp2, 10), s.Radius(rSmall), s.Gap(menuGap), s.Align(s.Start), s.Justify(s.Start), fade,
		s.Hover(s.Background(pal.bg3)), s.Focused(s.Background(pal.bg3)))
	menuLine = s.Of(s.Height(1), s.Background(pal.line), s.Margin(6, 4))
)

// recheckVideo tries the phone's live video again (driver.VideoRechecker);
// once it is back, the mirror's stream opens again on it.
func (a *app) recheckVideo(m *mirror) {
	vr, ok := a.api.(videoRechecker)
	if !ok || m.rechecking.Peek() {
		return
	}
	m.rechecking.Set(true)
	m.stillHeld.Set(false)
	id := m.id
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		err := vr.RecheckVideo(ctx, id)
		cancel()
		if err != nil && !errors.Is(err, driver.ErrVideoHeldBack) {
			a.logInfo(fmt.Sprintf("automan: mirror %s: trying the live video again", id), "err", err)
		}
		a.post(func() {
			m.rechecking.Set(false)
			m.stillHeld.Set(err != nil)
		})
	})
}

// setUSBCapture turns USB screen capture on or off; turning it on may wait
// for macOS's camera prompt.
func (a *app) setUSBCapture(m *mirror, on bool) {
	uc, ok := a.api.(usbCapturer)
	if !ok || m.usbBusy.Peek() {
		return
	}
	m.usbBusy.Set(true)
	m.usbErr.Set("")
	id := m.id
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
		err := uc.SetUSBCapture(ctx, id, on)
		cancel()
		if err != nil {
			a.logInfo(fmt.Sprintf("automan: mirror %s: USB screen capture", id), "on", on, "err", err)
		}
		a.post(func() {
			m.usbBusy.Set(false)
			if err != nil {
				m.usbErr.Set(usbCaptureError(err))
			}
		})
	})
}

func usbCaptureError(err error) string {
	if errors.Is(err, driver.ErrUSBCaptureDenied) {
		return locales.MirrorUSBCaptureDenied()
	}
	return locales.MirrorUSBCaptureFailed(err.Error())
}

func mirrorError(err error) string {
	if err == nil {
		return locales.MirrorStreamEnded()
	}
	if se := (*driver.SetupError)(nil); errors.As(err, &se) && se.Setup == driver.SetupMediaInUse {
		// An app on the iPhone uses the camera or microphone; the mirror
		// tries again by itself.
		return locales.MirrorNoPicture(locales.MediaInUseTitle())
	}
	msg := err.Error()
	if errors.Is(err, video.ErrNotFound) {
		// The first sentence says what is missing and how to install it.
		if i := strings.Index(msg, ". "); i > 0 {
			return msg[:i+1] + " " + strings.TrimSuffix(msg[i+2:], ": "+video.ErrNotFound.Error())
		}
		return msg
	}
	if errors.Is(err, driver.ErrOffline) {
		return locales.MirrorOffline()
	}
	if errors.Is(err, driver.ErrUnsupported) {
		return locales.MirrorUnsupported()
	}
	return locales.MirrorNoPicture(msg)
}

// waitingWay is how the finger of the step that waits for the person
// would move (a swipe's, a drag's or a pinch's way), from the step's
// approval among needs: the step itself keeps only its target and first
// point. It is empty for other steps.
func waitingWay(needs []gateway.NeedView, t *gateway.TaskView, st gateway.StepView) shotMarks {
	for _, n := range needs {
		if n.Kind != gateway.NeedApproval || n.TaskID != t.ID || !(n.Created.Equal(st.At) || n.Target == st.Target) {
			continue
		}
		if mk := marksOf(n); mk.swipe() {
			return mk
		}
	}
	return shotMarks{}
}

// drawOverlay outlines the step's target and, while the agent touches,
// draws the touch with two ripples, as the prototype does. A step that
// waits for the person to allow a swipe, a drag or a pinch also shows the
// finger's way, as its approval card does. pw and ph are the size of the
// picture in r.
func drawOverlay(pt *mg.Painter, r mg.Rect, x overlay, pw, ph float32, tile bool) {
	// The positions are in the screen's pixels, and the whole screen fills a
	// smaller picture: most recordings, and the live ones of some phones. A
	// larger one has it at its top left, pixel for pixel, and a padding.
	if w, h := float32(x.step.Screen.W), float32(x.step.Screen.H); w > 0 && h > 0 {
		if (w > h) != (pw > ph) {
			return // the phone turned since
		}
		if pw < w || ph < h {
			pw, ph = w, h
		}
	}
	sx, sy := r.W/pw, r.H/ph
	st := x.step
	if !st.Target.Empty() {
		box := mg.Rect{
			X: r.X + float32(st.Target.X)*sx - 5, Y: r.Y + float32(st.Target.Y)*sy - 5,
			W: float32(st.Target.W)*sx + 10, H: float32(st.Target.H)*sy + 10,
		}
		width := float32(2)
		if tile {
			width = 1.5
		}
		pt.Border(box, pal.ovl, width, min(16, box.H/2))
	}
	if x.way.swipe() {
		at := func(q screen.Point) mg.Point { return mg.Point{X: r.X + float32(q.X)*sx, Y: r.Y + float32(q.Y)*sy} }
		var route []mg.Point
		for _, q := range x.way.route() {
			route = append(route, at(q))
		}
		halo := s.RGBA(255, 255, 255, 0.92)
		drawArrow(pt, route, tile, pal.ovl, halo)
		if x.way.pinch() {
			drawArrow(pt, []mg.Point{at(x.way.point2), at(x.way.to2)}, tile, pal.ovl, halo)
		}
	}
	if x.kind != stepNow || st.Point == (screen.Point{}) {
		return
	}
	cx, cy := r.X+float32(st.Point.X)*sx, r.Y+float32(st.Point.Y)*sy
	size := min(r.W*0.2, 56)
	if tile {
		size = 36
	}
	now := pt.Now()
	for _, delay := range []time.Duration{0, 900 * time.Millisecond} {
		phase := float32((now.Add(-delay).UnixMilli())%1800) / 1800
		ease := 1 - float32(math.Pow(float64(1-phase), 3))
		radius := size / 2 * (0.35 + 1.45*ease)
		alpha := 0.7 * (1 - ease)
		var ring mg.Path
		ring.Circle(cx, cy, radius)
		pt.StrokePath(&ring, 2, pal.ovl.Alpha(alpha))
	}
	if !tile {
		var halo, center mg.Path
		halo.Circle(cx, cy, 9)
		pt.FillPath(&halo, s.RGBA(255, 255, 255, 0.9))
		center.Circle(cx, cy, 6)
		pt.FillPath(&center, pal.ovl)
	}
	if !pt.ReduceMotion() {
		pt.AnimationFrame()
	}
}

// mirrorClient is a mirror's screen's text client: what the person types
// on it goes to the phone, and what an input method composes shows over
// it.
type mirrorClient struct {
	c     *mg.Context
	a     *app
	m     *mirror
	id    func() string
	where surface
	scr   *mg.Element
}

func (c *mirrorClient) InsertText(text string, _ bool, _, _ int) {
	text = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, text)
	c.m.compose.Set(composing{})
	if text == "" {
		return
	}
	id := c.id()
	c.a.call(id, locales.MirrorCallType(), func() error { return c.a.api.Text(id, text) })
}

func (c *mirrorClient) Compose(text string, _ int, _ bool, _, _ int) {
	c.m.compose.Set(composing{text: text, where: c.where})
}

func (c *mirrorClient) EndComposition() { c.m.compose.Set(composing{}) }

func (c *mirrorClient) TextInputState() mg.TextInputState {
	b := c.scr.Bounds()
	return mg.TextInputState{Caret: mg.Rect{X: b.X + b.W/2 - 1, Y: b.Y + b.H*0.8, W: 2, H: 20}}
}

// Command takes the Edit menu's Paste: the clipboard's text is typed on
// the phone.
func (c *mirrorClient) Command(name string, run bool) bool {
	if name != "paste" {
		return false
	}
	if run {
		if text := c.c.Clipboard().Text(); text != "" {
			id := c.id()
			c.a.call(id, locales.MirrorCallPaste(), func() error { return c.a.api.Text(id, text) })
		}
	}
	return true
}

// mirrorInput turns the person's pointer, wheel, pinches and keys on the
// screen scr into touches, keys and text in device pixels. The gateway
// pauses the agent on any of them.
func (a *app) mirrorInput(scr mg.Element, m *mirror, dev *mg.Memo[gateway.DeviceView], o screenOpt) {
	id := func() string { return dev.Peek().Info.ID }
	looked := func() {
		if o.looked != nil {
			o.looked()
		}
	}
	// The event's position is on this screen, at its size.
	at := func() {
		b := scr.Bounds()
		m.boxW, m.boxH = b.W, b.H
	}
	// woke: a phone whose screen is off sends no picture and takes no
	// touches: a click or a key turns its screen on instead.
	woke := func() bool {
		d := dev.Peek()
		if !d.ScreenOff {
			return false
		}
		if w, ok := a.api.(screenWaker); ok {
			did := d.Info.ID
			a.call(did, locales.MirrorCallWake(), func() error { return w.Wake(did) })
		}
		return true
	}
	ready := func() bool {
		return m.shape.Peek().w > 0 && m.boxW > 0 && dev.Peek().Status != gateway.DeviceOffline
	}
	touch := func(act driver.TouchAction, pt screen.Point) {
		did := id()
		pt = m.toPicture(pt)
		a.call(did, locales.MirrorCallTouch(), func() error { return a.api.Touch(did, act, pt) })
	}
	liftScroll := func() {
		if m.scrolling {
			m.scrolling = false
			m.wheel, m.wheelTick = nil, false
			touch(driver.TouchUp, m.scrollPoint())
		}
	}
	scr.TextClient(&mirrorClient{c: mg.Current(), a: a, m: m, id: id, where: o.where, scr: &scr})
	scr.OnHover(func(in bool) {
		if o.hover != nil {
			o.hover(in)
		}
	})
	scr.OnPointer(func(ev mg.PointerEvent) {
		looked()
		at()
		if ev.Kind == mg.PointerPress && woke() {
			return
		}
		if !ready() {
			return
		}
		did := id()
		switch ev.Kind {
		case mg.PointerPress:
			switch ev.Button {
			case 0:
				a.endPinch(m, did)
				if ev.Mods&mg.Alt != 0 && a.canPinch(dev.Peek()) {
					liftScroll()
					a.mirrorDrag(m, did, driver.TouchDown, m.toDevice(ev.X, ev.Y))
					return
				}
				m.down = true
				touch(driver.TouchDown, m.toDevice(ev.X, ev.Y))
			case 1:
				a.mirrorKey(did, driver.KeyBack) // right click is Back
			case 2:
				a.mirrorKey(did, driver.KeyHome) // middle click is Home
			}
		case mg.PointerMove:
			if p := m.pinch; p != nil && p.drag && ev.Button == 0 {
				if time.Since(m.lastMove) >= 8*time.Millisecond {
					m.lastMove = time.Now()
					a.mirrorDrag(m, did, driver.TouchMove, m.toDevice(ev.X, ev.Y))
				}
				return
			}
			if m.down && ev.Button == 0 && time.Since(m.lastMove) >= 8*time.Millisecond {
				m.lastMove = time.Now()
				touch(driver.TouchMove, m.toDevice(ev.X, ev.Y))
			}
		case mg.PointerRelease, mg.PointerCancel:
			if p := m.pinch; p != nil && p.drag && ev.Button == 0 {
				a.mirrorDrag(m, did, driver.TouchUp, m.toDevice(ev.X, ev.Y))
				return
			}
			if ev.Button == 0 && m.down {
				m.down = false
				touch(driver.TouchUp, m.toDevice(ev.X, ev.Y))
			}
		}
	})
	scr.OnScroll(func(ev mg.ScrollEvent) bool {
		looked()
		at()
		if !ready() {
			return false
		}
		if m.pinch == nil {
			a.mirrorScroll(m, id(), ev, touch)
		}
		return true
	})
	scr.OnPinch(func(p mg.Pinch) {
		looked()
		at()
		if !ready() || !a.canPinch(dev.Peek()) || m.down || (m.pinch != nil && m.pinch.drag) {
			return // a finger is down already
		}
		liftScroll()
		a.mirrorZoom(m, id(), p)
	})
	scr.OnKey(func(ev mg.KeyEvent) bool {
		looked()
		if woke() {
			return true
		}
		if ev.Mods&(mg.Cmd|mg.Ctrl|mg.Alt) != 0 && ev.Mods&mg.Shift == 0 && ev.Key != mg.KeyBackspace {
			return false // leave shortcuts to the app
		}
		if dev.Peek().Status == gateway.DeviceOffline {
			return false
		}
		if k, ok := driverKey(ev.Key); ok {
			a.mirrorKey(id(), k)
			return true
		}
		return false
	})
}

// mirrorKey presses a key of the phone.
func (a *app) mirrorKey(id string, k driver.Key) {
	name := string(k)
	if translated() {
		name = keyName(name)
	}
	a.call(id, locales.MirrorCallKey(name), func() error { return a.api.Key(id, k) })
}

// toDevice maps a point on the mirror, in DIPs from its corner, to the
// device's pixels.
func (m *mirror) toDevice(x, y float32) screen.Point {
	sh := m.shape.Peek()
	px := int(float64(x) / float64(m.boxW) * float64(sh.w))
	py := int(float64(y) / float64(m.boxH) * float64(sh.h))
	return screen.Point{X: clampInt(px, 0, sh.w-1), Y: clampInt(py, 0, sh.h-1)}
}

// mirrorScroll turns a wheel or touchpad scroll into a finger dragging the
// content: down where the pointer is, moving against the scroll, and up
// once the scrolling stops. A touchpad's scroll moves the finger as it
// comes, and its momentum keeps it moving; a mouse wheel's notches glide
// it (mirrorWheel).
func (a *app) mirrorScroll(m *mirror, id string, ev mg.ScrollEvent, touch func(driver.TouchAction, screen.Point)) {
	if !ev.Precise {
		a.mirrorWheel(m, ev, touch)
		return
	}
	sh := m.shape.Peek()
	sx := float64(sh.w) / float64(m.boxW)
	sy := float64(sh.h) / float64(m.boxH)
	if m.wheel != nil {
		// A touchpad after a wheel: the finger goes on from where the
		// wheel's notches put it.
		off, _ := m.wheel.at(time.Now().Add(time.Hour))
		m.wheelMove(off, touch)
		m.wheel, m.wheelTick = nil, false
	}
	m.scrollStart(m.toDevice(ev.X, ev.Y), touch)
	pos := m.scrollBy(-float64(ev.DX)*sx, -float64(ev.DY)*sy, touch)
	m.scrollSeq++
	seq := m.scrollSeq
	time.AfterFunc(140*time.Millisecond, func() {
		a.post(func() {
			if m.scrollSeq == seq && m.scrolling {
				m.scrolling = false
				touch(driver.TouchUp, pos)
			}
		})
	})
}

// mirrorWheel glides the scrolling finger by a mouse wheel's notches
// (mirrorwheel.go): a move every wheelTick while they move it, then up, at
// once when the wheel was spinning so that the phone flings, or after
// wheelHold at rest.
func (a *app) mirrorWheel(m *mirror, ev mg.ScrollEvent, touch func(driver.TouchAction, screen.Point)) {
	sh := m.shape.Peek()
	d := float64(m.boxH) * wheelNotch
	dx := -wheelNotches(ev.DX, runtime.GOOS) * d * float64(sh.w) / float64(m.boxW)
	dy := -wheelNotches(ev.DY, runtime.GOOS) * d * float64(sh.h) / float64(m.boxH)
	if dx == 0 && dy == 0 {
		return
	}
	m.scrollStart(m.toDevice(ev.X, ev.Y), touch)
	if m.wheel == nil {
		m.wheel = &wheelGlide{}
		m.wheelSent = [2]float64{}
	}
	m.wheel.add(time.Now(), dx, dy)
	m.scrollSeq++ // no lift at rest: the finger moves on
	if m.wheelTick {
		return // the running tick takes the notch along
	}
	m.wheelTick = true
	g := m.wheel
	lift := func(pos screen.Point) {
		m.scrolling = false
		m.wheel, m.wheelTick = nil, false
		touch(driver.TouchUp, pos)
	}
	var tick func()
	tick = func() {
		if m.wheel != g || !m.scrolling {
			return // lifted meanwhile
		}
		off, moving := g.at(time.Now())
		pos := m.wheelMove(off, touch)
		if moving {
			time.AfterFunc(wheelTick, func() { a.post(tick) })
			return
		}
		m.wheelTick = false
		if g.spinning() {
			lift(pos) // moving still: the phone flings
			return
		}
		seq := m.scrollSeq
		time.AfterFunc(wheelHold, func() {
			a.post(func() {
				if m.scrollSeq == seq && m.scrolling && m.wheel == g {
					lift(pos)
				}
			})
		})
	}
	tick()
}

// wheelMove moves the wheel's finger to off from where its notches began
// and returns where it is.
func (m *mirror) wheelMove(off [2]float64, touch func(driver.TouchAction, screen.Point)) screen.Point {
	dx, dy := off[0]-m.wheelSent[0], off[1]-m.wheelSent[1]
	m.wheelSent = off
	if dx == 0 && dy == 0 {
		return m.scrollPoint()
	}
	return m.scrollBy(dx, dy, touch)
}

// scrollStart puts the scrolling finger down at p unless it is down.
func (m *mirror) scrollStart(p screen.Point, touch func(driver.TouchAction, screen.Point)) {
	if m.scrolling {
		return
	}
	m.scrolling = true
	m.scrollAt = p
	m.scrollPos = [2]float64{float64(p.X), float64(p.Y)}
	touch(driver.TouchDown, p)
}

// scrollBy moves the scrolling finger by dx, dy device pixels and returns
// where it is.
func (m *mirror) scrollBy(dx, dy float64, touch func(driver.TouchAction, screen.Point)) screen.Point {
	sh := m.shape.Peek()
	nx, ny := m.scrollPos[0]+dx, m.scrollPos[1]+dy
	if nx < 0 || ny < 0 || nx >= float64(sh.w) || ny >= float64(sh.h) {
		// The finger reached the edge: lift it and start again.
		touch(driver.TouchUp, m.scrollPoint())
		touch(driver.TouchDown, m.scrollAt)
		nx, ny = float64(m.scrollAt.X)+dx, float64(m.scrollAt.Y)+dy
	}
	m.scrollPos = [2]float64{nx, ny}
	pos := m.scrollPoint()
	touch(driver.TouchMove, pos)
	return pos
}

// scrollPoint is where the scrolling finger is, on the screen.
func (m *mirror) scrollPoint() screen.Point {
	sh := m.shape.Peek()
	return screen.Point{X: clampInt(int(m.scrollPos[0]), 0, sh.w-1), Y: clampInt(int(m.scrollPos[1]), 0, sh.h-1)}
}

// driverKey maps the keys that type no text.
func driverKey(k mg.Key) (driver.Key, bool) {
	switch k {
	case mg.KeyEnter:
		return driver.KeyEnter, true
	case mg.KeyTab:
		return driver.KeyTab, true
	case mg.KeyBackspace:
		return driver.KeyDelete, true
	case mg.KeyDelete:
		return driver.KeyForwardDelete, true
	case mg.KeyEscape:
		return driver.KeyEscape, true
	case mg.KeyUp:
		return driver.KeyDpadUp, true
	case mg.KeyDown:
		return driver.KeyDpadDown, true
	case mg.KeyLeft:
		return driver.KeyDpadLeft, true
	case mg.KeyRight:
		return driver.KeyDpadRight, true
	case mg.KeyPageUp:
		return driver.KeyPageUp, true
	case mg.KeyPageDown:
		return driver.KeyPageDown, true
	}
	return "", false
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return max(lo, min(v, hi))
}

// videoLine describes the decoder for Settings › Advanced.
func videoLine(a *app) string { return videoLineIn(locales.In(i18n.Locale()), a) }

// videoLineIn is videoLine in the language of m; feedback's diagnostics
// are English.
func videoLineIn(msgs locales.Messages, a *app) string {
	if a.videoErr != nil {
		return a.videoErr.Error()
	}
	line := video.Version()
	for _, mr := range a.phone.mirrors {
		if mr.player == nil {
			continue
		}
		st := mr.player.Stats()
		dec := msgs.MirrorDecoderSoftware()
		if st.Hardware != "" {
			dec = st.Hardware
		}
		line = msgs.MirrorDecoderStats(line, mr.id, dec, fmt.Sprintf("%.0f", st.FPS), st.Latency.Round(100*time.Microsecond).String())
	}
	return line
}

// turnRGBA turns a picture turn quarter turns clockwise.
func turnRGBA(img *image.RGBA, turn int) *image.RGBA {
	turn &= 3
	if turn == 0 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	tw, th := w, h
	if turn%2 == 1 {
		tw, th = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, tw, th))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := turnPoint(screen.Point{X: x, Y: y}, w, h, turn)
			si, di := img.PixOffset(img.Rect.Min.X+x, img.Rect.Min.Y+y), out.PixOffset(p.X, p.Y)
			copy(out.Pix[di:di+4], img.Pix[si:si+4])
		}
	}
	return out
}
