package webconsole

import (
	"errors"
	"net/http"
	"testing"

	"github.com/zero-agentic/automan/internal/operator"
)

// fakeAssistant holds conversations, of which loaded are open in the
// runner.
type fakeAssistant struct {
	Assistant
	all     []operator.Status
	loaded  map[string]bool
	failed  map[string]error
	opened  []string
	started []operator.Config
}

func (f *fakeAssistant) Conversations(bool) []operator.Status { return f.all }
func (f *fakeAssistant) Conversation(id string) (operator.Status, bool) {
	for _, c := range f.all {
		if c.ID == id && f.loaded[id] {
			return c, true
		}
	}
	return operator.Status{}, false
}
func (f *fakeAssistant) Open(id string)             { f.opened = append(f.opened, id) }
func (f *fakeAssistant) OpenFailed(id string) error { return f.failed[id] }
func (f *fakeAssistant) Peek(id string) (operator.Status, bool) {
	for _, c := range f.all {
		if c.ID == id {
			return c, true
		}
	}
	return operator.Status{}, false
}
func (f *fakeAssistant) Start(cfg operator.Config, req operator.Request) (string, error) {
	f.started = append(f.started, cfg)
	return "new", nil
}

func TestChats(t *testing.T) {
	a := &fakeAssistant{all: []operator.Status{{ID: "c1", Task: "Collect prices"}, {ID: "p1", Device: "a1", Task: "On a phone"}},
		loaded: map[string]bool{"p1": true}}
	s := testServerWith(t, Options{Fleet: newFakeFleet(), Assistant: a, Config: func() (operator.Config, bool) { return operator.Config{}, true }})
	owner := "100.64.0.2"
	if w := request(s, "GET", "/api/chats/c1", owner, nil); w.Code != http.StatusOK || len(a.opened) != 1 {
		t.Fatalf("a conversation on disk: %d, opened %v", w.Code, a.opened)
	}
	if w := request(s, "GET", "/api/chats/p1", owner, nil); w.Code != http.StatusNotFound {
		t.Fatalf("a phone's conversation is not the assistant's: %d", w.Code)
	}
	if w := requestBody(s, "POST", "/api/chats/p1/messages", owner, `{"text":"hi"}`); w.Code != http.StatusNotFound {
		t.Fatalf("a message to a phone's conversation: %d", w.Code)
	}
	a.failed = map[string]error{"c1": errors.New("transcript unreadable")}
	if w := request(s, "GET", "/api/chats/c1", owner, nil); w.Code != http.StatusConflict || len(a.opened) != 1 {
		t.Fatalf("a conversation that could not be read: %d, opened %v", w.Code, a.opened)
	}
	if w := requestBody(s, "POST", "/api/chats", owner, `{"text":"Collect prices"}`); w.Code != http.StatusOK || a.started[0].Agent != operator.AssistantAgent {
		t.Fatalf("start: %d %+v", w.Code, a.started)
	}
}
