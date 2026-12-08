package extensions

import (
	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// The events, with their results. A handler gets the event and the
// context; a nil result changes nothing.

// Session events

// SessionStartReason is why a session started.
type SessionStartReason string

const (
	StartStartup SessionStartReason = "startup"
	StartNew     SessionStartReason = "new"
	StartResume  SessionStartReason = "resume"
)

// SessionStartEvent fires when the session starts or goes on.
type SessionStartEvent struct {
	Reason SessionStartReason
	// PreviousSessionFile is the file before, for StartResume.
	PreviousSessionFile string
}

// SessionInfoChangedEvent fires when the session's name changes; empty is
// cleared.
type SessionInfoChangedEvent struct{ Name string }

// CompactReason is what started a compaction.
type CompactReason string

const (
	CompactManual    CompactReason = "manual"
	CompactThreshold CompactReason = "threshold"
	CompactOverflow  CompactReason = "overflow"
)

// SessionBeforeCompactEvent fires before a compaction, which a handler may
// cancel or make itself.
type SessionBeforeCompactEvent struct {
	Preparation        agent.CompactRequest
	CustomInstructions string
	Reason             CompactReason
	// WillRetry: the request goes again after the compaction (overflow).
	WillRetry bool
}

// SessionBeforeCompactResult cancels the compaction or gives it.
type SessionBeforeCompactResult struct {
	Cancel     bool
	Compaction *agent.Compaction
}

// SessionCompactEvent fires after a compaction was applied.
type SessionCompactEvent struct {
	Compaction    agent.Compaction
	FromExtension bool
	Reason        CompactReason
	WillRetry     bool
}

// SessionCompactFailedEvent fires after a compaction failed or was
// stopped.
type SessionCompactFailedEvent struct {
	Reason        CompactReason
	ErrorMessage  string
	Aborted       bool
	WillRetry     bool
	FromExtension bool
}

// SessionShutdownReason is why a session's runtime goes.
type SessionShutdownReason string

const ShutdownQuit SessionShutdownReason = "quit"

// SessionShutdownEvent fires before the session's runtime goes.
type SessionShutdownEvent struct{ Reason SessionShutdownReason }

// Agent events

// ContextEvent fires before each request with the messages it sends; a
// handler may change them.
type ContextEvent struct{ Messages []ai.Message }

// ContextWithSystemEvent fires after the context handlers.
type ContextWithSystemEvent struct{ Messages []ai.Message }

// ContextEventResult replaces the messages.
type ContextEventResult struct{ Messages []ai.Message }

// BeforeProviderRequestEvent fires before a request goes; a handler may
// replace the payload.
type BeforeProviderRequestEvent struct{ Payload any }

// BeforeProviderHeadersEvent fires as a request's headers are made; a
// handler changes Headers in place, and an empty value deletes one.
type BeforeProviderHeadersEvent struct{ Headers map[string]string }

// AfterProviderResponseEvent fires for each response of a provider.
type AfterProviderResponseEvent struct {
	Status  int
	Headers map[string]string
}

// ProviderStreamEvent fires for each event a provider streams, before it is
// read.
type ProviderStreamEvent struct {
	Provider string
	API      ai.API
	Model    string
	Data     any
}

// MessageType says what starts a run: the person's prompt or a custom
// message.
type MessageType string

const (
	MessageTypeUser   MessageType = "user"
	MessageTypeCustom MessageType = "custom"
)

// BeforeAgentStartTrigger is what starts a run.
type BeforeAgentStartTrigger struct {
	MessageType MessageType
	Prompt      string
	Images      []ai.ImageContent
	Message     *CustomMessage
}

// BeforeAgentStartEvent fires before a run starts. SystemPromptOptions are
// the prompt's sections, which a handler may change for the later ones.
type BeforeAgentStartEvent struct {
	BeforeAgentStartTrigger
	// SystemPrompt is the prompt as the options build it now.
	SystemPrompt        string
	SystemPromptOptions *BuildSystemPromptOptions
}

// BeforeAgentStartResult adds a message after the starting one, or
// replaces the whole prompt.
type BeforeAgentStartResult struct {
	Message      *CustomMessage
	SystemPrompt *string
}

// AgentStartEvent fires as a run starts.
type AgentStartEvent struct{}

// AgentEndEvent fires as a run ends, with the messages it added.
type AgentEndEvent struct{ Messages []agent.Message }

// ActivityOutcome is how a turn or a run came out.
type ActivityOutcome string

const (
	OutcomeCompleted ActivityOutcome = "completed"
	OutcomeAborted   ActivityOutcome = "aborted"
	OutcomeError     ActivityOutcome = "error"
)

// SessionBoundaryDraft is an entry a boundary handler commits:
// CustomEntryDraft or CustomMessageEntryDraft.
type SessionBoundaryDraft interface{ boundaryDraft() }

// CustomEntryDraft is an entry of the app's state, which the model never
// reads.
type CustomEntryDraft struct {
	CustomType string
	Data       any
}

// CustomMessageEntryDraft is a message the model reads.
type CustomMessageEntryDraft struct{ CustomMessage }

func (CustomEntryDraft) boundaryDraft()        {}
func (CustomMessageEntryDraft) boundaryDraft() {}

// BoundaryContextPreview is the conversation as it would go on.
type BoundaryContextPreview struct {
	// ContextMessages are the conversation's messages, the drafts
	// included.
	ContextMessages []agent.Message
	// PendingMessages are those queued.
	PendingMessages []agent.Message
	// CanContinue says another request may go.
	CanContinue bool
}

// BoundaryState is what the handlers before decided.
type BoundaryState struct {
	Entries  []SessionBoundaryDraft
	Continue bool
	Context  BoundaryContextPreview
	Outcome  ActivityOutcome
}

// BoundaryResult replaces the entries, and asks for one more request.
type BoundaryResult struct {
	// Entries replace those so far when not nil.
	Entries []SessionBoundaryDraft
	// Continue, when not nil, replaces the decision so far.
	Continue *bool
}

// AgentBeforeSettleEvent fires when the session would settle.
type AgentBeforeSettleEvent struct{ BoundaryState }

// AgentSettledEvent fires once a run settled and nothing more runs.
type AgentSettledEvent struct{ Aborted bool }

// UIPromptKind is the kind of a blocking question.
type UIPromptKind string

const (
	PromptSelect  UIPromptKind = "select"
	PromptConfirm UIPromptKind = "confirm"
	PromptInput   UIPromptKind = "input"
	PromptEditor  UIPromptKind = "editor"
)

// UIPromptStartEvent fires as the session starts to wait on a question.
type UIPromptStartEvent struct {
	Kind  UIPromptKind
	Title string
}

// UIPromptEndEvent fires when it no longer waits.
type UIPromptEndEvent struct {
	Kind  UIPromptKind
	Title string
}

// TurnStartEvent fires as each turn starts.
type TurnStartEvent struct {
	TurnIndex int
	Timestamp int64
}

// TurnEndEvent fires as each turn ends, after its results.
type TurnEndEvent struct {
	BoundaryState
	TurnIndex   int
	Message     ai.AssistantMessage
	ToolResults []ai.ToolResultMessage
	// MessageEntryID and ToolResultEntryIDs are the ids of the turn and its
	// results in the log.
	MessageEntryID     string
	ToolResultEntryIDs []string
}

// MessageStartEvent fires as a message starts.
type MessageStartEvent struct{ Message agent.Message }

// MessageUpdateEvent fires for each event of an answer as it streams.
type MessageUpdateEvent struct {
	Message               agent.Message
	AssistantMessageEvent ai.AssistantMessageEvent
}

// MessageEndEvent fires as a message ends.
type MessageEndEvent struct{ Message agent.Message }

// MessageEndEventResult replaces the message, of the same kind.
type MessageEndEventResult struct{ Message *agent.Message }

// ToolExecutionStartEvent fires as a call starts.
type ToolExecutionStartEvent struct {
	ToolCallID string
	ToolName   string
	Args       map[string]any
}

// ToolExecutionUpdateEvent fires for a call's partial result.
type ToolExecutionUpdateEvent struct {
	ToolCallID    string
	ToolName      string
	Args          map[string]any
	PartialResult agent.AgentToolResult
}

// ToolExecutionEndEvent fires as a call ends.
type ToolExecutionEndEvent struct {
	ToolCallID string
	ToolName   string
	Result     agent.AgentToolResult
	IsError    bool
}

// Model events

// ModelSelectSource is how a model was chosen.
type ModelSelectSource string

const (
	SelectSet     ModelSelectSource = "set"
	SelectRestore ModelSelectSource = "restore"
)

// ModelSelectEvent fires when another model is chosen.
type ModelSelectEvent struct {
	Model         ai.Model
	PreviousModel *ai.Model
	Source        ModelSelectSource
}

// ThinkingLevelSelectEvent fires when another level is chosen.
type ThinkingLevelSelectEvent struct {
	Level         ai.ThinkingLevel
	PreviousLevel ai.ThinkingLevel
}

// Input

// InputSource is where input came from.
type InputSource string

const (
	InputInteractive InputSource = "interactive"
	InputRPC         InputSource = "rpc"
	InputExtension   InputSource = "extension"
)

// InputEvent fires for the person's input, before the agent takes it.
type InputEvent struct {
	Text   string
	Images []ai.ImageContent
	Source InputSource
	// StreamingBehavior is how it is delivered while the agent runs, empty
	// when idle.
	StreamingBehavior DeliverAs
}

// InputAction is what becomes of input.
type InputAction string

const (
	InputContinue  InputAction = "continue"
	InputTransform InputAction = "transform"
	InputHandled   InputAction = "handled"
)

// InputEventResult transforms the input or handles it.
type InputEventResult struct {
	Action InputAction
	Text   string
	Images []ai.ImageContent
}

// Tool events

// ToolCallEvent fires before a call runs. A handler may change Input in
// place; it is not validated again.
type ToolCallEvent struct {
	ToolCallID string
	ToolName   string
	Input      map[string]any
}

// ToolCallEventResult blocks the call.
type ToolCallEventResult struct {
	Block  bool
	Reason string
	// Terminate is the blocked result's.
	Terminate bool
}

// ToolResultEvent fires after a call ran.
type ToolResultEvent struct {
	ToolCallID        string
	ToolName          string
	Input             map[string]any
	Content           []ai.Content
	Details           any
	StructuredContent any
	IsError           bool
	Usage             *ai.Usage
}

// ToolResultEventResult changes the result field by field. Content
// without StructuredContent drops the structured content.
type ToolResultEventResult struct {
	Content           []ai.Content
	Details           any
	StructuredContent any
	IsError           *bool
	Usage             *ai.Usage
}

// McpServersChangeEvent fires when an extension registers or unregisters
// an MCP server after the session started.
type McpServersChangeEvent struct{ Servers []RegisteredMcpServer }
