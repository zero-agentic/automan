package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/llm"
)

// The import sheet shows a table as it would be kept, from a file or from
// pasted text: its name, its columns with their kind, a sample of each, and
// the columns left out. Nothing is written before Keep.

// datasetImport is the sheet.
type datasetImport struct {
	open    bool
	paste   bool   // the text is typed, not read from src
	src     string // the file's path
	text    string // what is pasted
	parsed  string // the text last read
	name    string
	table   dataset.Table
	left    []dataset.Left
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
		var left []dataset.Left
		var perr error
		if err == nil && len(paths) > 0 {
			var data []byte
			if data, perr = readImport(paths[0]); perr == nil {
				t, left, perr = dataset.Parse(filepath.Base(paths[0]), data, keychain)
			}
		}
		a.post(func() {
			st.picking = false
			switch {
			case err != nil:
				a.toasts = append(a.toasts, locales.SettingsErrChange(err.Error()))
			case len(paths) > 0:
				im := &st.imp
				im.set(datasetImport{open: true, src: paths[0], table: t, left: left, name: t.Name, gen: im.gen + 1})
				if perr != nil {
					im.err = a.errorText(perr)
				}
			}
		})
	}()
}

// readImport reads a file, unless it is more than import takes.
func readImport(path string) ([]byte, error) {
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxImport {
		return nil, errTooBig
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
	im.table, im.left, im.err, im.fail, im.tidyErr = dataset.Table{}, nil, "", "", ""
	if strings.TrimSpace(im.text) == "" {
		return
	}
	t, left, err := dataset.Parse("", []byte(im.text), a.opt.Pilot.Datasets().Keychain())
	if err != nil {
		im.err = a.errorText(err)
		return
	}
	im.table, im.left = t, left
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
	cfg := a.settings.PilotConfig()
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
func tidyProblem(r llm.CheckResult) string {
	switch r.Problem {
	case llm.CheckNoModel:
		return locales.AskSetupModel()
	case llm.CheckNoKey:
		return locales.AskNoKey()
	}
	if d := checkDetail(r); d != "" {
		return checkText(r) + "\n" + d
	}
	return checkText(r)
}

// leftWhy says why Parse left a column out.
func leftWhy(l dataset.Left) string {
	if l.Reason == dataset.ReasonShort {
		return locales.DatasetsLeftShort(dataset.MinSecret)
	}
	return locales.DatasetsLeftSecret()
}

// datasetImportSheet is the sheet.
func (a *app) datasetImportSheet(c *mg.Context) {
	st := &a.ds
	im := &st.imp
	if !im.open {
		// What was pasted or read does not stay once the sheet is closed
		// and its table is kept.
		if (im.text != "" || len(im.table.Columns) > 0) && !im.keeping {
			im.set(datasetImport{gen: im.gen})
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
			if len(im.table.Columns) == 0 {
				return
			}
			field(c, locales.SettingsName(), func() { mg.TextInput(c, &im.name).Label(locales.SettingsName()) })
			a.importColumns(c, store.Keychain())
		})
		redText(c, im.fail)
		keep := locales.SettingsSkillsKeep()
		if replaces {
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

// importColumns lists the table's columns with a sample and the kind each
// has, and the columns left out.
func (a *app) importColumns(c *mg.Context, keychain bool) {
	p := pal(c)
	im := &a.ds.imp
	t := im.table
	paneLabel(c, locales.DatasetsColumns(), locales.DatasetsRowsCount(len(t.Cells)))
	mg.Scroll(c.Key("cols")).MaxHeight(260).Radius(rControl).Background(p.bg).Border(1, p.line).Children(func() {
		for i, col := range t.Columns {
			last := i == len(t.Columns)-1 && len(im.left) == 0
			row := mg.Row(c.Key(fmt.Sprintf("col-%d", i))).Gap(sp3).Padding(6, sp3).AlignItems(mg.Center)
			if !last {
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
				kind := 0
				if col.Kind == dataset.KindSecret {
					kind = 1
				}
				seg := mg.Segmented(c.Key(fmt.Sprintf("kind-%d", i)), &kind, locales.DatasetsKindText(), locales.DatasetsKindSecret()).Label(col.Name)
				seg.Disabled(!keychain)
				if seg.Changed() {
					to := dataset.KindText
					if kind == 1 {
						to = dataset.KindSecret
					}
					if nt, err := im.table.SetKind(i, to); err != nil {
						im.fail = a.errorText(err)
					} else {
						im.table, im.fail = nt, ""
					}
				}
			})
		}
		for i, l := range im.left {
			row := mg.Row(c.Key(fmt.Sprintf("left-%d", i))).Gap(sp3).Padding(6, sp3).AlignItems(mg.Center)
			row.Children(func() {
				mg.Text(c, l.Column).FontWeight(fwMedium).SingleLine().Width(140).Shrink(0).TruncateMiddle().TextColor(p.ink2)
				mg.Text(c, locales.DatasetsNotImported()+" · "+leftWhy(l)).FontSize(fsCaption).TextColor(p.ink3).SingleLine().Grow(1).MinWidth(0)
			})
		}
	})
}

// keepDataset saves the table the sheet shows, off the main thread: a new
// dataset, or the one of that name, replaced.
func (a *app) keepDataset() {
	st := &a.ds
	im := &st.imp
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
		a.post(func() {
			im.keeping = false
			if err != nil {
				im.fail = a.errorText(err)
				return
			}
			im.open = false
			st.reload(store)
			if a.nj.open {
				a.chooseJobDataset(info.ID)
				return
			}
			a.chooseDataset(info.ID)
		})
	}()
}
