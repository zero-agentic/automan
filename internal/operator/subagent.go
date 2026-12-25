package operator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/policy"
)

// The subagent extension's tools: the conversation hands tasks to agents
// on the person's phones, as pi's subagent example hands them to agents in
// folders (examples/extensions/subagent): one, several at once, or a chain
// whose steps read the summary of the step before as {previous}. phone takes
// the place of pi's cwd, and agent is operator when left out. Unlike pi's,
// subagent does not wait: it returns each task's id at once, and
// subagent_wait follows them. No task runs in a looser mode than the
// conversation's own (subagenttasks.go runs them).

// The limits of the subagent and job tools.
const (
	maxListed    = 20  // batch tasks job_status lists
	defaultWaitS = 120 // seconds a wait waits when not told
	maxWaitS     = 600
	maxTaskText  = MaxInstruction // characters of a task's words, or of a message
)

// How much a status or a wait answer holds.
const (
	maxSummaryBytes = 8 << 10  // of one task's summary
	maxAnswerBytes  = 64 << 10 // of the whole answer
)

var modeProp = map[string]any{"type": "string", "enum": []any{string(policy.ModeReadOnly), string(policy.ModeRules), string(policy.ModeAuto), string(policy.ModeFull)},
	"description": "The permission mode it runs in: yours when left out, and never a looser one."}

var waitProp = map[string]any{"type": "integer", "minimum": 1, "maximum": maxWaitS,
	"description": fmt.Sprintf("How long to wait, in seconds; %d when left out.", defaultWaitS)}

// waitItem is a task or a batch task a wait follows, as one look at it shows.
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

func (s *stretch) subagentExtension(api *extensions.API) {
	ro, notDestructive := readOnlyHints(), notDestructiveHints()
	openWorld := notDestructiveHints()
	openWorld.OpenWorldHint = new(true)
	item := func(task string) map[string]any {
		return objectSchema([]string{"phone", "task"}, map[string]any{
			"agent": agentProp,
			"phone": phoneProp,
			"task":  stringProp(task),
			"mode":  modeProp,
		})
	}
	idProp := stringProp("The task's id.")
	defs := []extensions.ToolDefinition{
		{Name: phonesListName, Label: "phones_list", Annotations: ro, PromptSnippet: "List the person's phones",
			Description: "List the person's phones: each one's id, name, system, state (idle, busy with a task, away), groups and tags.",
			Parameters:  objectSchema(nil, map[string]any{"filter": stringProp("Only the phones whose line has these words.")}),
			Execute:     s.phonesList},
		{Name: subagentName, Label: "subagent", Annotations: openWorld, PromptSnippet: "Hand tasks to agents on the person's phones",
			PromptGuidelines: []string{"Write each subagent task so that it stands alone: the agent on the phone knows nothing of this conversation"},
			Description: "Hand tasks to agents on the person's phones, each in a context of its own: one (phone and task), several at once (tasks), " +
				"or a chain (chain), each step starting once the one before ended done, with {previous} in its task standing for that step's summary. " +
				"A task waits for its phone while the phone is busy; two tasks on one phone run one after the other. " +
				"Returns each task's id at once; follow them with subagent_wait.",
			Parameters: objectSchema(nil, map[string]any{
				"agent": agentProp,
				"phone": phoneProp,
				"task":  stringProp("The task, for one: in words that stand alone."),
				"mode":  modeProp,
				"tasks": map[string]any{"type": "array", "items": item("The task: in words that stand alone."), "description": "Tasks that run at once."},
				"chain": map[string]any{"type": "array", "items": item("The task: in words that stand alone; {previous} stands for the summary of the step before."),
					"description": "Tasks that run one after the other."},
			}),
			Execute: s.subagent},
		{Name: subagentStatusName, Label: "subagent_status", Annotations: ro, PromptSnippet: "See where the tasks you handed out stand",
			Description: "Where the tasks you handed out stand: each one's state, steps and cost, what waits for the person, and once it ended its summary. " +
				"Without ids, every task of this conversation, without summaries.",
			Parameters: objectSchema(nil, map[string]any{"ids": idsProp}),
			Execute:    s.subagentStatus},
		{Name: subagentWaitName, Label: "subagent_wait", Annotations: ro, PromptSnippet: "Wait for tasks to end or need the person",
			Description: "Wait until every task ended, one needs the person, the person sends a message, or the time passes. Returns where they stand.",
			Parameters:  objectSchema([]string{"ids"}, map[string]any{"ids": idsProp, "timeout_s": waitProp}),
			Execute:     s.subagentWait},
		{Name: subagentSteerName, Label: "subagent_steer", Annotations: openWorld, PromptSnippet: "Send a task more to do",
			Description: "Send a task a message: it reads it with its next step, or goes on with it once it ended.",
			Parameters:  objectSchema([]string{"id", "message"}, map[string]any{"id": idProp, "message": stringProp("What to do, in words that stand alone.")}),
			Execute:     s.subagentSteer},
		{Name: subagentCancelName, Label: "subagent_cancel", Annotations: notDestructive, PromptSnippet: "Cancel a task",
			Description: "Cancel a task: one that waits never starts, one that runs stops. A chain stops at it.",
			Parameters:  objectSchema([]string{"id"}, map[string]any{"id": idProp}),
			Execute:     s.subagentCancel},
	}
	for _, d := range defs {
		d.ExecutionMode = agent.Sequential
		api.RegisterTool(d)
	}
}

var (
	agentProp = stringProp("The agent that does it: a definition that works on a phone; operator when left out.")
	phoneProp = stringProp("The phone, by its id or name, or \"selection\" for the one phone the person selected.")
	idsProp   = map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The tasks' ids."}
)

// subagentModeSentence is what the subagent tools may do in mode m.
func subagentModeSentence(m policy.Mode) string {
	switch m {
	case policy.ModeReadOnly:
		return "Tasks on phones are only looked at, never started, steered or cancelled."
	case policy.ModeRules:
		return "Starting or steering tasks on phones asks the person first. A task you start runs in this mode or a stricter one."
	}
	return "A task you start runs in this mode or a stricter one."
}

// taskConfig is the model and limits of a task the conversation starts:
// its model, the limits the person gave it, and Automan's operator.
func (s *stretch) taskConfig() Config {
	st := s.ru.s.Status()
	cfg := configOf(st.Config, st.App)
	l := st.App.TaskLimits
	cfg.Agent = ""
	cfg.MaxSteps, cfg.MaxTime, cfg.MaxCost = l.Steps, time.Duration(l.Minutes)*time.Minute, l.Cost
	return cfg
}

// taskMode is the mode a task or batch task the conversation starts runs
// in: its own, or the stricter one arg names.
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
func (ru *run) selection() messageContext {
	ru.mu.Lock()
	defer ru.mu.Unlock()
	if ru.context == nil {
		return messageContext{}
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
			state = "busy: a task for it waits until it is free"
			if st, ok := r.Active(d.Info.ID); ok {
				state = "busy with task " + st.ID + ": a task for it waits until it is free"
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

// order is one task of a subagent call, checked.
type order struct {
	agent, phone, words string
	mode                policy.Mode
}

// orderItems are the arguments of each task of a subagent call: the call's
// own for one task, else those of tasks or chain; false when it gives not
// one of these.
func orderItems(args map[string]any) ([]map[string]any, bool) {
	tasks, _ := args["tasks"].([]any)
	chain, _ := args["chain"].([]any)
	given := 0
	for _, b := range []bool{argString(args, "task") != "", len(tasks) > 0, len(chain) > 0} {
		if b {
			given++
		}
	}
	if given != 1 {
		return nil, false
	}
	if len(tasks)+len(chain) == 0 {
		return []map[string]any{args}, true
	}
	var items []map[string]any
	for _, v := range append(tasks, chain...) {
		m, _ := v.(map[string]any)
		items = append(items, m)
	}
	return items, true
}

// orders are the tasks of a subagent call, checked all before any starts,
// and whether they are a chain.
func (s *stretch) orders(args map[string]any) ([]order, bool, agent.AgentToolResult, bool) {
	items, ok := orderItems(args)
	if !ok {
		return nil, false, fail("invalid_argument", "Give one of task (with phone), tasks and chain."), false
	}
	chain, _ := args["chain"].([]any)
	r := s.ru.r
	ids, names := r.phones()
	var out []order
	for i, m := range items {
		n := ""
		if len(items) > 1 {
			n = fmt.Sprintf("Task %d: ", i+1)
		}
		o := order{agent: argString(m, "agent"), words: argString(m, "task")}
		switch {
		case o.words == "":
			return nil, false, fail("invalid_argument", n+"task is required."), false
		case utf8.RuneCountInString(o.words) > maxTaskText:
			return nil, false, fail("invalid_argument", fmt.Sprintf("%stask is over %d characters.", n, maxTaskText)), false
		}
		if o.agent == operatorName {
			o.agent = ""
		}
		if def, err := r.opt.Definitions.load(o.agent); err != nil || !def.HasPhone() {
			return nil, false, fail("not_found", fmt.Sprintf("%sno agent named %q that works on a phone.", n, o.agent)), false
		}
		var res agent.AgentToolResult
		var ok bool
		if o.mode, res, ok = s.taskMode(argString(m, "mode")); !ok {
			return nil, false, res, false
		}
		arg := argString(m, "phone")
		if arg == "selection" {
			sel := s.ru.selection().Phones
			if len(sel) != 1 {
				return nil, false, fail("invalid_argument", fmt.Sprintf("%sthe person selected %d phones, not one: name the phone.", n, len(sel))), false
			}
			o.phone = sel[0].ID
		} else if o.phone = phoneNamed(arg, ids, names); o.phone == "" {
			return nil, false, fail("not_found", fmt.Sprintf("%sno phone %q. Call phones_list.", n, arg)), false
		}
		if r.phoneViews([]string{o.phone}, "")[o.phone].away {
			return nil, false, fail("unavailable", n+phoneLabel(o.phone, names)+" is offline, paused or needs setup."), false
		}
		out = append(out, o)
	}
	return out, len(chain) > 0, agent.AgentToolResult{}, true
}

// phoneTasks are the phones, by name, and the words a call of tool would
// start tasks with or send a task; false when it would fail. A subagent
// call's phones are set in input to the ids they resolve to now, so that
// its tasks run on the phones the person is asked about.
func (s *stretch) phoneTasks(tool string, input map[string]any) ([]approval.PhoneTask, bool) {
	_, names := s.ru.r.phones()
	name := func(id string) string {
		if n := names[id]; n != "" {
			return n
		}
		return id
	}
	if tool == subagentSteerName {
		t, text, _, ok := s.steerable(input)
		if !ok {
			return nil, false
		}
		return []approval.PhoneTask{{Phone: name(t.Phone), Task: text}}, true
	}
	orders, _, _, ok := s.orders(input)
	if !ok {
		return nil, false
	}
	items, _ := orderItems(input)
	out := make([]approval.PhoneTask, len(orders))
	for k, o := range orders {
		items[k]["phone"] = o.phone
		out[k] = approval.PhoneTask{Phone: name(o.phone), Task: o.words}
	}
	return out, true
}

func (s *stretch) subagent(_ context.Context, callID string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	ru := s.ru
	r := ru.r
	orders, chain, res, ok := s.orders(args)
	if !ok {
		return res, nil
	}
	tasks := make([]Task, len(orders))
	for k, o := range orders {
		tasks[k] = Task{ID: newID(), Call: callID, Phone: o.phone, Agent: o.agent, Mode: o.mode, Words: o.words, State: TaskQueued}
		if chain {
			tasks[k].Step = k + 1
		}
	}
	if err := ru.addTasks(tasks); err != nil {
		return fail("internal", strings.TrimPrefix(err.Error(), "harness: ")+"."), nil
	}
	if !r.runTasks(ru, s.taskConfig(), tasks, chain) {
		for _, t := range tasks {
			ru.moveTask(queuedState, taskChange{ID: t.ID, State: TaskSkipped, Reason: "Automan was closing."})
		}
		return fail("closed", "Automan is closing."), nil
	}
	_, names := r.phones()
	var b strings.Builder
	switch {
	case chain:
		fmt.Fprintf(&b, "Started a chain of %d tasks: each starts once the one before ended done, and the rest are skipped at the first that does not.\n", len(tasks))
	case len(tasks) == 1:
		b.WriteString("Started 1 task: it starts once its phone is free.\n")
	default:
		fmt.Fprintf(&b, "Started %d tasks: each starts once its phone is free, and two on one phone run one after the other.\n", len(tasks))
	}
	for _, t := range tasks {
		fmt.Fprintf(&b, "- %s on %s in the permission mode %s", t.ID, phoneLabel(t.Phone, names), t.Mode.Name())
		if t.Agent != "" {
			b.WriteString(", by the agent " + t.Agent)
		}
		b.WriteString("\n")
	}
	b.WriteString("Follow them with subagent_wait.")
	return agent.TextResult(b.String()), nil
}

// lookAtTask is one look at task t: where it stands, and once it ended its
// summary.
func (r *Runner) lookAtTask(t Task, names map[string]string) waitItem {
	it := waitItem{id: t.ID, ended: t.State.Ended(), waiting: t.State == TaskNeedsYou}
	head := "task " + t.ID + " on " + phoneLabel(t.Phone, names)
	if t.Agent != "" {
		head += " by the agent " + t.Agent
	}
	if t.Step > 0 {
		head += fmt.Sprintf(", step %d of its chain", t.Step)
	}
	state := string(t.State)
	switch {
	case t.State == TaskQueued && t.Step > 1:
		state = "queued: waits for its phone or the step before"
	case t.State == TaskQueued:
		state = "queued: waits for its phone"
	case t.State == TaskNeedsYou:
		state = "waiting for the person"
	case t.Reason != "":
		state += ": " + t.Reason
	}
	parts := []string{head + ": " + state}
	cost := t.Cost
	if st, ok := r.Peek(t.ID); ok {
		if st.Steps > 0 {
			parts = append(parts, fmt.Sprintf("%d steps", st.Steps))
		}
		if !st.Running() {
			parts[0] += fmt.Sprintf(" (it ended %s)", st.End)
			it.summary = st.Summary
		} else if st.Waiting != "" {
			parts = append(parts, "it waits for the person: "+st.Waiting)
		}
		cost = max(cost, st.Cost)
	}
	if cost > 0 {
		parts = append(parts, fmt.Sprintf("US$%.4f", cost))
	}
	it.head = strings.Join(parts, " · ")
	return it
}

// tasksNamed are the conversation's tasks of ids, in that order; the ids
// it has no task of are returned apart.
func (ru *run) tasksNamed(ids []string) ([]Task, []string) {
	var found []Task
	var unknown []string
	for _, id := range ids {
		if t, ok := ru.task(id); ok {
			found = append(found, t)
		} else {
			unknown = append(unknown, id)
		}
	}
	return found, unknown
}

func (s *stretch) subagentStatus(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	ru := s.ru
	_, names := ru.r.phones()
	ids := argStrings(args, "ids")
	if len(ids) == 0 {
		tasks := ru.tasksNow()
		if len(tasks) == 0 {
			return agent.TextResult("You started no task in this conversation."), nil
		}
		var lines []string
		for _, t := range tasks {
			lines = append(lines, ru.r.lookAtTask(t, names).head)
		}
		return agent.TextResult(cutBytes("Your tasks, oldest first:\n"+strings.Join(lines, "\n"), maxAnswerBytes)), nil
	}
	tasks, unknown := ru.tasksNamed(ids)
	if len(unknown) > 0 {
		return fail("not_found", fmt.Sprintf("You started no task %s. Call subagent_status without ids.", strings.Join(unknown, ", "))), nil
	}
	var items []waitItem
	for _, t := range tasks {
		items = append(items, ru.r.lookAtTask(t, names))
	}
	return agent.TextResult(lookText(items, false, false)), nil
}

func (s *stretch) subagentWait(ctx context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	ru := s.ru
	ids := argStrings(args, "ids")
	if len(ids) == 0 {
		return fail("invalid_argument", "ids is required."), nil
	}
	if _, unknown := ru.tasksNamed(ids); len(unknown) > 0 {
		return fail("not_found", fmt.Sprintf("You started no task %s. Call subagent_status without ids.", strings.Join(unknown, ", "))), nil
	}
	return s.await(ctx, args, func() ([]waitItem, bool) {
		_, names := ru.r.phones()
		tasks, _ := ru.tasksNamed(ids)
		var items []waitItem
		for _, t := range tasks {
			items = append(items, ru.r.lookAtTask(t, names))
		}
		return items, true
	})
}

// steerable is the task a subagent_steer call names and the words it sends;
// false, with the call's result, when the task cannot take them.
func (s *stretch) steerable(args map[string]any) (Task, string, agent.AgentToolResult, bool) {
	id, text := argString(args, "id"), argString(args, "message")
	switch {
	case text == "":
		return Task{}, "", fail("invalid_argument", "message is required."), false
	case utf8.RuneCountInString(text) > maxTaskText:
		return Task{}, "", fail("invalid_argument", fmt.Sprintf("message is over %d characters.", maxTaskText)), false
	}
	t, ok := s.ru.task(id)
	switch {
	case !ok:
		return Task{}, "", fail("not_found", fmt.Sprintf("You started no task %q. Call subagent_status.", id)), false
	case t.State == TaskQueued:
		return Task{}, "", fail("not_running", fmt.Sprintf("Task %s has not started.", id)), false
	case t.Reason != "":
		return Task{}, "", fail("not_running", fmt.Sprintf("Task %s ended before it ran: %s", id, t.Reason)), false
	}
	return t, text, agent.AgentToolResult{}, true
}

func (s *stretch) subagentSteer(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	ru := s.ru
	t, text, res, ok := s.steerable(args)
	if !ok {
		return res, nil
	}
	id := t.ID
	st, err := ru.r.steerTask(ru, id, text, s.mode())
	switch {
	case err == nil:
		return agent.TextResult("Sent. " + id + " reads it with its next step."), nil
	case errors.Is(err, ErrNotFound):
		return fail("not_found", fmt.Sprintf("Automan no longer holds task %s: it ended before Automan restarted.", id)), nil
	case errors.Is(err, ErrStoppedByPerson):
		return fail("stopped", fmt.Sprintf("The person stopped task %s: do not carry it on unless they ask you to.", id)), nil
	case errors.Is(err, ErrLooserMode):
		return fail("refused", fmt.Sprintf("Task %s runs in the permission mode %s, looser than yours: only the person carries it on.", id, st.Mode.Name())), nil
	case errors.Is(err, ErrBusy):
		return fail("busy", fmt.Sprintf("Its phone runs another task now, or task %s is ending: try again once it ended.", id)), nil
	}
	return fail("not_running", strings.TrimPrefix(err.Error(), "harness: ")+"."), nil
}

func (s *stretch) subagentCancel(_ context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
	ru := s.ru
	id := argString(args, "id")
	t, ok := ru.task(id)
	switch {
	case !ok:
		return fail("not_found", fmt.Sprintf("You started no task %q. Call subagent_status.", id)), nil
	case t.State.Ended():
		return fail("not_running", fmt.Sprintf("Task %s ended already (%s).", id, t.State)), nil
	}
	if ru.moveTask(queuedState, taskChange{ID: id, State: TaskCancelled, Reason: "You cancelled it before it started."}) {
		ru.r.release(t.Phone, id)
		return agent.TextResult("Cancelled " + id + ": it had not started."), nil
	}
	if !ru.r.cancelTask(ru, id) {
		return fail("not_running", fmt.Sprintf("Task %s is not running.", id)), nil
	}
	return agent.TextResult("Stopping " + id + ": subagent_status shows when it ended."), nil
}

// await waits on what look sees until every item ended, or one waits for
// the person when it did not before, a message of the person's waits to be
// read, or the time passes; its time is waited, not worked.
func (s *stretch) await(ctx context.Context, args map[string]any, look func() ([]waitItem, bool)) (agent.AgentToolResult, error) {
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
	// waited are the items that waited for the person at the last look.
	var waited map[string]bool
	for {
		items, ok := look()
		if !ok {
			return fail("not_found", "It is gone."), nil
		}
		ended, newly := true, false
		now := map[string]bool{}
		for _, it := range items {
			ended = ended && it.ended
			if it.waiting && !it.ended {
				now[it.id] = true
				newly = newly || waited != nil && !waited[it.id]
			}
		}
		switch {
		case ended || newly:
			return agent.TextResult(lookText(items, false, false)), nil
		case queued():
			return agent.TextResult(lookText(items, false, true)), nil
		}
		waited = now
		select {
		case <-tick.C:
		case <-timer.C:
			items, _ = look()
			return agent.TextResult(lookText(items, true, false)), nil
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
		b.WriteString("Timed out: not everything ended, and nothing new waits for the person.\n")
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

// cancelTask cancels task id of p's that runs; false when it does not.
func (r *Runner) cancelTask(p *run, id string) bool {
	ru := r.startedBy(p, id)
	if ru == nil || !ru.s.Status().Running() {
		return false
	}
	r.cancelRun(ru)
	return true
}

// steerTask gives task id of p's a message from the assistant, as SteerFor
// gives an agent's to the task it handed: while it runs as Steer, and as
// Continue once it ended, unless the person stopped it. It never runs in a
// mode looser than mode, the assistant's (ErrLooserMode). A task continued
// is followed again (followTask).
func (r *Runner) steerTask(p *run, id, text string, mode policy.Mode) (Status, error) {
	ru := r.startedBy(p, id)
	if ru == nil {
		return Status{}, ErrNotFound
	}
	m := runtime.Message{From: AssistantAgent, Text: defang(text, quoteTags)}
	ru.setting.Lock()
	s := ru.status()
	if mode.StricterThan(s.Mode) {
		ru.setting.Unlock()
		return s, ErrLooserMode
	}
	if s.Running() {
		_, err := ru.s.Steer(m)
		ru.setting.Unlock()
		if !errors.Is(err, runtime.ErrNotRunning) {
			return ru.status(), own(err)
		}
	} else {
		ru.setting.Unlock()
	}
	s = ru.status()
	switch t, _ := p.task(id); {
	case s.End == runtime.Stopped:
		return s, ErrStoppedByPerson
	case !t.State.Ended():
		// It ended, and how is not recorded yet.
		return s, ErrBusy
	}
	if err := r.continueRun(ru, m, nil); err != nil {
		return ru.status(), err
	}
	return ru.status(), nil
}
