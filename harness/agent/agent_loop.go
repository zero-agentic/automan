package agent

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

var errNoEnd = errors.New("agent: the answer ended without its last event")

const notRunText = "error: not_run\nThe task ended before this call finished, so it may not have run. " +
	"Look at the screen before you do anything else."

// run is the state of one Run: its counters, which start anew with each.
type run struct {
	a      *Agent
	ctx    context.Context
	start  time.Time
	steps  int
	tokens int64
	// dollars is the cost of the turns for a priced model.
	dollars float64
	waited  time.Duration
}

func (r *run) elapsed() time.Duration { return time.Since(r.start) - r.waited }

// limit returns the limit the Run has reached, if any. Whether the cost
// is dollars or tokens is the model's now.
func (r *run) limit() Reason {
	l := r.a.cfg.Limits
	priced := r.a.Model().Cost != nil
	switch {
	case l.Steps > 0 && r.steps >= l.Steps:
		return Steps
	case l.Time > 0 && r.elapsed() >= l.Time:
		return Time
	case l.Cost > 0 && priced && r.dollars >= l.Cost,
		l.Cost > 0 && !priced && float64(r.tokens) >= l.Cost*TokensPerDollar:
		return Cost
	}
	return ""
}

// budget is r.ctx cut off when the time limit is reached.
func (r *run) budget() (context.Context, context.CancelFunc) {
	if r.a.cfg.Limits.Time <= 0 {
		return context.WithCancel(r.ctx)
	}
	return context.WithTimeout(r.ctx, r.a.cfg.Limits.Time-r.elapsed())
}

// count counts what a request to m used.
func (r *run) count(m ai.Model, u ai.Usage) {
	r.tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
	if cost, ok := ai.CalculateCost(m, time.Now(), u); ok {
		r.dollars += cost
	}
}

// tool returns the tool of Config.Tools called name.
func (r *run) tool(name string) *Tool {
	for i := range r.a.cfg.Tools {
		if r.a.cfg.Tools[i].Spec.Name == name {
			return &r.a.cfg.Tools[i]
		}
	}
	return nil
}

// keyFor asks Config.Key for the API key, until SetModel gave one.
func (a *Agent) keyFor(ctx context.Context) error {
	a.mu.Lock()
	keyed := a.keyed
	a.mu.Unlock()
	if a.cfg.Key == nil || keyed {
		return nil
	}
	key, err := a.cfg.Key(ctx)
	if err != nil {
		return err
	}
	a.mu.Lock()
	if !a.keyed {
		a.key = key
	}
	a.mu.Unlock()
	return nil
}

// options are the options of the next request. The caller holds a.mu.
func (a *Agent) options() ai.Options {
	return ai.Options{APIKey: a.key, SessionID: a.session, Learned: a.cfg.Learned, Thinking: a.thinking}
}

// check says how the Run ends before a request, nil to go on.
func (r *run) check() *End {
	if err := r.ctx.Err(); err != nil {
		return &End{Reason: Aborted, Err: err}
	}
	if reason := r.limit(); reason != "" {
		return &End{Reason: reason}
	}
	return nil
}

func (r *run) loop(first []Message) End {
	a := r.a
	if err := a.keyFor(r.ctx); err != nil {
		return End{Reason: Failed, Err: err}
	}
	for {
		if end := r.check(); end != nil {
			return *end
		}
		reason := CompactThreshold
		a.mu.Lock()
		if a.compactNext {
			reason, a.compactNext = CompactManual, false
		}
		a.mu.Unlock()
		compacted, err := r.compact(reason)
		if errors.Is(err, ai.ErrOverflow) {
			return End{Reason: Failed, Err: err}
		}
		if end := r.check(); compacted && end != nil {
			return *end
		}
		t, joined, err := r.send(first)
		first = nil
		if end := r.sendEnd(t, err); end != nil {
			// The turn's calls, if it made any, still need an answer.
			if joined {
				r.answerRest(t.ToolCalls())
			}
			return *end
		}
		if calls := t.ToolCalls(); len(calls) > 0 {
			if end, stopped := r.answerCalls(calls); stopped {
				return end
			}
			continue
		}
		// The model wrote to the person.
		if r.queued() {
			continue
		}
		var d Decision
		if a.cfg.FinishTurn != nil {
			d = a.cfg.FinishTurn(r.ctx, &t)
		}
		if d.Stop {
			return End{Reason: Idle}
		}
		if len(d.FollowUp) > 0 {
			r.addTail(d.FollowUp, KindCustom)
			continue
		}
		if m, ok := r.takeFollow(); ok {
			r.addTail([]Message{m}, KindSaid)
			continue
		}
		return End{Reason: Idle}
	}
}

// queued reports whether messages of Steer wait.
func (r *run) queued() bool {
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	return len(r.a.queue) > 0
}

// takeFollow takes the first message of FollowUp; its MessageAdded fires
// with addTail.
func (r *run) takeFollow() (Message, bool) {
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	if len(r.a.follow) == 0 {
		return Message{}, false
	}
	m := r.a.follow[0]
	r.a.follow = r.a.follow[1:]
	return m, true
}

// addTail adds messages to the log, to be sent with the next request; kind
// is the Kind of those that have none.
func (r *run) addTail(ms []Message, kind Kind) {
	if len(ms) == 0 {
		return
	}
	a := r.a
	a.mu.Lock()
	added := make([]Message, len(ms))
	for i, m := range ms {
		if m.Kind == "" {
			m.Kind = kind
		}
		added[i] = a.record(m)
	}
	a.tail = append(a.tail, added...)
	a.mu.Unlock()
	for _, m := range added {
		a.emit(MessageAdded{Message: m})
	}
}

// send composes the next request, makes it and puts the model's turn in
// the conversation (steps 2 to 6 of Run).
func (r *run) send(first []Message) (ai.AssistantMessage, bool, error) {
	a := r.a
	var before []Message
	if a.cfg.BeforeSend != nil {
		before = a.cfg.BeforeSend(r.ctx)
	}
	a.mu.Lock()
	var parts, added []Message
	for _, m := range first {
		if _, ok := a.byID[m.ID]; m.ID != "" && ok {
			parts = append(parts, m)
			continue
		}
		m = a.record(m)
		parts, added = append(parts, m), append(added, m)
	}
	parts = append(parts, a.tail...)
	a.tail = nil
	for _, m := range before {
		if m.Kind == "" {
			m.Kind = KindCustom
		}
		m = a.record(m)
		parts, added = append(parts, m), append(added, m)
	}
	for _, m := range a.queue {
		m = a.record(m)
		parts, added = append(parts, m), append(added, m)
	}
	a.queue = nil
	a.mu.Unlock()
	for _, m := range added {
		a.emit(MessageAdded{Message: m})
	}

	compose := a.cfg.Compose
	if compose == nil {
		compose = join
	}
	var user ai.UserMessage
	if len(parts) == 0 {
		user = compose(nil)
	} else {
		user = compose(slices.Clone(parts))
	}
	ids := make([]string, len(parts))
	for i, p := range parts {
		ids[i] = p.ID
	}

	a.mu.Lock()
	var uid string
	if len(parts) > 0 {
		uid = parts[0].ID
	} else {
		uid = a.nextID()
	}
	a.wire = append(a.wire, user)
	a.ids = append(a.ids, uid)
	a.sends[uid] = ids
	model := a.model
	cleared := a.marked(func() { ai.ClearOld(model, a.wire, a.cfg.Learned) })
	c := ai.Context{SystemPrompt: a.cfg.System, Messages: slices.Clone(a.wire)}
	o := a.options()
	a.mu.Unlock()
	for _, t := range a.cfg.Tools {
		c.Tools = append(c.Tools, t.Spec)
	}
	if len(cleared) > 0 {
		a.emit(Cleared{IDs: cleared})
	}
	a.emit(TurnStart{ID: uid, Parts: ids})

	ctx, cancel := r.budget()
	e := r.stream(ctx, model, c, o)
	cancel()
	if overflowed(e, model) && r.ctx.Err() == nil {
		// Once: the summary makes room, and the request goes again.
		r.spent(model, e)
		e.counted = true
		if compacted, _ := r.compact(CompactOverflow); compacted {
			if reason := r.limit(); reason != "" {
				return e.msg, false, limitReached(reason)
			}
			a.mu.Lock()
			c.Messages = slices.Clone(a.wire)
			a.mu.Unlock()
			ctx, cancel := r.budget()
			e = r.stream(ctx, model, c, o)
			cancel()
		}
	}

	a.mu.Lock()
	var turn Message
	hasTurn := joins(e)
	if hasTurn {
		turn = a.record(Message{Kind: KindAssistant, Message: e.msg})
	}
	a.mu.Unlock()
	if hasTurn {
		a.emit(MessageAdded{Message: turn})
	}
	if !e.counted {
		r.spent(model, e)
	}
	return e.msg, hasTurn, e.err
}

// spent counts what a request to m used and says it ended (TurnEnd), when
// it worked or used tokens.
func (r *run) spent(m ai.Model, e outcome) {
	if e.err != nil && e.msg.Usage == (ai.Usage{}) {
		return
	}
	r.count(m, e.msg.Usage)
	r.a.emit(TurnEnd{Message: e.msg, Err: e.err, Model: m})
}

// overflowed reports whether the answer says the model could not read the
// conversation: an error that says so, or an answer of nothing that its
// input filled.
func overflowed(e outcome, m ai.Model) bool {
	return errors.Is(e.err, ai.ErrOverflow) ||
		ai.IsContextOverflow(e.msg, m.ContextWindow) && (e.err != nil || len(e.msg.Content) == 0)
}

// limitReached is the limit the summary of an overflow reached: the
// request does not go again.
type limitReached Reason

func (l limitReached) Error() string { return "agent: limit reached: " + string(l) }

// outcome is what the last event of an answer says; counted says spent
// was told of it.
type outcome struct {
	msg     ai.AssistantMessage
	err     error
	counted bool
}

// joins reports whether the model's answer joins the conversation: an
// answer that came, unless the model declined without a word.
func joins(e outcome) bool {
	return e.err == nil && (len(e.msg.Content) > 0 || e.msg.StopReason != ai.StopReasonRefused)
}

// stream makes the request and reads its answer, which MessageStart,
// MessageUpdate and MessageEnd tell as it comes. An answer that broke off
// after it began, with an error that may pass, is asked for again, twice
// at most: what it said goes, and a TurnEnd counts what it used.
func (r *run) stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) outcome {
	wait := retryWait
	for try := 0; ; try++ {
		e, began := r.streamOnce(ctx, m, c, o)
		if e.err == nil || !began || try == 2 || ctx.Err() != nil || !transient(e.err) {
			return e
		}
		if e.msg.Usage != (ai.Usage{}) {
			r.count(m, e.msg.Usage)
			r.a.emit(TurnEnd{Message: e.msg, Err: e.err, Model: m})
		}
		select {
		case <-ctx.Done():
			return e
		case <-time.After(wait):
		}
		wait *= 3
	}
}

// retryWait is the wait before an answer that broke off is asked for again.
var retryWait = time.Second

// transient reports whether err may pass when the request goes again.
func transient(err error) bool {
	return errors.Is(err, ai.ErrUnreachable) || errors.Is(err, ai.ErrServer) || errors.Is(err, ai.ErrRate)
}

// streamOnce makes the request once and reads its answer from its last
// event; began says the answer began.
func (r *run) streamOnce(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) (outcome, bool) {
	a := r.a
	began := false
	end := func(e outcome) (outcome, bool) {
		if !began {
			a.emit(MessageStart{Partial: e.msg})
		}
		a.emit(MessageEnd{Message: e.msg})
		return e, began
	}
	for ev := range a.cfg.Stream(ctx, m, c, o) {
		switch ev := ev.(type) {
		case ai.StartEvent:
			began = true
			a.emit(MessageStart{Partial: ev.Partial})
		case ai.DoneEvent:
			return end(outcome{msg: ev.Message})
		case ai.ErrorEvent:
			return end(outcome{msg: ev.Error, err: ev.Err})
		default:
			a.emit(MessageUpdate{Partial: ai.PartialOf(ev), Event: ev})
		}
	}
	return end(outcome{err: errNoEnd})
}

// sendEnd says how the Run ends after a send (step 7), nil to go on.
func (r *run) sendEnd(t ai.AssistantMessage, err error) *End {
	var limited limitReached
	switch {
	case r.ctx.Err() == nil && r.limit() == Time:
		return &End{Reason: Time}
	case err != nil && r.ctx.Err() != nil:
		return &End{Reason: Aborted, Err: r.ctx.Err()}
	case errors.As(err, &limited):
		return &End{Reason: Reason(limited)}
	case err != nil:
		return &End{Reason: Failed, Err: err}
	case t.StopReason == ai.StopReasonRefused:
		return &End{Reason: Refused}
	}
	return nil
}

// pend is one call of a turn, on its way to its answer.
type pend struct {
	call ai.ToolCall
	tool *Tool
	// msg is the answer the loop gave by itself: bad arguments, an unknown
	// tool.
	msg *ai.ToolResultMessage
	// ran says the tool is to run (or has).
	ran bool
	res Result
	// cut says the context was done when the call returned.
	cut bool
}

// answerCalls runs the calls of the model's turn and adds their results to
// the conversation, in the model's order. It reports how the Run ends when
// it does; the calls it did not answer then get their NotRun answer
// (steps 9 to 11 of Run).
func (r *run) answerCalls(calls []ai.ToolCall) (End, bool) {
	ps := make([]pend, len(calls))
	for i, c := range calls {
		ps[i] = pend{call: c, tool: r.tool(c.Name)}
	}
	parallel := !slices.ContainsFunc(ps, func(p pend) bool { return p.tool != nil && p.tool.Sequential })
	var guides []Message
	var n int
	var end End
	var stopped bool
	if parallel {
		n, end, stopped = r.together(ps, &guides)
	} else {
		n, end, stopped = r.inOrder(ps, &guides)
	}
	for _, p := range ps[n:] {
		r.notRun(p.call, p.tool)
	}
	r.addTail(guides, KindCustom)
	return end, stopped
}

// answerRest answers calls that no tool saw, after the Run ended.
func (r *run) answerRest(calls []ai.ToolCall) {
	for _, c := range calls {
		r.notRun(c, r.tool(c.Name))
	}
}

// inOrder runs the calls one after the other. It returns how many are
// answered, and why the Run ends if it does.
func (r *run) inOrder(ps []pend, guides *[]Message) (int, End, bool) {
	for i := range ps {
		if err := r.ctx.Err(); err != nil {
			return i, End{Reason: Aborted, Err: err}, true
		}
		if reason := r.prepare(&ps[i]); reason != "" {
			return i, End{Reason: reason}, true
		}
		if ps[i].ran {
			r.execute(&ps[i])
		}
		if end, stopped := r.settle(&ps[i], guides); stopped {
			return i, end, true
		}
	}
	return len(ps), End{}, false
}

// together runs the calls at the same time, on goroutines of their own;
// everything else, the events and the hooks, stays on the loop's.
func (r *run) together(ps []pend, guides *[]Message) (int, End, bool) {
	upTo, limited := len(ps), End{}
	for i := range ps {
		if err := r.ctx.Err(); err != nil {
			upTo, limited = i, End{Reason: Aborted, Err: err}
			break
		}
		if reason := r.prepare(&ps[i]); reason != "" {
			upTo, limited = i, End{Reason: reason}
			break
		}
	}
	var wg sync.WaitGroup
	for i := range ps[:upTo] {
		if ps[i].ran {
			wg.Add(1)
			go func(p *pend) {
				defer wg.Done()
				r.execute(p)
			}(&ps[i])
		}
	}
	wg.Wait()
	for i := range ps[:upTo] {
		if end, stopped := r.settle(&ps[i], guides); stopped {
			// The calls after it ran, but their results are discarded too.
			for j := i + 1; j < upTo; j++ {
				if ps[j].ran {
					r.waited += ps[j].res.Waited
					r.toolEnd(&ps[j])
				}
			}
			return i, end, true
		}
	}
	return upTo, limited, upTo < len(ps)
}

// prepare decides what becomes of a call before it runs: a reason when a
// limit stops the Run here.
func (r *run) prepare(p *pend) Reason {
	switch {
	case p.call.ArgumentsError != "":
		m := ai.ToolResult(p.call.ID, p.call.Name, "error: invalid_argument\n"+p.call.ArgumentsError, true)
		p.msg = &m
	case p.tool == nil:
		m := ai.ToolResult(p.call.ID, p.call.Name, "error: unknown_tool\nThere is no tool "+p.call.Name+".", true)
		p.msg = &m
	case p.tool.Free:
		p.ran = true
	default:
		if reason := r.limit(); reason != "" {
			return reason
		}
		r.steps++
		r.a.emit(ToolStart{Call: p.call})
		p.ran = true
	}
	return ""
}

// execute runs the tool of p. It touches nothing but p.
func (r *run) execute(p *pend) {
	res, err := p.tool.Run(r.ctx, p.call)
	if err != nil {
		res.Text, res.Images, res.IsError = "error: internal\n"+err.Error(), nil, true
	}
	p.res, p.cut = res, r.ctx.Err() != nil
}

func (r *run) toolEnd(p *pend) {
	if p.tool != nil && !p.tool.Free {
		r.a.emit(ToolEnd{Call: p.call, Result: p.res})
	}
}

// settle adds the result of a call that is done, or says that the Run ends
// here and the call has none: the call's result is discarded.
func (r *run) settle(p *pend, guides *[]Message) (End, bool) {
	if p.msg != nil {
		r.answer(*p.msg)
		return End{}, false
	}
	r.waited += p.res.Waited
	switch {
	case p.cut:
		r.toolEnd(p)
		return End{Reason: Aborted, Err: r.ctx.Err()}, true
	case p.res.Terminate:
		r.toolEnd(p)
		return End{Reason: Terminated}, true
	}
	if r.a.cfg.AfterTool != nil {
		*guides = append(*guides, r.a.cfg.AfterTool(r.ctx, p.call, &p.res)...)
	}
	r.toolEnd(p)
	r.answer(ai.ToolResult(p.call.ID, p.call.Name, p.res.Text, p.res.IsError, p.res.Images...))
	return End{}, false
}

// notRun answers a call that never ran.
func (r *run) notRun(c ai.ToolCall, t *Tool) {
	if t != nil && t.NotRun != "" {
		r.answer(ai.ToolResult(c.ID, c.Name, t.NotRun, false))
		return
	}
	r.answer(ai.ToolResult(c.ID, c.Name, notRunText, true))
}

// answer adds a tool's result to the conversation.
func (r *run) answer(m ai.ToolResultMessage) {
	r.a.mu.Lock()
	added := r.a.record(Message{Kind: KindToolResult, Message: m})
	r.a.mu.Unlock()
	r.a.emit(MessageAdded{Message: added})
}
