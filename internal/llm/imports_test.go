package llm

import (
	"go/build"
	"strings"
	"testing"
)

// The packages that talk to the models know nothing of Automan's other
// packages, so that they can be tested and used alone: llm needs nothing,
// its APIs (api) need llm, and the providers need both.
func TestImports(t *testing.T) {
	const mod = "github.com/zero-agentic/automan/"
	allowed := map[string][]string{
		".":         nil,
		"api":       {"internal/llm"},
		"providers": {"internal/llm", "internal/llm/api"},
	}
	for dir, ok := range allowed {
		pkg, err := build.ImportDir(dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imports := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
			for _, path := range imports {
				p, ours := strings.CutPrefix(path, mod)
				if !ours || p == "internal/golden" {
					continue
				}
				found := false
				for _, a := range ok {
					found = found || p == a
				}
				if !found {
					t.Errorf("%s imports %s", dir, path)
				}
			}
		}
	}
}
