package onphone

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/internal/standalone"
)

// The answer being written shows in the state as it streams in, more often
// than each second; the task's model and thinking level change through
// Call while it runs and after it ended.
func TestLiveModelAndThinking(t *testing.T) {
	h := newHarness(t)
	var n atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if n.Add(1) > 1 {
			apitest.JSON(w, r, map[string]any{"id": "msg_2", "type": "message", "role": "assistant", "model": "fake",
				"stop_reason": "tool_use", "content": []any{call("f", "finish", map[string]any{"outcome": "done", "summary": "Done."})},
				"usage": map[string]any{"input_tokens": 100, "output_tokens": 10}})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(typ string, data map[string]any) {
			data["type"] = typ
			b, _ := json.Marshal(data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b)
			w.(http.Flusher).Flush()
		}
		ev("message_start", map[string]any{"message": map[string]any{"id": "msg_1", "type": "message", "role": "assistant",
			"model": "fake", "content": []any{}, "stop_reason": nil, "usage": map[string]any{"input_tokens": 100, "output_tokens": 1}}})
		ev("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		for i := range 40 {
			time.Sleep(50 * time.Millisecond)
			ev("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": fmt.Sprintf(" w%d", i)}})
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		ev("content_block_stop", map[string]any{"index": 0})
		ev("content_block_start", map[string]any{"index": 1, "content_block": map[string]any{"type": "tool_use", "id": "t1",
			"name": "phone_observe", "input": map[string]any{}}})
		ev("content_block_stop", map[string]any{"index": 1})
		ev("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "tool_use", "stop_sequence": nil},
			"usage": map[string]any{"output_tokens": 10}})
		ev("message_stop", map[string]any{})
	}))
	t.Cleanup(srv.Close)

	if o := h.do(t, map[string]any{"cmd": "start", "task": "Look", "key": "sk-test", "base_url": srv.URL,
		"model": "fake"}); !o.OK {
		t.Fatalf("start: %+v", o)
	}
	seen := map[string]bool{}
	h.until(t, "the whole answer", func(s standalone.State) bool {
		if s.Agent == nil || s.Agent.Live == nil {
			return false
		}
		seen[s.Agent.Live.Text] = true
		return strings.HasSuffix(s.Agent.Live.Text, "w39")
	})
	if len(seen) < 6 {
		t.Errorf("%d states of the answer in two seconds", len(seen))
	}

	if o := h.do(t, map[string]any{"cmd": "thinking", "level": "high"}); !o.OK {
		t.Fatalf("thinking: %+v", o)
	}
	if o := h.do(t, map[string]any{"cmd": "model", "service": "deepseek", "model": "ds-test"}); o.OK || o.Code != "no_key" {
		t.Fatalf("model without a key: %+v", o)
	}
	if o := h.do(t, map[string]any{"cmd": "model", "model": "fake2", "base_url": srv.URL, "key": "sk-test"}); !o.OK {
		t.Fatalf("model: %+v", o)
	}
	h.until(t, "the level and the model", func(s standalone.State) bool {
		return s.Agent != nil && s.Agent.Thinking == ai.ThinkingHigh && s.Agent.Model == "fake2"
	})
	close(release)
	h.until(t, "the end", func(s standalone.State) bool {
		return s.Agent != nil && !s.Agent.Running && s.Agent.Live == nil
	})
	if o := h.do(t, map[string]any{"cmd": "thinking", "level": "low"}); !o.OK {
		t.Fatalf("thinking once ended: %+v", o)
	}
}
