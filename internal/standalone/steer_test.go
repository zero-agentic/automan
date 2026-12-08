package standalone

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/gateway"
)

func TestSteerAndContinueThroughTheControlSocket(t *testing.T) {
	h := newHarness(t)
	asked, goOn := make(chan struct{}), make(chan struct{})
	h.api.turns = []func(string, *http.Request) map[string]any{
		func(string, *http.Request) map[string]any {
			close(asked)
			<-goOn
			return call("t1", "phone_observe", nil)
		},
		func(string, *http.Request) map[string]any {
			return call("t2", "finish", map[string]any{"outcome": "done", "summary": "Picked blue."})
		},
		func(string, *http.Request) map[string]any {
			return call("t3", "finish", map[string]any{"outcome": "done", "summary": "Picked green."})
		},
	}
	ctl := h.dial(t)
	if r := ctl.do(map[string]any{"cmd": "steer", "text": "Hello"}); r.OK || r.Code != CodeNotRunning {
		t.Fatalf("steer with no task: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "continue", "text": "Go on", "key": "sk-test"}); r.OK || r.Code != CodeCannotContinue {
		t.Fatalf("continue with no task: %+v", r)
	}
	sub := h.dial(t)
	sub.send(map[string]any{"cmd": "subscribe"})
	sub.read()
	if r := ctl.do(map[string]any{"cmd": "start", "task": "Pick a color", "key": "sk-test", "base_url": h.url,
		"model": "fake"}); !r.OK {
		t.Fatalf("start: %+v", r)
	}
	<-asked

	// The person writes while the model thinks, takes both messages back
	// into the box, and sends one again.
	png := []map[string]any{{"mime": "image/png", "data": base64.StdEncoding.EncodeToString([]byte("\x89PNG red"))}}
	if r := ctl.do(map[string]any{"cmd": "steer", "text": "Use the red one", "screen": true, "images": png}); !r.OK || r.ID == "" {
		t.Fatalf("steer: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "steer", "text": "Never mind", "deliver_as": "follow_up"}); !r.OK || r.ID == "" {
		t.Fatalf("follow-up: %+v", r)
	}
	sub.until("both wait", func(s State) bool {
		return s.Agent != nil && len(s.Agent.Steering) == 1 && len(s.Agent.FollowUp) == 1 && s.Agent.Steering[0].Images == 1 && s.Agent.Steering[0].Screen
	})
	r := ctl.do(map[string]any{"cmd": "clear_queue"})
	if !r.OK || r.Messages == nil || len(*r.Messages) != 2 {
		t.Fatalf("clear_queue: %+v", r)
	}
	if m := (*r.Messages)[0]; m.Text != "Use the red one" || !m.Screen || len(m.Images) != 1 || string(m.Images[0].Data) != "\x89PNG red" ||
		(*r.Messages)[1].Text != "Never mind" {
		t.Fatalf("taken back: %+v", *r.Messages)
	}
	if r := ctl.do(map[string]any{"cmd": "steer", "text": "Later", "deliver_as": "later"}); r.OK {
		t.Fatalf("an unknown deliver_as: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "steer", "text": "  "}); r.OK || r.Code != CodeEmpty {
		t.Fatalf("empty: %+v", r)
	}
	r = ctl.do(map[string]any{"cmd": "steer", "text": "Use the blue one", "screen": true, "images": png})
	if !r.OK || r.ID == "" {
		t.Fatalf("steer: %+v", r)
	}
	first := r.ID
	st := sub.until("the message waits", func(s State) bool {
		return s.Agent != nil && len(s.Agent.Steering) == 1 && s.Agent.Steering[0].Text == "Use the blue one" && len(s.Agent.FollowUp) == 0
	})
	if m := st.Agent.Steering[0]; m.ID != first || m.MS == 0 || m.Images != 1 || !m.Screen {
		t.Fatalf("steering: %+v", m)
	}
	close(goOn)

	st = sub.until("the end", func(s State) bool { return s.Agent != nil && !s.Agent.Running })
	if a := st.Agent; a.End != "done" || len(a.Steering)+len(a.FollowUp)+len(a.Returned) != 0 || !a.Continuable || a.Continues != 0 || a.KeyName != "anthropic" {
		t.Fatalf("agent: %+v", a)
	}
	taskID := st.Task.ID
	said := false
	for _, s := range st.Task.Steps {
		said = said || s.Text == "You said: “Use the blue one”" && s.Images == 1 && s.Screen
	}
	if !said {
		t.Fatalf("steps: %+v", st.Task.Steps)
	}
	eventually(t, "the key is gone with the task", func() bool { return h.key() == "" })

	// The person's step in their language.
	if st := ctl.do(map[string]any{"cmd": "state", "locale": "zh-Hans"}).State; !hasShown(st, "你说：“Use the blue one”") {
		t.Errorf("shown: %+v", st.Task.Steps)
	}
	ctl.do(map[string]any{"cmd": "state", "locale": "en"})

	// Continue needs the key again, and goes on with the same task.
	if r := ctl.do(map[string]any{"cmd": "continue", "text": "Now green"}); r.OK || r.Code != CodeNoKey {
		t.Fatalf("continue without a key: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "continue", "key": "sk-test"}); r.OK || r.Code != CodeEmpty {
		t.Fatalf("continue with nothing: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "continue", "key": "sk-test", "images": png}); r.OK || r.Code != CodeEmpty {
		t.Fatalf("continue with a picture alone: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "continue", "text": "Now green", "key": "sk-test",
		"images": []map[string]any{{"mime": "text/plain", "data": "aGk="}}}); r.OK || r.Code != CodeShared {
		t.Fatalf("continue with what is not a picture: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "continue", "text": "Now green", "key": "sk-test", "images": png}); !r.OK {
		t.Fatalf("continue: %+v", r)
	}
	st = sub.until("the second end", func(s State) bool {
		return s.Agent != nil && !s.Agent.Running && s.Agent.Continues == 1
	})
	if a := st.Agent; a.End != "done" || a.Summary != "Picked green." || a.Steps != 1 || !a.Continuable {
		t.Fatalf("agent: %+v", a)
	}
	if st.Task.ID != taskID || st.Task.State != string(gateway.TaskDone) {
		t.Fatalf("task: %+v", st.Task)
	}
	var texts []string
	for _, s := range st.Task.Steps {
		texts = append(texts, fmt.Sprintf("%s %d %v", s.Text, s.Images, s.Screen))
	}
	if got := strings.Join(texts, "\n"); !strings.Contains(got, "You said: “Now green” 1 false") {
		t.Fatalf("steps:\n%s", got)
	}
	eventually(t, "the key is gone again", func() bool { return h.key() == "" })
	h.core.G.Flush()
	r = ctl.do(map[string]any{"cmd": "history"})
	if !r.OK || len(r.History) != 1 || r.History[0].ID != taskID {
		t.Fatalf("history: %+v", r)
	}
}

// A task that stops gives the person's queued message back, with its
// picture, for take_returned.
func TestStopGivesTheMessageBack(t *testing.T) {
	h := newHarness(t)
	asked := make(chan struct{})
	h.api.turns = []func(string, *http.Request) map[string]any{
		func(_ string, r *http.Request) map[string]any {
			close(asked)
			<-r.Context().Done()
			return nil
		},
	}
	ctl := h.dial(t)
	sub := h.dial(t)
	sub.send(map[string]any{"cmd": "subscribe"})
	sub.read()
	if r := ctl.do(map[string]any{"cmd": "start", "task": "Pick a color", "key": "sk-test", "base_url": h.url, "model": "fake"}); !r.OK {
		t.Fatalf("start: %+v", r)
	}
	<-asked
	png := []map[string]any{{"mime": "image/png", "data": base64.StdEncoding.EncodeToString([]byte("\x89PNG red"))}}
	if r := ctl.do(map[string]any{"cmd": "steer", "text": "Use the red one", "images": png}); !r.OK {
		t.Fatalf("steer: %+v", r)
	}
	ctl.do(map[string]any{"cmd": "stop"})
	st := sub.until("it gives it back", func(s State) bool {
		return s.Agent != nil && !s.Agent.Running && len(s.Agent.Returned) == 1
	})
	if m := st.Agent.Returned[0]; m.Text != "Use the red one" || m.Images != 1 || len(st.Agent.Steering) != 0 {
		t.Fatalf("returned: %+v", st.Agent)
	}
	r := ctl.do(map[string]any{"cmd": "take_returned"})
	if !r.OK || r.Messages == nil || len(*r.Messages) != 1 || len((*r.Messages)[0].Images) != 1 {
		t.Fatalf("take_returned: %+v", r)
	}
	if r := ctl.do(map[string]any{"cmd": "take_returned"}); !r.OK || r.Messages == nil || len(*r.Messages) != 0 {
		t.Fatalf("taken twice: %+v", r)
	}
}

func hasShown(st *State, want string) bool {
	if st == nil || st.Task == nil {
		return false
	}
	for _, s := range st.Task.Steps {
		if s.Shown == want {
			return true
		}
	}
	return false
}
