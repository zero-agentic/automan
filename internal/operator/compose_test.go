package operator

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/zero-agentic/automan/internal/policy"
)

// The form becomes the spec: the split, its data as the source, how rows
// go to phones, the total, the apps.
func TestComposeSpec(t *testing.T) {
	one := Target{Phones: []string{"a"}}
	s, err := ComposeSpec(Compose{Text: " Check prices ", Dist: DistEach, Target: one, Mode: policy.ModeAuto})
	if err != nil || s.Dist != DistEach || s.Current().Text != "Check prices" || s.Mode != policy.ModeAuto {
		t.Errorf("plain task: %+v, %v", s, err)
	}

	rows := Compose{Text: "Check {{Store}}", Dist: DistRows, Target: one,
		Data:   Source{Kind: SourceRows, Columns: []string{"Store", "Phone"}, Rows: [][]string{{"North", "a"}, {"Port", "b"}}},
		Assign: AssignColumn, PhoneColumn: "Phone", NameColumn: "Store", Total: "12.5", Retry: 2, Once: "3"}
	s, err = ComposeSpec(rows)
	if err != nil {
		t.Fatal(err)
	}
	if s.Source.Kind != SourceRows || !slices.Equal(s.Source.Columns, []string{"Store", "Phone"}) || len(s.Source.Rows) != 2 ||
		s.Assign != AssignColumn || s.PhoneColumn != "Phone" || s.NameColumn != "Store" || s.Total != 12.5 || s.Retry != 2 || s.Concurrency != 3 {
		t.Errorf("by data: %+v", s)
	}
	rows.Data.Rows[0][0] = "changed"
	if s.Source.Rows[0][0] != "North" {
		t.Error("the spec shares the form's rows")
	}
	rows.Assign = AssignQueue
	if s, _ := ComposeSpec(rows); s.PhoneColumn != "" {
		t.Errorf("the phone column stays without its assign: %+v", s)
	}
	rows.Dist = DistEach
	if s, _ := ComposeSpec(rows); s.Source.Kind != "" || s.Assign != "" || s.NameColumn != "" {
		t.Errorf("data goes with Every phone: %+v", s)
	}

	if s, _ := ComposeSpec(Compose{Text: "x", Dist: DistRows, Target: one, Data: Source{Kind: SourceDataset, Dataset: "ds1"}, Assign: AssignQueue}); s.Source.Kind != SourceDataset || s.Source.Dataset != "ds1" || s.Assign != AssignQueue {
		t.Errorf("dataset: %+v", s)
	}
	if s, _ := ComposeSpec(Compose{Text: "x", Dist: DistRows, Target: one, Data: Source{Kind: SourceJob, Job: "j1"}}); s.Source.Kind != SourceJob || s.Source.Job != "j1" {
		t.Errorf("last result: %+v", s.Source)
	}

	if _, err := ComposeSpec(Compose{Text: "x", Dist: DistEach, Target: one, Total: "a lot"}); !errors.Is(err, ErrLimits) {
		t.Errorf("a total that is no number: %v", err)
	}
	if _, err := ComposeSpec(Compose{Text: "x", Dist: DistEach, Target: one, AppsOnly: true}); !errors.Is(err, ErrNoApps) {
		t.Errorf("no app chosen: %v", err)
	}
	if s, err := ComposeSpec(Compose{Text: "x", Dist: DistEach, Target: one, AppsOnly: true, Apps: []string{"Dinely"}}); err != nil || !slices.Equal(s.Apps, []string{"Dinely"}) {
		t.Errorf("apps: %+v, %v", s.Apps, err)
	}
}

// A task the form describes comes back from its spec as the same form,
// and one it cannot hold does not.
func TestComposeOf(t *testing.T) {
	c := Compose{Text: "Search {{item}}", Title: "Prices", Dist: DistRows, Target: Target{Group: "g1"},
		Data: Source{Kind: SourceDataset, Dataset: "d1"}, NameColumn: "item", Assign: AssignRoundRobin,
		Outputs: []OutputField{{Name: "price", Type: FieldNumber}}, Trial: true, Once: "2", Retry: 1,
		PerRow: Limits{Steps: 30}, Total: "1.5", Mode: policy.ModeAuto, AppsOnly: true, Apps: []string{"com.shop"}}
	s, err := ComposeSpec(c)
	if err != nil {
		t.Fatal(err)
	}
	back, ok := ComposeOf(s)
	if !ok || !reflect.DeepEqual(back, c) {
		t.Fatalf("ComposeOf(ComposeSpec(c)) = %+v, %v\nwant %+v", back, ok, c)
	}
	s.FlowID = "f1"
	if _, ok := ComposeOf(s); ok {
		t.Fatal("a flow's task in the form")
	}
}
