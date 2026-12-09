package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
)

// The import sheet shows a table as it would be kept, from a file or from
// pasted text: its name, and its columns with their kind and a sample of
// each. It keeps a dataset of its own, or adds the rows to one there is,
// matching them by a key column. Nothing is written before Keep.

// datasetImport is the sheet.
type datasetImport struct {
	open   bool
	paste  bool   // the text is typed, not read from src
	src    string // the file's path
	text   string // what is pasted
	parsed string // the text last read
	name   string
	// base is the table as read, every column text; table is base with the
	// kinds chosen, by column name.
	base  dataset.Table
	table dataset.Table
	kinds map[string]dataset.Kind
	// into is the dataset the rows are added to, "" for one of their own;
	// key is the column that finds the row a row updates.
	into    string
	key     string
	err     string // why the text is not a table
	fail    string // why it was not kept
	keeping bool
	gen     int

	// Smart parse (tidyPasted): whether the model is at work, why it
	// failed, the text as pasted and the text it wrote, which Restore puts
	// back while the text is as it wrote it, and the lines it left out.
	tidying bool
	tidyErr string
	before  string
	tidied  string
	missed  []int
	tgen    int // bumped when the text is replaced, to start the field afresh
}

// kind is the kind a column of base is kept as.
func (im *datasetImport) kind(name string) dataset.Kind {
	if k := im.kinds[name]; k != "" {
		return k
	}
	return dataset.KindText
}

// rebuild makes table again from base with the kinds chosen; a column whose
// kind its cells do not take stays text, and failed says why, by column.
func (im *datasetImport) rebuild() (failed map[string]error) {
	t := im.base
	for i, col := range t.Columns {
		kind := im.kind(col.Name)
		if kind == dataset.KindText {
			continue
		}
		nt, err := t.SetKind(i, kind)
		if err != nil {
			if failed == nil {
				failed = map[string]error{}
			}
			failed[col.Name] = err
			continue
		}
		t = nt
	}
	im.table = t
	return failed
}

// importParsed shows a table just read; the kinds chosen for columns of the
// same name stay where the cells take them.
func (im *datasetImport) importParsed(t dataset.Table) {
	im.base = t
	if im.kinds == nil {
		im.kinds = map[string]dataset.Kind{}
	}
	failed := im.rebuild()
	for name := range failed {
		delete(im.kinds, name)
	}
	if len(failed) > 0 {
		im.rebuild()
	}
}

// chooseImport applies a kind for a column, or puts the last one back and
// says why the cells do not take it.
func (a *app) chooseImport(name string, kind dataset.Kind) {
	im := &a.ds.imp
	was := im.kinds[name]
	im.kinds[name] = kind
	im.fail = ""
	if err := im.rebuild()[name]; err != nil {
		im.kinds[name] = was
		im.rebuild()
		im.fail = a.errorText(err)
	}
}

// importDataset asks for a file and shows what keeping it would do. The
// picker, the reading and the parsing are off the main thread.
func (a *app) importDataset() {
	st := &a.ds
	if st.picking {
		return
	}
	st.picking = true
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	go func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.DatasetsImportTitle()})
		var t dataset.Table
		var perr error
		if err == nil && len(paths) > 0 {
			var data []byte
			if data, perr = readImport(paths[0]); perr == nil {
				t, perr = dataset.ParseText(filepath.Base(paths[0]), data)
			}
		}
		a.post(func() {
			st.picking = false
			switch {
			case err != nil:
				a.toasts = append(a.toasts, locales.SettingsErrChange(err.Error()))
			case len(paths) > 0:
				im := &st.imp
				*im = datasetImport{open: true, src: paths[0], name: t.Name, into: im.into, key: im.key, gen: im.gen + 1}
				if perr != nil {
					im.err = a.errorText(perr)
					return
				}
				im.importParsed(t)
			}
		})
	}()
}

// readImport reads a file, unless it is more than import takes.
func readImport(path string) ([]byte, error) {
	if fi, err := os.Stat(path); err == nil && fi.Size() > dataset.MaxFileBytes {
		return nil, dataset.ErrTooBig
	}
	return os.ReadFile(path)
}

// pasteDataset opens the sheet with a field to paste a table into.
func (a *app) pasteDataset() {
	im := &a.ds.imp
	*im = datasetImport{open: true, paste: true, name: locales.DatasetsPastedName(), gen: im.gen + 1}
}

// readPasted reads the text again when it changed.
func (a *app) readPasted() {
	im := &a.ds.imp
	if im.text == im.parsed {
		return
	}
	im.parsed = im.text
	im.base, im.table, im.err, im.fail, im.tidyErr = dataset.Table{}, dataset.Table{}, "", "", ""
	if strings.TrimSpace(im.text) == "" {
		return
	}
	t, err := dataset.ParseText("", []byte(im.text))
	if err != nil {
		im.err = a.errorText(err)
		return
	}
	im.importParsed(t)
}

// tidyButton is Smart parse, or what it is doing while the model works.
func (a *app) tidyButton(c *mg.Context) {
	im := &a.ds.imp
	if im.tidying {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			spinner(c)
			mg.Text(c, locales.DatasetsTidying()).FontSize(fsSmall).TextColor(pal(c).ink2).Role(mg.RoleStatus)
		})
		return
	}
	b := button(c, locales.DatasetsTidy(), btnOpt{small: true, icon: icSparkle}).Tooltip(locales.DatasetsTidyTooltip(dataset.SampleLines))
	if b.Disabled(strings.TrimSpace(im.text) == "").Clicked() {
		a.tidyPasted()
	}
}

// tidyNote says why Smart parse failed, or which lines it left out, with
// Restore while the text is as it wrote it.
func (a *app) tidyNote(c *mg.Context) {
	im := &a.ds.imp
	redText(c, im.tidyErr)
	if im.tidied == "" || im.text != im.tidied {
		return
	}
	p := pal(c)
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
		if len(im.missed) > 0 {
			mg.Text(c, locales.DatasetsTidyMissed(len(im.missed), lineList(im.missed))).FontSize(fsSmall).TextColor(p.ink2).Grow(1).MinWidth(0)
		} else {
			mg.Spacer(c)
		}
		if button(c, locales.DatasetsTidyRestore(), btnOpt{small: true}).Clicked() {
			im.text, im.tidied, im.missed = im.before, "", nil
			im.tgen++
		}
	})
}

// shownLines is how many line numbers lineList names.
const shownLines = 8

// lineList is the numbers of lines, the first shownLines of them.
func lineList(lines []int) string {
	var out []string
	for _, n := range lines[:min(len(lines), shownLines)] {
		out = append(out, strconv.Itoa(n))
	}
	s := strings.Join(out, locales.ListSeparator())
	if len(lines) > shownLines {
		s += "…"
	}
	return s
}

// tidyPasted is Smart parse: the model of Ask Automan works out the columns
// of the pasted text from its first lines (dataset.Sample), and every line is
// read with them on this computer, the table in place of the text. Nothing
// else of the text leaves the computer, and each value stays as typed.
func (a *app) tidyPasted() {
	tb, ok := a.opt.Pilot.(PilotTables)
	im := &a.ds.imp
	if !ok || im.tidying {
		return
	}
	cfg := a.pilotConfig()
	text, gen := im.text, im.gen
	im.tidying, im.tidyErr = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), checkWait)
		defer cancel()
		rule, res := tb.TableRule(ctx, cfg, dataset.Sample(text))
		var out string
		var missed []int
		var err error
		if res.OK {
			out, missed, err = rule.Apply(text)
		}
		a.post(func() {
			if im.gen != gen || !im.open {
				return // the sheet closed, or holds another text
			}
			im.tidying = false
			switch {
			case !res.OK:
				im.tidyErr = tidyProblem(res)
			case err != nil:
				im.tidyErr = a.errorText(err)
			case im.text == text:
				im.before, im.tidied, im.missed = text, out, missed
				im.text = out
				im.tgen++
			}
		})
	}()
}

// tidyProblem says why the model gave no rule, and where to fix it.
func tidyProblem(r ai.CheckResult) string {
	switch r.Problem {
	case ai.CheckNoModel:
		return locales.AskSetupModel()
	case ai.CheckNoKey:
		return locales.AskNoKey()
	}
	if d := checkDetail(r); d != "" {
		return checkText(r) + "\n" + d
	}
	return checkText(r)
}

// importTarget is the dataset the rows are added to, when there is one.
func (a *app) importTarget() *dataset.Info {
	for i, d := range a.ds.list {
		if d.ID == a.ds.imp.into {
			return &a.ds.list[i]
		}
	}
	return nil
}

// importKeys are the columns that can match rows: those the table and the
// dataset both have.
func importKeys(in []dataset.Column, into *dataset.Info) []string {
	var keys []string
	for _, c := range in {
		if slices.ContainsFunc(into.Columns, func(d dataset.Column) bool { return strings.EqualFold(c.Name, d.Name) }) {
			keys = append(keys, c.Name)
		}
	}
	return keys
}

// datasetImportSheet is the sheet.
func (a *app) datasetImportSheet(c *mg.Context) {
	st := &a.ds
	im := &st.imp
	if !im.open {
		// What was pasted or read does not stay once the sheet is closed
		// and its table is kept.
		if (im.text != "" || len(im.base.Columns) > 0) && !im.keeping {
			*im = datasetImport{gen: im.gen, into: im.into}
		}
		return
	}
	p := pal(c)
	if im.paste {
		a.readPasted()
	}
	title := locales.DatasetsImportTitle()
	if im.paste {
		title = locales.DatasetsPasteTitle()
	}
	into := a.importTarget()
	if into == nil {
		im.into = ""
	}
	var replaces bool
	for _, d := range st.list {
		replaces = replaces || strings.EqualFold(d.Name, strings.TrimSpace(im.name))
	}
	sheet(c.Key("ds-import"), &im.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Column(c.Key(fmt.Sprintf("import-%d", im.gen))).Width(560).Gap(sp3).Children(func() {
			if im.paste {
				mg.TextArea(c.Key(fmt.Sprintf("paste-%d", im.tgen)), &im.text).Label(locales.DatasetsPasteLabel()).Font("monospace").Lines(5, 10).AutoFocus()
			} else {
				mg.Row(c).Gap(sp2).AlignItems(mg.Center).Padding(6, 6, 6, sp3).Radius(rControl).Background(p.bg2).Border(1, p.line).Children(func() {
					mg.Icon(c, icInbox).FontSize(iconBody).TextColor(p.ink2)
					mg.Text(c, im.src).Font("monospace").FontSize(fsCaption).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
					if button(c, locales.DatasetsChoose(), btnOpt{small: true}).Disabled(st.picking).Clicked() {
						a.importDataset()
					}
				})
			}
			redText(c, im.err)
			if im.paste {
				a.tidyNote(c)
			}
			if len(im.base.Columns) == 0 {
				return
			}
			a.importWhere(c, into)
			a.importColumns(c)
		})
		redText(c, im.fail)
		keep := locales.SettingsSkillsKeep()
		switch {
		case into != nil:
			keep = locales.DatasetsAppendRows(len(im.table.Cells))
		case replaces:
			keep = locales.SettingsSkillsReplace()
		}
		var lead func()
		if _, ok := a.opt.Pilot.(PilotTables); ok && im.paste {
			lead = func() { a.tidyButton(c) }
		}
		if sheetActionsAfter(c, &im.open, keep, len(im.table.Columns) == 0 || im.keeping || im.tidying, lead) {
			a.keepDataset()
		}
	})
}

// importWhere is where the table goes: a dataset of its own and its name,
// or the dataset its rows are added to and the column that matches them.
func (a *app) importWhere(c *mg.Context, into *dataset.Info) {
	st := &a.ds
	im := &st.imp
	if len(st.list) > 0 {
		mode := 0
		if into != nil {
			mode = 1
		}
		changed := false
		mg.Row(c).Children(func() {
			changed = segmented(c.Key("import-mode"), &mode, locales.DatasetsImportNew(), locales.DatasetsImportAppend()).Changed()
		})
		if changed {
			im.into, im.key = "", ""
			if mode == 1 {
				im.into = st.list[0].ID
				for _, d := range st.list {
					if d.ID == st.sel {
						im.into = d.ID
					}
				}
			}
			into = a.importTarget()
		}
	}
	if into == nil {
		field(c, locales.SettingsName(), func() { mg.TextInput(c, &im.name).Label(locales.SettingsName()) })
		return
	}
	keys := importKeys(im.table.Columns, into)
	if !slices.Contains(keys, im.key) {
		im.key = ""
	}
	mg.Row(c).Gap(sp4).Children(func() {
		mg.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			field(c, locales.DatasetsImportAppend(), func() {
				b := button(c, into.Name, btnOpt{icon: icDatasets, shrink: true}).Label(locales.DatasetsImportAppend())
				b.PopoverMenuButton(func(m *mg.Menu) {
					for _, d := range st.list {
						if m.Item(d.Name).Checked(d.ID == into.ID).Chosen() && d.ID != into.ID {
							im.into, im.key = d.ID, ""
						}
					}
				})
			})
		})
		mg.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			field(c, locales.DatasetsImportKey(), func() {
				shown := im.key
				if shown == "" {
					shown = locales.DatasetsImportNoKey()
				}
				b := button(c, shown, btnOpt{shrink: true}).Label(locales.DatasetsImportKey()).Disabled(len(keys) == 0)
				b.PopoverMenuButton(func(m *mg.Menu) {
					if m.Item(locales.DatasetsImportNoKey()).Checked(im.key == "").Chosen() {
						im.key = ""
					}
					for _, k := range keys {
						if m.Item(k).Checked(k == im.key).Chosen() {
							im.key = k
						}
					}
				})
			})
		})
	})
}

// importKinds are the kinds a column can be imported as.
var importKinds = []dataset.Kind{dataset.KindText, dataset.KindNumber, dataset.KindBool}

// importColumns lists the table's columns with a sample and the kind each
// is kept as, which a menu changes.
func (a *app) importColumns(c *mg.Context) {
	p := pal(c)
	im := &a.ds.imp
	t := im.table
	paneLabel(c, locales.DatasetsColumns(), locales.DatasetsRowsCount(len(t.Cells)))
	mg.Scroll(c.Key("cols")).MaxHeight(260).Radius(rControl).Background(p.bg).Border(1, p.line).Children(func() {
		for i, col := range t.Columns {
			row := mg.Row(c.Key(fmt.Sprintf("col-%d", i))).Gap(sp3).Padding(6, sp3).AlignItems(mg.Center)
			if i < len(t.Columns)-1 {
				row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
					pt.Fill(mg.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.line, 0)
				})
			}
			row.Children(func() {
				mg.Text(c, col.Name).FontWeight(fwMedium).SingleLine().Width(140).Shrink(0).TruncateMiddle()
				sample := ""
				if len(t.Cells) > 0 {
					sample = t.Cells[0][i]
				}
				mg.Text(c, sample).FontSize(fsCaption).TextColor(p.ink3).SingleLine().Grow(1).MinWidth(0)
				name := col.Name
				b := button(c.Key(fmt.Sprintf("kind-%d", i)), kindLabel(col.Kind), btnOpt{small: true}).Label(name)
				b.PopoverMenuButton(func(m *mg.Menu) {
					for _, k := range importKinds {
						if m.Item(kindLabel(k)).Checked(k == col.Kind).Chosen() && k != col.Kind {
							a.chooseImport(name, k)
						}
					}
				})
			})
		}
	})
}

// keepDataset saves the table the sheet shows, off the main thread: a new
// dataset, the one of that name replaced, or its rows added to the dataset
// chosen.
func (a *app) keepDataset() {
	st := &a.ds
	im := &st.imp
	if im.into != "" {
		a.appendDataset()
		return
	}
	t, err := im.table.Rename(im.name)
	if err != nil {
		im.fail = a.errorText(err)
		return
	}
	for _, d := range st.list {
		if strings.EqualFold(d.Name, t.Name) {
			t.ID = d.ID
		}
	}
	im.keeping, im.fail = true, ""
	store := a.opt.Pilot.Datasets()
	go func() {
		info, err := store.Save(t)
		a.post(func() { a.kept(info, err) })
	}()
}

// appendDataset adds the sheet's rows to the dataset chosen, off the main
// thread, rows whose key matches one there changing it.
func (a *app) appendDataset() {
	st := &a.ds
	im := &st.imp
	into := a.importTarget()
	if into == nil {
		return
	}
	im.keeping, im.fail = true, ""
	store := a.opt.Pilot.Datasets()
	in, key, id := im.table, im.key, into.ID
	go func() {
		info, err := func() (dataset.Info, error) {
			t, err := store.Get(id)
			if err != nil {
				return dataset.Info{}, err
			}
			merged, err := dataset.Merge(t, in, key)
			if err != nil {
				return dataset.Info{}, err
			}
			return store.Save(merged)
		}()
		a.post(func() { a.kept(info, err) })
	}()
}

// kept closes the sheet when its table was kept, and shows the dataset.
func (a *app) kept(info dataset.Info, err error) {
	st := &a.ds
	im := &st.imp
	im.keeping = false
	if err != nil {
		im.fail = a.errorText(err)
		return
	}
	im.open = false
	st.reload(a.opt.Pilot.Datasets())
	a.chooseDataset(info.ID)
}
