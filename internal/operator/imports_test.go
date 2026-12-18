package operator

import (
	"go/build"
	"strings"
	"testing"
)

// The operator is where Automan's pieces meet: the loop (agent) and its extensions, the skills, the model
// (ai, its APIs and providers), its own MCP server and the gateway's types behind it (the policy's
// rules, an .apk for a job to install), the schedule, whose host it is on the computer (schedhost.go), and the notes and
// guides. It does not reach for the window or the drivers. What the packages under harness import is
// tested in harness/imports_test.go.
func TestImports(t *testing.T) {
	const own = "github.com/zero-agentic/automan/"
	allowed := map[string]bool{
		"harness/agent":        true,
		"harness/extensions":   true,
		"harness/session":      true,
		"harness/runtime":      true,
		"harness/tools":        true,
		"harness/compaction":   true,
		"internal/dataset":     true,
		"harness/frontmatter":  true,
		"harness/skills":       true,
		"harness/ai":           true,
		"harness/ai/api":       true,
		"harness/ai/providers": true,
		"internal/mcp":         true,
		"internal/gateway":     true,
		"internal/approval":    true,
		"internal/policy":      true,
		"internal/apppkg":      true,
		"internal/screen":      true,
		"internal/secret":      true,
		"internal/rpa/spec":    true,
		"internal/rpa/lint":    true,
		"internal/rpa/store":   true,
		"internal/rpa/engine":  true,
		"internal/rpa/ext":     true,
		"internal/schedule":    true,
		"guides":               true,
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
