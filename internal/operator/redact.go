package operator

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/secret"
)

// redactor is what a conversation's file keeps (runtime.Redactor): no text a
// call typed into a password or code field, and the screens as the MCP
// session keeps them (record.go).
type redactor struct {
	// secrets are the texts the task's calls typed into password and code
	// fields, which no later entry may hold. They are not kept: a task
	// that Automan restarted begins with none, and what was written
	// before holds only the mask.
	secrets []secret.Value
	// shown and kept are the phone's screen the stretch's first message
	// carries, as the model read it and as the file keeps it.
	shown, kept string
	// screens are the screens the person's questions about the screen were
	// given later (screenNote), as the file keeps them, by how the model
	// read them.
	screens map[string]string
}

func newRedactor() *redactor { return &redactor{screens: map[string]string{}} }

// screen keeps how the file keeps a screen a question was given.
func (rd *redactor) screen(shown, kept string) {
	if shown != kept {
		rd.screens[shown] = kept
	}
}

// Entry is the entry of m as the file keeps it.
func (rd *redactor) Entry(e session.Entry, m agent.Message, results map[string]agent.AgentToolResult) session.Entry {
	switch m.Kind {
	case agent.KindAssistant:
		am, _ := m.Message.(ai.AssistantMessage)
		e.Content = rd.content(am.Content, results)
	case agent.KindToolResult:
		// The result the MCP session says to keep, when the model read that
		// very result.
		text := m.Text()
		if r, ok := results[m.Message.(ai.ToolResultMessage).ToolCallID]; ok && r.Text() == text {
			if res, _ := r.Details.(phoneResult); res.kept != nil {
				text = res.kept.Kept
			}
		}
		e.Text = rd.scrub(text)
	case kindTask, kindResume:
		// The first screen as the file keeps it.
		if rd.shown != "" && rd.kept != rd.shown {
			e.Text = strings.ReplaceAll(e.Text, rd.shown, rd.kept)
		}
		if m.Kind == kindResume {
			e.Text = rd.scrub(e.Text)
		}
	case agent.KindSaid:
		// The person's words stay as they wrote them.
	case kindScreen:
		for shown, kept := range rd.screens {
			if strings.Contains(e.Text, shown) {
				e.Text = strings.ReplaceAll(e.Text, shown, kept)
				delete(rd.screens, shown)
			}
		}
		e.Text = rd.scrub(e.Text)
	default:
		e.Text = rd.scrub(e.Text)
	}
	return e
}

// Text is a summary as the file keeps it.
func (rd *redactor) Text(s string) string { return rd.scrub(s) }

// addSecret keeps a copy of v, trimmed, unless it is too short to tell from
// other words or is kept already. The copy outlives v, which its owner wipes.
func (rd *redactor) addSecret(v secret.Value) {
	v.Open(func(plain string) error {
		text := strings.TrimSpace(plain)
		if len([]rune(text)) < 3 {
			return nil
		}
		kept := false
		for _, have := range rd.secrets {
			have.Open(func(p string) error { kept = kept || p == text; return nil })
		}
		if kept {
			return nil
		}
		rd.secrets = append(rd.secrets, secret.NewValue(v.Label(), text))
		return nil
	})
}

// scrub takes the secrets out of s.
func (rd *redactor) scrub(s string) string {
	return secret.NewMasker(rd.secrets).Replace(s)
}

// scrubAny takes the secrets out of every string of v, a decoded JSON
// value, which it returns (maps and slices are changed in place).
func (rd *redactor) scrubAny(v any) (out any) {
	secret.NewMasker(rd.secrets).Batch(func(replace func(string) string) {
		out = scrubValue(v, replace)
	})
	return out
}

func scrubValue(v any, replace func(string) string) any {
	switch v := v.(type) {
	case string:
		return replace(v)
	case map[string]any:
		for k, x := range v {
			v[k] = scrubValue(x, replace)
		}
		return v
	case []any:
		for i, x := range v {
			v[i] = scrubValue(x, replace)
		}
		return v
	}
	return v
}

// holds reports whether a JSON value, decoded, holds a secret in any of its
// strings or keys. A value that is not JSON holds one if it has any at all:
// it cannot be told.
func (rd *redactor) holds(raw json.RawMessage) bool {
	if len(raw) == 0 || len(rd.secrets) == 0 {
		return false
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return true
	}
	found := false
	secret.NewMasker(rd.secrets).Batch(func(replace func(string) string) {
		var walk func(any) bool
		walk = func(v any) bool {
			switch v := v.(type) {
			case string:
				return replace(v) != v
			case map[string]any:
				for k, x := range v {
					if replace(k) != k || walk(x) {
						return true
					}
				}
			case []any:
				return slices.ContainsFunc(v, walk)
			}
			return false
		}
		found = walk(v)
	})
	return found
}

// clone copies a decoded JSON value.
func clone(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = clone(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = clone(x)
		}
		return out
	}
	return v
}

// content is the model's turn as the file keeps it: the text a secret call
// typed is the mask (and the key it tapped on a passcode keypad is gone), and
// that text is a secret from then on, which no block holds: a text has the
// mask, and a block of reasoning or a fallback block that holds one is left
// out, as a signature cannot be masked. A turn with any block changed or
// left out keeps no reasoning, fallback blocks or signatures at all: they
// were the model's for the turn as it was.
func (rd *redactor) content(blocks []ai.Content, results map[string]agent.AgentToolResult) ai.Contents {
	out := slices.Clone(blocks)
	changed := false
	for i, b := range out {
		if call, ok := b.(ai.ToolCall); ok {
			var hid bool
			call.Arguments, hid = rd.hidden(call, results)
			changed = changed || hid
			out[i] = call
		}
	}
	out = slices.DeleteFunc(out, func(b ai.Content) bool {
		switch b := b.(type) {
		case ai.OpaqueContent:
			return rd.holds(b.JSON)
		case ai.ThinkingContent:
			return rd.scrub(b.Thinking) != b.Thinking || rd.scrub(b.ThinkingSignature) != b.ThinkingSignature
		}
		return false
	})
	changed = changed || len(out) < len(blocks)
	for i, b := range out {
		switch b := b.(type) {
		case ai.TextContent:
			text := rd.scrub(b.Text)
			changed = changed || text != b.Text
			b.Text = text
			out[i] = b
		case ai.ToolCall:
			before, _ := ai.Marshal(b.Arguments)
			b.Arguments = rd.scrubAny(b.Arguments).(map[string]any)
			after, _ := ai.Marshal(b.Arguments)
			changed = changed || string(before) != string(after)
			out[i] = b
		}
	}
	if !changed {
		return out
	}
	out = slices.DeleteFunc(out, func(b ai.Content) bool {
		switch b.(type) {
		case ai.ThinkingContent, ai.OpaqueContent:
			return true
		}
		return false
	})
	for i, b := range out {
		switch b := b.(type) {
		case ai.TextContent:
			b.TextSignature = ""
			out[i] = b
		case ai.ToolCall:
			b.ThoughtSignature = ""
			out[i] = b
		}
	}
	return out
}

// hidden are the arguments of a call with what a secret call typed masked,
// and whether that changed them.
func (rd *redactor) hidden(call ai.ToolCall, results map[string]agent.AgentToolResult) (map[string]any, bool) {
	args := clone(call.Arguments).(map[string]any)
	if args == nil {
		args = map[string]any{}
	}
	// A call whose result has no kept form (the call failed, or Stop cut it
	// off) is judged by what it asked for: any type may have typed a
	// secret.
	res, _ := results[call.ID].Details.(phoneResult)
	k := res.kept
	if k == nil {
		k = &mcp.KeptMeta{}
		switch call.Name {
		case "phone_type":
			k.Secret = true
		case "phone_batch":
			steps, _ := args["steps"].([]any)
			k.SecretSteps = mcp.MaybeSecretSteps(steps)
		}
	}
	changed := false
	if call.Name == "phone_batch" {
		steps, _ := args["steps"].([]any)
		for _, j := range k.SecretSteps {
			if j >= 0 && j < len(steps) {
				step, _ := steps[j].(map[string]any)
				tool, _ := step["tool"].(string)
				changed = rd.hide(step, tool) || changed
			}
		}
	} else if k.Secret {
		changed = rd.hide(args, call.Name)
	}
	return args, changed
}

// hide masks what a secret step, of the tool (phone_tap or tap, ...), types,
// and drops which key of a passcode keypad it taps, by place or by its text,
// as the gateway does for the history (gateway.hideSecret). It reports
// whether it changed anything.
func (rd *redactor) hide(args map[string]any, tool string) bool {
	changed := false
	if text, _ := args["text"].(string); text != "" {
		rd.addSecret(secret.NewValue("", text))
		args["text"] = gateway.SecretMask
		changed = true
	}
	if strings.TrimPrefix(tool, "phone_") == "tap" {
		for _, k := range []string{"ref", "x", "y", "find", "role"} {
			if _, ok := args[k]; ok {
				delete(args, k)
				changed = true
			}
		}
	}
	return changed
}
