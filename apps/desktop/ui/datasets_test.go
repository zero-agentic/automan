package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
)

// saveDataset keeps the table of a CSV text.
func saveDataset(t *testing.T, fp *fakePilot, name, csv string) dataset.Info {
	t.Helper()
	tbl, err := dataset.ParseText(name+".csv", []byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	info, err := fp.datasets.Save(tbl)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// newDatasetsApp is the app on the Datasets page.
func newDatasetsApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, tt := newAskApp(t, true, true)
	ta.page = pageDatasets
	tt.Frame()
	return ta, fp, tt
}

const accountsCSV = "Email,Password,Region\nli.na@corp-test.com,Tr0ub4dor&3,East\nwang.qiang@corp-test.com,Hunter2-Rocks,North\n"

// settle runs what goroutines posted and draws until quiet.
func settle(ta *testApp, tt *mg.Tester) {
	for i := 0; i < 5; i++ {
		ta.sync()
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
}

// openMenu clicks the menu button of that name.
func openMenu(t *testing.T, tt *mg.Tester, name string) {
	t.Helper()
	for _, e := range tt.AccessAll() {
		if e.Role == mg.RoleMenuButton && e.Name == name {
			tt.ClickAt(e.Bounds.X+e.Bounds.W/2, e.Bounds.Y+e.Bounds.H/2)
			tt.Frame()
			return
		}
	}
	t.Fatalf("no menu button %q", name)
}

// newDataset clicks item, a button of the page's header.
func newDataset(t *testing.T, tt *mg.Tester, item string) {
	t.Helper()
	if err := tt.Click(item); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// clickText clicks the middle of the text s.
func clickText(t *testing.T, tt *mg.Tester, s string, mods mg.Modifiers) {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %q", s, tt.Texts())
	}
	tt.ClickAtWith(mods, r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
}

// A double click on a cell edits it in place, and Enter keeps the text in
// the dataset's file.
func TestDatasetEditsACell(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.ds.read = time.Time{}
	settle(ta, tt)
	clickText(t, tt, "East", 0)
	clickText(t, tt, "East", 0)
	if !ta.ds.cell.on {
		t.Fatal("a double click does not edit the cell")
	}
	tt.Command("selectAll")
	tt.Type("Central")
	tt.Key(0, mg.KeyEnter)
	settle(ta, tt)
	got, err := fp.datasets.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cells[0][2] != "Central" || got.Cells[1][2] != "North" {
		t.Errorf("cells after the edit: %q", got.Cells)
	}
	// F2 edits the cell chosen too, and Escape leaves it as it was.
	tt.Key(0, mg.KeyF2)
	tt.Frame()
	tt.Type("x")
	tt.Key(0, mg.KeyEscape)
	settle(ta, tt)
	if got, _ := fp.datasets.Get(info.ID); got.Cells[0][2] != "Central" || ta.ds.cell.on {
		t.Errorf("after Escape: %q", got.Cells)
	}
}

// The edit bar shows the whole text of the cell chosen and edits it.
func TestDatasetEditBar(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.ds.read = time.Time{}
	settle(ta, tt)
	clickText(t, tt, "Hunter2-Rocks", 0)
	ref := locales.DatasetsCell("Password", 2)
	if !hasText(tt, ref) {
		t.Fatalf("the bar does not name the cell: %q", tt.Texts())
	}
	typeIn(t, tt, ref, "Hunter3-Rocks")
	tt.Key(0, mg.KeyEnter)
	settle(ta, tt)
	if got, _ := fp.datasets.Get(info.ID); got.Cells[1][1] != "Hunter3-Rocks" {
		t.Errorf("cells after the edit: %q", got.Cells)
	}
}

// A write-back while the dataset shows is read into the grid, and an edit
// after it keeps the written column.
func TestDatasetReadsAWriteBack(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Stores", "Name\nNorth Gate\nOld Port\n")
	ta.ds.read = time.Time{}
	settle(ta, tt)
	tbl, _ := fp.datasets.Get(info.ID)
	if _, err := fp.datasets.WriteColumns(info.ID, []dataset.Write{{Column: "Open", Kind: dataset.KindBool,
		Values: map[string]string{tbl.RowIDs[0]: "true"}}}); err != nil {
		t.Fatal(err)
	}
	ta.ds.read = time.Time{}
	settle(ta, tt)
	if len(ta.ds.table.Columns) != 2 {
		t.Fatalf("the grid has %+v", ta.ds.table.Columns)
	}
	ta.keepEdit(ta.ds.table.SetCell(1, 0, "Old Pier"))
	settle(ta, tt)
	got, _ := fp.datasets.Get(info.ID)
	if len(got.Columns) != 2 || got.Cells[1][0] != "Old Pier" || got.Cells[0][1] != "true" {
		t.Errorf("after the edit: %+v %q", got.Columns, got.Cells)
	}
}

// A file is shown before it is kept, and nothing is written until Keep.
func TestDatasetImportWritesOnKeep(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	file := filepath.Join(t.TempDir(), "accounts.csv")
	writeFile(t, file, accountsCSV)
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	newDataset(t, tt, locales.DatasetsImport())
	settle(ta, tt)
	for _, want := range []string{locales.DatasetsImportTitle(), "Password", "Email"} {
		if !hasText(tt, want) {
			t.Fatalf("no %q in the import sheet: %q", want, tt.Texts())
		}
	}
	if list, _ := fp.datasets.List(); len(list) != 0 {
		t.Fatalf("import wrote %v before Keep", list)
	}
	press(t, tt, locales.SettingsSkillsKeep())
	settle(ta, tt)
	list, _ := fp.datasets.List()
	if len(list) != 1 || list[0].Name != "accounts" || len(list[0].Columns) != 3 {
		t.Fatalf("after Keep: %+v", list)
	}
	if got, _ := fp.datasets.Get(list[0].ID); got.Cells[0][1] != "Tr0ub4dor&3" {
		t.Errorf("kept %q", got.Cells)
	}
}

// A column's kind is chosen before Keep, and one its cells do not take is
// refused in red.
func TestDatasetImportKinds(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	ta.pasteDataset()
	tt.Frame()
	typeIn(t, tt, locales.DatasetsPasteLabel(), "Store,Visits,Open\nNorth Gate,12,true\nOld Port,7,false\n")
	openMenu(t, tt, "Visits")
	if err := tt.ChooseMenuItem(locales.DatasetsKindNumber()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	openMenu(t, tt, "Store")
	if err := tt.ChooseMenuItem(locales.DatasetsKindBool()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasText(tt, locales.DatasetsErrCellValue(1, "Store", locales.DatasetsKindBool())) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	press(t, tt, locales.SettingsSkillsKeep())
	settle(ta, tt)
	list, _ := fp.datasets.List()
	if len(list) != 1 || list[0].Columns[0].Kind != dataset.KindText || list[0].Columns[1].Kind != dataset.KindNumber {
		t.Fatalf("kept %+v", list)
	}
}

// Append adds the rows to a dataset there is: a row whose key matches one
// changes it, the others are added, and a new column comes at the end.
func TestDatasetImportAppend(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.ds.read = time.Time{}
	settle(ta, tt)
	file := filepath.Join(t.TempDir(), "more.csv")
	writeFile(t, file, "Email,Region,Plan\nwang.qiang@corp-test.com,South,Pro\nzhang.min@corp-test.com,West,Free\n")
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	newDataset(t, tt, locales.DatasetsImport())
	settle(ta, tt)
	press(t, tt, locales.DatasetsImportAppend())
	openMenu(t, tt, locales.DatasetsImportKey())
	if err := tt.ChooseMenuItem("Email"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	press(t, tt, locales.DatasetsAppendRows(2))
	settle(ta, tt)
	got, err := fp.datasets.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := fp.datasets.List(); len(list) != 1 {
		t.Fatalf("append made another dataset: %+v", list)
	}
	want := [][]string{
		{"li.na@corp-test.com", "Tr0ub4dor&3", "East", ""},
		{"wang.qiang@corp-test.com", "Hunter2-Rocks", "South", "Pro"},
		{"zhang.min@corp-test.com", "", "West", "Free"},
	}
	if fmt.Sprint(got.Cells) != fmt.Sprint(want) || got.Columns[3].Name != "Plan" {
		t.Fatalf("after append: %+v %q", got.Columns, got.Cells)
	}
}

// The grid draws the rows it shows, not the ten thousand it has.
func TestDatasetGridDrawsVisibleRows(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	var b strings.Builder
	b.WriteString("Name,City\n")
	for i := range 10000 {
		fmt.Fprintf(&b, "Store %d,City %d\n", i+1, i+1)
	}
	saveDataset(t, fp, "Stores", b.String())
	ta.ds.read = time.Time{}
	settle(ta, tt)
	first, last := ta.ds.grid.Visible()
	if first != 0 || last < 5 || last > 100 {
		t.Fatalf("rows drawn %d..%d", first, last)
	}
	if hasText(tt, "Store 500") {
		t.Error("a row far below is drawn")
	}
}

// Undo on the Datasets page puts back what a task's write-back replaced.
func TestDatasetUndoWriteBack(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Stores", "Name\nNorth Gate\nOld Port\n")
	tbl, err := fp.datasets.Get(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	src := &dataset.Origin{Job: "job1", Title: "Check stores"}
	if _, err := fp.datasets.WriteColumns(info.ID, []dataset.Write{{Column: "Open", Kind: dataset.KindBool, Source: src,
		Values: map[string]string{tbl.RowIDs[0]: "true"}}}); err != nil {
		t.Fatal(err)
	}
	ta.ds.read = time.Time{}
	settle(ta, tt)
	press(t, tt, locales.JobsUndo())
	settle(ta, tt)
	got, err := fp.datasets.Get(info.ID)
	if err != nil || len(got.Columns) != 1 {
		t.Fatalf("after Undo (%v): %+v", err, got.Columns)
	}
	if hasText(tt, locales.JobsUndo()) {
		t.Error("Undo is still offered")
	}
}

// A pasted table is read as it is typed, and kept under the name given.
func TestDatasetPaste(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	newDataset(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), "Name\tCity\nNorth Gate\tShanghai\n")
	settle(ta, tt)
	if !hasText(tt, "City") || !hasText(tt, locales.DatasetsRowsCount(1)) {
		t.Fatalf("the paste is not read: %q", tt.Texts())
	}
	typeIn(t, tt, locales.SettingsName(), "Gates")
	press(t, tt, locales.SettingsSkillsKeep())
	settle(ta, tt)
	list, _ := fp.datasets.List()
	if len(list) != 1 || list[0].Name != "Gates" || list[0].Rows != 1 {
		t.Fatalf("kept %+v", list)
	}
}

// Smart parse sends the first lines only, puts the table the rule reads in
// place of the text, says which lines it left out, and Restore puts the
// pasted text back.
func TestDatasetPasteSmartParse(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	fp.rule = dataset.Rule{Columns: []string{"账号", "密码"}, Pattern: `App Store账号密码：\s*(\S+?)-+密码：\s*(\S+)`, Skip: 1}
	fp.ruleRes = ai.CheckResult{OK: true}
	var b strings.Builder
	b.WriteString("App Store 账号列表\n")
	for i := range dataset.SampleLines + 2 {
		fmt.Fprintf(&b, "App Store账号密码：u%d@x.test----密码：pass-%d-x\n", i, i)
	}
	b.WriteString("备注：明天再加\n")
	pasted := b.String()
	newDataset(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), pasted)
	press(t, tt, locales.DatasetsTidy())
	settle(ta, tt)
	if len(fp.samples) != 1 || fp.samples[0] != dataset.Sample(pasted) || strings.Contains(fp.samples[0], "u11@x.test") {
		t.Fatalf("sent %q", fp.samples)
	}
	if !strings.HasPrefix(ta.ds.imp.text, "账号,密码\nu0@x.test,pass-0-x\n") {
		t.Fatalf("text %q", ta.ds.imp.text)
	}
	if !hasText(tt, locales.DatasetsRowsCount(dataset.SampleLines+2)) || !hasText(tt, locales.DatasetsTidyMissed(1, "14")) {
		t.Fatalf("not read: %q", tt.Texts())
	}
	press(t, tt, locales.DatasetsTidyRestore())
	settle(ta, tt)
	if ta.ds.imp.text != pasted || hasText(tt, locales.DatasetsTidyRestore()) {
		t.Errorf("not restored: %q", ta.ds.imp.text)
	}
}

// Smart parse says why the model gave no rule.
func TestDatasetPasteSmartParseFails(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	fp.ruleRes = ai.CheckResult{Problem: ai.CheckNoKey}
	newDataset(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), "a----b\n")
	press(t, tt, locales.DatasetsTidy())
	settle(ta, tt)
	if !hasText(tt, locales.AskNoKey()) || ta.ds.imp.text != "a----b\n" {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	fp.ruleRes = ai.CheckResult{OK: true}
	fp.rule = dataset.Rule{Columns: []string{"A", "B"}, Pattern: `(\w)`}
	press(t, tt, locales.DatasetsTidy())
	settle(ta, tt)
	if !hasText(tt, locales.DatasetsErrRule()) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
}

// An unreadable text says why.
func TestDatasetPasteRefused(t *testing.T) {
	ta, _, tt := newDatasetsApp(t)
	newDataset(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), "[1, 2")
	settle(ta, tt)
	if !hasText(tt, locales.DatasetsErrFormat()) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
}

// Rows and columns are added, renamed, sorted and deleted from the grid and
// their menus, and every change is in the store.
func TestDatasetStructureEdits(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Stores", "Name,City\nNorth Gate,Shanghai\nOld Port,Qingdao\n")
	ta.ds.read = time.Time{}
	settle(ta, tt)
	get := func() dataset.Table {
		t.Helper()
		settle(ta, tt)
		tb, err := fp.datasets.Get(info.ID)
		if err != nil {
			t.Fatal(err)
		}
		return tb
	}

	// New row edits its first cell.
	press(t, tt, locales.DatasetsAddRow())
	tt.Type("Harbor")
	tt.Key(0, mg.KeyEnter)
	if got := get(); got.Rows != 3 || got.Cells[2][0] != "Harbor" {
		t.Fatalf("New row: %q", got.Cells)
	}

	// The row number turns into the row's menu under the pointer.
	r, _ := tt.Find("North Gate")
	tt.Move(r.X-numbersWidth/2, r.Y+r.H/2)
	tt.Frame()
	openMenu(t, tt, locales.DatasetsRowMenu(1))
	if err := tt.ChooseMenuItem(locales.DatasetsDeleteRow(1)); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.Rows != 2 || got.Cells[0][0] != "Old Port" {
		t.Fatalf("Delete row: %q", got.Cells)
	}

	// + at the end of the header adds a column and edits its name.
	press(t, tt, locales.DatasetsAddColumn())
	tt.Command("selectAll")
	tt.Type("Phone")
	tt.Key(0, mg.KeyEnter)
	if got := get(); len(got.Columns) != 3 || got.Columns[2].Name != "Phone" {
		t.Fatalf("Add column: %+v", got.Columns)
	}
	openMenu(t, tt, locales.DatasetsColumnMenu("City"))
	if err := tt.ChooseMenuItem(locales.DatasetsRenameColumn()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Command("selectAll")
	tt.Type("Town")
	tt.Key(0, mg.KeyEnter)
	if got := get(); got.Columns[1].Name != "Town" {
		t.Fatalf("Rename column: %+v", got.Columns)
	}

	// A name another column has is refused, and the column keeps its own.
	openMenu(t, tt, locales.DatasetsColumnMenu("Phone"))
	if err := tt.ChooseMenuItem(locales.DatasetsRenameColumn()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Command("selectAll")
	tt.Type("town")
	tt.Key(0, mg.KeyEnter)
	if got := get(); got.Columns[2].Name != "Phone" || !hasText(tt, locales.DatasetsErrDuplicateColumn()) {
		t.Fatalf("a taken name: %+v %q", got.Columns, tt.Texts())
	}

	openMenu(t, tt, locales.DatasetsColumnMenu("Town"))
	if err := tt.ChooseMenuItem(locales.DatasetsKindBool()); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.Columns[1].Kind != dataset.KindText || got.Cells[0][1] != "Qingdao" {
		t.Fatalf("a kind the cells do not take: %+v %q", got.Columns, got.Cells)
	}

	openMenu(t, tt, locales.DatasetsColumnMenu("Name"))
	if err := tt.ChooseMenuItem(locales.DatasetsSortAscending()); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.Cells[0][0] != "Harbor" || got.Cells[1][0] != "Old Port" {
		t.Fatalf("Sort ascending: %q", got.Cells)
	}
	openMenu(t, tt, locales.DatasetsColumnMenu("Town"))
	if err := tt.ChooseMenuItem(locales.DatasetsInsertLeft()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, mg.KeyEnter)
	if got := get(); len(got.Columns) != 4 || got.Columns[1].Name != locales.DatasetsNewColumn() {
		t.Fatalf("Insert column left: %+v", got.Columns)
	}

	// A click on the name edits it in place.
	title, ok := tt.AccessByRole(mg.RoleButton, "Stores")
	if !ok {
		t.Fatal("no title")
	}
	tt.ClickAt(title.Bounds.X+title.Bounds.W/2, title.Bounds.Y+title.Bounds.H/2)
	tt.Frame()
	tt.Command("selectAll")
	tt.Type("Shops")
	tt.Key(0, mg.KeyEnter)
	if got := get(); got.Name != "Shops" {
		t.Fatalf("Rename: %q", got.Name)
	}
}

// Rows chosen by their numbers are copied and deleted together, from the
// toolbar or Backspace, and Undo puts them back with their ids.
func TestDatasetChosenRows(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Stores", "Name\nNorth Gate\nOld Port\nHarbor\n")
	ta.ds.read = time.Time{}
	settle(ta, tt)
	before, _ := fp.datasets.Get(info.ID)
	clickText(t, tt, "1", 0)
	clickText(t, tt, "3", mg.Cmd)
	if !hasText(tt, locales.DatasetsRowsSelected(2)) {
		t.Fatalf("no toolbar: %q", tt.Texts())
	}
	press(t, tt, locales.DatasetsDuplicate())
	settle(ta, tt)
	got, _ := fp.datasets.Get(info.ID)
	want := [][]string{{"North Gate"}, {"Old Port"}, {"Harbor"}, {"North Gate"}, {"Harbor"}}
	if fmt.Sprint(got.Cells) != fmt.Sprint(want) || !hasText(tt, locales.DatasetsRowsSelected(2)) {
		t.Fatalf("Duplicate: %q", got.Cells)
	}
	tt.Key(0, mg.KeyBackspace)
	settle(ta, tt)
	if got, _ := fp.datasets.Get(info.ID); got.Rows != 3 || hasText(tt, locales.DatasetsRowsSelected(2)) {
		t.Fatalf("Backspace: %q", got.Cells)
	}
	clickText(t, tt, "2", 0)
	clickText(t, tt, "3", mg.Shift)
	press(t, tt, locales.SettingsDelete())
	settle(ta, tt)
	if got, _ := fp.datasets.Get(info.ID); got.Rows != 1 || !hasText(tt, locales.DatasetsRowsDeleted(2)) {
		t.Fatalf("Delete: %q %q", got.Cells, tt.Texts())
	}
	press(t, tt, locales.JobsUndo())
	settle(ta, tt)
	if got, _ := fp.datasets.Get(info.ID); fmt.Sprint(got.Cells) != fmt.Sprint(before.Cells) || fmt.Sprint(got.RowIDs) != fmt.Sprint(before.RowIDs) {
		t.Errorf("Undo: %q %q, was %q %q", got.Cells, got.RowIDs, before.Cells, before.RowIDs)
	}
}

// Edits made in a row are kept off the main thread, one after the other: all
// of them reach the store, in order.
func TestDatasetEditsAreKeptInOrder(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Stores", "Name,City\nNorth Gate,Shanghai\n")
	ta.ds.read = time.Time{}
	settle(ta, tt)
	for range 3 {
		press(t, tt, locales.DatasetsAddRow())
	}
	press(t, tt, locales.DatasetsAddColumn())
	tt.Command("selectAll")
	tt.Type("Phone")
	tt.Key(0, mg.KeyEnter)
	settle(ta, tt)
	got, err := fp.datasets.Get(info.ID)
	if err != nil || got.Rows != 4 || len(got.Columns) != 3 || got.Columns[2].Name != "Phone" || got.Cells[0][0] != "North Gate" {
		t.Errorf("after five edits (%v): %d rows, columns %+v", err, got.Rows, got.Columns)
	}
}

// Delete asks first; export writes a CSV of every column.
func TestDatasetExportAndDelete(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.ds.read = time.Time{}
	settle(ta, tt)
	dir := t.TempDir()
	ta.exportTo = func() (string, error) { return dir, nil }
	press(t, tt, locales.DatasetsExport())
	settle(ta, tt)
	data, err := os.ReadFile(filepath.Join(dir, "Accounts.csv"))
	if err != nil || !strings.Contains(string(data), "Tr0ub4dor") || !strings.Contains(string(data), "Password") || !strings.Contains(string(data), "East") {
		t.Fatalf("export (%v): %q", err, data)
	}

	openMenu(t, tt, locales.DatasetsMenu("Accounts"))
	if err := tt.ChooseMenuItem(locales.DatasetsDeleteDataset()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := fp.datasets.Get(info.ID); err != nil {
		t.Fatal("deleted before the answer")
	}
	tt.Key(0, mg.KeyEnter)
	settle(ta, tt)
	if _, err := fp.datasets.Get(info.ID); err == nil {
		t.Fatal("not deleted")
	}
	if ta.ds.table.ID != "" {
		t.Error("the grid still shows the deleted dataset")
	}
}
