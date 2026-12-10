package runtime

import (
	"context"
	"encoding/json"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/compaction"
	"github.com/zero-agentic/automan/harness/session"
)

// errTooLong ends a stretch whose conversation a summary could not bring
// back under its model's window.
var errTooLong = &ai.APIError{Kind: ai.ErrOverflow, Message: "the task outgrew what the model can read at once"}

// Compacting is a summary being written.
type Compacting struct {
	Reason  agent.CompactReason
	Started time.Time
}

// Compaction is a summary of the start of a conversation.
type Compaction struct {
	At     time.Time
	Reason agent.CompactReason
	// TokensBefore is the context it summarized.
	TokensBefore int64
	// Cost and Tokens are what its requests used, as Status counts them.
	Cost   float64
	Tokens int64
}

// Compact makes the conversation's next request, in the stretch that runs
// or the next one, summarize the start of the conversation first, whatever
// its size (agent.CompactManual).
func (s *AgentSession[A]) Compact() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.agent != nil {
		s.agent.CompactNext()
		return
	}
	// Read back from its file: the agent loaded for the next stretch
	// compacts.
	s.compactNext = true
}

// compact is the agent's Config.Compact: before a request, a summary when
// the context leaves the model's reserve no longer free, or when asked
// (Compact); after the model could not read the conversation, one at once.
// What the summary used counts as a turn's usage does, also when it failed.
func (s *AgentSession[A]) compact(ctx context.Context, r agent.CompactRequest) (*agent.Compaction, error) {
	settings, hooks := compaction.DefaultSettings, s.compactionHooks()
	window := int64(r.Model.ContextWindow)
	if r.Reason == agent.CompactThreshold && !compaction.ShouldCompact(compaction.EstimateContextTokens(r.Wire), window, settings) {
		return nil, nil
	}
	p, ok := compaction.Prepare(r, settings, hooks)
	if !ok {
		return nil, nil
	}
	// What the summary keeps would leave the context above the threshold
	// whatever the summary says.
	if kept, _, ok := agent.ApplyCompaction(r.Wire, r.IDs, "", agent.Compaction{FirstKept: p.FirstKeptID}); !ok ||
		compaction.ShouldCompact(compaction.EstimateContextTokens(kept), window, settings) {
		return nil, nil
	}
	s.Update(func(st *Status[A]) {
		st.Compacting, st.CompactFailed, st.CompactFailedAt = &Compacting{Reason: r.Reason, Started: time.Now()}, "", time.Time{}
	})
	c, err := compaction.Compact(ctx, p, r.Model, s.o.Stream, r.Options, hooks)
	if err == nil {
		if after, _, ok := agent.ApplyCompaction(r.Wire, r.IDs, "", c); ok &&
			compaction.ShouldCompact(compaction.EstimateContextTokens(after), window, settings) {
			err = errTooLong
		}
	}
	now := time.Now()
	s.o.Usage.Add(now, r.Model, c.Usage)
	if err != nil && c.Usage != (ai.Usage{}) {
		// Not applied, so no compaction entry keeps its usage.
		s.mu.Lock()
		s.writeLocked(session.UsageEntry(r.Model, c.Usage))
		s.mu.Unlock()
	}
	s.Update(func(st *Status[A]) {
		st.Compacting = nil
		st.Tokens += tokensOf(c.Usage)
		if cost, ok := ai.CalculateCost(r.Model, now, c.Usage); ok {
			st.Cost += cost
		}
		if err != nil && ctx.Err() == nil {
			st.CompactFailed, st.CompactFailedAt = err.Error(), now
		}
	})
	return &c, err
}

// compactionHooks are Options.Compaction with the custom instructions of
// the latest stretch.
func (s *AgentSession[A]) compactionHooks() compaction.Hooks {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.o.Compaction
	h.CustomInstructions = s.instructions
	return h
}

// compacted shows a compaction the agent applied: in the status's list, and
// in its context, estimated until the next answer tells it.
func (s *AgentSession[A]) compacted(e agent.Compacted) {
	c := e.Compaction
	s.mu.Lock()
	a := s.agent
	s.mu.Unlock()
	var wire []ai.Message
	if a != nil {
		wire = a.Snapshot().Wire
	}
	cost, _ := ai.CalculateCost(c.Model, e.Message.At, c.Usage)
	s.Update(func(st *Status[A]) {
		st.Compactions = append(st.Compactions[:len(st.Compactions):len(st.Compactions)], Compaction{At: e.Message.At, Reason: e.Reason,
			TokensBefore: c.TokensBefore, Cost: cost, Tokens: tokensOf(c.Usage)})
		st.Context.Tokens, st.Context.Estimated = compaction.EstimateContextTokens(wire), true
	})
}

func tokensOf(u ai.Usage) int64 { return u.Input + u.Output + u.CacheRead + u.CacheWrite }

// scrubJSON is raw with f applied to each of its strings; raw as it is
// when it is not JSON.
func scrubJSON(raw json.RawMessage, f func(string) string) json.RawMessage {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return raw
	}
	var walk func(v any) any
	walk = func(v any) any {
		switch v := v.(type) {
		case string:
			return f(v)
		case []any:
			for i := range v {
				v[i] = walk(v[i])
			}
		case map[string]any:
			for k := range v {
				v[k] = walk(v[k])
			}
		}
		return v
	}
	b, err := ai.Marshal(walk(v))
	if err != nil {
		return raw
	}
	return b
}
