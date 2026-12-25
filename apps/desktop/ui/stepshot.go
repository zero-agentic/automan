package ui

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg" // step screenshots are JPEG
	_ "image/png"
	"os"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
)

// Step screenshots: the gateway keeps a picture before and after each step
// of an agent's, which the thread and Activity show under a step, and
// Activity's replay large. They load off the main thread the first time a
// view shows one, and let their pixels go once no view showed them for
// mediaKeep.

// shotNow is a step screenshot as it stands: its picture once loaded.
type shotNow struct {
	pic     *mg.Bitmap
	w, h    int
	loading bool
}

// mediaEntry is a step screenshot, loaded once, and how many views show it.
type mediaEntry struct {
	now    *mg.Signal[shotNow]
	uses   int
	usedAt time.Time
}

// mediaCache is the step screenshots loaded, by media id.
type mediaCache struct {
	entries map[string]*mediaEntry
	sweep   bool // a sweep is due (mediaKeep)
}

// mediaKeep is how long a step screenshot no view shows stays loaded. A task
// looked at again soon shows its screenshots at once; the ones left behind
// let their pixels go, megabytes each, rather than pile up over a day of
// tasks.
const mediaKeep = 30 * time.Second

// hasShots reports whether the gateway gives step screenshots.
func (a *app) hasShots() bool {
	_, ok := a.api.(mediaPather)
	return ok
}

// useMedia is a step screenshot by its media id, which the component making
// it shows: loaded in the background the first time. nil for no id, or a
// gateway without screenshots.
func (a *app) useMedia(id string) *mediaEntry {
	mp, ok := a.api.(mediaPather)
	if id == "" || !ok {
		return nil
	}
	m := &a.media
	e, ok := m.entries[id]
	if !ok {
		if m.entries == nil {
			m.entries = map[string]*mediaEntry{}
		}
		e = &mediaEntry{now: mg.NewSignal(shotNow{loading: true})}
		m.entries[id] = e
		a.async.Go(func() {
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
			defer cancel()
			var img image.Image
			path, err := mp.MediaPath(ctx, id)
			if err == nil {
				var data []byte
				if data, err = os.ReadFile(path); err == nil {
					img, _, err = image.Decode(bytes.NewReader(data))
				}
			}
			a.post(func() {
				if err != nil {
					e.now.Set(shotNow{})
					return
				}
				b := img.Bounds()
				e.now.Set(shotNow{pic: mg.NewBitmap(img), w: b.Dx(), h: b.Dy()})
			})
		})
	}
	e.uses++
	mg.OnCleanup(func() {
		e.uses--
		e.usedAt = time.Now()
		a.sweepMediaLater()
	})
	return e
}

// sweepMediaLater lets go of the screenshots no view showed for mediaKeep,
// once mediaKeep has passed, unless a sweep is due already.
func (a *app) sweepMediaLater() {
	if a.media.sweep {
		return
	}
	a.media.sweep = true
	time.AfterFunc(mediaKeep, func() { a.post(a.sweepMedia) })
}

func (a *app) sweepMedia() {
	m := &a.media
	m.sweep = false
	for id, e := range m.entries {
		if e.uses == 0 && time.Since(e.usedAt) >= mediaKeep {
			delete(m.entries, id)
		}
	}
	for _, e := range m.entries {
		if e.uses == 0 {
			a.sweepMediaLater()
			return
		}
	}
}

// forgetMedia lets go of screenshots that are gone, as their task was
// deleted.
func (a *app) forgetMedia(ids ...string) {
	for _, id := range ids {
		if e := a.media.entries[id]; e != nil && e.uses == 0 {
			delete(a.media.entries, id)
		}
	}
}

// shotOf is the picture that shows a step best, the one after it, else
// the one before; loading while one of them still loads.
func (a *app) shotOf(before, after string) func() shotNow {
	entries := []*mediaEntry{a.useMedia(after), a.useMedia(before)}
	return func() shotNow {
		loading := false
		for _, e := range entries {
			if e == nil {
				continue
			}
			v := e.now.Get()
			if v.pic != nil {
				return v
			}
			loading = loading || v.loading
		}
		return shotNow{loading: loading}
	}
}

// shotScale is screenshot pixels per screen pixel, to place the target of a
// step without its screen's size (StepView.Screen) on its screenshot. The
// gateway scales screenshots down by a whole factor, which the live mirror's
// picture size gives; 0 when unknown.
func (a *app) shotScale(deviceID string, picH int) float32 {
	m := a.phone.mirrors[deviceID]
	if m == nil || picH == 0 {
		return 0
	}
	sh := m.shape.Peek()
	if sh.h == 0 {
		return 0
	}
	k := max(1, int(float32(sh.h)/float32(picH)+0.5))
	return 1 / float32(k)
}

// shotView is a step's screenshot, h high, its picture as wide as it is
// with the step's target outlined when it can be placed, or what says why
// there is none: the sketch of a phone in col where it is too narrow for
// words.
func (a *app) shotView(deviceID string, st gateway.StepView, h float32, label, col string) mg.Element {
	shot := a.shotOf(st.Before, st.After)
	// A thumbnail's corners are a phone's at its size.
	rad := float32(10)
	if h < 120 {
		rad = 5
	}
	box := mg.Box().Style(s.NoShrink(true))
	box.Children(func() {
		mg.DynamicOn(func() bool { return shot().pic != nil }, func(has bool) {
			if !has {
				w := h * 9 / 19.5
				// A thumbnail is too narrow for words, which Chinese would stack
				// a character a line: it shows the sketch an agent's step has
				// where there is no picture.
				if w < 60 {
					stepThumb(col, h)
					return
				}
				mg.Box().Style(s.Width(w), s.Height(h), s.Radius(rad), s.BorderWidth(1), s.BorderColor(pal.line2), s.Background(pal.bg2),
					s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					mg.Text(func() string {
						if shot().loading {
							return locales.ShotLoading()
						}
						return locales.ShotNone()
					}).Style(caption, s.TextColor(pal.ink3), s.TextAlign(s.Center))
				})
				return
			}
			pic := mg.Box().Label(label).Style(s.Height(h), s.Radius(rad), s.BorderWidth(1), s.BorderColor(pal.line2), s.Overflow(s.Clip),
				s.Background(s.Hex("#000000")),
				s.Width(func() s.Length { v := shot(); return s.Px(h * float32(v.w) / float32(max(v.h, 1))) }))
			pic.Draw(func(pt *mg.Painter, r mg.Rect) {
				if v := mg.Untrack(shot); v.pic != nil {
					pt.Clip(r, rad, func() {
						pt.Image(v.pic, r, mg.Contain)
						// Thumbnails are too small for the outline to say anything.
						k := float32(1)
						if st.Screen == (screen.Size{}) {
							k = a.shotScale(deviceID, v.h)
						}
						if k > 0 && !st.Target.Empty() && h >= 120 {
							drawOverlay(pt, r, overlay{on: true, step: st, kind: stepDone}, float32(v.w)/k, float32(v.h)/k, true)
						}
					})
				}
			})
			mg.Effect(func() {
				shot()
				pic.Repaint()
			})
		})
	})
	return box
}

// stepThumb is the small phone sketch beside an agent's step, h high,
// where there is no screenshot to show: the app's color at the top, a few
// lines under it.
func stepThumb(col string, h float32) mg.Element {
	w := float32(int(h*9/19.5 + 0.5))
	return mg.Box().Style(s.Width(w), s.Height(h), s.NoShrink(true), s.Radius(5), s.BorderWidth(1), s.BorderColor(pal.line2),
		s.Background(pal.card), s.Overflow(s.Clip)).Draw(func(pt *mg.Painter, r mg.Rect) {
		pt.Fill(mg.Rect{X: r.X, Y: r.Y, W: r.W, H: 8}, s.Hex(col), 0)
		pt.Fill(mg.Rect{X: r.X + 4, Y: r.Y + 13, W: r.W - 8, H: 3}, pal.line2, 1.5)
		pt.Fill(mg.Rect{X: r.X + 4, Y: r.Y + 19, W: r.W - 11, H: 3}, pal.line2, 1.5)
		pt.Fill(mg.Rect{X: r.X + 4, Y: r.Y + r.H - 11, W: r.W - 8, H: 6}, pal.bg3, 2)
	})
}
