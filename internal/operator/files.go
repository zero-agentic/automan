package operator

import (
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/tools"
	"github.com/zero-agentic/automan/internal/policy"
)

// filesExtension registers pi's file tools (harness/tools), working in cwd.
func filesExtension(cwd string) extensions.Extension {
	return func(api *extensions.API) {
		defs := tools.NewAllToolDefinitions(cwd, tools.ToolsOptions{Read: tools.ReadToolOptions{Images: imageProcessor{}}})
		for _, name := range tools.ToolNames {
			api.RegisterTool(defs[name])
		}
	}
}

// filesModeSentence is what the file tools may do in mode m.
func filesModeSentence(m policy.Mode) string {
	switch m {
	case policy.ModeReadOnly:
		return "The file tools only read."
	case policy.ModeRules, policy.ModeAuto:
		return "Overwriting or deleting a file outside your folder asks the person first; protected paths are never written."
	}
	return "Protected paths are never written."
}
