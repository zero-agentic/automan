package webconsole

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/convview"
	"github.com/zero-agentic/automan/internal/operator"
)

// Assistant is the runner's conversations, as the chat page uses them:
// the assistant of all phones only.
type Assistant interface {
	Conversations(hasPhone bool) []operator.Status
	Conversation(id string) (operator.Status, bool)
	Open(id string)
	OpenFailed(id string) error
	Peek(id string) (operator.Status, bool)
	Streaming(id string) (ai.AssistantMessage, bool)
	Start(cfg operator.Config, req operator.Request) (string, error)
	Steer(id, text string, quotes []string, x operator.Extra) (runtime.Message, error)
	Continue(id, text string, quotes []string, x operator.Extra) error
	Stop(id string)
}

// chatSummary is a conversation in the list of them.
type chatSummary struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Running bool      `json:"running,omitempty"`
	Started time.Time `json:"started"`
}

func titleOf(st operator.Status) string {
	first, _, _ := strings.Cut(strings.TrimSpace(st.Task), "\n")
	return first
}

func (s *Server) serveChats(w http.ResponseWriter, r *http.Request) {
	out := []chatSummary{}
	for _, st := range s.opt.Assistant.Conversations(false) {
		out = append(out, chatSummary{ID: st.ID, Title: titleOf(st), Running: st.Running(), Started: st.Started})
	}
	slices.SortStableFunc(out, func(a, b chatSummary) int { return b.Started.Compare(a.Started) })
	writeJSON(w, struct {
		Chats []chatSummary `json:"chats"`
	}{out})
}

// chatItem is one item of a conversation, in the words the page shows.
type chatItem struct {
	ID   string        `json:"id"`
	Kind convview.Kind `json:"kind"`
	At   time.Time     `json:"at"`
	Text string        `json:"text,omitempty"`
	// Phones is how many phones a message of the person's went to.
	Phones int `json:"phones,omitempty"`
	// Steps are a run's calls, each with what the model wrote before it.
	Steps []chatStep `json:"steps,omitempty"`
	Live  bool       `json:"live,omitempty"`
	// Met is whether a reply's stretch did what it was asked, nil when
	// the model did not say.
	Met   *bool      `json:"met,omitempty"`
	Job   string     `json:"job,omitempty"`
	Tasks []chatTask `json:"tasks,omitempty"`
}

type chatStep struct {
	Note   string `json:"note,omitempty"`
	Text   string `json:"text"`
	Failed bool   `json:"failed,omitempty"`
}

type chatTask struct {
	Phone string             `json:"phone"`
	Name  string             `json:"name"`
	Words string             `json:"words"`
	State operator.TaskState `json:"state"`
}

// chat is a conversation as its page shows it.
type chat struct {
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	Running bool       `json:"running,omitempty"`
	Loading bool       `json:"loading,omitempty"`
	Items   []chatItem `json:"items"`
}

// known reports whether id is one of the assistant's conversations, held
// or on disk; a phone's conversation is not.
func (s *Server) known(w http.ResponseWriter, id string) bool {
	if st, ok := s.opt.Assistant.Peek(id); ok && st.Device == "" {
		return true
	}
	writeError(w, http.StatusNotFound, "no_chat")
	return false
}

// open asks the runner for a conversation it does not hold yet, and
// answers why when an earlier opening failed.
func (s *Server) open(w http.ResponseWriter, id string) bool {
	if err := s.opt.Assistant.OpenFailed(id); err != nil {
		answer(w, err)
		return false
	}
	s.opt.Assistant.Open(id)
	return true
}

func (s *Server) serveChat(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.known(w, id) {
		return
	}
	st, ok := s.opt.Assistant.Conversation(id)
	if !ok {
		if s.open(w, id) {
			writeJSON(w, chat{ID: id, Loading: true, Items: []chatItem{}})
		}
		return
	}
	names := map[string]string{}
	for _, d := range s.opt.Fleet.Devices() {
		names[d.Info.ID] = d.Info.Name
	}
	out := chat{ID: id, Title: titleOf(st), Running: st.Running(), Items: []chatItem{}}
	for _, it := range convview.Build(convview.Input{Conv: &st, Now: time.Now()}) {
		ci := chatItem{ID: it.ID, Kind: it.Kind, At: it.At}
		switch it.Kind {
		case convview.KindPerson, convview.KindAgent:
			ci.Text, ci.Phones = it.Message.Text, it.Message.Phones
		case convview.KindRun:
			ci.Live = it.Run.Live
			for _, c := range it.Run.Calls {
				what := c.Intent
				if c.Tool == "subagent" && names[what] != "" {
					what = names[what]
				}
				ci.Steps = append(ci.Steps, chatStep{Note: c.Note, Text: locales.ThreadStep(c.Tool, what), Failed: c.Status != "done"})
			}
		case convview.KindReply:
			ci.Text, ci.Met = it.Stretch.Summary, it.Stretch.Met
		case convview.KindCard:
			ci.Job = it.Card.Job
			for _, t := range it.Card.Tasks {
				ci.Tasks = append(ci.Tasks, chatTask{Phone: t.Phone, Name: names[t.Phone], Words: t.Words, State: t.State})
			}
		case convview.KindDay, convview.KindCompaction, convview.KindModel:
		default:
			continue
		}
		out.Items = append(out.Items, ci)
	}
	writeJSON(w, out)
}

// serveLive is what the model of a running conversation writes now.
func (s *Server) serveLive(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.known(w, id) {
		return
	}
	st, ok := s.opt.Assistant.Conversation(id)
	if !ok {
		writeError(w, http.StatusNotFound, "no_chat")
		return
	}
	writeJSON(w, convview.NowOf(&st, s.opt.Assistant.Streaming))
}

func (s *Server) startChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text   string   `json:"text"`
		Phones []string `json:"phones"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	cfg, ok := s.opt.Config()
	if !ok {
		answer(w, errNoModel)
		return
	}
	cfg.Agent = operator.AssistantAgent
	id, err := s.opt.Assistant.Start(cfg, operator.Request{Task: strings.TrimSpace(body.Text), Extra: operator.Extra{Phones: body.Phones}})
	if err != nil {
		answer(w, err)
		return
	}
	writeJSON(w, struct {
		ID string `json:"id"`
	}{id})
}

var errChatLoading = errors.New("the conversation is still opening; send again in a moment")

// sendChat sends a message: to the running model, which reads it at its
// next step, or to go on with a conversation that ended.
func (s *Server) sendChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text   string   `json:"text"`
		Phones []string `json:"phones"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	if !s.known(w, id) {
		return
	}
	st, ok := s.opt.Assistant.Conversation(id)
	if !ok {
		if s.open(w, id) {
			answer(w, errChatLoading)
		}
		return
	}
	x := operator.Extra{Phones: body.Phones}
	var err error
	if st.Running() {
		_, err = s.opt.Assistant.Steer(id, body.Text, nil, x)
	} else {
		err = s.opt.Assistant.Continue(id, body.Text, nil, x)
		if errors.Is(err, operator.ErrNotLoaded) {
			s.opt.Assistant.Open(id)
			err = errChatLoading
		}
	}
	answer(w, err)
}

func (s *Server) stopChat(w http.ResponseWriter, r *http.Request) {
	if !s.known(w, r.PathValue("id")) {
		return
	}
	s.opt.Assistant.Stop(r.PathValue("id"))
	answer(w, nil)
}

// assistant wraps a handler that needs the runner's conversations.
func (s *Server) assistant(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opt.Assistant == nil {
			writeError(w, http.StatusNotFound, "no_runner")
			return
		}
		h(w, r)
	}
}
