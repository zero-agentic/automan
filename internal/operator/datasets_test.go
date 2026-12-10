package operator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/policy"
)

// results are the texts of the tool results a request carries, by call id.
func results(t *testing.T, r request) map[string]string {
	t.Helper()
	_, res, _ := lastBlocks(t, r)
	out := map[string]string{}
	for id, b := range res {
		out[id] = resultText(b)
	}
	return out
}

// A table file is read by reference: the preview's request holds the
// columns and ten rows, never the rest; the import saves every row with
// the kinds the model named, and the dataset reads back.
func TestAssistantPreviewsAndImportsATable(t *testing.T) {
	h := assistantHarness(t, func(o *Options) { o.Datasets = dataset.Open(t.TempDir()) })
	var b strings.Builder
	b.WriteString("Shop,City,Visits\n")
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "Shop %02d,City %02d,%d\n", i, i, i*3)
	}
	file := filepath.Join(t.TempDir(), "shops.csv")
	os.WriteFile(file, []byte(b.String()), 0o644)
	h.api.turns = []turn{
		calls(tool("p1", datasetPreviewName, map[string]any{"source": file})),
		calls(tool("i1", datasetImportName, map[string]any{"source": file, "name": "Shops",
			"columns": []any{map[string]any{"from": "Shop"}, map[string]any{"from": "visits", "name": "Visits", "kind": "number"}}})),
		calls(tool("r1", datasetReadName, map[string]any{"dataset": "Shops", "from": 49})),
		writes("Saved."),
	}
	id := h.startAssistant(t, "Keep this table", policy.ModeAuto)
	h.ended(t, id)
	reqs := h.api.requests()
	preview := results(t, reqs[1])["p1"]
	if !strings.Contains(preview, `"shops": 50 rows, 3 columns.`) || !strings.Contains(preview, "Visits (number)") ||
		!strings.Contains(preview, "| 10 | Shop 10 | City 10 | 30 |") || strings.Contains(reqs[1].raw, "Shop 11") || !strings.Contains(preview, "Nothing was saved.") {
		t.Errorf("the preview: %s", preview)
	}
	if got := results(t, reqs[2])["i1"]; !strings.HasPrefix(got, `Created the dataset "Shops"`) || !strings.Contains(got, "50 rows, columns: Shop (text), Visits (number)") {
		t.Errorf("the import: %s", got)
	}
	if got := results(t, reqs[3])["r1"]; !strings.Contains(got, "| 50 |") || !strings.Contains(got, "| Shop 50 | 150 |") || strings.Contains(got, "Shop 48") {
		t.Errorf("the read: %s", got)
	}
}

// Free text the person pasted becomes rows through a rule the model writes
// from the sample; the lines it misses are named.
func TestAssistantImportsPastedText(t *testing.T) {
	h := assistantHarness(t, func(o *Options) { o.Datasets = dataset.Open(t.TempDir()) })
	rule := map[string]any{"columns": []any{"Name", "Phone"}, "pattern": `(\w+): (\d+)`}
	h.api.turns = []turn{
		calls(tool("p1", datasetPreviewName, map[string]any{"source": "message", "rule": rule})),
		calls(tool("i1", datasetImportName, map[string]any{"source": "message", "rule": rule, "name": "Contacts"})),
		writes("Saved."),
	}
	id := h.startAssistant(t, "Ana: 111\nBo: 222\nnot a row\nCy: 333", policy.ModeAuto)
	h.ended(t, id)
	reqs := h.api.requests()
	if got := results(t, reqs[1])["p1"]; !strings.Contains(got, "3 rows, 2 columns") || !strings.Contains(got, "1 lines do not fit the rule: 3") {
		t.Errorf("the preview: %s", got)
	}
	info, ok := h.r.tableNamed("Contacts")
	if !ok || info.Rows != 3 {
		t.Errorf("the dataset: %+v", info)
	}
}

// Changes go through the Store and the Datasets page undoes them; a dataset
// a batch task waits to run over is in use; export writes CSV and xlsx.
func TestAssistantChangesDatasets(t *testing.T) {
	store := dataset.Open(t.TempDir())
	h := assistantHarness(t, func(o *Options) { o.Datasets = store })
	t0, _ := dataset.ParseText("leads.csv", []byte("Email,City\nli@x.test,Oslo\nbo@x.test,Rome\n"))
	t0.Name = "Leads"
	leads, err := store.Save(t0)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	h.api.turns = []turn{
		calls(tool("u1", datasetUpdateName, map[string]any{"dataset": "Leads", "key": "Email", "rows": []any{
			map[string]any{"cells": map[string]any{"Email": "li@x.test", "City": "Paris"}},
			map[string]any{"cells": map[string]any{"Email": "cy@x.test", "Score": "3"}},
		}})),
		calls(tool("c1", datasetColumnsName, map[string]any{"dataset": "Leads", "kinds": map[string]any{"Score": "number"}, "rename": map[string]any{"City": "Town"}})),
		calls(tool("e1", datasetExportName, map[string]any{"dataset": "Leads", "path": filepath.Join(out, "leads.xlsx")}),
			tool("e2", datasetExportName, map[string]any{"dataset": "Leads", "path": filepath.Join(out, "leads.csv")})),
		writes("Done."),
	}
	id := h.startAssistant(t, "Update the leads", policy.ModeFull)
	h.ended(t, id)
	reqs := h.api.requests()
	if got := results(t, reqs[1])["u1"]; !strings.Contains(got, "1 rows changed, 1 added; it has 3 rows") {
		t.Errorf("the update: %s", got)
	}
	got, _ := store.Get(leads.ID)
	if columnKinds(got.Columns) != "Email (text), Town (text), Score (number)" || got.Cells[0][1] != "Paris" || got.Cells[2][0] != "cy@x.test" {
		t.Errorf("the dataset: %s %q", columnKinds(got.Columns), got.Cells)
	}
	for _, f := range []string{"leads.xlsx", "leads.csv"} {
		data, err := os.ReadFile(filepath.Join(out, f))
		if err != nil {
			t.Fatal(err)
		}
		back, err := dataset.ParseText(f, data)
		if err != nil || len(back.Cells) != 3 || back.Cells[0][1] != "Paris" {
			t.Errorf("%s: %q %v", f, back.Cells, err)
		}
	}
	if err := store.Undo(leads.ID); err != nil {
		t.Fatal(err)
	}
	if back, _ := store.Get(leads.ID); columnKinds(back.Columns) != "Email (text), City (text), Score (text)" || len(back.Cells) != 3 {
		t.Errorf("after one undo: %s %q", columnKinds(back.Columns), back.Cells)
	}

	// A batch task proposed over the dataset keeps it as it is.
	h.r.opt.Phones = h.g
	cfg := Config{Provider: providers.Anthropic}
	if _, err := h.r.startJob(cfg, JobSpec{Title: "Visit", Dist: DistRows, Instructions: []Instruction{{Text: "Visit {{Email}}"}},
		Target: Target{Phones: []string{"pixel"}}, Source: Source{Kind: SourceDataset, Dataset: leads.ID}}, true); err != nil {
		t.Fatal(err)
	}
	h.api.turns = append(h.api.turns, calls(tool("d1", datasetDeleteName, map[string]any{"dataset": "Leads"})), writes("I cannot."))
	if err := h.r.Continue(id, "Delete it", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	h.ended(t, id)
	reqs = h.api.requests()
	if got := results(t, reqs[len(reqs)-1])["d1"]; !strings.HasPrefix(got, "error: in_use\nThe batch task \"Visit\"") {
		t.Errorf("the delete: %s", got)
	}
	if _, err := store.Get(leads.ID); err != nil {
		t.Errorf("deleted: %v", err)
	}
}
