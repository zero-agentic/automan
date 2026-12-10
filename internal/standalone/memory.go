package standalone

import (
	"errors"

	"github.com/zero-agentic/automan/internal/operator"
)

// The notes the person keeps for Automan on this phone (operator.Memories):
// memory.json in the home, never shared with the computer or another
// phone. Tasks read them unless StartRequest.NoMemory, and the person
// keeps or drops each note a task suggests (AgentState.Suggested).

// MemoryState is a note as the screens show it.
type MemoryState struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // operator.Said or operator.Learned
	Text string `json:"text"`
	App  string `json:"app,omitempty"` // for learned: the app it is about
	// CreatedMS and UpdatedMS are Unix milliseconds; UpdatedMS is 0 for a
	// note never edited.
	CreatedMS int64 `json:"created_ms"`
	UpdatedMS int64 `json:"updated_ms,omitempty"`
}

// SuggestionState is a note the task suggested, until the person decides.
type SuggestionState struct {
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	App     string `json:"app,omitempty"`
	Kept    bool   `json:"kept,omitempty"`
	Dropped bool   `json:"dropped,omitempty"`
}

// The codes of the notes' errors.
const (
	CodeMemorySensitive = "memory_sensitive" // operator.ErrSensitive
	CodeMemoryLong      = "memory_long"      // operator.ErrMemoryLong: more than operator.MaxMemoryChars
	CodeMemoryFull      = "memory_full"      // operator.ErrMemoryFull: operator.MaxMemories already
	CodeMemoryEmpty     = "memory_empty"     // operator.ErrMemoryEmpty
	CodeMemoryGone      = "memory_gone"      // operator.ErrMemoryGone: no such note, or decided already
)

// MemoryCode is the code of a notes command's error, or "".
func MemoryCode(err error) string {
	switch {
	case errors.Is(err, operator.ErrSensitive):
		return CodeMemorySensitive
	case errors.Is(err, operator.ErrMemoryLong):
		return CodeMemoryLong
	case errors.Is(err, operator.ErrMemoryFull):
		return CodeMemoryFull
	case errors.Is(err, operator.ErrMemoryEmpty):
		return CodeMemoryEmpty
	case errors.Is(err, operator.ErrMemoryGone):
		return CodeMemoryGone
	}
	return ""
}

func suggestionStates(list []operator.Suggestion) []SuggestionState {
	if len(list) == 0 {
		return nil
	}
	out := make([]SuggestionState, len(list))
	for i, s := range list {
		out[i] = SuggestionState{Kind: string(s.Kind), Text: s.Text, App: s.App, Kept: s.Kept != nil, Dropped: s.Dropped}
	}
	return out
}

// Memories returns the notes, newest first.
func (c *Core) Memories() []MemoryState {
	list := c.mem.List()
	out := make([]MemoryState, 0, len(list))
	for _, m := range list {
		s := MemoryState{ID: m.ID, Kind: string(m.Kind), Text: m.Text, App: m.App, CreatedMS: m.Created.UnixMilli()}
		if !m.Updated.IsZero() {
			s.UpdatedMS = m.Updated.UnixMilli()
		}
		out = append(out, s)
	}
	return out
}

// AddMemory keeps a note the person wrote.
func (c *Core) AddMemory(text string) error {
	_, err := c.mem.Add(operator.Said, text, "")
	return err
}

// EditMemory changes a note's words.
func (c *Core) EditMemory(id, text string) error { return c.mem.Edit(id, text) }

// DeleteMemory forgets a note.
func (c *Core) DeleteMemory(id string) error { return c.mem.Delete(id) }

// DeleteAllMemories forgets every note.
func (c *Core) DeleteAllMemories() error { return c.mem.DeleteAll() }

// Keep keeps the note the task suggested at index i of
// AgentState.Suggested; Drop does not.
func (c *Core) Keep(i int) error {
	s, ok := c.conv()
	if !ok {
		return operator.ErrMemoryGone
	}
	return c.pilot.Keep(s.ID, i)
}

// Drop answers no to the note the task suggested at index i.
func (c *Core) Drop(i int) error {
	s, ok := c.conv()
	if !ok {
		return operator.ErrMemoryGone
	}
	return c.pilot.Drop(s.ID, i)
}
