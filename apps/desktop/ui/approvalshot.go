package ui

import (
	"math"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
)

// An approval's screenshot answers "on which screen does the agent want to
// do what": the whole screen, small, with the target marked, so the person
// knows the app and the page, beside the part around the target, large
// enough to read its words. A swipe shows as an arrow from where the
// finger goes down. A click shows the screenshot larger: in a window
// beside the floating panel, or over the main window.

const (
	figureGap = 10 // between the whole screen and the zoom
	// lensMin is the narrowest zoom beside a portrait screen.
	lensMin = 150
)

// The screenshot on a Needs you card, whose words are 260 DIPs wide: as in
// the floating panel, smaller.
const (
	cardFigureW = 260
	cardFigure  = 150 // a portrait screen's
	cardWide    = 130 // a landscape screen's at most
	cardLens    = 80  // the zoom under a landscape screen
)

// shotMarks are what an approval marks on its screenshot, in its pixels:
// the element the action targets, where the finger goes down and, for a
// swipe, where it lifts; for a pinch, the second finger's too; for a drag
// that stops on the way, every point it goes through.
type shotMarks struct {
	target      screen.Rect
	point, to   screen.Point
	point2, to2 screen.Point
	path        []screen.Point
}

func marksOf(n gateway.NeedView) shotMarks {
	return shotMarks{target: n.Target, point: n.Point, to: n.To, point2: n.Point2, to2: n.To2, path: n.Path}
}

// swipe reports a finger that moves: a swipe's, a drag's or a pinch's.
func (m shotMarks) swipe() bool {
	return m.to != (screen.Point{}) && m.to != m.point || len(m.path) > 2
}

// route is the points the first finger goes through, from where it goes
// down to where it lifts.
func (m shotMarks) route() []screen.Point {
	if len(m.path) > 1 {
		return m.path
	}
	return []screen.Point{m.point, m.to}
}

func (m shotMarks) pinch() bool { return m.point2 != (screen.Point{}) }

func (m shotMarks) touch() bool { return m.point != (screen.Point{}) }

// outlined returns the target to outline on an iw × ih screenshot: none
// where it covers so much of the screen that an outline says nothing, as
// the list under a swipe or a picture the agent taps on, which show the
// touch instead.
func (m shotMarks) outlined(iw, ih int) (screen.Rect, bool) {
	if m.target.Empty() {
		return screen.Rect{}, false
	}
	area := float64(m.target.W) * float64(m.target.H)
	limit := 0.4
	if m.swipe() {
		limit = 0.15
	}
	if (m.touch() || m.swipe()) && area > limit*float64(iw)*float64(ih) {
		return screen.Rect{}, false
	}
	return m.target, true
}

// focus is the part of the screen the zoom shows: the target, where the
// finger goes down, or the whole swipe. ok is false when the action has
// no position, as a key or opening an app.
func (m shotMarks) focus(iw, ih int) (r screen.Rect, ok bool) {
	switch {
	case m.swipe():
		x0, x1 := min(m.point.X, m.to.X), max(m.point.X, m.to.X)
		y0, y1 := min(m.point.Y, m.to.Y), max(m.point.Y, m.to.Y)
		for _, q := range m.path {
			x0, x1 = min(x0, q.X), max(x1, q.X)
			y0, y1 = min(y0, q.Y), max(y1, q.Y)
		}
		if m.pinch() {
			x0, x1 = min(x0, m.point2.X, m.to2.X), max(x1, m.point2.X, m.to2.X)
			y0, y1 = min(y0, m.point2.Y, m.to2.Y), max(y1, m.point2.Y, m.to2.Y)
		}
		return screen.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
	case !m.target.Empty():
		if t, ok := m.outlined(iw, ih); ok {
			return t, true
		}
	}
	if m.touch() {
		return screen.Rect{X: m.point.X - 24, Y: m.point.Y - 24, W: 48, H: 48}, true
	}
	return screen.Rect{}, false
}

// pxPerPt is about how many of an iw × ih screenshot's pixels make a
// point of the phone's own interface: phones are about 400 points across
// and tablets, wider for their length, about 800.
func pxPerPt(iw, ih int) float32 {
	short, long := float32(min(iw, ih)), float32(max(iw, ih))
	if short <= 0 {
		return 1
	}
	pts := float32(400)
	if short/long >= 0.6 {
		pts = 800
	}
	return max(1, short/pts)
}

// zoomOn returns the part of an iw × ih screenshot that a box of bw × bh
// DIPs shows of m, and its scale in DIPs a pixel: a little smaller than
// the phone shows it, zoomed out to show the target whole while its words
// still read, as far as the screenshot's whole width. A target too large
// for that shows around where the finger goes down. The part is within
// the screenshot, which fills the box.
func zoomOn(iw, ih int, m shotMarks, bw, bh float32) (mg.Rect, float32) {
	f, _ := m.focus(iw, ih)
	px := pxPerPt(iw, ih)
	want, floor := 0.85/px, 0.55/px
	fw, fh := float32(f.W), float32(f.H)
	mx, my := max(10*px, 0.08*fw), max(16*px, 0.5*fh)
	fitW, fitH := bw/(fw+2*mx), bh/(fh+2*my)
	s := min(want, fitW)
	if s < 0.75*floor {
		s = floor // too wide to read whole: around the finger
	}
	if fitH >= floor {
		s = min(s, fitH)
	}
	s = max(s, bw/float32(iw), bh/float32(ih))
	cx, cy := float32(f.X)+fw/2, float32(f.Y)+fh/2
	cut := fw*s > bw || fh*s > bh
	switch {
	case cut && m.swipe():
		// Where the finger goes down, and some of the way it goes.
		dx, dy := float32(m.to.X-m.point.X), float32(m.to.Y-m.point.Y)
		l := float32(math.Hypot(float64(dx), float64(dy)))
		shift := min(l, 0.3*min(bw, bh)/s)
		cx, cy = float32(m.point.X)+dx/l*shift, float32(m.point.Y)+dy/l*shift
	case cut && m.touch():
		if fw*s > bw {
			cx = float32(m.point.X)
		}
		if fh*s > bh {
			cy = float32(m.point.Y)
		}
	}
	rw, rh := bw/s, bh/s
	x := clampF(cx-rw/2, 0, float32(iw)-rw)
	y := clampF(cy-rh/2, 0, float32(ih)-rh)
	return mg.Rect{X: x, Y: y, W: rw, H: rh}, s
}

// figureHeight is the natural height of the figure for an iw × ih
// screenshot at width w: tall DIPs for a portrait screen, beside its
// zoom; a landscape screen across the width, at most wideMax high, with a
// zoom low DIPs high under it.
func figureHeight(w, tall, wideMax, low float32, iw, ih int, zoom bool) float32 {
	if iw <= 0 || ih <= 0 {
		return tall
	}
	a := float32(iw) / float32(ih)
	if a < 0.8 {
		return tall
	}
	h := min(w/a, wideMax)
	if zoom {
		h += figureGap + low
	}
	return h
}

// shotLayout splits the figure's box r between the whole screen and the
// zoom: side by side for a portrait screen, the zoom under a landscape
// one. Without a zoom the screen shows alone, in the middle.
func shotLayout(r mg.Rect, iw, ih int, zoom bool) (whole, lens mg.Rect) {
	if iw <= 0 || ih <= 0 || r.W <= 0 || r.H <= 0 {
		return mg.Rect{}, mg.Rect{}
	}
	a := float32(iw) / float32(ih)
	fit := func(box mg.Rect) mg.Rect {
		w, h := box.W, box.W/a
		if h > box.H {
			w, h = box.H*a, box.H
		}
		return mg.Rect{X: box.X + (box.W-w)/2, Y: box.Y + (box.H-h)/2, W: w, H: h}
	}
	if !zoom {
		return fit(r), mg.Rect{}
	}
	if a < 0.8 {
		w := min(r.H*a, r.W-figureGap-lensMin)
		whole = fit(mg.Rect{X: r.X, Y: r.Y, W: w, H: r.H})
		whole.X = r.X
		lens = mg.Rect{X: whole.X + whole.W + figureGap, Y: r.Y, H: r.H}
		lens.W = r.X + r.W - lens.X
		return whole, lens
	}
	low := max(r.H*0.32, min(96, r.H*0.42))
	whole = fit(mg.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H - figureGap - low})
	whole.Y = r.Y
	lens = mg.Rect{X: r.X, Y: whole.Y + whole.H + figureGap, W: r.W}
	lens.H = r.Y + r.H - lens.Y
	return whole, lens
}

// approvalFigure draws the approval's screenshot, which n must have,
// across its parent's width: the whole screen with the target marked, and
// the part around it zoomed. The caller sets its height. With open it is a
// button that shows the screenshot larger.
func (a *app) approvalFigure(n gateway.NeedView, open func()) mg.Element {
	bm := mg.NewBitmap(n.Screenshot)
	iw, ih := bm.Size()
	m := marksOf(n)
	_, zoom := m.focus(iw, ih)
	var fig mg.Element
	if open != nil {
		fig = mg.ButtonBase().Style(s.Cursor(s.CursorPointer)).Tooltip(locales.ShotEnlarge()).OnClick(open)
	} else {
		fig = mg.Box()
	}
	return fig.Style(s.Width(s.Fill)).Label(locales.PanelShotLabel(n.DeviceName)).Draw(func(pt *mg.Painter, r mg.Rect) {
		if iw == 0 || ih == 0 {
			return
		}
		hovered := open != nil && pt.Hovered()
		all := mg.Rect{W: float32(iw), H: float32(ih)}
		if !zoom {
			// The screen alone, on a tray across the figure, the mark in
			// the tray's corner.
			pt.Fill(r, shotTray, 12)
			whole, _ := shotLayout(mg.Rect{X: r.X + 8, Y: r.Y + 8, W: r.W - 16, H: r.H - 16}, iw, ih, false)
			drawScreen(pt, bm, whole, all, m, iw, ih, shotThumb)
			if open != nil {
				drawEnlarge(pt, r, mg.Rect{X: r.X, Y: r.Y}, hovered)
			}
			return
		}
		whole, lens := shotLayout(r, iw, ih, true)
		drawScreen(pt, bm, whole, all, m, iw, ih, shotThumb)
		src, _ := zoomOn(iw, ih, m, lens.W, lens.H)
		drawScreen(pt, bm, lens, src, m, iw, ih, shotLens)
		if open != nil {
			// In the corner away from the target, so as not to hide it.
			f, _ := m.focus(iw, ih)
			s := lens.W / src.W
			at := mg.Rect{X: lens.X + (float32(f.X)-src.X)*s, Y: lens.Y + (float32(f.Y)-src.Y)*s, W: float32(f.W) * s, H: float32(f.H) * s}
			drawEnlarge(pt, lens, at, hovered)
		}
	})
}

// shotMode is how large a screenshot draws: the whole screen beside the
// zoom, the zoom, or the large view.
type shotMode int

const (
	shotThumb shotMode = iota
	shotLens
	shotLarge
)

var (
	// shotTray is the tray a screenshot without a zoom sits on, and
	// shotEdge the line round a screenshot.
	shotTray = s.LightDark(s.RGBA(60, 40, 10, 0.06), s.RGBA(255, 255, 255, 0.05))
	shotEdge = s.LightDark(s.RGBA(0, 0, 0, 0.14), s.RGBA(255, 255, 255, 0.16))
	shotHalo = s.RGBA(255, 255, 255, 0.92)
)

// drawScreen draws the part src of the screenshot into dst, rounded, with
// its marks: marks that show at a thumbnail's size, and in the zoom what
// is around the target dimmed.
func drawScreen(pt *mg.Painter, bm *mg.Bitmap, dst, src mg.Rect, m shotMarks, iw, ih int, mode shotMode) {
	if dst.W <= 0 || dst.H <= 0 {
		return
	}
	rad := float32(10)
	if mode == shotThumb {
		rad = min(10, dst.W*0.09)
	}
	pt.Shadow(dst, rad, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.16))
	pt.Clip(dst, rad, func() {
		pt.Fill(dst, s.Hex("#000000"), rad)
		pt.ImageRegion(bm, src, dst)
		drawMarks(pt, dst, src, m, iw, ih, mode)
	})
	pt.Border(dst, shotEdge, 1, rad)
}

// drawMarks marks m on a picture of the screenshot's part src drawn into
// dst: the target outlined, a touch without one as a ring, a swipe as an
// arrow from where the finger goes down, a drag as an arrow through its
// stops, and a pinch as two arrows.
func drawMarks(pt *mg.Painter, dst, src mg.Rect, m shotMarks, iw, ih int, mode shotMode) {
	thumb := mode == shotThumb
	sc := dst.W / src.W
	at := func(x, y int) (float32, float32) {
		return dst.X + (float32(x)-src.X)*sc, dst.Y + (float32(y)-src.Y)*sc
	}
	accent := pal.ovl
	width, pad, least := float32(2.5), float32(5), float32(0)
	if thumb {
		width, pad, least = 2, 2.5, 12
	}
	t, outline := m.outlined(iw, ih)
	if outline {
		x, y := at(t.X, t.Y)
		box := mg.Rect{X: x - pad, Y: y - pad, W: float32(t.W)*sc + 2*pad, H: float32(t.H)*sc + 2*pad}
		if box.W < least {
			box.X, box.W = box.X-(least-box.W)/2, least
		}
		if box.H < least {
			box.Y, box.H = box.Y-(least-box.H)/2, least
		}
		rad := min(14, box.H/2, box.W/2)
		if mode == shotLens && !m.swipe() {
			dimAround(pt, dst, box, rad)
		}
		// A target the zoom cuts through, as a wide button, shows by the
		// dimming alone: an outline would be two lines across.
		through := (box.X < dst.X && box.X+box.W > dst.X+dst.W) || (box.Y < dst.Y && box.Y+box.H > dst.Y+dst.H)
		if !through {
			pt.Border(grow(box, 1.5), shotHalo, width+3, rad+1.5)
			pt.Border(box, accent, width, rad)
		}
	}
	switch {
	case m.swipe():
		var route []mg.Point
		for _, q := range m.route() {
			x, y := at(q.X, q.Y)
			route = append(route, mg.Point{X: x, Y: y})
		}
		drawArrow(pt, route, thumb, accent, shotHalo)
		if m.pinch() {
			x0, y0 := at(m.point2.X, m.point2.Y)
			x1, y1 := at(m.to2.X, m.to2.Y)
			drawArrow(pt, []mg.Point{{X: x0, Y: y0}, {X: x1, Y: y1}}, thumb, accent, shotHalo)
		}
	case m.touch() && !outline:
		x, y := at(m.point.X, m.point.Y)
		ring, dotR := float32(16), float32(3.5)
		if thumb {
			ring, dotR = 6, 2
		}
		var o, in mg.Path
		o.Circle(x, y, ring)
		pt.StrokePath(&o, width+3, shotHalo)
		pt.StrokePath(&o, width, accent)
		in.Circle(x, y, dotR+1.5)
		pt.FillPath(&in, shotHalo)
		var d mg.Path
		d.Circle(x, y, dotR)
		pt.FillPath(&d, accent)
	}
}

func grow(r mg.Rect, d float32) mg.Rect {
	return mg.Rect{X: r.X - d, Y: r.Y - d, W: r.W + 2*d, H: r.H + 2*d}
}

// dimAround darkens r outside the rounded box hole, so the target stands
// out.
func dimAround(pt *mg.Painter, r, hole mg.Rect, rad float32) {
	var path mg.Path
	path.MoveTo(r.X, r.Y).LineTo(r.X+r.W, r.Y).LineTo(r.X+r.W, r.Y+r.H).LineTo(r.X, r.Y+r.H).Close()
	// The hole, the other way round: non-zero winding leaves it out.
	k := rad * 0.5523
	x0, y0, x1, y1 := hole.X, hole.Y, hole.X+hole.W, hole.Y+hole.H
	path.MoveTo(x0+rad, y0)
	path.CubeTo(x0+rad-k, y0, x0, y0+rad-k, x0, y0+rad)
	path.LineTo(x0, y1-rad)
	path.CubeTo(x0, y1-rad+k, x0+rad-k, y1, x0+rad, y1)
	path.LineTo(x1-rad, y1)
	path.CubeTo(x1-rad+k, y1, x1, y1-rad+k, x1, y1-rad)
	path.LineTo(x1, y0+rad)
	path.CubeTo(x1, y0+rad-k, x1-rad+k, y0, x1-rad, y0)
	path.Close()
	pt.FillPath(&path, s.RGBA(0, 0, 0, 0.14))
}

// drawArrow draws a finger's way: a dot where it goes down, a line
// through the points between, and a head where it lifts.
func drawArrow(pt *mg.Painter, route []mg.Point, thumb bool, accent, halo s.Color) {
	var pts []mg.Point
	for _, q := range route {
		if n := len(pts); n == 0 || math.Hypot(float64(q.X-pts[n-1].X), float64(q.Y-pts[n-1].Y)) >= 1 {
			pts = append(pts, q)
		}
	}
	if len(pts) < 2 {
		return
	}
	x0, y0 := pts[0].X, pts[0].Y
	x1, y1 := pts[len(pts)-1].X, pts[len(pts)-1].Y
	px, py := pts[len(pts)-2].X, pts[len(pts)-2].Y // where the last leg starts
	dx, dy := x1-px, y1-py
	l := float32(math.Hypot(float64(dx), float64(dy)))
	ux, uy := dx/l, dy/l
	width, head, dot := float32(3.5), float32(15), float32(7)
	if thumb {
		width, head, dot = 2, 7, 3.5
	}
	head = min(head, l*0.6)
	bx, by := x1-ux*head, y1-uy*head // the head's base
	var line mg.Path
	line.MoveTo(x0, y0)
	for _, q := range pts[1 : len(pts)-1] {
		line.LineTo(q.X, q.Y)
	}
	line.LineTo(bx+ux*1, by+uy*1)
	pt.StrokePath(&line, width+3, halo)
	var tip mg.Path
	wing := head * 0.62
	tip.MoveTo(x1, y1).LineTo(bx-uy*wing, by+ux*wing).LineTo(bx+uy*wing, by-ux*wing).Close()
	pt.StrokePath(&tip, 3, halo)
	pt.StrokePath(&line, width, accent)
	pt.FillPath(&tip, accent)
	var start, ring mg.Path
	ring.Circle(x0, y0, dot+1.5)
	pt.FillPath(&ring, halo)
	start.Circle(x0, y0, dot)
	pt.FillPath(&start, accent)
}

// drawEnlarge draws the expand mark in the corner of r farthest from
// away: the figure shows the screenshot larger.
func drawEnlarge(pt *mg.Painter, r, away mg.Rect, strong bool) {
	if r.W < 40 || r.H < 40 {
		return
	}
	b := mg.Rect{X: r.X + r.W - 30, Y: r.Y + r.H - 30, W: 24, H: 24}
	if away.X+away.W/2 > r.X+r.W/2 {
		b.X = r.X + 6
	}
	if away.Y+away.H/2 > r.Y+r.H/2 {
		b.Y = r.Y + 6
	}
	alpha := float32(0.5)
	if strong {
		alpha = 0.78
	}
	pt.Fill(b, s.RGBA(20, 20, 24, alpha), 7)
	pt.Icon(icExpand, mg.Rect{X: b.X + 5, Y: b.Y + 5, W: 14, H: 14}, pal.white)
}

// missingShot says why an approval about the screen has no screenshot,
// followed: the phone is locked, Automan takes none of a blocked app, or
// the phone sent none. It is empty for approvals that are about no screen:
// copying files, giving the agent a recording, reading an app's logs or
// network traffic, and the agent's own questions, first connection and
// connecting again after a Stop.
func (a *app) missingShot(n gateway.NeedView) (string, *mg.SVG) {
	if n.Screenshot != nil || n.Kind != gateway.NeedApproval || newAgentNeed(n) || n.Rule == "Agent request" || n.Rule == "Files" ||
		n.Rule == "Recordings" || n.Rule == "App logs" || n.Rule == "Network traffic" || n.Rule == ruleAfterStop {
		return "", nil
	}
	if d := a.deviceOf(n.DeviceID); d != nil && a.isLocked(*d) {
		return locales.ShotMissingLocked(d.Info.Name), icLock
	}
	if n.App != "" && a.blockedApp(n.App) {
		return locales.ShotMissingBlocked(n.App), icEyeOff
	}
	if !n.Target.Empty() || n.Point != (screen.Point{}) {
		return locales.ShotMissing(), icEyeOff
	}
	return "", nil
}

// blockedApp reports whether Settings › Safety lists the app, by its name,
// followed.
func (a *app) blockedApp(name string) bool {
	for _, b := range a.settings.Get().BlockedApps {
		if strings.EqualFold(b.Name, name) {
			return true
		}
	}
	return false
}

// missingShotNote is the line that stands for a missing screenshot.
func (a *app) missingShotNote(n gateway.NeedView) {
	text := func() string { t, _ := a.missingShot(n); return t }
	mg.Show(func() bool { return text() != "" }, func() {
		mg.Row().Style(missingNote).Children(func() {
			mg.Icon(func() *mg.SVG { _, ic := a.missingShot(n); return ic }).Style(s.FontSize(iconBody), s.TextColor(pal.ink3), s.NoShrink(true))
			mg.Text(text).Style(secondary, s.MaxLines(2))
		})
	})
}

var missingNote = s.Of(s.MarginTop(12), s.Padding(9, 12), s.Radius(10), s.Background(shotTray), s.Gap(8), s.Align(s.Center))

// --- the screenshot, larger ---

// shotViewer shows n's screenshot as large as its box, under the
// approval's phone, app and title, with a close button. The box fills its
// parent, or with size takes the size it gives.
func (a *app) shotViewer(n gateway.NeedView, size func() mg.Rect, close func()) {
	bm := mg.NewBitmap(n.Screenshot)
	iw, ih := bm.Size()
	m := marksOf(n)
	col := mg.Column().Style(s.Gap(10)).Label(locales.ShotLabel(n.DeviceName))
	if size == nil {
		col.Style(s.Width(s.Fill), s.Height(s.Fill))
	}
	col.Children(func() {
		mg.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				a.needEyebrow(n, still, false)
				mg.Text(needTitle(n)).Style(headline, s.LineHeight(1.3), s.MaxLines(2), s.MarginTop(4))
			})
			iconButton(icX, locales.ShotClose(), "", false).Style(s.NoShrink(true)).OnClick(close)
		})
		box := mg.Box().Label(locales.PanelShotLabel(n.DeviceName))
		if size == nil {
			box.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
		} else {
			box.Style(s.AlignSelf(s.Center),
				s.Width(func() s.Length { return s.Px(size().W) }), s.Height(func() s.Length { return s.Px(size().H) }))
		}
		box.Draw(func(pt *mg.Painter, r mg.Rect) {
			img := viewerImage(r.W, r.H, iw, ih)
			img.X, img.Y = r.X+(r.W-img.W)/2, r.Y+(r.H-img.H)/2
			drawScreen(pt, bm, img, mg.Rect{W: float32(iw), H: float32(ih)}, m, iw, ih, shotLarge)
		})
	})
}

// viewerImage sizes the large screenshot to fit w × h.
func viewerImage(w, h float32, iw, ih int) mg.Rect {
	if iw <= 0 || ih <= 0 {
		return mg.Rect{}
	}
	a := float32(iw) / float32(ih)
	iwF := min(w, h*a)
	return mg.Rect{W: iwF, H: iwF / a}
}

// viewerChrome is the room the large view takes around its picture: the
// padding, the eyebrow and a title of a line, the gap.
const viewerChrome = 16 + 42 + 10 + 16

// openShot shows n's screenshot larger, in a window beside the floating
// panel, which takes the keyboard without making Automan the active app:
// Esc closes it.
func (a *app) openShot(n gateway.NeedView) {
	if n.Screenshot == nil {
		return
	}
	f := a.float
	f.viewing.Set(n.ID)
	if a.panel == nil {
		return // tests have no windows
	}
	w, h := a.viewerSize(n)
	if f.viewer == nil {
		f.viewer = mygo.NewWindow(mygo.WindowOptions{
			Title: locales.ShotLabel(n.DeviceName), Width: w, Height: h,
			Panel: true, Frameless: true, Transparent: true, CornerRadius: 14,
			DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
			SkipTaskbar: true, AlwaysOnTop: true,
			Content: mg.View(a.viewerView),
		})
		v := f.viewer
		v.OnClosed(func() {
			if f.viewer == v {
				f.viewer = nil
				f.viewing.Set("")
			}
		})
	} else {
		f.viewer.SetTitle(locales.ShotLabel(n.DeviceName))
		f.viewer.SetSize(w, h)
	}
	a.placeViewer(w)
	f.viewer.Show()
}

// closeShot closes the large view.
func (a *app) closeShot() {
	f := a.float
	f.viewing.Set("")
	if v := f.viewer; v != nil {
		f.viewer = nil
		v.Close()
	}
}

// viewerSize is the large view's window size for n: its screenshot as
// large as most of the display allows.
func (a *app) viewerSize(n gateway.NeedView) (int, int) {
	b := n.Screenshot.Bounds()
	maxW, maxH := float32(900), float32(800)
	if d := a.panelDisplay(); d.Width > 0 {
		maxW, maxH = float32(d.Width)*0.55, float32(d.Height)*0.86
	}
	img := viewerImage(maxW-32, maxH-viewerChrome, b.Dx(), b.Dy())
	return int(max(img.W+32, 320) + 0.5), int(img.H + viewerChrome + 0.5)
}

// panelDisplay is the work area of the display the floating panel is on.
func (a *app) panelDisplay() mygo.Rectangle {
	x, y := a.panel.Position()
	return mygo.Screen.DisplayNearestPoint(mygo.Point{X: x + panelW/2, Y: y + 20}).WorkArea
}

// placeViewer puts the large view left of the floating panel, at its top,
// or at the display's left edge where there is no room.
func (a *app) placeViewer(w int) {
	x, y := a.panel.Position()
	wa := a.panelDisplay()
	vx := x - w - 12
	if vx < wa.X+8 {
		vx = wa.X + 8
	}
	a.float.viewer.SetPosition(vx, y)
}

// viewerView is the large view's window: the screenshot of the approval
// the floating panel shows.
func (a *app) viewerView() {
	useTheme()
	mg.Current().Root().Style(s.Background(s.Transparent))
	mg.Shortcut(0, mg.KeyEscape, a.closeShot)
	mg.Column().Style(viewerBox).Children(func() {
		mg.DynamicOn(a.float.viewing.Get, func(id string) {
			if n, ok := a.needOf(id); ok && n.Screenshot != nil {
				a.shotViewer(n, nil, a.closeShot)
			}
		})
	})
}

var viewerBox = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Radius(14), s.Background(pal.panel), s.BorderWidth(1), s.BorderColor(pal.line2),
	s.Padding(16), s.Overflow(s.Clip))

// needOf is the request of that id the gateway shows now, not followed.
func (a *app) needOf(id string) (gateway.NeedView, bool) {
	for _, n := range a.needs.Peek() {
		if n.ID == id {
			return n, true
		}
	}
	return gateway.NeedView{}, false
}

// shotDialog shows a card's screenshot larger over the main window while
// open says so.
func (a *app) shotDialog(n gateway.NeedView, open *mg.Signal[bool]) {
	size := mg.Current().Size()
	img := func() mg.Rect {
		z := size.Get()
		b := n.Screenshot.Bounds()
		return viewerImage(z.Width*0.7, z.Height*0.86-viewerChrome, b.Dx(), b.Dy())
	}
	sheet(open, func() {
		a.shotViewer(n, img, func() { open.Set(false) })
	})
}
