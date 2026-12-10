package operator

import (
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/tools"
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
