package transcript

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// The types of a line. The first line of a file is a TypeHeader; every other
// line is one of the rest.
const (
	TypeHeader  = "transcript"
	TypeMessage = "message"
	TypeSend    = "send"
	TypeClear   = "clear"
	TypeState   = "state"
	TypeTask    = "task"
	TypeEnd     = "end"
)

// Picture is a picture the person shared, kept as a file next to the
// transcript (<id>.files/<File>). It is the only form of a picture in an
// entry: the bytes are never part of a line.
type Picture struct {
	File string `json:"file"`
	MIME string `json:"mime,omitempty"`
}

// Call is a tool call of the model's.
type Call struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
	Bad  string         `json:"bad,omitempty"`
}

// Usage is what one request used.
type Usage struct {
	Input      int64 `json:"in,omitempty"`
	Output     int64 `json:"out,omitempty"`
	CacheRead  int64 `json:"cache_read,omitempty"`
	CacheWrite int64 `json:"cache_write,omitempty"`
}

// UsageOf returns t as a Usage, nil when t is zero.
func UsageOf(t llm.Tokens) *Usage {
	if t == (llm.Tokens{}) {
		return nil
	}
	return &Usage{Input: t.Input, Output: t.Output, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite}
}

// Tokens returns u as llm.Tokens.
func (u Usage) Tokens() llm.Tokens {
	return llm.Tokens{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite}
}

// Entry is one line of a transcript after its header. Which fields are
// used depends on Type; make one with the constructors below.
//
// The field order is the order on the line: readers that only want the
// type and kind of a line (Stat) look at its first bytes.
type Entry struct {
	Type string     `json:"type"`
	Kind agent.Kind `json:"kind,omitempty"`
	// ID is the id of the message (TypeMessage), or of the wire message a
	// TypeSend makes (agent.TurnStart.ID). Other entries have none.
	ID string    `json:"id,omitempty"`
	At time.Time `json:"at"`

	// TypeMessage. A message of the person's kinds (task, resume, said,
	// guide, note, nudge, summary) has From, Text, Quotes and Images; an
	// assistant message Text, Calls, Raw, API and Usage; a tool result
	// Text, CallID, Error and Screens.
	From   string    `json:"from,omitempty"`
	Text   string    `json:"text,omitempty"`
	Quotes []string  `json:"quotes,omitempty"`
	Images []Picture `json:"images,omitempty"`
	// Screens is how many pictures a tool result had. Only the number is
	// kept.
	Screens int             `json:"screens,omitempty"`
	Calls   []Call          `json:"calls,omitempty"`
	Raw     json.RawMessage `json:"raw,omitempty"`
	API     string          `json:"api,omitempty"`
	CallID  string          `json:"call,omitempty"`
	Error   bool            `json:"error,omitempty"`
	Usage   *Usage          `json:"usage,omitempty"`

	// TypeSend: the ids of the messages composed into the user message
	// of one request. The results before it are the tool_result messages
	// since the last send.
	Parts []string `json:"parts,omitempty"`
	// TypeClear: the ids newly marked Cleared.
	// TypeState: Dropped are the ids newly marked Dropped.
	IDs      []string `json:"ids,omitempty"`
	NoImages bool     `json:"no_images,omitempty"`
	Dropped  []string `json:"dropped,omitempty"`
	// TypeTask: the gateway task a later stretch of the transcript runs
	// as.
	Task string `json:"task,omitempty"`
	// TypeEnd: how the task ended (the harness's value) and its summary.
	End     string `json:"end,omitempty"`
	Summary string `json:"summary,omitempty"`

	// Pictures are the pictures of a message of the person's, which Append
	// saves as files and names in Images. They are never encoded.
	Pictures []llm.Image `json:"-"`
}

// MessageEntry returns the entry of m as it is: the caller replaces what
// must not be kept (a secret) before. The pictures of a person's message
// go to Pictures; those of a tool result are only counted, and a message
// of the model's has none.
func MessageEntry(m agent.Message) Entry {
	e := Entry{Type: TypeMessage, Kind: m.Kind, ID: m.ID, At: m.At, Text: m.Text}
	switch m.Kind {
	case agent.KindAssistant:
		for _, c := range m.Calls {
			e.Calls = append(e.Calls, Call{ID: c.ID, Name: c.Name, Args: c.Args, Bad: c.Bad})
		}
		e.Raw, e.API = m.Raw, m.API
	case agent.KindToolResult:
		e.CallID, e.Error, e.Screens = m.CallID, m.IsError, len(m.Images)
	default:
		e.From, e.Quotes = m.From, m.Quotes
		for _, im := range m.Images {
			if len(im.Data) > 0 {
				e.Pictures = append(e.Pictures, im)
			}
		}
	}
	return e
}

// SendEntry is the entry of agent.TurnStart.
func SendEntry(id string, parts []string) Entry {
	return Entry{Type: TypeSend, ID: id, Parts: parts}
}

// ClearEntry is the entry of agent.Cleared.
func ClearEntry(ids []string) Entry { return Entry{Type: TypeClear, IDs: ids} }

// StateEntry is the entry of agent.State.
func StateEntry(noImages bool, dropped []string) Entry {
	return Entry{Type: TypeState, NoImages: noImages, Dropped: dropped}
}

// TaskEntry says the transcript goes on as the gateway task id.
func TaskEntry(id string) Entry { return Entry{Type: TypeTask, Task: id} }

// EndEntry says the task ended.
func EndEntry(end, summary string) Entry { return Entry{Type: TypeEnd, End: end, Summary: summary} }

// kinds are the kinds a message may have.
var kinds = []agent.Kind{agent.KindTask, agent.KindResume, agent.KindSaid, agent.KindGuide, agent.KindNote,
	agent.KindNudge, agent.KindAssistant, agent.KindToolResult, agent.KindSummary}

func (e Entry) check() error {
	switch e.Type {
	case TypeMessage:
		if !slices.Contains(kinds, e.Kind) {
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
	case TypeState:
	case TypeTask:
		if e.Task == "" {
			return errors.New("transcript: a task entry needs a task id")
		}
	case TypeEnd:
		if e.End == "" {
			return errors.New("transcript: an end entry needs its end")
		}
	default:
		return fmt.Errorf("transcript: unknown type %q", e.Type)
	}
	return nil
}
