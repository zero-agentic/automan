package session

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/harness/ai/providers"
)

// A conversation compacted once and twice is read back as the model last
// read it: the next request is the same, byte for byte.
func TestLoadedRequestEqualsLiveAfterCompaction(t *testing.T) {
	for _, at := range [][]int{{3}, {3, 5}} {
		t.Run(fmt.Sprint(len(at)), func(t *testing.T) {
			var bodies [][]byte
			n := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				bodies = append(bodies, b)
				n++
				body := fmt.Sprintf(`{"content":[{"type":"thinking","thinking":"step %d","signature":"sig%d"},`+
					`{"type":"text","text":"Tapping %d."},{"type":"tool_use","id":"toolu_%d","name":"phone_tap","input":{"x":%d}}],`+
					`"stop_reason":"tool_use","usage":{"input_tokens":%d,"output_tokens":7}}`, n, n, n, n, n, 100*n)
				if n >= 7 {
					body = `{"content":[{"type":"text","text":"Done."}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":1}}`
				}
				apitest.Write(w, r, http.StatusOK, body)
			}))
			defer srv.Close()
			model := ai.Model{Provider: providers.CustomAnthropic, API: ai.APIAnthropicMessages, ID: "glm-5", BaseURL: srv.URL}
			stream := func(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
				o.HTTPClient = srv.Client()
				return providers.NewModels().Stream(ctx, m, c, o)
			}
			requests := 0
			compact := func(_ context.Context, r agent.CompactRequest) (*agent.Compaction, error) {
				requests++
				if !slices.Contains(at, requests) {
					return nil, nil
				}
				i := len(r.Wire) - 1
				for _, ok := r.Wire[i].(ai.AssistantMessage); !ok; _, ok = r.Wire[i].(ai.AssistantMessage) {
					i--
				}
				return &agent.Compaction{Summary: fmt.Sprintf("## Goal\nTap, summary %d.", requests), FirstKept: r.IDs[i],
					TokensBefore: 1000, Model: r.Model, Usage: ai.Usage{Input: 50, Output: 9}, Details: []byte(`{"n":1}`)}, nil
			}
			tap := agent.AgentTool{Tool: ai.Tool{Name: "phone_tap", Description: "tap", Parameters: map[string]any{"type": "object"}},
				Execute: func(context.Context, string, map[string]any, func(agent.AgentToolResult)) (agent.AgentToolResult, error) {
					return agent.TextResult("settled <ok>"), nil
				}}
			a := agent.New(agent.Config{Model: model, System: "sys", Tools: []agent.AgentTool{tap}, Session: "sess", Stream: stream, Compact: compact,
				Key: func(context.Context) (string, error) { return "k", nil }})
			tr, _ := create(t, testHeader())
			a.Subscribe(func(e agent.Event) {
				var en Entry
				switch e := e.(type) {
				case agent.MessageAdded:
					en = MessageEntry(e.Message)
				case agent.TurnStart:
					en = SendEntry(e.ID, e.Parts)
				case agent.Cleared:
					en = ClearEntry(e.IDs)
				case agent.Compacted:
					en = CompactionEntry(e)
				default:
					return
				}
				if err := tr.Append(en); err != nil {
					t.Error(err)
				}
			})
			if end := a.Run(t.Context(), agent.Message{Kind: kindTask, Message: ai.UserText("Open <Clock> & go")}); end.Reason != agent.Idle {
				t.Fatalf("end %+v", end)
			}
			a.Steer(agent.Message{Message: ai.UserText("next")})
			live := a.Snapshot()

			l, err := Load(tr.Path(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if l.Snapshot.Compaction == nil || l.Snapshot.Compaction.Summary != live.Compaction.Summary || !slices.Equal(l.Snapshot.IDs, live.IDs) {
				t.Fatalf("loaded compaction %+v, ids %v; live %+v, ids %v", l.Snapshot.Compaction, l.Snapshot.IDs, live.Compaction, live.IDs)
			}
			if !reflect.DeepEqual(l.Snapshot.Sends, live.Sends) {
				t.Errorf("loaded sends %v, live %v", l.Snapshot.Sends, live.Sends)
			}
			for _, snap := range []agent.Snapshot{live, l.Snapshot} {
				b := agent.New(agent.Config{Model: model, System: "sys", Tools: []agent.AgentTool{tap}, Session: "sess", Stream: stream, Snapshot: &snap,
					Key: func(context.Context) (string, error) { return "k", nil }})
				b.Run(t.Context(), agent.Message{Kind: agent.KindSaid, Message: ai.UserText("next")})
			}
			last, loaded := bodies[len(bodies)-2], bodies[len(bodies)-1]
			if !bytes.Equal(last, loaded) {
				t.Errorf("the requests differ:\n live %s\n load %s", last, loaded)
			}
			if bytes.Contains(loaded, []byte(`"sig1"`)) || !strings.Contains(string(loaded), "summary "+fmt.Sprint(at[len(at)-1])) {
				t.Errorf("the loaded request: %s", loaded)
			}
			o, err := ReadOutline(tr.Path(), func(m ai.Model) ai.Model { return m })
			if err != nil || len(o.Compactions) != len(at) || o.Compactions[0].Tokens.Input != 50 || o.Stretches[0].Tokens.Input < 50 {
				t.Errorf("outline %+v, %v", o.Compactions, err)
			}
		})
	}
}

// A compaction followed by a turn the crash cut in two: the turn goes, the
// summary stays.
func TestCompactionThenACutTurn(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	appendAll(t, tr, msgs(assistant("m2", "Tapping.", ai.ToolCall{ID: "c1", Name: "t"}), result("m3", "c1", "r1"))...)
	appendAll(t, tr, CompactionEntry(agent.Compacted{Message: agent.Message{ID: "m4", Kind: agent.KindSummary},
		Compaction: agent.Compaction{Summary: "S", FirstKept: "m2"}, Reason: agent.CompactThreshold}))
	appendAll(t, tr, SendEntry("m5", nil))
	appendAll(t, tr, msgs(assistant("m6", "", ai.ToolCall{ID: "c2", Name: "t"}))...)

	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"m4", "m2", "m3", "m5"}; !slices.Equal(l.Snapshot.IDs, want) {
		t.Errorf("wire %v, want %v", l.Snapshot.IDs, want)
	}
	if !strings.Contains(l.Snapshot.Wire[0].(ai.UserMessage).Text(), "<summary>\nS\n</summary>") || l.Snapshot.Compaction == nil {
		t.Errorf("summary %+v", l.Snapshot.Wire[0])
	}
	var ids []string
	for _, m := range l.Snapshot.Messages {
		ids = append(ids, m.ID+":"+string(m.Kind))
	}
	if want := []string{"m1:task", "m2:assistant", "m3:tool_result", "m4:summary"}; !slices.Equal(ids, want) {
		t.Errorf("log %v, want %v", ids, want)
	}
	if info, err := Stat(tr.Path()); err != nil || info.Seq != 6 {
		t.Errorf("seq %d, %v", info.Seq, err)
	}
}

// A stretch that ended right after a summary goes on from the file with the
// summary sent once.
func TestContinueAfterACompaction(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	appendAll(t, tr, msgs(assistant("m2", "Tapping.", ai.ToolCall{ID: "c1", Name: "t"}), result("m3", "c1", "r1"))...)
	appendAll(t, tr, CompactionEntry(agent.Compacted{Message: agent.Message{ID: "m4", Kind: agent.KindSummary},
		Compaction: agent.Compaction{Summary: "S", FirstKept: "m2"}, Reason: agent.CompactThreshold}))
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var sent []ai.Message
	stream := func(_ context.Context, _ ai.Model, c ai.Context, _ ai.Options) iter.Seq[ai.AssistantMessageEvent] {
		sent = c.Messages
		return func(yield func(ai.AssistantMessageEvent) bool) {
			yield(ai.DoneEvent{Reason: ai.StopReasonStop, Message: ai.AssistantMessage{Content: ai.Contents{ai.TextContent{Text: "ok"}}, StopReason: ai.StopReasonStop}})
		}
	}
	a := agent.New(agent.Config{Model: ai.Model{ID: "m"}, Stream: stream, Snapshot: &l.Snapshot})
	if end := a.Run(t.Context(), agent.Message{Kind: agent.KindSaid, Message: ai.UserText("more")}); end.Reason != agent.Idle {
		t.Fatalf("end %+v", end)
	}
	if len(sent) != 4 || sent[3].(ai.UserMessage).Text() != "more" {
		t.Fatalf("sent %+v", sent)
	}
	seen := map[string]bool{}
	for _, m := range a.Messages() {
		if seen[m.ID] {
			t.Errorf("id %s twice", m.ID)
		}
		seen[m.ID] = true
	}
}
