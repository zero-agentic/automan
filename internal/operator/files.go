package operator

import (
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/tools"
	"github.com/zero-agentic/automan/internal/policy"
)

// filesExtension registers pi's file tools (harness/tools), working in cwd,
// and while the mode is Read only offers only the tools whose definitions
// are read-only, as pi's plan mode does: as the session starts, and again
// at the end of a turn after the mode changed. The phone's tools stay
// offered: the gateway's policy gates them.
func filesExtension(cwd string, mode func() policy.Mode) extensions.Extension {
	return func(api *extensions.API) {
		defs := tools.NewAllToolDefinitions(cwd, tools.ToolsOptions{Read: tools.ReadToolOptions{Images: imageProcessor{}}})
		for _, name := range tools.ToolNames {
			api.RegisterTool(defs[name])
		}
		set, readOnly := false, false
		apply := func() {
			ro := mode() == policy.ModeReadOnly
			if set && ro == readOnly {
				return
			}
			set, readOnly = true, ro
			var names []string
			for _, t := range api.GetAllTools() {
				if !ro || t.SourceInfo.Path == extPhone || t.Annotations.ReadOnlyHint != nil && *t.Annotations.ReadOnlyHint {
					names = append(names, t.Name)
				}
			}
			api.SetActiveTools(names)
		}
		api.OnSessionStart(func(extensions.Context, extensions.SessionStartEvent) error {
			apply()
			return nil
		})
		api.OnTurnEnd(func(extensions.Context, extensions.TurnEndEvent) (*extensions.BoundaryResult, error) {
			apply()
			return nil, nil
		})
	}
}
