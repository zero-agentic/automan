package ui

import (
	"errors"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

func TestToggleRowTurnsByItsWordsAndItsSwitch(t *testing.T) {
	on := mg.NewSignal(false)
	turns := 0
	tt := newTester(t, func() {
		group().Children(func() {
			toggleRow("Record tasks", "Keeps a video of each task", true, on, func() { turns++ })
		})
	}, 600, 200)
	if err := tt.Click("Keeps a video of each task"); err != nil {
		t.Fatal(err)
	}
	if !on.Peek() || turns != 1 {
		t.Fatalf("after a click on the words: on %v, %d turns", on.Peek(), turns)
	}
	if err := tt.Click("Record tasks"); err != nil { // the switch's label
		t.Fatal(err)
	}
	if on.Peek() || turns != 2 {
		t.Errorf("after a click on the switch: on %v, %d turns", on.Peek(), turns)
	}
}

func TestDeleteAskRunsDeleteOnlyWhenChosen(t *testing.T) {
	var deleted []string
	var ask deleteAsk
	tt := newTester(t, func() {
		ask = newDeleteAsk()
		ask.dialog(func(name string) { deleted = append(deleted, name) })
	}, 600, 400)
	ask.ask("Stores")
	tt.Frame()
	if !tt.HasText(locales.SettingsDeleteTitle("Stores")) {
		t.Fatalf("no question: %q", tt.Texts())
	}
	if err := tt.Click(locales.SettingsCancel()); err != nil {
		t.Fatal(err)
	}
	ask.ask("Prices")
	tt.Frame()
	if err := tt.Click(locales.SettingsDelete()); err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 1 || deleted[0] != "Prices" {
		t.Errorf("deleted %q, want only Prices", deleted)
	}
}

func TestNameSheetShowsWhyAndClosesOnceSaved(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	f := newNameForm()
	tt := newTester(t, func() { ta.nameSheet(f) }, 800, 600)
	var tried []string
	f.start("Rename group", "Name", "Desk", func(name string, done func(error)) {
		tried = append(tried, name)
		if len(tried) == 1 {
			done(errors.New("taken"))
			return
		}
		done(nil)
	})
	tt.Frame()
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	if !f.open.Peek() || !tt.HasText("taken") {
		t.Fatalf("a refused name: open %v, texts %q", f.open.Peek(), tt.Texts())
	}
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if f.open.Peek() || tt.HasText("Rename group") {
		t.Errorf("the sheet stays after a name it took: %q", tt.Texts())
	}
	if len(tried) != 2 || tried[0] != "Desk" {
		t.Errorf("tried %q", tried)
	}
}

func TestIconButtonDisabledTakesNoClick(t *testing.T) {
	off := mg.NewSignal(true)
	clicks := 0
	tt := newTester(t, func() {
		iconButton(icX, "Remove", "Remove", off).OnClick(func() { clicks++ })
	}, 200, 200)
	tt.Click("Remove")
	off.Set(false)
	tt.Frame()
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Errorf("%d clicks, want the one while enabled", clicks)
	}
}

func TestRedTextFollowsTheReason(t *testing.T) {
	why := mg.NewSignal("")
	tt := newTester(t, func() { redText(why) }, 400, 200)
	why.Set("The file is gone")
	tt.Frame()
	if !tt.HasText("The file is gone") {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	why.Set("")
	tt.Frame()
	if tt.HasText("The file is gone") {
		t.Errorf("the reason stays: %q", tt.Texts())
	}
}
