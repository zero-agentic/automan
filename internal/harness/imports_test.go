package harness

import (
	"go/build"
	"strings"
	"testing"
)

// The harness is where Automan's pieces meet: the loop (agent), the model
// (llm, its APIs and providers), its own MCP server and the gateway's types behind it (the policy's
// rules, an .apk for a job to install), and the notes and guides. It does not reach for the schedule, which calls it, nor
// for the window or the drivers. What the loop and the transcripts import is
// tested in their own packages.
func TestImports(t *testing.T) {
	const own = "github.com/zero-agentic/automan/"
	allowed := map[string]bool{
		"internal/agent":         true,
		"internal/transcript":    true,
		"internal/dataset":       true,
		"internal/frontmatter":   true,
		"internal/llm":           true,
		"internal/llm/api":       true,
		"internal/llm/providers": true,
		"internal/mcp":           true,
		"internal/gateway":       true,
		"internal/policy":        true,
		"internal/apppkg":        true,
		"internal/screen":        true,
		"internal/secret":        true,
		"guides":                 true,
	}
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range pkg.Imports {
		if rest, ok := strings.CutPrefix(path, own); ok && !allowed[rest] {
			t.Errorf("imports %s", path)
		}
	}
}
