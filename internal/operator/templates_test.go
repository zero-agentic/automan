package operator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestTemplatesKeepTheirSpecs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "templates.json")
	ts, err := OpenTemplates(path)
	if err != nil {
		t.Fatal(err)
	}
	spec := validSpec()
	spec.Title, spec.NameColumn, spec.PerRow, spec.Total, spec.Apps = "Weekly", "City", Limits{Steps: 40, Minutes: 5, Cost: 0.5}, 10, []string{"com.dinely"}
	saved, err := ts.Save(Template{Name: " Search each city ", Spec: spec})
	if err != nil || saved.ID == "" || saved.Name != "Search each city" {
		t.Fatalf("%+v, %v", saved, err)
	}
	// What was saved reads back after a restart, from a file only the person reads.
	again, err := OpenTemplates(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.Get(saved.ID); !ok || !reflect.DeepEqual(got, saved) {
		t.Errorf("got %+v, %v\nwant %+v", got, ok, saved)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, %v", fi, err)
		}
	}
	// A change to what Save returned, or to the spec it was given, leaves the template as it is.
	saved.Spec.Instructions[0].Text, spec.Target.Phones[0] = "changed", "changed"
	if got, _ := ts.Get(saved.ID); got.Spec.Instructions[0].Text == "changed" || got.Spec.Target.Phones[0] == "changed" {
		t.Error("a template shares its lists with the caller")
	}
	if err := ts.Delete(saved.ID); err != nil || len(ts.List()) != 0 {
		t.Errorf("delete: %v", err)
	}
	if again, _ = OpenTemplates(path); len(again.List()) != 0 {
		t.Error("a deleted template came back")
	}
	if err := ts.Delete(saved.ID); !errors.Is(err, ErrNoTemplate) {
		t.Errorf("deleting twice: %v", err)
	}
}

func TestTemplatesSave(t *testing.T) {
	ts, _ := OpenTemplates("")
	first, err := ts.Save(Template{Name: "Weekly", Spec: validSpec()})
	if err != nil {
		t.Fatal(err)
	}
	noPhones := validSpec()
	noPhones.Target.Phones, noPhones.Concurrency = nil, 0
	noInstruction := validSpec()
	noInstruction.Instructions = nil
	tests := []struct {
		name string
		tp   Template
		want error
	}{
		{"no name", Template{Name: " ", Spec: validSpec()}, ErrTemplateName},
		{"a name on two lines", Template{Name: "a\nb", Spec: validSpec()}, ErrTemplateName},
		{"a long name", Template{Name: strings.Repeat("x", MaxTemplateName+1), Spec: validSpec()}, ErrTemplateName},
		{"a name another has, in another case", Template{Name: "WEEKLY", Spec: validSpec()}, ErrTemplateTaken},
		{"a spec that cannot start", Template{Name: "Other", Spec: noInstruction}, ErrNoInstruction},
		{"an id that is not there", Template{ID: "nope", Name: "Other", Spec: validSpec()}, ErrNoTemplate},
		{"a spec with no phones, for the person to pick", Template{Name: "No phones", Spec: noPhones}, nil},
		{"a dataset and phones that are gone", Template{Name: "Gone", Spec: func() JobSpec {
			s := validSpec()
			s.Source.Dataset = "gone"
			s.Target.Phones = []string{"unplugged"}
			s.Concurrency = 1
			return s
		}()}, nil},
		{"the same template again", first, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ts.Save(tc.tp); !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
		})
	}
	if names := func() (n []string) {
		for _, tp := range ts.List() {
			n = append(n, tp.Name)
		}
		return
	}(); !reflect.DeepEqual(names, []string{"Gone", "No phones", "Weekly"}) {
		t.Errorf("templates by name: %v", names)
	}
}

func TestTemplatesKeepAtMostTheirLimit(t *testing.T) {
	ts, _ := OpenTemplates("")
	for i := range MaxTemplates {
		if _, err := ts.Save(Template{Name: fmt.Sprint("t", i), Spec: validSpec()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ts.Save(Template{Name: "one more", Spec: validSpec()}); !errors.Is(err, ErrTemplatesFull) {
		t.Errorf("error %v", err)
	}
	first := ts.List()[0]
	if _, err := ts.Save(first); err != nil {
		t.Errorf("replacing one when full: %v", err)
	}
}

func TestOpenTemplatesRefusesAFileThatIsNotTemplates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "templates.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenTemplates(path); err == nil {
		t.Error("read a broken file")
	}
}
