package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/ui/fakeapi"
)

// Tasks and Datasets are two rows above Activity, which take the person to
// their pages; without a runner that keeps datasets there are none.
func TestSidebarTasksAndDatasets(t *testing.T) {
	ta, _, tt := newAskApp(t, true, true)
	tt.Frame()
	press(t, tt, locales.SidebarTasks())
	if ta.page != pageTasks || !hasText(tt, locales.JobsEmpty()) {
		t.Fatalf("Tasks opened page %v: %q", ta.page, tt.Texts())
	}
	press(t, tt, locales.SidebarDatasets())
	if ta.page != pageDatasets || !hasText(tt, locales.DatasetsEmpty()) {
		t.Fatalf("Datasets opened page %v: %q", ta.page, tt.Texts())
	}
	rows := map[string]float32{}
	for _, name := range []string{locales.SidebarTasks(), locales.SidebarDatasets(), locales.SidebarActivity()} {
		e, ok := tt.Access(name)
		if !ok {
			t.Fatalf("no row %q", name)
		}
		rows[name] = e.Bounds.Y
	}
	if !(rows[locales.SidebarTasks()] < rows[locales.SidebarDatasets()] && rows[locales.SidebarDatasets()] < rows[locales.SidebarActivity()]) {
		t.Errorf("the rows are not Tasks, Datasets, Activity from the top: %v", rows)
	}

	ta2 := newTestApp(t, fakeapi.OnePhone)
	tt2 := mg.NewTester(ta2.view, 1280, 820)
	tt2.Frame()
	for _, name := range []string{locales.SidebarTasks(), locales.SidebarDatasets()} {
		if _, ok := tt2.Access(name); ok {
			t.Errorf("%q shows with no runner", name)
		}
	}
}
