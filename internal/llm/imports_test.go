package llm

import (
	"go/build"
	"strings"
	"testing"
)

// The package that talks to the models knows nothing of Automan's other
// packages, so that it can be tested and used alone.
func TestImportsNothingOfAutoman(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, imports := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
		for _, path := range imports {
			if strings.HasPrefix(path, "github.com/zero-agentic/automan/") && !strings.HasPrefix(path, "github.com/zero-agentic/automan/internal/llm/") &&
				path != "github.com/zero-agentic/automan/internal/golden" {
				t.Errorf("imports %s", path)
			}
		}
	}
}
