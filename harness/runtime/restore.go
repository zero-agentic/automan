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
// whose App it fills in and which it may change (a Local conversation is
// Continuable without a Ref), and returns the hooks. The
// messages a stretch cut off left queued go back to the person (Returned),
// and the file says so.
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
		Limits: Limits{Steps: h.Limits.Steps, Time: time.Duration(h.Limits.TimeMS) * time.Millisecond, Cost: h.Limits.Cost}}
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
	o.Cwd = h.Cwd
	s := newSession(ctx, o, Request{ID: h.ID, FileID: h.ID, Agent: h.Agent, Task: h.Words, By: h.By, Config: cfg}, hooks)
	s.st, s.started, s.begun, s.restored, s.path, s.closed = st, true, true, true, ol.Path, true
	s.returned = ol.Returned
	if len(ol.Pending) > 0 {
		// It ran when the app closed: the person's messages go back to them,
		// the others are dropped, as a stop gives them.
		var back, dropped []string
		for _, m := range ol.Pending {
			if m.From == "" {
				back, s.returned = append(back, m.ID), append(s.returned, m)
			} else {
				dropped = append(dropped, m.ID)
			}
		}
		for _, e := range []session.Entry{session.UnqueuedEntry(session.ReasonReturned, back...), session.UnqueuedEntry(session.ReasonStopped, dropped...)} {
			if len(e.IDs) > 0 {
				if err := appendEntry(ol.Path, e); err != nil {
					return nil, err
				}
			}
		}
	}
	return s, nil
}

// EndInterrupted appends the end of a stretch that was cut off, as the app
// closed or crashed, to the file at path, at the time at.
func EndInterrupted(path string, at time.Time) error {
	e := session.EndEntry(string(Interrupted), "", nil)
	e.At = at
	return appendEntry(path, e)
}
