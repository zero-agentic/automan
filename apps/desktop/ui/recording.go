package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/recording"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/video"
)

// Recordings: the gateway keeps a task's screen as an MP4 file with a mark
// per step. Activity plays one in the mirror's view, with the same decoder,
// from recording.Open (or a fake's OpenRecording), and jumps to a step by
// opening the recording again at its mark.

// recordingWide is the widest the recording player gets, for a phone
// recorded in landscape.
const recordingWide = 640

// recPlayer plays a recording. Its fields are used on the main thread.
type recPlayer struct {
	a      *app
	task   string
	rec    gateway.RecordingView
	gen    int
	closed bool
	cancel context.CancelFunc
	player *video.Player
	bitmap *mg.Bitmap // the picture at its own size
	// halves are the picture halved, once and more, for a player that shows
	// it at half its size or less (mirrorLevel), made as it draws.
	halves halvings
	picW   int // the picture's size the right way up
	picH   int
	turn   int    // quarter turns clockwise that put the picture upright
	state  string // "loading", "playing", "paused", "ended", "failed"
	err    error
	pos    time.Duration // the clock: where the player is, from the recording's start
	pic    time.Duration // the shown picture's PTS, which may sit before pos while paused
	from   time.Duration // where the stream was opened
	rebase bool          // the stream is a fake's, whose PTS may count from where it opened
	base   time.Duration // added to the stream's PTS, when they count from where it opened
	first  bool          // the next picture is the stream's first
	// A stream opens at the key frame at or before from and sends the
	// pictures up to from at once. They wait in lead, unshown, so a jump
	// rewinds neither the picture nor the time; the last of them is the
	// picture at from, shown once the stream has caught up: when it is the
	// one at target, a picture past from comes, none comes for leadSettle,
	// or the stream ends.
	lead    *video.Frame
	leadAt  time.Time
	target  time.Duration // the PTS of the picture at from, or -1 when the stream does not tell
	settled bool          // the picture at from shows
	still   bool          // paused: the stream only fetches the picture at from
	// catching is set while Open feeds catch-up pictures through OnFrame:
	// Take only keeps the newest, so each decoded picture is taken there
	// before the next overwrites it, then advanced on the main thread.
	catching atomic.Bool
	// A paused seek may show its lead after a newer Take, when the player
	// may write into it again, so it keeps the lead in one of copies: the
	// one the bitmap does not show (shownCopy, or -1).
	copies    [2]video.YUV
	shownCopy int
	scrubbing bool          // the timeline is held: show scrubTo, seek once it lets go
	scrubTo   time.Duration // the time under the pointer while scrubbing

	// Reactive mirrors of what recordingView binds to.
	stateSig *mg.Signal[string]
	posSig   *mg.Signal[time.Duration]
	sizeSig  *mg.Signal[[2]int]
	hasPic   *mg.Signal[bool]
	// tick wakes the screen and timeline repaints when a frame arrives or
	// the scrub position moves.
	tick *mg.Signal[int]
}

// leadSettle is how long a stream sends no picture before the one waiting
// in lead counts as the picture at from. With target known it takes
// leadLost: a busy computer can take long over the next picture, and only
// one that does not decode never comes.
const (
	leadSettle = 150 * time.Millisecond
	leadLost   = time.Second
)

func newRecPlayer(a *app, taskID string, rec gateway.RecordingView) *recPlayer {
	return &recPlayer{
		a: a, task: taskID, rec: rec, shownCopy: -1,
		stateSig: mg.NewSignal("paused"),
		posSig:   mg.NewSignal(time.Duration(0)),
		sizeSig:  mg.NewSignal([2]int{}),
		hasPic:   mg.NewSignal(false),
		tick:     mg.NewSignal(0),
	}
}

func (pl *recPlayer) setState(st string) {
	pl.state = st
	pl.stateSig.Set(st)
}

func (pl *recPlayer) setPos(d time.Duration) {
	pl.pos = d
	if !pl.scrubbing {
		pl.posSig.Set(d)
	}
}

func (pl *recPlayer) bump() { pl.tick.Set(pl.tick.Peek() + 1) }

// stop ends the stream, keeping the picture.
func (pl *recPlayer) stop() {
	pl.gen++
	if pl.cancel != nil {
		pl.cancel()
		pl.cancel = nil
	}
	if p := pl.player; p != nil {
		pl.player = nil
		go p.Close()
	}
}

// open opens the recording at from, to play it on (run) or, paused, to
// show the picture there and stop. The picture shown stays until the one at
// from, so a jump does not flash.
func (pl *recPlayer) open(from time.Duration, run bool) {
	pl.stop()
	gen := pl.gen
	ctx, cancel := context.WithCancel(pl.a.ctx)
	pl.cancel = cancel
	pl.from, pl.err, pl.first = from, nil, true
	pl.setPos(from)
	pl.lead, pl.target, pl.settled, pl.still = nil, -1, false, !run
	rp, rebase := pl.a.api.(recordingPlayer)
	// Real files catch up in OnFrame; a fake's stream is taken on paint.
	pl.catching.Store(!rebase)
	if run {
		pl.setState("loading")
	} else {
		pl.setState("paused")
	}
	pl.bump()
	// pic stays until advance shows a new one, so a jump does not flash.
	a, rec := pl.a, pl.rec
	a.async.Go(func() {
		var st driver.Stream
		var err error
		if rebase {
			st, err = rp.OpenRecording(ctx, rec, from)
		} else {
			st, err = recording.Open(ctx, rec.Path, from)
		}
		var p *video.Player
		if err == nil {
			if at, ok := st.(interface{ At() time.Duration }); ok {
				a.post(func() {
					if pl.gen == gen {
						pl.target = at.At().Truncate(time.Microsecond) // as the decoder keeps a PTS
					}
				})
			}
			opt := video.PlayerOptions{YUV: true}
			if !rebase {
				// Catch-up frames decode faster than paints: Take only keeps
				// the newest, so take each picture here before the next
				// overwrites it. ready is closed after p is assigned:
				// NewPlayer starts decoding before it returns.
				ready := make(chan struct{})
				opt.OnFrame = func() {
					<-ready
					if !pl.catching.Load() {
						return
					}
					f := p.Take()
					if f == nil {
						return
					}
					held := cloneRecFrame(f)
					a.post(func() { pl.feed(gen, p, rebase, held) })
				}
				p, err = video.NewPlayer(st, opt)
				close(ready)
			} else {
				p, err = video.NewPlayer(st, opt)
			}
			if err != nil {
				st.Close()
			}
		}
		a.post(func() {
			if pl.gen != gen || pl.closed {
				if p != nil {
					go p.Close()
				}
				return
			}
			if err != nil {
				pl.catching.Store(false)
				pl.err = err
				pl.setState("failed")
				pl.bump()
				return
			}
			pl.player, pl.rebase = p, rebase
			if pl.state == "loading" {
				pl.setState("playing")
			}
			pl.bump()
			go func() {
				<-p.Done()
				a.post(func() {
					if pl.player == p {
						pl.ended(p)
					}
				})
			}()
		})
	})
}

// feed is the main-thread side of a catch-up picture from OnFrame.
func (pl *recPlayer) feed(gen int, p *video.Player, rebase bool, f *video.Frame) {
	if pl.gen != gen || pl.closed {
		return
	}
	if pl.player == nil {
		pl.player, pl.rebase = p, rebase
		if pl.state == "loading" {
			pl.setState("playing")
		}
	}
	if pl.player != p || pl.settled {
		return
	}
	pl.advance(f)
	if pl.settled {
		pl.catching.Store(false)
	}
}

// ended follows the end of the stream p, the one playing.
func (pl *recPlayer) ended(p *video.Player) {
	still := pl.still
	pl.catching.Store(false)
	if !pl.settled {
		// Take may still hold the last catch-up picture; a paint often has
		// not run yet when the stream ends right after those frames.
		if f := p.Take(); f != nil {
			pl.advance(f)
		}
		if !pl.settled {
			pl.settle()
		}
	}
	pl.still = false
	pl.stop()
	if e := p.Err(); e != nil && !errors.Is(e, io.EOF) && !errors.Is(e, context.Canceled) {
		pl.err = e
		pl.setState("failed")
		pl.bump()
		return
	}
	if !still {
		pl.setPos(pl.rec.Length)
		pl.setState("ended")
		pl.bump()
	}
}

// pause stops at the picture shown; before the picture at from shows, the
// stream goes on to fetch it.
func (pl *recPlayer) pause() {
	if !pl.running() {
		return
	}
	pl.setPos(pl.pos)
	pl.setState("paused")
	if pl.settled {
		pl.stop()
		pl.bump()
		return
	}
	pl.still = true
	if pl.lead != nil {
		pl.keep(pl.lead)
	}
	pl.bump()
}

// resume plays on from the picture shown, or from the start once it ended.
func (pl *recPlayer) resume() {
	from := pl.pos
	if pl.state == "ended" || from >= pl.rec.Length {
		from = 0
	}
	pl.open(from, true)
}

// seek jumps to at, playing on when the recording plays.
func (pl *recPlayer) seek(at time.Duration) {
	pl.scrubbing = false
	pl.open(max(0, min(at, pl.rec.Length)), pl.running())
}

func (pl *recPlayer) running() bool {
	return pl.state == "playing" || pl.state == "loading"
}

func (pl *recPlayer) runningSig() bool {
	st := pl.stateSig.Get()
	return st == "playing" || st == "loading"
}

func (pl *recPlayer) shownPos() time.Duration {
	if pl.scrubbing {
		return pl.scrubTo
	}
	return pl.pos
}

// take shows the newest picture, at paint time.
func (pl *recPlayer) take(pt *mg.Painter) {
	p := pl.player
	if p == nil {
		return
	}
	pt.AnimationFrameRate(60)
	if pl.settled {
		if f := p.Take(); f != nil {
			pl.advance(f)
		}
		return
	}
	if pl.catching.Load() {
		// OnFrame is taking catch-up pictures.
		if pl.caughtUp() {
			pl.settle()
		}
		return
	}
	for !pl.settled {
		f := p.Take()
		if f == nil {
			if pl.caughtUp() {
				pl.settle()
			}
			return
		}
		pl.advance(f)
	}
}

// caughtUp reports whether the stream has sent no picture for so long that
// the one in lead counts as the one at from.
func (pl *recPlayer) caughtUp() bool {
	wait := leadSettle
	if pl.target >= 0 {
		wait = leadLost
	}
	return pl.lead != nil && time.Since(pl.leadAt) >= wait
}

// advance places f: catch-up frames wait in lead; once past from, a paused
// seek shows the lead when Take dropped nothing between them (f follows
// lead's Seq), else f itself.
func (pl *recPlayer) advance(f *video.Frame) {
	at := pl.frameAt(f)
	switch {
	case pl.settled:
		pl.show(f, max(pl.pos, at))
	case at < pl.from:
		pl.keep(f)
		if pl.target >= 0 && f.PTS >= pl.target {
			pl.settle()
		}
	case pl.still && at > pl.from && pl.lead != nil && f.Seq == pl.lead.Seq+1:
		pl.settle()
	default:
		pl.lead, pl.settled = nil, true
		pl.show(f, at)
		if pl.still {
			pl.settle()
		}
	}
}

// settle shows the picture at from, and stops there when paused.
func (pl *recPlayer) settle() {
	if pl.lead != nil {
		pl.show(pl.lead, pl.from)
		pl.lead = nil
	}
	pl.settled = true
	pl.catching.Store(false)
	if pl.still {
		pl.still = false
		pl.stop()
	}
}

// cloneRecFrame copies f so it still holds after the player reuses the original.
func cloneRecFrame(f *video.Frame) *video.Frame {
	if f == nil {
		return nil
	}
	out := *f
	if f.YUV == nil {
		return &out
	}
	y := *f.YUV
	for i, p := range f.YUV.Planes {
		y.Planes[i] = append([]byte(nil), p...)
	}
	out.YUV = &y
	return &out
}

// keep holds f as the lead, the newest picture before from.
func (pl *recPlayer) keep(f *video.Frame) {
	pl.leadAt = time.Now()
	if !pl.still {
		pl.lead = f
		return
	}
	c := &pl.copies[0]
	if pl.shownCopy == 0 {
		c = &pl.copies[1]
	}
	if c == f.YUV {
		return
	}
	planes := c.Planes
	*c = *f.YUV
	for i, p := range f.YUV.Planes {
		c.Planes[i] = append(planes[i][:0], p...)
	}
	kept := *f
	kept.YUV = c
	pl.lead = &kept
}

// frameAt returns where in the recording f is.
func (pl *recPlayer) frameAt(f *video.Frame) time.Duration {
	if pl.first {
		// recording.Open counts PTS from the recording's start; a fake's
		// stream counting from where it opened starts near zero instead,
		// well before from.
		pl.first, pl.base = false, 0
		if pl.rebase && pl.from > 10*time.Second && f.PTS < pl.from-10*time.Second {
			pl.base = pl.from - f.PTS
		}
	}
	return max(0, min(pl.base+f.PTS, pl.rec.Length))
}

// show puts f on screen; at is the clock, which may sit past the picture's
// PTS while a paused seek holds the last frame before from.
func (pl *recPlayer) show(f *video.Frame, at time.Duration) {
	pl.bitmap = showPlanes(pl.bitmap, f.YUV)
	// Halved as the player draws it, once: a paused player shows no new
	// picture, and the planes stay the picture's until the next, as the
	// bitmap's must (keep writes the copy it does not show).
	pl.halves.next(f.YUV)
	pl.shownCopy = -1
	for i := range pl.copies {
		if f.YUV == &pl.copies[i] {
			pl.shownCopy = i
		}
	}
	w, h := f.Width, f.Height
	if f.Turn%2 == 1 {
		w, h = h, w
	}
	pl.picW, pl.picH, pl.turn = w, h, f.Turn
	pl.pos, pl.pic = at, max(0, min(pl.base+f.PTS, pl.rec.Length))
	// Defer signal writes off Draw when show is called from take during paint.
	// While playing, posSig advances on recordingView's 250ms timer so frames
	// never trigger per-frame reactive notifications; paused seeks sync here.
	syncPos := !pl.running() && !pl.scrubbing && pl.posSig.Peek() != at
	if !pl.hasPic.Peek() || pl.sizeSig.Peek() != [2]int{w, h} || syncPos {
		pl.a.post(func() {
			if pl.closed {
				return
			}
			pl.hasPic.Set(pl.bitmap != nil)
			pl.sizeSig.Set([2]int{pl.picW, pl.picH})
			if !pl.running() && !pl.scrubbing {
				pl.posSig.Set(pl.pos)
			}
		})
	}
}

// markAt returns the index of the last mark at or before at, or -1.
func (pl *recPlayer) markAt(at time.Duration) int {
	idx := -1
	for i, m := range pl.rec.Marks {
		if m.At <= at {
			idx = i
		}
	}
	return idx
}

// recordingView is the recording player: the phone's screen as the mirror
// shows it, Play and Pause, the time, and a timeline with a mark per step.
func (a *app) recordingView(t gateway.TaskView, pl *recPlayer) {
	c := mg.Current()
	// The time and the current step move on while playing.
	mg.Watch(pl.runningSig, func(on, _ bool) {
		if !on {
			return
		}
		var step func()
		var stop func()
		step = func() {
			if !pl.running() || pl.closed {
				return
			}
			if !pl.scrubbing {
				pl.posSig.Set(pl.pos)
			}
			stop = c.After(250*time.Millisecond, step)
		}
		stop = c.After(250*time.Millisecond, step)
		mg.OnCleanup(func() {
			if stop != nil {
				stop()
			}
		})
	})
	mg.Row().Style(s.Gap(sp5), s.Align(s.Start), s.Wrap(true)).Children(func() {
		kind := bezelAndroid
		for _, d := range a.devices.Peek() {
			if d.Info.ID == t.DeviceID {
				kind = bezelOf(d)
			}
		}
		// 440 high for a portrait phone; a turned one takes at most
		// recordingWide's width instead (bezel.go).
		const bezel = 7
		geom := mg.NewMemo(func() [6]float32 {
			sz := pl.sizeSig.Get()
			aspect := float32(9.0 / 19.5)
			if sz[0] > 0 && sz[1] > 0 {
				aspect = float32(sz[0]) / float32(sz[1])
			}
			w, h, sw, sh := fitBezel(aspect, recordingWide, 440, bezel)
			radius, inner := bezelRadius(kind, sw, sh, bezel)
			return [6]float32{w, h, sw, sh, radius, inner}
		})
		mg.Box().Label(locales.RecordingPlayerLabel(t.Title)).
			Style(s.NoShrink(true), s.Background(pal.phone), s.Padding(bezel),
				s.Width(func() s.Length { return s.Px(geom.Get()[0]) }),
				s.Height(func() s.Length { return s.Px(geom.Get()[1]) }),
				s.Radius(func() float32 { return geom.Get()[4] })).
			Children(func() {
				scr := mg.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip), s.Background(s.Hex("#000000")),
					s.Radius(func() float32 { return geom.Get()[5] }))
				scr.Draw(func(pt *mg.Painter, r mg.Rect) {
					pl.take(pt)
					inner := geom.Peek()[5]
					if pl.bitmap != nil {
						// Halved as often as the player's pixels need, as the
						// mirror draws it.
						bm, src := pl.halves.pictureFor(pl.bitmap, pl.turn, r, pt.Scale())
						pt.Clip(r, inner, func() { drawTurned(pt, bm, src, r, pl.turn) })
					}
					// What the step at this moment acted on, for a moment after
					// its mark. A step from before its screen's size was kept
					// has none on a recording made smaller, where its place
					// is unknown.
					if i := pl.markAt(pl.pos); i >= 0 && pl.picW > 0 {
						mk := pl.rec.Marks[i]
						if pl.pos-mk.At < 2*time.Second && mk.Step >= 0 && mk.Step < len(t.Steps) {
							st := t.Steps[mk.Step]
							known := st.Screen != (screen.Size{}) || max(pl.picW, pl.picH) > recording.Smaller.LongSide
							if !st.Target.Empty() && known {
								pt.Clip(r, inner, func() {
									drawOverlay(pt, r, overlay{on: true, step: st, kind: stepDone}, float32(pl.picW), float32(pl.picH), false)
								})
							}
						}
					}
				})
				mg.Effect(func() {
					pl.tick.Get()
					pl.hasPic.Get()
					scr.Repaint()
				})
				scr.Children(func() {
					mg.Show(func() bool { return pl.stateSig.Get() == "failed" }, func() {
						mg.Column().Style(recOverlay, s.Gap(8), s.Padding(20)).Children(func() {
							mg.Icon(icAlert).Style(s.FontSize(iconBig), s.TextColor(s.Hex("#f7a74e")))
							mg.Text(func() string {
								pl.stateSig.Get()
								return recordingError(pl.err)
							}).Style(s.FontSize(fsCaption), s.LineHeight(1.4), s.TextColor(s.Hex("#d0d0d8")), s.TextAlign(s.Center), s.MaxWidth(220))
						})
					}, func() {
						mg.Show(func() bool { return !pl.hasPic.Get() && pl.bitmap == nil }, func() {
							mg.Column().Style(recOverlay).Children(func() { spinner() })
						})
					})
				})
			})
		mg.Column().Style(s.Basis(220), s.Grow(1), s.MinWidth(0), s.Gap(4)).Label(locales.RecordingStepsLabel()).Children(func() {
			cur := mg.NewMemo(func() int { return pl.markAt(pl.posSig.Get()) })
			curSel := mg.NewSelector(cur)
			sectionLabel(locales.RecordingJumpHeading()).Style(s.MarginBottom(sp1))
			for i, mk := range pl.rec.Marks {
				i, mk := i, mk
				text := stepText(mk.Text)
				if mk.Step >= 0 && mk.Step < len(t.Steps) {
					text, _, _ = stepDisplay(t, mk.Step)
				}
				on := func() bool { return curSel.Is(i) }
				mg.ButtonBase().Label(locales.RecordingJumpTo(clock(mk.At), text)).
					Style(recMarkRow, s.When(on, s.Background(pal.bg3), s.Hover(s.Background(pal.bg3)))).
					OnClick(func() { pl.seek(mk.At) }).
					Children(func() {
						mg.Text(clock(mk.At)).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Width(40), s.NoShrink(true), s.FontFeatures("tnum"))
						mg.Text(text).Style(s.FontSize(fsBody), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.When(on, s.TextColor(pal.accentInk)))
					})
			}
			if len(pl.rec.Marks) == 0 {
				mg.Text(locales.RecordingNoMarks()).Style(secondary)
			}
		})
	})
	// Play, the timeline and the time.
	mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
		label := func() string {
			switch pl.stateSig.Get() {
			case "playing", "loading":
				return locales.RecordingPause()
			case "ended":
				return locales.RecordingPlayAgain()
			}
			return locales.RecordingPlay()
		}
		icon := func() *mg.SVG {
			if pl.runningSig() {
				return icPause
			}
			return icPlay
		}
		mg.ButtonBase().Style(buttonStyles[btnPrimary][0][0], s.Width(34), s.Padding(0)).Label(label).Tooltip(label).
			OnClick(func() {
				if pl.running() {
					pl.pause()
				} else {
					pl.resume()
				}
			}).Children(func() { mg.Icon(icon).Style(s.FontSize(iconBody)) })
		a.recordingTimeline(t, pl).Style(s.Grow(1), s.MinWidth(0))
		mg.Text(func() string { return clock(pl.posSig.Get()) + " / " + clock(pl.rec.Length) }).
			Style(secondary, s.NoShrink(true), s.FontFeatures("tnum"))
	})
}

var (
	recOverlay = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center))
	recMarkRow = s.Of(s.Padding(6, 10, 6, rowInset), s.Radius(rControl), s.Gap(10), s.Align(s.Center), s.Justify(s.Start),
		s.Width(s.Fill), s.TextColor(pal.ink), fade, s.Hover(s.Background(pal.bg3.Mix(pal.bg2, 0.5))))
)

// recordingTimeline is the recording's length with a mark per step, larger
// where the person was asked; a click jumps there.
func (a *app) recordingTimeline(t gateway.TaskView, pl *recPlayer) mg.Element {
	length := max(pl.rec.Length, time.Millisecond)
	var bar mg.Element
	bar = mg.Box().Style(s.Height(30), s.Cursor(s.CursorPointer)).Focusable().Role(mg.RoleSlider).Label(locales.RecordingPosition()).
		Range(0, length.Seconds(), func() float64 { return pl.posSig.Get().Seconds() }).
		OnPointer(func(ev mg.PointerEvent) {
			w := bar.Bounds().W
			switch ev.Kind {
			case mg.PointerPress:
				if ev.Button == 0 && w > 0 {
					pl.scrubbing = true
					pl.scrubTo = recordingAt(ev.X, w, length)
					pl.posSig.Set(pl.scrubTo)
					pl.bump()
				}
			case mg.PointerMove:
				if pl.scrubbing && w > 0 {
					pl.scrubTo = recordingAt(ev.X, w, length)
					pl.posSig.Set(pl.scrubTo)
					pl.bump()
				}
			case mg.PointerCancel:
				if pl.scrubbing {
					pl.scrubbing = false
					pl.posSig.Set(pl.pos)
					pl.bump()
				}
			case mg.PointerRelease:
				if pl.scrubbing {
					if w > 0 {
						pl.scrubTo = recordingAt(ev.X, w, length)
					}
					pl.seek(pl.scrubTo)
				}
			}
		}).
		OnShortcut(0, mg.KeyLeft, func() { pl.seek(pl.pos - 5*time.Second) }).
		OnShortcut(0, mg.KeyRight, func() { pl.seek(pl.pos + 5*time.Second) })
	bar.Draw(func(pt *mg.Painter, r mg.Rect) {
		y := r.Y + r.H/2
		pt.Fill(mg.Rect{X: r.X, Y: y - 2, W: r.W, H: 4}, pal.bg3, 2)
		done := r.W * float32(float64(pl.shownPos())/float64(length))
		pt.Fill(mg.Rect{X: r.X, Y: y - 2, W: done, H: 4}, pal.accent, 2)
		for _, mk := range pl.rec.Marks {
			x := r.X + r.W*float32(float64(mk.At)/float64(length))
			size, col := float32(8), pal.ink3
			if mk.Step >= 0 && mk.Step < len(t.Steps) && kindOf(t, mk.Step) == stepYou {
				size, col = 12, pal.ink
			}
			var ring, d mg.Path
			ring.Circle(x, y, size/2+2)
			pt.FillPath(&ring, pal.bg2)
			d.Circle(x, y, size/2)
			pt.FillPath(&d, col)
		}
		var head mg.Path
		head.Circle(r.X+done, y, 7)
		pt.FillPath(&head, pal.accentBtn)
	})
	mg.Effect(func() {
		pl.posSig.Get()
		pl.tick.Get()
		bar.Repaint()
	})
	return bar
}

func recordingAt(x, width float32, length time.Duration) time.Duration {
	if width <= 0 {
		return 0
	}
	frac := max(0, min(x/width, 1))
	return time.Duration(float64(length) * float64(frac))
}

func recordingError(err error) string {
	switch {
	case err == nil:
		return locales.RecordingEnded()
	case errors.Is(err, driver.ErrUnsupported):
		return locales.RecordingUnsupported()
	case errors.Is(err, driver.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return locales.RecordingGone()
	case errors.Is(err, video.ErrNotFound):
		return err.Error()
	}
	return locales.RecordingPlayFailed(err.Error())
}

// --- video frame helpers (shared with mirror.go once S1 moves) ---

// drawTurned draws a picture into r, as large as it fits, turned turn
// quarter turns clockwise, which puts a phone's picture the right way up
// when the phone sends its display as mounted (an iPhone or iPad on iOS
// 27; driver.Packet.Turn). src is the part of bm that holds the picture,
// in bm's pixels, or empty for all of it: the picture halved (halvings)
// takes up the last row or column of an odd size only in part.
func drawTurned(pt *mg.Painter, bm *mg.Bitmap, src, r mg.Rect, turn int) {
	turn &= 3
	if turn == 0 {
		drawContained(pt, bm, src, r)
		return
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	in := r
	if turn%2 == 1 {
		// Drawn sideways into the box turned the other way, then turned.
		in = mg.Rect{X: cx - r.H/2, Y: cy - r.W/2, W: r.H, H: r.W}
	}
	pt.Transform(mg.Rotation(float32(90*turn)).Around(cx, cy), func() { drawContained(pt, bm, src, in) })
}

// drawContained draws the part src of bm, or all of it when src is empty,
// as large as it fits in box, in the middle, as Painter.Image does with
// Contain.
func drawContained(pt *mg.Painter, bm *mg.Bitmap, src, box mg.Rect) {
	if src.W <= 0 || src.H <= 0 {
		pt.Image(bm, box, mg.Contain)
		return
	}
	sc := min(box.W/src.W, box.H/src.H)
	w, h := src.W*sc, src.H*sc
	// On the screen's pixels, as Image places a bitmap, which ImageRegion
	// leaves to a transform.
	scale := pt.Scale()
	snap := func(v float32) float32 { return float32(math.Round(float64(v*scale))) / scale }
	x0, y0 := snap(box.X+(box.W-w)/2), snap(box.Y+(box.H-h)/2)
	x1, y1 := snap(box.X+(box.W+w)/2), snap(box.Y+(box.H+h)/2)
	pt.ImageRegion(bm, src, mg.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, mg.ImageOptions{})
}

// mirrorHalvings is the most times a mirror, or the recording player,
// halves its picture: 32 times smaller, as a 4K screen in a tile of All
// phones.
const mirrorHalvings = 5

// mirrorLevel returns how many times to halve a w×h picture, which turn
// quarter turns put the right way up, for a surface that shows it in a box
// of bw×bh DIPs, as large as it fits, at scale pixels a DIP.
func mirrorLevel(w, h, turn int, bw, bh, scale float32) int {
	if turn&1 == 1 {
		w, h = h, w
	}
	if w <= 0 || h <= 0 || bw <= 0 || bh <= 0 || scale <= 0 {
		return 0
	}
	shrink := 1 / (min(bw/float32(w), bh/float32(h)) * scale)
	if shrink < 2 {
		return 0
	}
	return min(int(math.Log2(float64(shrink))), mirrorHalvings)
}

// halvings are a picture of video halved once and more, for the surfaces
// that show it at half its size or less (mirrorLevel): a mirror's, which
// its surfaces share, and the recording player's.
type halvings struct {
	pic    *video.YUV // the picture, as its own bitmap shows it; nil for none
	n      uint64     // counts the pictures: pic is picture n
	levels [mirrorHalvings]pictureHalf
}

type pictureHalf struct {
	planes [2]video.YUV
	cur    int    // the planes of picture pic
	pic    uint64 // the picture (halvings.n) planes[cur] holds, 0 for none
	bitmap *mg.Bitmap
	shows  int    // the planes the bitmap shows
	shown  uint64 // the picture it shows, 0 for none
}

func (h *halvings) next(pic *video.YUV) {
	h.pic = pic
	h.n++
}

func (h *halvings) pictureFor(full *mg.Bitmap, turn int, r mg.Rect, scale float32) (*mg.Bitmap, mg.Rect) {
	pic := h.pic
	if pic == nil {
		return full, mg.Rect{}
	}
	k := mirrorLevel(pic.Width, pic.Height, turn, r.W, r.H, scale)
	if k == 0 {
		return full, mg.Rect{}
	}
	l := &h.levels[k-1]
	if l.shown != h.n {
		l.bitmap = showPlanes(l.bitmap, h.halved(k))
		l.shows, l.shown = l.cur, h.n
	}
	n := float32(int(1) << k)
	return l.bitmap, mg.Rect{W: float32(pic.Width) / n, H: float32(pic.Height) / n}
}

func (h *halvings) halved(k int) *video.YUV {
	if k == 0 {
		return h.pic
	}
	l := &h.levels[k-1]
	if l.pic != h.n {
		src := h.halved(k - 1)
		into := 0
		if l.bitmap != nil {
			into = 1 - l.shows
		}
		video.Halve(&l.planes[into], src)
		l.cur, l.pic = into, h.n
	}
	return &l.planes[l.cur]
}

// showPlanes shows a picture's planes in bm, made for the first one, and
// returns it. MyGo's renderers convert and scale the planes as they draw
// them, so a picture costs the CPU no more than the decoder's copy.
func showPlanes(bm *mg.Bitmap, pic *video.YUV) *mg.Bitmap {
	img := mg.YUVImage{Format: mg.I420, Width: pic.Width, Height: pic.Height,
		Planes: pic.Planes, Strides: pic.Strides, Matrix: mg.BT601, FullRange: pic.FullRange}
	if pic.NV12 {
		img.Format = mg.NV12
	}
	switch pic.Matrix {
	case video.BT709:
		img.Matrix = mg.BT709
	case video.BT2020:
		img.Matrix = mg.BT2020
	}
	if bm == nil {
		bm = mg.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	}
	bm.UpdateYUV(&img)
	return bm
}

// --- export ---

// exportHistory writes tasks (all finished ones when ids is empty) into a
// new folder on the Desktop as an HTML report and JSON, through the
// gateway when it exports, and shows the report in the Finder.
func (a *app) exportHistory(ids []string, name string) {
	exp, gw := a.api.(historyExporter)
	var known []gateway.TaskView
	for _, t := range a.history.Peek() {
		for _, id := range ids {
			if t.ID == id {
				known = append(known, t)
			}
		}
	}
	a.async.Go(func() {
		// No time limit: all of a long history, with its recordings on a
		// slow disk, can take many minutes.
		ctx := a.ctx
		base, err := a.exportTo()
		var dir, path string
		if err == nil {
			now := time.Now()
			dir = filepath.Join(base, freeName(base, locales.ExportFolderName(fileName(name), now.Format("2006-01-02"), now.Format("15.04.05"))))
			err = os.MkdirAll(dir, 0o755)
		}
		if err == nil && gw {
			path, err = exp.ExportHistory(ctx, ids, dir)
		}
		if (err == nil && !gw) || errors.Is(err, driver.ErrUnsupported) {
			path, err = a.exportHere(ctx, ids, known, dir)
		}
		a.post(func() {
			if err != nil {
				a.toast(locales.ExportFailed(err.Error()))
				return
			}
			a.toast(locales.ExportDone(filepath.Base(dir), filepath.Base(base)))
			if a.reveal != nil {
				a.reveal(path)
			}
		})
	})
}

// exportHere writes the report itself, for a gateway that does not.
func (a *app) exportHere(ctx context.Context, ids []string, known []gateway.TaskView, dir string) (string, error) {
	tasks := known
	if len(ids) == 0 || len(known) < len(ids) {
		all, err := a.api.History(ctx, gateway.HistoryQuery{})
		if err != nil {
			return "", err
		}
		tasks = all
		if len(ids) > 0 {
			want := map[string]bool{}
			for _, id := range ids {
				want[id] = true
			}
			tasks = tasks[:0:0]
			for _, t := range all {
				if want[t.ID] {
					tasks = append(tasks, t)
				}
			}
		}
	}
	data, err := json.MarshalIndent(tasks, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "report.html")
	return path, os.WriteFile(path, []byte(reportHTML(tasks)), 0o644)
}

// freeName returns name, or name with a number, so it names nothing in dir
// yet. A folder it cannot look into gets name, for MkdirAll to report.
func freeName(dir, name string) string {
	try := name
	for i := 2; i < 100; i++ {
		if _, err := os.Stat(filepath.Join(dir, try)); err != nil {
			return try
		}
		try = fmt.Sprintf("%s %d", name, i)
	}
	return try
}
