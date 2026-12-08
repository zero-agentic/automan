package extensions

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/zero-agentic/automan/harness/agent"
)

// EventBus carries the extensions' own events, by channel. Handlers run in
// the order they subscribed, on the goroutine that emits; a panic is
// reported to the runner's error listeners.
type EventBus struct {
	report func(ExtensionError)
	mu     sync.Mutex
	subs   map[string][]*func(any)
}

func newEventBus(report func(ExtensionError)) *EventBus {
	return &EventBus{report: report, subs: map[string][]*func(any){}}
}

// Emit calls the handlers of channel with data.
func (b *EventBus) Emit(channel string, data any) {
	b.mu.Lock()
	hs := slices.Clone(b.subs[channel])
	b.mu.Unlock()
	for _, h := range hs {
		func() {
			defer func() {
				if p := recover(); p != nil {
					b.report(ExtensionError{ExtensionPath: "<events>", Event: channel, Error: fmt.Sprint(p)})
				}
			}()
			(*h)(data)
		}()
	}
}

// On subscribes h to channel; the func unsubscribes it.
func (b *EventBus) On(channel string, h func(data any)) func() {
	p := &h
	b.mu.Lock()
	b.subs[channel] = append(b.subs[channel], p)
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.subs[channel] = slices.DeleteFunc(b.subs[channel], func(q *func(any)) bool { return q == p })
	}
}

// WrapToolDefinition is the agent's tool of d: ec gives the context its
// Execute gets.
func WrapToolDefinition(d ToolDefinition, ec func() Context) agent.AgentTool {
	t := agent.AgentTool{Label: d.Label, PrepareArguments: d.PrepareArguments, OutputSchema: d.OutputSchema, ExecutionMode: d.ExecutionMode}
	t.Name, t.Description, t.Parameters = d.Name, d.Description, d.Parameters
	t.Execute = func(ctx context.Context, id string, params map[string]any, onUpdate func(agent.AgentToolResult)) (agent.AgentToolResult, error) {
		var c Context
		if ec != nil {
			c = ec()
		}
		return d.Execute(ctx, id, params, onUpdate, c)
	}
	return t
}

// WrapRegisteredTools are the agent's tools of ts, whose context is the
// runner's.
func WrapRegisteredTools(ts []RegisteredTool, r *Runner) []agent.AgentTool {
	out := make([]agent.AgentTool, len(ts))
	for i, t := range ts {
		out[i] = WrapToolDefinition(t.Definition, r.CreateContext)
	}
	return out
}
