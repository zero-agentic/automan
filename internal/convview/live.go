package convview

import (
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// Now is what a conversation's model does now, beyond its steps: the
// summary of the earlier steps it writes, or its answer's thinking and
// words as they came.
type Now struct {
	Compacting bool   `json:"compacting,omitempty"`
	Thinking   string `json:"thinking,omitempty"`
	Text       string `json:"text,omitempty"`
}

// NowOf is what conv's model does now, streaming giving the answer it
// writes (operator.Runner.Streaming); zero once conv ended.
func NowOf(conv *operator.Status, streaming func(id string) (ai.AssistantMessage, bool)) Now {
	if conv == nil || !conv.Running() {
		return Now{}
	}
	if conv.Compacting != nil {
		return Now{Compacting: true}
	}
	var n Now
	if m, ok := streaming(conv.ID); ok {
		n.Thinking, n.Text = streamed(m)
	}
	return n
}

// streamed is the answer the model writes now: its thinking and its
// words, as far as they came.
func streamed(m ai.AssistantMessage) (thinking, text string) {
	var th, tx []string
	for _, c := range m.Content {
		switch b := c.(type) {
		case ai.ThinkingContent:
			if s := strings.TrimSpace(b.Thinking); s != "" && !b.Redacted {
				th = append(th, s)
			}
		case ai.TextContent:
			if s := strings.TrimSpace(b.Text); s != "" {
				tx = append(tx, s)
			}
		}
	}
	return strings.Join(th, "\n\n"), strings.Join(tx, "\n\n")
}

// stepThoughts are the thinking of a conversation's calls of the phone's
// tools by the gateway step it goes under: each call's under the first of
// the task's steps that began after its answer came and by the time it
// ended. The other calls keep their own (operator.Step.Thinking).
func stepThoughts(conv *operator.Status, steps []gateway.StepView) map[int]string {
	if conv == nil {
		return nil
	}
	out := map[int]string{}
	j := 0
	for _, x := range conv.Log {
		if !x.OnPhone() {
			continue
		}
		for j < len(steps) && (steps[j].Tool == gateway.PersonStep || steps[j].At.Before(x.Answered)) {
			j++
		}
		if x.Thinking != "" && j < len(steps) && !steps[j].At.After(x.At) {
			out[steps[j].Index] = x.Thinking
		}
	}
	return out
}
