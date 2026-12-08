package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/secret"
)

// saveDataset keeps the table of a CSV text; columns that look secret are
// secret.
func saveDataset(t *testing.T, fp *fakePilot, name, csv string) dataset.Info {
	t.Helper()
	tbl, err := dataset.ParseText(name+".csv", []byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range tbl.Columns {
		if dataset.LooksSecret(c.Name) {
			if tbl, err = tbl.SetKind(i, dataset.KindSecret); err != nil {
				t.Fatal(err)
			}
		}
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

// waitPrompt runs what the prompt's goroutine posted, without drawing: a
// frame shows the toasts and lets go of them.
func waitPrompt(ta *testApp) {
	for i := 0; i < 5; i++ {
		ta.sync()
		time.Sleep(10 * time.Millisecond)
	}
}

// secretOf is the text of a secret cell as the store keeps it.
func secretOf(t *testing.T, fp *fakePilot, id string, row int, column string) string {
	t.Helper()
	x, err := fp.datasets.Unlock(context.Background(), id, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	v, ok := x.Value(row, column)
	if !ok {
		t.Fatalf("no secret cell %d of %q", row, column)
	}
	var plain string
	v.Open(func(p string) error { plain = p; return nil })
	return plain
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

// A cell is edited in place: a click chooses it, another opens its field,
// and Enter keeps the text in the dataset's file.
func TestDatasetEditsACell(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.ds.read = time.Time{}
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("East")
	if !ok {
		t.Fatalf("no cell: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Advance(time.Second)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(time.Second)
	tt.Frame()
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
	ta.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.SetCell(1, 0, "Old Pier") }, nil)
	settle(ta, tt)
	got, _ := fp.datasets.Get(info.ID)
	if len(got.Columns) != 2 || got.Cells[1][0] != "Old Pier" || got.Cells[0][1] != "true" {
		t.Errorf("after the edit: %+v %q", got.Columns, got.Cells)
	}
}

// A file is shown before it is kept: its secret-looking column is secret, and
// nothing is written until Keep, which never writes the password as text.
func TestDatasetImportKeepsSecretsSealed(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	file := filepath.Join(t.TempDir(), "accounts.csv")
	writeFile(t, file, accountsCSV)
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	press(t, tt, locales.DatasetsImport())
	settle(ta, tt)
	for _, want := range []string{locales.DatasetsImportTitle(), "Password", "Email"} {
		if !hasText(tt, want) {
			t.Fatalf("no %q in the import sheet: %q", want, tt.Texts())
		}
	}
	if hasText(tt, "Tr0ub4dor&3") {
		t.Errorf("the sheet shows a password: %q", tt.Texts())
	}
	if list, _ := fp.datasets.List(); len(list) != 0 {
		t.Fatalf("import wrote %v before Keep", list)
	}
	press(t, tt, locales.SettingsSkillsKeep())
	settle(ta, tt)
	list, _ := fp.datasets.List()
	if len(list) != 1 || list[0].Name != "accounts" || list[0].Columns[1].Kind != dataset.KindSecret {
		t.Fatalf("after Keep: %+v", list)
	}
	raw, err := os.ReadFile(filepath.Join(fp.datasetsDir, list[0].ID+".json"))
	if err != nil || strings.Contains(string(raw), "Tr0ub4dor") {
		t.Errorf("the dataset's file holds the password (%v): %s", err, raw)
	}
	if got := secretOf(t, fp, list[0].ID, 1, "Password"); got != "Tr0ub4dor&3" {
		t.Errorf("sealed password = %q", got)
	}
}

// A file that is not kept leaves no secret cell in memory.
func TestDatasetImportCancelZeroesSecrets(t *testing.T) {
	ta, _, tt := newDatasetsApp(t)
	file := filepath.Join(t.TempDir(), "accounts.csv")
	writeFile(t, file, accountsCSV)
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	press(t, tt, locales.DatasetsImport())
	settle(ta, tt)
	held := ta.ds.imp.table
	if _, err := held.SetSecret(0, 1, "another-secret"); err != nil {
		t.Fatalf("a table of the open sheet cannot be edited: %v", err)
	}
	press(t, tt, locales.SettingsCancel())
	settle(ta, tt)
	if _, err := held.SetSecret(0, 1, "another-secret"); !errors.Is(err, dataset.ErrLocked) {
		t.Errorf("after Cancel the secret cells are still open: %v", err)
	}
}

// A column that looks secret is asked about, never dropped unseen: with no
// keychain it is left out until Keep text keeps it as text.
func TestDatasetImportAsksAboutSecretColumns(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	fp.datasets = dataset.Open(filepath.Join(t.TempDir(), "datasets"), nil)
	file := filepath.Join(t.TempDir(), "accounts.csv")
	writeFile(t, file, accountsCSV)
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	press(t, tt, locales.DatasetsImport())
	settle(ta, tt)
	if !hasText(tt, locales.DatasetsLooksSecret("Password")) {
		t.Fatalf("no question about the column: %q", tt.Texts())
	}
	if got := len(ta.ds.imp.table.Columns); got != 2 {
		t.Fatalf("with no keychain %d columns would be kept", got)
	}
	if err := tt.Click(locales.DatasetsMakeSecret()); err == nil {
		tt.Frame()
		if ta.ds.imp.looks["Password"] == choiceSecret {
			t.Fatal("Make secret works with no keychain")
		}
	}
	press(t, tt, locales.DatasetsKeepText())
	press(t, tt, locales.SettingsSkillsKeep())
	settle(ta, tt)
	list, _ := fp.datasets.List()
	if len(list) != 1 || len(list[0].Columns) != 3 || list[0].Columns[1].Kind != dataset.KindText {
		t.Fatalf("kept %+v", list)
	}
}

// Leave out takes a column that would be sealed out of the table.
func TestDatasetImportLeaveOut(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	file := filepath.Join(t.TempDir(), "accounts.csv")
	writeFile(t, file, accountsCSV)
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	press(t, tt, locales.DatasetsImport())
	settle(ta, tt)
	if ta.ds.imp.table.Columns[1].Kind != dataset.KindSecret {
		t.Fatalf("the column is not secret at first: %+v", ta.ds.imp.table.Columns)
	}
	press(t, tt, locales.DatasetsLeaveOut())
	press(t, tt, locales.SettingsSkillsKeep())
	settle(ta, tt)
	list, _ := fp.datasets.List()
	if len(list) != 1 || len(list[0].Columns) != 2 || list[0].Columns[1].Name != "Region" {
		t.Fatalf("kept %+v", list)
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

// A column made secret is not appended into a column of the dataset that
// keeps text: the sheet says so and does not append.
func TestDatasetImportAppendKeepsSecretsSealed(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	tbl, err := dataset.ParseText("Logins.csv", []byte("Email,Password\nli.na@corp-test.com,old-pass\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fp.datasets.Save(tbl); err != nil {
		t.Fatal(err)
	}
	ta.ds.read = time.Time{}
	settle(ta, tt)
	file := filepath.Join(t.TempDir(), "more.csv")
	writeFile(t, file, "Email,Password\nzhang.min@corp-test.com,Tr0ub4dor&3\n")
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{file}, nil }
	press(t, tt, locales.DatasetsImport())
	settle(ta, tt)
	press(t, tt, locales.DatasetsImportAppend())
	if !hasText(tt, locales.DatasetsErrSecretInto("Password")) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	if err := tt.Click(locales.DatasetsAppendRows(1)); err == nil {
		settle(ta, tt)
	}
	if got, _ := fp.datasets.List(); got[0].Rows != 1 {
		t.Errorf("appended: %+v", got)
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
	press(t, tt, locales.DatasetsImport())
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
		{"li.na@corp-test.com", dataset.Filled, "East", ""},
		{"wang.qiang@corp-test.com", dataset.Filled, "South", "Pro"},
		{"zhang.min@corp-test.com", "", "West", "Free"},
	}
	if fmt.Sprint(got.Cells) != fmt.Sprint(want) || got.Columns[3].Name != "Plan" {
		t.Fatalf("after append: %+v %q", got.Columns, got.Cells)
	}
	if got := secretOf(t, fp, info.ID, 2, "Password"); got != "Hunter2-Rocks" {
		t.Errorf("a secret cell changed: %q", got)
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
	if !hasText(tt, locales.DatasetsKindBool()) {
		t.Fatalf("the written column shows no kind: %q", tt.Texts())
	}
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
	press(t, tt, locales.DatasetsPaste())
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
	press(t, tt, locales.DatasetsPaste())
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
	if ta.ds.imp.table.Columns[1].Kind != dataset.KindSecret {
		t.Errorf("the passwords are kept as text")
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
	press(t, tt, locales.DatasetsPaste())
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
	press(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), "[1, 2")
	settle(ta, tt)
	if !hasText(tt, locales.DatasetsErrFormat()) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
}

// A secret cell is replaced in a masked field, the value is never drawn, and
// the store holds it sealed. The edit opens the secrets once and closes them
// when it is saved: Reveal asks the person again, and Hide covers the cells.
func TestDatasetSecretCell(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.ds.read = time.Time{}
	settle(ta, tt)
	prompts := 0
	fp.keys.Confirm = func(string) error { prompts++; return nil }

	press(t, tt, locales.DatasetsSecretCell("Password", 1))
	typeIn(t, tt, "Password", "new-pass-9")
	press(t, tt, locales.SettingsSave())
	settle(ta, tt)
	if prompts != 1 {
		t.Errorf("the edit asked the person %d times", prompts)
	}
	if ta.ds.held != nil || ta.ds.secrets != nil {
		t.Errorf("the edit left the secrets open")
	}
	if _, err := ta.ds.table.SetSecret(0, 1, "another-secret"); !errors.Is(err, dataset.ErrLocked) {
		t.Errorf("the table can still edit secrets: %v", err)
	}
	if hasText(tt, "new-pass-9") {
		t.Errorf("the secret is drawn: %q", tt.Texts())
	}
	if got := secretOf(t, fp, info.ID, 1, "Password"); got != "new-pass-9" {
		t.Fatalf("sealed password = %q", got)
	}
	if got := secretOf(t, fp, info.ID, 2, "Password"); got != "Hunter2-Rocks" {
		t.Errorf("the other row changed: %q", got)
	}

	prompts = 0
	press(t, tt, locales.DatasetsReveal())
	settle(ta, tt)
	if prompts != 1 || !hasText(tt, "new-pass-9") || !hasText(tt, "Hunter2-Rocks") {
		t.Fatalf("Reveal after an edit asked %d times: %q", prompts, tt.Texts())
	}
	press(t, tt, locales.DatasetsHide())
	settle(ta, tt)
	if hasText(tt, "new-pass-9") || ta.ds.revealed() {
		t.Errorf("Hide left the secret: %q", tt.Texts())
	}
}

// Revealed cells close with the dataset: when another is chosen, when the
// page is left and when it is deleted, the last one too.
func TestDatasetRevealedClosesWithTheDataset(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	accounts := saveDataset(t, fp, "Accounts", accountsCSV)
	stores := saveDataset(t, fp, "Stores", "Name,City\nNorth Gate,Shanghai\n")
	ta.ds.read = time.Time{}
	settle(ta, tt)
	reveal := func() {
		t.Helper()
		ta.chooseDataset(accounts.ID)
		tt.Frame()
		press(t, tt, locales.DatasetsReveal())
		settle(ta, tt)
		if !ta.ds.revealed() {
			t.Fatalf("not revealed: %q", tt.Texts())
		}
	}

	reveal()
	ta.chooseDataset(stores.ID)
	if ta.ds.revealed() {
		t.Error("another dataset was chosen, and the secrets stay open")
	}

	reveal()
	ta.page = pageActivity
	tt.Frame()
	if ta.ds.revealed() {
		t.Error("the page was left, and the secrets stay open")
	}

	ta.page = pageDatasets
	if err := fp.datasets.Delete(stores.ID); err != nil {
		t.Fatal(err)
	}
	ta.ds.read = time.Time{}
	reveal()
	press(t, tt, locales.SettingsDelete())
	tt.Key(0, mg.KeyEnter)
	settle(ta, tt)
	if list, _ := fp.datasets.List(); len(list) != 0 {
		t.Fatalf("not deleted: %v", list)
	}
	if ta.ds.revealed() || ta.ds.table.ID != "" {
		t.Error("the last dataset was deleted, and its secrets stay open")
	}
}

// A person who cancels the prompt reveals nothing, and is told nothing: no
// toast, no red label, in Reveal, in a new row and in a secret cell.
func TestDatasetCancelledPromptIsSilent(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.ds.read = time.Time{}
	settle(ta, tt)
	fp.keys.Confirm = func(string) error { return secret.ErrCancelled }

	press(t, tt, locales.DatasetsReveal())
	waitPrompt(ta)
	if hasText(tt, "Hunter2-Rocks") || ta.ds.revealed() || len(ta.toasts) != 0 {
		t.Errorf("cancelled, yet revealed (%v) or toasted (%q): %q", ta.ds.revealed(), ta.toasts, tt.Texts())
	}

	press(t, tt, locales.DatasetsAddRow())
	waitPrompt(ta)
	if len(ta.toasts) != 0 {
		t.Errorf("a cancelled prompt of a row toasted: %q", ta.toasts)
	}
	press(t, tt, locales.DatasetsSecretCell("Password", 1))
	typeIn(t, tt, "Password", "new-pass-9")
	press(t, tt, locales.SettingsSave())
	waitPrompt(ta)
	if len(ta.toasts) != 0 || ta.ds.secret.err != "" || ta.ds.held != nil {
		t.Errorf("a cancelled prompt said something: toasts %q, sheet %q", ta.toasts, ta.ds.secret.err)
	}
	fp.keys.Confirm = nil
	if got := secretOf(t, fp, info.ID, 1, "Password"); got != "Tr0ub4dor&3" {
		t.Errorf("a cancelled edit changed the cell: %q", got)
	}
}

// A secret is at least four characters, which the sheet says in red.
func TestDatasetSecretTooShort(t *testing.T) {
	ta, fp, tt := newDatasetsApp(t)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.ds.read = time.Time{}
	settle(ta, tt)
	press(t, tt, locales.DatasetsSecretCell("Password", 1))
	typeIn(t, tt, "Password", "abc")
	press(t, tt, locales.SettingsSave())
	settle(ta, tt)
	if !hasText(tt, locales.DatasetsErrSecretShort(dataset.MinSecret)) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	if got := secretOf(t, fp, info.ID, 1, "Password"); got != "Tr0ub4dor&3" {
		t.Errorf("a refused secret changed the cell: %q", got)
	}
}

// Rows and columns are added, renamed and deleted from their menus, and
// every change is in the store.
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

	press(t, tt, locales.DatasetsAddRow())
	if got := get(); got.Rows != 3 {
		t.Fatalf("Add row: %d rows", got.Rows)
	}
	press(t, tt, locales.DatasetsRowMenu(1))
	if err := tt.ChooseMenuItem(locales.DatasetsDeleteRow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := get(); got.Rows != 2 || got.Cells[0][0] != "Old Port" {
		t.Fatalf("Delete row: %q", got.Cells)
	}

	press(t, tt, locales.DatasetsAddColumn())
	typeIn(t, tt, locales.DatasetsColumnName(), "Phone")
	press(t, tt, locales.SettingsSave())
	if got := get(); len(got.Columns) != 3 || got.Columns[2].Name != "Phone" {
		t.Fatalf("Add column: %+v", got.Columns)
	}
	press(t, tt, locales.DatasetsColumnMenu("City"))
	if err := tt.ChooseMenuItem(locales.DatasetsRenameColumn()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	typeIn(t, tt, locales.DatasetsColumnName(), "Town")
	press(t, tt, locales.SettingsSave())
	if got := get(); got.Columns[1].Name != "Town" {
		t.Fatalf("Rename column: %+v", got.Columns)
	}

	// A name another column has is refused, in red, and the sheet stays.
	press(t, tt, locales.DatasetsColumnMenu("Phone"))
	if err := tt.ChooseMenuItem(locales.DatasetsRenameColumn()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	typeIn(t, tt, locales.DatasetsColumnName(), "town")
	press(t, tt, locales.SettingsSave())
	if !hasText(tt, locales.DatasetsErrDuplicateColumn()) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)
	tt.Frame()

	press(t, tt, locales.DatasetsColumnMenu("Town"))
	if err := tt.ChooseMenuItem(locales.DatasetsKindSecret()); err != nil {
		t.Fatal(err)
	}
	settle(ta, tt)
	if got := get(); got.Columns[1].Kind != dataset.KindSecret || got.Cells[0][1] != dataset.Filled {
		t.Fatalf("Secret: %+v %q", got.Columns, got.Cells)
	}
	if got := secretOf(t, fp, info.ID, 1, "Town"); got != "Qingdao" {
		t.Errorf("the column's text went into the seal as %q", got)
	}

	press(t, tt, locales.DatasetsRename())
	typeIn(t, tt, locales.SettingsName(), "Shops")
	press(t, tt, locales.SettingsSave())
	if got := get(); got.Name != "Shops" {
		t.Fatalf("Rename: %q", got.Name)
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
	typeIn(t, tt, locales.DatasetsColumnName(), "Phone")
	press(t, tt, locales.SettingsSave())
	settle(ta, tt)
	got, err := fp.datasets.Get(info.ID)
	if err != nil || got.Rows != 4 || len(got.Columns) != 3 || got.Cells[0][0] != "North Gate" {
		t.Errorf("after four edits (%v): %d rows, columns %+v", err, got.Rows, got.Columns)
	}
}

// Delete asks first; export writes a CSV without the secret columns.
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
	if err != nil || strings.Contains(string(data), "Tr0ub4dor") || strings.Contains(string(data), "Password") || !strings.Contains(string(data), "East") {
		t.Fatalf("export (%v): %q", err, data)
	}

	if len(fp.keys.withPrefix(secret.DatasetKeyAccount(info.ID))) == 0 {
		t.Fatal("no key was kept for the secret cells")
	}
	press(t, tt, locales.SettingsDelete())
	if _, err := fp.datasets.Get(info.ID); err != nil {
		t.Fatal("deleted before the answer")
	}
	tt.Key(0, mg.KeyEnter)
	settle(ta, tt)
	if _, err := fp.datasets.Get(info.ID); err == nil {
		t.Fatal("not deleted")
	}
	if left := fp.keys.withPrefix(secret.DatasetKeyAccount(info.ID)); len(left) != 0 {
		t.Errorf("keys of the secrets stayed in the keychain: %q", left)
	}
}
