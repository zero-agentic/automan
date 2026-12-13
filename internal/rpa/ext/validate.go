// rpa_validate and rpa_save: linting a flow and saving it to the store.

package ext

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func validateTool(d Deps) extensions.ToolDefinition {
	return extensions.ToolDefinition{
		Name:          ValidateName,
		Label:         ValidateName,
		Annotations:   readOnlyHints(),
		PromptSnippet: "Validate and lint a flow YAML",
		Description:   "Parse and statically lint a flow YAML (or saved id) for sensitive steps lacking verify checks, missing teardown, proxy without usb_only, and blocked app conflicts, and list the {{variables}} a run must be given values for; with dataset, those it has no column for.",
		Parameters: objectSchema(nil, map[string]any{
			"id":      flowProp,
			"yaml":    yamlProp,
			"dataset": datasetProp,
		}),
		Execute: func(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
			return validate(d, args), nil
		},
	}
}

func validate(d Deps, args map[string]any) agent.AgentToolResult {
	f, res, ok := loadFlowArg(d, args)
	if !ok {
		return res
	}
	var cols []string
	dsName := strings.TrimSpace(argString(args, "dataset"))
	if dsName != "" {
		var found bool
		if cols, found = d.DatasetColumns(dsName); !found {
			return fail("not_found", fmt.Sprintf("No dataset %q. Call dataset_list.", dsName))
		}
	}
	stepCols := map[string][]string{}
	for _, st := range append(slices.Clone(f.Steps), f.Teardown...) {
		if c, ok := d.DatasetColumns(st.Dataset); st.Dataset != "" && ok {
			stepCols[st.ID] = c
		}
	}
	vars := f.Vars(stepCols)
	diags := lint.Lint(f, lint.Options{Blocked: d.Blocked()})
	errs := lint.Errors(diags)
	var b strings.Builder
	if len(errs) == 0 {
		fmt.Fprintf(&b, "Valid flow %q (%d steps, %d teardown steps).", f.Name, len(f.Steps), len(f.Teardown))
	} else {
		fmt.Fprintf(&b, "Invalid flow %q: %d error(s), %d warning(s).", f.Name, len(errs), len(diags)-len(errs))
	}
	if len(diags) > 0 {
		b.WriteString("\n")
		b.WriteString(formatDiagnostics(diags))
	}
	if len(vars) > 0 {
		fmt.Fprintf(&b, "\nVariables a run must be given values for: %s.", strings.Join(vars, ", "))
	}
	if dsName != "" {
		var missing []string
		for _, v := range vars {
			if !slices.Contains(cols, v) {
				missing = append(missing, v)
			}
		}
		if len(missing) > 0 {
			fmt.Fprintf(&b, "\nDataset %q has no column for: %s.", dsName, strings.Join(missing, ", "))
		}
	}
	return agent.TextResult(b.String())
}

func saveTool(d Deps) extensions.ToolDefinition {
	return extensions.ToolDefinition{
		Name:             SaveName,
		Label:            SaveName,
		Annotations:      notDestructiveHints(),
		PromptSnippet:    "Save a validated flow YAML",
		PromptGuidelines: []string{"Validate a flow with " + ValidateName + " and review warnings with the person before saving or proposing it"},
		Description:      "Validate and save a flow YAML to ~/.automan/rpa/<id>.yaml. Refuses flows with lint errors.",
		Parameters: objectSchema([]string{"yaml"}, map[string]any{
			"id":   stringProp("Optional id override (lowercase letters, digits, hyphens); defaults to slug of name."),
			"yaml": yamlProp,
		}),
		Execute: func(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
			return save(d, args), nil
		},
	}
}

func save(d Deps, args map[string]any) agent.AgentToolResult {
	st := d.Store()
	if st == nil {
		return fail("invalid_argument", "No flow store is configured.")
	}
	f, err := spec.ParseYAML([]byte(argString(args, "yaml")))
	if err != nil {
		return fail("invalid_argument", err.Error())
	}
	if id := strings.TrimSpace(argString(args, "id")); id != "" {
		f.ID = id
	}
	diags := lint.Lint(f, lint.Options{Blocked: d.Blocked()})
	if errs := lint.Errors(diags); len(errs) > 0 {
		return fail("invalid_argument", "Cannot save flow with lint errors:\n"+formatDiagnostics(errs))
	}
	saved, err := st.Save(f)
	if err != nil {
		return fail("invalid_argument", err.Error())
	}
	msg := fmt.Sprintf("Saved flow %q as %s (%d steps, %d teardown steps).", saved.Name, saved.ID, len(saved.Steps), len(saved.Teardown))
	if len(diags) > 0 {
		msg += "\nWarnings:\n" + formatDiagnostics(diags)
	}
	return agent.TextResult(msg)
}

// loadFlowArg is the flow args gives inline as yaml, or by its saved id.
func loadFlowArg(d Deps, args map[string]any) (spec.Flow, agent.AgentToolResult, bool) {
	if raw := strings.TrimSpace(argString(args, "yaml")); raw != "" {
		f, err := spec.ParseYAML([]byte(raw))
		if err != nil {
			return spec.Flow{}, fail("invalid_argument", err.Error()), false
		}
		return f, agent.AgentToolResult{}, true
	}
	id := strings.TrimSpace(argString(args, "id"))
	if id == "" {
		return spec.Flow{}, fail("invalid_argument", "Provide yaml or id."), false
	}
	st := d.Store()
	if st == nil {
		return spec.Flow{}, fail("not_found", "No flow store is configured."), false
	}
	f, err := st.Get(id)
	if err != nil {
		return spec.Flow{}, fail("not_found", err.Error()), false
	}
	return f, agent.AgentToolResult{}, true
}

func formatDiagnostics(diags []lint.Diagnostic) string {
	var lines []string
	for _, d := range diags {
		loc := ""
		if ref := d.Ref.String(); ref != "" {
			loc = " [" + ref + "]"
		}
		lines = append(lines, fmt.Sprintf("- %s (%s)%s: %s", d.Severity, d.Code, loc, d.Message))
	}
	return strings.Join(lines, "\n")
}
