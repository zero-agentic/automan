// The RPA tools' dependencies on a stretch, and the rpa extension's mode sentence.

package operator

import (
	"context"
	"fmt"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/ext"
	"github.com/zero-agentic/automan/internal/rpa/store"
	"github.com/zero-agentic/automan/internal/screen"
)

func rpaModeSentence(m policy.Mode) string {
	switch m {
	case policy.ModeReadOnly:
		return "Flows are only read and validated, never saved or proposed."
	case policy.ModeRules:
		return "Saving or promoting a flow asks the person first; proposed flow runs start only when the person confirms their card."
	}
	return "Proposed flow runs start only when the person confirms their card."
}

// rpaDeps gives the RPA tools what they read and start through s.
type rpaDeps struct{ s *stretch }

var _ ext.Deps = rpaDeps{}

func (d rpaDeps) Store() *store.Store { return d.s.ru.r.opt.RPA }

func (d rpaDeps) Blocked() func(screen.App) bool { return d.s.ru.r.opt.Blocked }

func (d rpaDeps) DatasetColumns(nameOrID string) ([]string, bool) {
	r := d.s.ru.r
	info, found := r.tableNamed(nameOrID)
	if !found {
		return nil, false
	}
	var cols []string
	if tbl, err := r.opt.Datasets.Get(info.ID); err == nil {
		for _, col := range tbl.Columns {
			cols = append(cols, col.Name)
		}
	}
	return cols, true
}

func (d rpaDeps) Run(jobID string) (ext.Run, bool) {
	j, ok := d.s.ru.r.Job(jobID)
	if !ok {
		return ext.Run{}, false
	}
	out := ext.Run{ID: j.ID, Heading: j.Spec.Heading(), State: string(j.State), Rows: len(j.Rows), Quarantined: j.Quarantined}
	for _, sub := range j.Subs {
		out.Subs = append(out.Subs, ext.Row{Row: sub.Row, Attempt: sub.Attempt, Device: sub.Device, State: string(sub.State),
			Summary: sub.Summary, Result: sub.Flow})
	}
	return out, true
}

func (d rpaDeps) Transcript(ctx context.Context, convID string) (ext.Transcript, bool) {
	st, ok := d.s.ru.r.Conversation(convID)
	if !ok {
		return ext.Transcript{}, false
	}
	out := ext.Transcript{ID: st.ID, Device: st.Device, End: string(st.End), TaskID: st.TaskID, Summary: st.Summary}
	type taskReader interface {
		Task(context.Context, string) (gateway.TaskView, bool, error)
	}
	if st.TaskID != "" {
		if tr, ok := d.s.ru.r.opt.Phones.(taskReader); ok {
			if tv, found, err := tr.Task(ctx, st.TaskID); err == nil && found {
				for _, step := range tv.Steps {
					out.Steps = append(out.Steps, ext.TraceStep{Index: step.Index, Tool: step.Tool, Status: step.Status,
						StageID: step.StageID, Text: step.Text, Args: step.Args})
				}
			}
		}
	}
	for _, step := range st.Log {
		out.Log = append(out.Log, ext.LogStep{Tool: step.Tool, Status: step.Status, Note: step.Note})
	}
	return out, true
}

func (d rpaDeps) Mode(arg string) (policy.Mode, agent.AgentToolResult, bool) {
	return d.s.taskMode(arg)
}

func (d rpaDeps) ProposeParams() map[string]any {
	return map[string]any{
		"phones":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Target phone ids or names."},
		"group":        stringProp("Target group id or name."),
		"selection":    map[string]any{"type": "boolean", "description": "Use the person's selected phones, else shown group, else idle phones."},
		"split":        map[string]any{"type": "string", "enum": []any{string(DistEach), string(DistRows)}, "description": "each or rows."},
		"dataset":      datasetProp,
		"assign":       map[string]any{"type": "string", "enum": []any{string(AssignQueue), string(AssignRoundRobin), string(AssignColumn)}},
		"phone_column": stringProp("Column naming each row's phone for assign: column."),
		"concurrency":  map[string]any{"type": "integer", "minimum": 1},
		"retry":        map[string]any{"type": "integer", "minimum": 0, "maximum": MaxRetry},
		"mode":         modeProp,
	}
}

func (d rpaDeps) Propose(api *extensions.API, p ext.Proposal) agent.AgentToolResult {
	s, r, args := d.s, d.s.ru.r, p.Args
	target, res, ok := s.jobTarget(args)
	if !ok {
		return res
	}
	run := FlowRun{
		Title:       strings.TrimSpace(argString(args, "title")),
		Target:      target,
		Assign:      Assign(argString(args, "assign")),
		PhoneColumn: argString(args, "phone_column"),
		Concurrency: argInt(args, "concurrency", 0),
		Retry:       argInt(args, "retry", 0),
		Trial:       p.Trial,
		Mode:        p.Mode,
	}
	if name := argString(args, "dataset"); name != "" {
		in, found := r.tableNamed(name)
		if !found {
			return fail("not_found", fmt.Sprintf("No dataset %q. Call dataset_list.", name))
		}
		run.Dataset = in.ID
	}
	switch split := argString(args, "split"); {
	case split == "" && run.Dataset != "", split == string(DistRows):
		run.Dist = DistRows
	case split == "", split == string(DistEach):
		run.Dist = DistEach
	default:
		return fail("invalid_argument", "split is each or rows.")
	}
	if run.Dist == DistRows && run.Assign == "" {
		run.Assign = AssignQueue
	}
	if p.Flow != nil {
		run.Flow = *p.Flow
	} else {
		saved, err := r.savedFlow(p.FlowID)
		if err != nil {
			return fail("invalid_argument", strings.TrimPrefix(err.Error(), "harness: ")+".")
		}
		run.Flow = saved
	}
	spec := FlowSpec(run)

	id, err := r.startJob(s.taskConfig(), spec, true)
	if err != nil {
		return fail("invalid_argument", strings.TrimPrefix(err.Error(), "harness: ")+".")
	}
	api.AppendEntry(entryJobProposed, proposedRecord{ID: id})
	snap, _ := r.Job(id)
	stepsN, tearN := 0, 0
	if snap.Spec.Flow != nil {
		stepsN, tearN = len(snap.Spec.Flow.Steps), len(snap.Spec.Flow.Teardown)
	}
	out := agent.TextResult(fmt.Sprintf(jobProposedText+"%s %q (flow: %d steps, %d teardown; %d rows on %d phones; trial=%v; mode=%s). "+
		"It waits for the person to start it from its card; you cannot start it. Follow it with job_wait.",
		id, cut(oneLine(snap.Spec.Heading()), 80), stepsN, tearN, len(snap.Rows), len(snap.Spec.Target.Phones), snap.Spec.Trial, p.Mode.Name()))
	out.Details = JobCard{Job: id}
	return out
}
