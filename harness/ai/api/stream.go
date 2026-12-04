package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
)

// errStopped: the reader of the events stopped reading.
var errStopped = errors.New("api: the reader stopped")

// out is an answer as it streams in: the message so far, the state of its
// blocks, and the reader its events go to. A Partial shares the message's
// blocks: a reader that keeps one past its event clones its Content.
type out struct {
	msg     ai.AssistantMessage
	blocks  []*block
	yield   func(ai.AssistantMessageEvent) bool
	started bool
}

// block is the state of a block of the message.
type block struct {
	// text is the text, the thinking or the JSON of the arguments so far.
	text strings.Builder
	// input is a call's arguments as its start gave them, for a call no
	// delta came for.
	input string
	open  bool
}

func (o *out) emit(ev ai.AssistantMessageEvent) error {
	if !o.yield(ev) {
		return errStopped
	}
	return nil
}

// start says the answer began.
func (o *out) start() error {
	if o.started {
		return nil
	}
	o.started = true
	return o.emit(ai.StartEvent{Partial: o.msg})
}

// begin adds a block: text, thinking or a call. It returns its index.
func (o *out) begin(c ai.Content) (int, error) {
	i := len(o.msg.Content)
	b := &block{open: true}
	o.msg.Content = append(o.msg.Content, c)
	o.blocks = append(o.blocks, b)
	var ev ai.AssistantMessageEvent
	switch c := c.(type) {
	case ai.TextContent:
		b.text.WriteString(c.Text)
		ev = ai.TextStartEvent{ContentIndex: i, Partial: o.msg}
	case ai.ThinkingContent:
		b.text.WriteString(c.Thinking)
		ev = ai.ThinkingStartEvent{ContentIndex: i, Partial: o.msg}
	case ai.ToolCall:
		ev = ai.ToolCallStartEvent{ContentIndex: i, Partial: o.msg}
	default:
		b.open = false
		return i, nil
	}
	return i, o.emit(ev)
}

// delta adds d to the open block i.
func (o *out) delta(i int, d string) error {
	if i < 0 || i >= len(o.blocks) || !o.blocks[i].open || d == "" {
		return nil
	}
	b := o.blocks[i]
	b.text.WriteString(d)
	switch c := o.msg.Content[i].(type) {
	case ai.TextContent:
		c.Text = b.text.String()
		o.msg.Content[i] = c
		return o.emit(ai.TextDeltaEvent{ContentIndex: i, Delta: d, Partial: o.msg})
	case ai.ThinkingContent:
		c.Thinking = b.text.String()
		o.msg.Content[i] = c
		return o.emit(ai.ThinkingDeltaEvent{ContentIndex: i, Delta: d, Partial: o.msg})
	case ai.ToolCall:
		return o.emit(ai.ToolCallDeltaEvent{ContentIndex: i, Delta: d, Partial: o.msg})
	}
	return nil
}

// replace makes text the whole of the open block i, without an event: what
// the API says the block came to.
func (o *out) replace(i int, text string) {
	if i < 0 || i >= len(o.blocks) || !o.blocks[i].open {
		return
	}
	b := o.blocks[i]
	b.text.Reset()
	b.text.WriteString(text)
	switch c := o.msg.Content[i].(type) {
	case ai.TextContent:
		c.Text = text
		o.msg.Content[i] = c
	case ai.ThinkingContent:
		c.Thinking = text
		o.msg.Content[i] = c
	}
}

// end ends the open block i; a call's arguments are read now.
func (o *out) end(i int) error {
	if i < 0 || i >= len(o.blocks) || !o.blocks[i].open {
		return nil
	}
	b := o.blocks[i]
	b.open = false
	switch c := o.msg.Content[i].(type) {
	case ai.TextContent:
		return o.emit(ai.TextEndEvent{ContentIndex: i, Content: c.Text, Partial: o.msg})
	case ai.ThinkingContent:
		return o.emit(ai.ThinkingEndEvent{ContentIndex: i, Content: c.Thinking, Partial: o.msg})
	case ai.ToolCall:
		raw := b.text.String()
		if raw == "" {
			raw = b.input
		}
		c.Arguments, c.ArgumentsError = parseArguments(raw)
		o.msg.Content[i] = c
		return o.emit(ai.ToolCallEndEvent{ContentIndex: i, ToolCall: c, Partial: o.msg})
	}
	return nil
}

// endAll ends the blocks still open, in their order.
func (o *out) endAll() error {
	for i := range o.blocks {
		if err := o.end(i); err != nil {
			return err
		}
	}
	return nil
}

// keep keeps the blocks f keeps, and returns where each old index went, -1
// for a block dropped.
func (o *out) keep(f func(ai.Content) bool) []int {
	moved := make([]int, len(o.blocks))
	var content []ai.Content
	var blocks []*block
	for i, c := range o.msg.Content {
		moved[i] = -1
		if f(c) {
			moved[i] = len(content)
			content, blocks = append(content, c), append(blocks, o.blocks[i])
		}
	}
	o.msg.Content, o.blocks = content, blocks
	return moved
}

// clear drops every block: a refused answer keeps none.
func (o *out) clear() {
	o.msg.Content, o.blocks = nil, nil
}

// hasCalls reports whether the message has calls.
func (o *out) hasCalls() bool {
	return slices.ContainsFunc(o.msg.Content, func(c ai.Content) bool { _, ok := c.(ai.ToolCall); return ok })
}

// parseArguments reads a call's arguments, a JSON object; empty is none.
// JSON with raw control characters or bad escapes in its strings is
// repaired first.
func parseArguments(raw string) (map[string]any, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}, ""
	}
	var args map[string]any
	err := json.Unmarshal([]byte(raw), &args)
	if err != nil {
		if fixed := repairJSON(raw); fixed != raw && json.Unmarshal([]byte(fixed), &args) == nil {
			err = nil
		}
	}
	if err != nil {
		return nil, "The arguments are not a JSON object: " + err.Error()
	}
	return args, ""
}

// repairJSON escapes the raw control characters in the strings of s, and
// doubles a backslash before a character that is no escape.
func repairJSON(s string) string {
	var b strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !in {
			b.WriteByte(c)
			in = c == '"'
			continue
		}
		switch {
		case c == '"':
			b.WriteByte(c)
			in = false
		case c == '\\':
			if i+1 == len(s) {
				b.WriteString(`\\`)
				continue
			}
			n := s[i+1]
			if n == 'u' && i+6 <= len(s) && isHex(s[i+2:i+6]) {
				b.WriteString(s[i : i+6])
				i += 5
				continue
			}
			if strings.IndexByte(`"\/bfnrt`, n) >= 0 {
				b.WriteString(s[i : i+2])
				i++
				continue
			}
			b.WriteString(`\\`)
		case c < 0x20:
			switch c {
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				const hex = "0123456789abcdef"
				b.WriteString(`\u00`)
				b.WriteByte(hex[c>>4])
				b.WriteByte(hex[c&15])
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if !strings.ContainsRune("0123456789abcdefABCDEF", rune(s[i])) {
			return false
		}
	}
	return true
}

// streamError is an error the API sent within its stream: msg, and its
// types, codes or HTTP statuses as the API names them. An error of no type
// Automan knows is the service's, unless msg says the conversation outgrew
// the model.
func streamError(msg string, types ...string) error {
	status := 0
	for _, typ := range types {
		switch typ {
		case "context_length_exceeded", "model_context_window_exceeded":
			return &ai.APIError{Kind: ai.ErrOverflow, Message: cmp.Or(msg, typ)}
		case "rate_limit_error", "rate_limit_exceeded":
			status = cmp.Or(status, http.StatusTooManyRequests)
		case "invalid_request_error", "invalid_request":
			status = cmp.Or(status, http.StatusBadRequest)
		case "authentication_error":
			status = cmp.Or(status, http.StatusUnauthorized)
		case "permission_error":
			status = cmp.Or(status, http.StatusForbidden)
		case "not_found_error":
			status = cmp.Or(status, http.StatusNotFound)
		case "request_too_large":
			status = cmp.Or(status, http.StatusRequestEntityTooLarge)
		default:
			if n, err := strconv.Atoi(typ); err == nil && n >= 400 && n < 600 {
				status = cmp.Or(status, n)
			}
		}
		msg = cmp.Or(msg, typ)
	}
	if status == 0 {
		status = http.StatusInternalServerError
		if ai.OverflowMessage(msg) {
			status = http.StatusBadRequest
		}
	}
	return &ai.APIError{Kind: kindOf(status, msg), Message: msg}
}

// noData reports whether ev holds nothing to read: an event without data,
// such as a ping, or the end of the stream as some services mark it.
func noData(ev SSEEvent) bool {
	d := strings.TrimSpace(ev.Data)
	return d == "" || d == "[DONE]"
}

// badJSON is the error of an event whose data is not JSON.
func badJSON(err error) error {
	return &ai.APIError{Kind: ai.ErrBadAnswer, Message: "the API's answer is not JSON: " + err.Error()}
}
