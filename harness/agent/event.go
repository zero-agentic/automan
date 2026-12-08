package agent

import "github.com/zero-agentic/automan/harness/ai"

// Event is what Subscribe delivers: one of the types below, by value.
// Events fire in the order described here, on the goroutine of Run.
//
// In one turn: Compacted when Config.Compact compacted the conversation;
// MessageAdded for each message taken for the send and for
// each message of the first parts that is new; Cleared when ClearOld
// marked something; TurnStart; the request, with MessageStart, its
// MessageUpdates and MessageEnd for each answer; MessageAdded (the model's
// turn); TurnEnd; then for each call ToolExecutionStart, its
// ToolExecutionUpdates and ToolExecutionEnd, and the MessageAdded of its
// result in the model's order. RunEnd is the last event of a Run, after
// the MessageAdded of the results it still owed.
type Event interface{ event() }

// MessageAdded fires once for every message that joins the log, when it
// does: the first messages of a Run (and those of PrepareNextTurn, Append
// and FollowUp) when they are added, a message of Steer when a turn takes
// it, the model's turn when it joins the conversation (Kind
// KindAssistant, Run's step 7), a tool's result when the call is answered
// (KindToolResult, in the order of the calls, also for calls with bad
// arguments, for unknown tools and for calls after an abort). A message
// that was in the log before (a Snapshot's, the unsent tail of an earlier
// Run) does not fire again.
type MessageAdded struct{ Message Message }

// MessageStart fires when an answer of the model begins to come, or
// failed before it did; Partial is the answer so far. An answer that broke
// off and is asked for again has its own MessageStart and MessageEnd (and a
// TurnEnd when it used tokens), and never joins the log.
type MessageStart struct{ Partial ai.AssistantMessage }

// MessageUpdate fires for each event of the answer between its start and
// its end: Event, and Partial, the answer so far, whose Content the
// answer's next events change: a subscriber that keeps it clones Content.
type MessageUpdate struct {
	Partial ai.AssistantMessage
	Event   ai.AssistantMessageEvent
}

// MessageEnd fires when the answer ended, also when it failed; Message is
// the answer as it ended. The MessageAdded of the model's turn comes after.
type MessageEnd struct {
	Message ai.AssistantMessage
	replace *ai.AssistantMessage
}

// Replace makes m the answer in Message's place, as pi's session replaces
// it in place: the log, the wire and the later events have m. A subscriber
// calls it while it handles the event; the last call wins.
func (e MessageEnd) Replace(m ai.AssistantMessage) {
	if e.replace != nil {
		*e.replace = m
	}
}

// TurnStart fires before a request. ID is the id of the wire's new user
// message: the first of Parts, or an id of its own when the send had no
// parts (that message is not in the log). Parts are the ids of the
// messages Compose got, in order. The results the send also carries are the
// tool_result messages added since the last TurnStart.
type TurnStart struct {
	ID    string
	Parts []string
}

// ToolExecutionStart fires as a call is taken up, before its arguments are
// checked.
type ToolExecutionStart struct{ Call ai.ToolCall }

// ToolExecutionUpdate is a partial result the tool sent while it ran.
type ToolExecutionUpdate struct {
	Call    ai.ToolCall
	Partial AgentToolResult
}

// ToolExecutionEnd fires once a call's result is final (AfterToolCall has
// run). It comes before the MessageAdded of the call's result; parallel
// calls end in the order they return.
type ToolExecutionEnd struct {
	Call    ai.ToolCall
	Result  AgentToolResult
	IsError bool
}

// TurnEnd fires after a request that worked or used tokens. Err is the
// request's error, nil when it worked; Message is the model's answer,
// added already (MessageAdded) when it entered the conversation, and its
// Usage counts, priced with Model, the model the request went to.
type TurnEnd struct {
	Message ai.AssistantMessage
	Err     error
	Model   ai.Model
}

// Cleared fires before TurnStart when ai.ClearOld newly marked messages
// Cleared: IDs name them as Snapshot.IDs do (never one already cleared).
// Clearing happens before the request, so that is when it is announced.
type Cleared struct{ IDs []string }

// Compacted fires when a compaction was applied: before a request (its
// Reason CompactThreshold), before a request goes again (CompactOverflow),
// or before the request after Agent.CompactNext (CompactManual). Message
// is the summary's log message (KindSummary, its text the summary), which
// fires no MessageAdded.
type Compacted struct {
	Message    Message
	Compaction Compaction
	Reason     CompactReason
}

// RunEnd is the last event of a Run.
type RunEnd struct{ End End }

func (MessageAdded) event()        {}
func (MessageStart) event()        {}
func (MessageUpdate) event()       {}
func (MessageEnd) event()          {}
func (TurnStart) event()           {}
func (ToolExecutionStart) event()  {}
func (ToolExecutionUpdate) event() {}
func (ToolExecutionEnd) event()    {}
func (TurnEnd) event()             {}
func (Cleared) event()             {}
func (Compacted) event()           {}
func (RunEnd) event()              {}
