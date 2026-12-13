package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
)

// shotAccounts is the sample table of the screenshots, in each language.
var shotAccounts = map[string]string{
	"en": "Email,Password,API Token,Region\nli.na@corp-test.com,Tr0ub4dor&3,tok_9f2a71c4,East\nwang.qiang@corp-test.com,Hunter2-Rocks,tok_51be09d2,North\nzhang.min@corp-test.com,correct-horse,tok_c77a3e18,South\nchen.jie@corp-test.com,battery-staple,tok_08d4aa6f,West\n",
	"zh": "邮箱,密码,API Token,区域\nli.na@corp-test.com,Tr0ub4dor&3,tok_9f2a71c4,华东\nwang.qiang@corp-test.com,Hunter2-Rocks,tok_51be09d2,华北\nzhang.min@corp-test.com,correct-horse,tok_c77a3e18,华南\nchen.jie@corp-test.com,battery-staple,tok_08d4aa6f,西南\n",
	"ja": "メール,パスワード,API Token,地域\nli.na@corp-test.com,Tr0ub4dor&3,tok_9f2a71c4,東日本\nwang.qiang@corp-test.com,Hunter2-Rocks,tok_51be09d2,北日本\nzhang.min@corp-test.com,correct-horse,tok_c77a3e18,西日本\nchen.jie@corp-test.com,battery-staple,tok_08d4aa6f,南日本\n",
}

// TestDatasetsScreenshots writes the Datasets page in each language and
// theme: a block of cells chosen, a cell typed into, rows chosen whole,
// the paste sheet, and columns a task wrote back.
func TestDatasetsScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "datasets-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, p := newDatasetsApp(t)
			text := shotAccounts[langShort(lang)]
			saveDataset(t, p, "Demo App accounts", text)
			stores := saveDataset(t, p, "Store addresses", "Name,City\nNorth Gate,Shanghai\nOld Port,Qingdao\n")
			tt := shotTester(t, ta, lang, dark, 1280, 820)
			snap := func(what string) {
				settle(tt)
				shot(tt, name(what))
			}

			press(t, tt, "Tr0ub4dor&3")
			r, _ := tt.Find("tok_c77a3e18")
			tt.HoldModifiers(mg.Shift)
			tt.ClickAt(r.Center())
			tt.HoldModifiers(0)
			snap("block")

			press(t, tt, "Hunter2-Rocks")
			tt.Type("Hunter3-Ro")
			snap("typing")
			tt.Key(0, mg.KeyEscape)

			clickRow(t, tt, "wang.qiang@corp-test.com", 0)
			clickRow(t, tt, "zhang.min@corp-test.com", mg.Shift)
			r, _ = tt.Find("li.na@corp-test.com")
			tt.MoveTo(mg.Point{X: r.X - 50, Y: r.Y + r.H/2})
			snap("rows")

			press(t, tt, locales.DatasetsPaste())
			typeIn(t, tt, locales.DatasetsPasteLabel(), text)
			snap("paste")
			tt.Key(0, mg.KeyEscape)

			ta.datasetShown.Set(stores.ID)
			tbl, err := p.Datasets().Get(stores.ID)
			if err != nil {
				t.Fatal(err)
			}
			src := &dataset.Origin{Job: "job1", Title: "Check stores"}
			ids := tbl.RowIDs
			if _, err := p.Datasets().WriteColumns(stores.ID, []dataset.Write{
				{Column: "Open", Kind: dataset.KindBool, Source: src, Values: map[string]string{ids[0]: "true", ids[1]: "false"}},
				{Column: "Visits", Kind: dataset.KindNumber, Source: src, Values: map[string]string{ids[0]: "12", ids[1]: "7"}},
			}); err != nil {
				t.Fatal(err)
			}
			ta.readDatasets()
			snap("written")
		}
	}
}
