package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/policy"
)

// The tasks extension's tools: the desk's work on phones. It starts one
// task on one idle phone itself (task_run), as the permission mode allows;
// a batch task over phones it only proposes (job_propose), and the person
// starts it from its card. Neither runs in a looser mode than the desk's
// own. A wait ends when what it follows ends or needs the person, or when
// the person sends a message; its time is waited, not worked.

// The limits of the task tools.
const (
	maxListed    = 20  // tasks or batch tasks a status lists
	defaultWaitS = 120 // seconds a wait waits when not told
	maxWaitS     = 600
)

// The starts of task_run's and job_propose's results, which name what
// they started (deskCardOf).
const (
	taskStartedText = "Started task "
	jobProposedText = "Proposed batch task "
)

// The custom entries the extension appends for each task it starts and
// batch task it proposes, which the statuses list.
const (
	entryTaskStarted = "task_started"
	entryJobProposed = "job_proposed"
)

// How much a status or a wait answer holds.
const (
	maxSummaryBytes = 8 << 10  // of one task's summary
	maxAnswerBytes  = 64 << 10 // of the whole answer
)

// waitItem is a task or a batch a wait follows, as one look at it shows.
type waitItem struct {
	id      string
	ended   bool
	waiting bool
	head    string
	// summary is a task's, cut when the answer is written; body is a batch's
	// rows, written whole.
	summary, body string
}

// waitShare is how many bytes of a wait answer one of n items may take.
func waitShare(n int) int {
	return min(maxSummaryBytes, max(maxAnswerBytes/max(n, 1)-512, 256))
}

// summaryTags keep a task's summary inside the <summary> it is wrapped in.
var summaryTags = tagsOf("summary", "message", "quote", "task", "skill")

// summaryBlock is a task's summary as another agent reads it: a report
// written after reading a phone's screen, in a tag that nothing in it can
// end, at most limit bytes long. It is made harmless first and cut after,
// for making it harmless makes it longer.
func summaryBlock(id, text string, limit int) string {
	text = cutBytes(defang(strings.TrimSpace(text), summaryTags), limit)
	return fmt.Sprintf("<summary task=%q>\n%s\n</summary>", id, text)
}

// cutBytes shortens s to n bytes at most, ending with … when it cut.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n -= len("…")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// startedRecord is the data of those entries.
type startedRecord struct {
	ID string `json:"id"`
}

// JobCard is the details of job_propose's result: the batch task the
// conversation shows as a card, with Start, Edit and Discard.
type JobCard struct {
	Job string `json:"job"`
}

func (s *stretch) tasksExtension(api *extensions.API) {
	ro, notDestructive, destructive := readOnlyHints(), notDestructiveHints(), destructiveHints()
	openWorld := notDestructiveHints()
	openWorld.OpenWorldHint = new(true)
	modeProp := map[string]any{"type": "string", "enum": []any{string(policy.ModeReadOnly), string(policy.ModeRules), string(policy.ModeAuto), string(policy.ModeFull)},
		"description": "The permission mode it runs in: yours when left out, and never a looser one."}
	waitProp := map[string]any{"type": "integer", "minimum": 1, "maximum": maxWaitS, "description": fmt.Sprintf("How long to wait, in seconds; %d when left out.", defaultWaitS)}
	jobProp := stringProp("The batch task's id.")
	defs := []extensions.ToolDefinition{
		{Name: phonesListName, Label: "phones_list", Annotations: ro, PromptSnippet: "List the person's phones",
			Description: "List the person's phones: each one's id, name, system, state (idle, busy with a task, away), groups and tags.",
			Parameters:  objectSchema(nil, map[string]any{"filter": stringProp("Only the phones whose line has these words.")}),
			Execute:     s.phonesList},
		{Name: taskRunName, Label: "task_run", Annotations: openWorld, PromptSnippet: "Start a task on one idle phone",
			PromptGuidelines: []string{"Use task_run for work on one phone; propose work on several phones with job_propose"},
			Description: "Start a task on one idle phone: Automan's operator carries out the instruction there, as a task the person sends. " +
				"Returns the task's id at once; follow it with task_wait.",
			Parameters: objectSchema([]string{"phone", "instruction"}, map[string]any{
				"phone":       stringProp("The phone, by its id or name, or \"selection\" for the one phone the person selected."),
				"instruction": stringProp("What to do on the phone, in words that stand alone: the operator knows nothing of this conversation."),
				"mode":        modeProp,
			}),
			Execute: func(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
				return s.taskRun(api, args), nil
			}},
		{Name: taskStatusName, Label: "task_status", Annotations: ro, PromptSnippet: "See where a task stands",
			Description: fmt.Sprintf("Where a task stands: running or how it ended, its steps and cost, what waits for the person, and once it ended its summary. "+
				"Without task, the last %d tasks you started.", maxListed),
			Parameters: objectSchema(nil, map[string]any{"task": stringProp("The task's id.")}),
			Execute:    s.taskStatus},
		{Name: taskWaitName, Label: "task_wait", Annotations: ro, PromptSnippet: "Wait for a task to end or need the person",
			Description: "Wait until the task ends or needs the person, the person sends a message, or the time passes. Returns where it stands.",
			Parameters:  objectSchema([]string{"task"}, map[string]any{"task": stringProp("The task's id."), "timeout_s": waitProp}),
			Execute:     s.taskWait},
		{Name: jobProposeName, Label: "job_propose", Annotations: notDestructive, PromptSnippet: "Propose a batch task over several phones",
			PromptGuidelines: []string{"A batch task you propose runs only when the person starts it from its card; tell them what it will do and end your turn"},
			Description: "Propose a batch task: an instruction run on several phones, once on each phone or once for each row of a dataset, with fields each row brings back. " +
				"It waits for the person to start it from its card in the conversation; you cannot start it. Returns its id.",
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
				"mode":         modeProp,
			}),
			Execute: func(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
				return s.jobPropose(api, args), nil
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

// tasksModeSentence is what the task tools may do in mode m.
func tasksModeSentence(m policy.Mode) string {
	switch m {
	case policy.ModeReadOnly:
		return "Tasks and batch tasks are only looked at, never started or changed."
	case policy.ModeRules, policy.ModeAuto:
		return "Stopping a batch task, or running the rest of its trial, asks the person first. A task or batch task you start runs in this mode or a stricter one."
	}
	return "A task or batch task you start runs in this mode or a stricter one."
}

// taskConfig is the model and limits of a task the desk starts: the desk's
// model, the limits the person gave it, and Automan's operator.
func (s *stretch) taskConfig() Config {
	st := s.ru.s.Status()
	cfg := configOf(st.Config, st.App)
	l := st.App.TaskLimits
	cfg.Agent = ""
	cfg.MaxSteps, cfg.MaxTime, cfg.MaxCost = l.Steps, time.Duration(l.Minutes)*time.Minute, l.Cost
	return cfg
}

// taskMode is the mode a task or batch task the desk starts runs in: the
// desk's own, or the stricter one arg names.
func (s *stretch) taskMode(arg string) (policy.Mode, agent.AgentToolResult, bool) {
	own := s.mode()
	if arg == "" {
		return own, agent.AgentToolResult{}, true
	}
	m, ok := policy.ParseMode(arg)
	switch {
	case !ok:
		return "", fail("invalid_argument", "mode is read_only, rules, auto or full."), false
	case own.StricterThan(m):
		return "", fail("refused", fmt.Sprintf("What you start runs in your permission mode, %s, or a stricter one. Only the person changes the mode.", own.Name())), false
	}
	return m, agent.AgentToolResult{}, true
}

// phones are the gateway's phones, by id in its order, and their names.
func (r *Runner) phones() ([]string, map[string]string) {
	var ids []string
	names := map[string]string{}
	if r.opt.Phones != nil {
		for _, d := range r.opt.Phones.Devices() {
			ids = append(ids, d.Info.ID)
			names[d.Info.ID] = d.Info.Name
		}
	}
	return ids, names
}

// phoneLabel is a phone as a tool's answer names it.
func phoneLabel(id string, names map[string]string) string {
	if n := names[id]; n != "" {
		return fmt.Sprintf("%q (%s)", cut(oneLine(n), 60), id)
	}
	return id
}

// selection is what the person's latest message was about.
func (ru *run) selection() deskContext {
	ru.mu.Lock()
	defer ru.mu.Unlock()
	if ru.context == nil {
		return deskContext{}
	}
	return *ru.context
}

func (s *stretch) phonesList(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	if r.opt.Phones == nil {
		return agent.TextResult("The person has no phones."), nil
	}
	groups := map[string]string{}
	for _, g := range r.opt.Phones.Groups() {
		groups[g.ID] = g.Name
	}
	devices := r.opt.Phones.Devices()
	var ids []string
	for _, d := range devices {
		ids = append(ids, d.Info.ID)
	}
	views := r.phoneViews(ids, "")
	filter := strings.ToLower(argString(args, "filter"))
	var lines []string
	for _, d := range devices {
		v := views[d.Info.ID]
		state := strings.ToLower(d.StatusLine)
		switch {
		case v.away || d.Paused:
			state = "away: offline, paused or needs setup"
		case v.ready:
			state = "idle"
		case v.locked:
			state = "idle, locked: a task on it unlocks it or asks the person to"
		case v.blocked:
			state = "busy"
			if st, ok := r.Active(d.Info.ID); ok {
				state = "busy with task " + st.ID
			}
		}
		line := fmt.Sprintf("- %s · %q · %s · %s", d.Info.ID, cut(oneLine(d.Info.Name), 60), d.Info.Platform, state)
		if len(d.Groups) > 0 {
			var gs []string
			for _, g := range d.Groups {
				gs = append(gs, fmt.Sprintf("%q", cut(oneLine(groups[g]), 60)))
			}
			line += " · groups: " + strings.Join(gs, ", ")
		}
		if len(d.Tags) > 0 {
			line += " · tags: " + strings.Join(d.Tags, ", ")
		}
		if filter == "" || strings.Contains(strings.ToLower(line), filter) {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return agent.TextResult("No phone matches."), nil
	}
	return agent.TextResult("Phones (id · name · system · state):\n" + strings.Join(lines, "\n")), nil
}

func (s *stretch) taskRun(api *extensions.API, args map[string]any) agent.AgentToolResult {
	ru := s.ru
	r := ru.r
	text := strings.TrimSpace(argString(args, "instruction"))
	if text == "" {
		return fail("invalid_argument", "instruction is required.")
	}
	mode, res, ok := s.taskMode(argString(args, "mode"))
	if !ok {
		return res
	}
	ids, names := r.phones()
	var device string
	if arg := strings.TrimSpace(argString(args, "phone")); arg == "selection" {
		sel := ru.selection().Phones
		if len(sel) != 1 {
			return fail("invalid_argument", fmt.Sprintf("The person selected %d phones, not one: name the phone, or propose a batch task with job_propose.", len(sel)))
		}
		device = sel[0].ID
	} else if device = phoneNamed(arg, ids, names); device == "" {
		return fail("not_found", fmt.Sprintf("No phone %q. Call phones_list.", arg))
	}
	label := phoneLabel(device, names)
	switch v := r.phoneViews([]string{device}, "")[device]; {
	case v.away:
		return fail("unavailable", label+" is offline, paused or needs setup.")
	case !v.ready && !v.locked:
		return fail("busy", label+" is busy: wait for its task to end, or pick another phone.")
	}
	id, err := r.Start(s.taskConfig(), Request{Device: device, Task: text, Mode: mode})
	if err != nil {
		return fail("unavailable", strings.TrimPrefix(err.Error(), "harness: ")+".")
	}
	api.AppendEntry(entryTaskStarted, startedRecord{ID: id})
	return agent.TextResult(fmt.Sprintf(taskStartedText+"%s on %s in the permission mode %s. Follow it with task_wait.", id, label, mode.Name()))
}

// lookTask is one look at a conversation on a phone.
func (r *Runner) lookTask(id string) (waitItem, bool) {
	st, ok := r.Peek(id)
	if !ok || !st.HasPhone() {
		return waitItem{}, false
	}
	_, names := r.phones()
	it := waitItem{id: id, ended: !st.Running()}
	state := "running"
	if it.ended {
		state = "ended " + string(st.End)
		it.summary = st.Summary
	}
	parts := []string{fmt.Sprintf("task %s on %s: %s", id, phoneLabel(st.Device, names), state)}
	if st.Steps > 0 {
		parts = append(parts, fmt.Sprintf("%d steps", st.Steps))
	}
	if st.Cost > 0 {
		parts = append(parts, fmt.Sprintf("US$%.4f", st.Cost))
	}
	if st.Waiting != "" && !it.ended {
		it.waiting = true
		parts = append(parts, "waiting for the person: "+st.Waiting)
	}
	it.head = strings.Join(parts, " · ")
	return it, true
}

// started are the ids the conversation's entries of customType name,
// newest first.
func started(ec extensions.Context, customType string) ([]string, error) {
	entries, err := ec.SessionManager().Entries()
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range slices.Backward(entries) {
		var rec startedRecord
		if data, ok := e.Custom(customType); ok && json.Unmarshal(data, &rec) == nil && rec.ID != "" {
			ids = append(ids, rec.ID)
		}
	}
	return ids, nil
}

// listed are the heads of the newest maxListed of ids that look finds.
func listed(ids []string, look func(id string) (waitItem, bool)) []string {
	var lines []string
	for _, id := range ids {
		if it, ok := look(id); ok {
			lines = append(lines, it.head)
		}
		if len(lines) == maxListed {
			break
		}
	}
	return lines
}

func (s *stretch) taskStatus(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	if id := argString(args, "task"); id != "" {
		it, ok := r.lookTask(id)
		if !ok {
			return fail("not_found", fmt.Sprintf("No task %q.", id)), nil
		}
		return agent.TextResult(lookText([]waitItem{it}, false, false)), nil
	}
	ids, err := started(ec, entryTaskStarted)
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	lines := listed(ids, r.lookTask)
	if len(lines) == 0 {
		return agent.TextResult("You started no task in this conversation."), nil
	}
	return agent.TextResult("Your tasks, newest first:\n" + strings.Join(lines, "\n")), nil
}

func (s *stretch) taskWait(ctx context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	r := s.ru.r
	id := argString(args, "task")
	if _, ok := r.lookTask(id); !ok {
		return fail("not_found", fmt.Sprintf("No task %q.", id)), nil
	}
	return s.await(ctx, args, func() (waitItem, bool) { return r.lookTask(id) })
}

// await waits on what look sees until it ended or waits for the person when
// it did not before, a message of the person's waits to be read, or the time
// passes; its time is waited, not worked.
func (s *stretch) await(ctx context.Context, args map[string]any, look func() (waitItem, bool)) (agent.AgentToolResult, error) {
	ru := s.ru
	start := time.Now()
	defer func() {
		d := time.Since(start)
		ru.update(func(st *runtime.Status[taskState]) { st.Waited += d })
	}()
	timeout := time.Duration(min(max(argInt(args, "timeout_s", defaultWaitS), 1), maxWaitS)) * time.Second
	queued := func() bool {
		st := ru.s.Status()
		return len(st.Steering)+len(st.FollowUp) > 0
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	tick := time.NewTicker(jobTick)
	defer tick.Stop()
	waited := true
	for {
		it, ok := look()
		if !ok {
			return fail("not_found", "It is gone."), nil
		}
		switch {
		case it.ended || it.waiting && !waited:
			return agent.TextResult(lookText([]waitItem{it}, false, false)), nil
		case queued():
			return agent.TextResult(lookText([]waitItem{it}, false, true)), nil
		}
		waited = it.waiting
		select {
		case <-tick.C:
		case <-timer.C:
			it, _ = look()
			return agent.TextResult(lookText([]waitItem{it}, true, false)), nil
		case <-ctx.Done():
			return agent.AgentToolResult{}, ctx.Err()
		}
	}
}

// lookText is the answer of a status or a wait: a line for each item, with
// the summary or rows of those that ended.
func lookText(items []waitItem, timedOut, messaged bool) string {
	var b strings.Builder
	switch {
	case messaged:
		b.WriteString("The person sent a message: read it before you go on.\n")
	case timedOut:
		b.WriteString("Timed out: it has not ended, and nothing new waits for the person.\n")
	}
	share := waitShare(len(items))
	for _, it := range items {
		b.WriteString(it.head + "\n")
		if it.summary != "" {
			b.WriteString(summaryBlock(it.id, it.summary, share) + "\n")
		}
		if it.body != "" {
			b.WriteString(it.body + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (s *stretch) jobPropose(api *extensions.API, args map[string]any) agent.AgentToolResult {
	ru := s.ru
	r := ru.r
	mode, res, ok := s.taskMode(argString(args, "mode"))
	if !ok {
		return res
	}
	spec := JobSpec{Title: strings.TrimSpace(argString(args, "title")), Instructions: []Instruction{{Text: strings.TrimSpace(argString(args, "instruction"))}},
		Assign: Assign(argString(args, "assign")), PhoneColumn: argString(args, "phone_column"), Concurrency: argInt(args, "concurrency", 0), Mode: mode}
	spec.Trial, _ = args["trial"].(bool)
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
	api.AppendEntry(entryJobProposed, startedRecord{ID: id})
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
	ids, err := started(ec, entryJobProposed)
	if err != nil {
		return agent.AgentToolResult{}, err
	}
	lines := listed(ids, func(id string) (waitItem, bool) {
		if jr := r.findJob(id); jr != nil {
			return jr.lookAt(0, false), true
		}
		return waitItem{}, false
	})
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
	return s.await(ctx, args, func() (waitItem, bool) { return jr.lookAt(waitShare(1), true), true })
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
