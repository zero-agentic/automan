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

// phoneSummary is Automan's part of a conversation's summaries: prompts for
// a task on a phone, the results as their status and the start of their
// text, and the person's words and the steps they approved kept verbatim
// across summaries (summaryDetails).
var phoneSummary = compaction.Hooks{
	Prompts:   summaryPrompts,
	TurnStart: startsTurn,
	Result:    summaryResult,
	Details:   detailsOf,
}

// What a summary keeps verbatim: each of the person's messages and the task
// to wordsMax characters, the newest saidMax messages and approvedMax
// approved steps, with a count of the earlier ones.
const (
	wordsMax    = 2000
	saidMax     = 20
	approvedMax = 50
	// resultChars is how much of a result's text after its status line
	// the summary reads.
	resultChars = 500
)

// startsTurn: the person's words, the task and a continue start a turn.
func startsTurn(m agent.Message) bool {
	switch m.Kind {
	case agent.KindSaid, agent.KindSummary, kindTask, kindResume:
		return true
	}
	return false
}

// summaryResult is a result's status line and the start of the rest.
func summaryResult(r ai.ToolResultMessage) string {
	status, rest, _ := strings.Cut(r.Text(), "\n")
	if rest = strings.TrimSpace(rest); rest == "" {
		return status
	}
	return status + "\n" + compaction.Truncate(rest, resultChars)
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

// allowedLine begins the line of a result whose call the person approved.
const allowedLine = "The person allowed this"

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
			if approvedResult(msg.Text()) {
				c := calls[msg.ToolCallID]
				d.Approved = append(d.Approved, approvedStep{At: m.At, Tool: msg.ToolName, Intent: intentOf(c), Status: resultStatus(msg.Text())})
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

// approvedResult reports whether a result says the person approved its
// call, or a step of a phone_batch.
func approvedResult(text string) bool {
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), allowedLine) {
			return true
		}
	}
	return false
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

// summaryPrompts are the summary requests' texts for a task on a phone.
var summaryPrompts = compaction.Prompts{
	System:     summarySystem,
	Summary:    summaryFirst,
	Update:     summaryUpdate,
	TurnPrefix: summaryTurnPrefix,
}

const summarySystem = `You are a context summarization assistant. Your task is to read a conversation between a person and an AI agent that operates their phone, then produce a structured summary following the exact format specified.

Do NOT continue the conversation. Do NOT respond to any questions in the conversation. Do NOT call tools. ONLY output the structured summary.`

const summaryFirst = `The messages above are a conversation to summarize. Create a structured context checkpoint summary that another LLM will use to continue the task on the phone.

Use this EXACT format:

## Goal
[What is the person trying to get done on their phone? Can be multiple items if the task changed.]

## Constraints & Preferences
- [Any constraints, preferences, or requirements the person gave]
- [Or "(none)" if none were mentioned]

## Progress
### Done on the phone (cannot be undone)
- [x] [Messages sent, payments, purchases, bookings, posts, deletions, settings changed: what, where, to whom, how much. Never repeat these.]
- [Or "(none)"]

### Done
- [x] [Other steps completed: apps opened, screens read, what was found]

### In Progress
- [ ] [Current work]

### Blocked
- [Issues preventing progress, if any: approvals declined, handoffs, errors]

## Key Decisions
- **[Decision]**: [Brief rationale]

## Next Steps
1. [Ordered list of what should happen next]

## Critical Context
- [What the screens showed that is needed to continue: names, numbers, amounts, dates, addresses]
- [Or "(none)" if not applicable]

Keep each section concise. Preserve exact names, numbers, amounts, addresses and text typed, but never write a password or a code.`

const summaryUpdate = `The messages above are NEW conversation messages to incorporate into the existing summary provided in <previous-summary> tags.

Update the existing structured summary with new information. RULES:
- PRESERVE all existing information from the previous summary
- PRESERVE every item of "Done on the phone (cannot be undone)" and ADD the new ones
- ADD new progress, decisions, and context from the new messages
- UPDATE the Progress section: move items from "In Progress" to "Done" when completed
- UPDATE "Next Steps" based on what was accomplished
- PRESERVE exact names, numbers, amounts, addresses and text typed, but never write a password or a code
- If something is no longer relevant, you may remove it

Use this EXACT format:

## Goal
[Preserve existing goals, add new ones if the task changed]

## Constraints & Preferences
- [Preserve existing, add new ones the person gave]

## Progress
### Done on the phone (cannot be undone)
- [x] [Every earlier item AND the new messages sent, payments, purchases, bookings, posts, deletions, settings changed. Never repeat these.]

### Done
- [x] [Include previously done items AND newly completed steps]

### In Progress
- [ ] [Current work - update based on progress]

### Blocked
- [Current blockers - remove if resolved]

## Key Decisions
- **[Decision]**: [Brief rationale] (preserve all previous, add new)

## Next Steps
1. [Update based on current state]

## Critical Context
- [Preserve important context, add new if needed]

Keep each section concise.`

const summaryTurnPrefix = `The messages above are earlier context from a task on the phone that goes on. Later messages are stored separately and do not need to be reconstructed.

Create a concise checkpoint of the person's request and the progress shown above. This checkpoint will be placed before the later messages so the task can continue with the necessary context.

## Original Request
[What did the person ask for?]

## Done on the phone (cannot be undone)
- [Messages sent, payments, purchases, bookings, posts, deletions, settings changed. Never repeat these. Or "(none)"]

## Progress So Far
- [Key decisions and steps completed in these messages]

## Context Needed to Continue
- [Information from these messages needed to understand the later work]

Only summarize information explicitly present above. Do not infer or recreate later messages. Never write a password or a code.`
