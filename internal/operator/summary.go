package operator

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/compaction"
)

// summaryHooks are Automan's part of every conversation's summaries, which
// are pi's: the person's words and the steps they approved kept verbatim
// across summaries (summaryDetails).
var summaryHooks = compaction.Hooks{TurnStart: startsTurn, Details: detailsOf}

// phoneSummaryFocus is what the phone extension adds to the summary requests
// (pi's custom instructions): the model that writes a summary does not see
// the agent's prompt.
const phoneSummaryFocus = `Keep a section "## Done on the phone (cannot be undone)": every message sent, payment, purchase, booking, post, deletion and setting changed on the phone (what, where, to whom, how much), with every item of the previous summary's, so that none is ever repeated. Never write a password or a code.`

// What a summary keeps verbatim: each of the person's messages and the task
// to wordsMax characters, the newest saidMax messages and approvedMax
// approved steps, with a count of the earlier ones.
const (
	wordsMax    = 2000
	saidMax     = 20
	approvedMax = 50
)

// startsTurn: the person's words, the task and a continue start a turn.
func startsTurn(m agent.Message) bool {
	switch m.Kind {
	case agent.KindSaid, agent.KindSummary, kindTask, kindResume:
		return true
	}
	return false
}

// summaryDetails is what a summary keeps verbatim (agent.Compaction.Details).
type summaryDetails struct {
	Task           string         `json:"task,omitempty"`
	Said           []saidWords    `json:"said,omitempty"`
	SaidBefore     int            `json:"said_before,omitempty"`
	Approved       []approvedStep `json:"approved,omitempty"`
	ApprovedBefore int            `json:"approved_before,omitempty"`
}

// saidWords is a message of the person's, or of the agent that handed the
// task over (From).
type saidWords struct {
	At   time.Time `json:"at"`
	From string    `json:"from,omitempty"`
	Text string    `json:"text"`
}

// approvedStep is a call that ran after the person approved it.
type approvedStep struct {
	At     time.Time `json:"at"`
	Tool   string    `json:"tool"`
	Intent string    `json:"intent,omitempty"`
	Status string    `json:"status"`
}

// approvalMark is what the details of a result whose call the person
// approved say: the permission gate's and the phone's.
type approvalMark struct {
	Approved bool `json:"approved,omitempty"`
}

// approvedResult reports whether a result's details say the person approved
// its call, or a step of a phone_batch.
func approvedResult(details json.RawMessage) bool {
	var m approvalMark
	return len(details) > 0 && json.Unmarshal(details, &m) == nil && m.Approved
}

// withApproval are a tool's details with the approval mark.
func withApproval(details any) json.RawMessage {
	var fields map[string]any
	if raw, err := json.Marshal(details); err == nil {
		json.Unmarshal(raw, &fields)
	}
	if fields == nil {
		fields = map[string]any{}
	}
	fields["approved"] = true
	raw, _ := json.Marshal(fields)
	return raw
}

// detailsOf adds the summarized messages' words and approved steps to the
// previous summary's, and writes them after the model's summary.
func detailsOf(prev json.RawMessage, summarized []agent.Message) (json.RawMessage, string) {
	var d summaryDetails
	json.Unmarshal(prev, &d)
	calls := map[string]ai.ToolCall{}
	for _, m := range summarized {
		switch msg := m.Message.(type) {
		case ai.AssistantMessage:
			for _, c := range msg.ToolCalls() {
				calls[c.ID] = c
			}
		case ai.ToolResultMessage:
			if approvedResult(m.Details) {
				d.Approved = append(d.Approved, approvedStepOf(m.At, calls[msg.ToolCallID], msg))
			}
		}
		switch m.Kind {
		case kindTask:
			if d.Task == "" {
				d.Task = compaction.Truncate(taskWords(m.Text()), wordsMax)
			}
		case agent.KindSaid:
			if t := strings.TrimSpace(m.Text()); t != "" {
				d.Said = append(d.Said, saidWords{At: m.At, From: m.From, Text: compaction.Truncate(t, wordsMax)})
			}
		}
	}
	if n := len(d.Said) - saidMax; n > 0 {
		d.Said, d.SaidBefore = slices.Clone(d.Said[n:]), d.SaidBefore+n
	}
	if n := len(d.Approved) - approvedMax; n > 0 {
		d.Approved, d.ApprovedBefore = slices.Clone(d.Approved[n:]), d.ApprovedBefore+n
	}
	raw, _ := json.Marshal(d)
	return raw, d.appendix()
}

// appendix is d as the text after the model's summary.
func (d summaryDetails) appendix() string {
	var b strings.Builder
	if d.Task != "" || len(d.Said) > 0 {
		b.WriteString("\n\n## The person's words, verbatim\n")
		if d.Task != "" {
			fmt.Fprintf(&b, "<task>\n%s\n</task>\n", defang(d.Task, wordsTags))
		}
		if d.SaidBefore > 0 {
			fmt.Fprintf(&b, "(%d earlier messages)\n", d.SaidBefore)
		}
		for _, s := range d.Said {
			from := "person"
			if s.From != "" {
				from = "agent"
			}
			fmt.Fprintf(&b, "<message from=%q at=%q>\n%s\n</message>\n", from, stamp(s.At), defang(s.Text, wordsTags))
		}
	}
	if len(d.Approved) > 0 {
		b.WriteString("\n## Done with the person's approval\n")
		if d.ApprovedBefore > 0 {
			fmt.Fprintf(&b, "(%d earlier steps)\n", d.ApprovedBefore)
		}
		for _, a := range d.Approved {
			fmt.Fprintf(&b, "- %s %s", stamp(a.At), a.Tool)
			if a.Intent != "" {
				fmt.Fprintf(&b, ": %s", a.Intent)
			}
			fmt.Fprintf(&b, " (%s)\n", a.Status)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

var wordsTags = tagsOf("task", "message")

func stamp(t time.Time) string { return t.Local().Format("Mon 2 Jan 15:04") }

// approvedStepOf is the step of a call c the person approved, whose result
// is r: the phone's with its intent and status, another's with what it
// names and done or its error.
func approvedStepOf(at time.Time, c ai.ToolCall, r ai.ToolResultMessage) approvedStep {
	if phoneTool(r.ToolName) {
		return approvedStep{At: at, Tool: r.ToolName, Intent: intentOf(c), Status: resultStatus(r.Text())}
	}
	return approvedStep{At: at, Tool: r.ToolName, Intent: deskStepIntent(c), Status: deskStepStatus(r.IsError, r.Text())}
}

// resultStatus is a result's status: settled, …, or the error's code.
func resultStatus(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	status, _, _ := strings.Cut(first, " · ")
	status = strings.TrimSpace(status)
	if code, ok := strings.CutPrefix(status, "error: "); ok {
		return code
	}
	return status
}

// intentOf is why the model made a call, in its words: a phone_batch's
// steps' intents one after the other.
func intentOf(c ai.ToolCall) string {
	if intent, _ := c.Arguments["intent"].(string); intent != "" {
		return oneLine(intent)
	}
	steps, _ := c.Arguments["steps"].([]any)
	var intents []string
	for _, s := range steps {
		step, _ := s.(map[string]any)
		if intent, _ := step["intent"].(string); intent != "" {
			intents = append(intents, intent)
		}
	}
	return oneLine(strings.Join(intents, "; "))
}

// taskWords is the person's task in the task's first message (firstMessage).
func taskWords(text string) string {
	_, rest, ok := strings.Cut(text, "<task>\n")
	if !ok {
		return ""
	}
	task, _, _ := strings.Cut(rest, "\n</task>\n")
	return strings.TrimSpace(task)
}
