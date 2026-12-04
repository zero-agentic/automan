package operator

import (
	"encoding/json"
	"log"
	"path/filepath"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/session"
)

// operatorName is the transcript header's agent: Automan's own.
const operatorName = "operator"

// meta is Automan's part of a transcript's header (session.Header.Meta).
type meta struct {
	Device   string   `json:"device"`
	NoMemory bool     `json:"no_memory"`
	Apps     []string `json:"apps"`
	ReadOnly bool     `json:"read_only"`
	// Screen says the task is about the screen the phone showed as it
	// started (the task's own screen, not a background display).
	Screen    bool          `json:"screen,omitempty"`
	Scheduled scheduledMeta `json:"scheduled"`
	// Skills are the names of the person's skills the task had.
	Skills []string `json:"skills,omitempty"`
	// Job and Row are, for a row of a batch job, the job's id and the row's
	// number from 1: a restart does not offer it as the person's task.
	Job string `json:"job,omitempty"`
	Row int    `json:"row,omitempty"`
}

// scheduledMeta is what a scheduled task needs to be set up again.
type scheduledMeta struct {
	// On says the task was scheduled at all (a schedule's, run now or on
	// time), which the system prompt tells the model.
	On         bool   `json:"on,omitempty"`
	Unattended bool   `json:"unattended"`
	Condition  string `json:"condition"`
}

// raw is m as a header keeps it.
func (m meta) raw() json.RawMessage {
	if m.Apps == nil {
		m.Apps = []string{}
	}
	b, _ := json.Marshal(m)
	return b
}

// metaOf is Automan's part of h; zero when it has none.
func metaOf(h session.Header) meta {
	var m meta
	json.Unmarshal(h.Meta, &m)
	return m
}

// A task of Automan's own agent keeps a transcript (harness/session),
// so that it can be continued after Automan closed or crashed. It holds
// what the model read and wrote, the screen text included, which the history
// does not keep in full: the result of each call is the one Automan's own MCP
// session gave for it (mcp.KeptMeta), which has no text typed into a
// password or code field and no notification; the text such a call typed is
// in no entry, whoever writes it again (redactor.secrets), and a call whose
// result has no kept form is taken for a secret one if it typed; and no
// picture of the phone is, only the pictures the person shared. What the person wrote
// themselves, the task's words and their messages, stays as they wrote it,
// as it does in the history's title for the task.

// recorder writes the events of the orchestrator's agent to its transcript.
// It holds the model's turn back until its calls have their results, then
// writes the turn and its results, so that an entry is on disk before the
// next request.
type recorder struct {
	red *redactor
	tr  *session.Transcript

	held    *agent.Message
	ended   bool
	results []agent.Message
	seen    map[string]agent.Result
	broken  bool
}

func newRecorder(red *redactor, tr *session.Transcript) *recorder {
	return &recorder{red: red, tr: tr, seen: map[string]agent.Result{}}
}

// on is the agent's subscriber.
func (c *recorder) on(e agent.Event) {
	switch e := e.(type) {
	case agent.MessageAdded:
		c.message(e.Message)
	case agent.Cleared:
		c.force()
		c.append(session.ClearEntry(e.IDs))
	case agent.TurnStart:
		c.force()
		c.append(session.SendEntry(e.ID, e.Parts))
		c.sync()
	case agent.State:
		c.append(session.StateEntry(e.NoImages, e.Dropped))
	case agent.TurnEnd:
		c.ended = true
		c.maybe()
	case agent.ToolEnd:
		c.seen[e.Call.ID] = e.Result
	case agent.RunEnd:
		c.force()
		c.sync()
	}
}

func (c *recorder) message(m agent.Message) {
	switch m.Kind {
	case agent.KindAssistant:
		c.force()
		c.held, c.ended, c.results = &m, false, nil
	case agent.KindToolResult:
		if c.held == nil {
			c.append(c.entry(m))
			return
		}
		c.results = append(c.results, m)
		c.maybe()
	default:
		c.force()
		c.append(c.entry(m))
	}
}

// maybe writes the held turn once the request ended and every call has its
// result.
func (c *recorder) maybe() {
	if c.held != nil && c.ended && len(c.results) >= len(c.held.Message.(ai.AssistantMessage).ToolCalls()) {
		c.force()
	}
}

// force writes the held turn, with the results it has.
func (c *recorder) force() {
	if c.held == nil {
		return
	}
	m, results := *c.held, c.results
	c.held, c.results = nil, nil
	c.append(c.entry(m))
	for _, r := range results {
		c.append(c.entry(r))
	}
}

func (c *recorder) entry(m agent.Message) session.Entry {
	return c.red.Entry(session.MessageEntry(m), m, c.seen)
}

func (c *recorder) append(e session.Entry) {
	if c.broken {
		return
	}
	if err := c.tr.Append(e); err != nil {
		c.broken = true
		log.Printf("harness: transcript %s: %v", filepath.Base(c.tr.Path()), err)
	}
}

func (c *recorder) sync() {
	if !c.broken {
		c.tr.Sync()
	}
}
