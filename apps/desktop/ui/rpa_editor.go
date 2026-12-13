// The flow editor (design.md §13.2): the page around the instruction
// list, the flow it edits, undo, and saving as the person edits.

package ui

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaSaveDelay is how long the editor waits after an edit before saving.
const rpaSaveDelay = 400 * time.Millisecond

// rpaSave is where saving the edited flow stands.
type rpaSave int

const (
	rpaSaved   rpaSave = iota
	rpaSaving          // an edit waits to be saved
	rpaUnsaved         // saving failed
)

// rpaEditor is one open flow: what is edited, its undo, and the parts of
// the page that edit it.
type rpaEditor struct {
	a  *app
	c  *mg.Context
	id string

	flow  *mg.Signal[spec.Flow]
	hist  edit.History
	undos *mg.Signal[[2]bool] // whether undo and redo can
	sel   *mg.Signal[spec.Ref]
	folds *mg.Signal[edit.Folds]
	lines *mg.Memo[[]edit.Line]
	diags *mg.Memo[[]lint.Diagnostic]
	saved *mg.Signal[rpaSave]

	cancel func() // the save waiting, if any
	// dirty says the flow has edits the store lacks; stored is the
	// flow's YAML as the store last had it, by the editor or another.
	dirty  bool
	stored []byte

	// fields are the panel's inputs by the ref of what they edit, which
	// a problem focuses; first is the panel's first text field, which an
	// insert focuses. rows are the list's lines by their refs.
	fields map[string]mg.Element
	first  mg.Element
	rows   map[spec.Ref]mg.Element

	// listView is the list, which takes the keys (rpa_keys.go), and
	// listCol its rows' column, which the insertion line is drawn in;
	// search is the library's search. palettes open the palette below
	// each line; condOpen shows the panel's condition, when it shows an
	// op, and focuses it.
	listView, listCol, search mg.Element
	palettes                  map[spec.Ref]*mg.Signal[bool]
	condOpen                  func()

	// drag is what is dragged, and ins where the insertion line shows
	// (rpa_drag.go).
	drag *mg.Signal[rpaDrag]
	ins  *mg.Signal[rpaIns]
	over rpaOver

	// delToast is the toast undoing the last delete while nothing was
	// edited after it, "" for none; delSeq numbers them.
	delToast string
	delSeq   int
}

func (a *app) newRPAEditor(f spec.Flow) *rpaEditor {
	ed := &rpaEditor{
		a: a, c: mg.Current(), id: f.ID,
		flow:   mg.NewSignalFunc(f, func(x, y spec.Flow) bool { return reflect.DeepEqual(x, y) }),
		undos:  mg.NewSignal([2]bool{}),
		sel:    a.rpa.sel,
		folds:  a.rpa.folds,
		saved:  mg.NewSignal(rpaSaved),
		fields: map[string]mg.Element{},
		rows:   map[spec.Ref]mg.Element{},

		palettes: map[spec.Ref]*mg.Signal[bool]{},
		drag:     mg.NewSignal(rpaDrag{}),
		ins:      mg.NewSignal(rpaIns{}),
	}
	ed.stored, _ = f.MarshalYAMLBytes()
	ed.lines = mg.NewMemoFunc(func() []edit.Line { return edit.Outline(ed.flow.Get(), ed.folds.Get()) }, slices.Equal)
	ed.diags = mg.NewMemoFunc(func() []lint.Diagnostic {
		f := ed.flow.Get()
		return lint.Lint(f, lint.Options{})
	}, func(x, y []lint.Diagnostic) bool { return reflect.DeepEqual(x, y) })
	return ed
}

// rpaEditorPage is the editor of the flow open: the top bar, and the
// library, list and panel, or the flow's runs.
func (a *app) rpaEditorPage() {
	shown := func() string {
		if f, ok := a.currentFlow(); ok {
			return f.ID
		}
		return ""
	}
	mg.DynamicOn(shown, func(id string) {
		if id == "" {
			return
		}
		f, _ := a.currentFlowPeek()
		a.newRPAEditor(f).page()
	})
}

func (ed *rpaEditor) page() {
	del := newDeleteAsk()
	mg.OnCleanup(ed.saveOnLeave)
	mg.OnCleanup(ed.stopEdge)
	mg.OnCleanup(ed.dropDelToast)
	ed.followStore()
	// The selection stays on a line of the list, as edits and folds move them.
	mg.Watch(func() bool { return rpaShows(ed.lines.Get(), ed.sel.Get()) }, func(ok, _ bool) {
		if !ok {
			ed.sel.Set(rpaNearest(ed.lines.Peek(), ed.sel.Peek()))
		}
	})
	mg.Column().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		ed.topbar(del)
		mg.DynamicOn(ed.a.rpa.tab.Get, func(tab int) {
			if tab == rpaTabRuns {
				mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					mg.Column().Style(s.Padding(sp5, sp6, sp6, sp6)).Children(func() { ed.a.rpaRunsTab(ed.id) })
				})
				return
			}
			mg.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).OnKey(ed.escapeToList).Children(func() {
				ed.rpaLibrary()
				mg.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
					ed.toolbar()
					ed.list()
					ed.problems()
				})
				ed.panel()
			})
		})
	})
	ed.yamlOverlay()
	del.dialog(func(string) {
		ed.discard()
		ed.a.deleteFlows([]string{ed.id})
	})
}

// change replaces the flow with f as one undo step, keeping the selection.
func (ed *rpaEditor) change(f spec.Flow) {
	cur := ed.flow.Peek()
	if reflect.DeepEqual(cur, f) {
		return
	}
	ed.hist.Push(cur)
	ed.set(f)
}

// apply replaces the flow with f as one undo step, selecting sel and
// opening what hides it.
func (ed *rpaEditor) apply(f spec.Flow, sel spec.Ref) {
	ed.change(f)
	ed.folds.Set(edit.Unfold(f, ed.folds.Peek(), sel))
	ed.sel.Set(sel)
}

// typed replaces the flow with f as typing into the field key: a run of
// typing into one field is one undo step.
func (ed *rpaEditor) typed(key string, f spec.Flow) {
	cur := ed.flow.Peek()
	if reflect.DeepEqual(cur, f) {
		return
	}
	ed.hist.Typing(cur, key)
	ed.set(f)
}

func (ed *rpaEditor) set(f spec.Flow) {
	ed.dropDelToast()
	ed.dirty = true
	ed.flow.Set(f)
	ed.undos.Set([2]bool{ed.hist.CanUndo(), ed.hist.CanRedo()})
	ed.queueSave()
}

func (ed *rpaEditor) undo() {
	if f, ok := ed.hist.Undo(ed.flow.Peek()); ok {
		ed.set(f)
	}
}

func (ed *rpaEditor) redo() {
	if f, ok := ed.hist.Redo(ed.flow.Peek()); ok {
		ed.set(f)
	}
}

// line is the line selected, or the first when the selection is on none,
// as the rules are.
func (ed *rpaEditor) line() edit.Line {
	lines := ed.lines.Peek()
	sel := ed.sel.Peek()
	for _, l := range lines {
		if l.Ref == sel {
			return l
		}
	}
	return lines[0]
}

// insert adds what e makes below line at, selects it, and focuses its
// first field.
func (ed *rpaEditor) insertAt(e rpaEntry, at edit.Line) {
	f, r, ok := edit.InsertAfter(ed.flow.Peek(), e.item(), at)
	if !ok {
		ed.a.toast(locales.RpaCannotInsert())
		return
	}
	ed.apply(f, r)
	mg.Flush()
	ed.reveal(r)
	if ed.first.Valid() {
		ed.first.Focus()
	}
}

// insert adds what e makes below the selected line.
func (ed *rpaEditor) insert(e rpaEntry) { ed.insertAt(e, ed.line()) }

// reveal scrolls the list to the line of r.
func (ed *rpaEditor) reveal(r spec.Ref) {
	if row, ok := ed.rows[r]; ok && row.Valid() {
		row.ScrollIntoView(mg.ScrollIntoViewOptions{})
	}
}

// goTo selects the line a problem is on, opening its step, and focuses the
// field it is about.
func (ed *rpaEditor) goTo(d lint.Diagnostic) {
	ed.goToLine(d.Ref)
	el, ok := ed.fields[rpaFocusKey(d.Ref).String()]
	if ok && el.Valid() {
		el.Focus()
	}
}

// rpaFocusKey is the ref of the field that edits what a diagnostic at r
// is about: any condition is in the op's condition text.
func rpaFocusKey(r spec.Ref) spec.Ref {
	if r.Op >= 0 && slices.Contains(spec.Conditions, spec.Field(r.Field)) {
		return r.AtField(rpaCondKey)
	}
	return r
}

// register keeps el as the field editing ref.
func (ed *rpaEditor) register(ref spec.Ref, el mg.Element) { ed.fields[ref.String()] = el }

// registerText registers el, a text field, and keeps the panel's first
// for an insert to focus.
func (ed *rpaEditor) registerText(ref spec.Ref, el mg.Element) {
	ed.register(ref, el)
	if !ed.first.Valid() {
		ed.first = el
	}
}

// queueSave saves the flow once edits pause.
func (ed *rpaEditor) queueSave() {
	if ed.cancel != nil {
		ed.cancel()
	}
	ed.saved.Set(rpaSaving)
	ed.cancel = ed.c.After(rpaSaveDelay, func() {
		ed.cancel = nil
		ed.saveNow()
	})
}

// saveNow saves edits the store lacks, problems and all (D16): lint
// stops the flow from running, not from being kept.
func (ed *rpaEditor) saveNow() {
	if ed.cancel != nil {
		ed.cancel()
		ed.cancel = nil
	}
	if !ed.dirty {
		return
	}
	if err := ed.store(ed.flow.Peek()); err != nil {
		ed.saved.Set(rpaUnsaved)
		ed.a.toast(ed.a.errorText(err))
		return
	}
	ed.saved.Set(rpaSaved)
	ed.a.readFlows()
}

// store writes f and takes it as what the store has.
func (ed *rpaEditor) store(f spec.Flow) error {
	st := ed.a.rpaStore()
	if st == nil {
		return nil
	}
	saved, err := st.Save(f)
	if err != nil {
		return err
	}
	ed.dirty = false
	ed.stored, _ = saved.MarshalYAMLBytes()
	return nil
}

// flush saves edits the store lacks, before what reads the stored flow;
// a save that failed is tried again.
func (ed *rpaEditor) flush() { ed.saveNow() }

// discard drops edits the store lacks, as the flow is deleted.
func (ed *rpaEditor) discard() {
	if ed.cancel != nil {
		ed.cancel()
		ed.cancel = nil
	}
	ed.dirty = false
}

// saveOnLeave saves edits the store lacks as the editor goes.
func (ed *rpaEditor) saveOnLeave() {
	if ed.cancel != nil {
		ed.cancel()
		ed.cancel = nil
	}
	if !ed.dirty {
		return
	}
	a := ed.a
	if err := ed.store(ed.flow.Peek()); err != nil {
		a.post(func() { a.toast(a.errorText(err)) })
		return
	}
	a.post(a.readFlows)
}

// followStore takes the flow as stored when another, as the assistant,
// saves it: it replaces the flow and its undo, and edits not yet saved
// give way to it, with a toast.
func (ed *rpaEditor) followStore() {
	stored := func() []byte {
		f, ok := ed.a.flowIn(ed.a.rpa.list.Get(), ed.id)
		if !ok {
			return nil
		}
		b, _ := f.MarshalYAMLBytes()
		return b
	}
	mg.WatchFunc(stored, func(b, _ []byte) {
		if b == nil || bytes.Equal(b, ed.stored) {
			return
		}
		f, _ := ed.a.flowIn(ed.a.rpa.list.Peek(), ed.id)
		lost := ed.dirty
		ed.discard()
		ed.stored = b
		ed.hist = edit.History{}
		ed.dropDelToast()
		ed.flow.Set(f)
		ed.undos.Set([2]bool{})
		ed.saved.Set(rpaSaved)
		if lost {
			ed.a.toast(locales.RpaChangedElsewhere())
		}
	}, bytes.Equal)
}

// rpaShows reports whether r is a line of lines, or the rules, which have
// none.
func rpaShows(lines []edit.Line, r spec.Ref) bool {
	if r.Section == spec.SectionPopups {
		return true
	}
	return slices.ContainsFunc(lines, func(l edit.Line) bool { return l.Ref == r })
}

// rpaNearest is the line to select for r, which lines lack: its step's
// header, the last line of its section, or the first line.
func rpaNearest(lines []edit.Line, r spec.Ref) spec.Ref {
	if r.Step >= 0 {
		for _, l := range lines {
			if l.Kind == edit.LineStep && l.Ref.Section == r.Section && l.Ref.Step == r.Step {
				return l.Ref
			}
		}
	}
	last := lines[0].Ref
	for _, l := range lines {
		if l.Ref.Section == r.Section {
			last = l.Ref
		}
	}
	return last
}

// rpaLineOf is the line a diagnostic at r is on: a step's goal, message
// or action line for those fields, else the step, op or check it names.
// What has no line of its own goes to the rules, the teardown header or
// the trigger.
func rpaLineOf(f spec.Flow, r spec.Ref) spec.Ref {
	field := r.Field
	r.Field = ""
	switch r.Section {
	case spec.SectionPopups:
		return spec.At(spec.SectionPopups)
	case spec.SectionFlow:
		switch {
		case strings.HasPrefix(field, "guards."):
			return spec.At(spec.SectionPopups)
		case field == "teardown":
			return spec.At(spec.SectionTeardown)
		}
		return spec.At(spec.SectionFlow)
	case spec.SectionSteps, spec.SectionTeardown:
		if r.Step >= 0 && r.Op < 0 && r.Check < 0 {
			for _, l := range edit.Outline(f, nil) {
				if l.Ref == r.AtField(field) && field != "" {
					return l.Ref
				}
			}
		}
	}
	return r
}

// rpaDefaultSel is what a flow opens with selected: its first step.
func rpaDefaultSel(f spec.Flow) spec.Ref {
	if len(f.Steps) > 0 {
		return spec.At(spec.SectionSteps).AtStep(0)
	}
	return spec.At(spec.SectionFlow)
}

// --- the flow as a whole: copies, deletion, YAML, runs ---

func (a *app) currentFlow() (spec.Flow, bool) {
	id := a.rpa.openID.Get()
	for _, flow := range a.rpa.list.Get() {
		if flow.ID == id {
			return flow, true
		}
	}
	return spec.Flow{}, false
}

func (a *app) currentFlowPeek() (spec.Flow, bool) {
	id := a.rpa.openID.Peek()
	for _, flow := range a.rpa.list.Peek() {
		if flow.ID == id {
			return flow, true
		}
	}
	return spec.Flow{}, false
}

func (a *app) uniqueFlowCopyName(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "Flow"
	}
	taken := map[string]bool{}
	for _, w := range a.rpa.list.Peek() {
		taken[strings.ToLower(strings.TrimSpace(w.Name))] = true
	}
	if !taken[strings.ToLower(base)] {
		return base
	}
	for n := 2; ; n++ {
		cand := fmt.Sprintf("%s (%d)", base, n)
		if !taken[strings.ToLower(cand)] {
			return cand
		}
	}
}

// duplicateFlow saves a copy of flow and opens it.
func (a *app) duplicateFlow(flow spec.Flow) {
	if saved, ok := a.saveFlowCopy(flow); ok {
		a.readFlows()
		a.openFlow(saved.ID, rpaTabSteps)
		a.toast(locales.RpaSaved())
	}
}

// saveFlowCopy saves a copy of flow under a name no flow has, saying why
// when it cannot.
func (a *app) saveFlowCopy(flow spec.Flow) (spec.Flow, bool) {
	st := a.rpaStore()
	if st == nil {
		return spec.Flow{}, false
	}
	cp := flow.Clone()
	cp.ID = ""
	cp.Name = a.uniqueFlowCopyName(flow.Name)
	saved, err := st.Save(cp)
	if err != nil {
		a.toast(a.errorText(err))
		return spec.Flow{}, false
	}
	return saved, true
}

// deleteFlows deletes the flows of ids and the schedules that run them,
// and shows the list. Their runs stay.
func (a *app) deleteFlows(ids []string) {
	st := a.rpaStore()
	if st == nil {
		return
	}
	var gone []string
	for _, id := range ids {
		if err := st.Delete(id); err != nil {
			a.toast(a.errorText(err))
			continue
		}
		gone = append(gone, id)
	}
	if a.opt.Schedules != nil {
		for _, sc := range a.opt.Schedules.List() {
			if slices.Contains(gone, sc.Flow) {
				_ = a.opt.Schedules.Delete(sc.ID)
			}
		}
		a.readSchedules()
	}
	a.readFlows()
	a.rpa.resetToList()
}

// yamlOverlay slides open the flow's YAML from ⋯ › View YAML, to read or
// edit it whole.
func (ed *rpaEditor) yamlOverlay() {
	mg.Show(ed.a.rpa.yamlOpen.Get, func() {
		flow := ed.flow.Peek()
		raw, _ := flow.MarshalYAMLBytes()
		yamlSig := mg.NewSignal(string(raw))
		errSig := mg.NewSignal("")
		mg.Box().Style(rpaOverlayBackdrop).Children(func() {
			mg.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End)).Children(func() {
				mg.Column().Style(rpaSlidePanel).Children(func() {
					mg.Row().Style(rpaSlideHead).Children(func() {
						mg.Text(flow.ID+".yaml").Style(s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						iconButton(icX, locales.SettingsCancel(), "", false).OnClick(func() { ed.a.rpa.yamlOpen.Set(false) })
					})
					mg.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp4), s.Gap(sp2)).Children(func() {
						mg.TextArea(yamlSig).Lines(18, 30).Label("YAML").Style(s.Font("monospace"), s.FontSize(fsSmall), s.Grow(1))
						redText(errSig)
					})
					mg.Row().Style(rpaSlideFoot).Children(func() {
						mg.Spacer()
						button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(func() { ed.a.rpa.yamlOpen.Set(false) })
						button(locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() {
							parsed, err := spec.ParseYAML([]byte(yamlSig.Peek()))
							if err != nil {
								errSig.Set(err.Error())
								return
							}
							if parsed.ID == "" {
								parsed.ID = ed.id
							}
							ed.saveWhole(parsed, errSig)
						})
					})
				})
			})
		})
	})
}

// saveWhole saves f, read from YAML, in place of the flow, as one undo
// step; what the store refuses shows in errText.
func (ed *rpaEditor) saveWhole(f spec.Flow, errText *mg.Signal[string]) {
	st := ed.a.rpaStore()
	if st == nil {
		return
	}
	saved, err := st.Save(f)
	if err != nil {
		errText.Set(ed.a.errorText(err))
		return
	}
	ed.discard()
	ed.stored, _ = saved.MarshalYAMLBytes()
	ed.hist.Push(ed.flow.Peek())
	ed.dropDelToast()
	ed.flow.Set(saved)
	ed.undos.Set([2]bool{ed.hist.CanUndo(), ed.hist.CanRedo()})
	ed.saved.Set(rpaSaved)
	ed.a.rpa.yamlOpen.Set(false)
	ed.a.readFlows()
	ed.a.rpa.openID.Set(saved.ID)
	ed.a.toast(locales.RpaSaved())
}

// rpaRunsTab lists the runs of the flow rpaID.
func (a *app) rpaRunsTab(rpaID string) {
	now := clockEvery(time.Second)
	runs := mg.NewMemoFunc(func() []operator.Job { return a.rpaJobs(rpaID) }, nil)

	mg.Show(func() bool { return len(runs.Get()) == 0 }, func() {
		mg.Column().Style(s.Padding(sp4, 0)).Children(func() {
			emptyWell(icHistory, locales.RpaNeverRun(), nil)
		})
	}, func() {
		mg.Column().Style(s.Gap(0)).Children(func() {
			mg.Row().Style(s.Gap(sp3), s.Padding(sp2, sp3), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line)).Children(func() {
				mg.Text(locales.JobsColStarted()).Style(caption, s.TextColor(pal.ink3), s.Width(110))
				mg.Text(locales.JobsColState()).Style(caption, s.TextColor(pal.ink3), s.Width(140))
				mg.Text(locales.JobsSumRows()).Style(caption, s.TextColor(pal.ink3), s.Grow(1), s.MinWidth(0))
				mg.Text(locales.JobsColCost()).Style(caption, s.TextColor(pal.ink3), s.Width(72), s.TextAlign(s.End))
			})
			mg.Dynamic(func() {
				for _, job := range runs.Get() {
					dotC, statusTxt := a.rpaJobStatusSummary(job)
					rows := a.jobRows(job)
					mg.ButtonBase().Style(rpaTableRow, s.Width(s.Fill), s.Justify(s.Start)).Label(job.ID).
						OnClick(func() { a.openJob(job.ID) }).Children(func() {
						mg.Text(startedLabel(job.Started, now.Get())).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.Width(110), s.NoShrink(true))
						mg.Row().Style(s.Width(140), s.NoShrink(true), s.Gap(6), s.Align(s.Center)).Children(func() {
							dot(dotC, still)
							mg.Text(statusTxt).Style(s.FontSize(fsSmall), s.SingleLine(true))
							if job.Spec.Trial {
								pill(locales.RpaTrial(), pal.accentInk, pal.accentTint)
							}
						})
						mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
							jobID := job.ID
							rowBar(func() []rowKind {
								for _, cur := range runs.Get() {
									if cur.ID == jobID {
										return rowKinds(a.jobRows(cur))
									}
								}
								return rowKinds(rows)
							}, 6)
							mg.Text(countsLine(rows)).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
						})
						mg.Text(jobCost(job)).Style(s.FontSize(fsSmall), s.FontFeatures("tnum"), s.TextColor(pal.ink2), s.Width(72), s.TextAlign(s.End))
					})
				}
			})
		})
	})
}

var (
	rpaOverlayBackdrop = s.Of(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), s.Background(s.RGBA(18, 18, 28, 0.22)))
	rpaSlidePanel      = s.Of(s.Width(480), s.Height(s.Fill), s.Background(pal.bg), s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line))
	rpaSlideHead       = s.Of(s.Height(52), s.Padding(0, sp3, 0, sp4), s.Gap(sp2), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line), s.NoShrink(true))
	rpaSlideFoot       = s.Of(s.Padding(sp3, sp4), s.Gap(sp2), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line), s.NoShrink(true))
)
