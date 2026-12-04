// Package compaction keeps a conversation within its model's window: it
// summarizes the older messages with the model and keeps the newest as
// they are. It works on the agent's wire and never writes anything; the
// summary requests go through a StreamFunc.
package compaction

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"slices"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// Settings say when to compact and how much to keep.
type Settings struct {
	Enabled bool
	// ReserveTokens is the room left in the window for the next answer: a
	// context larger than the window less this is compacted.
	ReserveTokens int64
	// KeepRecentTokens is about how much of the newest context stays as it
	// is; KeepResults newest results stay too, with their calls.
	KeepRecentTokens int64
	KeepResults      int
}

// DefaultSettings are the settings of a new conversation.
var DefaultSettings = Settings{Enabled: true, ReserveTokens: 16384, KeepRecentTokens: 20000, KeepResults: ai.KeepResults}

// Hooks are the application's part of a compaction. Each nil hook is the
// default.
type Hooks struct {
	Prompts Prompts
	// TurnStart says a message of the log starts a turn. A send starts one
	// when one of its parts does. Nil is KindSaid and KindSummary.
	TurnStart func(m agent.Message) bool
	// Result is what the summary reads of a result. Nil is ResultText.
	Result func(r ai.ToolResultMessage) string
	// Details makes the compaction's own data from the previous one's and
	// the log messages being summarized, and the text appended to the
	// model's summary. Nil keeps the previous data and appends nothing.
	Details func(prev json.RawMessage, summarized []agent.Message) (json.RawMessage, string)
}

// StreamFunc makes a request: ai.Models.Stream, or what stands in for it.
type StreamFunc func(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent]

var (
	// ErrIncomplete: the summary hit the model's output limit.
	ErrIncomplete = errors.New("generation hit the token cap and the summary is incomplete")
	// ErrToolCall: the model called a tool instead of summarizing.
	ErrToolCall = errors.New("the model called a tool")
	// ErrRefused: the model declined to summarize.
	ErrRefused = errors.New("the model declined")
)

// imageChars is what a picture counts as: about the 1,500 tokens of a
// phone's screenshot.
const imageChars = 6000

// EstimateTokens is about how many tokens m takes in a request, at 4
// characters a token.
func EstimateTokens(m ai.Message) int64 {
	chars := 0
	switch m := m.(type) {
	case ai.UserMessage:
		chars = len(m.Text())
		switch n := len(m.Images()); {
		case m.Cleared && n > 0:
			chars += len(ai.ClearedText)
		default:
			chars += imageChars * n
		}
	case ai.AssistantMessage:
		for _, c := range m.Content {
			switch c := c.(type) {
			case ai.TextContent:
				chars += len(c.Text)
			case ai.ThinkingContent:
				chars += len(c.Thinking)
			case ai.ToolCall:
				args, _ := ai.Marshal(c.Arguments)
				chars += len(c.Name) + len(args)
			case ai.OpaqueContent:
				chars += len(c.JSON)
			}
		}
	case ai.ToolResultMessage:
		if m.Cleared {
			chars = len(ai.ClearedText)
		} else {
			chars = len(m.Text()) + imageChars*len(m.Images())
		}
	}
	return int64(chars+3) / 4
}

// ContextTokens is the context an answer's usage says the request had.
func ContextTokens(u ai.Usage) int64 {
	if u.TotalTokens > 0 {
		return u.TotalTokens
	}
	return u.Input + u.Output + u.CacheRead + u.CacheWrite
}

// ContextUsage is m's usage, when it tells the context's size: not for a
// failed or cut-off answer, nor one without usage.
func ContextUsage(m ai.AssistantMessage) (ai.Usage, bool) {
	ok := m.StopReason != ai.StopReasonError && m.StopReason != ai.StopReasonAborted && ContextTokens(m.Usage) > 0
	return m.Usage, ok
}

// LastUsage is the usage of the last answer of wire that tells the
// context's size, nil when none does. The turns a compaction kept have no
// usage (agent.ApplyCompaction), so it is never one from before the
// latest summary.
func LastUsage(wire []ai.Message) *ai.Usage {
	for _, m := range slices.Backward(wire) {
		if a, ok := m.(ai.AssistantMessage); ok {
			if u, ok := ContextUsage(a); ok {
				return &u
			}
		}
	}
	return nil
}

// EstimateContextTokens is the size of msgs in tokens: usage, the last
// answer's, and an estimate of the messages after the last assistant
// message; with no usage, an estimate of every message.
func EstimateContextTokens(msgs []ai.Message, usage *ai.Usage) int64 {
	var tokens int64
	from := 0
	if usage != nil && ContextTokens(*usage) > 0 {
		tokens = ContextTokens(*usage)
		for i, m := range slices.Backward(msgs) {
			if _, ok := m.(ai.AssistantMessage); ok {
				from = i + 1
				break
			}
		}
	}
	for _, m := range msgs[from:] {
		tokens += EstimateTokens(m)
	}
	return tokens
}

// ShouldCompact says a context of tokens no longer leaves the reserve free
// in a window of that many tokens. An unknown window (0) never does.
func ShouldCompact(tokens, window int64, s Settings) bool {
	return s.Enabled && window > 0 && tokens > window-s.ReserveTokens
}

// SummaryInputTokens is an estimate of the input of a request that
// summarizes msgs whole: the system prompt, msgs as Compact serializes
// them, and the longer of the instructions.
func SummaryInputTokens(msgs []ai.Message, h Hooks) int64 {
	pr := h.Prompts.or(DefaultPrompts)
	chars := len(pr.System) + len(Serialize(msgs, h.Result)) + max(len(pr.Summary), len(pr.Update)+len("<previous-summary>\n\n</previous-summary>\n\n")) +
		len("<conversation>\n\n</conversation>\n\n")
	return int64(chars+3) / 4
}

// Cut is where a compaction cuts the wire.
type Cut struct {
	// FirstKept is the index of the first message kept.
	FirstKept int
	// TurnStart is the index of the start of the turn the cut splits, -1
	// when it splits none; Split says it splits one.
	TurnStart int
	Split     bool
}

// FindCutPoint finds where to cut wire[start:] so that about keepRecent
// tokens stay. turnStart[i] says wire[i] starts a turn. The cut is never
// at a result, so a result stays with its call, and never after the call
// of the oldest of the keepResults newest results.
func FindCutPoint(wire []ai.Message, turnStart []bool, start int, keepRecent int64, keepResults int) Cut {
	var points []int
	for i := start; i < len(wire); i++ {
		if _, ok := wire[i].(ai.ToolResultMessage); !ok {
			points = append(points, i)
		}
	}
	if len(points) == 0 {
		return Cut{FirstKept: start, TurnStart: -1}
	}
	cut := points[0]
	var kept int64
	for i := len(wire) - 1; i >= start; i-- {
		t := EstimateTokens(wire[i])
		if t == 0 {
			continue
		}
		if kept += t; kept >= keepRecent {
			j, _ := slices.BinarySearch(points, i)
			cut = points[min(j, len(points)-1)]
			break
		}
	}
	if limit := newestResults(wire, start, keepResults); cut > limit {
		j, found := slices.BinarySearch(points, limit)
		if !found {
			j--
		}
		cut = points[max(j, 0)]
	}
	if turnStart[cut] {
		return Cut{FirstKept: cut, TurnStart: -1}
	}
	for i := cut - 1; i >= start; i-- {
		if turnStart[i] {
			return Cut{FirstKept: cut, TurnStart: i, Split: true}
		}
	}
	return Cut{FirstKept: cut, TurnStart: -1}
}

// newestResults is the index of the call of the oldest of the n newest
// results in wire[start:] (the result's own index when its call is not
// there), or len(wire) when there is none.
func newestResults(wire []ai.Message, start, n int) int {
	oldest := -1
	for i := len(wire) - 1; i >= start && n > 0; i-- {
		if _, ok := wire[i].(ai.ToolResultMessage); ok {
			oldest, n = i, n-1
		}
	}
	if oldest < 0 {
		return len(wire)
	}
	id := wire[oldest].(ai.ToolResultMessage).ToolCallID
	for j := oldest - 1; j >= start; j-- {
		if a, ok := wire[j].(ai.AssistantMessage); ok && slices.ContainsFunc(a.ToolCalls(), func(c ai.ToolCall) bool { return c.ID == id }) {
			return j
		}
	}
	return oldest
}

// Preparation is what a compaction summarizes and what it keeps.
type Preparation struct {
	// FirstKept is the index in the wire of the first message kept, and
	// FirstKeptID its id.
	FirstKept   int
	FirstKeptID string
	// History is summarized; TurnPrefix, the start of the turn the cut
	// splits, is summarized apart.
	History    []ai.Message
	TurnPrefix []ai.Message
	Split      bool
	// Summarized are the log messages of History and TurnPrefix.
	Summarized   []agent.Message
	TokensBefore int64
	Previous     *agent.Compaction
}

// Prepare finds what to summarize of r. It reports false when there is
// nothing.
func Prepare(r agent.CompactRequest, s Settings, h Hooks) (*Preparation, bool) {
	start := 0
	if r.Previous != nil {
		start = min(1, len(r.Wire))
	}
	parts := partsOf(r)
	isStart := h.TurnStart
	if isStart == nil {
		isStart = func(m agent.Message) bool { return m.Kind == agent.KindSaid || m.Kind == agent.KindSummary }
	}
	turnStart := make([]bool, len(r.Wire))
	for i, m := range r.Wire {
		_, user := m.(ai.UserMessage)
		turnStart[i] = user && slices.ContainsFunc(parts[i], isStart)
	}
	cut := FindCutPoint(r.Wire, turnStart, start, s.KeepRecentTokens, s.KeepResults)
	if cut.FirstKept == start {
		return nil, false
	}
	historyEnd := cut.FirstKept
	if cut.Split {
		historyEnd = cut.TurnStart
	}
	p := &Preparation{
		FirstKept:    cut.FirstKept,
		FirstKeptID:  idAt(r.IDs, cut.FirstKept),
		History:      r.Wire[start:historyEnd],
		Split:        cut.Split,
		Summarized:   slices.Concat(parts[start:cut.FirstKept]...),
		TokensBefore: EstimateContextTokens(r.Wire, LastUsage(r.Wire)),
		Previous:     r.Previous,
	}
	if cut.Split {
		p.TurnPrefix = r.Wire[cut.TurnStart:cut.FirstKept]
	}
	return p, true
}

// partsOf are the log messages of each message of r.Wire.
func partsOf(r agent.CompactRequest) [][]agent.Message {
	byID := make(map[string]int, len(r.Messages))
	for i, m := range r.Messages {
		byID[m.ID] = i
	}
	out := make([][]agent.Message, len(r.Wire))
	for i, m := range r.Wire {
		id := idAt(r.IDs, i)
		ids := []string{id}
		if _, user := m.(ai.UserMessage); user && r.Sends[id] != nil {
			ids = r.Sends[id]
		}
		for _, id := range ids {
			if j, ok := byID[id]; ok && id != "" {
				out[i] = append(out[i], r.Messages[j])
			}
		}
	}
	return out
}

func idAt(ids []string, i int) string {
	if i < len(ids) {
		return ids[i]
	}
	return ""
}

// Compact summarizes what p prepared with the model m. A split turn's
// start is summarized apart and appended. On an error, the Compaction's
// Usage is what the requests used.
func Compact(ctx context.Context, p *Preparation, m ai.Model, stream StreamFunc, o ai.Options, h Hooks) (agent.Compaction, error) {
	pr := h.Prompts.or(DefaultPrompts)
	c := agent.Compaction{FirstKept: p.FirstKeptID, TokensBefore: p.TokensBefore, Model: m}
	var prev string
	if p.Previous != nil {
		prev, c.Details = p.Previous.Summary, p.Previous.Details
	}
	ask := func(label, prompt string) (string, error) {
		msg, err := complete(ctx, stream, m, ai.Context{SystemPrompt: pr.System, Messages: []ai.Message{ai.UserText(prompt)}}, o)
		c.Usage = addUsage(c.Usage, msg.Usage)
		if err := failure(msg, err); err != nil {
			return "", fmt.Errorf("compaction: %s failed: %w", label, err)
		}
		return msg.Text(), nil
	}
	history := func() (string, error) {
		prompt := "<conversation>\n" + Serialize(p.History, h.Result) + "\n</conversation>\n\n"
		if prev == "" {
			return ask("summarization", prompt+pr.Summary)
		}
		return ask("summarization", prompt+"<previous-summary>\n"+prev+"\n</previous-summary>\n\n"+pr.Update)
	}
	var summary string
	var err error
	if p.Split && len(p.TurnPrefix) > 0 {
		summary = cmp.Or(prev, "No prior history.")
		if len(p.History) > 0 {
			if summary, err = history(); err != nil {
				return c, err
			}
		}
		prefix, err := ask("turn prefix summarization", "# Conversation\n"+Serialize(p.TurnPrefix, h.Result)+"\n\n# Instructions\n"+pr.TurnPrefix)
		if err != nil {
			return c, err
		}
		summary += "\n\n---\n\n**Turn Context (split turn):**\n\n" + prefix
	} else if summary, err = history(); err != nil {
		return c, err
	}
	if h.Details != nil {
		var appendix string
		c.Details, appendix = h.Details(c.Details, p.Summarized)
		summary += appendix
	}
	c.Summary = summary
	return c, nil
}

// complete is the answer of a request, whole.
func complete(ctx context.Context, stream StreamFunc, m ai.Model, c ai.Context, o ai.Options) (ai.AssistantMessage, error) {
	for ev := range stream(ctx, m, c, o) {
		switch ev := ev.(type) {
		case ai.DoneEvent:
			return ev.Message, nil
		case ai.ErrorEvent:
			return ev.Error, ev.Err
		}
	}
	return ai.AssistantMessage{}, errors.New("the answer ended without its last event")
}

// failure is why a summary answer must not be kept, or nil.
func failure(msg ai.AssistantMessage, err error) error {
	switch {
	case err != nil:
		return err
	case msg.StopReason == ai.StopReasonError || msg.StopReason == ai.StopReasonAborted:
		return errors.New(cmp.Or(msg.ErrorMessage, "unknown error"))
	case msg.StopReason == ai.StopReasonLength:
		return ErrIncomplete
	case msg.StopReason == ai.StopReasonRefused:
		return ErrRefused
	case len(msg.ToolCalls()) > 0:
		return ErrToolCall
	}
	return nil
}

func addUsage(a, b ai.Usage) ai.Usage {
	return ai.Usage{
		Input:       a.Input + b.Input,
		Output:      a.Output + b.Output,
		CacheRead:   a.CacheRead + b.CacheRead,
		CacheWrite:  a.CacheWrite + b.CacheWrite,
		TotalTokens: a.TotalTokens + b.TotalTokens,
	}
}
