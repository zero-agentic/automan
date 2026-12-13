// rpa_inspect_run: reading a batch task's flow reports or a conversation's trace.

package ext

import (
	"context"
	"fmt"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/rpa/engine"
)

// Run is a batch task as rpa_inspect_run reads it.
type Run struct {
	ID          string
	Heading     string
	State       string
	Rows        int
	Quarantined map[string]string // the reason, by phone
	Subs        []Row
}

// Row is one attempt at one of a Run's rows.
type Row struct {
	Row     int
	Attempt int
	Device  string
	State   string
	Summary string
	Result  *engine.Result // nil unless the row ran a flow
}

// Transcript is a phone conversation as rpa_inspect_run reads it.
type Transcript struct {
	ID      string
	Device  string
	End     string // empty while it runs
	TaskID  string
	Summary string
	// Steps are the steps the gateway recorded for TaskID; Log is the
	// conversation's own log, read when the gateway has none.
	Steps []TraceStep
	Log   []LogStep
}

// TraceStep is one step the gateway recorded.
type TraceStep struct {
	Index   int
	Tool    string
	Status  string
	StageID string
	Text    string
	Args    string
}

// LogStep is one step of a conversation's log.
type LogStep struct {
	Tool   string
	Status string
	Note   string
}

func inspectRunTool(d Deps) extensions.ToolDefinition {
	return extensions.ToolDefinition{
		Name:          InspectRunName,
		Label:         InspectRunName,
		Annotations:   readOnlyHints(),
		PromptSnippet: "Inspect flow step reports, phone traces, and quarantined phones",
		Description:   "Inspect an RPA job's per-row step reports, verification checks, teardown status, and quarantined phones, OR inspect a single-device phone conversation's recorded gateway steps so you can diagnose failures or distill a working run into a deterministic flow YAML.",
		Parameters: objectSchema(nil, map[string]any{
			"job":          stringProp("The batch task's id."),
			"row":          map[string]any{"type": "integer", "minimum": 1, "description": "Optional row number (1-based) to inspect in full detail."},
			"conversation": stringProp("A phone conversation's id to inspect its recorded gateway steps for distillation into a flow."),
		}),
		Execute: func(ctx context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
			return inspectRun(ctx, d, args), nil
		},
	}
}

func inspectRun(ctx context.Context, d Deps, args map[string]any) agent.AgentToolResult {
	if convID := strings.TrimSpace(argString(args, "conversation")); convID != "" {
		return inspectTranscript(ctx, d, convID)
	}
	id := strings.TrimSpace(argString(args, "job"))
	if id == "" {
		return fail("invalid_argument", "Provide job or conversation.")
	}
	j, ok := d.Run(id)
	if !ok {
		return fail("not_found", fmt.Sprintf("No batch task %q.", id))
	}
	wantRow := argInt(args, "row", 0)
	var b strings.Builder
	fmt.Fprintf(&b, "Job %s %q: state=%s, rows=%d\n", j.ID, j.Heading, j.State, j.Rows)
	if len(j.Quarantined) > 0 {
		b.WriteString("Quarantined phones:\n")
		for dev, why := range j.Quarantined {
			fmt.Fprintf(&b, "- %s: %s\n", dev, why)
		}
	}
	matched := 0
	for _, sub := range j.Subs {
		if wantRow > 0 && sub.Row != wantRow {
			continue
		}
		matched++
		fmt.Fprintf(&b, "\nRow %d (attempt %d, phone %s, state=%s): %s\n", sub.Row, sub.Attempt, sub.Device, sub.State, sub.Summary)
		res := sub.Result
		if res == nil {
			continue
		}
		fmt.Fprintf(&b, "  outcome=%s main=%s error_class=%s teardown_ran=%v teardown_passed=%v\n",
			res.Outcome, res.MainOutcome, res.ErrorClass, res.TeardownRan, res.TeardownPassed)
		if res.QuarantineReason != "" {
			fmt.Fprintf(&b, "  quarantine_reason: %s\n", res.QuarantineReason)
		}
		for _, c := range res.PreflightChecks {
			fmt.Fprintf(&b, "  preflight [%s] pass=%v: %s\n", c.Check.Kind, c.Passed, c.Detail)
		}
		for _, st := range res.Steps {
			fb := ""
			if st.Fallback {
				fb = " (agent_fallback)"
			}
			fmt.Fprintf(&b, "  step %s (%s): %s attempts=%d%s", st.ID, st.Kind, st.Status, st.Attempts, fb)
			if st.Detail != "" {
				fmt.Fprintf(&b, " — %s", st.Detail)
			}
			b.WriteByte('\n')
			for _, c := range st.Checks {
				if !c.Passed || wantRow > 0 {
					ev := ""
					if c.Evidence != "" {
						ev = " (" + c.Evidence + ")"
					}
					fmt.Fprintf(&b, "    check [%s] pass=%v: %s%s\n", c.Check.Kind, c.Passed, c.Detail, ev)
				}
			}
		}
		for _, st := range res.TeardownSteps {
			fmt.Fprintf(&b, "  teardown %s (%s): %s", st.ID, st.Kind, st.Status)
			if st.Detail != "" {
				fmt.Fprintf(&b, " — %s", st.Detail)
			}
			b.WriteByte('\n')
		}
	}
	if wantRow > 0 && matched == 0 {
		return fail("not_found", fmt.Sprintf("Row %d not found in job %s.", wantRow, id))
	}
	return agent.TextResult(strings.TrimSpace(b.String()))
}

func inspectTranscript(ctx context.Context, d Deps, convID string) agent.AgentToolResult {
	st, ok := d.Transcript(ctx, convID)
	if !ok {
		return fail("not_found", fmt.Sprintf("No conversation %q.", convID))
	}
	state := st.End
	if state == "" {
		state = "running"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Conversation %s (phone=%s, state=%s", st.ID, st.Device, state)
	if st.TaskID != "" {
		fmt.Fprintf(&b, ", task=%s", st.TaskID)
	}
	b.WriteString(")\n")
	if st.Summary != "" {
		fmt.Fprintf(&b, "Summary: %s\n", oneLine(st.Summary))
	}
	if len(st.Steps) > 0 {
		fmt.Fprintf(&b, "Gateway steps (%d):\n", len(st.Steps))
		for _, step := range st.Steps {
			stage := ""
			if step.StageID != "" {
				stage = " [stage=" + step.StageID + "]"
			}
			line := fmt.Sprintf("  #%d %s (%s)%s: %s", step.Index, step.Tool, step.Status, stage, oneLine(step.Text))
			if step.Args != "" {
				line += " args=" + cut(oneLine(step.Args), 160)
			}
			b.WriteString(line + "\n")
		}
		return agent.TextResult(strings.TrimSpace(b.String()))
	}
	if len(st.Log) > 0 {
		fmt.Fprintf(&b, "Log steps (%d):\n", len(st.Log))
		for i, step := range st.Log {
			fmt.Fprintf(&b, "  #%d %s (%s): %s\n", i+1, step.Tool, step.Status, oneLine(step.Note))
		}
	}
	return agent.TextResult(strings.TrimSpace(b.String()))
}
