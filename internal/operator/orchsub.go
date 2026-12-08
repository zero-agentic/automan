package operator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
)

// previousMark in a task's words stands for the summary of the task before it
// in a chain.
const previousMark = "{previous}"

// summaryTags keep a task's summary inside the <summary> it is wrapped in.
var summaryTags = tagsOf("summary", "message", "quote", "task", "skill")

// summaryBlock is a task's summary as the orchestrator, or the next task of a
// chain, reads it: a report written after reading a phone's screen, in a tag
// that nothing in it can end, at most limit bytes long. It is made harmless
// first and cut after, for making it harmless makes it longer.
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

// subagent hands tasks to operators: one, one on each of several phones, or a
// chain. It validates all of them before it starts any. A task whose phone is
// busy waits for it, ahead of the jobs' rows.
func (o *orchRun) subagent(_ context.Context, c ai.ToolCall) (agent.Result, error) {
	jr := o.jr
	mode := argString(c.Arguments, "mode")
	orders, devices, why := o.subOrders(c.Arguments)
	switch {
	case why != "":
		return fail("invalid_argument", why), nil
	case mode != "single" && mode != "parallel" && mode != "chain":
		return fail("invalid_argument", "mode is single, parallel or chain."), nil
	case len(orders) == 0 || len(orders) > maxSubagents:
		return fail("invalid_argument", fmt.Sprintf("Give 1 to %d tasks.", maxSubagents)), nil
	case mode == "single" && len(orders) != 1:
		return fail("invalid_argument", "single is one task."), nil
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
	views := jr.r.phoneViews(devices, "")
	jr.mu.Lock()
	if why := jr.phonesUsableLocked(devices, views); why != "" {
		jr.mu.Unlock()
		return fail("phone_busy", why), nil
	}
	idx := make([]int, len(orders))
	ids := make([]string, len(orders))
	for k := range orders {
		sub := SubTask{ID: newID(), Name: oneLine(orders[k].Task), Row: jr.job.rowCount() + 1, Attempt: 1,
			Device: devices[k], DeviceName: views[devices[k]].name, State: SubQueued, Order: &orders[k]}
		jr.job.Subs = append(jr.job.Subs, sub)
		idx[k], ids[k] = len(jr.job.Subs)-1, sub.ID
	}
	jr.dirty = true
	jr.mu.Unlock()
	if mode == "chain" {
		if !jr.r.goTracked(func() { jr.runChain(o, idx) }) {
			jr.skipSubs(idx, skipClosed)
			return fail("closed", "Automan is closing."), nil
		}
		o.note(OrchLine{Kind: OrchSubagent, Mode: mode, Count: len(ids), IDs: ids})
		return agent.Result{Text: fmt.Sprintf("Started a chain of %d tasks: %s. Each starts when the one before ended done. Follow them with wait.", len(ids), strings.Join(ids, ", "))}, nil
	}
	var lines []string
	for k, i := range idx {
		line := fmt.Sprintf("%s on %s", ids[k], devices[k])
		switch started, err := jr.trySub(i, ""); {
		case err != nil:
			line += ": could not start: " + err.Error()
		case !started:
			if !jr.r.goTracked(func() { jr.launchSub(o.ctx, i, "") }) {
				jr.skipSubs([]int{i}, skipClosed)
				line += ": could not start: Automan is closing"
			} else {
				line += ": waits for the phone, which is busy"
			}
		}
		lines = append(lines, line)
	}
	o.note(OrchLine{Kind: OrchSubagent, Mode: mode, Count: len(ids), IDs: ids})
	return agent.Result{Text: "Started:\n" + strings.Join(lines, "\n") + "\nFollow them with wait."}, nil
}

// subOrders reads the tasks of a subagent call, with their phones, and says
// why one is no good.
func (o *orchRun) subOrders(args map[string]any) ([]Order, []string, string) {
	raw, _ := args["tasks"].([]any)
	if len(raw) > maxSubagents {
		return nil, nil, fmt.Sprintf("Give 1 to %d tasks.", maxSubagents)
	}
	jr := o.jr
	jr.mu.Lock()
	apps, phones := slices.Clone(jr.job.Spec.Apps), planPhones(jr.job.Proposal)
	jr.mu.Unlock()
	var out []Order
	var devices []string
	for i, v := range raw {
		m, _ := v.(map[string]any)
		device := argString(m, "phone")
		s := Order{Task: strings.TrimSpace(argString(m, "task")), Agent: argString(m, "agent"), Apps: argStrings(m, "apps")}
		s.ReadOnly, _ = m["read_only"].(bool)
		n := i + 1
		switch {
		case !slices.Contains(phones, device):
			return nil, nil, fmt.Sprintf("Task %d: %q is not a phone of the plan.", n, device)
		case s.Task == "":
			return nil, nil, fmt.Sprintf("Task %d has no words.", n)
		case utf8.RuneCountInString(s.Task) > maxTaskText:
			return nil, nil, fmt.Sprintf("Task %d is over %d characters.", n, maxTaskText)
		case slices.ContainsFunc(s.Apps, func(a string) bool { return len(apps) > 0 && !slices.Contains(apps, a) }):
			return nil, nil, fmt.Sprintf("Task %d names an app the job does not allow.", n)
		}
		if len(s.Apps) == 0 {
			s.Apps = slices.Clone(apps)
		}
		if s.Agent != "" {
			if def, err := jr.r.opt.Definitions.load(s.Agent); err != nil || def.Kind != KindOperator {
				return nil, nil, fmt.Sprintf("Task %d: no agent named %q.", n, s.Agent)
			}
		}
		out = append(out, s)
		devices = append(devices, device)
	}
	return out, devices, ""
}

// totalReached reports whether the job spent its total, if it has one.
func (jr *jobRun) totalReached() bool {
	jr.mu.Lock()
	total := jr.job.Spec.Total
	jr.mu.Unlock()
	return total > 0 && jr.spent() >= total
}

// phonesUsableLocked says why a phone cannot take a task: it left the job,
// is away, or has a task of the orchestrator's that has not ended, one that
// waits for it included. A busy phone takes the task once it is free. The
// caller holds jr.mu.
func (jr *jobRun) phonesUsableLocked(devices []string, views map[string]phoneView) string {
	for _, d := range devices {
		switch {
		case jr.job.isOut(d):
			return fmt.Sprintf("Phone %s left the job: the person stopped a task on it, or you cancelled one.", d)
		case views[d].away:
			return fmt.Sprintf("Phone %s is offline, paused or needs setup.", d)
		case slices.ContainsFunc(jr.job.Subs, func(s SubTask) bool { return s.Device == d && (s.State.pending() || s.State == SubRunning) }):
			return fmt.Sprintf("Phone %s has a task of yours that has not ended.", d)
		}
	}
	return ""
}

// trySub starts task i when its phone is free for it now, with the summary
// of the task before it in a chain; false leaves it queued. A task of a
// paused job leaves the phone's queue, and asks again once the job goes on.
// A task that does not start ends failed, and the error is returned.
func (jr *jobRun) trySub(i int, previous string) (bool, error) {
	jr.mu.Lock()
	sub := jr.job.Subs[i].clone()
	ok := sub.State.pending() && !jr.stopping && jr.job.State == JobRunning
	if s := &jr.job.Subs[i]; s.State == SubWaiting && !ok {
		s.State, jr.dirty = SubQueued, true
		jr.bumpLocked()
	}
	jr.mu.Unlock()
	if !ok {
		jr.r.release(sub.Device, sub.ID)
		return false, nil
	}
	r := jr.r
	r.mu.Lock()
	claimed := r.claimLocked(sub.Device, sub.ID, true)
	r.mu.Unlock()
	if !claimed {
		jr.mu.Lock()
		if s := &jr.job.Subs[i]; s.State == SubQueued {
			s.State, jr.dirty = SubWaiting, true
			jr.bumpLocked()
		}
		jr.mu.Unlock()
		return false, nil
	}
	err := jr.startSub(i, sub, previous)
	if err != nil {
		r.release(sub.Device, sub.ID)
	}
	return true, err
}

// startSub starts the operator of task i, whose phone it claimed.
func (jr *jobRun) startSub(i int, sub SubTask, previous string) error {
	jr.mu.Lock()
	if s := jr.job.Subs[i]; !s.State.pending() || jr.stopping || jr.job.State != JobRunning {
		jr.mu.Unlock()
		return errors.New("the job was stopped")
	}
	cfg, limits, job, mode, outputs := jr.job.Config, jr.job.Spec.PerRow, jr.job.ID, jr.job.Spec.Mode, slices.Clone(jr.job.Spec.Outputs)
	if previous == "" {
		previous = "(there is no task before this one)"
	}
	// The words as given, which a retry gives again.
	order := jr.job.Subs[i].Order
	order.Task = strings.ReplaceAll(order.Task, previousMark, previous)
	words, apps, readOnly := order.Task, slices.Clone(order.Apps), order.ReadOnly
	cfg.Agent = order.Agent
	jr.mu.Unlock()
	ref := &jobRef{id: job, row: sub.Row, name: sub.Name, limits: limits, intro: fromAgent(orchestratorName), task: sub.ID, claim: sub.ID, outputs: outputs}
	req := Request{Device: sub.Device, Task: words, Apps: apps, ReadOnly: readOnly, Mode: mode, job: ref}
	err := jr.startAttempt(i, cfg, req, sub.DeviceName, func() bool { return jr.stopping || !jr.job.State.Live() })
	if errors.Is(err, ErrBusy) {
		err = errors.New("the phone took a task of its own")
		jr.mu.Lock()
		jr.failLocked(i, sub.Device, sub.DeviceName, "Could not start: "+err.Error())
		jr.mu.Unlock()
	}
	return err
}

// launchSub starts task i once its phone is free for it, waiting until then,
// with the summary of the task before it in a chain. It gives up when ctx
// is done, or the task is cancelled or the job stopped meanwhile.
func (jr *jobRun) launchSub(ctx context.Context, i int, previous string) error {
	t := time.NewTicker(jobTick)
	defer t.Stop()
	for {
		started, err := jr.trySub(i, previous)
		if started || err != nil {
			return err
		}
		jr.mu.Lock()
		sub := jr.job.Subs[i]
		gone := !sub.State.pending() || jr.stopping || !jr.job.State.Live()
		stopping := jr.stopping
		jr.mu.Unlock()
		if gone {
			jr.r.release(sub.Device, sub.ID)
			why := skipEnded
			if stopping {
				why = skipStopped
			}
			jr.skipSubs([]int{i}, why)
			return errors.New("the job was stopped")
		}
		select {
		case <-ctx.Done():
			jr.r.release(sub.Device, sub.ID)
			return ctx.Err()
		case <-t.C:
		}
	}
}

// runChain hands out the tasks idx one after the other, each when the one
// before ended done, with that one's summary.
func (jr *jobRun) runChain(o *orchRun, idx []int) {
	previous := ""
	for k, i := range idx {
		if o.ctx.Err() == nil {
			if err := jr.launchSub(o.ctx, i, previous); err == nil {
				sub, ok := jr.awaitSub(o, i)
				if ok && sub.State == SubDone {
					previous = summaryBlock(sub.ID, sub.Summary, maxSummaryBytes)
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
		if !sub.State.pending() && sub.State != SubRunning {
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
		if s := &jr.job.Subs[i]; s.State.pending() {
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
func (o *orchRun) cancelTask(_ context.Context, c ai.ToolCall) (agent.Result, error) {
	jr := o.jr
	id := argString(c.Arguments, "id")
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
		o.note(OrchLine{Kind: OrchCancel, IDs: []string{id}})
		return agent.Result{Text: "Stopped batch " + id + "."}, nil
	}
	sub, sess := jr.job.Subs[i], jr.runs[i]
	switch {
	case sub.State.pending():
		s := &jr.job.Subs[i]
		s.State, s.Summary, s.Ended = SubStopped, "Cancelled before it started.", time.Now()
		jr.dirty = true
		jr.bumpLocked()
		jr.mu.Unlock()
		jr.r.release(sub.Device, sub.ID)
		o.note(OrchLine{Kind: OrchCancel, IDs: []string{id}})
		return agent.Result{Text: "Cancelled " + id + ": it had not started."}, nil
	case sub.State == SubRunning:
		jr.mu.Unlock()
		// The gateway's task first, as a Stop does.
		if jr.r.opt.Phones != nil {
			jr.r.opt.Phones.Stop(sub.Device)
		}
		sess.Stop()
		o.note(OrchLine{Kind: OrchCancel, IDs: []string{id}})
		return agent.Result{Text: "Stopping " + id + ": wait shows when it ended."}, nil
	}
	jr.mu.Unlock()
	return fail("not_running", fmt.Sprintf("Task %s ended already (%s).", id, sub.State)), nil
}

// steer sends a running task a message from the orchestrator.
func (o *orchRun) steer(_ context.Context, c ai.ToolCall) (agent.Result, error) {
	jr := o.jr
	id, text := argString(c.Arguments, "id"), strings.TrimSpace(argString(c.Arguments, "message"))
	switch {
	case text == "":
		return fail("invalid_argument", "message is empty."), nil
	case utf8.RuneCountInString(text) > maxTaskText:
		return fail("invalid_argument", fmt.Sprintf("message is over %d characters.", maxTaskText)), nil
	}
	jr.mu.Lock()
	i := jr.subIndexLocked(id)
	var sess *conversation
	if i >= 0 {
		sess = jr.runs[i]
	}
	jr.mu.Unlock()
	switch {
	case i < 0:
		return fail("not_found", fmt.Sprintf("No task with id %q.", id)), nil
	case sess == nil:
		return fail("not_running", fmt.Sprintf("Task %s is not running.", id)), nil
	}
	if _, err := sess.Steer(runtime.Message{From: orchestratorName, Text: defang(text, quoteTags)}); err != nil {
		return fail("not_running", fmt.Sprintf("Task %s is not running.", id)), nil
	}
	o.note(OrchLine{Kind: OrchSteer, IDs: []string{id}, Text: text})
	return agent.Result{Text: "Sent. " + id + " reads it with its next step."}, nil
}

// retryPlanned gives the tasks of the rows again, as they were given, each
// once its phone is free. A planned job that ended runs again until they
// have ended. The caller holds jr.goOn.
func (jr *jobRun) retryPlanned(rows []int) error {
	jr.mu.Lock()
	state, err := jr.retryStateLocked(rows)
	if err != nil {
		jr.mu.Unlock()
		return err
	}
	from := len(jr.job.Subs)
	jr.requeueLocked(func(s SubTask) bool { return slices.Contains(rows, s.Row) && s.Order != nil && s.Device != "" })
	added := len(jr.job.Subs) - from
	if added < len(rows) {
		jr.job.Subs = jr.job.Subs[:from]
		jr.mu.Unlock()
		return ErrRowState
	}
	var idx []int
	for i := from; i < len(jr.job.Subs); i++ {
		jr.job.Subs[i].ID = newID()
		idx = append(idx, i)
	}
	jr.reopenLocked()
	jr.dirty = true
	jr.mu.Unlock()
	jr.save()
	ok := jr.r.goTracked(func() {
		for _, i := range idx {
			if !jr.r.goTracked(func() { jr.launchSub(jr.r.ctx, i, "") }) {
				return
			}
		}
		if !state.Live() {
			jr.endRetried()
		}
	})
	if !ok {
		return ErrClosed
	}
	jr.r.notify()
	return nil
}

// endRetried ends a planned job that runs again for its retried tasks, once
// none waits or runs, as they ended.
func (jr *jobRun) endRetried() {
	t := time.NewTicker(jobTick)
	defer t.Stop()
	for {
		jr.mu.Lock()
		busy := len(jr.runs) > 0 || slices.ContainsFunc(jr.job.Subs, func(s SubTask) bool { return s.State.pending() || s.State == SubRunning })
		if !busy && jr.job.State.Live() && jr.orch == nil {
			jr.job.State, jr.job.Ended = finalState(0, jr.job.Subs, jr.stopping), time.Now()
			jr.dirty = true
		}
		jr.mu.Unlock()
		if !busy {
			jr.save()
			jr.r.notify()
			return
		}
		select {
		case <-jr.r.ctx.Done():
			return
		case <-t.C:
		}
	}
}
