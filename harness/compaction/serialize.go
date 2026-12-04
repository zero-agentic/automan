package compaction

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
)

// resultMaxChars is how much of a result's text the summary reads by
// default.
const resultMaxChars = 2000

// Serialize is msgs as the text a summary request reads, so that the model
// does not take them for a conversation to go on with. It leaves out
// pictures and thinking, and gives each result as result says (nil: its
// text, also when cleared, cut to 2000 characters).
func Serialize(msgs []ai.Message, result func(ai.ToolResultMessage) string) string {
	if result == nil {
		result = ResultText
	}
	var parts []string
	for _, m := range msgs {
		switch m := m.(type) {
		case ai.UserMessage:
			if t := m.Text(); t != "" {
				parts = append(parts, "[User]: "+t)
			}
		case ai.AssistantMessage:
			if slices.ContainsFunc(m.Content, func(c ai.Content) bool { _, ok := c.(ai.TextContent); return ok }) {
				parts = append(parts, "[Assistant]: "+m.Text())
			}
			var calls []string
			for _, c := range m.ToolCalls() {
				calls = append(calls, callText(c))
			}
			if len(calls) > 0 {
				parts = append(parts, "[Assistant tool calls]: "+strings.Join(calls, "; "))
			}
		case ai.ToolResultMessage:
			if t := result(m); t != "" {
				parts = append(parts, "[Tool result]: "+t)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// ResultText is a result's text, cleared or not, cut to 2000 characters.
func ResultText(r ai.ToolResultMessage) string { return Truncate(r.Text(), resultMaxChars) }

// Truncate is the first n characters of s, and how many more there were.
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return fmt.Sprintf("%s\n\n[... %d more characters truncated]", string(r[:n]), len(r)-n)
}

// callText is a call as name(key=JSON, …), its arguments in key order.
func callText(c ai.ToolCall) string {
	keys := make([]string, 0, len(c.Arguments))
	for k := range c.Arguments {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	args := make([]string, len(keys))
	for i, k := range keys {
		v, _ := ai.Marshal(c.Arguments[k])
		args[i] = k + "=" + string(v)
	}
	return c.Name + "(" + strings.Join(args, ", ") + ")"
}
