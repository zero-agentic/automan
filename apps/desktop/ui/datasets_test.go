package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
)

// tablesPilot is the runner over datasets in a test's folder, whose model
// answers Smart parse with rule.
type tablesPilot struct {
	*operator.Runner
	mu      sync.Mutex
	rule    dataset.Rule
	ruleRes ai.CheckResult
	samples []string
}

func (p *tablesPilot) TableRule(_ context.Context, _ operator.Config, sample string) (dataset.Rule, ai.CheckResult) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.samples = append(p.samples, sample)
	return p.rule, p.ruleRes
}

// newDatasetsApp is the app on the Datasets page, over no datasets yet.
func newDatasetsApp(t *testing.T) (*testApp, *tablesPilot) {
	t.Helper()
	ta := newTestApp(t, fakeapi.NoPhones)
	dir := t.TempDir()
	templates, err := operator.OpenTemplates(filepath.Join(dir, "templates.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := operator.New(operator.Options{Datasets: dataset.Open(filepath.Join(dir, "datasets")), Templates: templates})
	t.Cleanup(r.Close)
	p := &tablesPilot{Runner: r}
	ta.opt.Pilot = p
	ta.page.Set(pageDatasets)
	return ta, p
}

// saveDataset keeps the table of a CSV text.
func saveDataset(t *testing.T, p interface{ Datasets() *dataset.Store }, name, csv string) dataset.Info {
	t.Helper()
	tbl, err := dataset.ParseText(name+".csv", []byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	info, err := p.Datasets().Save(tbl)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

const accountsCSV = "Email,Password,Region\nli.na@corp-test.com,Tr0ub4dor&3,East\nwang.qiang@corp-test.com,Hunter2-Rocks,North\n"

// kept runs what goroutines posted, frame by frame, until the dataset
// with that id is kept as cond wants it.
func kept(t *testing.T, ta *testApp, tt *mg.Tester, p *tablesPilot, id string, cond func(dataset.Table) bool) dataset.Table {
	t.Helper()
	var got dataset.Table
	ta.waitFor(t, "the dataset kept", func() bool {
		tt.Frame()
		var err error
		got, err = p.Datasets().Get(id)
		return err == nil && cond(got)
	})
	return got
}

// cellIs wants the cell at row and col to hold text.
func cellIs(row, col int, text string) func(dataset.Table) bool {
	return func(t dataset.Table) bool { return row < len(t.Cells) && t.Cells[row][col] == text }
}

// clickRow clicks the number of the row that shows text, with mods held.
func clickRow(t *testing.T, tt *mg.Tester, text string, mods mg.Modifiers) {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("no %q in %q", text, tt.Texts())
	}
	tt.HoldModifiers(mods)
	tt.ClickAt(mg.Point{X: r.X - 20, Y: r.Y + r.H/2})
	tt.HoldModifiers(0)
}

// doubleClick double clicks the text.
func doubleClick(t *testing.T, tt *mg.Tester, text string) {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("no %q in %q", text, tt.Texts())
	}
	tt.ClickCount(r.Center(), 1)
	tt.ClickCount(r.Center(), 2)
}

// edited is the text of the cell being edited, and whether one is.
func edited(tt *mg.Tester) (string, bool) {
	for _, a := range tt.AccessAll() {
		if a.Role == mg.RoleTextField {
			return a.Value, true
		}
	}
	return "", false
}

// Text typed with a cell chosen replaces it, as in a spreadsheet, and an
// input method composes in the cell; Enter keeps it in the dataset.
func TestDatasetTypingEditsTheChosenCell(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Accounts", accountsCSV)
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, "East")
	if _, ok := edited(tt); ok {
		t.Fatal("a click edits the cell")
	}
	tt.Type("Central")
	tt.Key(0, mg.KeyEnter)
	kept(t, ta, tt, p, info.ID, cellIs(0, 2, "Central"))

	tt.Key(0, mg.KeyLeft)
	tt.Compose("ni", 2)
	tt.Compose("你", 1)
	tt.Type("你好")
	tt.Key(0, mg.KeyEnter)
	got := kept(t, ta, tt, p, info.ID, cellIs(0, 1, "你好"))
	if got.Cells[0][2] != "Central" || got.Cells[1][1] != "Hunter2-Rocks" {
		t.Errorf("other cells changed: %q", got.Cells)
	}
}

// A double click edits a cell keeping its text: Escape leaves it as it
// was, Enter keeps the edit, and Tab keeps it and goes on to the next cell.
func TestDatasetDoubleClickEditsACell(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Accounts", accountsCSV)
	tt := newTester(t, ta.view, 1280, 820)
	doubleClick(t, tt, "North")
	if text, ok := edited(tt); !ok || text != "North" {
		t.Fatalf("a double click edits %q (%v)", text, ok)
	}
	tt.Command("selectAll")
	tt.Type("Gone")
	tt.Key(0, mg.KeyEscape)
	settle(tt)
	if !tt.HasExactText("North") || tt.HasExactText("Gone") {
		t.Fatalf("after Escape: %q", tt.Texts())
	}

	doubleClick(t, tt, "North")
	tt.Command("selectAll")
	tt.Type("South")
	tt.Key(0, mg.KeyEnter)
	kept(t, ta, tt, p, info.ID, cellIs(1, 2, "South"))

	doubleClick(t, tt, "Tr0ub4dor&3")
	tt.Command("selectAll")
	tt.Type("secret")
	tt.Key(0, mg.KeyTab)
	tt.Type("West")
	tt.Key(0, mg.KeyEnter)
	got := kept(t, ta, tt, p, info.ID, cellIs(0, 2, "West"))
	if got.Cells[0][1] != "secret" || got.Cells[1][2] != "South" {
		t.Errorf("after Tab: %q", got.Cells)
	}
}

// A value its column's kind does not take is refused: the cell keeps its
// text, and a toast says why.
func TestDatasetRefusedEdit(t *testing.T) {
	ta, p := newDatasetsApp(t)
	tbl, err := dataset.ParseText("Stores.csv", []byte("Store,Visits\nNorth Gate,12\n"))
	if err == nil {
		tbl, err = tbl.SetKind(1, dataset.KindNumber)
	}
	if err != nil {
		t.Fatal(err)
	}
	info, err := p.Datasets().Save(tbl)
	if err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, "12")
	tt.Type("many")
	tt.Key(0, mg.KeyEnter)
	if !tt.HasText(locales.DatasetsErrCellValue(1, "Visits", locales.DatasetsKindNumber())) || !tt.HasExactText("12") {
		t.Fatalf("no reason, or the cell lost its text: %q", tt.Texts())
	}
	if got, _ := p.Datasets().Get(info.ID); got.Cells[0][1] != "12" || !got.Updated.Equal(info.Updated) {
		t.Errorf("kept %q", got.Cells)
	}
}

// Rows chosen by their numbers are copied and deleted together, from the
// toolbar or Backspace, and Undo puts them back with their ids.
func TestDatasetChosenRows(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Stores", "Name\nNorth Gate\nOld Port\nHarbor\n")
	before, _ := p.Datasets().Get(info.ID)
	tt := newTester(t, ta.view, 1280, 820)
	clickRow(t, tt, "North Gate", 0)
	clickRow(t, tt, "Harbor", mg.Cmd)
	if !tt.HasText(locales.DatasetsRowsSelected(2)) {
		t.Fatalf("no toolbar: %q", tt.Texts())
	}
	press(t, tt, locales.DatasetsDuplicate())
	want := [][]string{{"North Gate"}, {"Old Port"}, {"Harbor"}, {"North Gate"}, {"Harbor"}}
	kept(t, ta, tt, p, info.ID, func(t dataset.Table) bool { return fmt.Sprint(t.Cells) == fmt.Sprint(want) })
	if !tt.HasText(locales.DatasetsRowsSelected(2)) {
		t.Fatalf("the copies are not chosen: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyBackspace)
	kept(t, ta, tt, p, info.ID, func(t dataset.Table) bool { return t.Rows == 3 })
	if tt.HasText(locales.DatasetsRowsSelected(2)) {
		t.Fatalf("still chosen after Backspace: %q", tt.Texts())
	}

	clickRow(t, tt, "Old Port", 0)
	clickRow(t, tt, "Harbor", mg.Shift)
	press(t, tt, locales.SettingsDelete())
	kept(t, ta, tt, p, info.ID, func(t dataset.Table) bool { return t.Rows == 1 })
	press(t, tt, locales.JobsUndo())
	got := kept(t, ta, tt, p, info.ID, func(t dataset.Table) bool { return t.Rows == 3 })
	if fmt.Sprint(got.Cells) != fmt.Sprint(before.Cells) || fmt.Sprint(got.RowIDs) != fmt.Sprint(before.RowIDs) {
		t.Errorf("Undo: %q %q, was %q %q", got.Cells, got.RowIDs, before.Cells, before.RowIDs)
	}
}

// Rows and columns are added, renamed, sorted and deleted from the grid and
// their menus, and every change is in the store.
func TestDatasetStructureEdits(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Stores", "Name,City\nNorth Gate,Shanghai\nOld Port,Qingdao\n")
	tt := newTester(t, ta.view, 1280, 820)
	get := func(cond func(dataset.Table) bool) dataset.Table {
		t.Helper()
		return kept(t, ta, tt, p, info.ID, cond)
	}
	field := func(text string) {
		tt.Type(text)
		tt.Key(0, mg.KeyEnter)
	}

	// New row appends an empty row without auto-selecting a cell; typing
	// before clicking does not fill it, while clicking its first cell does.
	press(t, tt, locales.DatasetsAddRow())
	get(func(t dataset.Table) bool { return t.Rows == 3 })
	tt.Type("Ignored")
	tt.Frame()
	if got, _ := p.Datasets().Get(info.ID); got.Rows != 3 || got.Cells[2][0] != "" {
		t.Fatalf("addRow auto-selected a cell: rows=%d row 3 col 0 = %q", got.Rows, got.Cells[2][0])
	}
	r2, ok := tt.Find("Old Port")
	if !ok {
		t.Fatal("missing Old Port cell")
	}
	tt.ClickAt(mg.Point{X: r2.X + r2.W/2, Y: r2.Y + gridRowHeight + r2.H/2})
	tt.Frame()
	field("Harbor")
	get(cellIs(2, 0, "Harbor"))

	// The row number shows the row's menu under the pointer.
	r, _ := tt.Find("North Gate")
	tt.MoveTo(mg.Point{X: r.X - 50, Y: r.Y + r.H/2})
	press(t, tt, locales.DatasetsRowMenu(1))
	press(t, tt, locales.DatasetsDeleteRow(1))
	get(func(t dataset.Table) bool { return t.Rows == 2 && t.Cells[0][0] == "Old Port" })

	// + at the end of the header adds a column and edits its name.
	press(t, tt, locales.DatasetsAddColumn())
	field("Phone")
	get(func(t dataset.Table) bool { return len(t.Columns) == 3 && t.Columns[2].Name == "Phone" })

	press(t, tt, locales.DatasetsColumnMenu("City"))
	press(t, tt, locales.DatasetsRenameColumn())
	field("Town")
	get(func(t dataset.Table) bool { return t.Columns[1].Name == "Town" })

	// A name another column has is refused, and the column keeps its own.
	press(t, tt, locales.DatasetsColumnMenu("Phone"))
	press(t, tt, locales.DatasetsRenameColumn())
	field("town")
	if !tt.HasText(locales.DatasetsErrDuplicateColumn()) || !tt.HasText(locales.DatasetsColumnMenu("Phone")) {
		t.Fatalf("a taken name: %q", tt.Texts())
	}

	// A kind the cells do not take is refused.
	press(t, tt, locales.DatasetsColumnMenu("Town"))
	press(t, tt, locales.DatasetsKindBool())
	if got, _ := p.Datasets().Get(info.ID); got.Columns[1].Kind != dataset.KindText {
		t.Fatalf("a kind the cells do not take: %+v", got.Columns)
	}

	press(t, tt, locales.DatasetsColumnMenu("Name"))
	press(t, tt, locales.DatasetsSortAscending())
	get(func(t dataset.Table) bool { return t.Cells[0][0] == "Harbor" && t.Cells[1][0] == "Old Port" })

	press(t, tt, locales.DatasetsColumnMenu("Town"))
	press(t, tt, locales.DatasetsInsertLeft())
	tt.Key(0, mg.KeyEnter)
	get(func(t dataset.Table) bool {
		return len(t.Columns) == 4 && t.Columns[1].Name == locales.DatasetsNewColumn()
	})

	// A click on the name edits it in place.
	title, ok := tt.AccessByRole(mg.RoleButton, "Stores")
	if !ok {
		t.Fatal("no title")
	}
	tt.ClickAt(title.Bounds.Center())
	field("Shops")
	get(func(t dataset.Table) bool { return t.Name == "Shops" })
}

// Edits made in a row are kept off the main thread, one after the other: all
// of them reach the store, in order.
func TestDatasetEditsAreKeptInOrder(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Stores", "Name,City\nNorth Gate,Shanghai\n")
	tt := newTester(t, ta.view, 1280, 820)
	for range 3 {
		press(t, tt, locales.DatasetsAddRow())
	}
	press(t, tt, locales.DatasetsAddColumn())
	tt.Type("Phone")
	tt.Key(0, mg.KeyEnter)
	kept(t, ta, tt, p, info.ID, func(t dataset.Table) bool {
		return t.Rows == 4 && len(t.Columns) == 3 && t.Columns[2].Name == "Phone" && t.Cells[0][0] == "North Gate"
	})
}

// A write-back while the dataset shows is read into the grid within
// listRefresh, and an edit after it keeps the written column.
func TestDatasetReadsAWriteBack(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Stores", "Name\nNorth Gate\nOld Port\n")
	tt := newTester(t, ta.view, 1280, 820)
	tbl, _ := p.Datasets().Get(info.ID)
	if _, err := p.Datasets().WriteColumns(info.ID, []dataset.Write{{Column: "Open", Kind: dataset.KindBool,
		Values: map[string]string{tbl.RowIDs[0]: "true"}}}); err != nil {
		t.Fatal(err)
	}
	tt.Advance(listRefresh)
	if !tt.HasText(locales.DatasetsColumnMenu("Open")) {
		t.Fatalf("the write-back is not read: %q", tt.Texts())
	}
	press(t, tt, "Old Port")
	tt.Type("Old Pier")
	tt.Key(0, mg.KeyEnter)
	got := kept(t, ta, tt, p, info.ID, cellIs(1, 0, "Old Pier"))
	if len(got.Columns) != 2 || got.Cells[0][1] != "true" {
		t.Errorf("after the edit: %+v %q", got.Columns, got.Cells)
	}
}

// Undo on the Datasets page puts back what a task's write-back replaced.
func TestDatasetUndoWriteBack(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Stores", "Name\nNorth Gate\nOld Port\n")
	tbl, _ := p.Datasets().Get(info.ID)
	src := &dataset.Origin{Job: "job1", Title: "Check stores"}
	if _, err := p.Datasets().WriteColumns(info.ID, []dataset.Write{{Column: "Open", Kind: dataset.KindBool, Source: src,
		Values: map[string]string{tbl.RowIDs[0]: "true"}}}); err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, locales.JobsUndo())
	kept(t, ta, tt, p, info.ID, func(t dataset.Table) bool { return len(t.Columns) == 1 })
	ta.waitFor(t, "Undo to go", func() bool { tt.Frame(); return !tt.HasText(locales.JobsUndo()) })
}

// Export writes a CSV of every column; Delete asks first.
func TestDatasetExportAndDelete(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Accounts", accountsCSV)
	dir := t.TempDir()
	ta.exportTo = func() (string, error) { return dir, nil }
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, locales.DatasetsExport())
	ta.waitFor(t, "the export", func() bool {
		tt.Frame()
		return tt.HasText(locales.DatasetsExported("Accounts.csv", filepath.Base(dir)))
	})
	data, err := os.ReadFile(filepath.Join(dir, "Accounts.csv"))
	if s := string(data); err != nil || !strings.Contains(s, "Password") || !strings.Contains(s, "Tr0ub4dor&3") {
		t.Fatalf("export (%v): %q", err, data)
	}

	press(t, tt, locales.DatasetsMenu("Accounts"))
	press(t, tt, locales.DatasetsDeleteDataset())
	if _, err := p.Datasets().Get(info.ID); err != nil {
		t.Fatal("deleted before the answer")
	}
	del, ok := tt.AccessByRole(mg.RoleButton, locales.SettingsDelete())
	if !ok {
		t.Fatalf("no question: %q", tt.Texts())
	}
	tt.ClickAt(del.Bounds.Center())
	if _, err := p.Datasets().Get(info.ID); err == nil {
		t.Fatal("not deleted")
	}
	settle(tt)
	if !tt.HasText(locales.DatasetsEmpty()) || tt.HasText("Tr0ub4dor&3") {
		t.Errorf("the deleted dataset still shows: %q", tt.Texts())
	}
}

// The grid makes the rows it shows, not the ten thousand it has.
func TestDatasetGridMakesVisibleRows(t *testing.T) {
	ta, p := newDatasetsApp(t)
	var b strings.Builder
	b.WriteString("Name,City\n")
	for i := range 10000 {
		fmt.Fprintf(&b, "Store %d,City %d\n", i+1, i+1)
	}
	saveDataset(t, p, "Stores", b.String())
	tt := newTester(t, ta.view, 1280, 820)
	if !tt.HasExactText("Store 1") || tt.HasExactText("Store 500") {
		t.Errorf("rows made: %d texts", len(tt.Texts()))
	}
}

// A file is shown before it is kept, and nothing is written until Keep.
func TestDatasetImportWritesOnKeep(t *testing.T) {
	ta, p := newDatasetsApp(t)
	file := filepath.Join(t.TempDir(), "accounts.csv")
	writeFile(t, file, accountsCSV)
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, locales.DatasetsImport())
	ta.waitFor(t, "the import sheet", func() bool { tt.Frame(); return tt.HasText(locales.DatasetsImportTitle()) })
	for _, want := range []string{"Password", "Email", "Tr0ub4dor&3"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q in the import sheet: %q", want, tt.Texts())
		}
	}
	if list, _ := p.Datasets().List(); len(list) != 0 {
		t.Fatalf("import wrote %v before Keep", list)
	}
	press(t, tt, locales.SettingsSkillsKeep())
	var list []dataset.Info
	ta.waitFor(t, "the dataset kept", func() bool { list, _ = p.Datasets().List(); return len(list) == 1 })
	if list[0].Name != "accounts" || len(list[0].Columns) != 3 {
		t.Fatalf("after Keep: %+v", list)
	}
}

// A column's kind is chosen before Keep, and one its cells do not take is
// refused in red.
func TestDatasetImportKinds(t *testing.T) {
	ta, p := newDatasetsApp(t)
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), "Store,Visits,Open\nNorth Gate,12,true\nOld Port,7,false\n")
	press(t, tt, "Visits")
	press(t, tt, locales.DatasetsKindNumber())
	press(t, tt, "Store")
	press(t, tt, locales.DatasetsKindBool())
	if !tt.HasText(locales.DatasetsErrCellValue(1, "Store", locales.DatasetsKindBool())) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	press(t, tt, locales.SettingsSkillsKeep())
	var list []dataset.Info
	ta.waitFor(t, "the dataset kept", func() bool { list, _ = p.Datasets().List(); return len(list) == 1 })
	if list[0].Columns[0].Kind != dataset.KindText || list[0].Columns[1].Kind != dataset.KindNumber {
		t.Fatalf("kept %+v", list)
	}
}

// Append adds the rows to a dataset there is: a row whose key matches one
// changes it, the others are added, and a new column comes at the end.
func TestDatasetImportAppend(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Accounts", accountsCSV)
	file := filepath.Join(t.TempDir(), "more.csv")
	writeFile(t, file, "Email,Region,Plan\nwang.qiang@corp-test.com,South,Pro\nzhang.min@corp-test.com,West,Free\n")
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, locales.DatasetsImport())
	ta.waitFor(t, "the import sheet", func() bool { tt.Frame(); return tt.HasText(locales.DatasetsImportAppend()) })
	press(t, tt, locales.DatasetsImportAppend())
	press(t, tt, locales.DatasetsImportKey())
	press(t, tt, "Email")
	press(t, tt, locales.DatasetsAppendRows(2))
	want := [][]string{
		{"li.na@corp-test.com", "Tr0ub4dor&3", "East", ""},
		{"wang.qiang@corp-test.com", "Hunter2-Rocks", "South", "Pro"},
		{"zhang.min@corp-test.com", "", "West", "Free"},
	}
	got := kept(t, ta, tt, p, info.ID, func(t dataset.Table) bool { return t.Rows == 3 })
	if fmt.Sprint(got.Cells) != fmt.Sprint(want) || got.Columns[3].Name != "Plan" {
		t.Fatalf("after append: %+v %q", got.Columns, got.Cells)
	}
	if list, _ := p.Datasets().List(); len(list) != 1 {
		t.Fatalf("append made another dataset: %+v", list)
	}
}

// A pasted table is read as it is typed, and kept under the name given; a
// text that is not a table says why.
func TestDatasetPaste(t *testing.T) {
	ta, p := newDatasetsApp(t)
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), "[1, 2")
	if !tt.HasText(locales.DatasetsErrFormat()) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	typeIn(t, tt, locales.DatasetsPasteLabel(), "Name\tCity\nNorth Gate\tShanghai\n")
	if !tt.HasText("City") || !tt.HasText(locales.DatasetsRowsCount(1)) {
		t.Fatalf("the paste is not read: %q", tt.Texts())
	}
	typeIn(t, tt, locales.SettingsName(), "Gates")
	press(t, tt, locales.SettingsSkillsKeep())
	var list []dataset.Info
	ta.waitFor(t, "the dataset kept", func() bool { list, _ = p.Datasets().List(); return len(list) == 1 })
	if list[0].Name != "Gates" || list[0].Rows != 1 {
		t.Fatalf("kept %+v", list)
	}
}

// Smart parse sends the first lines only, puts the table the rule reads in
// place of the text, says which lines it left out, and Restore puts the
// pasted text back.
func TestDatasetPasteSmartParse(t *testing.T) {
	ta, p := newDatasetsApp(t)
	p.rule = dataset.Rule{Columns: []string{"账号", "密码"}, Pattern: `App Store账号密码：\s*(\S+?)-+密码：\s*(\S+)`, Skip: 1}
	p.ruleRes = ai.CheckResult{OK: true}
	var b strings.Builder
	b.WriteString("App Store 账号列表\n")
	for i := range dataset.SampleLines + 2 {
		fmt.Fprintf(&b, "App Store账号密码：u%d@x.test----密码：pass-%d-x\n", i, i)
	}
	b.WriteString("备注：明天再加\n")
	pasted := b.String()
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), pasted)
	press(t, tt, locales.DatasetsTidy())
	ta.waitFor(t, "the rule", func() bool { tt.Frame(); return tt.HasText(locales.DatasetsTidyRestore()) })
	if len(p.samples) != 1 || p.samples[0] != dataset.Sample(pasted) {
		t.Fatalf("sent %q", p.samples)
	}
	if !tt.HasText(locales.DatasetsRowsCount(dataset.SampleLines+2)) || !tt.HasText(locales.DatasetsTidyMissed(1, "14")) {
		t.Fatalf("not read: %q", tt.Texts())
	}
	press(t, tt, locales.DatasetsTidyRestore())
	if f, _ := tt.AccessByRole(mg.RoleTextField, locales.DatasetsPasteLabel()); f.Value != pasted || tt.HasText(locales.DatasetsTidyRestore()) {
		t.Errorf("not restored: %q", f.Value)
	}
}

// Smart parse says why the model gave no rule, or why its rule read
// nothing.
func TestDatasetPasteSmartParseFails(t *testing.T) {
	ta, p := newDatasetsApp(t)
	p.ruleRes = ai.CheckResult{Problem: ai.CheckNoKey}
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), "a----b\n")
	press(t, tt, locales.DatasetsTidy())
	ta.waitFor(t, "the reason", func() bool { tt.Frame(); return tt.HasText(locales.AskNoKey()) })
	p.ruleRes = ai.CheckResult{OK: true}
	p.rule = dataset.Rule{Columns: []string{"A", "B"}, Pattern: `(\w)`}
	press(t, tt, locales.DatasetsTidy())
	ta.waitFor(t, "the reason", func() bool { tt.Frame(); return tt.HasText(locales.DatasetsErrRule()) })
}

// TestDatasetsReloadPrunesStaleSelection checks that an external reload
// removing selected rows prunes the selection so the toolbar hides instead
// of indexing empty chosenRows.
func TestDatasetsReloadPrunesStaleSelection(t *testing.T) {
	ta, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Accounts", accountsCSV)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "Accounts", func() bool { tt.Frame(); return tt.HasText("wang.qiang@corp-test.com") })

	// Select the second row so the selection toolbar shows.
	clickRow(t, tt, "wang.qiang@corp-test.com", 0)
	tt.Frame()
	if !tt.HasText(locales.DatasetsRowsSelected(1)) {
		t.Fatalf("no selection toolbar: %q", tt.Texts())
	}

	// Externally delete the second row and trigger a dataset list reload.
	tbl, err := p.Datasets().Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	trimmed, _, err := tbl.DeleteRows([]int{1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Datasets().Save(trimmed); err != nil {
		t.Fatal(err)
	}
	ta.readDatasets()
	ta.waitFor(t, "selection pruned after reload", func() bool {
		tt.Frame()
		return !tt.HasText("wang.qiang@corp-test.com") && !tt.HasText(locales.DatasetsRowsSelected(1))
	})
}

// TestDatasetsTabFollowsVisualColumnOrder checks that Tab/Shift+Tab while
// editing a cell follows the visual column order in d.layout after columns
// are reordered.
func TestDatasetsTabFollowsVisualColumnOrder(t *testing.T) {
	_, p := newDatasetsApp(t)
	info := saveDataset(t, p, "Accounts", accountsCSV)
	tbl, err := p.Datasets().Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	d := &datasetsView{
		table:  mg.NewSignalFunc(tbl, nil),
		layout: mg.NewSignalFunc(mg.TableLayout{Order: []string{numbersID, "Region", "Email", "Password", addID}}, mg.TableLayout.Equal),
	}
	got := d.orderedColumns()
	want := []string{"Region", "Email", "Password"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("orderedColumns = %v, want %v", got, want)
	}
}

// TestDatasetHorizontalScrollbarClearsLastRow checks that the grid keeps a
// dedicated bottom gutter below the last row so the horizontal scroll bar
// never overlaps the last row.
func TestDatasetHorizontalScrollbarClearsLastRow(t *testing.T) {
	ta, p := newDatasetsApp(t)
	wideCSV := "C1,C2,C3,C4,C5,C6,C7,C8\na1,a2,a3,a4,a5,a6,a7,a8\nb1,b2,b3,b4,b5,b6,b7,b8\n"
	saveDataset(t, p, "Wide", wideCSV)
	tt := newTester(t, ta.view, 960, 720)
	frameUntil(t, ta, tt, "b1")

	lastRow, ok := tt.AccessByRole(mg.RoleRow, locales.DatasetsRowLabel(2))
	if !ok {
		t.Fatal("missing last row")
	}
	addBtn, ok := tt.AccessByRole(mg.RoleButton, locales.DatasetsAddRow())
	if !ok {
		t.Fatal("missing add row button")
	}
	gap := addBtn.Bounds.Y - (lastRow.Bounds.Y + lastRow.Bounds.H)
	if gap < gridScrollbarSpace-1 {
		t.Fatalf("bottom gutter below last row = %v, want >= %v (addBtn=%+v lastRow=%+v)",
			gap, gridScrollbarSpace, addBtn.Bounds, lastRow.Bounds)
	}
}
