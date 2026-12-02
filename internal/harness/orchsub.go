package harness

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// previousMark in a task's words stands for the summary of the task before it
// in a chain.
const previousMark = "{previous}"

// summaryTags keep a task's summary inside the <summary> it is wrapped in.
var summaryTags = tagsOf("summary", "message", "quote", "task", "skill")

// subSpec is a task the orchestrator hands to an operator.
type subSpec struct {
	device, task, agent string
	apps                []string
	readOnly            bool
}

// summaryBlock is a task's summary as the orchestrator, or the next task of a
// chain, reads it: a report written after reading a phone's screen, in a tag
// that nothing in it can end.
func summaryBlock(id, text string) string {
	return fmt.Sprintf("<summary task=%q>\n%s\n</summary>", id, defang(cutBytes(strings.TrimSpace(text), maxSummaryBytes), summaryTags))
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

// subagent hands tasks to operators: one, one on each of several phones, or a
// chain. It validates all of them before it starts any.
func (o *orchRun) subagent(_ context.Context, c llm.Call) (agent.Result, error) {
	jr := o.jr
	mode := argString(c.Args, "mode")
	specs, why := o.subSpecs(c.Args)
	switch {
	case why != "":
		return fail("invalid_argument", why), nil
	case mode != "single" && mode != "parallel" && mode != "chain":
		return fail("invalid_argument", "mode is single, parallel or chain."), nil
	case len(specs) == 0 || len(specs) > maxSubagents:
		return fail("invalid_argument", fmt.Sprintf("Give 1 to %d tasks.", maxSubagents)), nil
	case mode == "single" && len(specs) != 1:
		return fail("invalid_argument", "single is one task."), nil
	}
	devices := make([]string, len(specs))
	for i, s := range specs {
		devices[i] = s.device
	}
	if mode != "chain" {
		for i, d := range devices {
			if slices.Contains(devices[:i], d) {
				return fail("invalid_argument", fmt.Sprintf("Phone %s has two tasks: a phone does one at a time. Use chain for tasks in turn.", d)), nil
			}
		}
	}
	if jr.totalReached() {
		return fail("limit", "The job's total is reached: no more tasks."), nil
	}
	views := jr.r.phoneViews(devices)
	held := jr.r.childPhones(jr.job.ID)
	jr.mu.Lock()
	if why := jr.phonesUsableLocked(devices, views, held); why != "" {
		jr.mu.Unlock()
		return fail("phone_busy", why), nil
	}
	idx := make([]int, len(specs))
	for k, s := range specs {
		jr.job.Subs = append(jr.job.Subs, SubTask{ID: newID(), Name: oneLine(s.task), Row: len(jr.job.Subs) + 1, Attempt: 1,
			Device: s.device, DeviceName: views[s.device].name, State: SubQueued})
		idx[k] = len(jr.job.Subs) - 1
	}
	jr.dirty = true
	ids := make([]string, len(idx))
	for k, i := range idx {
		ids[k] = jr.job.Subs[i].ID
	}
	jr.mu.Unlock()
	if mode == "chain" {
		if !jr.r.goTracked(func() { jr.runChain(o, idx, specs) }) {
			jr.skipSubs(idx, skipClosed)
			return fail("closed", "Automan is closing."), nil
		}
		o.note(subagentName, fmt.Sprintf("chain of %d: %s", len(ids), strings.Join(ids, ", ")))
		return agent.Result{Text: fmt.Sprintf("Started a chain of %d tasks: %s. Each starts when the one before ended done. Follow them with wait.", len(ids), strings.Join(ids, ", "))}, nil
	}
	var lines []string
	for k, i := range idx {
		line := fmt.Sprintf("%s on %s", ids[k], specs[k].device)
		if err := jr.launchSub(i, specs[k], ""); err != nil {
			line += ": could not start: " + err.Error()
		}
		lines = append(lines, line)
	}
	o.note(subagentName, fmt.Sprintf("%s: %s", mode, strings.Join(ids, ", ")))
	return agent.Result{Text: "Started:\n" + strings.Join(lines, "\n") + "\nFollow them with wait."}, nil
}

// subSpecs reads the tasks of a subagent call, and says why one is no good.
func (o *orchRun) subSpecs(args map[string]any) ([]subSpec, string) {
	raw, _ := args["tasks"].([]any)
	if len(raw) > maxSubagents {
		return nil, fmt.Sprintf("Give 1 to %d tasks.", maxSubagents)
	}
	jr := o.jr
	jr.mu.Lock()
	apps, readOnly, phones := slices.Clone(jr.job.Spec.Apps), jr.job.Spec.ReadOnly, slices.Clone(jr.job.Spec.Phones)
	jr.mu.Unlock()
	var out []subSpec
	for i, v := range raw {
		m, _ := v.(map[string]any)
		s := subSpec{device: argString(m, "phone"), task: strings.TrimSpace(argString(m, "task")), agent: argString(m, "agent"),
			apps: argStrings(m, "apps"), readOnly: readOnly}
		if b, ok := m["read_only"].(bool); ok && b {
			s.readOnly = true
		}
		n := i + 1
		switch {
		case !slices.Contains(phones, s.device):
			return nil, fmt.Sprintf("Task %d: %q is not a phone of this job.", n, s.device)
		case s.task == "":
			return nil, fmt.Sprintf("Task %d has no words.", n)
		case utf8.RuneCountInString(s.task) > maxTaskText:
			return nil, fmt.Sprintf("Task %d is over %d characters.", n, maxTaskText)
		case slices.ContainsFunc(s.apps, func(a string) bool { return len(apps) > 0 && !slices.Contains(apps, a) }):
			return nil, fmt.Sprintf("Task %d names an app the job does not allow.", n)
		}
		if len(s.apps) == 0 {
			s.apps = slices.Clone(apps)
		}
		if s.agent != "" {
			if def, err := jr.r.opt.Definitions.load(s.agent); err != nil || def.Kind != KindOperator {
				return nil, fmt.Sprintf("Task %d: no agent named %q.", n, s.agent)
			}
		}
		out = append(out, s)
	}
	return out, ""
}

// totalReached reports whether the job spent its total, if it has one.
func (jr *jobRun) totalReached() bool {
	jr.mu.Lock()
	total := jr.job.Spec.Total
	jr.mu.Unlock()
	return total > 0 && jr.spent() >= total
}

// phonesUsableLocked says why a phone cannot take a task now: it left the
// job, is in a batch that runs, is away, is busy with something of its own,
// or has a task of the orchestrator's that has not ended, one that waits for
// its turn included. The caller holds jr.mu.
func (jr *jobRun) phonesUsableLocked(devices []string, views map[string]phoneView, held map[string]string) string {
	for _, d := range devices {
		v := views[d]
		switch {
		case jr.out[d]:
			return fmt.Sprintf("Phone %s left the job: the person stopped a task on it, or you cancelled one.", d)
		case held[d] != "":
			return fmt.Sprintf("Phone %s is in the batch %s.", d, held[d])
		case v.away:
			return fmt.Sprintf("Phone %s is offline, paused or needs setup.", d)
		case slices.ContainsFunc(jr.job.Subs, func(s SubTask) bool { return s.Device == d && (s.State == SubQueued || s.State == SubRunning) }):
			return fmt.Sprintf("Phone %s has a task of yours that has not ended.", d)
		case !v.ready:
			return fmt.Sprintf("Phone %s is busy: it is not idle, or has a task of the person's.", d)
		}
	}
	return ""
}

// launchSub starts the operator of the queued task i, with the summary of the
// task before it in a chain. A task that does not start ends failed, and the
// error is returned.
func (jr *jobRun) launchSub(i int, s subSpec, previous string) error {
	r := jr.r
	jr.mu.Lock()
	sub := jr.job.Subs[i]
	if sub.State != SubQueued || jr.stopping || !jr.job.State.Live() {
		jr.mu.Unlock()
		return errors.New("the job was stopped")
	}
	cfg, limits, job := jr.job.Config, jr.job.Spec.PerRow, jr.job.ID
	jr.mu.Unlock()
	cfg.Agent = s.agent
	if previous == "" {
		previous = "(there is no task before this one)"
	}
	words := strings.ReplaceAll(s.task, previousMark, previous)
	ref := &jobRef{id: job, row: sub.Row, name: sub.Name, limits: limits, intro: fromAgent(orchestratorName), task: sub.ID}
	ru, err := r.start(cfg, Request{Device: sub.Device, Task: words, Apps: s.apps, ReadOnly: s.readOnly, job: ref})
	jr.mu.Lock()
	cut := false
	// A stop that came while the task started has not seen it: it ends it.
	defer func() {
		if cut {
			if r.opt.Phones != nil {
				r.opt.Phones.Stop(sub.Device)
			}
			ru.stop()
		}
	}()
	defer jr.mu.Unlock()
	now := time.Now()
	sp := &jr.job.Subs[i]
	switch {
	case errors.Is(err, ErrClosed):
		return err
	case err != nil:
		if errors.Is(err, ErrBusy) {
			err = errors.New("the phone took a task of its own")
		}
		sp.State, sp.End, sp.Summary, sp.Started, sp.Ended = SubFailed, Error, "Could not start: "+err.Error(), now, now
		jr.dirty = true
		jr.bumpLocked()
		return err
	}
	sp.State, sp.Started = SubRunning, now
	jr.runs[i] = ru
	jr.dirty, cut = true, jr.stopping || !jr.job.State.Live()
	jr.bumpLocked()
	if !r.goTracked(func() { jr.watch(i, ru) }) {
		return ErrClosed
	}
	return nil
}

// runChain hands out the tasks idx one after the other, each when the one
// before ended done, with that one's summary.
func (jr *jobRun) runChain(o *orchRun, idx []int, specs []subSpec) {
	previous := ""
	for k, i := range idx {
		if o.ctx.Err() == nil {
			if err := jr.launchSub(i, specs[k], previous); err == nil {
				sub, ok := jr.awaitSub(o, i)
				if ok && sub.State == SubDone {
					previous = summaryBlock(sub.ID, sub.Summary)
					continue
				}
			}
		}
		if jr.r.ctx.Err() != nil {
			// Automan is closing: the rest stays queued, and the next start skips it.
			return
		}
		why := skipChain
		if o.ctx.Err() != nil {
			why = skipEnded
		}
		jr.skipSubs(idx[k+1:], why)
		return
	}
}

// awaitSub waits until task i has ended; false when the orchestrator's run
// ended first.
func (jr *jobRun) awaitSub(o *orchRun, i int) (SubTask, bool) {
	for {
		jr.mu.Lock()
		sub, ch := jr.job.Subs[i], o.changed
		jr.mu.Unlock()
		if sub.State != SubQueued && sub.State != SubRunning {
			return sub, true
		}
		select {
		case <-ch:
		case <-o.ctx.Done():
			return sub, false
		}
	}
}

// skipSubs skips the tasks idx that have not started.
func (jr *jobRun) skipSubs(idx []int, why string) {
	now := time.Now()
	jr.mu.Lock()
	for _, i := range idx {
		if s := &jr.job.Subs[i]; s.State == SubQueued {
			s.State, s.Summary, s.Ended = SubSkipped, why, now
		}
	}
	jr.dirty = true
	jr.bumpLocked()
	jr.mu.Unlock()
	jr.save()
}

// subIndexLocked is the place of the task with that id in the job's tasks, -1 when
// there is none. The caller holds jr.mu.
func (jr *jobRun) subIndexLocked(id string) int {
	return slices.IndexFunc(jr.job.Subs, func(s SubTask) bool { return s.ID == id })
}

// cancelTask stops a task, or one that waits for its turn, or a batch.
func (o *orchRun) cancelTask(_ context.Context, c llm.Call) (agent.Result, error) {
	jr := o.jr
	id := argString(c.Args, "id")
	jr.mu.Lock()
	i := jr.subIndexLocked(id)
	if i < 0 {
		jr.mu.Unlock()
		c := jr.childOf(id)
		if c == nil {
			return fail("not_found", fmt.Sprintf("No task or batch with id %q.", id)), nil
		}
		if st := c.snapshot().State; !st.Live() && st != JobProposed {
			return fail("not_running", fmt.Sprintf("Batch %s ended already (%s).", id, st)), nil
		}
		c.stop()
		o.note(cancelName, id)
		return agent.Result{Text: "Stopped batch " + id + "."}, nil
	}
	sub, ru := jr.job.Subs[i], jr.runs[i]
	switch sub.State {
	case SubQueued:
		s := &jr.job.Subs[i]
		s.State, s.Summary, s.Ended = SubStopped, "Cancelled before it started.", time.Now()
		jr.dirty = true
		jr.bumpLocked()
		jr.mu.Unlock()
		o.note(cancelName, id)
		return agent.Result{Text: "Cancelled " + id + ": it had not started."}, nil
	case SubRunning:
		jr.mu.Unlock()
		// The gateway's task first, as a Stop does.
		if jr.r.opt.Phones != nil {
			jr.r.opt.Phones.Stop(sub.Device)
		}
		ru.stop()
		o.note(cancelName, id)
		return agent.Result{Text: "Stopping " + id + ": wait shows when it ended."}, nil
	}
	jr.mu.Unlock()
	return fail("not_running", fmt.Sprintf("Task %s ended already (%s).", id, sub.State)), nil
}

// steer sends a running task a message from the orchestrator.
func (o *orchRun) steer(_ context.Context, c llm.Call) (agent.Result, error) {
	jr := o.jr
	id, text := argString(c.Args, "id"), strings.TrimSpace(argString(c.Args, "message"))
	switch {
	case text == "":
		return fail("invalid_argument", "message is empty."), nil
	case utf8.RuneCountInString(text) > maxTaskText:
		return fail("invalid_argument", fmt.Sprintf("message is over %d characters.", maxTaskText)), nil
	}
	jr.mu.Lock()
	i := jr.subIndexLocked(id)
	var ru *run
	if i >= 0 {
		ru = jr.runs[i]
	}
	jr.mu.Unlock()
	switch {
	case i < 0:
		return fail("not_found", fmt.Sprintf("No task with id %q.", id)), nil
	case ru == nil:
		return fail("not_running", fmt.Sprintf("Task %s is not running.", id)), nil
	}
	if _, err := ru.steer(defang(text, quoteTags), orchestratorName); err != nil {
		return fail("not_running", fmt.Sprintf("Task %s is not running.", id)), nil
	}
	o.note(steerName, id+": "+text)
	return agent.Result{Text: "Sent. " + id + " reads it with its next step."}, nil
}
