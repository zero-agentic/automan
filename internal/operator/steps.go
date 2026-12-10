package operator

import (
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
)

// The steps of a call that is not the phone's, as a conversation's log
// keeps them (Status.Log).

// stepStatus is a call's status in its log: done, or the code of its error,
// from its result's text.
func stepStatus(failed bool, text string) string {
	if !failed {
		return "done"
	}
	if code, ok := strings.CutPrefix(text, "error: "); ok {
		code, _, _ = strings.Cut(code, "\n")
		return code
	}
	return "error"
}

// startedCard is what a call started, for the card the thread shows: a
// subagent call's tasks, job_propose's batch task.
type startedCard struct{ call, job string }

// startedCardOf reads it off the call and the first line of its result.
func startedCardOf(c ai.ToolCall, failed bool, text string) startedCard {
	switch {
	case failed:
	case c.Name == subagentName:
		return startedCard{call: c.ID}
	case c.Name == jobProposeName:
		first, _, _ := strings.Cut(text, "\n")
		if id, ok := strings.CutPrefix(first, jobProposedText); ok {
			job, _, _ := strings.Cut(id, " ")
			return startedCard{job: job}
		}
	}
	return startedCard{}
}

// stepIntent is what a call is about, for its log: the file, dataset,
// phone, task or batch task it names.
func stepIntent(c ai.ToolCall) string {
	for _, k := range []string{"path", "dataset", "source", "phone", "task", "job", "id", "pattern"} {
		if v, _ := c.Arguments[k].(string); v != "" {
			return cut(v, 120)
		}
	}
	return ""
}

// OnPhone reports whether s is a call of a phone's tool, which the phone's
// task in the gateway keeps as a step of its own.
func (s Step) OnPhone() bool { return phoneTool(s.Tool) }
