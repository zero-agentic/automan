package runtime

import (
	"context"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/session"
)

// Restore reads a conversation back from its file, ended, as the outline
// has it: Continue or Start carries it on from the file's conversation, with
// its model and the limits it began with. A last stretch with no end was cut
// off (Interrupted). open is given the outline and the status made of it,
// whose App it fills in and which it may change, and returns the hooks.
func Restore[A any](ctx context.Context, o Options, path string, open func(ol session.Outline, st *Status[A]) (Hooks[A], error)) (*AgentSession[A], error) {
	resolve := o.Resolve
	if resolve == nil {
		resolve = func(m ai.Model) ai.Model { return m }
	}
	ol, err := session.ReadOutline(path, resolve)
	if err != nil {
		return nil, err
	}
	h := ol.Header
	cfg := Config{Model: ol.Model.LLM(), Thinking: ol.Thinking,
		Limits: agent.Limits{Steps: h.Limits.Steps, Time: time.Duration(h.Limits.TimeMS) * time.Millisecond, Cost: h.Limits.Cost}}
	st := Status[A]{ID: h.ID, Task: h.Words, By: h.By, Ref: h.Ref, Config: cfg, Priced: resolve(cfg.Model).Cost != nil,
		Started: h.Created, Continues: len(ol.Stretches) - 1, Context: Context{Tokens: ol.Context, Estimated: ol.Context == 0}}
	for _, c := range ol.Compactions {
		st.Compactions = append(st.Compactions, Compaction{At: c.At, Reason: agent.CompactReason(c.Reason), TokensBefore: c.TokensBefore,
			Cost: c.Cost, Tokens: tokensOf(c.Tokens)})
	}
	for _, w := range ol.Switches {
		st.Switches = append(st.Switches, Switch{At: w.At, Provider: w.Model.Provider, Model: w.Model.ID})
	}
	for i, x := range ol.Stretches {
		y := Stretch{Started: x.Started, Ended: x.Ended, By: x.By, Opening: x.Opening, End: End(x.End), Summary: x.Summary, Met: x.Met,
			Steps: x.Results, Cost: x.Cost, Tokens: x.Tokens.Input + x.Tokens.Output + x.Tokens.CacheRead + x.Tokens.CacheWrite}
		if y.Ended.IsZero() {
			y.Ended, y.End = ol.Last, Interrupted
		}
		st.Steps, st.Cost, st.Tokens = st.Steps+y.Steps, st.Cost+y.Cost, st.Tokens+y.Tokens
		if i < len(ol.Stretches)-1 {
			st.Worked += max(0, y.Ended.Sub(y.Started))
		}
		st.Stretches = append(st.Stretches, y)
	}
	last := st.Stretches[len(st.Stretches)-1]
	st.Resumed, st.Ended, st.End, st.Summary, st.Met = last.Started, last.Ended, last.End, last.Summary, last.Met
	st.Continuable = st.Ref != ""
	hooks, err := open(ol, &st)
	if err != nil {
		return nil, err
	}
	s := newSession(ctx, o, Request{ID: h.ID, FileID: h.ID, Agent: h.Agent, Task: h.Words, By: h.By, Config: cfg}, hooks)
	s.st, s.started, s.restored, s.path = st, true, true, ol.Path
	// The messages that wait go with the next stretch, numbered as they were;
	// new ones are numbered above the file's own.
	s.early, s.seq = ol.Pending, ol.Seq
	return s, nil
}

// EndInterrupted appends the end of a stretch that was cut off, as the app
// closed or crashed, to the file at path, at the time at.
func EndInterrupted(path string, at time.Time) error {
	e := session.EndEntry(string(Interrupted), "", nil)
	e.At = at
	return appendEntry(path, e)
}
