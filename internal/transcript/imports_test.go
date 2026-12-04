package transcript

import (
	"go/build"
	"strings"
	"testing"
)

// A transcript knows the shapes of the conversation (agent, llm) and
// nothing else of Automan: not the loop's behaviour, the harness, the
// gateway or the history. Its tests may talk to a model through the
// providers.
func TestImportsOnlyTheStandardLibraryLLMAndAgent(t *testing.T) {
	allowed := map[string]bool{
		"github.com/zero-agentic/automan/internal/llm":   true,
		"github.com/zero-agentic/automan/internal/agent": true,
	}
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
			if !allowed[path] && (i == 0 || path != "github.com/zero-agentic/automan/internal/llm/providers") {
				t.Errorf("imports %s", path)
			}
		}
	}
}
