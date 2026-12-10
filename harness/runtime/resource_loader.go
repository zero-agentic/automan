package runtime

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/zero-agentic/automan/harness/extensions"
)

// contextFileNames are the names of a folder's instructions file, in the
// order pi's loadContextFileFromDir tries them (resource-loader.ts).
var contextFileNames = []string{"AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"}

// LoadContextFile is dir's instructions file, the first of
// contextFileNames that is a file it can read; nil when there is none.
func LoadContextFile(dir string) *extensions.ContextFile {
	for _, name := range contextFileNames {
		path := filepath.Join(dir, name)
		if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		return &extensions.ContextFile{Path: path, Content: stripBOM(string(data))}
	}
	return nil
}

// LoadAppendSystemPrompt is dir's APPEND_SYSTEM.md, which the prompt adds
// (BuildSystemPromptOptions.AppendSystemPrompt); "" when there is none.
func LoadAppendSystemPrompt(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "APPEND_SYSTEM.md"))
	if err != nil {
		return ""
	}
	return stripBOM(string(data))
}

func stripBOM(s string) string { return strings.TrimPrefix(s, "\uFEFF") }
