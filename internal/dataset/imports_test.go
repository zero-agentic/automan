package dataset

import (
	"go/build"
	"strings"
	"testing"
)

// A dataset is the person's table and nothing else of Automan.
func TestImportsNothingOfAutomans(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, imports := range [][]string{pkg.Imports, pkg.TestImports} {
		for _, path := range imports {
			if strings.HasPrefix(path, "github.com/zero-agentic/automan/") {
				t.Errorf("imports %s", path)
			}
		}
	}
}
