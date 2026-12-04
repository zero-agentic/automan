package operator

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The leak check: a list of secret values, and every place Automan writes,
// sends or shows something. It reports where a value is, in any form it
// could take on the way, and never prints the value.

// artifact is one thing that must hold no secret.
type artifact struct {
	kind string // what it is: "model request", "transcript"
	name string
	data []byte
}

// leakForms are the ways a value is written: as it is, in JSON, in a URL, and
// in base64, standard and URL-safe, padded or not, and what forms (the
// transcript tests') adds: JSON twice and base64 at each alignment.
func leakForms(v string) map[string]string {
	j, _ := json.Marshal(v)
	m := map[string]string{
		"raw":           v,
		"json":          strings.Trim(string(j), `"`),
		"url":           url.QueryEscape(v),
		"url-path":      url.PathEscape(v),
		"base64":        base64.StdEncoding.EncodeToString([]byte(v)),
		"base64-raw":    base64.RawStdEncoding.EncodeToString([]byte(v)),
		"base64-url":    base64.URLEncoding.EncodeToString([]byte(v)),
		"base64-urlraw": base64.RawURLEncoding.EncodeToString([]byte(v)),
	}
	for i, f := range forms(v) {
		m[fmt.Sprint("alt ", i)] = f
	}
	return m
}

// leaks lists the artifacts that hold a value, with the label of the value and
// the forms it is in. A form shorter than 6 characters is not looked for: it
// would be found in anything.
func leaks(arts []artifact, values []string, label func(i int) string) []string {
	var out []string
	for _, a := range arts {
		for i, v := range values {
			var found []string
			for form, text := range leakForms(v) {
				if len(text) >= 6 && bytes.Contains(a.data, []byte(text)) {
					found = append(found, form)
				}
			}
			if len(found) > 0 {
				slices.Sort(found)
				out = append(out, fmt.Sprintf("%s %s holds %s (%s)", a.kind, a.name, label(i), strings.Join(found, ", ")))
			}
		}
	}
	return out
}

// tree is a folder to look through: every file's bytes and every path's name.
type tree struct{ kind, dir string }

// leakSources are where a run left what it wrote.
type leakSources struct {
	requests [][]byte
	trees    []tree
	// texts are what Automan showed: a log, a status, an export.
	texts map[string]string
}

// artifacts reads every source. A tree that cannot be read is an error: a
// check that looks at nothing passes.
func (s leakSources) artifacts() ([]artifact, error) {
	var out []artifact
	paths := 0
	for i, r := range s.requests {
		out = append(out, artifact{"model request", fmt.Sprint(i + 1), r})
	}
	for _, tr := range s.trees {
		err := filepath.WalkDir(tr.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(tr.dir, path)
			// A name is not reported: it may be the value.
			paths++
			out = append(out, artifact{tr.kind + " name", fmt.Sprint("#", paths), []byte(rel)})
			if d.IsDir() {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			out = append(out, artifact{tr.kind, fmt.Sprint("#", paths), data})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", tr.kind, err)
		}
	}
	for name, text := range s.texts {
		out = append(out, artifact{"text", name, []byte(text)})
	}
	return out, nil
}

// The check finds a value in each place a run leaves something, in each form.
// A tree's file names and a file's bytes are both looked at.
func TestLeakCheckSeesEveryPlace(t *testing.T) {
	const value = `pw<1>&"Zk 7!x`
	values := []string{"another-secret-value", value}
	label := func(i int) string { return fmt.Sprint("value ", i) }
	places := []struct {
		kind  string
		plant func(t *testing.T, s *leakSources, text string)
	}{
		{"model request", func(t *testing.T, s *leakSources, text string) {
			s.requests = append(s.requests, []byte(`{"m":"`+text+`"}`))
		}},
		{"transcript", func(t *testing.T, s *leakSources, text string) {
			os.WriteFile(filepath.Join(s.trees[0].dir, "s_1.jsonl"), []byte("x "+text), 0o600)
		}},
		{"transcript name", func(t *testing.T, s *leakSources, text string) {
			if err := os.WriteFile(filepath.Join(s.trees[0].dir, "saved-"+strings.ReplaceAll(text, "/", "_")), nil, 0o600); err != nil {
				if runtime.GOOS == "windows" {
					t.Skip("a Windows file name cannot hold this form") // < > " and the like
				}
				t.Fatal(err)
			}
		}},
		{"history", func(t *testing.T, s *leakSources, text string) {
			os.WriteFile(filepath.Join(s.trees[1].dir, "history.db"), []byte(text), 0o600)
		}},
		{"datasets", func(t *testing.T, s *leakSources, text string) {
			os.WriteFile(filepath.Join(s.trees[2].dir, "d.secret"), []byte(text), 0o600)
		}},
		{"text", func(t *testing.T, s *leakSources, text string) { s.texts["the log"] = "msg=" + text }},
	}
	newSources := func(t *testing.T) leakSources {
		return leakSources{trees: []tree{{"transcript", t.TempDir()}, {"history", t.TempDir()}, {"datasets", t.TempDir()}}, texts: map[string]string{}}
	}
	t.Run("a clean run", func(t *testing.T) {
		s := newSources(t)
		s.requests = [][]byte{[]byte(`{"a":"b"}`)}
		s.texts["status"] = "Signed in as user@example.test"
		arts, err := s.artifacts()
		if got := leaks(arts, values, label); err != nil || len(got) != 0 || len(arts) < 4 {
			t.Errorf("%d artifacts, %v, %v", len(arts), got, err)
		}
	})
	for _, p := range places {
		for form, text := range leakForms(value) {
			t.Run(p.kind+" "+form, func(t *testing.T) {
				s := newSources(t)
				p.plant(t, &s, text)
				arts, err := s.artifacts()
				if err != nil {
					t.Fatal(err)
				}
				got := leaks(arts, values, label)
				if !strings.Contains(strings.Join(got, "\n"), "holds value 1 (") {
					t.Errorf("%s not found: %v", form, got)
				}
				if strings.Contains(strings.Join(got, "\n"), value) {
					t.Error("the report holds the value")
				}
			})
		}
	}
	t.Run("a folder that is not there", func(t *testing.T) {
		s := leakSources{trees: []tree{{"transcript", filepath.Join(t.TempDir(), "none")}}}
		if _, err := s.artifacts(); err == nil {
			t.Error("a check of nothing passed")
		}
	})
}
