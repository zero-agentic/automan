package dataset

import (
	"go/build"
	"strings"
	"testing"
)

// A dataset is the person's table and its keys: it imports the secret
// package and nothing else of Automan's.
func TestImportsOnlyTheSecretPackage(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, imports := range [][]string{pkg.Imports, pkg.TestImports} {
		for _, path := range imports {
			if strings.HasPrefix(path, "github.com/zero-agentic/automan/") && path != "github.com/zero-agentic/automan/internal/secret" {
				t.Errorf("imports %s", path)
			}
		}
	}
}
