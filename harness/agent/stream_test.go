package agent

import (
	"context"
	"errors"
	"iter"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// streamed is a fake model whose answers stream: each request takes the
// next answer, the words of its text one delta each, ending with fail
// when set.
type streamed struct {
	answers []streamedAnswer
	reqs    int
}

type streamedAnswer struct {
	words []string
	fail  error // after the words; a fail with no words comes before the start
}

func (s *streamed) stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	return func(yield func(ai.AssistantMessageEvent) bool) {
		a := s.answers[min(s.reqs, len(s.answers)-1)]
		s.reqs++
		msg := ai.AssistantMessage{API: m.API, Model: m.ID, Usage: ai.Usage{Input: 10, TotalTokens: 10}}
		if a.fail != nil && len(a.words) == 0 {
			msg.StopReason = ai.StopReasonError
			yield(ai.ErrorEvent{Reason: ai.StopReasonError, Error: msg, Err: a.fail})
			return
		}
		yield(ai.StartEvent{Partial: msg})
		msg.Content = []ai.Content{ai.TextContent{}}
		yield(ai.TextStartEvent{Partial: msg})
		for _, w := range a.words {
			t := msg.Content[0].(ai.TextContent)
			t.Text += w
			msg.Content[0] = t
			yield(ai.TextDeltaEvent{Delta: w, Partial: msg})
		}
		if a.fail != nil {
			msg.StopReason, msg.ErrorMessage = ai.StopReasonError, a.fail.Error()
			yield(ai.ErrorEvent{Reason: ai.StopReasonError, Error: msg, Err: a.fail})
			return
		}
		yield(ai.TextEndEvent{Content: msg.Content[0].(ai.TextContent).Text, Partial: msg})
		msg.StopReason, msg.Usage.Output = ai.StopReasonStop, 5
		yield(ai.DoneEvent{Reason: ai.StopReasonStop, Message: msg})
	}
}

// watchStream records the events of the answers as words when they come:
// the text so far of each update, and how each answer ended.
func watchStream(a *Agent) *[]string {
	var out []string
	a.Subscribe(func(ev Event) {
		switch ev := ev.(type) {
		case MessageStart:
			out = append(out, "start")
		case MessageUpdate:
			out = append(out, "update:"+ev.Partial.Text())
		case MessageEnd:
			out = append(out, "end:"+string(ev.Message.StopReason)+":"+ev.Message.Text())
		case MessageAdded:
			if ev.Message.Kind == KindAssistant {
				out = append(out, "added:"+ev.Message.Message.(ai.AssistantMessage).Text())
			}
		case TurnEnd:
			out = append(out, "turnend")
			if ev.Err != nil {
				out[len(out)-1] += ":failed"
			}
		}
	})
	return &out
}

func TestAnswerStreams(t *testing.T) {
	s := &streamed{answers: []streamedAnswer{{words: []string{"Look", "ing."}}}}
	a := New(Config{Model: openAI, Stream: s.stream})
	got := watchStream(a)
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	want := []string{"start", "update:", "update:Look", "update:Looking.", "update:Looking.",
		"end:stop:Looking.", "added:Looking.", "turnend"}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("events %q, want %q", *got, want)
	}
}

// An answer that breaks off with an error that may pass is asked for
// again, twice at most; what it said never joins the conversation, and
// what it used counts.
func TestBrokenAnswerAskedAgain(t *testing.T) {
	defer func(w time.Duration) { retryWait = w }(retryWait)
	retryWait = 0
	broke := &ai.APIError{Kind: ai.ErrUnreachable, Message: "connection reset"}
	t.Run("again", func(t *testing.T) {
		s := &streamed{answers: []streamedAnswer{{words: []string{"Hal"}, fail: broke}, {words: []string{"Whole."}}}}
		a := New(Config{Model: openAI, Stream: s.stream})
		got := watchStream(a)
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
			t.Fatalf("end = %+v", end)
		}
		want := []string{"start", "update:", "update:Hal", "end:error:Hal", "turnend:failed",
			"start", "update:", "update:Whole.", "update:Whole.", "end:stop:Whole.", "added:Whole.", "turnend"}
		if !reflect.DeepEqual(*got, want) {
			t.Fatalf("events %q, want %q", *got, want)
		}
		var texts []string
		for _, m := range a.Snapshot().Messages {
			if m.Kind == KindAssistant {
				texts = append(texts, m.Message.(ai.AssistantMessage).Text())
			}
		}
		if strings.Join(texts, "|") != "Whole." {
			t.Errorf("the log's answers %q", texts)
		}
	})
	for _, c := range []struct {
		name string
		a    streamedAnswer
		reqs int
	}{
		{"three times broken", streamedAnswer{words: []string{"Hal"}, fail: broke}, 3},
		{"broken for good", streamedAnswer{words: []string{"Hal"}, fail: &ai.APIError{Kind: ai.ErrBadAnswer, Message: "not JSON"}}, 1},
		{"failed before it began", streamedAnswer{fail: broke}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &streamed{answers: []streamedAnswer{c.a}}
			a := New(Config{Model: openAI, Stream: s.stream})
			end := a.Run(context.Background(), task("go"))
			if end.Reason != Failed || !errors.Is(end.Err, c.a.fail) || s.reqs != c.reqs {
				t.Fatalf("end = %+v after %d requests, want %d", end, s.reqs, c.reqs)
			}
		})
	}
}
