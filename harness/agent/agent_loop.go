package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

var errNoEnd = errors.New("agent: the answer ended without its last event")

// run is the state of one Run.
type run struct {
	a   *Agent
	ctx context.Context
	// from is where the Run's messages begin in the log; results are the
	// results of the turn's calls so far.
	from    int
	results []ai.ToolResultMessage
}

// tool returns the agent's tool called name.
func (r *run) tool(name string) *AgentTool {
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	for _, t := range r.a.tools {
		if t.Name == name {
			return &t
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

// aborted is the end of a Run whose context is done, nil while it is not.
func (r *run) aborted() *End {
	if r.ctx.Err() == nil {
		return nil
	}
	return &End{Reason: Aborted, Err: context.Cause(r.ctx)}
}

func (r *run) loop(first []Message) End {
	a := r.a
	if err := a.keyFor(r.ctx); err != nil {
		return End{Reason: Failed, Err: err}
	}
	var last *AgentTurnContext
	// terminated says every result of the last turn said Terminate.
	explicit, terminated := false, false
	for {
		more := true
		for more || r.queued() {
			if last != nil && a.cfg.PrepareNextTurn != nil {
				u, err := a.cfg.PrepareNextTurn(r.ctx, *last)
				if err != nil {
					return End{Reason: Failed, Err: err}
				}
				if u != nil {
					a.update(u.Context, u.Model, u.ThinkingLevel)
					r.addTail(u.Messages, KindCustom)
				}
			}
			if end := r.aborted(); end != nil {
				return *end
			}
			reason := CompactThreshold
			a.mu.Lock()
			if a.compactNext {
				reason, a.compactNext = CompactManual, false
			}
			a.mu.Unlock()
			if _, err := r.compact(reason); errors.Is(err, ai.ErrOverflow) {
				return End{Reason: Failed, Err: err}
			}
			if end := r.aborted(); end != nil {
				return *end
			}
			t, joined, err := r.send(first)
			first = nil
			if end := r.sendEnd(t, err); end != nil {
				// The turn's calls, if it made any, still need an answer.
				if joined {
					for _, c := range t.ToolCalls() {
						r.answer(c, toolResult("no_result", "No result provided"))
					}
				}
				return *end
			}
			r.results = nil
			more, terminated = false, false
			if calls := t.ToolCalls(); len(calls) > 0 {
				if t.StopReason == ai.StopReasonLength {
					// The answer was cut off: no call may run on arguments
					// that may be cut off too.
					r.truncated(calls)
					more = true
				} else {
					terminated = r.answerCalls(t, calls)
					more = !terminated
				}
			}
			last = &AgentTurnContext{Message: t, ToolResults: r.results, Context: a.context(), NewMessages: r.newMessages()}
			var d *AgentTurnDecision
			if a.cfg.FinishTurn != nil {
				d = a.cfg.FinishTurn(r.ctx, *last)
			}
			if d != nil && d.Action == ActionEnd {
				return End{Reason: Idle}
			}
			explicit = d != nil && d.Action == ActionContinue && !more && !r.queued()
		}
		// The agent would stop here.
		if ms := r.takeFollowUps(); len(ms) > 0 {
			r.addTail(ms, KindSaid)
			explicit = false
			continue
		}
		if explicit {
			explicit = false
			continue
		}
		if end := r.aborted(); end != nil {
			return *end
		}
		if terminated {
			return End{Reason: Terminated}
		}
		return End{Reason: Idle}
	}
}

// newMessages are the messages the Run added to the log.
func (r *run) newMessages() []Message {
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	return slices.Clone(r.a.log[r.from:])
}

// context is the agent's context now. The caller does not hold a.mu.
func (a *Agent) context() AgentContext {
	a.mu.Lock()
	defer a.mu.Unlock()
	return AgentContext{SystemPrompt: a.system, Messages: slices.Clone(a.wire), Tools: slices.Clone(a.tools)}
}

// update replaces what PrepareRequest or PrepareNextTurn set: the system
// prompt and the tools of c, the model (with the key it has) and the
// thinking level.
func (a *Agent) update(c *AgentContext, m *ai.Model, l *ai.ThinkingLevel) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c != nil {
		a.system, a.tools = c.SystemPrompt, slices.Clone(c.Tools)
	}
	if m != nil {
		a.model = *m
	}
	if l != nil {
		a.thinking = *l
	}
}

// queued reports whether steering messages wait.
func (r *run) queued() bool {
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	return r.a.steering.HasItems()
}

// takeFollowUps polls the follow-up queue; their MessageAdded fires with
// addTail.
func (r *run) takeFollowUps() []Message {
	r.a.mu.Lock()
	defer r.a.mu.Unlock()
	return r.a.followUp.Drain()
}

// addTail adds messages to the log, to be sent with the next request; kind
// is the Kind of those that have none.
func (r *run) addTail(ms []Message, kind Kind) { r.a.appendTail(ms, kind) }

// Append adds messages to the log, each with a MessageAdded, to be sent
// with the next request after those that wait already: during a Run, the
// next request of the Run; else the first of the next Run, after its first
// messages. Messages that name no kind are KindCustom. It returns them with
// their ids.
func (a *Agent) Append(ms ...Message) []Message { return a.appendTail(ms, KindCustom) }

// appendTail adds messages to the log, to be sent with the next request;
// kind is the Kind of those that have none.
func (a *Agent) appendTail(ms []Message, kind Kind) []Message {
	if len(ms) == 0 {
		return nil
	}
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
	return added
}

// send composes the next request, makes it and puts the model's turn in
// the conversation (steps 3 to 7 of Run).
func (r *run) send(first []Message) (ai.AssistantMessage, bool, error) {
	a := r.a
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
	for _, m := range a.steering.Drain() {
		m = a.record(m)
		parts, added = append(parts, m), append(added, m)
	}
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
	a.mu.Unlock()
	var only []ai.Message
	if a.cfg.PrepareRequest != nil {
		u, err := a.cfg.PrepareRequest(r.ctx, PrepareRequestContext{Context: a.context(), Model: a.Model(), ThinkingLevel: a.thinkingLevel()})
		if err != nil {
			return ai.AssistantMessage{}, false, err
		}
		if u != nil {
			a.update(u.Context, u.Model, u.ThinkingLevel)
			if u.Context != nil {
				only = u.Context.Messages
			}
		}
	}
	a.mu.Lock()
	model := a.model
	cleared := a.marked(func() { ai.ClearOld(model, a.wire, a.cfg.Learned) })
	c := ai.Context{SystemPrompt: a.system, Messages: slices.Clone(a.wire)}
	if only != nil {
		c.Messages = slices.Clone(only)
	}
	o := a.options()
	for _, t := range a.tools {
		c.Tools = append(c.Tools, t.Tool)
	}
	a.mu.Unlock()
	if a.cfg.TransformContext != nil {
		c.Messages = a.cfg.TransformContext(r.ctx, c.Messages)
	}
	if len(cleared) > 0 {
		a.emit(Cleared{IDs: cleared})
	}
	a.emit(TurnStart{ID: uid, Parts: ids})

	e := r.stream(r.ctx, model, c, o)
	if overflowed(e, model) && r.ctx.Err() == nil {
		// Once: the summary makes room, and the request goes again.
		r.spent(model, e)
		e.counted = true
		if compacted, _ := r.compact(CompactOverflow); compacted && r.ctx.Err() == nil {
			a.mu.Lock()
			c.Messages = slices.Clone(a.wire)
			a.mu.Unlock()
			if a.cfg.TransformContext != nil {
				c.Messages = a.cfg.TransformContext(r.ctx, c.Messages)
			}
			e = r.stream(r.ctx, model, c, o)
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

// spent says a request to m ended (TurnEnd), when it worked or used
// tokens.
func (r *run) spent(m ai.Model, e outcome) {
	if e.err != nil && e.msg.Usage == (ai.Usage{}) {
		return
	}
	r.a.emit(TurnEnd{Message: e.msg, Err: e.err, Model: m})
}

// overflowed reports whether the answer says the model could not read the
// conversation: an error that says so, or an answer of nothing that its
// input filled.
func overflowed(e outcome, m ai.Model) bool {
	return errors.Is(e.err, ai.ErrOverflow) ||
		ai.IsContextOverflow(e.msg, m.ContextWindow) && (e.err != nil || len(e.msg.Content) == 0)
}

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
// at most: what it said goes, and a TurnEnd tells what it used.
func (r *run) stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) outcome {
	wait := retryWait
	for try := 0; ; try++ {
		e, began := r.streamOnce(ctx, m, c, o)
		if e.err == nil || !began || try == 2 || ctx.Err() != nil || !transient(e.err) {
			return e
		}
		if e.msg.Usage != (ai.Usage{}) {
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
		msg := e.msg
		a.emit(MessageEnd{Message: e.msg, replace: &msg})
		e.msg = msg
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

// sendEnd says how the Run ends after a send (step 8), nil to go on.
func (r *run) sendEnd(t ai.AssistantMessage, err error) *End {
	switch {
	case err != nil && r.ctx.Err() != nil:
		return r.aborted()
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
	tool *AgentTool
	args map[string]any
	// done says the loop gave the result by itself, without running the
	// tool: an unknown tool, bad arguments, a blocked call, a call after
	// the context was done.
	done bool
	res  AgentToolResult
}

// toolResult is the error result of a call, in the form "error:
// <code>\n<text>".
func toolResult(code, text string) AgentToolResult {
	r := TextResult("error: " + code + "\n" + text)
	r.IsError = true
	return r
}

// answerCalls runs the calls of the model's turn and adds their results to
// the conversation, in the model's order, every one of them. It reports
// whether the batch ends the Run: every result said Terminate (steps 9 and
// 10 of Run).
func (r *run) answerCalls(t ai.AssistantMessage, calls []ai.ToolCall) bool {
	ps := make([]pend, len(calls))
	for i, c := range calls {
		ps[i] = pend{call: c, tool: r.tool(c.Name)}
	}
	sequential := r.a.cfg.ToolExecution == Sequential ||
		slices.ContainsFunc(ps, func(p pend) bool { return p.tool != nil && p.tool.ExecutionMode == Sequential })
	if sequential {
		r.inOrder(t, ps)
	} else {
		r.together(t, ps)
	}
	return !slices.ContainsFunc(ps, func(p pend) bool { return !p.res.Terminate })
}

// truncated answers the calls of an answer cut off at its length, none of
// which runs.
func (r *run) truncated(calls []ai.ToolCall) {
	for _, c := range calls {
		r.a.emit(ToolExecutionStart{Call: c})
		res := toolResult("truncated", fmt.Sprintf("Tool call %q was not executed: the response hit the output token limit, "+
			"so its arguments may be truncated. Re-issue the tool call with complete arguments.", c.Name))
		r.a.emit(ToolExecutionEnd{Call: c, Result: res, IsError: true})
		r.answer(c, res)
	}
}

// inOrder prepares, runs, finishes and answers the calls one after the
// other.
func (r *run) inOrder(t ai.AssistantMessage, ps []pend) {
	for i := range ps {
		p := &ps[i]
		r.a.emit(ToolExecutionStart{Call: p.call})
		r.prepare(t, p)
		if !p.done {
			r.execute(p, func(u AgentToolResult) { r.a.emit(ToolExecutionUpdate{Call: p.call, Partial: u}) })
			r.finalize(t, p)
		}
		r.toolEnd(p)
		r.answer(p.call, p.res)
	}
}

// update is a partial result of a call that runs on its own goroutine.
type update struct {
	p   *pend
	res AgentToolResult
}

// together prepares the calls one after the other, then runs those that
// may run at the same time, on goroutines of their own; each is finished as
// it returns, and the results are added in the model's order. The hooks and
// the events stay on the loop's goroutine.
func (r *run) together(t ai.AssistantMessage, ps []pend) {
	for i := range ps {
		p := &ps[i]
		r.a.emit(ToolExecutionStart{Call: p.call})
		r.prepare(t, p)
		if p.done {
			r.toolEnd(p)
		}
	}
	returned := make(chan *pend)
	updates := make(chan update)
	running := 0
	for i := range ps {
		p := &ps[i]
		if p.done {
			continue
		}
		if r.ctx.Err() != nil {
			p.done, p.res = true, aborted()
			r.toolEnd(p)
			continue
		}
		running++
		go func() {
			r.execute(p, func(u AgentToolResult) { updates <- update{p, u} })
			returned <- p
		}()
	}
	for running > 0 {
		select {
		case u := <-updates:
			r.a.emit(ToolExecutionUpdate{Call: u.p.call, Partial: u.res})
		case p := <-returned:
			running--
			r.finalize(t, p)
			r.toolEnd(p)
		}
	}
	for i := range ps {
		r.answer(ps[i].call, ps[i].res)
	}
}

// aborted is the result of a call taken up once the context was done.
func aborted() AgentToolResult { return toolResult("aborted", "Operation aborted") }

// prepare looks up the tool of a call and checks its arguments, then asks
// BeforeToolCall; a call that may not run is done, with its result.
func (r *run) prepare(t ai.AssistantMessage, p *pend) {
	if r.ctx.Err() != nil {
		p.done, p.res = true, aborted()
		return
	}
	if p.tool == nil {
		p.done, p.res = true, toolResult("unknown_tool", "Tool "+p.call.Name+" not found")
		return
	}
	call := p.call
	if p.tool.PrepareArguments != nil && call.ArgumentsError == "" {
		call.Arguments = p.tool.PrepareArguments(call.Arguments)
	}
	v, err := ai.ValidateToolArguments(p.tool.Tool, call)
	if err != nil {
		p.done, p.res = true, toolResult("invalid_argument", err.Error())
		return
	}
	args, _ := v.(map[string]any)
	p.args = args
	if r.a.cfg.BeforeToolCall == nil {
		return
	}
	b, err := r.a.cfg.BeforeToolCall(r.ctx, BeforeToolCallContext{AssistantMessage: t, ToolCall: p.call, Args: args, Context: r.a.context()})
	switch {
	case err != nil:
		p.done, p.res = true, toolResult("blocked", err.Error())
	case b != nil && b.Block:
		reason := b.Reason
		if reason == "" {
			reason = "Tool execution was blocked"
		}
		p.done, p.res = true, toolResult("blocked", reason)
		p.res.Terminate = b.Terminate
	}
}

// execute runs the tool of p, whose partial results go to onUpdate while it
// runs. It touches nothing but p.
func (r *run) execute(p *pend, onUpdate func(AgentToolResult)) {
	done := make(chan struct{})
	res, err := p.tool.Execute(r.ctx, p.call.ID, p.args, func(u AgentToolResult) {
		select {
		case <-done:
		default:
			onUpdate(u)
		}
	})
	close(done)
	if err != nil {
		res = toolResult("internal", err.Error())
	}
	p.res = res
}

// finalize asks AfterToolCall about a call that ran.
func (r *run) finalize(t ai.AssistantMessage, p *pend) {
	f := r.a.cfg.AfterToolCall
	if f == nil {
		return
	}
	after, err := f(r.ctx, AfterToolCallContext{AssistantMessage: t, ToolCall: p.call, Args: p.args, Result: p.res, IsError: p.res.IsError,
		Context: r.a.context()})
	switch {
	case err != nil:
		p.res = toolResult("internal", err.Error())
	case after != nil:
		p.res = merged(p.res, *after)
	}
}

// merged is res with what AfterToolCall set.
func merged(res AgentToolResult, after AfterToolCallResult) AgentToolResult {
	structured := after.StructuredContent
	if structured == nil && after.Content == nil {
		structured = res.StructuredContent
	}
	if after.Content != nil {
		res.Content = after.Content
	}
	if after.Details != nil {
		res.Details = after.Details
	}
	if after.Usage != nil {
		res.Usage = after.Usage
	}
	if after.Terminate != nil {
		res.Terminate = *after.Terminate
	}
	if after.IsError != nil {
		res.IsError = *after.IsError
	}
	res.StructuredContent = structured
	return res
}

func (r *run) toolEnd(p *pend) {
	r.a.emit(ToolExecutionEnd{Call: p.call, Result: p.res, IsError: p.res.IsError})
}

// detailsJSON are a result's details as its message keeps them: nil for
// none, null or an empty object.
func detailsJSON(d any) json.RawMessage {
	if d == nil {
		return nil
	}
	raw, err := json.Marshal(d)
	if err != nil || string(raw) == "null" || string(raw) == "{}" {
		return nil
	}
	return raw
}

// answer adds a call's result to the conversation.
func (r *run) answer(c ai.ToolCall, res AgentToolResult) {
	m := ai.ToolResultMessage{ToolCallID: c.ID, ToolName: c.Name, Content: res.Content, IsError: res.IsError}
	r.results = append(r.results, m)
	r.a.mu.Lock()
	added := r.a.record(Message{Kind: KindToolResult, Message: m, Details: detailsJSON(res.Details)})
	r.a.mu.Unlock()
	r.a.emit(MessageAdded{Message: added})
}
