package agent

import "github.com/zero-agentic/automan/internal/llm"

// Event is what Subscribe delivers: one of the types below, by value.
// Events fire in the order described here, on the goroutine of Run.
//
// In one turn: MessageAdded for each message taken for the send and for
// each message of the first parts that is new; Cleared when ClearOld
// marked something; TurnStart; the request; MessageAdded (the model's
// turn); State when the service refused pictures; TurnEnd; then for each
// call in the model's order ToolStart, ToolEnd and the MessageAdded of its
// result as described at each type, then MessageAdded for the guides and
// notes AfterTool left, once the turn's last result is added. RunEnd is
// the last event of a Run, after the MessageAdded of the results it
// still owed.
type Event interface{ event() }

// MessageAdded fires once for every message that joins the log, when it
// does: the first messages of a Run (and those of FinishTurn, AfterTool
// and FollowUp) when they are added, a message of Steer when a turn takes
// it, the model's turn when it comes (Kind KindAssistant, also when the
// request failed with a turn), a tool's result when the call is
// answered (KindToolResult, in the order of the calls, also for calls
// with bad arguments, for unknown tools and for NotRun answers). A message
// that was in the log before (a Snapshot's, the unsent tail of an earlier
// Run) does not fire again.
type MessageAdded struct{ Message Message }

// TurnStart fires before a request. ID is the id of the wire's new user
// message: the first of Parts, or an id of its own when the send had no
// parts (that message is not in the log). Parts are the ids of the
// messages Compose got, in order. The results the send also carries are the
// tool_result messages added since the last TurnStart.
type TurnStart struct {
	ID    string
	Parts []string
}

// ToolStart fires before a call to a tool that is not Free runs: the
// step. It does not fire for a call a limit stopped.
type ToolStart struct{ Call llm.ToolCall }

// ToolEnd fires after such a call returned, also when the context is done
// or the Result says Terminate (then the result added to the log is the
// NotRun answer, not this Result). Result is final: AfterTool has run.
// ToolEnd comes before the MessageAdded of the call's result.
type ToolEnd struct {
	Call   llm.ToolCall
	Result Result
}

// TurnEnd fires after a request that worked or used tokens. Err is the
// request's error, nil when it worked; Message is the model's answer,
// added already (MessageAdded) when it entered the conversation, and its
// Usage counts, priced with Model, the model the request went to.
type TurnEnd struct {
	Message llm.AssistantMessage
	Err     error
	Model   llm.Model
}

// Cleared fires before TurnStart when llm.ClearOld newly marked messages
// Cleared: IDs name them as Snapshot.IDs do (never one already cleared).
// Clearing happens before the request, so that is when it is announced.
type Cleared struct{ IDs []string }

// State fires after a request when the service refused pictures: NoImages
// is now set (it is never taken back), and Dropped names the messages
// llm.DropImages newly marked Dropped.
type State struct {
	NoImages bool
	Dropped  []string
}

// RunEnd is the last event of a Run.
type RunEnd struct{ End End }

func (MessageAdded) event() {}
func (TurnStart) event()    {}
func (ToolStart) event()    {}
func (ToolEnd) event()      {}
func (TurnEnd) event()      {}
func (Cleared) event()      {}
func (State) event()        {}
func (RunEnd) event()       {}
