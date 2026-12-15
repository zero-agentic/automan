package ui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
)

// The import sheet shows a table as it would be kept, from a file or from
// pasted text: its name, and its columns with their kind and a sample of
// each. It keeps a dataset of its own, or adds the rows to one there is,
// matching them by a key column. Nothing is written before Keep.

// importer opens the import sheet, with a file the person picks or a
// field to paste into.
type importer struct {
	d       *datasetsView
	open    *mg.Signal[bool]
	picking *mg.Signal[bool]
	from    *mg.Signal[importSource]
}

// importSource is what the sheet imports: pasted text, or a file as read.
type importSource struct {
	paste bool
	path  string
	// table is the file's table, every column text, or err why it is
	// not one.
	table dataset.Table
	err   string
}

func newImporter(d *datasetsView) importer {
	return importer{d: d, open: mg.NewSignal(false), picking: mg.NewSignal(false), from: mg.NewSignalFunc(importSource{}, nil)}
}

// paste opens the sheet with a field to paste a table into.
func (im importer) paste() {
	im.from.Set(importSource{paste: true})
	im.open.Set(true)
}

// pickFile asks for a file and shows what keeping it would do. The picker,
// the reading and the parsing are off the main thread.
func (im importer) pickFile() {
	if im.picking.Peek() {
		return
	}
	a := im.d.a
	im.picking.Set(true)
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	a.async.Go(func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.DatasetsImportTitle()})
		var src importSource
		if err == nil && len(paths) > 0 {
			src.path = paths[0]
			data, perr := readImport(src.path)
			if perr == nil {
				src.table, perr = dataset.ParseText(filepath.Base(src.path), data)
			}
			if perr != nil {
				src.err = a.errorText(perr)
			}
		}
		a.post(func() {
			im.picking.Set(false)
			switch {
			case err != nil:
				im.d.c.Toast(locales.SettingsErrChange(err.Error()))
			case src.path != "":
				im.from.Set(src)
				im.open.Set(true)
			}
		})
	})
}

// readImport reads a file, unless it is more than import takes.
func readImport(path string) ([]byte, error) {
	if fi, err := os.Stat(path); err == nil && fi.Size() > dataset.MaxFileBytes {
		return nil, dataset.ErrTooBig
	}
	return os.ReadFile(path)
}

// sheet is the sheet, its form made anew each time it opens.
func (im importer) sheet() {
	sheet(im.open, func() { newImportForm(im).view() })
}

// importForm is the sheet's form while it shows.
type importForm struct {
	im    importer
	a     *app
	paste bool

	text  *mg.Signal[string] // what is pasted
	name  *mg.Signal[string]
	kinds *mg.Signal[map[string]dataset.Kind]
	// into is the dataset the rows are added to, "" for one of their own,
	// and key the column that finds the row a row updates.
	into, key *mg.Signal[string]
	fail      *mg.Signal[string] // why it was not kept
	keeping   *mg.Signal[bool]

	// Smart parse (tidy): whether the model is at work, why it failed, and
	// the text it wrote over the one pasted.
	tidying *mg.Signal[bool]
	tidyErr *mg.Signal[string]
	tidied  *mg.Signal[tidyResult]

	// base is the table as read, every column text, or why it is not one;
	// table is base with the kinds chosen; target the dataset into names.
	base   *mg.Memo[parsedTable]
	table  *mg.Memo[dataset.Table]
	target *mg.Memo[*dataset.Info]
}

type parsedTable struct {
	table dataset.Table
	err   string
}

// tidyResult is what Smart parse wrote in place of before, and the lines
// it left out.
type tidyResult struct {
	before, text string
	missed       []int
}

func newImportForm(im importer) *importForm {
	a := im.d.a
	src := im.from.Peek()
	f := &importForm{im: im, a: a, paste: src.paste,
		text: mg.NewSignal(""), name: mg.NewSignal(locales.DatasetsPastedName()),
		kinds: mg.NewSignalFunc(map[string]dataset.Kind{}, nil),
		into:  mg.NewSignal(""), key: mg.NewSignal(""), fail: mg.NewSignal(""), keeping: mg.NewSignal(false),
		tidying: mg.NewSignal(false), tidyErr: mg.NewSignal(""), tidied: mg.NewSignalFunc(tidyResult{}, nil),
	}
	f.base = mg.NewMemoFunc(func() parsedTable {
		src := im.from.Get()
		if !src.paste {
			return parsedTable{src.table, src.err}
		}
		text := f.text.Get()
		if strings.TrimSpace(text) == "" {
			return parsedTable{}
		}
		t, err := dataset.ParseText("", []byte(text))
		if err != nil {
			return parsedTable{err: a.errorText(err)}
		}
		return parsedTable{table: t}
	}, nil)
	f.table = mg.NewMemoFunc(func() dataset.Table {
		t := f.base.Get().table
		kinds := f.kinds.Get()
		for i, col := range t.Columns {
			if k := kinds[col.Name]; k != "" && k != dataset.KindText {
				// A kind the cells do not take leaves the column text.
				if nt, err := t.SetKind(i, k); err == nil {
					t = nt
				}
			}
		}
		return t
	}, nil)
	f.target = mg.NewMemo(func() *dataset.Info {
		into := f.into.Get()
		for _, d := range a.datasets.Get().List {
			if d.ID == into {
				return &d
			}
		}
		return nil
	})
	// A file picked again names the table anew.
	mg.WatchFunc(im.from.Get, func(src, _ importSource) {
		if !src.paste {
			f.name.Set(src.table.Name)
		}
	}, nil)
	return f
}

// view is the sheet's content.
func (f *importForm) view() {
	title := locales.DatasetsImportTitle()
	if f.paste {
		title = locales.DatasetsPasteTitle()
	}
	mg.Text(title).Style(titleText).Role(mg.RoleHeading)
	mg.Column().Style(s.Width(560), s.Gap(sp3)).Children(func() {
		if f.paste {
			mg.TextArea(f.text).Lines(5, 10).Label(locales.DatasetsPasteLabel()).Style(s.Font("monospace")).AutoFocus()
		} else {
			f.fileRow()
		}
		redText(func() string { return f.base.Get().err })
		if f.paste {
			f.tidyNote()
		}
		mg.Show(func() bool { return len(f.base.Get().table.Columns) > 0 }, func() {
			f.where()
			f.columns()
		})
	})
	redText(f.fail)
	var lead func()
	if _, ok := f.a.opt.Pilot.(PilotTables); ok && f.paste {
		lead = f.tidyButton
	}
	disabled := func() bool { return len(f.table.Get().Columns) == 0 || f.keeping.Get() || f.tidying.Get() }
	mg.DynamicOn(f.keepLabel, func(label string) {
		sheetActionsAfter(f.im.open, label, disabled, lead, f.keep)
	})
}

// keepLabel is the sheet's main button: Keep, Replace when a dataset has
// the name, or how many rows are added to one.
func (f *importForm) keepLabel() string {
	if f.target.Get() != nil {
		return locales.DatasetsAppendRows(len(f.table.Get().Cells))
	}
	name := strings.TrimSpace(f.name.Get())
	for _, d := range f.a.datasets.Get().List {
		if strings.EqualFold(d.Name, name) {
			return locales.SettingsSkillsReplace()
		}
	}
	return locales.SettingsSkillsKeep()
}

// fileRow is the file read, and Choose, which picks another.
func (f *importForm) fileRow() {
	mg.Row().Style(fileRowStyle).Children(func() {
		mg.Icon(icInbox).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
		mg.Text(func() string { return f.im.from.Get().path }).Style(s.Font("monospace"), s.FontSize(fsCaption), s.SingleLine(true),
			s.Grow(1), s.MinWidth(0)).TruncateMiddle()
		button(locales.DatasetsChoose(), btnOpt{small: true}).Disabled(f.im.picking).OnClick(f.im.pickFile)
	})
}

var fileRowStyle = s.Of(s.Gap(sp2), s.Align(s.Center), s.Padding(6, 6, 6, sp3), s.Radius(rControl), s.Background(pal.bg2),
	s.BorderWidth(1), s.BorderColor(pal.line))

// tidyButton is Smart parse, or what it is doing while the model works.
func (f *importForm) tidyButton() {
	mg.Show(f.tidying, func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			spinner()
			mg.Text(locales.DatasetsTidying()).Style(secondary).Role(mg.RoleStatus)
		})
	}, func() {
		button(locales.DatasetsTidy(), btnOpt{small: true, icon: icSparkle}).Tooltip(locales.DatasetsTidyTooltip(dataset.SampleLines)).
			Disabled(func() bool { return strings.TrimSpace(f.text.Get()) == "" }).OnClick(f.tidy)
	})
}

// tidyNote says why Smart parse failed, or which lines it left out, with
// Restore while the text is as it wrote it.
func (f *importForm) tidyNote() {
	redText(f.tidyErr)
	shown := func() bool { t := f.tidied.Get(); return t.text != "" && f.text.Get() == t.text }
	mg.Show(shown, func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Text(func() string {
				if m := f.tidied.Get().missed; len(m) > 0 {
					return locales.DatasetsTidyMissed(len(m), lineList(m))
				}
				return ""
			}).Style(secondary, s.Grow(1), s.MinWidth(0))
			button(locales.DatasetsTidyRestore(), btnOpt{small: true}).OnClick(func() {
				f.text.Set(f.tidied.Peek().before)
				f.tidied.Set(tidyResult{})
			})
		})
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

// tidy is Smart parse: the model of Ask Automan works out the columns of
// the pasted text from its first lines (dataset.Sample), and every line is
// read with them on this computer, the table in place of the text. Nothing
// else of the text leaves the computer, and each value stays as typed.
func (f *importForm) tidy() {
	tb, ok := f.a.opt.Pilot.(PilotTables)
	if !ok || f.tidying.Peek() {
		return
	}
	cfg := f.a.pilotConfig()
	text := f.text.Peek()
	f.tidying.Set(true)
	f.tidyErr.Set("")
	f.a.async.Go(func() {
		ctx, cancel := context.WithTimeout(f.a.ctx, checkWait)
		defer cancel()
		rule, res := tb.TableRule(ctx, cfg, dataset.Sample(text))
		var out string
		var missed []int
		var err error
		if res.OK {
			out, missed, err = rule.Apply(text)
		}
		f.a.post(func() {
			f.tidying.Set(false)
			switch {
			case !res.OK:
				f.tidyErr.Set(tidyProblem(res))
			case err != nil:
				f.tidyErr.Set(f.a.errorText(err))
			case f.text.Peek() == text:
				f.tidied.Set(tidyResult{before: text, text: out, missed: missed})
				f.text.Set(out)
			}
		})
	})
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

// where is where the table goes: a dataset of its own and its name, or the
// dataset its rows are added to and the column that matches them.
func (f *importForm) where() {
	list := func() []dataset.Info { return f.a.datasets.Get().List }
	mg.Show(func() bool { return len(list()) > 0 }, func() {
		mode := mg.NewSignal(0)
		mg.Watch(mode.Get, func(m, prev int) {
			if m == prev {
				return
			}
			f.into.Set("")
			f.key.Set("")
			if m == 1 {
				f.into.Set(f.appendTo())
			}
		})
		mg.Row().Children(func() {
			segmented(mode, locales.DatasetsImportNew(), locales.DatasetsImportAppend())
		})
	})
	mg.Show(func() bool { return f.target.Get() == nil }, func() {
		field(locales.SettingsName(), func() { mg.TextInput(f.name).Label(locales.SettingsName()) })
	}, func() {
		mg.Row().Style(s.Gap(sp4)).Children(func() {
			mg.Column().Style(halfColumn).Children(func() {
				field(locales.DatasetsImportAppend(), func() {
					mg.DynamicOn(func() string {
						if t := f.target.Get(); t != nil {
							return t.Name
						}
						return ""
					}, func(name string) {
						button(name, btnOpt{icon: icDatasets, shrink: true}).Label(locales.DatasetsImportAppend()).
							PopoverMenuButton(func(m *mg.Menu) {
								for _, d := range list() {
									m.Item(d.Name).Checked(d.ID == f.into.Peek()).OnClick(func() {
										if d.ID != f.into.Peek() {
											f.into.Set(d.ID)
											f.key.Set("")
										}
									})
								}
							})
					})
				})
			})
			mg.Column().Style(halfColumn).Children(func() {
				field(locales.DatasetsImportKey(), func() {
					mg.DynamicOn(f.chosenKey, func(key string) {
						shown := key
						if shown == "" {
							shown = locales.DatasetsImportNoKey()
						}
						button(shown, btnOpt{shrink: true}).Label(locales.DatasetsImportKey()).
							Disabled(func() bool { return len(f.keys()) == 0 }).
							PopoverMenuButton(func(m *mg.Menu) {
								m.Item(locales.DatasetsImportNoKey()).Checked(key == "").OnClick(func() { f.key.Set("") })
								for _, k := range f.keys() {
									m.Item(k).Checked(k == key).OnClick(func() { f.key.Set(k) })
								}
							})
					})
				})
			})
		})
	})
}

var halfColumn = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0))

// appendTo is the dataset rows are added to when the sheet turns to adding
// them: the one Datasets shows, or the first.
func (f *importForm) appendTo() string {
	list := f.a.datasets.Peek().List
	shown := f.im.d.shown.Peek()
	if i := slices.IndexFunc(list, func(d dataset.Info) bool { return d.ID == shown }); i >= 0 {
		return shown
	}
	if len(list) > 0 {
		return list[0].ID
	}
	return ""
}

// keys are the columns that can match rows in the dataset the rows are
// added to, and chosenKey the one chosen, "" for none.
func (f *importForm) keys() []string {
	if t := f.target.Get(); t != nil {
		return importKeys(f.table.Get().Columns, t)
	}
	return nil
}

func (f *importForm) chosenKey() string {
	if k := f.key.Get(); slices.Contains(f.keys(), k) {
		return k
	}
	return ""
}

// importKinds are the kinds a column can be imported as.
var importKinds = []dataset.Kind{dataset.KindText, dataset.KindNumber, dataset.KindBool}

// importColumn is a column of the sheet's table: its name, the first
// cell, and the kind it is kept as.
type importColumn struct {
	name, sample string
	kind         dataset.Kind
	last         bool
}

// columns lists the table's columns with a sample and the kind each is
// kept as, which a menu changes.
func (f *importForm) columns() {
	cols := mg.NewMemoFunc(func() []importColumn {
		t := f.table.Get()
		out := make([]importColumn, len(t.Columns))
		for i, col := range t.Columns {
			out[i] = importColumn{name: col.Name, kind: col.Kind, last: i == len(t.Columns)-1}
			if len(t.Cells) > 0 {
				out[i].sample = t.Cells[0][i]
			}
		}
		return out
	}, slices.Equal)
	paneLabel(locales.DatasetsColumns(), func() string { return locales.DatasetsRowsCount(len(f.table.Get().Cells)) })
	mg.ScrollView().Style(columnsBox).Children(func() {
		mg.For(cols, func(c importColumn) string { return c.name }, func(c importColumn) {
			row := mg.Row().Style(s.Gap(sp3), s.Padding(6, sp3), s.Align(s.Center))
			if !c.last {
				row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
					pt.Fill(mg.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, pal.line, 0)
				})
			}
			row.Children(func() {
				mg.Text(c.name).Style(s.FontWeight(fwMedium), s.SingleLine(true), s.Width(140), s.NoShrink(true)).TruncateMiddle()
				mg.Text(c.sample).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				button(kindLabel(c.kind), btnOpt{small: true}).Label(c.name).PopoverMenuButton(func(m *mg.Menu) {
					for _, k := range importKinds {
						m.Item(kindLabel(k)).Checked(k == c.kind).OnClick(func() {
							if k != c.kind {
								f.chooseKind(c.name, k)
							}
						})
					}
				})
			})
		})
	})
}

var columnsBox = s.Of(s.MaxHeight(260), s.Radius(rControl), s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line))

// chooseKind keeps a column as kind, or says why its cells do not take it.
func (f *importForm) chooseKind(name string, kind dataset.Kind) {
	t := f.table.Peek()
	if _, err := t.SetKind(t.Index(name), kind); err != nil {
		f.fail.Set(f.a.errorText(err))
		return
	}
	f.fail.Set("")
	kinds := map[string]dataset.Kind{}
	for k, v := range f.kinds.Peek() {
		kinds[k] = v
	}
	kinds[name] = kind
	f.kinds.Set(kinds)
}

// keep saves the table the sheet shows, off the main thread: a new
// dataset, the one of that name replaced, or its rows added to the
// dataset chosen, a row whose key matches one there changing it.
func (f *importForm) keep() {
	store := f.a.opt.Pilot.Datasets()
	f.fail.Set("")
	if into := f.target.Peek(); into != nil {
		in, key, id := f.table.Peek(), f.chosenKey(), into.ID
		f.keeping.Set(true)
		f.a.async.Go(func() {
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
			f.a.post(func() { f.kept(info, err) })
		})
		return
	}
	t, err := f.table.Peek().Rename(f.name.Peek())
	if err != nil {
		f.fail.Set(f.a.errorText(err))
		return
	}
	for _, d := range f.a.datasets.Peek().List {
		if strings.EqualFold(d.Name, t.Name) {
			t.ID = d.ID
		}
	}
	f.keeping.Set(true)
	f.a.async.Go(func() {
		info, err := store.Save(t)
		f.a.post(func() { f.kept(info, err) })
	})
}

// kept closes the sheet when its table was kept, and shows the dataset.
func (f *importForm) kept(info dataset.Info, err error) {
	f.keeping.Set(false)
	if err != nil {
		f.fail.Set(f.a.errorText(err))
		return
	}
	f.im.open.Set(false)
	f.a.readDatasets()
	f.a.datasetShown.Set(info.ID)
}
