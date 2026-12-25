package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// The types of a line. The first line of a file is a TypeHeader; every other
// line is one of the rest.
const (
	TypeHeader   = "transcript"
	TypeMessage  = "message"
	TypeSend     = "send"
	TypeClear    = "clear"
	TypeStretch  = "stretch"
	TypeQueued   = "queued"
	TypeUnqueued = "unqueued"
	TypeEnd      = "end"
	TypeModel    = "model"
	TypeThinking = "thinking"
	// TypeCompaction is a summary of the start of the conversation: the
	// model reads it, then the messages from FirstKept on.
	TypeCompaction = "compaction"
	// TypeUsage is what requests used that no other entry keeps: a summary
	// that was not applied.
	TypeUsage = "usage"
	// TypeApp is a change of the app's own state of the conversation, its
	// Details; the model never reads it.
	TypeApp = "app"
)

// aside reports whether an entry of type typ is a change beside the
// conversation: of its model, its thinking or the app's state. Such a change
// neither ends nor continues it.
func aside(typ string) bool { return typ == TypeModel || typ == TypeThinking || typ == TypeApp }

// Picture is a picture the person shared, kept as a file next to the
// transcript (<id>.pictures/<File>). It is the only form of a picture in an
// entry: the bytes are never part of a line.
type Picture struct {
	File string `json:"file"`
	MIME string `json:"mime,omitempty"`
}

// Usage is what one request used.
type Usage struct {
	Input      int64 `json:"in,omitempty"`
	Output     int64 `json:"out,omitempty"`
	CacheRead  int64 `json:"cache_read,omitempty"`
	CacheWrite int64 `json:"cache_write,omitempty"`
}

// UsageOf returns u as a Usage, nil when u is zero.
func UsageOf(u ai.Usage) *Usage {
	if u.Input == 0 && u.Output == 0 && u.CacheRead == 0 && u.CacheWrite == 0 {
		return nil
	}
	return &Usage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite}
}

// LLM returns u as ai.Usage.
func (u Usage) LLM() ai.Usage {
	return ai.Usage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite,
		TotalTokens: u.Input + u.Output + u.CacheRead + u.CacheWrite}
}

// Entry is one line of a transcript after its header. Which fields are
// used depends on Type; make one with the constructors below.
//
// The field order is the order on the line: readers that only want the
// type and kind of a line (Stat) look at its first bytes.
type Entry struct {
	Type string     `json:"type"`
	Kind agent.Kind `json:"kind,omitempty"`
	// ID is the id of the message (TypeMessage, TypeQueued), or of the wire
	// message a TypeSend makes (agent.TurnStart.ID). Other entries have none.
	ID string    `json:"id,omitempty"`
	At time.Time `json:"at"`

	// TypeMessage. A message of the person's kinds (task, resume, said,
	// guide, note, nudge, summary) has From, Text, Quotes and Images; an
	// assistant message Content, API, Model, ResponseModel, Stop, Usage and
	// Effort; a tool
	// result Text, CallID, Tool, Error and Screens. TypeQueued has From,
	// Text, Quotes, Images and Details.
	From   string    `json:"from,omitempty"`
	Text   string    `json:"text,omitempty"`
	Quotes []string  `json:"quotes,omitempty"`
	Images []Picture `json:"images,omitempty"`
	// Screens is how many pictures a tool result had. Only the number is
	// kept.
	Screens int         `json:"screens,omitempty"`
	Content ai.Contents `json:"content,omitempty"`
	API     ai.API      `json:"api,omitempty"`
	// Model is, for an assistant message, TypeCompaction or TypeUsage, the
	// model that wrote it (its service and name); for TypeModel, the model
	// the conversation goes on with from then on.
	Model *Model `json:"model,omitempty"`
	// ResponseModel is the model an assistant message's service said
	// answered, when another did (ai.AssistantMessage.ResponseModel).
	ResponseModel string        `json:"response_model,omitempty"`
	CallID        string        `json:"call,omitempty"`
	Tool          string        `json:"tool,omitempty"`
	Error         bool          `json:"error,omitempty"`
	Stop          ai.StopReason `json:"stop,omitempty"`
	Usage         *Usage        `json:"usage,omitempty"`
	// Effort is the effort an assistant message's request set within the
	// conversation (ai.AssistantMessage.Effort).
	Effort string `json:"effort,omitempty"`
	// Thinking is, for TypeThinking, the thinking level the conversation
	// goes on with from then on.
	Thinking ai.ThinkingLevel `json:"thinking,omitempty"`

	// TypeSend: the ids of the messages composed into the user message
	// of one request. The results before it are the tool_result messages
	// since the last send.
	Parts []string `json:"parts,omitempty"`
	// TypeClear: the ids newly marked Cleared. TypeUnqueued: the queued
	// messages that left their queue unread.
	IDs []string `json:"ids,omitempty"`
	// TypeQueued: the queue the message is in, QueueSteer or
	// QueueFollowUp.
	Queue string `json:"queue,omitempty"`
	// TypeStretch: who continued the conversation, the agent's name or
	// empty for the person.
	By string `json:"by,omitempty"`
	// TypeEnd: how the stretch ended (the harness's value), its summary,
	// and whether a scheduled task's condition held.
	End     string `json:"end,omitempty"`
	Summary string `json:"summary,omitempty"`
	Met     *bool  `json:"met,omitempty"`

	// TypeCompaction: ID is the summary's message, Summary the summary,
	// Model and Usage those of its requests; the wire keeps the messages
	// from FirstKept on (agent.ApplyCompaction). TokensBefore is the
	// context it summarized, Reason why (agent.CompactReason), Details the
	// app's own data. TypeUnqueued's Reason is why its messages left their
	// queue (ReasonTaken, ReasonReturned, ReasonStopped). Details are also those of a message of the app's own
	// kind or of a result (agent.Message.Details), and TypeApp's change.
	FirstKept    string          `json:"first_kept,omitempty"`
	TokensBefore int64           `json:"tokens_before,omitempty"`
	Reason       string          `json:"reason,omitempty"`
	Details      json.RawMessage `json:"details,omitempty"`

	// Pictures are the pictures of a message of the person's, which Append
	// saves as files and names in Images. They are never encoded.
	Pictures []ai.ImageContent `json:"-"`
}

// MessageEntry returns the entry of m as it is: the caller replaces what
// must not be kept (a secret) before. The pictures of a person's message
// go to Pictures; those of a tool result are only counted, and a message
// of the model's has none.
func MessageEntry(m agent.Message) Entry {
	e := Entry{Type: TypeMessage, Kind: m.Kind, ID: m.ID, At: m.At}
	switch m.Kind {
	case agent.KindAssistant:
		am, _ := m.Message.(ai.AssistantMessage)
		e.Content, e.API, e.ResponseModel, e.Stop, e.Usage, e.Effort = am.Content, am.API, am.ResponseModel, am.StopReason, UsageOf(am.Usage), am.Effort
		if am.Provider != "" || am.Model != "" {
			e.Model = &Model{Provider: am.Provider, ID: am.Model}
		}
	case agent.KindToolResult:
		tr, _ := m.Message.(ai.ToolResultMessage)
		e.Text, e.CallID, e.Tool, e.Error, e.Screens, e.Details = tr.Text(), tr.ToolCallID, tr.ToolName, tr.IsError, len(tr.Images()), m.Details
	default:
		e.Text, e.From, e.Quotes, e.Details = m.Text(), m.From, m.Quotes, m.Details
		for _, im := range m.Images() {
			if len(im.Data) > 0 {
				e.Pictures = append(e.Pictures, im)
			}
		}
	}
	return e
}

// AppEntry is a change of the app's own state of the conversation.
func AppEntry(details json.RawMessage) Entry { return Entry{Type: TypeApp, Details: details} }

// custom is the Details of an app entry an extension appended (pi's
// CustomEntry).
type custom struct {
	Type string          `json:"kind"`
	Data json.RawMessage `json:"data,omitempty"`
}

// CustomDetails are the Details of an extension's data.
func CustomDetails(customType string, data any) (json.RawMessage, error) {
	d, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return json.Marshal(custom{Type: customType, Data: d})
}

// Custom is the data of an app entry an extension appended as customType.
func (e Entry) Custom(customType string) (json.RawMessage, bool) {
	var c custom
	if e.Type != TypeApp || json.Unmarshal(e.Details, &c) != nil || c.Type != customType {
		return nil, false
	}
	return c.Data, true
}

// SendEntry is the entry of agent.TurnStart.
func SendEntry(id string, parts []string) Entry {
	return Entry{Type: TypeSend, ID: id, Parts: parts}
}

// ClearEntry is the entry of agent.Cleared.
func ClearEntry(ids []string) Entry { return Entry{Type: TypeClear, IDs: ids} }

// StretchEntry says the conversation goes on, continued by an agent (by)
// or the person (empty).
func StretchEntry(by string) Entry { return Entry{Type: TypeStretch, By: by} }

// The queues of a TypeQueued entry.
const (
	QueueSteer    = "steer"
	QueueFollowUp = "follow_up"
)

// Why queued messages left their queue unread (TypeUnqueued).
const (
	// ReasonTaken: the person took them back into the box; their pictures
	// go.
	ReasonTaken = "taken"
	// ReasonReturned: the conversation stopped and gave the person's own
	// back; they keep their pictures until taken.
	ReasonReturned = "returned"
	// ReasonStopped: the conversation stopped and dropped them.
	ReasonStopped = "stopped"
)

// QueuedEntry is a message sent to the conversation that the model has not
// read yet, in queue, with its pictures (saved as files, as a message's)
// and details.
func QueuedEntry(m agent.Message, queue string) Entry {
	e := Entry{Type: TypeQueued, ID: m.ID, At: m.At, Text: m.Text(), Quotes: m.Quotes, From: m.From, Details: m.Details, Queue: queue}
	for _, im := range m.Images() {
		if len(im.Data) > 0 {
			e.Pictures = append(e.Pictures, im)
		}
	}
	return e
}

// UnqueuedEntry says queued messages left their queue unread, for reason.
// Their pictures go, but those of a message ReasonReturned keeps, which go
// once it is ReasonTaken.
func UnqueuedEntry(reason string, ids ...string) Entry {
	return Entry{Type: TypeUnqueued, IDs: ids, Reason: reason}
}

// EndEntry says the stretch ended; met is nil unless a scheduled task's
// condition was answered.
func EndEntry(end, summary string, met *bool) Entry {
	return Entry{Type: TypeEnd, End: end, Summary: summary, Met: met}
}

// ModelEntry says the conversation goes on with m.
func ModelEntry(m Model) Entry { return Entry{Type: TypeModel, Model: &m} }

// ThinkingEntry says the conversation goes on at thinking level l.
func ThinkingEntry(l ai.ThinkingLevel) Entry { return Entry{Type: TypeThinking, Thinking: l} }

// CompactionEntry is the entry of agent.Compacted.
func CompactionEntry(e agent.Compacted) Entry {
	c := e.Compaction
	return Entry{Type: TypeCompaction, ID: e.Message.ID, At: e.Message.At, Summary: c.Summary,
		Model: &Model{Provider: c.Model.Provider, ID: c.Model.ID}, Usage: UsageOf(c.Usage),
		FirstKept: c.FirstKept, TokensBefore: c.TokensBefore, Reason: string(e.Reason), Details: c.Details}
}

// UsageEntry is what requests to m used that no other entry keeps.
func UsageEntry(m ai.Model, u ai.Usage) Entry {
	return Entry{Type: TypeUsage, Model: &Model{Provider: m.Provider, ID: m.ID}, Usage: UsageOf(u)}
}

// compactionOf is the compaction of a TypeCompaction entry.
func compactionOf(e Entry) agent.Compaction {
	c := agent.Compaction{Summary: e.Summary, FirstKept: e.FirstKept, TokensBefore: e.TokensBefore, Details: e.Details}
	if e.Model != nil {
		c.Model = ai.Model{Provider: e.Model.Provider, ID: e.Model.ID}
	}
	if e.Usage != nil {
		c.Usage = e.Usage.LLM()
	}
	return c
}

// kindPattern is what a message's kind may be.
var kindPattern = regexp.MustCompile(`^[a-z_]+$`)

func (e Entry) check() error {
	switch e.Type {
	case TypeMessage:
		if !kindPattern.MatchString(string(e.Kind)) {
			return fmt.Errorf("transcript: unknown kind %q", e.Kind)
		}
		if e.ID == "" {
			return errors.New("transcript: a message needs an id")
		}
	case TypeSend:
		if e.ID == "" {
			return errors.New("transcript: a send needs an id")
		}
	case TypeClear:
		if len(e.IDs) == 0 {
			return errors.New("transcript: a clear needs ids")
		}
	case TypeStretch:
	case TypeQueued:
		if e.ID == "" {
			return errors.New("transcript: a queued message needs an id")
		}
		if e.Queue != QueueSteer && e.Queue != QueueFollowUp {
			return fmt.Errorf("transcript: unknown queue %q", e.Queue)
		}
	case TypeUnqueued:
		if len(e.IDs) == 0 {
			return errors.New("transcript: an unqueued entry needs ids")
		}
		if e.Reason != ReasonTaken && e.Reason != ReasonReturned && e.Reason != ReasonStopped {
			return fmt.Errorf("transcript: unknown reason %q", e.Reason)
		}
	case TypeEnd:
		if e.End == "" {
			return errors.New("transcript: an end entry needs its end")
		}
	case TypeModel:
		if e.Model == nil || e.Model.ID == "" {
			return errors.New("transcript: a model entry needs its model")
		}
	case TypeThinking:
		if !slices.Contains(ai.ThinkingLevels, e.Thinking) {
			return fmt.Errorf("transcript: unknown thinking level %q", e.Thinking)
		}
	case TypeCompaction:
		if e.ID == "" || e.FirstKept == "" {
			return errors.New("transcript: a compaction needs its id and the first message it keeps")
		}
	case TypeUsage:
		if e.Usage == nil {
			return errors.New("transcript: a usage entry needs its usage")
		}
	case TypeApp:
		if len(e.Details) == 0 {
			return errors.New("transcript: an app entry needs its details")
		}
	default:
		return fmt.Errorf("transcript: unknown type %q", e.Type)
	}
	return nil
}
