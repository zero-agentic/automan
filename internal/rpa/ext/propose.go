// rpa_propose: proposing a flow run on phones as a batch task card.

package ext

import (
	"context"
	"maps"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// Proposal is a flow run rpa_propose asks the conversation to propose.
type Proposal struct {
	Mode   policy.Mode
	FlowID string     // the saved flow, or the id Flow saves as
	Flow   *spec.Flow // the inline flow, or nil for FlowID's
	Trial  bool
	// Args are the call's arguments, of which the conversation reads the
	// batch task's (ProposeParams).
	Args map[string]any
}

func proposeTool(d Deps, api *extensions.API) extensions.ToolDefinition {
	params := map[string]any{
		"title":   stringProp("Optional job title override."),
		"flow_id": flowProp,
		"yaml":    yamlProp,
		"trial":   map[string]any{"type": "boolean", "description": "Run one row first before continuing (defaults to true)."},
	}
	maps.Copy(params, d.ProposeParams())
	return extensions.ToolDefinition{
		Name:             ProposeName,
		Label:            ProposeName,
		Annotations:      notDestructiveHints(),
		PromptSnippet:    "Propose an RPA flow run on phones",
		PromptGuidelines: []string{"A proposed flow runs only when the person starts it from its card; prefer trial: true on first run"},
		Description:      "Propose an RPA flow run on one or more phones (each phone or per dataset row), using either a saved flow id or inline YAML. Defaults to trial: true when omitted.",
		Parameters:       objectSchema(nil, params),
		Execute: func(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
			return propose(d, api, args), nil
		},
	}
}

func propose(d Deps, api *extensions.API, args map[string]any) agent.AgentToolResult {
	mode, res, ok := d.Mode(argString(args, "mode"))
	if !ok {
		return res
	}
	flowID := argString(args, "flow_id")
	rawYAML := argString(args, "yaml")
	if flowID == "" && rawYAML == "" {
		return fail("invalid_argument", "Provide flow_id or yaml.")
	}
	var inline *spec.Flow
	if rawYAML != "" {
		parsed, err := spec.ParseYAML([]byte(rawYAML))
		if err != nil {
			return fail("invalid_argument", err.Error())
		}
		if flowID != "" {
			parsed.ID = flowID
		}
		inline = &parsed
	}
	// Default trial to true for safety unless explicitly set to false.
	trial := true
	if v, present := args["trial"]; present {
		trial, _ = v.(bool)
	}
	return d.Propose(api, Proposal{Mode: mode, FlowID: flowID, Flow: inline, Trial: trial, Args: args})
}
