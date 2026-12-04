package agent

import (
	"go/build"
	"strings"
	"testing"
)

// The loop knows the standard library and the model's messages, and
// nothing of Automan's phones, gateways or files, so that it can be tested
// and used alone. Its tests may talk to a model through the providers.
func TestImportsOnlyTheStandardLibraryAndLLM(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, imports := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
		for _, path := range imports {
			first, _, _ := strings.Cut(path, "/")
			if !strings.Contains(first, ".") {
				continue // the standard library
			}
			if path != "github.com/zero-agentic/automan/internal/llm" && (i == 0 || path != "github.com/zero-agentic/automan/internal/llm/providers") {
				t.Errorf("imports %s", path)
			}
		}
	}
}
