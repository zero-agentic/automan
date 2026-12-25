package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// Loaded is a transcript read back, with what agent.Config.Snapshot needs
// to go on from it.
type Loaded struct {
	Info
	// Snapshot is the conversation: the wire with its Cleared marks, the
	// id of each wire message, the log, the sends, the header's session,
	// and Seq.
	//
	// It holds no picture a tool returned (a transcript has none) and no
	// turn the crash cut in two: when the last turn of the model made calls
	// that were not all answered, the turn and everything after it is left
	// out, so that the conversation ends at a result or at the person's
	// message, and the next request is valid.
	Snapshot agent.Snapshot
	// Pending are the messages sent to the conversation that the model has
	// not read (TypeQueued), oldest first, for the harness to steer into the
	// next stretch.
	Pending []agent.Message
}

// logEntry is a message of the log with what Load needs to finish it.
type logEntry struct {
	msg      agent.Message
	pictures []Picture
	send     string // the wire id of the send that took it, if one did
}

// wireEntry is a message of the wire: one a message of the log made as it
// is (an assistant or tool message), a send, composed at the end, or a
// compaction, applied to the wire before it.
type wireEntry struct {
	id         string
	log        int   // the log index of the message, -1 for a send
	parts      []int // for a send, the log indexes of its parts
	compaction *agent.Compaction
}

// Load reads the transcript at path (the whole file, line by line) and
// rebuilds the conversation. compose makes the user message of a send from
// its parts, as agent.Config.Compose does; nil is its default (the parts'
// texts joined with a blank line, their pictures, Role ai.RoleUser). The
// pictures of the person's that are in the files come back with their bytes,
// except those of a message a clear took out of the conversation: those
// are as agent leaves them, the type without the bytes.
func Load(path string, compose func([]agent.Message) ai.UserMessage) (*Loaded, error) {
	if compose == nil {
		compose = composeDefault
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var (
		is      infoScan
		log     []logEntry
		byID    = map[string]int{}
		wire    []wireEntry
		queue   = newQueue()
		cut     = newCutTurn()
		cleared = map[string]bool{}
	)
	n := 0
	_, err = scan(f, func(line []byte) error {
		n++
		if err := is.line(line); err != nil {
			return err
		}
		if n == 1 {
			return nil
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		switch e.Type {
		case TypeMessage:
			m, err := messageOf(e)
			if err != nil {
				return fmt.Errorf("line %d: %w", n, err)
			}
			if _, dup := byID[e.ID]; dup {
				return fmt.Errorf("line %d: message id %s again", n, e.ID)
			}
			byID[e.ID] = len(log)
			log = append(log, logEntry{msg: m, pictures: e.Images})
			cut.message(e)
			if e.Kind == agent.KindAssistant || e.Kind == agent.KindToolResult {
				wire = append(wire, wireEntry{id: e.ID, log: len(log) - 1})
			}
		case TypeSend:
			w := wireEntry{id: e.ID, log: -1}
			for _, id := range e.Parts {
				i, ok := byID[id]
				if !ok {
					return fmt.Errorf("line %d: send of the unknown message %s", n, id)
				}
				w.parts = append(w.parts, i)
				log[i].send = e.ID
			}
			wire = append(wire, w)
		case TypeCompaction:
			if _, dup := byID[e.ID]; dup {
				return fmt.Errorf("line %d: message id %s again", n, e.ID)
			}
			byID[e.ID] = len(log)
			log = append(log, logEntry{msg: agent.Message{ID: e.ID, Kind: agent.KindSummary, At: e.At, Message: ai.UserText(e.Summary)}})
			cut.message(Entry{Kind: agent.KindSummary})
			c := compactionOf(e)
			wire = append(wire, wireEntry{id: e.ID, log: len(log) - 1, compaction: &c})
		case TypeClear:
			for _, id := range e.IDs {
				cleared[id] = true
			}
		case TypeQueued:
			queue.queued(e)
		case TypeUnqueued:
			queue.unqueued(e)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	info, err := is.done()
	if err != nil {
		return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	info.Path = path
	l := &Loaded{Info: info}

	// A turn the crash cut in two goes, with what follows it.
	if k := cut.kept(); k < len(log) {
		wire = wire[:slices.IndexFunc(wire, func(w wireEntry) bool { return w.log == k })]
		log = log[:k]
	}

	// The pictures, and the marks.
	files := picturesDir(path)
	for i := range log {
		le := &log[i]
		free := le.send != "" && cleared[le.send]
		var images []ai.ImageContent
		for _, p := range le.pictures {
			im := ai.ImageContent{MimeType: p.MIME}
			if !free {
				data, err := readPicture(files, p.File)
				switch {
				case errors.Is(err, fs.ErrNotExist):
					continue
				case err != nil:
					return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
				}
				im.Data = data
			}
			images = append(images, im)
		}
		if u, ok := le.msg.Message.(ai.UserMessage); ok && len(images) > 0 {
			le.msg.Message = ai.UserText(u.Text(), images...)
		}
		le.msg.Message = marked(le.msg.Message, cleared[le.msg.ID])
	}
	snap := agent.Snapshot{Session: info.Header.Session, Seq: info.Seq, Sends: map[string][]string{}}
	for _, w := range wire {
		if w.log < 0 {
			ids := make([]string, len(w.parts))
			for i, p := range w.parts {
				ids[i] = log[p].msg.ID
			}
			snap.Sends[w.id] = ids
		}
		if c := w.compaction; c != nil {
			var ok bool
			if snap.Wire, snap.IDs, ok = agent.ApplyCompaction(snap.Wire, snap.IDs, w.id, *c); !ok {
				return nil, fmt.Errorf("transcript: %s: compaction %s keeps the unknown message %s", filepath.Base(path), w.id, c.FirstKept)
			}
			snap.Compaction = c
			continue
		}
		var m ai.Message
		if w.log >= 0 {
			m = log[w.log].msg.Message
		} else {
			var parts []agent.Message
			for _, p := range w.parts {
				parts = append(parts, log[p].msg)
			}
			m = compose(parts)
		}
		was := agent.Message{Message: m}
		m = marked(m, was.Cleared() || cleared[w.id])
		snap.Wire = append(snap.Wire, m)
		snap.IDs = append(snap.IDs, w.id)
	}
	for _, le := range log {
		snap.Messages = append(snap.Messages, le.msg)
		// A message the model read is no longer queued; one a cut turn took
		// with it is, again.
		queue.done(le.msg.ID)
	}
	pending, err := queue.pending(files)
	if err != nil {
		return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	l.Snapshot, l.Pending = snap, pending
	return l, nil
}

// messageOf is the message of a message entry, without its pictures.
func messageOf(e Entry) (agent.Message, error) {
	m := agent.Message{ID: e.ID, Kind: e.Kind, From: e.From, At: e.At, Quotes: e.Quotes}
	switch e.Kind {
	case agent.KindAssistant:
		am := ai.AssistantMessage{Content: e.Content, API: e.API, ResponseModel: e.ResponseModel, StopReason: e.Stop, Effort: e.Effort}
		if e.Model != nil {
			am.Provider, am.Model = e.Model.Provider, e.Model.ID
		}
		if e.Usage != nil {
			am.Usage = e.Usage.LLM()
		}
		m.Message = am
	case agent.KindToolResult:
		m.Message, m.Details = ai.ToolResult(e.CallID, e.Tool, e.Text, e.Error), e.Details
	default:
		m.Message, m.Details = ai.UserText(e.Text), e.Details
	}
	return m, nil
}

func readPicture(dir, name string) ([]byte, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || name == ".." {
		return nil, fmt.Errorf("bad picture name %q", name)
	}
	return os.ReadFile(filepath.Join(dir, name))
}

// marked is m with the mark Cleared.
func marked(m ai.Message, cleared bool) ai.Message {
	switch m := m.(type) {
	case ai.UserMessage:
		m.Cleared = cleared
		return m
	case ai.ToolResultMessage:
		m.Cleared = cleared
		return m
	}
	return m
}

// composeDefault is agent.Config.Compose's default.
func composeDefault(parts []agent.Message) ai.UserMessage {
	var texts []string
	var images []ai.ImageContent
	for _, p := range parts {
		if text := p.Text(); text != "" {
			texts = append(texts, text)
		}
		images = append(images, p.Images()...)
	}
	return ai.UserText(strings.Join(texts, "\n\n"), images...)
}
