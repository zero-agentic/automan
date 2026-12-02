package harness

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/secret"
)

// tools makes the agent's tools of specs. Every one is Sequential: the calls
// of a turn run in the model's order, so that a wait sees the tasks a
// subagent before it started. finish and skill are not steps.
func (o *orchRun) tools(specs []llm.Tool) []agent.Tool {
	run := map[string]func(context.Context, llm.Call) (agent.Result, error){
		phonesName: o.phones, rowsName: o.rows, subagentName: o.subagent, batchName: o.batch,
		waitName: o.wait, steerName: o.steer, cancelName: o.cancelTask, skillName: o.skill, finishName: o.finish,
	}
	out := make([]agent.Tool, len(specs))
	for i, spec := range specs {
		f := run[spec.Name]
		t := agent.Tool{Spec: spec, Sequential: true, Run: func(ctx context.Context, c llm.Call) (agent.Result, error) {
			res, err := f(ctx, c)
			o.jr.save()
			return res, err
		}}
		switch spec.Name {
		case finishName:
			t.Free, t.NotRun = true, finishNotRun
		case skillName:
			t.Free = true
		}
		out[i] = t
	}
	return out
}

// fail is a tool's error result, in the form the operators' tools use.
func fail(code, message string) agent.Result {
	return agent.Result{Text: "error: " + code + "\n" + message, IsError: true}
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
func (o *orchRun) skill(_ context.Context, c llm.Call) (agent.Result, error) {
	r := answerSkill(o.skills, c)
	return agent.Result{Text: r, IsError: strings.HasPrefix(r, "error: ")}, nil
}

// finish ends the job with the orchestrator's own outcome and summary.
func (o *orchRun) finish(_ context.Context, c llm.Call) (agent.Result, error) {
	end := Failed
	if strings.EqualFold(argString(c.Args, "outcome"), "done") {
		end = Done
	}
	summary := argString(c.Args, "summary")
	o.finished = &finished{end: end, summary: summary}
	o.note(finishName, string(end)+": "+summary)
	return agent.Result{Terminate: true}, nil
}

// phones lists the job's phones and what each does.
func (o *orchRun) phones(_ context.Context, c llm.Call) (agent.Result, error) {
	jr := o.jr
	filter := strings.ToLower(argString(c.Args, "filter"))
	jr.mu.Lock()
	devices := slices.Clone(jr.job.Spec.Phones)
	jr.mu.Unlock()
	views := jr.r.phoneViews(devices)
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
		i := slices.IndexFunc(jr.job.Subs, func(s SubTask) bool { return s.Device == d && (s.State == SubQueued || s.State == SubRunning) })
		state := "busy"
		switch {
		case jr.out[d]:
			state = "left"
		case i >= 0:
			state = "working on task " + jr.job.Subs[i].ID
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
		return agent.Result{Text: "No phone matches."}, nil
	}
	o.note(phonesName, fmt.Sprintf("%d phones", len(lines)))
	return agent.Result{Text: "Phones of this job (device id · name · system · state):\n" + strings.Join(lines, "\n")}, nil
}

// rows lists the person's tables, or reads rows of one: a secret column is
// its name with a lock, never its values.
func (o *orchRun) rows(_ context.Context, c llm.Call) (agent.Result, error) {
	store := o.jr.r.opt.Datasets
	list, _ := store.List()
	name := argString(c.Args, "dataset")
	if name == "" {
		if len(list) == 0 {
			return agent.Result{Text: "The person has no tables."}, nil
		}
		var lines []string
		for _, in := range list {
			lines = append(lines, fmt.Sprintf("- %s · %q · %d rows · columns: %s", in.ID, cut(oneLine(in.Name), 80), in.Rows, columnList(in.Columns)))
		}
		return agent.Result{Text: "Tables:\n" + strings.Join(lines, "\n")}, nil
	}
	var found []dataset.Info
	for _, in := range list {
		if in.ID == name || in.Name == name {
			found = append(found, in)
		}
	}
	switch len(found) {
	case 0:
		return fail("not_found", fmt.Sprintf("No table %q. Call rows without dataset to list them.", name)), nil
	case 1:
	default:
		return fail("ambiguous", fmt.Sprintf("More than one table is named %q: use its id.", name)), nil
	}
	t, err := store.Get(found[0].ID)
	if err != nil {
		return fail("internal", err.Error()), nil
	}
	from := max(argInt(c.Args, "from", 1), 1)
	count := min(max(argInt(c.Args, "count", 20), 1), maxRowsAtOnce)
	var b strings.Builder
	fmt.Fprintf(&b, "%q: %d rows, columns: %s\n", cut(oneLine(t.Name), 80), len(t.Cells), columnList(t.Columns))
	if from > len(t.Cells) {
		fmt.Fprintf(&b, "No row %d: the table has %d.", from, len(t.Cells))
		return agent.Result{Text: b.String()}, nil
	}
	to := min(from+count-1, len(t.Cells))
	fmt.Fprintf(&b, "Rows %d to %d:", from, to)
	for n := from; n <= to; n++ {
		var cells []string
		for k, col := range t.Columns {
			cell := t.Cells[n-1][k]
			if col.Kind == dataset.KindSecret {
				if cell != "" {
					cell = secret.NewValue(col.Name, "").Mask()
				}
			} else {
				cell = cut(oneLineAll(cell), 200)
			}
			cells = append(cells, fmt.Sprintf("%s=%q", col.Name, cell))
		}
		fmt.Fprintf(&b, "\n%d: %s", n, strings.Join(cells, " | "))
	}
	o.note(rowsName, fmt.Sprintf("%s %d to %d", t.Name, from, to))
	return agent.Result{Text: b.String()}, nil
}

// columnList is a table's columns, a secret one with a lock.
func columnList(cols []dataset.Column) string {
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name
		if c.Kind == dataset.KindSecret {
			names[i] = secret.NewValue(c.Name, "").Mask()
		}
	}
	return strings.Join(names, ", ")
}

// waitItem is a task a wait follows, as one look at it shows.
type waitItem struct {
	id      string
	ended   bool
	waiting bool
	head    string
	summary string
}

// wait follows tasks until one ended or waits for the person, or the time
// passed. Its time is not the orchestrator's: it does not count against it.
func (o *orchRun) wait(ctx context.Context, c llm.Call) (agent.Result, error) {
	start := time.Now()
	jr := o.jr
	ids := uniqueStrings(argStrings(c.Args, "ids"))
	timeout := time.Duration(min(max(argInt(c.Args, "timeout_ms", defaultWaitMS), minWaitMS), maxWaitMS)) * time.Millisecond
	jr.mu.Lock()
	for _, id := range ids {
		if jr.subIndexLocked(id) < 0 {
			jr.mu.Unlock()
			return fail("not_found", fmt.Sprintf("No task with id %q.", id)), nil
		}
	}
	if len(ids) == 0 {
		for _, s := range jr.job.Subs {
			if s.State == SubQueued || s.State == SubRunning {
				ids = append(ids, s.ID)
			}
		}
	}
	jr.mu.Unlock()
	if len(ids) == 0 {
		return agent.Result{Text: "No task of yours runs or waits for its turn."}, nil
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
			return agent.Result{Waited: time.Since(start)}, ctx.Err()
		}
	}
	res := agent.Result{Text: o.waitText(items, timedOut), Waited: time.Since(start)}
	o.note(waitName, fmt.Sprintf("%d tasks, %s", len(ids), time.Since(start).Round(time.Second)))
	return res, nil
}

// look is one look at the tasks with those ids.
func (o *orchRun) look(ids []string) []waitItem {
	jr := o.jr
	jr.mu.Lock()
	defer jr.mu.Unlock()
	var out []waitItem
	for _, id := range ids {
		i := jr.subIndexLocked(id)
		if i < 0 {
			continue
		}
		s := jr.job.Subs[i]
		it := waitItem{id: id}
		state := string(s.State)
		if s.End != "" && string(s.End) != state && s.State != SubDone {
			state += " (" + string(s.End) + ")"
		}
		parts := []string{fmt.Sprintf("task %s on %s: %s", id, s.Device, state)}
		if s.Steps > 0 {
			parts = append(parts, fmt.Sprintf("%d steps", s.Steps))
		}
		if s.Cost > 0 {
			parts = append(parts, fmt.Sprintf("US$%.4f", s.Cost))
		}
		if ru := jr.runs[i]; ru != nil {
			if w := ru.status().Waiting; w != "" {
				it.waiting = true
				parts = append(parts, "waiting for the person: "+w)
			}
		}
		it.ended = s.State != SubQueued && s.State != SubRunning
		if it.ended {
			it.summary = s.Summary
		}
		it.head = strings.Join(parts, " · ")
		out = append(out, it)
	}
	return out
}

// waitText is the answer of a wait: a line for each task, and the summary of
// those that ended, each cut to its share of maxWaitBytes.
func (o *orchRun) waitText(items []waitItem, timedOut bool) string {
	var b strings.Builder
	if timedOut {
		b.WriteString("Timed out: nothing ended and nothing waits for the person.\n")
	}
	share := min(maxSummaryBytes, max(maxWaitBytes/max(len(items), 1)-512, 256))
	for _, it := range items {
		b.WriteString(it.head + "\n")
		if it.summary != "" {
			b.WriteString(summaryBlock(it.id, cutBytes(it.summary, share)) + "\n")
		}
	}
	if o.jr.totalReached() {
		b.WriteString("The job's total is reached: finish now.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
