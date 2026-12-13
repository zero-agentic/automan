// Step lint: ids, kinds, payloads, policies, checks and guards of each step.

package lint

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

func (l *linter) lintSteps(section spec.Section, steps []spec.Step) {
	for i, st := range steps {
		l.lintStep(section, i, st)
	}
}

func (l *linter) lintStep(section spec.Section, i int, st spec.Step) {
	at := spec.At(section).AtStep(i)
	teardown := section == spec.SectionTeardown

	if strings.TrimSpace(st.ID) == "" {
		l.err(CodeStepNoID, at.AtField("id"), "every step needs a non-empty id")
	} else if l.seenIDs[st.ID] {
		l.err(CodeDupStepID, at.AtField("id"), "duplicate step id %q", st.ID)
	} else {
		l.seenIDs[st.ID] = true
	}

	switch st.Kind {
	case spec.KindAction:
		if st.Action == nil || st.Action.Tool != spec.DeviceTool || !slices.ContainsFunc(spec.DeviceArgs, func(k string) bool { return st.Action.Args[k] != nil }) {
			l.err(CodeMissingAction, at.AtField("action"), "action step %q needs action.tool %s and one of %v in its args", st.ID, spec.DeviceTool, spec.DeviceArgs)
		}
	case spec.KindBatch:
		if len(st.Batch) == 0 {
			l.err(CodeMissingBatch, at.AtField("batch"), "batch step %q needs at least one batch op", st.ID)
		}
		if len(st.Batch) > spec.MaxOps {
			l.err(CodeOpBadValue, at.AtField("batch"), "batch step %q has %d ops; phone_batch takes at most %d", st.ID, len(st.Batch), spec.MaxOps)
		}
		for j, op := range st.Batch {
			l.lintOp(op, at.AtOp(j))
			if containsAnyHint(op.App, proxyAppHints) {
				l.mentionsProxy = true
			}
			if op.Tool == "app" && !teardown {
				l.stateful = true
			}
		}
	case spec.KindAgent:
		if st.Agent == nil || strings.TrimSpace(st.Agent.Goal) == "" {
			l.err(CodeMissingGoal, at.AtField("agent.goal"), "agent step %q needs agent.goal", st.ID)
		}
	case spec.KindHandoff:
		if st.Handoff == nil || strings.TrimSpace(st.Handoff.Message) == "" {
			l.err(CodeMissingHandoff, at.AtField("handoff.message"), "handoff step %q needs handoff.message", st.ID)
		}
	default:
		l.err(CodeBadStepKind, at.AtField("kind"), "step %q has unknown kind %q", st.ID, st.Kind)
	}

	if st.OnBatchMismatch != "" && !slices.Contains([]string{spec.MismatchAgentFallback, spec.MismatchFail, spec.MismatchHandoff}, st.OnBatchMismatch) {
		l.err(CodeBadMismatchPolicy, at.AtField("on_batch_mismatch"), "step %q has unknown on_batch_mismatch %q", st.ID, st.OnBatchMismatch)
	}
	if st.OnFailure != "" && !slices.Contains([]string{spec.OnFailureTeardown, spec.OnFailureHandoff, spec.OnFailureContinue}, st.OnFailure) {
		l.err(CodeBadFailurePolicy, at.AtField("on_failure"), "step %q has unknown on_failure %q", st.ID, st.OnFailure)
	}
	if st.Retries < 0 || st.Retries > 5 {
		l.err(CodeBadRetries, at.AtField("retries"), "step %q retries must be between 0 and 5", st.ID)
	}

	for k, c := range st.Precheck {
		l.lintCheck(c, at, fmt.Sprintf("precheck[%d].", k))
	}
	for k, c := range st.Verify {
		l.lintCheck(c, at.AtCheck(k), "")
	}

	l.lintStepGuards(st, at)

	if !teardown {
		if st.Sensitive && len(st.Verify) == 0 {
			l.warn(CodeSensitiveNoVerify, at.AtField("verify"), "sensitive step %q has no verify checks; add deterministic assertions to confirm completion", st.ID)
		}
		if st.Sensitive || (st.Agent != nil && containsAnyHint(st.Agent.Goal, statefulActionHints)) {
			l.stateful = true
		}
	}
}

func (l *linter) lintStepGuards(st spec.Step, at spec.Ref) {
	ref := at.AtField("guards.apps")
	merged := l.flow.Guards.Merge(st.Guards)
	if len(l.flow.Guards.Apps) > 0 && len(st.Guards.Apps) > 0 && len(merged.Apps) == 1 && merged.Apps[0] == "__disjoint_stage_apps__" {
		l.err(CodeDisjointApps, ref, "step %q apps (%s) are disjoint from flow guards.apps (%s)",
			st.ID, strings.Join(st.Guards.Apps, ", "), strings.Join(l.flow.Guards.Apps, ", "))
	}
	for _, app := range st.Guards.Apps {
		if containsAnyHint(app, proxyAppHints) {
			l.mentionsProxy = true
		}
		if l.opts.Blocked != nil && l.opts.Blocked(screen.App{ID: app, Name: app}) {
			l.warn(CodeBlockedAppConflict, ref, "step %q allows app %q which is currently blocked by global policy", st.ID, app)
		}
	}
}
