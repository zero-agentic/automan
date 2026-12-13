// rpa_promote_step: turning a verified agent step into a deterministic batch.

package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
)

func promoteStepTool(d Deps) extensions.ToolDefinition {
	return extensions.ToolDefinition{
		Name:          PromoteStepName,
		Label:         PromoteStepName,
		Annotations:   notDestructiveHints(),
		PromptSnippet: "Promote an agent step to deterministic batch",
		Description:   "Convert a verified agent step in a saved flow into a deterministic batch step (phone_batch ops) to speed up and stabilize batch runs while preserving guards, verify checks, and tiered on_batch_mismatch.",
		Parameters: objectSchema([]string{"id", "step_id", "batch"}, map[string]any{
			"id":      flowProp,
			"step_id": stringProp("The id of the step in steps or teardown to promote."),
			"batch": map[string]any{
				"type":        "array",
				"description": "Deterministic phone_batch operations, each a tool (" + strings.Join(spec.Tools(), ", ") + ") with the fields that op needs, and at most one condition (if_shown, if_not_shown, if_on, if_off). The flow must pass " + ValidateName + ".",
				"items":       map[string]any{"type": "object"},
			},
			"on_batch_mismatch": map[string]any{
				"type":        "string",
				"enum":        []any{spec.MismatchAgentFallback, spec.MismatchFail, spec.MismatchHandoff},
				"description": "Optional override; omitted uses tiered default (fail for sensitive steps, agent_fallback otherwise).",
			},
		}),
		Execute: func(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
			return promoteStep(d, args), nil
		},
	}
}

func promoteStep(d Deps, args map[string]any) agent.AgentToolResult {
	st := d.Store()
	if st == nil {
		return fail("invalid_argument", "No flow store is configured.")
	}
	id := strings.TrimSpace(argString(args, "id"))
	stepID := strings.TrimSpace(argString(args, "step_id"))
	f, err := st.Get(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fail("not_found", fmt.Sprintf("No flow %q.", id))
		}
		return fail("invalid_argument", err.Error())
	}

	rawBatch, err := json.Marshal(args["batch"])
	if err != nil {
		return fail("invalid_argument", "batch: "+err.Error())
	}
	var ops []spec.Op
	if err := json.Unmarshal(rawBatch, &ops); err != nil || len(ops) == 0 {
		return fail("invalid_argument", "batch must be a non-empty list of phone_batch operations.")
	}

	at, _, ok := findStep(f, stepID)
	if !ok {
		return fail("not_found", fmt.Sprintf("No step %q in flow %q.", stepID, id))
	}
	mismatch := strings.TrimSpace(argString(args, "on_batch_mismatch"))
	// The agent goal stays: agent_fallback runs it when the batch misses.
	f = edit.UpdateStep(f, at, func(st *spec.Step) {
		st.Kind = spec.KindBatch
		st.Batch = nil
		if mismatch != "" {
			st.OnBatchMismatch = mismatch
		}
	})
	for j := range ops {
		f, _ = edit.Drop(f, edit.Item{Kind: edit.ItemOp, Op: &ops[j]},
			edit.Target{Kind: edit.TargetOps, Section: at.Section, Step: at.Step, Index: j})
	}

	if errs := lint.Errors(lint.Lint(f, lint.Options{Blocked: d.Blocked()})); len(errs) > 0 {
		return fail("invalid_argument", "Promoted flow failed lint:\n"+formatDiagnostics(errs))
	}
	saved, err := st.Save(f)
	if err != nil {
		return fail("invalid_argument", err.Error())
	}
	_, promoted, _ := findStep(saved, stepID)
	return agent.TextResult(fmt.Sprintf("Promoted step %q in flow %q to deterministic batch (%d ops, on_batch_mismatch=%s).",
		stepID, saved.ID, len(ops), promoted.EffectiveBatchMismatch()))
}

// findStep is the main or teardown step of f with id, and its ref.
func findStep(f spec.Flow, id string) (spec.Ref, spec.Step, bool) {
	for _, sec := range []spec.Section{spec.SectionSteps, spec.SectionTeardown} {
		l := f.Steps
		if sec == spec.SectionTeardown {
			l = f.Teardown
		}
		for i, st := range l {
			if st.ID == id {
				return spec.At(sec).AtStep(i), st, true
			}
		}
	}
	return spec.Ref{}, spec.Step{}, false
}
