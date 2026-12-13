package operator

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// MaxTemplates is how many templates the person keeps.
const MaxTemplates = 200

// MaxTemplateName is the length of a template's name, in characters.
const MaxTemplateName = 80

// Errors of the templates.
var (
	ErrTemplateName  = fmt.Errorf("harness: a template's name is 1 to %d characters on one line", MaxTemplateName)
	ErrTemplateTaken = errors.New("harness: another template has that name")
	ErrTemplatesFull = fmt.Errorf("harness: at most %d templates", MaxTemplates)
	ErrNoTemplate    = errors.New("harness: no such template")
)

// Template is a saved task: its whole spec, named: target, data, outputs,
// install and clearing. It keeps no grant, and is never unattended: a
// schedule's run is. The dataset and the phones it names may be gone when it
// starts, which then refuses (Runner.Resolve); data it asks for (SourceAsk)
// and an empty target are given when it starts.
type Template struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Spec JobSpec `json:"spec"`
}

// Templates are the person's templates, in a file of their own
// (templates.json in the data folder) or in memory only.
type Templates struct {
	path string

	mu    sync.Mutex
	items []Template
}

// OpenTemplates reads the templates kept at path; an empty path keeps them
// in memory only. A file that is not there yet is no templates.
func OpenTemplates(path string) (*Templates, error) {
	t := &Templates{path: path}
	if path == "" {
		return t, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return t, nil
	}
	if err != nil {
		return nil, err
	}
	var f templateFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("harness: %s: %w", path, err)
	}
	if slices.ContainsFunc(f.Templates, func(tp Template) bool {
		return tp.Spec.Dist == "" || (len(tp.Spec.Instructions) == 0 && tp.Spec.Flow == nil && tp.Spec.FlowID == "")
	}) {
		// Templates of an earlier build: this one drops them.
		log.Printf("harness: deleting the templates of an earlier build in %s", path)
		if err := os.Remove(path); err != nil {
			return nil, err
		}
		return t, nil
	}
	t.items = f.Templates
	return t, nil
}

type templateFile struct {
	Templates []Template `json:"templates"`
}

// List returns the templates by name.
func (t *Templates) List() []Template {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Template, len(t.items))
	for i, it := range t.items {
		out[i] = it.clone()
	}
	slices.SortFunc(out, func(a, b Template) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// Get returns the template with that id.
func (t *Templates) Get(id string) (Template, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if i := t.indexLocked(id); i >= 0 {
		return t.items[i].clone(), true
	}
	return Template{}, false
}

// Save keeps a template: a new one when its ID is empty, else the one of that
// ID, which it replaces. The spec must be one a job could start with, but
// the target and the data, which the person may give when they start it.
func (t *Templates) Save(tp Template) (Template, error) {
	tp.Name = strings.TrimSpace(tp.Name)
	if n := utf8.RuneCountInString(tp.Name); n == 0 || n > MaxTemplateName || strings.ContainsFunc(tp.Name, unicode.IsControl) {
		return Template{}, ErrTemplateName
	}
	tp.Spec.Unattended = nil
	if err := tp.Spec.check(true); err != nil {
		return Template{}, err
	}
	tp = tp.clone()
	t.mu.Lock()
	defer t.mu.Unlock()
	i := t.indexLocked(tp.ID)
	switch {
	case tp.ID == "" && len(t.items) >= MaxTemplates:
		return Template{}, ErrTemplatesFull
	case tp.ID != "" && i < 0:
		return Template{}, ErrNoTemplate
	}
	for _, it := range t.items {
		if it.ID != tp.ID && strings.EqualFold(it.Name, tp.Name) {
			return Template{}, ErrTemplateTaken
		}
	}
	old := t.items
	t.items = slices.Clone(t.items)
	if i < 0 {
		tp.ID = randomID()
		t.items = append(t.items, tp)
	} else {
		t.items[i] = tp
	}
	if err := t.saveLocked(); err != nil {
		t.items = old
		return Template{}, err
	}
	return tp.clone(), nil
}

// Delete forgets a template.
func (t *Templates) Delete(id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := t.indexLocked(id)
	if i < 0 {
		return ErrNoTemplate
	}
	old := t.items
	t.items = slices.Delete(slices.Clone(t.items), i, i+1)
	if err := t.saveLocked(); err != nil {
		t.items = old
		return err
	}
	return nil
}

func (t *Templates) indexLocked(id string) int {
	return slices.IndexFunc(t.items, func(it Template) bool { return it.ID == id })
}

func (t *Templates) saveLocked() error {
	if t.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(templateFile{Templates: t.items}, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(t.path, data)
}

func (tp Template) clone() Template {
	tp.Spec = tp.Spec.clone()
	return tp
}
