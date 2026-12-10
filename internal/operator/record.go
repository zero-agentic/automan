package operator

import (
	"encoding/json"

	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/policy"
)

// The built-in definitions: operatorName, the transcript header's agent of
// a task on a phone, Automan's own; and assistantAgent, the main agent,
// which hands tasks to operators (agents/assistant.md). A bare assistant
// in this package's names is a model's reply.
const (
	operatorName   = "operator"
	assistantAgent = "assistant"
)

// meta is Automan's part of a transcript's header (session.Header.Meta).
type meta struct {
	// TaskLimits are the limits of the tasks it starts, with tasks.
	TaskLimits Limits   `json:"task_limits,omitzero"`
	Device     string   `json:"device"`
	NoMemory   bool     `json:"no_memory"`
	Apps       []string `json:"apps"`
	ReadOnly   bool     `json:"read_only"`
	// Mode is the mode the person chose for the conversation as its file
	// is made, "" when it followed; a change since is an app entry
	// (modeRecord).
	Mode policy.Mode `json:"mode,omitempty"`
	// Screen says the task is about the screen the phone showed as it
	// started (the task's own screen, not a background display), Pictures
	// how many pictures went with it, and Files the files it attached, by
	// name.
	Screen    bool          `json:"screen,omitempty"`
	Pictures  int           `json:"pictures,omitempty"`
	Files     []string      `json:"files,omitempty"`
	Scheduled scheduledMeta `json:"scheduled"`
	// Skills are the names of the person's skills the task may use as its
	// file is made; a change since is an app entry (skillsRecord).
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
