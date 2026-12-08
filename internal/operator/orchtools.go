package operator

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/dataset"
)

// extension is the orchestrator's: its tools of specs, the calls of a turn
// in the model's order so that a wait sees the tasks a subagent before it
// started, and specs the active tools in their order.
func (o *orchRun) extension(specs []ai.Tool) extensions.Extension {
	return func(api *extensions.API) {
		run := map[string]func(context.Context, map[string]any) (agent.AgentToolResult, error){
			phonesName: o.phones, rowsName: o.rows, subagentName: o.subagent, batchName: o.batch,
			waitName: o.wait, steerName: o.steer, cancelName: o.cancelTask, proposeName: o.propose,
		}
		for _, spec := range specs {
			if f := run[spec.Name]; f != nil {
				api.RegisterTool(definition(spec, o.saved(f)))
			}
		}
		api.OnSessionStart(func(extensions.Context, extensions.SessionStartEvent) error {
			names := make([]string, len(specs))
			for i, t := range specs {
				names[i] = t.Name
			}
			api.SetActiveTools(names)
			return nil
		})
	}
}

// saved is f, whose answer is cut to its longest, with the job saved after.
func (o *orchRun) saved(f func(context.Context, map[string]any) (agent.AgentToolResult, error)) func(context.Context, map[string]any) (agent.AgentToolResult, error) {
	return func(ctx context.Context, args map[string]any) (agent.AgentToolResult, error) {
		res, err := f(ctx, args)
		if text := res.Text(); len(text) > maxAnswerBytes {
			res.Content = agent.TextResult(cutBytes(text, maxAnswerBytes)).Content
		}
		o.jr.save()
		return res, err
	}
}

// registerOf registers the tool name of specs, if specs has it, as the
// orchestrator's (saved).
func registerOf(api *extensions.API, specs []ai.Tool, name string, f func(context.Context, map[string]any) (agent.AgentToolResult, error)) {
	if i := slices.IndexFunc(specs, func(t ai.Tool) bool { return t.Name == name }); i >= 0 {
		api.RegisterTool(definition(specs[i], f))
	}
}

// fail is a tool's error result, in the form the operators' tools use.
func fail(code, message string) agent.AgentToolResult {
	return answerOf("error: " + code + "\n" + message)
}

// answerOf is a result of text, an error when the text says so.
func answerOf(text string) agent.AgentToolResult {
	r := agent.TextResult(text)
	r.IsError = strings.HasPrefix(text, "error: ")
	return r
}

func argString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func argStrings(m map[string]any, key string) []string {
	var out []string
	list, _ := m[key].([]any)
	for _, v := range list {
		if s, _ := v.(string); strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func uniqueStrings(list []string) []string {
	var out []string
	for _, s := range list {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// argInt is a number argument, def when it is not there.
func argInt(m map[string]any, key string, def int) int {
	switch n := m[key].(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return def
}

// skill reads a skill.
func (o *orchRun) skill(_ context.Context, args map[string]any) (agent.AgentToolResult, error) {
	return answerOf(skillHooks.Answer(o.skills, args)), nil
}

// finish ends the job with the orchestrator's own outcome and summary.
func (o *orchRun) finish(_ context.Context, args map[string]any) (agent.AgentToolResult, error) {
	end := runtime.Failed
	if strings.EqualFold(argString(args, "outcome"), "done") {
		end = runtime.Done
	}
	res := agent.TextResult(finishText)
	res.Details, res.Terminate = finishDetails{Outcome: end, Summary: argString(args, "summary")}, true
	return res, nil
}

// settle ends the job as the finish that stands said.
func (o *orchRun) settle(_ context.Context, d any) {
	f, ok := d.(finishDetails)
	if !ok {
		return
	}
	o.finished = &finished{end: f.Outcome, summary: f.Summary}
	o.note(OrchLine{Kind: OrchFinish, End: f.Outcome, Text: f.Summary})
}

// proposedText is the answer to propose.
const proposedText = "settled\nThe plan waits for the person."

// propose ends the planning with the plan, which the person confirms.
func (o *orchRun) propose(_ context.Context, args map[string]any) (agent.AgentToolResult, error) {
	jr := o.jr
	var p Proposal
	list, _ := args["tasks"].([]any)
	for _, v := range list {
		m, _ := v.(map[string]any)
		p.Tasks = append(p.Tasks, ProposedTask{Phones: uniqueStrings(argStrings(m, "phones")), Instruction: argString(m, "instruction")})
	}
	p.Note = cut(argString(args, "note"), maxTaskText)
	jr.mu.Lock()
	if err := checkProposal(p, jr.job); err != nil {
		jr.mu.Unlock()
		return fail("invalid_argument", fmt.Sprintf("Give 1 to %d tasks, each with words of at most %d characters and phones of this job, from phones.", maxPlanTasks, maxTaskText)), nil
	}
	jr.job.Proposal, jr.dirty = &p, true
	jr.mu.Unlock()
	o.proposed = true
	o.note(OrchLine{Kind: OrchPropose, Count: len(p.Tasks), Text: p.Note})
	res := agent.TextResult(proposedText)
	res.Terminate = true
	return res, nil
}

// phones lists the job's phones and what each does.
func (o *orchRun) phones(_ context.Context, args map[string]any) (agent.AgentToolResult, error) {
	jr := o.jr
	filter := strings.ToLower(argString(args, "filter"))
	jr.mu.Lock()
	devices := slices.Clone(jr.job.Spec.Target.Phones)
	jr.mu.Unlock()
	views := jr.r.phoneViews(devices, "")
	systems := map[string]string{}
	if jr.r.opt.Phones != nil {
		for _, d := range jr.r.opt.Phones.Devices() {
			systems[d.Info.ID] = string(d.Info.Platform)
		}
	}
	jr.mu.Lock()
	var lines []string
	for _, d := range devices {
		v := views[d]
		i := slices.IndexFunc(jr.job.Subs, func(s SubTask) bool { return s.Device == d && (s.State.pending() || s.State == SubRunning) })
		state := "busy: it takes a task once it is free"
		switch {
		case jr.job.isOut(d):
			state = "left"
		case i >= 0 && jr.job.Subs[i].State == SubRunning:
			state = "working on task " + jr.job.Subs[i].ID
		case i >= 0:
			state = "task " + jr.job.Subs[i].ID + " waits for it"
		case v.away:
			state = "away: offline, paused or needs setup"
		case v.ready:
			state = "idle"
		}
		line := fmt.Sprintf("- %s · %q · %s · %s", d, cut(oneLine(v.name), 60), systems[d], state)
		if filter == "" || strings.Contains(strings.ToLower(line), filter) {
			lines = append(lines, line)
		}
	}
	jr.mu.Unlock()
	if len(lines) == 0 {
		return agent.TextResult("No phone matches."), nil
	}
	o.note(OrchLine{Kind: OrchPhones, Count: len(lines)})
	return agent.TextResult("Phones of this job (device id · name · system · state):\n" + strings.Join(lines, "\n")), nil
}

// rows lists the person's tables, or reads rows of one.
func (o *orchRun) rows(_ context.Context, args map[string]any) (agent.AgentToolResult, error) {
	store := o.jr.r.opt.Datasets
	list, _ := store.List()
	name := argString(args, "dataset")
	if name == "" {
		if len(list) == 0 {
			return agent.TextResult("The person has no tables."), nil
		}
		var lines []string
		for _, in := range list {
			lines = append(lines, fmt.Sprintf("- %s · %q · %d rows · columns: %s", in.ID, cut(oneLine(in.Name), 80), in.Rows, columnList(in.Columns)))
		}
		return agent.TextResult("Tables:\n" + strings.Join(lines, "\n")), nil
	}
	found, ok := o.jr.r.tableNamed(name)
	if !ok {
		return fail("not_found", fmt.Sprintf("No table %q. Call rows without dataset to list them.", name)), nil
	}
	t, err := store.Get(found.ID)
	if err != nil {
		return fail("internal", err.Error()), nil
	}
	from := max(argInt(args, "from", 1), 1)
	count := min(max(argInt(args, "count", 20), 1), maxRowsAtOnce)
	var b strings.Builder
	fmt.Fprintf(&b, "%q: %d rows, columns: %s\n", cut(oneLine(t.Name), 80), len(t.Cells), columnList(t.Columns))
	if from > len(t.Cells) {
		fmt.Fprintf(&b, "No row %d: the table has %d.", from, len(t.Cells))
		return agent.TextResult(b.String()), nil
	}
	to := min(from+count-1, len(t.Cells))
	fmt.Fprintf(&b, "Rows %d to %d:", from, to)
	for n := from; n <= to; n++ {
		var cells []string
		for k, col := range t.Columns {
			cells = append(cells, fmt.Sprintf("%s=%q", col.Name, cut(oneLineAll(t.Cells[n-1][k]), 200)))
		}
		fmt.Fprintf(&b, "\n%d: %s", n, strings.Join(cells, " | "))
	}
	o.note(OrchLine{Kind: OrchRows, Name: t.Name, From: from, To: to})
	return agent.TextResult(b.String()), nil
}

// tableNamed is the table with that id, or that name, which tables do not share.
func (r *Runner) tableNamed(name string) (dataset.Info, bool) {
	list, _ := r.opt.Datasets.List()
	i := slices.IndexFunc(list, func(in dataset.Info) bool { return in.ID == name || in.Name == name })
	if i < 0 {
		return dataset.Info{}, false
	}
	return list[i], true
}

// columnList is a table's columns.
func columnList(cols []dataset.Column) string {
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}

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

// wait follows tasks and batches until one ended or waits for the person, or
// the time passed. Its time is not the orchestrator's: it does not count
// against it.
func (o *orchRun) wait(ctx context.Context, args map[string]any) (agent.AgentToolResult, error) {
	start := time.Now()
	jr := o.jr
	ids := uniqueStrings(argStrings(args, "ids"))
	timeout := time.Duration(min(max(argInt(args, "timeout_ms", defaultWaitMS), minWaitMS), maxWaitMS)) * time.Millisecond
	for _, id := range ids {
		if !o.known(id) {
			return fail("not_found", fmt.Sprintf("No task or batch with id %q.", id)), nil
		}
	}
	if len(ids) == 0 {
		ids = o.running()
	}
	if len(ids) == 0 {
		return agent.TextResult("Nothing of yours runs or waits for its turn."), nil
	}
	baseline := map[string]bool{}
	for _, it := range o.look(ids) {
		baseline[it.id] = it.waiting
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	tick := time.NewTicker(jobTick)
	defer tick.Stop()
	timedOut := false
	var items []waitItem
	for {
		jr.mu.Lock()
		ch := o.changed
		jr.mu.Unlock()
		items = o.look(ids)
		if slices.ContainsFunc(items, func(it waitItem) bool { return it.ended || it.waiting && !baseline[it.id] }) || timedOut {
			break
		}
		select {
		case <-ch:
		case <-tick.C:
		case <-timer.C:
			timedOut = true
		case <-ctx.Done():
			o.waited.Add(int64(time.Since(start)))
			return agent.AgentToolResult{}, ctx.Err()
		}
	}
	res := agent.TextResult(o.waitText(items, timedOut))
	o.waited.Add(int64(time.Since(start)))
	o.note(OrchLine{Kind: OrchWait, Count: len(ids), Seconds: int(time.Since(start).Round(time.Second) / time.Second)})
	return res, nil
}

// known reports whether id is a task of the job, or a batch it proposed.
func (o *orchRun) known(id string) bool {
	jr := o.jr
	jr.mu.Lock()
	task := jr.subIndexLocked(id) >= 0
	jr.mu.Unlock()
	return task || jr.childOf(id) != nil
}

// running are the ids of the tasks that run or wait for their turn, and of
// the batches that run.
func (o *orchRun) running() []string {
	jr := o.jr
	var ids []string
	jr.mu.Lock()
	for _, s := range jr.job.Subs {
		if s.State.pending() || s.State == SubRunning {
			ids = append(ids, s.ID)
		}
	}
	id := jr.job.ID
	jr.mu.Unlock()
	for _, c := range jr.r.children(id) {
		if c.snapshot().State.Live() {
			ids = append(ids, c.job.ID)
		}
	}
	return ids
}

// look is one look at the tasks and batches with those ids.
func (o *orchRun) look(ids []string) []waitItem {
	jr := o.jr
	share := waitShare(len(ids))
	var out []waitItem
	for _, id := range ids {
		jr.mu.Lock()
		i := jr.subIndexLocked(id)
		var it waitItem
		if i >= 0 {
			it = jr.subItemLocked(i)
		}
		jr.mu.Unlock()
		if i < 0 {
			c := jr.childOf(id)
			if c == nil {
				continue
			}
			it = c.lookAt(share, false)
		}
		out = append(out, it)
	}
	return out
}

// subItemLocked is one look at task i. The caller holds jr.mu.
func (jr *jobRun) subItemLocked(i int) waitItem {
	s := jr.job.Subs[i]
	it := waitItem{id: s.ID}
	state := string(s.State)
	if s.End != "" && string(s.End) != state && s.State != SubDone {
		state += " (" + string(s.End) + ")"
	}
	parts := []string{fmt.Sprintf("task %s on %s: %s", s.ID, s.Device, state)}
	if s.Steps > 0 {
		parts = append(parts, fmt.Sprintf("%d steps", s.Steps))
	}
	if s.Cost > 0 {
		parts = append(parts, fmt.Sprintf("US$%.4f", s.Cost))
	}
	if sess := jr.runs[i]; sess != nil {
		if w := sess.Status().App.Waiting; w != "" {
			it.waiting = true
			parts = append(parts, "waiting for the person: "+w)
		}
	}
	it.ended = !s.State.pending() && s.State != SubRunning
	if it.ended {
		it.summary = s.Summary
	}
	it.head = strings.Join(parts, " · ")
	return it
}

// waitText is the answer of a wait: a line for each task or batch, and the
// summary of those that ended, each cut to its share of maxAnswerBytes.
func (o *orchRun) waitText(items []waitItem, timedOut bool) string {
	var b strings.Builder
	if timedOut {
		b.WriteString("Timed out: nothing ended and nothing waits for the person.\n")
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
	if o.jr.totalReached() {
		b.WriteString("The job's total is reached: finish now.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
