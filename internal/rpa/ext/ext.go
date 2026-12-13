// Package ext gives the assistant tools to author, lint, save, propose,
// diagnose, and promote RPA flows stored under ~/.automan/rpa/<id>.yaml
// (Decision W1).
package ext

import (
	"context"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/store"
	"github.com/zero-agentic/automan/internal/screen"
)

// The names of the tools New registers.
const (
	ListName        = "rpa_list"
	GetName         = "rpa_get"
	ValidateName    = "rpa_validate"
	SaveName        = "rpa_save"
	ProposeName     = "rpa_propose"
	InspectRunName  = "rpa_inspect_run"
	PromoteStepName = "rpa_promote_step"
)

// ToolNames are the tools New registers.
var ToolNames = []string{ListName, GetName, ValidateName, SaveName, ProposeName, InspectRunName, PromoteStepName}

// Deps is what the RPA tools need from the conversation that loads them.
type Deps interface {
	// Store is the flow store, or nil when none is configured.
	Store() *store.Store
	// Blocked reports whether global policy blocks an app; nil when unknown.
	Blocked() func(screen.App) bool
	// DatasetColumns returns the column names of the dataset nameOrID names,
	// and whether there is one.
	DatasetColumns(nameOrID string) ([]string, bool)
	// Run returns the batch task jobID.
	Run(jobID string) (Run, bool)
	// Transcript returns the conversation convID.
	Transcript(ctx context.Context, convID string) (Transcript, bool)
	// Mode is the mode a proposed run starts in: the conversation's own, or
	// the stricter one arg names; otherwise the refusal to answer with.
	Mode(arg string) (policy.Mode, agent.AgentToolResult, bool)
	// ProposeParams are rpa_propose's parameters for the batch task: its
	// phones, split, dataset, assignment, limits, and mode.
	ProposeParams() map[string]any
	// Propose proposes the batch task p and returns rpa_propose's answer.
	Propose(api *extensions.API, p Proposal) agent.AgentToolResult
}

// New returns the extension that registers the RPA tools on deps.
func New(deps Deps) extensions.Extension {
	return func(api *extensions.API) {
		defs := []extensions.ToolDefinition{
			listTool(deps), getTool(deps), validateTool(deps), saveTool(deps),
			proposeTool(deps, api), inspectRunTool(deps), promoteStepTool(deps),
		}
		for _, d := range defs {
			d.ExecutionMode = agent.Sequential
			api.RegisterTool(d)
		}
	}
}
