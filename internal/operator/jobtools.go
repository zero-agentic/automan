package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/tools"
	"github.com/zero-agentic/automan/internal/policy"
)

// The jobs extension's tools: batch tasks, one instruction over several
// phones or a dataset's rows. The assistant only proposes one (job_propose),
// and the person starts it from its card, authorizing what it installs or
// clears; it then follows, pauses, stops and writes back the batch tasks it
// proposed. None runs in a looser mode than the conversation's own.

// jobProposedText starts job_propose's result, which names the batch task
// (startedCardOf).
const jobProposedText = "Proposed batch task "

// entryJobProposed is the custom entry the extension appends for each batch
// task it proposes, which job_status lists.
const entryJobProposed = "job_proposed"

// proposedRecord is the data of that entry.
type proposedRecord struct {
	ID string `json:"id"`
}

// JobCard is the details of job_propose's result: the batch task the
// conversation shows as a card, with Start, Edit and Discard.
type JobCard struct {
	Job string `json:"job"`
}

func (s *stretch) jobsExtension(api *extensions.API) {
	ro, notDestructive, destructive := readOnlyHints(), notDestructiveHints(), destructiveHints()
	jobProp := stringProp("The batch task's id.")
	defs := []extensions.ToolDefinition{
		{Name: jobProposeName, Label: "job_propose", Annotations: notDestructive, PromptSnippet: "Propose a batch task over several phones",
			PromptGuidelines: []string{"A batch task you propose runs only when the person starts it from its card; tell them what it will do and end your turn"},
			Description: "Propose a batch task: an instruction run on several phones, once on each phone or once for each row of a dataset, with fields each row brings back. " +
				"It waits for the person to start it from its card in the conversation, and to authorize what it installs or clears; you cannot start it. Returns its id.",
			Parameters: objectSchema([]string{"instruction"}, map[string]any{
				"title":       stringProp("A short title."),
				"instruction": stringProp("What to do on each phone; {{Column}} puts in a cell of the row."),
				"phones":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The phones, by id or name."},
				"group":       stringProp("A group of phones, by id or name, in place of phones."),
				"selection": map[string]any{"type": "boolean",
					"description": "In place of phones: the phones the person selected, else the group the wall shows, else the idle phones."},
				"split": map[string]any{"type": "string", "enum": []any{string(DistEach), string(DistRows)},
					"description": "each: once on every phone; rows: once for each row of dataset, on the phone free first. rows with a dataset, each without, when left out."},
				"dataset": datasetProp,
				"outputs": map[string]any{"type": "array", "items": objectSchema([]string{"name"}, map[string]any{
					"name": stringProp("The field's name."),
					"type": map[string]any{"type": "string", "enum": []any{string(FieldText), string(FieldNumber), string(FieldBool), string(FieldImage)}, "description": "text when left out."},
				}), "description": "The fields each row brings back."},
				"assign": map[string]any{"type": "string", "enum": []any{string(AssignQueue), string(AssignRoundRobin), string(AssignColumn)},
					"description": "How rows go to phones: queue (a free phone takes the next), round_robin, or column (the phone phone_column names)."},
				"phone_column": stringProp("For assign column: the column that names each row's phone."),
				"concurrency":  map[string]any{"type": "integer", "minimum": 1, "description": "How many phones work at once; all of them when left out."},
				"trial":        map[string]any{"type": "boolean", "description": "Run one row first; the rest wait until the person or job_continue goes on."},
				"retry": map[string]any{"type": "integer", "minimum": 0, "maximum": MaxRetry,
					"description": fmt.Sprintf("How many more times a row whose phone or model failed runs again, 0 to %d.", MaxRetry)},
				"apps":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The ids of the only apps the rows work in."},
				"install":         stringProp("The path of an .apk to install on each phone before its first row."),
				"clear_after_row": map[string]any{"type": "boolean", "description": "Clear the installed app's data after each row. Needs install."},
				"mode":            modeProp,
			}),
			Execute: func(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
				return s.jobPropose(api, args, ec.Cwd()), nil
			}},
		{Name: jobStatusName, Label: "job_status", Annotations: ro, PromptSnippet: "See where a batch task stands",
			Description: fmt.Sprintf("Where a batch task stands: its state, the rows done and not done, its cost, what waits for the person, "+
				"and once it ended each row's values and summary. Without job, the last %d batch tasks you proposed.", maxListed),
			Parameters: objectSchema(nil, map[string]any{"job": jobProp}),
			Execute:    s.jobStatus},
		{Name: jobWaitName, Label: "job_wait", Annotations: ro, PromptSnippet: "Wait for a batch task to end or need the person",
			Description: "Wait until the batch task ends or a row needs the person, the person sends a message, or the time passes. Returns where it stands.",
			Parameters:  objectSchema([]string{"job"}, map[string]any{"job": jobProp, "timeout_s": waitProp}),
			Execute:     s.jobWait},
		{Name: jobControlName, Label: "job_control", Annotations: notDestructive, PromptSnippet: "Pause or resume a batch task",
			Description: "Pause a batch task (rows that run finish, no new row starts) or resume a paused one.",
			Parameters: objectSchema([]string{"job", "action"}, map[string]any{"job": jobProp,
				"action": map[string]any{"type": "string", "enum": []any{"pause", "resume"}}}),
			Execute: s.jobControl},
		{Name: jobStopName, Label: "job_stop", Annotations: destructive, PromptSnippet: "Stop a batch task",
			Description: "Stop a batch task: the rows that run stop, and the rows not done never run. A proposed one is taken back.",
			Parameters:  objectSchema([]string{"job"}, map[string]any{"job": jobProp}),
			Execute:     s.jobStop},
		{Name: jobContinueName, Label: "job_continue", Annotations: destructive, PromptSnippet: "Run the rest of a trial batch task",
			Description: "End a batch task's trial: its other rows run.",
			Parameters:  objectSchema([]string{"job"}, map[string]any{"job": jobProp}),
			Execute:     s.jobContinue},
		{Name: jobWriteBackName, Label: "job_write_back", Annotations: notDestructive, PromptSnippet: "Write a batch task's values into its dataset",
			Description: "Write the values an ended batch task's rows brought back into the dataset it ran over, a column for each field. The person can undo it on the Datasets page.",
			Parameters: objectSchema([]string{"job"}, map[string]any{"job": jobProp,
				"fields":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these fields; all of them when left out."},
				"replace": map[string]any{"type": "boolean", "description": "Overwrite columns of the fields' names that the batch task did not write."},
			}),
			Execute: s.jobWriteBack},
	}
	for _, d := range defs {
		d.ExecutionMode = agent.Sequential
		api.RegisterTool(d)
	}
}

// jobsModeSentence is what the job tools may do in mode m.
func jobsModeSentence(m policy.Mode) string {
	switch m {
	case policy.ModeReadOnly:
		return "Batch tasks are only looked at, never proposed or changed."
	case policy.ModeRules, policy.ModeAuto:
		return "Stopping a batch task, or running the rest of its trial, asks the person first. A batch task you propose runs in this mode or a stricter one."
	}
	return "A batch task you propose runs in this mode or a stricter one."
}

func (s *stretch) jobPropose(api *extensions.API, args map[string]any, cwd string) agent.AgentToolResult {
	ru := s.ru
	r := ru.r
	mode, res, ok := s.taskMode(argString(args, "mode"))
	if !ok {
		return res
	}
	spec := JobSpec{Title: strings.TrimSpace(argString(args, "title")), Instructions: []Instruction{{Text: strings.TrimSpace(argString(args, "instruction"))}},
		Assign: Assign(argString(args, "assign")), PhoneColumn: argString(args, "phone_column"), Concurrency: argInt(args, "concurrency", 0),
		Retry: argInt(args, "retry", 0), Apps: argStrings(args, "apps"), Mode: mode}
	spec.Trial, _ = args["trial"].(bool)
	spec.ClearAfterRow, _ = args["clear_after_row"].(bool)
	if path := argString(args, "install"); path != "" {
		abs, err := tools.ResolveToCwd(path, cwd)
		if err != nil {
			return fail("invalid_argument", "install: "+err.Error()+".")
		}
		in, err := ReadInstall(abs)
		if err != nil {
			return fail("invalid_argument", "install: "+strings.TrimPrefix(err.Error(), "harness: ")+".")
		}
		spec.Install = &in
	}
	target, res, ok := s.jobTarget(args)
	if !ok {
		return res
	}
	spec.Target = target
	if name := argString(args, "dataset"); name != "" {
		in, ok := r.tableNamed(name)
		if !ok {
			return fail("not_found", fmt.Sprintf("No dataset %q. Call dataset_list.", name))
		}
		spec.Source = Source{Kind: SourceDataset, Dataset: in.ID}
	}
	switch split := argString(args, "split"); {
	case split == "" && spec.Source.Kind == SourceDataset, split == string(DistRows):
		spec.Dist = DistRows
	case split == "", split == string(DistEach):
		spec.Dist = DistEach
	default:
		return fail("invalid_argument", "split is each or rows.")
	}
	list, _ := args["outputs"].([]any)
	for _, v := range list {
		m, _ := v.(map[string]any)
		f := OutputField{Name: strings.TrimSpace(argString(m, "name")), Type: FieldType(argString(m, "type"))}
		if f.Type == "" {
			f.Type = FieldText
		}
		spec.Outputs = append(spec.Outputs, f)
	}
	if spec.Dist == DistRows && spec.Assign == "" {
		spec.Assign = AssignQueue
	}
	id, err := r.startJob(s.taskConfig(), spec, true)
	if err != nil {
		return fail("invalid_argument", strings.TrimPrefix(err.Error(), "harness: ")+".")
	}
	api.AppendEntry(entryJobProposed, proposedRecord{ID: id})
	snap, _ := r.Job(id)
	res = agent.TextResult(fmt.Sprintf(jobProposedText+"%s %q: %d rows on %d phones, in the permission mode %s. "+
		"It waits for the person to start it from its card; you cannot start it. Follow it with job_wait.",
		id, cut(oneLine(spec.Heading()), 80), len(snap.Rows), len(snap.Spec.Target.Phones), mode.Name()))
	res.Details = JobCard{Job: id}
	return res
}

// jobTarget is the phones job_propose names: phones, a group, or the
// person's selection.
func (s *stretch) jobTarget(args map[string]any) (Target, agent.AgentToolResult, bool) {
	r := s.ru.r
	phones, group := argStrings(args, "phones"), argString(args, "group")
	sel, _ := args["selection"].(bool)
	given := 0
	for _, b := range []bool{len(phones) > 0, group != "", sel} {
		if b {
			given++
		}
	}
	if given != 1 {
		return Target{}, fail("invalid_argument", "Give one of phones, group and selection."), false
	}
	switch {
	case sel:
		c := s.ru.selection()
		var ids []string
		for _, p := range c.Phones {
			ids = append(ids, p.ID)
		}
		g := ""
		if c.Group != nil {
			g = c.Group.ID
		}
		return r.TargetOf(ids, g), agent.AgentToolResult{}, true
	case group != "":
		if r.opt.Phones != nil {
			for _, g := range r.opt.Phones.Groups() {
				if g.ID == group || g.Name == group {
					return Target{Group: g.ID}, agent.AgentToolResult{}, true
				}
			}
		}
		return Target{}, fail("not_found", fmt.Sprintf("No group %q. Call phones_list.", group)), false
	}
	ids, names := r.phones()
	var out []string
	for _, p := range phones {
		d := phoneNamed(strings.TrimSpace(p), ids, names)
		if d == "" {
			return Target{}, fail("not_found", fmt.Sprintf("No phone %q. Call phones_list.", p)), false
		}
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return Target{Phones: out}, agent.AgentToolResult{}, true
}

// jobOf is the batch task args names.
func (r *Runner) jobOf(args map[string]any) (*jobRun, agent.AgentToolResult, bool) {
	id := argString(args, "job")
	jr := r.findJob(id)
	if jr == nil {
		return nil, fail("not_found", fmt.Sprintf("No batch task %q. Call job_status.", id)), false
	}
	return jr, agent.AgentToolResult{}, true
}

func (s *stretch) jobStatus(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	if argString(args, "job") != "" {
		jr, res, ok := r.jobOf(args)
		if !ok {
			return res, nil
		}
		return agent.TextResult(lookText([]waitItem{jr.lookAt(waitShare(1), true)}, false, false)), nil
	}
	ids, err := proposed(ec)
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	var lines []string
	for _, id := range ids {
		if jr := r.findJob(id); jr != nil {
			lines = append(lines, jr.lookAt(0, false).head)
		}
		if len(lines) == maxListed {
			break
		}
	}
	if len(lines) == 0 {
		return agent.TextResult("You proposed no batch task in this conversation."), nil
	}
	return agent.TextResult("Your batch tasks, newest first:\n" + strings.Join(lines, "\n")), nil
}

func (s *stretch) jobWait(ctx context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	jr, res, ok := s.ru.r.jobOf(args)
	if !ok {
		return res, nil
	}
	return s.await(ctx, args, func() ([]waitItem, bool) { return []waitItem{jr.lookAt(waitShare(1), true)}, true })
}

func (s *stretch) jobControl(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	jr, res, ok := r.jobOf(args)
	if !ok {
		return res, nil
	}
	var err error
	switch action := argString(args, "action"); action {
	case "pause":
		err = r.PauseJob(argString(args, "job"))
	case "resume":
		err = r.ResumeJob(argString(args, "job"))
	default:
		return fail("invalid_argument", "action is pause or resume."), nil
	}
	if err != nil {
		return jobFailed(jr, err), nil
	}
	return agent.TextResult(jr.lookAt(0, false).head), nil
}

func (s *stretch) jobStop(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	jr, res, ok := r.jobOf(args)
	if !ok {
		return res, nil
	}
	r.StopJob(argString(args, "job"))
	return agent.TextResult("Stopping it: " + jr.lookAt(0, false).head), nil
}

func (s *stretch) jobContinue(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	jr, res, ok := r.jobOf(args)
	if !ok {
		return res, nil
	}
	if err := r.ContinueJob(argString(args, "job")); err != nil {
		return jobFailed(jr, err), nil
	}
	return agent.TextResult("Its other rows run: " + jr.lookAt(0, false).head), nil
}

func (s *stretch) jobWriteBack(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	jr, res, ok := r.jobOf(args)
	if !ok {
		return res, nil
	}
	replace, _ := args["replace"].(bool)
	w, err := r.WriteBack(argString(args, "job"), argStrings(args, "fields"), replace)
	var taken *ColumnTakenError
	switch {
	case errors.As(err, &taken):
		return fail("column_taken", fmt.Sprintf("The dataset has columns %s that the batch task did not write: ask the person, and give replace to overwrite them.", strings.Join(taken.Columns, ", "))), nil
	case errors.Is(err, ErrSource):
		return fail("invalid_argument", "The batch task did not run over a dataset."), nil
	case err != nil:
		var inUse *DatasetInUseError
		if errors.As(err, &inUse) {
			return datasetFailed(err), nil
		}
		return jobFailed(jr, err), nil
	}
	text := fmt.Sprintf("Wrote the values of %d rows into the dataset. The person can undo it on the Datasets page.", w.Rows)
	if w.Missing > 0 {
		text += fmt.Sprintf(" %d rows are no longer in the dataset.", w.Missing)
	}
	return agent.TextResult(text), nil
}

// jobFailed is a job tool's error result for err.
func jobFailed(jr *jobRun, err error) agent.AgentToolResult {
	if errors.Is(err, ErrJobState) {
		return fail("invalid_state", "Not now: "+jr.lookAt(0, false).head)
	}
	return fail("invalid_argument", strings.TrimPrefix(err.Error(), "harness: ")+".")
}

// proposed are the batch tasks the conversation proposed, newest first.
func proposed(ec extensions.Context) ([]string, error) {
	entries, err := ec.SessionManager().Entries()
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range slices.Backward(entries) {
		var rec proposedRecord
		if data, ok := e.Custom(entryJobProposed); ok && json.Unmarshal(data, &rec) == nil && rec.ID != "" {
			ids = append(ids, rec.ID)
		}
	}
	return ids, nil
}
