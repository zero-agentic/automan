package runtime

import (
	"context"
	"iter"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// The answer streams in without changing the status; Streamed is told at
// its start and end and, between, at most once every 50 ms, the last
// delta included.
func TestStreaming(t *testing.T) {
	var (
		mu    sync.Mutex
		calls []time.Time
		told  int // the longest answer a call saw
		s     *AgentSession[app]
	)
	streamed := func() {
		p, _ := s.Streaming()
		mu.Lock()
		calls = append(calls, time.Now())
		told = max(told, len(p.Text()))
		mu.Unlock()
	}
	var problems []string
	var began, lastDelta time.Time
	stream := func(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
		return func(yield func(ai.AssistantMessageEvent) bool) {
			msg := ai.AssistantMessage{Model: m.ID, Content: []ai.Content{ai.TextContent{}}}
			yield(ai.StartEvent{Partial: msg})
			version := s.Status().Version
			began = time.Now()
			text := ""
			for range 1000 {
				text += "x"
				msg.Content[0] = ai.TextContent{Text: text}
				yield(ai.TextDeltaEvent{Delta: "x", Partial: msg})
				time.Sleep(time.Millisecond)
			}
			lastDelta = time.Now()
			if p, ok := s.Streaming(); !ok || p.Text() != text {
				problems = append(problems, "Streaming() is not the answer so far")
			}
			if s.Status().Version != version {
				problems = append(problems, "the deltas changed the status")
			}
			time.Sleep(3 * streamEvery)
			mu.Lock()
			if told != len(text) {
				problems = append(problems, "the last delta was not told")
			}
			mu.Unlock()
			msg.StopReason = ai.StopReasonStop
			yield(ai.DoneEvent{Reason: ai.StopReasonStop, Message: msg})
		}
	}
	s = New(t.Context(), Options{Dir: t.TempDir(), Stream: stream, Streamed: streamed}, request(), (&fake{}).hooks(), app{})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	ended(t, s)
	for _, p := range problems {
		t.Error(p)
	}
	if _, ok := s.Streaming(); ok {
		t.Error("an answer streams after the end")
	}
	mu.Lock()
	defer mu.Unlock()
	n := 0
	for _, at := range calls {
		if !at.Before(began) && !at.After(lastDelta) {
			n++
		}
	}
	if most := int(lastDelta.Sub(began)/streamEvery) + 2; n > most || n < most/2 {
		t.Errorf("told %d times in %v of deltas, want at most %d", n, lastDelta.Sub(began), most)
	}
}
