package agent

import (
	"encoding/json"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// Kind says what a message is in the conversation.
type Kind string

const (
	// KindSaid is a message the person (or an agent that handed the task
	// over) wrote while the task ran, or to continue it. Text is their
	// words, Quotes the passages they quoted; Config.Compose makes the
	// model's text of it. These are the messages of Steer.
	KindSaid Kind = "said"
	// KindAssistant is a turn of the model: an ai.AssistantMessage.
	KindAssistant Kind = "assistant"
	// KindToolResult is the answer to one call: an ai.ToolResultMessage.
	KindToolResult Kind = "tool_result"
	// KindSummary stands for earlier messages a compaction summarized: its
	// text is the summary (Compacted).
	KindSummary Kind = "summary"
	// KindCustom is the app's own text for the model, the kind of a
	// FollowUp or of what AfterTool returns when they name none. An app may
	// name kinds of its own, of lowercase letters and underscores.
	KindCustom Kind = "custom"
)

// Message is one message of the log.
//
// The embedded ai.Message is the message as the model reads it, but
// only for the kinds the loop makes whole: KindAssistant is the answer
// as it came, KindToolResult is the AgentToolResult as sent. For the
// other kinds, which Compose turns into the user message of a send, it
// is an ai.UserMessage of the text of this message alone and the
// pictures that go with it; the user message the model is given is
// Compose of all of a send's parts, and is not in the log.
type Message struct {
	// ID is "m<n>" for every message the agent creates, counting up from
	// 1 for the life of the agent (a Snapshot continues the count after its
	// highest). A message given to Run, Steer, FollowUp, or returned by a
	// hook with an ID keeps it; one without gets the next. IDs are unique
	// within a conversation.
	ID   string
	Kind Kind
	// From names who wrote a message of KindSaid (the person, or the agent
	// that handed the task over); empty for the rest. The agent does not
	// read it.
	From string
	// At is when the message joined the log (or, for a message of Steer,
	// when it was given).
	At time.Time
	// Quotes are the passages of the model's earlier words the person
	// quoted (KindSaid).
	Quotes []string
	// Details are the app's data of a message of a kind of its own, or a
	// result's details (AgentToolResult.Details) as JSON; the agent does
	// not read them, and the model never sees them.
	Details json.RawMessage `json:",omitempty"`
	ai.Message
}

// Text is the message's text: the person's or Automan's, the model's
// (its text blocks), or the result's.
func (m Message) Text() string {
	switch m := m.Message.(type) {
	case ai.UserMessage:
		return m.Text()
	case ai.AssistantMessage:
		return m.Text()
	case ai.ToolResultMessage:
		return m.Text()
	}
	return ""
}

// Images are the message's pictures.
func (m Message) Images() []ai.ImageContent {
	switch m := m.Message.(type) {
	case ai.UserMessage:
		return m.Images()
	case ai.ToolResultMessage:
		return m.Images()
	}
	return nil
}

// Cleared says the message is sent as cleared (ai.ClearOld).
func (m Message) Cleared() bool { return cleared(m.Message) }

// cleared is the Cleared mark of m.
func cleared(m ai.Message) bool {
	switch m := m.(type) {
	case ai.UserMessage:
		return m.Cleared
	case ai.ToolResultMessage:
		return m.Cleared
	}
	return false
}

// Snapshot is the state of an Agent, to start another that goes on from
// it (Config.Snapshot): after a restart, from a transcript.
type Snapshot struct {
	// Wire is the conversation as the model is given it, with its Cleared
	// marks and the pictures' bytes as they are kept (none
	// for what was cleared).
	Wire []ai.Message
	// IDs name the messages of Wire: IDs[i] is the id of Wire[i], and
	// len(IDs) == len(Wire). An assistant or tool message has the id of its
	// log message. A user message has the id of the first part of its
	// send, or the id TurnStart.ID gave it when the send had none. These
	// are the ids Cleared names.
	IDs []string
	// Messages is the log, to be returned by Messages before anything new;
	// nil is an empty log (a conversation restored without its messages).
	Messages []Message
	// Session, when not empty, replaces Config.Session.
	Session string
	// Seq is the highest N of the ids "mN" the conversation gave, also to
	// messages taken back unread: a New agent numbers on from it, so that no
	// id comes twice.
	Seq int
	// Compaction is the latest compaction, whose summary is Wire[0]; nil
	// is none.
	Compaction *Compaction
	// Sends are the ids of the log messages each user message of Wire was
	// composed of, by its id (CompactRequest.Sends).
	Sends map[string][]string
}
