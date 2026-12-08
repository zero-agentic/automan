package schema_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The vendored JSON-Schema-Test-Suite: its test files, the remote documents
// and the official meta-schemas.

// suiteFile is one test file: its path below tests/ and its groups.
type suiteFile struct {
	name   string
	draft  string
	groups []suiteGroup
}

// suiteGroup is a schema with values and whether each is valid.
type suiteGroup struct {
	Description string `json:"description"`
	Schema      any    `json:"schema"`
	Tests       []struct {
		Description string `json:"description"`
		Data        any    `json:"data"`
		Valid       bool   `json:"valid"`
	} `json:"tests"`
}

const (
	fixtures = "testdata"
	root     = "testdata/json-schema-test-suite"
)

// suiteFiles are every test file of drafts 2020-12 and 7.
func suiteFiles(t *testing.T) []suiteFile {
	var files []suiteFile
	for _, d := range []struct{ dir, draft string }{{"draft2020-12", "2020-12"}, {"draft7", "7"}} {
		for _, path := range jsonFiles(t, filepath.Join(root, "tests", d.dir)) {
			rel, _ := filepath.Rel(filepath.Join(root, "tests"), path)
			var groups []suiteGroup
			readJSON(t, path, &groups)
			files = append(files, suiteFile{strings.TrimSuffix(filepath.ToSlash(rel), ".json"), d.draft, groups})
		}
	}
	return files
}

// suiteSchemas are the remote documents and meta-schemas the tests
// reference, by URI (fresh copies).
func suiteSchemas(t *testing.T) map[string]any {
	schemas := map[string]any{}
	remotes := filepath.Join(root, "remotes")
	for _, path := range jsonFiles(t, remotes) {
		rel, _ := filepath.Rel(remotes, path)
		schemas["http://localhost:1234/"+filepath.ToSlash(rel)] = readSchema(t, path)
	}
	meta := filepath.Join(fixtures, "meta-schemas")
	schemas["http://json-schema.org/draft-07/schema"] = readSchema(t, filepath.Join(meta, "draft-07-schema.json"))
	schemas["https://json-schema.org/draft/2020-12/schema"] = readSchema(t, filepath.Join(meta, "draft2020-12-schema.json"))
	for _, vocabulary := range []string{"core", "applicator", "unevaluated", "validation", "meta-data", "format-annotation", "content"} {
		schemas["https://json-schema.org/draft/2020-12/meta/"+vocabulary] = readSchema(t, filepath.Join(meta, "draft2020-12-meta-"+vocabulary+".json"))
	}
	return schemas
}

func readSchema(t *testing.T, path string) any {
	var schema any
	readJSON(t, path, &schema)
	return schema
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func jsonFiles(t *testing.T, dir string) []string {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".json") {
			out = append(out, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
