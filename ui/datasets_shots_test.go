package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"

	mg "github.com/egoist/mygo/ui"
)

// shotAccounts is the sample table of the screenshots, in each language.
var shotAccounts = map[string]string{
	"en": "Email,Password,API Token,Region\nli.na@corp-test.com,Tr0ub4dor&3,tok_9f2a71c4,East\nwang.qiang@corp-test.com,Hunter2-Rocks,tok_51be09d2,North\nzhang.min@corp-test.com,correct-horse,tok_c77a3e18,South\nchen.jie@corp-test.com,battery-staple,tok_08d4aa6f,West\n",
	"zh": "邮箱,密码,API Token,区域\nli.na@corp-test.com,Tr0ub4dor&3,tok_9f2a71c4,华东\nwang.qiang@corp-test.com,Hunter2-Rocks,tok_51be09d2,华北\nzhang.min@corp-test.com,correct-horse,tok_c77a3e18,华南\nchen.jie@corp-test.com,battery-staple,tok_08d4aa6f,西南\n",
	"ja": "メール,パスワード,API Token,地域\nli.na@corp-test.com,Tr0ub4dor&3,tok_9f2a71c4,東日本\nwang.qiang@corp-test.com,Hunter2-Rocks,tok_51be09d2,北日本\nzhang.min@corp-test.com,correct-horse,tok_c77a3e18,西日本\nchen.jie@corp-test.com,battery-staple,tok_08d4aa6f,南日本\n",
}

// shotTester is a tester of the app at 2x in a language and theme.
func shotTester(t *testing.T, ta *testApp, lang string, dark bool, w, h int) *mg.Tester {
	t.Helper()
	tt := mg.NewTester(ta.view, w, h)
	tt.SetScale(2)
	tt.SetDark(dark)
	inLanguage(t, lang, tt)
	return tt
}

// shotWriter writes screenshots into the folder AUTOMAN_SCREENSHOTS names, or
// skips the test.
func shotWriter(t *testing.T) func(tt *mg.Tester, name string) {
	t.Helper()
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	return func(tt *mg.Tester, name string) {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDatasetsScreenshots writes the Datasets page and its import sheet, in
// each language and theme.
func TestDatasetsScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "datasets-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, fp, _ := newAskApp(t, true, true)
			tt := shotTester(t, ta, lang, dark, 1280, 820)
			text := shotAccounts[langShort(lang)]
			accounts := saveDataset(t, fp, "Demo App accounts", text)
			stores := saveDataset(t, fp, "Store addresses", "Name,City\nNorth Gate,Shanghai\nOld Port,Qingdao\n")
			ta.page = pageDatasets
			tt.Frame()
			tt.Frame()
			shot(tt, name("grid"))

			click := func(s string, mods mg.Modifiers) {
				r, ok := tt.Find(s)
				if !ok {
					t.Fatalf("no %q", s)
				}
				tt.ClickAtWith(mods, r.X+r.W/2, r.Y+r.H/2)
				tt.Frame()
				tt.Frame()
			}
			click("Hunter2-Rocks", 0)
			shot(tt, name("grid-cell"))
			tt.Key(0, mg.KeyF2)
			tt.Frame()
			tt.Frame()
			shot(tt, name("grid-edit"))
			tt.Key(0, mg.KeyEscape)
			click("2", 0)
			click("3", mg.Shift)
			shot(tt, name("grid-rows"))
			ta.clearRows()
			r, _ := tt.Find("li.na@corp-test.com")
			tt.Move(r.X-numbersWidth/2, r.Y+r.H/2)
			tt.Frame()
			tt.Frame()
			shot(tt, name("grid-hover"))
			ta.ds.colMenuAt, ta.ds.colMenu = 3, true
			tt.Frame()
			tt.Frame()
			shot(tt, name("grid-column-menu"))
			tt.CloseMenu()
			tt.Frame()

			ta.ds.imp = datasetImport{}
			ta.pasteDataset()
			ta.ds.imp.text = text
			tt.Frame()
			tt.Frame()
			shot(tt, name("paste"))
			ta.ds.imp.into = accounts.ID
			tt.Frame()
			tt.Frame()
			shot(tt, name("paste-append"))
			ta.ds.imp.into = ""

			fp.rule = dataset.Rule{Columns: []string{"Apple ID", "密码"}, Pattern: `App Store账号密码：\s*(\S+?)-+密码：\s*(\S+)`}
			fp.ruleRes = ai.CheckResult{OK: true}
			ta.ds.imp.text = "App Store账号密码：cinnamon.1973@hotmail.com----密码：ddND5859\nApp Store账号密码：li.na@corp-test.com----密码：Tr0ub4dor&3\n备注：明天再加\n"
			tt.Frame()
			shot(tt, name("paste-messy"))
			ta.tidyPasted()
			settle(ta, tt)
			shot(tt, name("paste-tidied"))
			ta.ds.imp.open = false

			tbl, err := fp.datasets.Get(stores.ID)
			if err != nil {
				t.Fatal(err)
			}
			src := &dataset.Origin{Job: "job1", Title: "Check stores"}
			ids := tbl.RowIDs
			if _, err := fp.datasets.WriteColumns(stores.ID, []dataset.Write{
				{Column: "Open", Kind: dataset.KindBool, Source: src, Values: map[string]string{ids[0]: "true", ids[1]: "false"}},
				{Column: "Visits", Kind: dataset.KindNumber, Source: src, Values: map[string]string{ids[0]: "12", ids[1]: "7"}},
			}); err != nil {
				t.Fatal(err)
			}
			ta.ds.read = time.Time{}
			ta.ds.sel = stores.ID
			tt.Frame()
			ta.chooseDataset(stores.ID)
			tt.Frame()
			tt.Frame()
			shot(tt, name("written"))
		}
	}
}
