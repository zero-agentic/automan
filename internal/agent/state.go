package agent

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

// The helpers below, but emit, are called with a.mu held.

// seen keeps the id counter ahead of id.
func (a *Agent) seen(id string) {
	if n, ok := strings.CutPrefix(id, "m"); ok {
		if i, err := strconv.Atoi(n); err == nil && i > a.seq {
			a.seq = i
		}
	}
}

func (a *Agent) nextID() string {
	a.seq++
	return "m" + strconv.Itoa(a.seq)
}

// given gives m the id and the time it lacks.
func (a *Agent) given(m Message) Message {
	if m.ID == "" {
		m.ID = a.nextID()
	} else {
		a.seen(m.ID)
	}
	if m.At.IsZero() {
		m.At = time.Now()
	}
	return m
}

// pending finds the pending message id in the queue.
func (a *Agent) pending(id string) (int, error) {
	if i := slices.IndexFunc(a.queue, func(m Message) bool { return m.ID == id }); i >= 0 {
		return i, nil
	}
	if _, ok := a.byID[id]; ok {
		return 0, ErrRead
	}
	return 0, ErrNoMessage
}

// record adds m to the log, and to the wire when it is a message of the
// model (an assistant turn or a tool result).
func (a *Agent) record(m Message) Message {
	m = a.given(m)
	model := m.Kind == KindAssistant || m.Kind == KindToolResult
	if !model && m.Message == nil {
		m.Message = llm.UserMessage{}
	}
	a.byID[m.ID] = len(a.log)
	a.log = append(a.log, m)
	if model {
		a.wire = append(a.wire, m.Message)
		a.ids = append(a.ids, m.ID)
	}
	return m
}

// unsent returns the parts a restored conversation had not sent: the
// messages of the log after the wire's last assistant or tool message.
// When the wire ends at a user message those were sent with it.
func (a *Agent) unsent() []Message {
	last := len(a.wire) - 1
	if last < 0 {
		return nil
	}
	if _, user := a.wire[last].(llm.UserMessage); user {
		return nil
	}
	i, ok := a.byID[a.ids[last]]
	if !ok {
		return nil
	}
	var out []Message
	for _, m := range a.log[i+1:] {
		if m.Kind != KindAssistant && m.Kind != KindToolResult {
			out = append(out, m)
		}
	}
	return out
}

// marked runs f, which may set Cleared and Dropped on the wire's messages
// and free the bytes of their pictures, and writes what it changed back to
// the log. It returns the ids newly cleared and newly dropped.
func (a *Agent) marked(f func()) (cleared, dropped []string) {
	before := slices.Clone(a.wire)
	f()
	for i, w := range a.wire {
		if i >= len(before) {
			break
		}
		c, d := marks(w)
		bc, bd := marks(before[i])
		if c && !bc {
			cleared = append(cleared, a.ids[i])
		}
		if d && !bd {
			dropped = append(dropped, a.ids[i])
		}
	}
	a.writeBack()
	return cleared, dropped
}

// writeBack copies the marks of the wire to the log messages that have its
// ids, and frees the pictures that clearing freed.
func (a *Agent) writeBack() {
	for i, w := range a.wire {
		li, ok := a.byID[a.ids[i]]
		if !ok {
			continue
		}
		m := &a.log[li]
		w, user := w.(llm.UserMessage)
		if !user {
			m.Message = a.wire[i]
			continue
		}
		if u, ok := m.Message.(llm.UserMessage); ok {
			u.Cleared, u.Dropped = w.Cleared, w.Dropped
			m.Message = u
		}
		if !w.Cleared {
			continue
		}
		for _, id := range a.sends[a.ids[i]] {
			if pi, ok := a.byID[id]; ok {
				a.log[pi].Message = withoutBytes(a.log[pi].Message)
			}
		}
	}
}

// withoutBytes is a message of the person's without the bytes of its
// pictures, as llm leaves the pictures of what it cleared: their number
// stays.
func withoutBytes(m llm.Message) llm.Message {
	u, ok := m.(llm.UserMessage)
	if !ok || !slices.ContainsFunc(u.Content, func(c llm.Content) bool { im, ok := c.(llm.ImageContent); return ok && im.Data != nil }) {
		return m
	}
	u.Content = slices.Clone(u.Content)
	for i, c := range u.Content {
		if im, ok := c.(llm.ImageContent); ok {
			u.Content[i] = llm.ImageContent{MimeType: im.MimeType}
		}
	}
	return u
}

// emit delivers e to the subscribers, one at a time, without the lock.
func (a *Agent) emit(e Event) {
	a.mu.Lock()
	subs := slices.Clone(a.subs)
	a.mu.Unlock()
	for _, s := range subs {
		if !s.off.Load() {
			s.f(e)
		}
	}
}

// join is Config.Compose's default.
func join(parts []Message) llm.UserMessage {
	var texts []string
	var images []llm.ImageContent
	for _, p := range parts {
		if text := p.Text(); text != "" {
			texts = append(texts, text)
		}
		images = append(images, p.Images()...)
	}
	return llm.UserText(strings.Join(texts, "\n\n"), images...)
}
