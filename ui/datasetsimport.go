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

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
)

// The import sheet shows a table as it would be kept, from a file or from
// pasted text: its name, its columns with their kind and a sample of each,
// and for each column whose header looks secret the choice to make it
// secret, keep it as text or leave it out. It keeps a dataset of its own, or
// adds the rows to one there is, matching them by a key column. Nothing is
// written before Keep.

// secretChoice is what becomes of a column whose header looks secret.
type secretChoice int

const (
	choiceSecret secretChoice = iota
	choiceText
	choiceOut
)

// datasetImport is the sheet.
type datasetImport struct {
	open   bool
	paste  bool   // the text is typed, not read from src
	src    string // the file's path
	text   string // what is pasted
	parsed string // the text last read
	name   string
	// base is the table as read, every column text; table is base with the
	// kinds chosen (kinds) and what becomes of the columns that look secret
	// (looks), by column name.
	base  dataset.Table
	table dataset.Table
	looks map[string]secretChoice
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

// set replaces what the sheet holds, zeroing the secret cells it read.
func (im *datasetImport) set(next datasetImport) {
	im.table.Close()
	*im = next
}

// kind is the kind a column of base is kept as.
func (im *datasetImport) kind(name string) dataset.Kind {
	if ch, ok := im.looks[name]; ok {
		if ch == choiceSecret {
			return dataset.KindSecret
		}
		return dataset.KindText
	}
	if k := im.kinds[name]; k != "" {
		return k
	}
	return dataset.KindText
}

// rebuild makes table again from base with the choices; a column whose kind
// its cells do not take stays text, and failed says why, by column.
func (im *datasetImport) rebuild() (failed map[string]error) {
	im.table.Close()
	t := im.base
	for i := len(t.Columns) - 1; i >= 0; i-- {
		if ch, ok := im.looks[t.Columns[i].Name]; ok && ch == choiceOut {
			if len(t.Columns) == 1 {
				im.table = dataset.Table{}
				return nil
			}
			t, _ = t.DeleteColumn(i)
		}
	}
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

// importParsed shows a table just read. A column whose header looks secret
// is made secret where the keychain can keep it and its values are long
// enough, and left out where not, until the person chooses otherwise; the
// choices made for columns of the same name stay.
func (im *datasetImport) importParsed(t dataset.Table, keychain bool) {
	im.base = t
	looks := map[string]secretChoice{}
	for _, col := range t.Columns {
		if !dataset.LooksSecret(col.Name) {
			continue
		}
		looks[col.Name] = choiceOut
		if prev, ok := im.looks[col.Name]; ok {
			looks[col.Name] = prev
		} else if keychain {
			looks[col.Name] = choiceSecret
		}
	}
	im.looks = looks
	if im.kinds == nil {
		im.kinds = map[string]dataset.Kind{}
	}
	failed := im.rebuild()
	for name := range failed {
		if _, ok := im.looks[name]; ok {
			im.looks[name] = choiceOut
		} else {
			delete(im.kinds, name)
		}
	}
	if len(failed) > 0 {
		im.rebuild()
	}
}

// choose applies a choice for a column, or puts the last one back and says
// why the cells do not take it.
func (a *app) chooseImport(name string, change func(im *datasetImport)) {
	im := &a.ds.imp
	looks, looked := im.looks[name]
	kinds := im.kinds[name]
	change(im)
	im.fail = ""
	if err := im.rebuild()[name]; err != nil {
		if looked {
			im.looks[name] = looks
		}
		im.kinds[name] = kinds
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
	keychain := a.opt.Pilot.Datasets().Keychain()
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
				im.set(datasetImport{open: true, src: paths[0], name: t.Name, into: im.into, key: im.key, gen: im.gen + 1})
				if perr != nil {
					im.err = a.errorText(perr)
					return
				}
				im.importParsed(t, keychain)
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
	im.set(datasetImport{open: true, paste: true, name: locales.DatasetsPastedName(), gen: im.gen + 1})
}

// readPasted reads the text again when it changed.
func (a *app) readPasted() {
	im := &a.ds.imp
	if im.text == im.parsed {
		return
	}
	im.parsed = im.text
	im.table.Close()
	im.base, im.table, im.err, im.fail, im.tidyErr = dataset.Table{}, dataset.Table{}, "", "", ""
	if strings.TrimSpace(im.text) == "" {
		return
	}
	t, err := dataset.ParseText("", []byte(im.text))
	if err != nil {
		im.err = a.errorText(err)
		return
	}
	im.importParsed(t, a.opt.Pilot.Datasets().Keychain())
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
// dataset both have, neither secret.
func importKeys(in []dataset.Column, into *dataset.Info) []string {
	var keys []string
	for _, c := range in {
		if c.Kind == dataset.KindSecret {
			continue
		}
		for _, d := range into.Columns {
			if strings.EqualFold(c.Name, d.Name) && d.Kind != dataset.KindSecret {
				keys = append(keys, c.Name)
				break
			}
		}
	}
	return keys
}

// secretInto are the secret columns of the table that the dataset has as
// columns that are not secret, where appending would keep them in the clear.
func secretInto(in []dataset.Column, into *dataset.Info) []string {
	var out []string
	for _, c := range in {
		if c.Kind != dataset.KindSecret {
			continue
		}
		for _, d := range into.Columns {
			if strings.EqualFold(c.Name, d.Name) && d.Kind != dataset.KindSecret {
				out = append(out, c.Name)
			}
		}
	}
	return out
}

// datasetImportSheet is the sheet.
func (a *app) datasetImportSheet(c *mg.Context) {
	st := &a.ds
	im := &st.imp
	if !im.open {
		// What was pasted or read does not stay once the sheet is closed
		// and its table is kept.
		if (im.text != "" || len(im.base.Columns) > 0) && !im.keeping {
			im.set(datasetImport{gen: im.gen, into: im.into})
		}
		return
	}
	p := pal(c)
	if im.paste {
		a.readPasted()
	}
	store := a.opt.Pilot.Datasets()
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
			a.secretBanners(c, store.Keychain())
			if len(im.table.Columns) > 0 {
				a.importColumns(c, store.Keychain())
			}
		})
		var plain []string
		if into != nil {
			plain = secretInto(im.table.Columns, into)
		}
		for _, col := range plain {
			redText(c, locales.DatasetsErrSecretInto(col))
		}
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
		if sheetActionsAfter(c, &im.open, keep, len(im.table.Columns) == 0 || len(plain) > 0 || im.keeping || im.tidying, lead) {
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

// secretBanners asks, for each column whose header looks secret, what to do
// with it: make it secret, keep it as text, or leave it out.
func (a *app) secretBanners(c *mg.Context, keychain bool) {
	p := pal(c)
	im := &a.ds.imp
	for i, col := range im.base.Columns {
		cur, ok := im.looks[col.Name]
		if !ok {
			continue
		}
		name := col.Name
		box := mg.Row(c.Key(fmt.Sprintf("looks-%d", i))).Gap(sp2).AlignItems(mg.Center).Padding(sp2, sp2, sp2, sp3).Radius(rControl).
			Background(p.amberTint).Border(1, p.amberLine).Role(mg.RoleGroup).Label(locales.DatasetsLooksSecret(name))
		box.Children(func() {
			mg.Icon(c, icLock).FontSize(iconBody).TextColor(p.amber)
			mg.Text(c, locales.DatasetsLooksSecret(name)).FontWeight(fwMedium).Grow(1).MinWidth(0)
			for _, o := range []struct {
				choice secretChoice
				label  string
				off    bool
			}{{choiceSecret, locales.DatasetsMakeSecret(), !keychain}, {choiceText, locales.DatasetsKeepText(), false}, {choiceOut, locales.DatasetsLeaveOut(), false}} {
				kind := btnDefault
				if o.choice == cur {
					kind = btnPrimary
				}
				if button(c, o.label, btnOpt{small: true, kind: kind}).Disabled(o.off).Clicked() && o.choice != cur {
					a.chooseImport(name, func(im *datasetImport) { im.looks[name] = o.choice })
				}
			}
		})
	}
}

// importKinds are the kinds a column can be imported as.
var importKinds = []dataset.Kind{dataset.KindText, dataset.KindNumber, dataset.KindBool, dataset.KindSecret}

// importColumns lists the table's columns with a sample and the kind each
// is kept as, which a menu changes.
func (a *app) importColumns(c *mg.Context, keychain bool) {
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
						item := m.Item(kindLabel(k)).Checked(k == col.Kind).Disabled(k == dataset.KindSecret && !keychain)
						if !item.Chosen() || k == col.Kind {
							continue
						}
						a.chooseImport(name, func(im *datasetImport) {
							if _, ok := im.looks[name]; ok && (k == dataset.KindSecret || k == dataset.KindText) {
								im.looks[name] = choiceText
								if k == dataset.KindSecret {
									im.looks[name] = choiceSecret
								}
								return
							}
							delete(im.looks, name)
							im.kinds[name] = k
						})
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
// thread, rows whose key matches one there changing it. A dataset with
// secret cells asks the person first (the system's prompt).
func (a *app) appendDataset() {
	st := &a.ds
	im := &st.imp
	into := a.importTarget()
	if into == nil {
		return
	}
	im.keeping, im.fail = true, ""
	store := a.opt.Pilot.Datasets()
	in, key, id, name := im.table, im.key, into.ID, into.Name
	go func() {
		info, err := func() (dataset.Info, error) {
			t, err := store.Get(id)
			if err != nil {
				return dataset.Info{}, err
			}
			if t.HasSecret() {
				x, err := store.Unlock(a.ctx, id, locales.DatasetsUnlockReason(name))
				if err != nil {
					return dataset.Info{}, err
				}
				defer x.Close()
				if t, err = t.WithSecrets(x); err != nil {
					return dataset.Info{}, err
				}
			}
			merged, err := dataset.Merge(t, in, key)
			if err != nil {
				return dataset.Info{}, err
			}
			defer merged.Close()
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
	switch {
	case cancelled(err):
		return
	case err != nil:
		im.fail = a.errorText(err)
		return
	}
	im.open = false
	st.reload(a.opt.Pilot.Datasets())
	a.chooseDataset(info.ID)
}
