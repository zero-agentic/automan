// rpa_list and rpa_get: listing and reading saved flows.

package ext

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/store"
)

func listTool(d Deps) extensions.ToolDefinition {
	return extensions.ToolDefinition{
		Name:          ListName,
		Label:         ListName,
		Annotations:   readOnlyHints(),
		PromptSnippet: "List saved RPA flows",
		Description:   "List every saved flow under ~/.automan/rpa/ with its id, name, platform, transport, step counts, and model overrides.",
		Parameters:    objectSchema(nil, map[string]any{}),
		Execute: func(context.Context, string, map[string]any, func(agent.AgentToolResult), extensions.Context) (agent.AgentToolResult, error) {
			return list(d), nil
		},
	}
}

func list(d Deps) agent.AgentToolResult {
	st := d.Store()
	if st == nil {
		return agent.TextResult("No flow store is configured.")
	}
	flows, problems := st.List()
	if len(problems) == 1 && problems[0].ID == "" {
		return fail("internal", problems[0].Err.Error())
	}
	if len(flows) == 0 && len(problems) == 0 {
		return agent.TextResult("No saved flows yet.")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d saved flows:\n", len(flows))
	for _, f := range flows {
		meta := []string{fmt.Sprintf("%d steps", len(f.Steps))}
		if len(f.Teardown) > 0 {
			meta = append(meta, fmt.Sprintf("%d teardown", len(f.Teardown)))
		}
		if f.Platform != "" {
			meta = append(meta, f.Platform)
		}
		if f.Transport != "" {
			meta = append(meta, f.Transport)
		}
		if f.Model != "" {
			meta = append(meta, "model="+f.Model)
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", f.ID, f.Name, strings.Join(meta, ", "))
	}
	if len(problems) > 0 {
		fmt.Fprintf(&b, "%d flow files do not read:\n", len(problems))
		for _, p := range problems {
			fmt.Fprintf(&b, "- %s: %v\n", p.ID, p.Err)
		}
	}
	return agent.TextResult(strings.TrimSpace(b.String()))
}

func getTool(d Deps) extensions.ToolDefinition {
	return extensions.ToolDefinition{
		Name:          GetName,
		Label:         GetName,
		Annotations:   readOnlyHints(),
		PromptSnippet: "Read a saved flow YAML",
		Description:   "Read a saved flow's full YAML and current static lint diagnostics by id.",
		Parameters:    objectSchema([]string{"id"}, map[string]any{"id": flowProp}),
		Execute: func(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
			return get(d, args), nil
		},
	}
}

func get(d Deps, args map[string]any) agent.AgentToolResult {
	st := d.Store()
	if st == nil {
		return fail("not_found", "No flow store is configured.")
	}
	id := strings.TrimSpace(argString(args, "id"))
	f, err := st.Get(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fail("not_found", fmt.Sprintf("No flow %q. Call %s.", id, ListName))
		}
		return fail("invalid_argument", err.Error())
	}
	raw, err := f.MarshalYAMLBytes()
	if err != nil {
		return fail("internal", err.Error())
	}
	diags := lint.Lint(f, lint.Options{Blocked: d.Blocked()})
	var b strings.Builder
	fmt.Fprintf(&b, "Flow %s (%s):\n```yaml\n%s```\n", f.ID, f.Name, string(raw))
	if len(diags) > 0 {
		b.WriteString("\nDiagnostics:\n")
		b.WriteString(formatDiagnostics(diags))
	}
	return agent.TextResult(strings.TrimSpace(b.String()))
}
