package agent

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// CompactReason says why a conversation is compacted.
type CompactReason string

const (
	// CompactThreshold: before a request, for a context near the model's
	// window.
	CompactThreshold CompactReason = "threshold"
	// CompactOverflow: the model could not read the conversation; the
	// request goes again after.
	CompactOverflow CompactReason = "overflow"
	// CompactManual: the app asked (Agent.Compact).
	CompactManual CompactReason = "manual"
)

// CompactRequest is the conversation Config.Compact may compact, as the
// next request would send it.
type CompactRequest struct {
	Reason CompactReason
	// Model and Options are those of the next request.
	Model   ai.Model
	Options ai.Options
	// Wire and IDs are as Snapshot has them; Messages is the log, and Sends
	// the ids of the log messages each user message of Wire was composed
	// of, by its id (a user message missing from it was composed of the log
	// message of its own id).
	Wire     []ai.Message
	IDs      []string
	Messages []Message
	Sends    map[string][]string
	// Previous is the latest compaction, whose summary is Wire[0]; nil is
	// none.
	Previous *Compaction
}

// Compaction is a summary of the start of a conversation.
type Compaction struct {
	// Summary is the summary as the model reads it, without its wrapper.
	Summary string
	// FirstKept is the id of the first message of the wire kept after the
	// summary.
	FirstKept    string
	TokensBefore int64
	// Model wrote the summary, and Usage is what its requests used.
	Model ai.Model
	Usage ai.Usage
	// Details are the app's own data, carried to the next compaction.
	Details json.RawMessage
}

// errNoFirstKept: a compaction keeps the wire from a message it does not
// have.
var errNoFirstKept = errors.New("agent: the compaction keeps a message the conversation does not have")

const (
	summaryPrefix = "The conversation history before this point was compacted into the following summary:\n\n<summary>\n"
	summarySuffix = "\n</summary>"
)

// SummaryText is the user message a summary is to the model.
func SummaryText(summary string) string { return summaryPrefix + summary + summarySuffix }

// ApplyCompaction is the wire after c: the summary, a user message of the
// id id, then the messages from c.FirstKept on, the model's turns among
// them as another model's, without their thinking, their opaque blocks,
// their signatures and their usage. It reports false when the wire has no
// message c.FirstKept.
func ApplyCompaction(wire []ai.Message, ids []string, id string, c Compaction) ([]ai.Message, []string, bool) {
	i := slices.Index(ids, c.FirstKept)
	if i < 0 || c.FirstKept == "" {
		return nil, nil, false
	}
	w := []ai.Message{ai.UserText(SummaryText(c.Summary))}
	for _, m := range wire[i:] {
		if a, ok := m.(ai.AssistantMessage); ok {
			m = foreign(a)
		}
		w = append(w, m)
	}
	return w, append([]string{id}, ids[i:]...), true
}

// foreign is the model's turn as a summary keeps it.
func foreign(a ai.AssistantMessage) ai.AssistantMessage {
	var content []ai.Content
	for _, c := range a.Content {
		switch c := c.(type) {
		case ai.TextContent:
			c.TextSignature = ""
			content = append(content, c)
		case ai.ToolCall:
			c.ThoughtSignature = ""
			content = append(content, c)
		}
	}
	a.Content, a.Usage = content, ai.Usage{}
	return a
}

// Compact compacts the conversation now (CompactManual), while no Run
// goes: ErrRunning while one does. It reports whether it compacted.
func (a *Agent) Compact(ctx context.Context) (bool, error) {
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return false, ErrRunning
	}
	a.running = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.running = false
		a.mu.Unlock()
	}()
	if err := a.keyFor(ctx); err != nil {
		return false, err
	}
	r := &run{a: a, ctx: ctx, start: time.Now()}
	return r.compact(CompactManual)
}

// compact asks Config.Compact to compact the conversation, and applies
// what it gives. It counts what the summary used, also when it failed.
func (r *run) compact(reason CompactReason) (bool, error) {
	a := r.a
	if a.cfg.Compact == nil {
		return false, nil
	}
	a.mu.Lock()
	if len(a.wire) == 0 {
		a.mu.Unlock()
		return false, nil
	}
	req := CompactRequest{Reason: reason, Model: a.model, Options: a.options(), Wire: slices.Clone(a.wire), IDs: slices.Clone(a.ids),
		Messages: slices.Clone(a.log), Sends: maps.Clone(a.sends), Previous: a.compaction}
	a.mu.Unlock()
	ctx, cancel := r.budget()
	c, err := a.cfg.Compact(ctx, req)
	cancel()
	if c != nil {
		r.count(c.Model, c.Usage)
	}
	if err != nil || c == nil {
		return false, err
	}
	a.mu.Lock()
	m := a.given(Message{Kind: KindSummary, Message: ai.UserText(c.Summary)})
	wire, ids, ok := ApplyCompaction(a.wire, a.ids, m.ID, *c)
	if !ok {
		a.mu.Unlock()
		return false, errNoFirstKept
	}
	a.byID[m.ID] = len(a.log)
	a.log = append(a.log, m)
	a.wire, a.ids, a.compaction = wire, ids, c
	a.mu.Unlock()
	a.emit(Compacted{Message: m, Compaction: *c, Reason: reason})
	return true, nil
}
