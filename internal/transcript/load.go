package transcript

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// Loaded is a transcript read back, with what agent.Config.Snapshot needs
// to go on from it.
type Loaded struct {
	Info
	// Snapshot is the conversation: the wire with its Cleared and Dropped
	// marks, the id of each wire message, the log, NoImages, the
	// header's session, and Seq.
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
// is (an assistant or tool message), or a send, composed at the end.
type wireEntry struct {
	id    string
	log   int   // the log index of the message, -1 for a send
	parts []int // for a send, the log indexes of its parts
}

// Load reads the transcript at path (the whole file, line by line) and
// rebuilds the conversation. compose makes the user message of a send from
// its parts, as agent.Config.Compose does; nil is its default (the parts'
// texts joined with a blank line, their pictures, Role llm.RoleUser). The
// pictures of the person's that are in the files come back with their bytes,
// except those of a message a clear took out of the conversation: those
// are as agent leaves them, the type without the bytes.
func Load(path string, compose func([]agent.Message) llm.UserMessage) (*Loaded, error) {
	if compose == nil {
		compose = composeDefault
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var (
		is       infoScan
		log      []logEntry
		byID     = map[string]int{}
		wire     []wireEntry
		queue    = newQueue()
		cut      = newCutTurn()
		cleared  = map[string]bool{}
		dropped  = map[string]bool{}
		noImages bool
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
		case TypeClear:
			for _, id := range e.IDs {
				cleared[id] = true
			}
		case TypeState:
			noImages = noImages || e.NoImages
			for _, id := range e.Dropped {
				dropped[id] = true
			}
		case TypeQueued:
			queue.queued(e)
		case TypeUnqueued:
			queue.done(e.IDs...)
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
	files := filesDir(path)
	for i := range log {
		le := &log[i]
		free := le.send != "" && cleared[le.send]
		var images []llm.ImageContent
		for _, p := range le.pictures {
			im := llm.ImageContent{MimeType: p.MIME}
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
		if u, ok := le.msg.Message.(llm.UserMessage); ok && len(images) > 0 {
			le.msg.Message = llm.UserText(u.Text(), images...)
		}
		le.msg.Message = marked(le.msg.Message, cleared[le.msg.ID], dropped[le.msg.ID])
	}
	snap := agent.Snapshot{NoImages: noImages, Session: info.Header.Session, Seq: info.Seq}
	for _, w := range wire {
		var m llm.Message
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
		m = marked(m, was.Cleared() || cleared[w.id], was.Dropped() || dropped[w.id])
		snap.Wire = append(snap.Wire, m)
		snap.IDs = append(snap.IDs, w.id)
	}
	for _, le := range log {
		snap.Messages = append(snap.Messages, le.msg)
		// A message the model read is no longer queued; one a cut turn took
		// with it is, again.
		queue.done(le.msg.ID)
	}
	l.Snapshot, l.Pending = snap, queue.pending()
	return l, nil
}

// messageOf is the message of a message entry, without its pictures.
func messageOf(e Entry) (agent.Message, error) {
	m := agent.Message{ID: e.ID, Kind: e.Kind, From: e.From, At: e.At, Quotes: e.Quotes}
	switch e.Kind {
	case agent.KindAssistant:
		am := llm.AssistantMessage{Content: e.Content, Raw: e.Raw, API: e.API, StopReason: e.Stop}
		if e.Model != nil {
			am.Provider, am.Model = e.Model.Service, e.Model.Name
		}
		if e.Usage != nil {
			am.Usage = e.Usage.LLM()
		}
		m.Message = am
	case agent.KindToolResult:
		m.Message = llm.ToolResult(e.CallID, e.Tool, e.Text, e.Error)
	case agent.KindTask, agent.KindResume, agent.KindSaid, agent.KindGuide, agent.KindNote, agent.KindNudge, agent.KindSummary:
		m.Message = llm.UserText(e.Text)
	default:
		return m, fmt.Errorf("unknown kind %q", e.Kind)
	}
	return m, nil
}

func readPicture(dir, name string) ([]byte, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || name == ".." {
		return nil, fmt.Errorf("bad picture name %q", name)
	}
	return os.ReadFile(filepath.Join(dir, name))
}

// marked is m with the marks Cleared and Dropped (a result has only the
// first).
func marked(m llm.Message, cleared, dropped bool) llm.Message {
	switch m := m.(type) {
	case llm.UserMessage:
		m.Cleared, m.Dropped = cleared, dropped
		return m
	case llm.ToolResultMessage:
		m.Cleared = cleared
		return m
	}
	return m
}

// composeDefault is agent.Config.Compose's default.
func composeDefault(parts []agent.Message) llm.UserMessage {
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
