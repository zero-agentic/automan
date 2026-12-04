package agent

import (
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

// Kind says what a message is in the conversation.
type Kind string

const (
	// KindTask is the first message of a task: what the person asked.
	KindTask Kind = "task"
	// KindResume is the message that goes on a task after its end (a
	// Continue), in place of KindTask.
	KindResume Kind = "resume"
	// KindSaid is a message the person (or an agent that handed the task
	// over) wrote while the task ran, or to continue it. Text is their
	// words, Quotes the passages they quoted; Config.Compose makes the
	// model's text of it. These are the messages of Steer.
	KindSaid Kind = "said"
	// KindGuide is Automan's own text for the model after a result (what is
	// known of the app on the screen). KindNote is the same for the
	// person's saved notes. Neither is a result, so they stay when old
	// results are cleared.
	KindGuide Kind = "guide"
	KindNote  Kind = "note"
	// KindNudge asks the model to go on or finish after it wrote to a
	// person who cannot answer.
	KindNudge Kind = "nudge"
	// KindAssistant is a turn of the model: an llm.AssistantMessage.
	KindAssistant Kind = "assistant"
	// KindToolResult is the answer to one call: an llm.ToolResultMessage.
	KindToolResult Kind = "tool_result"
	// KindSummary stands for earlier messages that were left out. The loop
	// never makes one (nothing compacts a conversation yet); a transcript
	// may hold one that a later phase wrote.
	KindSummary Kind = "summary"
)

// Message is one message of the log.
//
// The embedded llm.Message is the message as the model reads it, but
// only for the kinds the loop makes whole: KindAssistant is the Turn's
// Message as it came, KindToolResult is the Result as sent. For the
// kinds Compose turns into the user message of a send (KindTask,
// KindResume, KindSaid, KindGuide, KindNote, KindNudge, KindSummary) it
// is an llm.UserMessage of the text of this message alone and the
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
	llm.Message
}

// Text is the message's text: the person's or Automan's, the model's
// (its text blocks), or the result's.
func (m Message) Text() string {
	switch m := m.Message.(type) {
	case llm.UserMessage:
		return m.Text()
	case llm.AssistantMessage:
		return m.Text()
	case llm.ToolResultMessage:
		return m.Text()
	}
	return ""
}

// Images are the message's pictures.
func (m Message) Images() []llm.ImageContent {
	switch m := m.Message.(type) {
	case llm.UserMessage:
		return m.Images()
	case llm.ToolResultMessage:
		return m.Images()
	}
	return nil
}

// Cleared says the message is sent as cleared (llm.ClearOld).
func (m Message) Cleared() bool {
	c, _ := marks(m.Message)
	return c
}

// Dropped says the message's pictures were not sent (llm.DropImages).
func (m Message) Dropped() bool {
	_, d := marks(m.Message)
	return d
}

// marks are the Cleared and Dropped marks of m.
func marks(m llm.Message) (cleared, dropped bool) {
	switch m := m.(type) {
	case llm.UserMessage:
		return m.Cleared, m.Dropped
	case llm.ToolResultMessage:
		return m.Cleared, false
	}
	return false, false
}

// Snapshot is the state of an Agent, to start another that goes on from
// it (Config.Snapshot): after a restart, from a transcript.
type Snapshot struct {
	// Wire is the conversation as the model is given it, with its Cleared
	// and Dropped marks and the pictures' bytes as they are kept (none
	// for what was cleared).
	Wire []llm.Message
	// IDs name the messages of Wire: IDs[i] is the id of Wire[i], and
	// len(IDs) == len(Wire). An assistant or tool message has the id of its
	// log message. A user message has the id of the first part of its
	// send, or the id TurnStart.ID gave it when the send had none. These
	// are the ids Cleared and State name.
	IDs []string
	// Messages is the log, to be returned by Messages before anything new;
	// nil is an empty log (a conversation restored without its messages).
	Messages []Message
	// NoImages says the service refused pictures earlier: none are sent.
	NoImages bool
	// Session, when not empty, replaces Config.Session.
	Session string
	// Seq is the highest N of the ids "mN" the conversation gave, also to
	// messages taken back unread: a New agent numbers on from it, so that no
	// id comes twice.
	Seq int
}
