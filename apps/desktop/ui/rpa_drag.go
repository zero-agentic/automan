// The flow editor's drag and drop: the library's entries and the lines
// that move drag an edit.Item; the list shows where it would land with
// the insertion line, and lands it there (design.md §8.2, §13.2).

package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaDrag is what is dragged: on while a drag goes on, and the line
// moved, a step's header when step.
type rpaDrag struct {
	on    bool
	moved bool
	from  spec.Ref
	step  bool
}

// rpaIns is the insertion line: its top in the list's column, how deep
// it is, and whether the item lands in a new action group.
type rpaIns struct {
	on    bool
	y     float32
	depth int
	group bool
}

// rpaOver is the item dragged over the list and where, which the list
// takes again as it scrolls under a pointer held near its edges, and the
// target the insertion line shows, if it shows.
type rpaOver struct {
	item   edit.Item
	at     mg.Point
	tick   func()
	target edit.Target
	shown  bool
}

// rpaEdge is how near the list's top or bottom a drag keeps the insertion
// line following the rows that scroll under it.
const rpaEdge = 36

// rpaItemOf is the item a line moves.
func rpaItemOf(l edit.Line) edit.Item {
	r := l.Ref
	switch l.Kind {
	case edit.LineStep:
		return edit.Item{Kind: edit.ItemStep, From: &r}
	case edit.LineOp:
		return edit.Item{Kind: edit.ItemOp, From: &r}
	}
	return edit.Item{Kind: edit.ItemCheck, From: &r}
}

// dragLine makes row drag the item its line l moves.
func (ed *rpaEditor) dragLine(row mg.Element, l edit.Line) {
	row.DragFrom(func() any { return rpaItemOf(l) }).OnDragging(func(on bool) {
		ed.drag.Set(rpaDrag{on: on, moved: on, from: l.Ref, step: l.Kind == edit.LineStep})
	})
}

// dragEntry makes a library entry's button drag a new item of it.
func (ed *rpaEditor) dragEntry(el mg.Element, e rpaEntry) {
	el.DragFrom(func() any { return e.item() }).OnDragging(func(on bool) { ed.drag.Set(rpaDrag{on: on}) })
}

// dragged is how l shows while what it is part of is dragged: the line
// dragged keeps its place as a gray slot, as MyGo's copy of it, which
// follows the pointer, is painted from it; the lines of a step under it
// fade.
func (ed *rpaEditor) dragged(l edit.Line) s.Attr {
	d := func() rpaDrag { return ed.drag.Get() }
	return s.Of(
		s.When(func() bool { x := d(); return x.moved && l.Ref == x.from }, s.Background(pal.bg3)),
		s.When(func() bool {
			x := d()
			return x.moved && x.step && l.Ref != x.from && l.Ref.Section == x.from.Section && l.Ref.Step == x.from.Step
		}, s.Opacity(0.4)))
}

// dropOn makes list take dragged items: the insertion line follows the
// pointer over it and goes as the drag leaves, and a drop lands the item.
func (ed *rpaEditor) dropOn(list mg.Element) {
	list.OnDragMove(func(it edit.Item, at mg.Point) {
		ed.over.item, ed.over.at = it, at
		ed.showIns()
		ed.followEdge()
	}).OnDragOver(func(_ edit.Item, over bool) {
		// The drag ends with this before the drop, which takes the
		// target the line showed last.
		ed.stopEdge()
		ed.ins.Set(rpaIns{})
		if over {
			ed.over.shown = false
		}
	}).OnDrop(func(it edit.Item, _ mg.Point) {
		t, ok := ed.over.target, ed.over.shown
		ed.over.shown = false
		if ok {
			ed.drop(it, t)
		}
	})
}

// showIns draws the insertion line where the item dragged over the list
// would land, and keeps that as where a drop lands; none shows where it
// cannot land.
func (ed *rpaEditor) showIns() {
	ed.over.shown = false
	t, ok := ed.target(ed.over.item, ed.over.at)
	if !ok {
		ed.ins.Set(rpaIns{})
		return
	}
	lines := ed.lines.Peek()
	n, after, depth := t.Anchor(ed.flow.Peek(), lines)
	if n < 0 {
		ed.ins.Set(rpaIns{})
		return
	}
	row, ok := ed.rows[lines[n].Ref]
	if !ok || !row.Valid() {
		ed.ins.Set(rpaIns{})
		return
	}
	b := row.LayoutBounds()
	y := b.Y - ed.listCol.LayoutBounds().Y
	if after {
		y += b.H
	}
	ed.ins.Set(rpaIns{on: true, y: y, depth: depth, group: t.Kind == edit.TargetNewGroup})
	ed.over.target, ed.over.shown = t, true
}

// followEdge, while the pointer is near the list's top or bottom, where
// the list scrolls under it, draws the insertion line anew as it does.
func (ed *rpaEditor) followEdge() {
	b := ed.listView.LayoutBounds()
	near := ed.over.at.Y < b.Y+rpaEdge || ed.over.at.Y > b.Y+b.H-rpaEdge
	switch {
	case !near:
		ed.stopEdge()
	case ed.over.tick == nil:
		ed.over.tick = ed.c.After(50*time.Millisecond, func() {
			ed.over.tick = nil
			if ed.drag.Peek().on {
				ed.showIns()
				ed.followEdge()
			}
		})
	}
}

func (ed *rpaEditor) stopEdge() {
	if ed.over.tick != nil {
		ed.over.tick()
		ed.over.tick = nil
	}
}

// target is where it lands dropped at, in the window: on the line under
// it, its upper or lower half; below the last line, after it.
func (ed *rpaEditor) target(it edit.Item, at mg.Point) (edit.Target, bool) {
	lines := ed.lines.Peek()
	for _, l := range lines {
		row, ok := ed.rows[l.Ref]
		if !ok || !row.Valid() {
			continue
		}
		if b := row.LayoutBounds(); at.Y < b.Y+b.H {
			return edit.Resolve(ed.flow.Peek(), it, l, at.Y > b.Y+b.H/2)
		}
	}
	return edit.Resolve(ed.flow.Peek(), it, lines[len(lines)-1], true)
}

// drop lands it on t as one undo step, opens what hides it, and selects
// it.
func (ed *rpaEditor) drop(it edit.Item, t edit.Target) {
	f, r := edit.Drop(ed.flow.Peek(), it, t)
	if r == spec.At(spec.SectionFlow) {
		return
	}
	ed.apply(f, r)
	mg.Flush()
	ed.reveal(r)
	ed.focusList()
}

// insertLine is the line where a dragged item would land, a ring at its
// start, labeled where the item lands in a new action group.
func (ed *rpaEditor) insertLine() {
	mg.DynamicOn(ed.ins.Get, func(in rpaIns) {
		if !in.on {
			return
		}
		mg.Box().Style(rpaInsStyle, s.Top(in.y-1), s.Left(float32(rpaInsX+in.depth*rpaIndent))).Children(func() {
			mg.Box().Style(rpaInsRing)
			if in.group {
				mg.Row().Style(rpaInsLabel).Children(func() { mg.Text(locales.RpaNewGroup()) })
			}
		})
	})
}

// rpaInsX is where the insertion line starts at depth 0: past the grip,
// the gutter and the fold, at the icons.
const rpaInsX = 18 + 28 + 20

var (
	rpaInsStyle = s.Of(s.Position(s.Absolute), s.Right(10), s.Height(2), s.Radius(1), s.Background(pal.accent), s.ZIndex(4))
	rpaInsRing  = s.Of(s.Position(s.Absolute), s.Left(-4), s.Top(-3), s.Size(8), s.Radius(4), s.BorderWidth(2), s.BorderColor(pal.accent),
		s.Background(pal.bg))
	rpaInsLabel = s.Of(s.Position(s.Absolute), s.Left(10), s.Top(-9), s.Height(18), s.Padding(0, 6), s.Radius(4), s.Align(s.Center), s.Background(pal.accent),
		s.TextColor(pal.white), s.FontSize(fsMicro), s.NoWrap(true))
)
