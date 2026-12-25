package webconsole

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// fakeAssistant holds conversations, of which loaded are open in the
// runner, and records what changed them.
type fakeAssistant struct {
	Assistant
	all     []operator.Status
	loaded  map[string]bool
	failed  map[string]error
	opened  []string
	started []operator.Config
	reqs    []operator.Request
	sent    []operator.Extra
	texts   []string
	changed []string
	defs    *operator.Definitions
	skills  *skills.Store
	// files are the agents whose conversations take files.
	files []string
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
	f.started, f.reqs = append(f.started, cfg), append(f.reqs, req)
	return "new", nil
}
func (f *fakeAssistant) Steer(id, text string, quotes []string, x operator.Extra) (runtime.Message, error) {
	f.texts, f.sent = append(f.texts, text), append(f.sent, x)
	return runtime.Message{}, nil
}
func (f *fakeAssistant) Continue(id, text string, quotes []string, x operator.Extra) error {
	f.texts, f.sent = append(f.texts, text), append(f.sent, x)
	return nil
}
func (f *fakeAssistant) SetModel(id string, m ai.Model) error {
	f.changed = append(f.changed, "model "+m.Provider+"/"+m.ID)
	return nil
}
func (f *fakeAssistant) SetThinking(id string, l ai.ThinkingLevel) error {
	f.changed = append(f.changed, "thinking "+string(l))
	return nil
}
func (f *fakeAssistant) SetSkills(id string, names []string) error {
	f.changed = append(f.changed, fmt.Sprintf("skills %q", names))
	return nil
}
func (f *fakeAssistant) SetMode(id string, m policy.Mode) error {
	f.changed = append(f.changed, "mode "+string(m))
	return nil
}
func (f *fakeAssistant) Skills() *skills.Store              { return f.skills }
func (f *fakeAssistant) Definitions() *operator.Definitions { return f.defs }
func (f *fakeAssistant) TakesFiles(def operator.Definition) bool {
	return slices.Contains(f.files, def.Name)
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
